package safety

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// counted are the half-days of the children from a day on; since is the day from which a late arrival is a recent one.
func counted(ctx context.Context, tx pgx.Tx, ids []string, first, since time.Time) (map[string]*safetyv1.AttendanceCount, error) {
	rows, err := tx.Query(ctx, `
		SELECT student_id::text, count(*) FILTER (WHERE result = 'REPORTED')::int, count(*) FILTER (WHERE result = 'UNREPORTED')::int, count(*) FILTER (WHERE result = 'LATE')::int,
		       count(*) FILTER (WHERE result = 'LATE' AND day > $3::date)::int
		FROM roll_call_results WHERE student_id = ANY($1::uuid[]) AND day >= $2::date GROUP BY student_id`, ids, first, since)
	if err != nil {
		return nil, err
	}
	out := map[string]*safetyv1.AttendanceCount{}
	var id string
	var reported, unreported, late, now int32
	_, err = pgx.ForEachRow(rows, []any{&id, &reported, &unreported, &late, &now}, func() error {
		out[id] = &safetyv1.AttendanceCount{Reported: reported, Unreported: unreported, Late: late, LateNow: now}
		return nil
	})
	return out, err
}

// GetAttendanceOverview is how often each child was away or late (REQ-CUST-SAFE-006): for the class teacher her class, for a coach her coachees, for the office
// every child. A child of the reader's own is not in it.
func (s *RollCalls) GetAttendanceOverview(ctx context.Context, req *safetyv1.GetAttendanceOverviewRequest) (*safetyv1.GetAttendanceOverviewResponse, error) {
	p, err := caller(ctx, authz.ActionRollCallCounts, "overview")
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetAttendanceOverviewResponse{}
	err = s.run.Read(ctx, "reading the attendance overview", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		here, _, err := people.WhoIsHere(ctx, tx, today)
		if err != nil {
			return err
		}
		office := p.Roles&authz.Office != 0
		mine, err := people.RelationsHere(ctx, tx, here, today, p.UserID)
		if err != nil {
			return err
		}
		stood, err := s.duty.StandsInFor(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		own, err := people.OwnChildren(ctx, tx, today, p.UserID)
		if err != nil {
			return err
		}
		here = slices.DeleteFunc(here, func(c people.Pupil) bool {
			return own[c.ID] || !office && !mine.Coachees[c.ID] && !mine.ClassMembers[c.ID] && !slices.Contains(stood, c.ID)
		})
		if len(here) == 0 && !office {
			return command.Denied("overview")
		}
		for _, c := range here {
			if !slices.ContainsFunc(out.Classes, func(x *safetyv1.AttendanceClass) bool { return x.Id == c.ClassID }) {
				out.Classes = append(out.Classes, &safetyv1.AttendanceClass{Id: c.ClassID, Name: c.ClassName})
			}
		}
		slices.SortStableFunc(out.Classes, func(a, b *safetyv1.AttendanceClass) int {
			return strings.Compare(people.Sorted(a.Name), people.Sorted(b.Name))
		})
		if id := req.GetClassId(); id != "" {
			if !slices.ContainsFunc(out.Classes, func(x *safetyv1.AttendanceClass) bool { return x.Id == id }) {
				return command.Denied("overview")
			}
			here = slices.DeleteFunc(here, func(c people.Pupil) bool { return c.ClassID != id })
		}
		r, err := readRollRules(ctx, tx, "")
		if err != nil {
			return err
		}
		first, err := settings.YearBegins(ctx, tx, today)
		if err != nil {
			return err
		}
		ids := make([]string, len(here))
		for i, c := range here {
			ids[i] = c.ID
		}
		counts, err := counted(ctx, tx, ids, first, today.AddDate(0, 0, -7*r.lateWeeks))
		if err != nil {
			return err
		}
		for _, c := range here {
			n := counts[c.ID]
			if n == nil {
				n = &safetyv1.AttendanceCount{}
			}
			n.StudentId, n.Name, n.ClassName, n.Often = c.ID, c.FirstName+" "+c.LastName, c.ClassName, int(n.LateNow) >= r.lateCount
			out.Students = append(out.Students, n)
		}
		slices.SortStableFunc(out.Students, func(a, b *safetyv1.AttendanceCount) int {
			return strings.Compare(people.Sorted(a.ClassName+" "+a.Name), people.Sorted(b.ClassName+" "+b.Name))
		})
		out.Since, out.LateCount, out.LateWeeks, out.MayExport = command.WireDay(first), int32(r.lateCount), int32(r.lateWeeks), office
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ExportAttendanceOverview are the numbers of the school year per class, without anybody's name.
func (s *RollCalls) ExportAttendanceOverview(ctx context.Context, _ *safetyv1.ExportAttendanceOverviewRequest) (*safetyv1.ExportAttendanceOverviewResponse, error) {
	p, err := caller(ctx, authz.ActionRollCallExport, "overview")
	if err != nil {
		return nil, err
	}
	out := &safetyv1.ExportAttendanceOverviewResponse{}
	err = s.run.Read(ctx, "exporting the attendance overview", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		first, err := settings.YearBegins(ctx, tx, today)
		if err != nil {
			return err
		}
		look, err := lists.ReadLook(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT c.name, count(DISTINCT r.student_id)::text, count(*)::text, count(*) FILTER (WHERE r.result = 'REPORTED')::text, count(*) FILTER (WHERE r.result = 'UNREPORTED')::text,
			       count(*) FILTER (WHERE r.result = 'LATE')::text
			FROM roll_call_results r JOIN student_enrollments e ON e.student_id = r.student_id AND e.active_period @> r.day JOIN classes c USING (class_id)
			WHERE r.day >= $1::date AND r.result <> '' GROUP BY c.name ORDER BY c.name COLLATE "und-x-icu"`, first)
		if err != nil {
			return err
		}
		lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([]string, error) {
			line := make([]string, 6)
			return line, r.Scan(&line[0], &line[1], &line[2], &line[3], &line[4], &line[5])
		})
		if err != nil {
			return err
		}
		out.FileName = "anwesenheit-" + command.ISO(today) + ".csv"
		out.Data, err = adapters.WriteCSV(strings.Split(i18n.T(look.Locale, i18n.RollCallCSV, nil), ";"), lines)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
