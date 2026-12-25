package familyform

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// maxReason is the longest reason of a decision.
const maxReason = 500

// keysOn are the keys of the fields that there are now: those of a feature that is off are missing.
func (s *Service) keysOn(ctx context.Context, tx pgx.Tx) ([]string, error) {
	fields, err := s.data.Fields(ctx, tx)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for _, f := range fields {
		keys = append(keys, f.Key)
	}
	return keys, nil
}

// waitingOf are the children with changes that the office can decide about now, the oldest change first: not those for a field whose feature is off, nor those of
// a child in except.
func (s *Service) waitingOf(ctx context.Context, tx pgx.Tx, now time.Time, student string, except map[string]bool) ([]*corev1.FamilyFormChangesOf, error) {
	keys, err := s.keysOn(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce((SELECT k.name FROM student_enrollments e JOIN classes k USING (class_id) WHERE e.student_id = s.student_id
		       ORDER BY e.active_period @> $2::date DESC, lower(e.active_period) DESC LIMIT 1), ''), c.n, c.since
		FROM (SELECT student_id, count(*)::int AS n, min(asked_at) AS since FROM family_form_changes WHERE state = 'WAITING' AND field_key = ANY($1::text[]) GROUP BY student_id) c
		JOIN students s USING (student_id) WHERE $3 = '' OR s.student_id = NULLIF($3, '')::uuid ORDER BY c.since, s.student_id`, keys, command.ISO(command.Today(now)), student)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.FamilyFormChangesOf, error) {
		x := &corev1.FamilyFormChangesOf{}
		var since time.Time
		err := r.Scan(&x.StudentId, &x.Name, &x.ClassName, &x.Changes, &since)
		x.Since = timestamppb.New(since)
		return x, err
	})
	return slices.DeleteFunc(all, func(x *corev1.FamilyFormChangesOf) bool { return except[x.StudentId] }), err
}

// ListFamilyFormChanges lists the children with changes. See the contract in family_form.proto.
func (s *Service) ListFamilyFormChanges(ctx context.Context, _ *corev1.ListFamilyFormChangesRequest) (*corev1.ListFamilyFormChangesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListFamilyFormChangesResponse{}
	return out, s.run.Read(ctx, "listing the changes of the families", func(tx pgx.Tx, now time.Time) error {
		own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
		if err != nil {
			return err
		}
		out.Children, err = s.waitingOf(ctx, tx, now, "", own)
		return err
	})
}

// pending is a change with its field and what holds now.
type pending struct {
	row
	section block
	field   childdata.Field
	now     *corev1.ChildValue
}

func (x pending) seen() string { return code([]byte(x.id), wire(x.now)) }

// decidable are the changes of a child that wait, in the order of the blocks.
func (s *Service) decidable(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]pending, error) {
	blocks, err := s.blocks(ctx, tx)
	if err != nil {
		return nil, err
	}
	wait, err := s.waiting(ctx, tx, student)
	if err != nil {
		return nil, err
	}
	var out []pending
	for _, b := range blocks {
		for _, f := range b.fields {
			for _, w := range wait {
				if w.key != f.Key {
					continue
				}
				x := pending{row: w, section: b.block, field: f}
				// A personal field is that of who asked.
				if x.now, err = f.Read(ctx, tx, now, w.asker, student); errors.Is(err, childdata.ErrUnreadable) {
					x.unreadable = true
				} else if err != nil {
					return nil, err
				}
				out = append(out, x)
			}
		}
	}
	return out, nil
}

// GetFamilyFormChanges reads the changes of a child. See the contract in family_form.proto.
func (s *Service) GetFamilyFormChanges(ctx context.Context, req *corev1.GetFamilyFormChangesRequest) (*corev1.GetFamilyFormChangesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.GetFamilyFormChangesResponse{}
	return out, s.logged(ctx, "reading the changes of a family", func(tx pgx.Tx, now time.Time) error {
		if err := office(ctx, tx, now, p, student); err != nil {
			return err
		}
		if err := fresh(ctx, tx, now, p); err != nil {
			return err
		}
		list, err := s.decidable(ctx, tx, now, student)
		if err != nil {
			return err
		}
		for _, x := range list {
			out.Changes = append(out.Changes, &corev1.FamilyFormChange{Id: x.id, Field: x.field.Proto(), Before: x.now, After: x.after, Outdated: !x.unreadable && !childdata.Equal(x.now, x.before),
				Unreadable: x.unreadable, ByName: x.askerName, At: timestamppb.New(x.at), Seen: x.seen(), BlockBuiltin: x.section.builtin, BlockTitle: x.section.title,
				Lapsed: !x.unreadable && x.lapsed(x.field), PassedOn: x.passedOn})
		}
		all, err := s.waitingOf(ctx, tx, now, student, nil)
		if err != nil {
			return err
		}
		if len(all) > 0 {
			out.Child = all[0]
		} else {
			out.Child = &corev1.FamilyFormChangesOf{StudentId: student}
			if err := tx.QueryRow(ctx, `SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, student).Scan(&out.Child.Name); err != nil {
				return err
			}
		}
		var next *time.Time
		if err := tx.QueryRow(ctx, `SELECT min(lower(period)) FROM released_years WHERE lower(period) > $1::date`, command.ISO(command.Today(now))).Scan(&next); err != nil {
			return err
		}
		if next != nil {
			out.NextYear = command.WireDay(*next)
		}
		if _, out.NextYearInPreparation, err = schoolyear.InPreparation(ctx, tx); err != nil {
			return err
		}
		logged := map[string]bool{} // two guardians may ask for the same field
		for _, x := range list {
			if x.field.Seen == nil || logged[x.field.Key] {
				continue
			}
			logged[x.field.Key] = true
			if err := x.field.Seen(ctx, tx, now, p, student, !x.unreadable); err != nil {
				return err
			}
		}
		return nil
	})
}

