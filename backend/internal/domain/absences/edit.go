package absences

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
)

// edit is what a change of a stored absence begins with: the locked absence and who changes it.
type edit struct {
	absence
	by reporter
}

func (s *Service) begin(ctx context.Context, tx pgx.Tx, p session.Principal, id string, version int64, today time.Time) (e edit, err error) {
	if e.absence, err = one(ctx, tx, today, id); err != nil {
		// Whoever has no child here learns nothing from the answer, not even that there is no such absence.
		if p.Roles&authz.Office == 0 && status.Code(err) == codes.NotFound {
			err = command.Denied("student")
		}
		return e, err
	}
	if e.by, err = access(ctx, tx, p, e.StudentID, today, e.reach(), true); err != nil {
		return e, err
	}
	if err := lockStudent(ctx, tx, e.StudentID); err != nil {
		return e, err
	}
	// Under the lock: the absence as it is now, and whom a restriction names now.
	if e.absence, err = one(ctx, tx, today, id); err != nil {
		return e, err
	}
	if e.by, err = access(ctx, tx, p, e.StudentID, today, e.reach(), true); err != nil {
		return e, err
	}
	if e.by.withSchool && !e.by.office {
		return e, command.Refused("with_school")
	}
	if e.Withdrawn {
		return e, command.Missing("absence")
	}
	if e.Version != version {
		return e, command.Stale()
	}
	return e, nil
}

