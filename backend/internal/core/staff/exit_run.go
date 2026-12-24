package staff

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The end of the last day. The access ends first, in a transaction of its own (EndExit): it never waits for the handover,
// and no failure of the handover leaves an account open. Then what the person holds goes over (HandOverExit). What nobody
// can take, or a handover that fails as a whole, leaves the exit ENDED: a to-do of every school admin on the dashboard and
// on the person's page, where one of them names who takes over (CompleteHandover).

// EndLastRole ends the access of a person whose last role ended after lastDay, in the transaction of the end (people.OnLastRole; REQ-CUST-GOV-066): as an
// exit of that day without a successor, planned by whoever set the day. An exit planned for a later day comes forward to it, with its successor. The
// handover alone is left to JobExit. It returns the ended sessions; the caller holds the account and has seen to the last school admin.
func (s *Service) EndLastRole(ctx context.Context, tx pgx.Tx, now time.Time, userID, givenBy string, lastDay time.Time) ([]string, error) {
	tag, err := tx.Exec(ctx, `UPDATE staff_exits SET last_day = $2::date, row_version = row_version + 1 WHERE user_id = $1::uuid AND state = 'PLANNED'`,
		userID, dayText(lastDay))
	if err == nil && tag.RowsAffected() == 0 {
		_, err = tx.Exec(ctx, `
			INSERT INTO staff_exits (user_id, last_day, planned_by, planned_at, row_version) VALUES ($1::uuid, $2::date, NULLIF($3, '')::uuid, $4, 1)`,
			userID, dayText(lastDay), givenBy, now)
	}
	if err != nil {
		return nil, fmt.Errorf("staff: ending the last role: %w", err)
	}
	x, err := lockPlanned(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	var planner int32
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT roles FROM users WHERE user_id = NULLIF($1, '')::uuid), 0)`, x.PlannedBy).Scan(&planner); err != nil {
		return nil, fmt.Errorf("staff: ending the last role: %w", err)
	}
	sessions, err := endAccess(ctx, tx, now, x, authz.Role(planner))
	if err != nil {
		return nil, err
	}
	return sessions, enqueueExit(ctx, tx, now, x)
}

// JobExit carries out the exit planned for a person. Its payload names the exit alone: what it finds then decides.
const JobExit = "staff.exit"

// ErrNoHandover: no handover of the person is open.
var ErrNoHandover = errors.New("staff: no handover is open")

func enqueueExit(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobExit, RunAt: exitAt(x.LastDay),
		Payload: protowire.AppendString(protowire.AppendTag(nil, jobRecord, protowire.BytesType), x.ID)})
}

// runExit is the handler of JobExit. A second run of the same day finds the exit done; one queued for an earlier plan
// finds a later day and leaves it to the job of that plan. A handover that failed is tried again by the job runner; until
// one succeeds, the to-do stands.
func (s *Service) runExit(ctx context.Context, job jobs.Job) error {
	id, err := decodeRecord(job.Payload)
	if err != nil {
		// Trying again cannot help; the job ends here.
		s.log.Error("staff: an exit job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	var ended EndedAccess
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		if ended, err = EndExit(ctx, tx, now, id); err != nil || ended.UserID == "" {
			return err
		}
		// The features hear of it in the same transaction: nobody may count on her any more (a colleague she stands in for).
		return s.people.Changed(ctx, tx, now, ended.UserID)
	})
	if err != nil {
		// The access still works: every school admin hears of it at once, and can lock the account by hand.
		if told := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tellAccessOpen(ctx, tx, now, id) }); told != nil {
			s.log.Error("staff: an access that did not end was not told", "class", "database")
		}
		s.wake()
		return jobs.Classify("database", err)
	}
	if len(ended.Sessions) > 0 {
		s.endSessions(ended.Sessions)
	}
	if ended.UserID != "" {
		s.people.Told(ctx, ended.UserID)
	}
	s.wake()

	var out people.HandedOver
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		out, err = s.HandOverExit(ctx, tx, now, id)
		return err
	})
	if err != nil {
		if told := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return s.tellOpen(ctx, tx, now, id) }); told != nil {
			s.log.Error("staff: the open handover was not told", "class", "database")
		}
		s.wake()
		return jobs.Classify("database", err)
	}
	if len(out.Facts) > 0 {
		s.people.Told(ctx, out.Facts...)
	}
	s.wake()
	return nil
}

// EndedAccess is what EndExit ended; the zero value when there was nothing to end.
type EndedAccess struct {
	UserID   string
	Sessions []string
}

// EndExit ends the access of a person whose planned last day is over: her staff roles and everything signed in with them.
// It holds the accounts of the school admins, so that none of them leaves or is locked beside it. The only school admin
// who can act does not leave: the day moves on by one, and the school admins are told.
func EndExit(ctx context.Context, tx pgx.Tx, now time.Time, id string) (EndedAccess, error) {
	x, err := scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.exit_id = $1::uuid AND x.state = 'PLANNED'`, id))
	if err != nil || x == nil || exitAt(x.LastDay).After(now) {
		return EndedAccess{}, err
	}
	if err := people.HoldAdmins(ctx, tx); err != nil {
		return EndedAccess{}, err
	}
	others, err := otherAdmins(ctx, tx, now, x.UserID)
	if err != nil {
		return EndedAccess{}, err
	}
	accounts, err := lockAccounts(ctx, tx, now, append(slices.Clone(others), x.UserID)...)
	if err != nil {
		return EndedAccess{}, err
	}
	if x, err = lockPlanned(ctx, tx, x.UserID); err != nil || x == nil || x.ID != id || exitAt(x.LastDay).After(now) {
		return EndedAccess{}, err // changed, lifted or done meanwhile
	}
	leaver := accounts[x.UserID]
	if leaver.status == string(auth.StatusActive) && leaver.roles.Has(authz.RoleSchoolAdmin) &&
		!slices.ContainsFunc(others, func(id string) bool { return accounts[id].admin() }) {
		return EndedAccess{}, postpone(ctx, tx, now, x)
	}
	sessions, err := endAccess(ctx, tx, now, x, accounts[x.PlannedBy].roles)
	if err != nil {
		return EndedAccess{}, err
	}
	return EndedAccess{UserID: x.UserID, Sessions: sessions}, nil
}