// DecideFamilyFormChange takes over a change or declines it. See the contract in family_form.proto.
func (s *Service) DecideFamilyFormChange(ctx context.Context, req *corev1.DecideFamilyFormChangeRequest) (*corev1.DecideFamilyFormChangeResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return nil, err
	}
	id, err := canonical(req.GetChangeId(), "change_id")
	if err != nil {
		return nil, err
	}
	reason, err := command.Text("reason", req.GetReason(), maxReason)
	if err != nil || reason == "" && !req.GetAccept() && !req.GetPassOn() {
		return nil, command.Invalid("reason")
	}
	out := &corev1.DecideFamilyFormChangeResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "DecideFamilyFormChange", out, func(tx pgx.Tx, now time.Time) error {
		if err := office(ctx, tx, now, p, student); err != nil {
			return err
		}
		if err := fresh(ctx, tx, now, p); err != nil {
			return err
		}
		if err := people.LockStudents(ctx, tx, []string{student}); err != nil {
			return err
		}
		x, err := s.held(ctx, tx, now, student, id)
		if err != nil {
			return err
		}
		if req.GetPassOn() {
			return s.passOn(ctx, tx, now, p, x, out)
		}
		if req.GetAccept() {
			if x.seen() != req.GetSeen() {
				return command.Stale()
			}
			if err := s.take(ctx, tx, now, p, x, req, reason); err != nil {
				return err
			}
		}
		state := map[bool]string{true: "ACCEPTED", false: "DECLINED"}[req.GetAccept()]
		var kept []byte
		if !req.GetAccept() {
			if kept, err = s.sealed(student, id, childdata.Text(reason)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE family_form_changes SET state = $2, payload_sealed = NULL, decided_by = $3::uuid, decided_at = $4, reason_sealed = $5 WHERE change_id = $1::uuid`,
			id, state, p.UserID, now, kept); err != nil {
			return err
		}
		all, err := s.waitingOf(ctx, tx, now, student, nil)
		if err != nil {
			return err
		}
		for _, c := range all {
			out.Waiting = c.Changes
		}
		if req.GetAccept() {
			// The page of the child is open at her teachers, too; the event names nobody.
			if err := people.AnnounceLists(ctx, tx, now); err != nil {
				return err
			}
		}
		if err := tellDecided(ctx, tx, now, p.UserID, x, req.GetAccept(), reason, out.Waiting == 0); err != nil {
			return err
		}
		return announce(ctx, tx, now, student)
	})
}

// passOn gives a change to the school admins, because only they leave the rule of the school aside that it breaks: it waits on, and they are told once.
func (s *Service) passOn(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x pending, out *corev1.DecideFamilyFormChangeResponse) error {
	all, err := s.waitingOf(ctx, tx, now, x.student, nil)
	if err != nil {
		return err
	}
	for _, c := range all {
		out.Waiting = c.Changes
	}
	if x.passedOn {
		return nil
	}
	who, err := active(ctx, tx, now, x.student, authz.RoleSchoolAdmin)
	if err != nil {
		return err
	}
	if len(who) == 0 {
		return command.Refused("nobody")
	}
	if _, err := tx.Exec(ctx, `UPDATE family_form_changes SET passed_on_at = $2 WHERE change_id = $1::uuid`, x.id, now); err != nil {
		return err
	}
	if _, err := tell(ctx, tx, now, p.UserID, x.student, KindPassedOn, notify.Params{}, who...); err != nil {
		return err
	}
	return announce(ctx, tx, now, x.student)
}

// held is a change that waits, under the lock of the child.
func (s *Service) held(ctx context.Context, tx pgx.Tx, now time.Time, student, id string) (pending, error) {
	list, err := s.decidable(ctx, tx, now, student)
	if err != nil {
		return pending{}, err
	}
	if i := slices.IndexFunc(list, func(x pending) bool { return x.id == id }); i >= 0 {
		return list[i], nil
	}
	var decided bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM family_form_changes WHERE change_id = $1::uuid AND student_id = $2::uuid AND state <> 'WAITING')`, id, student).Scan(&decided); err != nil {
		return pending{}, err
	}
	if decided {
		return pending{}, command.Refused("decided")
	}
	return pending{}, command.Missing("change") // also one that the family has replaced by another
}

// take puts the change where it stands. Who asked must still have custody of the child: it was her right to ask.
func (s *Service) take(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x pending, req *corev1.DecideFamilyFormChangeRequest, reason string) error {
	if x.unreadable {
		return command.Refused("unreadable")
	}
	// She agreed to other readers: nobody but she can say that these may read it, too.
	if x.lapsed(x.field) {
		return command.Stale()
	}
	of, err := custodyOf(ctx, tx, now, x.asker)
	if err != nil {
		return err
	}
	if !of[x.student] {
		return command.Refused("gone")
	}
	t := childdata.Taking{Now: now, Actor: p, Asker: x.asker, AskedAt: x.at, Student: x.student, Before: x.before, Terms: x.terms, Reason: reason}
	// The rules may have changed since she asked.
	if t.After, err = x.field.Clean(ctx, tx, now, x.student, x.after); err != nil {
		return err
	}
	if x.field.Dated {
		var ok bool
		if t.From, ok = command.Day(req.GetFromDay()); !ok || t.From.Before(command.Today(now)) {
			return command.Invalid("from_day")
		}
	}
	return x.field.Take(ctx, tx, t)
}

// GetChildData reads what the caller may read of a child. The health data stays on its own pages, which ask for the second factor.
func (s *Service) GetChildData(ctx context.Context, req *corev1.GetChildDataRequest) (*corev1.GetChildDataResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student, err := canonical(req.GetStudentId(), "student_id")
	if err != nil {
		return nil, err
	}
	out := &corev1.GetChildDataResponse{}
	return out, s.run.Read(ctx, "reading the data of a child", func(tx pgx.Tx, now time.Time) error {
		own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
		if err != nil {
			return err
		}
		if own[student] || p.Roles&(authz.Office|authz.RoleTeacher) == 0 {
			return errDenied
		}
		fields, err := s.data.Fields(ctx, tx)
		if err != nil {
			return err
		}
		childdata.Order(fields)
		for _, f := range fields {
			if f.Personal || f.Health() {
				continue
			}
			may, err := f.ReadBy(ctx, tx, now, p, student)
			if err != nil {
				return err
			}
			if !may {
				continue
			}
			x := &corev1.ChildDatum{Field: f.Proto()}
			if x.Value, err = f.Read(ctx, tx, now, "", student); errors.Is(err, childdata.ErrUnreadable) {
				x.Value, x.Unreadable = nil, true
			} else if err != nil {
				return err
			}
			out.Data = append(out.Data, x)
		}
		if len(out.Data) == 0 {
			return errDenied
		}
		return nil
	})
}
