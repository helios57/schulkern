package letters

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Why an email to a commune did not go out (CommuneSending.failure).
const (
	failRejected    = "rejected"
	failUnavailable = "unavailable"
	failInterrupted = "interrupted"
	failMailOff     = "mail_off"
	failNoEmail     = "no_email"
	failUnreadable  = "unreadable"
)

// enqueueMail queues the email of a sending (message { string sending_id = 1; }). Only a sending that is QUEUED goes out, so a second job of the same one sends nothing.
func enqueueMail(ctx context.Context, tx pgx.Tx, now time.Time, sending string) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobCommuneMail, Payload: protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), sending)})
}

// SendConfirmations sends a sending by email, or notes that the office sent it.
func (s *Communes) SendConfirmations(ctx context.Context, req *corev1.SendConfirmationsRequest) (*corev1.SendConfirmationsResponse, error) {
	out := &corev1.SendConfirmationsResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SendConfirmations", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		id := command.Canonical(req.GetSendingId())
		var state, name, email string
		var since time.Time
		err := tx.QueryRow(ctx, `SELECT d.state, d.commune_name, d.changed_at, coalesce((SELECT c.email FROM communes c WHERE c.commune_id = d.commune_id), '') FROM commune_sendings d
			WHERE d.sending_id = nullif($1, '')::uuid FOR UPDATE`, id).Scan(&state, &name, &since, &email)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return command.Missing("sending")
		case err != nil:
			return err
		case req.GetByHand():
			if state != stateFinished && state != stateFailed {
				return command.Refused("out")
			}
			return isOut(ctx, tx, now, p, id, name, stateByHand)
		case s.mail == nil:
			return command.Refused("mail_off")
		case email == "":
			return command.Refused("no_email")
		case !s.mayMail(state, email, since, now):
			return command.Refused("out")
		}
		if err := move(ctx, tx, now, p.UserID, id, stateQueued, ""); err != nil {
			return err
		}
		if err := enqueueMail(ctx, tx, now, id); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// move writes the state of a sending; actor is empty for a step of the program.
func move(ctx context.Context, tx pgx.Tx, now time.Time, actor, id, state, failure string) error {
	_, err := tx.Exec(ctx, `UPDATE commune_sendings SET state = $2, failure = $3, changed_at = $4, changed_by = coalesce(nullif($5, '')::uuid, changed_by) WHERE sending_id = $1::uuid`, id, state, failure, now, actor)
	return err
}

// isOut notes that a sending is out, and gives the parents their copies.
func isOut(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, id, commune, state string) error {
	if err := move(ctx, tx, now, "", id, state, ""); err != nil {
		return err
	}
	field := "confirmations_sent"
	if state == stateByHand {
		field = "confirmations_by_hand"
		if err := move(ctx, tx, now, p.UserID, id, state, ""); err != nil {
			return err
		}
	}
	if err := logCommunes(ctx, tx, now, p, field, "", commune); err != nil {
		return err
	}
	copies, err := read(ctx, tx, `NOT l.for_commune AND l.confirmation_id IN (SELECT c.confirmation_id FROM commune_confirmations c WHERE c.sending_id = $1::uuid)`, id)
	if err != nil {
		return err
	}
	students := make([]string, 0, len(copies))
	for _, l := range copies {
		students = append(students, l.student)
	}
	slices.Sort(students)
	may, err := readers(ctx, tx, now, slices.Compact(students)...)
	if err != nil {
		return err
	}
	_, err = deliver(ctx, tx, now, p, may, copies...)
	return err
}

// mailJob sends the email of a sending: one, to the address the commune has now, with a PDF for each child. A failure stands at the sending and waits for the office; the job
// tries nothing again by itself. Whoever finds it with the mail server cannot know whether it went out, and says so.
func (s *Service) mailJob(ctx context.Context, job jobs.Job) error {
	id := ""
	if _, _, n := protowire.ConsumeTag(job.Payload); n > 0 {
		id, _ = protowire.ConsumeString(job.Payload[n:])
	}
	var msg notify.Message
	var name, actor string
	ready := false
	err := pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.clock.Now()
		var state, email string
		err := tx.QueryRow(ctx, `SELECT d.state, d.commune_name, coalesce(d.changed_by::text, ''), coalesce((SELECT c.email FROM communes c WHERE c.commune_id = d.commune_id), '')
			FROM commune_sendings d WHERE d.sending_id = nullif($1, '')::uuid FOR UPDATE`, command.Canonical(id)).Scan(&state, &name, &actor, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		failure := ""
		switch {
		case state == stateSending:
			failure = failInterrupted
		case state != stateQueued:
			return nil
		case s.mail == nil:
			failure = failMailOff
		case email == "":
			failure = failNoEmail
		}
		if failure == "" {
			files, err := s.filesOf(ctx, tx, id)
			if err != nil || len(files) == 0 {
				if err != nil && !errors.Is(err, errUnreadable) {
					return err
				}
				failure = failUnreadable
			} else if msg, err = message(ctx, tx, email, files); err != nil {
				return err
			}
		}
		if failure != "" {
			return s.failed(ctx, tx, now, id, name, failure)
		}
		ready = true
		return move(ctx, tx, now, "", id, stateSending, "")
	})
	if err != nil || !ready {
		return jobs.Classify("database", err)
	}
	sent := s.mail.Send(ctx, msg)
	// What the mail server said is written down even when the server stops meanwhile.
	ctx = context.WithoutCancel(ctx)
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.clock.Now()
		switch class := jobs.Class(sent); {
		case sent == nil:
			return isOut(ctx, tx, now, session.Principal{UserID: actor}, id, name, stateSent)
		case class == notify.ClassUnavailable:
			return s.failed(ctx, tx, now, id, name, failUnavailable)
		}
		return s.failed(ctx, tx, now, id, name, failRejected)
	}))
}

// failed notes why an email did not go out.
func (s *Service) failed(ctx context.Context, tx pgx.Tx, now time.Time, id, commune, why string) error {
	if err := move(ctx, tx, now, "", id, stateFailed, why); err != nil {
		return err
	}
	if err := logCommunes(ctx, tx, now, session.Principal{}, "confirmations_failed", "", commune); err != nil {
		return err
	}
	return changed(ctx, tx, now)
}

// message is the email to a commune, always in German; the children stand in the files alone.
func message(ctx context.Context, tx pgx.Tx, email string, files []communeFile) (notify.Message, error) {
	school, err := settings.ReadSchool(ctx, tx)
	msg := notify.Message{To: []string{email}, Subject: say(i18n.DeCH, i18n.CommuneMailSubject, "school", school.Name), Text: say(i18n.DeCH, i18n.CommuneMailText, "school", school.Name)}
	seen := map[string]int{}
	for _, f := range files {
		name := plainName(f.name)
		if seen[name]++; seen[name] > 1 { // two children of the same name
			name += "-" + strconv.Itoa(seen[name])
		}
		msg.Attachments = append(msg.Attachments, notify.Attachment{Name: name + ".pdf", Type: "application/pdf", Data: f.pdf})
	}
	return msg, err
}