// endAccess ends the access of the leaver of a planned exit, whose account the caller holds, and leaves the exit ENDED until its handover.
func endAccess(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit, plannerRoles authz.Role) ([]string, error) {
	sessions, err := people.EndStaffAccess(ctx, tx, now, x.PlannedBy, x.UserID)
	if err != nil {
		return nil, err
	}
	// A handover of an earlier exit that is still open is a part of this one: the same things are hers.
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET state = 'DONE', row_version = row_version + 1 WHERE user_id = $1::uuid AND state = 'ENDED'`, x.UserID); err != nil {
		return nil, fmt.Errorf("staff: ending an exit: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE staff_exits SET state = 'ENDED', ended_at = $2, told_open_at = NULL, row_version = row_version + 1 WHERE exit_id = $1::uuid`, x.ID, now); err != nil {
		return nil, fmt.Errorf("staff: ending an exit: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: x.PlannedBy, ActorRoles: plannerRoles, Action: audit.ExitDone,
		SubjectKind: audit.KindStaff, SubjectID: x.UserID, Field: "access"}); err != nil {
		return nil, err
	}
	if err := onsite.Announce(ctx, tx, now); err != nil {
		return nil, err
	}
	return sessions, people.Announce(ctx, tx, now, x.UserID)
}

// HandOverExit hands over what a person whose access has ended holds: to her successor, and what she cannot take to the
// one who planned the exit, else to another school admin who stays. Nothing happens when the handover is not open.
func (s *Service) HandOverExit(ctx context.Context, tx pgx.Tx, now time.Time, id string) (people.HandedOver, error) {
	x, err := scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.exit_id = $1::uuid AND x.state = 'ENDED'`, id))
	if err != nil || x == nil {
		return people.HandedOver{}, err
	}
	admins, err := stayingAdmins(ctx, tx, now, x)
	if err != nil {
		return people.HandedOver{}, err
	}
	x, accounts, err := s.lockHandover(ctx, tx, now, x, append(slices.Clone(admins), x.PlannedBy, x.SuccessorID)...)
	if err != nil || x == nil {
		return people.HandedOver{}, err
	}
	reason, successor, fallback := notify.HandoverFailed, x.SuccessorID, ""
	switch a := accounts[x.SuccessorID]; {
	case !a.roles.Staff():
		reason, successor = notify.HandoverGone, ""
	case a.status == "LOCKED":
		reason, successor = notify.HandoverLocked, ""
	}
	for _, id := range append([]string{x.PlannedBy}, admins...) {
		if fallback == "" && slices.Contains(admins, id) && accounts[id].admin() && id != successor {
			fallback = id
		}
	}
	batch := notify.NewBatch(x.PlannedBy, now).TellActor()
	out, err := s.handOver(ctx, tx, now, x, accounts, handingOver{successor: successor, fallback: fallback, reason: reason, note: x.OverrideNote,
		actor: people.Actor{UserID: x.PlannedBy, Roles: accounts[x.PlannedBy].roles}}, batch)
	if err != nil {
		return people.HandedOver{}, err
	}
	return out, batch.Close(ctx, tx)
}

// Completion is what a school admin enters to complete a handover. Version is the one of the exit her page shows; OverrideNote is why
// somebody without the role as a teacher takes over what a teacher does.
type Completion struct {
	UserID, SuccessorID, OverrideNote string
	Version                           int64
}

// CompleteHandover hands what is still open to the successor a school admin names; what she cannot take stays open. sessionID is the
// actor's: it asks for a second factor of the last 10 minutes, like the plan. Without a reason a warning holds it back: errWarned.
func (s *Service) CompleteHandover(ctx context.Context, tx pgx.Tx, now time.Time, actor people.Actor, sessionID string, in Completion, batch *notify.Batch) (*Exit, people.HandedOver, error) {
	userID, successorID := in.UserID, in.SuccessorID
	in.OverrideNote = strings.TrimSpace(in.OverrideNote)
	if !isUUID(userID) {
		return nil, people.HandedOver{}, ErrNotFound
	}
	if utf8.RuneCountInString(in.OverrideNote) > MaxReason {
		return nil, people.HandedOver{}, ErrReason
	}
	x, err := scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.user_id = $1::uuid AND x.state = 'ENDED'`, userID))
	if err != nil {
		return nil, people.HandedOver{}, err
	}
	if x == nil {
		return nil, people.HandedOver{}, ErrNoHandover
	}
	if !isUUID(successorID) {
		successorID = ""
	}
	x, accounts, err := s.lockHandover(ctx, tx, now, x, actor.UserID, successorID)
	successor := accounts[successorID]
	switch {
	case err != nil:
		return nil, people.HandedOver{}, err
	case x == nil:
		return nil, people.HandedOver{}, ErrNoHandover
	case !accounts[actor.UserID].admin():
		return nil, people.HandedOver{}, ErrNotAdmin
	case x.Version != in.Version:
		return nil, people.HandedOver{}, ErrStale
	case !successor.roles.Staff() || successor.status == "LOCKED":
		return nil, people.HandedOver{}, ErrSuccessor
	}
	if successor.roles.Has(authz.RoleTeacher) {
		in.OverrideNote = ""
	} else if in.OverrideNote == "" {
		teaching, err := s.people.OpenForTeacher(ctx, tx, userID, x.LastDay)
		if err != nil {
			return nil, people.HandedOver{}, err
		}
		if teaching {
			return nil, people.HandedOver{}, errWarned
		}
	}
	out, err := s.handOver(ctx, tx, now, x, accounts, handingOver{successor: successorID, actor: actor, note: in.OverrideNote}, batch)
	if err != nil {
		return nil, people.HandedOver{}, err
	}
	if x, err = CurrentExit(ctx, tx, userID); err != nil {
		return nil, people.HandedOver{}, err
	}
	return x, out, auth.StepUpHeld(ctx, tx, sessionID, now)
}