// apply brings the absence to the stretches of days that are left, each from its first to its last day that counts: the first one keeps the
// row, a second one is a row of its own. What the reporter changes herself is what she sent (sent_*); what somebody else changes is not.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, now time.Time, e edit, left []span, category, note, reason string) (difference, error) {
	own := e.ReporterID == e.by.UserID
	var after []span
	d, err := s.change(ctx, tx, now, e.StudentID, e.span, e.by.UserID, nil, func(slots []presence.Slot) error {
		for _, sp := range left {
			if days, ok := sp.trimmed(slots); ok {
				after = append(after, days)
			}
		}
		if len(after) == 0 {
			_, err := tx.Exec(ctx, `UPDATE absences SET cancelled_at = $2, cancelled_by = $3::uuid, row_version = row_version + 1 WHERE absence_id = $1::uuid`, e.ID, now, e.by.UserID)
			return err
		}
		for i, sp := range after {
			sql := `
				UPDATE absences SET first_day = $2::date, last_day = $3::date, part = $4, category_id = $5::uuid, note = NULLIF($6, ''), row_version = row_version + 1,
				    sent_first_day = CASE WHEN $7 THEN $2::date ELSE sent_first_day END, sent_last_day = CASE WHEN $7 THEN $3::date ELSE sent_last_day END,
				    sent_part = CASE WHEN $7 THEN $4 ELSE sent_part END
				WHERE absence_id = $1::uuid`
			if i > 0 {
				sql = `
					INSERT INTO absences (student_id, first_day, last_day, part, sent_first_day, sent_last_day, sent_part, category_id, note, reported_by, reported_at, counts_since, request_id)
					SELECT student_id, $2::date, $3::date, $4, CASE WHEN $7 THEN $2::date ELSE sent_first_day END, CASE WHEN $7 THEN $3::date ELSE sent_last_day END,
					       CASE WHEN $7 THEN $4 ELSE sent_part END, $5::uuid, NULLIF($6, ''), reported_by, reported_at, counts_since, request_id
					FROM absences WHERE absence_id = $1::uuid`
			}
			if _, err := tx.Exec(ctx, sql, e.ID, command.ISO(sp.First), command.ISO(sp.Last), sp.Part, category, note, own); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || !e.by.office || texts(after) == e.text() {
		return d, err
	}
	// What the office changes in a family's report is in the trail, without the category and the note.
	return d, audit.Append(ctx, tx, now, audit.Entry{ActorUserID: e.by.UserID, ActorRoles: e.by.Roles, Action: audit.AbsenceChanged, SubjectKind: audit.KindStudent,
		SubjectID: e.StudentID, Field: "absence", Before: e.text(), After: texts(after), Reason: reason, Override: reason != ""})
}

// released are the half-days of the absence that are no longer among the stretches left.
func (e edit) released(left []span) func(presence.Slot) presence.Halves {
	return func(x presence.Slot) presence.Halves {
		h := halves(e.Part)
		for _, sp := range left {
			if !x.Day.Before(sp.First) && !x.Day.After(sp.Last) {
				h = h.Without(halves(sp.Part))
			}
		}
		return h
	}
}

// back is how much of the absence is left when the child is back on the day, or whether the office first has to give a reason: the days that
// are over are hers alone.
func (e edit) back(req *absencesv1.ChangeAbsenceRequest, today time.Time, reason string) (left []span, why string, warn bool, err error) {
	day, ok := command.Day(req.GetBackDay())
	if !ok || day.Before(e.First) || day.After(e.Last) {
		return nil, "", false, command.Invalid("back_day")
	}
	if day.Before(today) {
		if !e.by.office {
			return nil, "", false, command.Refused("day_past")
		}
		return e.before(day, req.GetBackAfternoon()), reason, reason == "", nil
	}
	return e.before(day, req.GetBackAfternoon()), "", false, nil
}

// ChangeAbsence shortens an absence or corrects its category and note.
func (s *Service) ChangeAbsence(ctx context.Context, req *absencesv1.ChangeAbsenceRequest) (*absencesv1.ChangeAbsenceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	reason, err := command.Text("override_reason", req.GetOverrideReason(), maxText)
	if err != nil {
		return nil, err
	}
	note, err := command.Text("note", req.GetNote(), maxText)
	if err != nil {
		return nil, err
	}
	out := &absencesv1.ChangeAbsenceResponse{}
	recall := command.Recall{
		Keep: func() proto.Message {
			return &absencesv1.ChangeAbsenceResponse{Absences: allKept(out.Absences), Freed: out.Freed, StillAbsent: out.StillAbsent}
		},
		Again: func(tx pgx.Tx, now time.Time) error { return s.allRecalled(ctx, tx, now, p, out.Absences) },
	}
	err = s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "ChangeAbsence", out, recall, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		e, err := s.begin(ctx, tx, p, req.GetAbsenceId(), req.GetVersion(), today)
		if err != nil {
			return err
		}
		category, newNote := e.CategoryID, e.Note
		if req.GetCategoryId() != "" || req.Note != nil {
			if e.ReporterID != p.UserID {
				return command.Denied("report")
			}
			if req.GetCategoryId() != "" && req.GetCategoryId() != category {
				if err := checkCategory(ctx, tx, req.GetCategoryId()); err != nil {
					return err
				}
				category = req.GetCategoryId()
			}
			if req.Note != nil {
				newNote = note
			}
			if !e.by.office && e.Last.Before(today) {
				return command.Refused("day_past") // what she said then stands (UJ-03.S73)
			}
		}
		if req.GetBackDay() == nil {
			// Another reason or note: no day changes, whatever the calendar has become since.
			if _, err := tx.Exec(ctx, `UPDATE absences SET category_id = $2::uuid, note = NULLIF($3, ''), row_version = row_version + 1 WHERE absence_id = $1::uuid`, e.ID, category, newNote); err != nil {
				return err
			}
			if err := announce(ctx, tx, now, e.StudentID, e.reach(), p.UserID); err != nil {
				return err
			}
			a, err := s.recalled(ctx, tx, now, p, &absencesv1.Absence{Id: e.ID})
			out.Absences = []*absencesv1.Absence{a}
			return err
		}
		left, why, warn, err := e.back(req, today, reason)
		if err != nil {
			return err
		}
		if warn {
			out.Warnings = []string{WarnPastDate}
			return command.ErrNothing
		}
		d, err := s.apply(ctx, tx, now, e, left, category, newNote, why)
		if err != nil {
			return err
		}
		out.Freed, out.StillAbsent = wireSpans(d.freed()), wireSpans(d.still(e.released(left)))
		out.Absences, err = s.left(ctx, tx, e, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CancelAbsence withdraws an absence from today on, or all of it for the office with a reason.
func (s *Service) CancelAbsence(ctx context.Context, req *absencesv1.CancelAbsenceRequest) (*absencesv1.CancelAbsenceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	reason, err := command.Text("override_reason", req.GetOverrideReason(), maxText)
	if err != nil {
		return nil, err
	}
	out := &absencesv1.CancelAbsenceResponse{}
	recall := command.Recall{
		Keep: func() proto.Message {
			return &absencesv1.CancelAbsenceResponse{Absences: allKept(out.Absences), Freed: out.Freed, StillAbsent: out.StillAbsent}
		},
		Again: func(tx pgx.Tx, now time.Time) error { return s.allRecalled(ctx, tx, now, p, out.Absences) },
	}
	err = s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "CancelAbsence", out, recall, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		e, err := s.begin(ctx, tx, p, req.GetAbsenceId(), req.GetVersion(), today)
		if err != nil {
			return err
		}
		from, why := today, ""
		if e.by.office && reason != "" {
			from, why = e.First, reason
		}
		if e.Last.Before(from) {
			return command.Refused("day_past")
		}
		if from.Before(e.First) {
			from = e.First
		}
		left := e.before(from, false)
		d, err := s.apply(ctx, tx, now, e, left, e.CategoryID, e.Note, why)
		if err != nil {
			return err
		}
		out.Freed, out.StillAbsent = wireSpans(d.freed()), wireSpans(d.still(e.released(left)))
		out.Absences, err = s.left(ctx, tx, e, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// left are the rows an absence has become, for whoever changed it.
func (s *Service) left(ctx context.Context, tx pgx.Tx, e edit, now time.Time) ([]*absencesv1.Absence, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.absence_id::text FROM absences a WHERE `+counts+`a.student_id = $1::uuid AND a.reported_by IS NOT DISTINCT FROM NULLIF($2, '')::uuid AND a.reported_at = $3
		  AND a.first_day >= $4::date AND a.last_day <= $5::date ORDER BY a.first_day`, e.StudentID, e.ReporterID, e.ReportedAt, command.ISO(e.First), command.ISO(e.Last))
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*absencesv1.Absence, error) {
		a := &absencesv1.Absence{}
		return a, row.Scan(&a.Id)
	})
	if err != nil {
		return nil, err
	}
	return out, s.allRecalled(ctx, tx, now, e.by.Principal, out)
}

// TakeBackReport takes a report back that waits for the secretary; what somebody else reported about the same days goes on waiting.
func (s *Service) TakeBackReport(ctx context.Context, req *absencesv1.TakeBackReportRequest) (*absencesv1.TakeBackReportResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetRequestId()) {
		return nil, command.Invalid("request_id")
	}
	out := &absencesv1.TakeBackReportResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "TakeBackReport", out, func(tx pgx.Tx, now time.Time) error {
		list, err := readReports(ctx, tx, p.UserID, `r.request_id = $2::uuid AND r.status = 'PENDING'`, req.GetRequestId())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return command.Missing("request")
		}
		// The secretary may decide in the same moment, and a restriction may be recorded: the child's lock comes first, as in a decision.
		if err := lockStudent(ctx, tx, list[0].student); err != nil {
			return err
		}
		held, err := restricted(ctx, tx, command.Today(now), list[0].span, list[0].student, p.UserID)
		if err != nil {
			return err
		}
		if held || list[0].kind != KindPast {
			return command.Refused("with_school")
		}
		ok, err := s.Requests.TakeBack(ctx, tx, now, req.GetRequestId(), p.UserID)
		if err == nil && !ok {
			err = command.Missing("request")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
