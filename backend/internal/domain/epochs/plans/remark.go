package plans

import (
	"context"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The coach's remark on the report of an epoch (slice 2G.3; REQ-CUST-ACAD-019; UJ-16.S16, S76, E9; PROFILES §3, *Epoch and year reports* and
// *Changes and who is informed*): written by the student's coach, the coach's deputy during her period or the school admin once the epoch has
// started, read with the report. The student and her guardians with custody or academic view are told.

// KindCoachRemark tells the family of a remark (subject the student, related the epoch, Params.Before the epoch's number); KindCoachRemarkGone
// that it was taken away.
const (
	KindCoachRemark     = "epochs.coach_remark"
	KindCoachRemarkGone = "epochs.coach_remark_removed"
)

// MaxRemark is the most characters a remark holds.
const MaxRemark = 500

// SetCoachRemark writes, changes or (with an empty text) removes the remark. See the contract in coach.proto.
func (c *CoachService) SetCoachRemark(ctx context.Context, req *epochsv1.SetCoachRemarkRequest) (*epochsv1.SetCoachRemarkResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(req.GetText())
	if utf8.RuneCountInString(text) > MaxRemark {
		return nil, status.Error(codes.InvalidArgument, "text")
	}
	if !isUUID(req.GetEpochId()) {
		return nil, status.Error(codes.InvalidArgument, "epoch_id")
	}
	out := &epochsv1.SetCoachRemarkResponse{}
	err = c.s.command(ctx, p, req.GetIdempotencyKey(), "SetCoachRemark", out, func(tx pgx.Tx, now time.Time) error {
		student := req.GetStudentId()
		if !isUUID(student) {
			return status.Error(codes.InvalidArgument, "student_id")
		}
		e, err := epochByID(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		// In the summer, when nobody is enrolled, the coach at the end of the school year still writes; a deputy only during her own period.
		day, err := catalog.SchoolDay(ctx, tx, catalog.Day(now))
		if err != nil {
			return err
		}
		if _, _, err := c.coachee(ctx, tx, p, day, now, student); err != nil {
			return err
		}
		if e.First.After(catalog.Day(now)) {
			return status.Error(codes.FailedPrecondition, "not_started")
		}
		var here bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND active_period && daterange($2::date, $3::date, '[]'))`,
			student, e.First.Format(time.DateOnly), e.Last.Format(time.DateOnly)).Scan(&here); err != nil {
			return err
		}
		if !here {
			return status.Error(codes.FailedPrecondition, "not_enrolled")
		}
		modes, err := evaluation.ModesIn(ctx, tx, now, e, student)
		if err != nil {
			return err
		}
		if modes.Feedback(student) {
			return status.Error(codes.FailedPrecondition, "feedback_level")
		}
		// planFor locks the plan or makes it for a student without one, so two writers follow one after the other.
		planID, err := planFor(ctx, tx, now, student, e.ID)
		if err != nil {
			return err
		}
		var before, by string
		var at *time.Time
		if err := tx.QueryRow(ctx, `SELECT coalesce(coach_remark, ''), coalesce(coach_remark_by::text, ''), coach_remark_at FROM epoch_plans WHERE plan_id = $1::uuid FOR UPDATE`, planID).Scan(&before, &by, &at); err != nil {
			return err
		}
		if before != text {
			// Somebody else saved since the form was opened: nothing is overwritten unseen.
			if remarkVersion(before, by, at) != req.GetVersion() {
				return status.Error(codes.Aborted, "stale")
			}
			if _, err := tx.Exec(ctx, `
				UPDATE epoch_plans SET coach_remark = NULLIF($2, ''), coach_remark_by = CASE WHEN $2 <> '' THEN $3::uuid END,
				       coach_remark_at = CASE WHEN $2 <> '' THEN $4::timestamptz END, updated_at = $4, row_version = row_version + 1
				WHERE plan_id = $1::uuid`, planID, text, p.UserID, now); err != nil {
				return err
			}
			if err := c.tellRemark(ctx, tx, p.UserID, now, student, e, text != ""); err != nil {
				return err
			}
		}
		out.Remark, err = RemarkOf(ctx, tx, student, e.ID)
		return err
	})
	if err != nil {
		return nil, c.s.done("saving a remark", err)
	}
	return out, nil
}

// tellRemark tells the family (never the writer) and sends the live event to them, the coach, every teacher and the office: all of them read
// the report.
func (c *CoachService) tellRemark(ctx context.Context, tx pgx.Tx, writer string, now time.Time, student string, e catalog.Epoch, written bool) error {
	family, err := c.s.family(ctx, tx, now, student)
	if err != nil {
		return err
	}
	kind := KindCoachRemark
	if !written {
		kind = KindCoachRemarkGone
	}
	b := notify.NewBatch(writer, now)
	if _, err := b.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: e.ID,
		Params: notify.Params{Before: strconv.Itoa(e.Number)}}, family...); err != nil {
		return err
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	for _, u := range family {
		scopes = append(scopes, events.UserScope(u))
	}
	return planChanged(ctx, tx, now, scopes, student)
}

// remarkVersion is the version of a remark, a hash of its text, writer and time: two remarks saved at the same moment differ. 0 for none.
func remarkVersion(text, by string, at *time.Time) int64 {
	if at == nil {
		return 0
	}
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "%q %s %d", text, by, at.UnixMicro()) // a hash never fails
	return int64(h.Sum64() >> 1)
}

// RemarkOf reads the remark of a student's epoch; nil for none.
func RemarkOf(ctx context.Context, db catalog.DB, student, epoch string) (*epochsv1.CoachRemark, error) {
	all, err := RemarksOf(ctx, db, []string{student}, epoch)
	return all[student], err
}

// RemarksOf reads the remarks on the reports of students in an epoch, by student.
func RemarksOf(ctx context.Context, db catalog.DB, students []string, epoch string) (map[string]*epochsv1.CoachRemark, error) {
	rows, err := db.Query(ctx, `
		SELECT pl.student_id::text, pl.coach_remark, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(pl.coach_remark_by::text, ''), pl.coach_remark_at
		FROM epoch_plans pl LEFT JOIN users u ON u.user_id = pl.coach_remark_by
		WHERE pl.student_id = ANY($1::uuid[]) AND pl.epoch_id = $2::uuid AND pl.coach_remark IS NOT NULL`, students, epoch)
	if err != nil {
		return nil, err
	}
	out := map[string]*epochsv1.CoachRemark{}
	var id, text, name, by string
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &text, &name, &by, &at}, func() error {
		out[id] = &epochsv1.CoachRemark{Text: text, ByName: name, WrittenOn: catalog.DateProto(catalog.Day(at)), Version: remarkVersion(text, by, &at)}
		return nil
	})
	return out, err
}

// RemarkRenderers are the texts of the two notices; they lead to the report.
func RemarkRenderers() map[string]notify.Renderer {
	render := func(own, child i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicReport, nil), Link: "/plan/report?epoch=" + v.RelatedID}
			if v.Student == nil {
				return t
			}
			key := child
			if v.Student.Sight.Own {
				key = own
			} else {
				t.Link = "/plan/report?student=" + v.Student.ID + "&epoch=" + v.RelatedID
			}
			t.What = i18n.T(l, key, map[string]string{"student": v.Student.FirstName, "epoch": v.Params.Before})
			return t
		}}
	}
	return map[string]notify.Renderer{
		KindCoachRemark:     render(i18n.NoticeCoachRemark, i18n.NoticeCoachRemarkChild),
		KindCoachRemarkGone: render(i18n.NoticeCoachRemarkGone, i18n.NoticeCoachRemarkGoneChild),
	}
}