// lockHandover takes the locks of a handover, the classes and students before the accounts, and reads the exit again under
// them; nil when the handover is not open any more.
func (s *Service) lockHandover(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit, ids ...string) (*Exit, map[string]account, error) {
	if err := s.people.LockHandover(ctx, tx, x.UserID, x.LastDay); err != nil {
		return nil, nil, err
	}
	deputies, err := people.DeputyAccounts(ctx, tx, x.UserID, x.LastDay)
	if err != nil {
		return nil, nil, err
	}
	accounts, err := lockAccounts(ctx, tx, now, slices.DeleteFunc(append(append(ids, x.UserID), deputies...), func(id string) bool { return id == "" })...)
	if err != nil {
		return nil, nil, err
	}
	x, err = scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.exit_id = $1::uuid AND x.state = 'ENDED' FOR UPDATE OF x`, x.ID))
	return x, accounts, err
}

// handingOver is who takes over ("" for nobody), why the fallback does, and why a successor without the role as a teacher is right.
type handingOver struct {
	successor, fallback, reason, note string
	actor                             people.Actor
}

// handOver runs the handover under the locks, writes the trail, and tells whoever took something, and every school admin
// when something stays open.
func (s *Service) handOver(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit, accounts map[string]account, to handingOver, batch *notify.Batch) (people.HandedOver, error) {
	taker := func(id string) people.Taker {
		if id == "" {
			return people.Taker{}
		}
		return people.Taker{ID: id, Name: accounts[id].name, Teaches: accounts[id].roles.Has(authz.RoleTeacher) || (id == to.successor && to.note != "")}
	}
	plan := people.HandoverPlan{From: x.UserID, FromName: x.Name, Successor: taker(to.successor), Fallback: taker(to.fallback), LastDay: x.LastDay, Actor: to.actor}
	out, err := s.people.HandOver(ctx, tx, now, plan, batch)
	if err != nil {
		return people.HandedOver{}, err
	}
	state := Done
	if len(out.Open) > 0 {
		state = Ended
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET state = $2, row_version = row_version + 1 WHERE exit_id = $1::uuid`, x.ID, state); err != nil {
		return people.HandedOver{}, fmt.Errorf("staff: ending a handover: %w", err)
	}
	for _, t := range []struct {
		people.Taker
		items  []people.HandoverItem
		notice notify.Params
		told   bool
	}{
		// The successor reads also that there was nothing to hand over.
		{plan.Successor, out.Successor, notify.Params{Message: x.Message}, len(out.Successor) > 0 || len(out.Fallback)+len(out.Open) == 0},
		{plan.Fallback, out.Fallback, notify.Params{Before: to.reason, From: x.SuccessorName}, len(out.Fallback) > 0},
	} {
		if t.ID == "" || !t.told {
			continue
		}
		for _, i := range t.items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO staff_exit_parts AS p (exit_id, taker_id, kind, count, names, taken_at) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)
				ON CONFLICT (exit_id, taker_id, kind) DO UPDATE SET count = p.count + excluded.count, names = p.names || excluded.names`,
				x.ID, t.ID, i.Kind, i.Count, append([]string{}, i.Names...), now); err != nil {
				return people.HandedOver{}, fmt.Errorf("staff: recording a handover: %w", err)
			}
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: to.actor.UserID, ActorRoles: to.actor.Roles, Action: audit.ExitDone,
			SubjectKind: audit.KindStaff, SubjectID: x.UserID, RelatedID: t.ID, Field: "handover", Before: t.Name, After: itemsText(t.items),
			Reason: to.note, Override: to.note != ""}); err != nil {
			return people.HandedOver{}, err
		}
		t.notice.Subject, t.notice.After = x.Name, itemsText(t.items)
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindStaffHandover, SubjectKind: notify.SubjectAccount, SubjectID: t.ID, RelatedID: x.UserID,
			Params: t.notice}, t.ID); err != nil {
			return people.HandedOver{}, err
		}
		if err := people.Announce(ctx, tx, now, t.ID); err != nil {
			return people.HandedOver{}, err
		}
	}
	if err := people.Announce(ctx, tx, now, x.UserID); err != nil {
		return people.HandedOver{}, err
	}
	if len(out.Open) > 0 {
		return out, s.tellOpen(ctx, tx, now, x.ID)
	}
	return out, nil
}

// tellOpen tells every school admin, once, that the handover of an exit is open.
func (s *Service) tellOpen(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	x, err := scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.exit_id = $1::uuid AND x.state = 'ENDED' AND x.told_open_at IS NULL FOR UPDATE OF x`, id))
	if err != nil || x == nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET told_open_at = $2 WHERE exit_id = $1::uuid`, id, now); err != nil {
		return fmt.Errorf("staff: telling an open handover: %w", err)
	}
	items, err := s.people.Open(ctx, tx, x.UserID, x.LastDay)
	if err != nil {
		return err
	}
	if err := tellAdmins(ctx, tx, now, notify.Notice{Kind: notify.KindStaffHandover, RelatedID: x.UserID,
		Params: notify.Params{Subject: x.Name, Before: notify.HandoverOpen, After: itemsText(items)}}); err != nil {
		return err
	}
	return people.Announce(ctx, tx, now, x.UserID)
}

// tellAccessOpen tells every school admin but the leaver, once, that the access of an exit whose day is over still works.
func tellAccessOpen(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	x, err := scanExit(tx.QueryRow(ctx, exitQuery+`WHERE x.exit_id = $1::uuid AND x.state = 'PLANNED' AND x.told_open_at IS NULL FOR UPDATE OF x`, id))
	if err != nil || x == nil || exitAt(x.LastDay).After(now) {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET told_open_at = $2 WHERE exit_id = $1::uuid`, id, now); err != nil {
		return fmt.Errorf("staff: telling an open access: %w", err)
	}
	if err := tellAdmins(ctx, tx, now, notify.Notice{Kind: notify.KindStaffExit, RelatedID: x.UserID,
		Params: notify.Params{After: dayText(x.LastDay), Subject: x.Name, From: notify.ExitAccessOpen}}, x.UserID); err != nil {
		return err
	}
	return people.Announce(ctx, tx, now, x.UserID)
}

