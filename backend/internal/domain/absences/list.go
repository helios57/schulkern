package absences

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
)

// GetFamilyAbsences reads what a guardian's page shows.
func (s *Service) GetFamilyAbsences(ctx context.Context, _ *absencesv1.GetFamilyAbsencesRequest) (*absencesv1.GetFamilyAbsencesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &absencesv1.GetFamilyAbsencesResponse{}
	err = s.run.Read(ctx, "reading a family's absences", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		if out.Categories, err = readCategories(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT phone FROM school_settings), '')`).Scan(&out.SchoolPhone); err != nil {
			return err
		}
		// Since the school year that runs, in the summer the one that ended.
		var since time.Time
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT max(lower(period)) FROM academic_years WHERE lower(period) <= $1::date), $1::date)`, command.ISO(today)).Scan(&since); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT s.student_id::text, s.first_name FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN students s USING (student_id)
			WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only
			  AND EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = s.student_id AND (upper_inf(e.active_period) OR upper(e.active_period) > $2::date))
			ORDER BY s.first_name, s.student_id`, p.UserID, command.ISO(today))
		if err != nil {
			return err
		}
		if out.Children, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*absencesv1.AbsenceChild, error) {
			c := &absencesv1.AbsenceChild{}
			return c, row.Scan(&c.StudentId, &c.FirstName)
		}); err != nil {
			return err
		}
		for _, c := range out.Children {
			next, ok, err := s.nextDay(ctx, tx, now, p.UserID, c.StudentId)
			if err != nil {
				return err
			}
			if ok {
				c.NextDay = command.WireDay(next)
			}
			if err := family(ctx, tx, now, since, p.UserID, c, out); err != nil {
				return err
			}
		}
		// The newest report first; the two parts of one that was cut in the middle, the later days first.
		slices.SortStableFunc(out.Absences, func(a, b *absencesv1.Absence) int {
			return cmp.Or(b.ReportedAt.AsTime().Compare(a.ReportedAt.AsTime()), firstDay(b).Compare(firstDay(a)))
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// nextDay is the day on which the form opens: the child's next day, but the school's for a guardian who must not learn on which half-days she comes.
func (s *Service) nextDay(ctx context.Context, tx pgx.Tx, now time.Time, user, student string) (time.Time, bool, error) {
	today := command.Today(now)
	held, err := restricted(ctx, tx, today, span{First: today, Last: today.AddDate(1, 0, 0)}, student, user)
	if err != nil {
		return today, false, err
	}
	if held {
		return presence.NextSchoolDay(ctx, tx, now)
	}
	return s.Presence.NextDay(ctx, tx, student, now)
}

// family adds the absences and the reports of one child to the answer. Of days on which a pickup restriction names the guardian she finds only
// what she sent herself, each once and as she sent it: an absence that somebody else cut in two or withdrew looks to her as if nothing had
// happened.
func family(ctx context.Context, tx pgx.Tx, now, since time.Time, user string, c *absencesv1.AbsenceChild, out *absencesv1.GetFamilyAbsencesResponse) error {
	today := command.Today(now)
	list, err := readAbsences(ctx, tx, today, `a.student_id = $2::uuid AND greatest(a.last_day, a.sent_last_day) >= $3::date
		AND (a.cancelled_at IS NULL OR (a.reported_by = $4::uuid AND a.cancelled_by IS DISTINCT FROM a.reported_by)) ORDER BY a.reported_at, a.absence_id`,
		c.StudentId, command.ISO(since), user)
	if err != nil {
		return err
	}
	var sent []absence
	for _, a := range list {
		held, err := restricted(ctx, tx, today, a.reach(), c.StudentId, user)
		if err != nil {
			return err
		}
		if held {
			// What she asked for as a request stands among the reports.
			if a.ReporterID == user && a.RequestID == "" && !slices.ContainsFunc(sent, func(b absence) bool { return a.ReportedAt.Equal(b.ReportedAt) && a.Sent == b.Sent }) {
				sent = append(sent, a)
				out.Absences = append(out.Absences, a.sent())
			}
			continue
		}
		if a.Withdrawn {
			continue
		}
		w := a.wire(a.ReporterID == user, a.ReporterID == user)
		w.ClassName, w.Changeable = "", !a.Last.Before(today)
		out.Absences = append(out.Absences, w)
	}
	reports, err := readReports(ctx, tx, user, `r.student_id = $2::uuid AND r.requested_at >= $3::date`, c.StudentId, command.ISO(since))
	if err != nil {
		return err
	}
	for _, r := range reports {
		held, err := restricted(ctx, tx, today, r.span, c.StudentId, user)
		if err != nil {
			return err
		}
		if held && r.was != "" {
			continue // it stands among her absences as she sent it: that it waits now would tell her of the restriction
		}
		// An approved report is an absence and stands among them.
		if held || r.status != override.Approved {
			out.Absences = append(out.Absences, r.wire(held))
		}
	}
	return nil
}

// ListAbsences lists the absences of a day for the teachers and the office.
func (s *Service) ListAbsences(ctx context.Context, req *absencesv1.ListAbsencesRequest) (*absencesv1.ListAbsencesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetClassId() != "" && !command.IsUUID(req.GetClassId()) {
		return nil, command.Invalid("class_id")
	}
	office := p.Roles&authz.Office != 0
	out := &absencesv1.ListAbsencesResponse{}
	err = s.run.Read(ctx, "listing the absences", func(tx pgx.Tx, now time.Time) error {
		day := command.Today(now)
		if req.GetDay() != nil {
			var ok bool
			if day, ok = command.Day(req.GetDay()); !ok {
				return command.Invalid("day")
			}
		}
		out.Day = command.WireDay(day)
		open, err := presence.SchoolDays(ctx, tx, day, day)
		if err != nil {
			return err
		}
		out.NoSchool = len(open) == 0
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT c.class_id::text, c.name FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.active_period @> $1::date ORDER BY c.name`, command.ISO(day))
		if err != nil {
			return err
		}
		if out.Classes, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*absencesv1.AbsenceClass, error) {
			c := &absencesv1.AbsenceClass{}
			return c, row.Scan(&c.Id, &c.Name)
		}); err != nil {
			return err
		}
		if out.NoSchool {
			return nil
		}
		// Only children who are at the school on that day: whoever has left is not absent.
		list, err := readAbsences(ctx, tx, day, counts+`$1::date BETWEEN a.first_day AND a.last_day AND EXISTS (
			SELECT 1 FROM student_enrollments e WHERE e.student_id = a.student_id AND e.active_period @> $1::date AND ($2 = '' OR e.class_id = NULLIF($2, '')::uuid))
			ORDER BY 7, s.last_name, s.first_name, a.reported_at`, req.GetClassId())
		if err != nil {
			return err
		}
		// Nor is a child who does not attend the reported half-day: the day sheet asks the same.
		ids := make([]string, len(list))
		for i, a := range list {
			ids[i] = a.StudentID
		}
		there, err := s.Presence.On(ctx, tx, day, ids)
		if err != nil {
			return err
		}
		list = slices.DeleteFunc(list, func(a absence) bool {
			return there[a.StudentID].AwayOn(presence.Absent).And(halves(a.Part)) == presence.None
		})
		// Whoever works here reads about her own child what she reads as a guardian: that the child is away, and why only when she said so herself.
		own, err := ownChildren(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		for _, a := range list {
			mine := a.ReporterID == p.UserID
			reads, isOwn := own[a.StudentID]
			if isOwn && !reads {
				continue
			}
			w := a.wire(mine || !isOwn, mine || office && !isOwn)
			w.Changeable = office
			out.Absences = append(out.Absences, w)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ownChildren are the own children of somebody who works here (people.OwnChildren), and for each whether she reads its absences as a guardian: with
// custody, and not for information only.
func ownChildren(ctx context.Context, db command.Querier, now time.Time, user string) (map[string]bool, error) {
	today := command.Today(now)
	own, err := people.OwnChildren(ctx, db, today, user)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	rel, err := people.GuardianRelations(ctx, db, today, user)
	if err != nil {
		return nil, err
	}
	for id := range own {
		g, linked := rel.Guardian[id]
		own[id] = linked && g.Custody && !g.InfoOnly
	}
	return own, nil
}

func firstDay(a *absencesv1.Absence) time.Time {
	d, _ := command.Day(a.FirstDay)
	return d
}