// tellAdmins gives every active school admin, but those of not, a notice of the school.
func tellAdmins(ctx context.Context, tx pgx.Tx, now time.Time, n notify.Notice, not ...string) error {
	return people.TellAdmins(ctx, tx, now, "", n, not...)
}

// stayingAdmins are the other school admins who can act and do not leave on the same day or before.
func stayingAdmins(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit) ([]string, error) {
	ids, err := otherAdmins(ctx, tx, now, x.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM staff_exits WHERE user_id = ANY($1::uuid[]) AND state = 'PLANNED' AND last_day <= $2::date`,
		append([]string{}, ids...), dayText(x.LastDay))
	if err != nil {
		return nil, fmt.Errorf("staff: reading the exits of the school admins: %w", err)
	}
	leaving, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("staff: reading the exits of the school admins: %w", err)
	}
	return slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(leaving, id) }), nil
}

// postpone moves the exit of the only school admin who can act by a day. She is told why, and so is every other school
// admin whose account is active but cannot act just now (a recovery).
func postpone(ctx context.Context, tx pgx.Tx, now time.Time, x *Exit) error {
	next := *x
	next.LastDay = x.LastDay.AddDate(0, 0, 1)
	for !exitAt(next.LastDay).After(now) {
		next.LastDay = next.LastDay.AddDate(0, 0, 1)
	}
	if _, err := tx.Exec(ctx, `UPDATE staff_exits SET last_day = $2::date, row_version = row_version + 1 WHERE exit_id = $1::uuid`, x.ID, dayText(next.LastDay)); err != nil {
		return fmt.Errorf("staff: postponing an exit: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{Action: audit.ExitPlanned, SubjectKind: audit.KindStaff, SubjectID: x.UserID, RelatedID: x.SuccessorID,
		Field: "exit", Before: exitText(x), After: exitText(&next)}); err != nil {
		return err
	}
	if err := tellAdmins(ctx, tx, now, notify.Notice{Kind: notify.KindStaffExit, RelatedID: x.UserID,
		Params: notify.Params{Before: dayText(x.LastDay), After: dayText(next.LastDay), Subject: x.Name, From: notify.ExitOnlyAdmin}}); err != nil {
		return err
	}
	if err := enqueueExit(ctx, tx, now, &next); err != nil {
		return err
	}
	return people.Announce(ctx, tx, now, x.UserID)
}

// OpenHandovers are what is open after somebody's last day, the oldest first, for the dashboard of the school admins
// (people.Service.WithHandovers): an access that could not be ended, and a handover with something left. Once such an access is locked
// by hand, what she holds is still nobody's: it stays a to-do until the exit is planned again or everything went to somebody.
func (s *Service) OpenHandovers(ctx context.Context, db people.Querier) ([]*corev1.StaffHandover, error) {
	rows, err := db.Query(ctx, exitQuery+`WHERE x.state = 'ENDED' OR (x.state = 'PLANNED' AND x.told_open_at IS NOT NULL)
		ORDER BY x.last_day, x.exit_id`)
	if err != nil {
		return nil, fmt.Errorf("staff: reading the open handovers: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Exit, error) { return scanExit(r) })
	if err != nil {
		return nil, fmt.Errorf("staff: reading the open handovers: %w", err)
	}
	var out []*corev1.StaffHandover
	for _, x := range list {
		if x.State == Planned {
			var locked bool
			if err := db.QueryRow(ctx, `SELECT status = 'LOCKED' FROM users WHERE user_id = $1::uuid`, x.UserID).Scan(&locked); err != nil {
				return nil, fmt.Errorf("staff: reading an account: %w", err)
			}
			if !locked {
				out = append(out, &corev1.StaffHandover{UserId: x.UserID, Name: x.Name, AccessOpen: true})
				continue
			}
		}
		items, err := s.people.Open(ctx, db, x.UserID, x.LastDay)
		if err != nil {
			return nil, err
		}
		// Everything went to somebody by hand meanwhile: nothing is left to do.
		if len(items) > 0 {
			out = append(out, &corev1.StaffHandover{UserId: x.UserID, Name: x.Name, Open: itemsProto(items)})
		}
	}
	return out, nil
}
