package absences

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
)

// shownWeek is the Monday of the week of a day, on a weekend of the next one.
func shownWeek(day time.Time) time.Time {
	switch w := int(day.Weekday()); w {
	case 0:
		return day.AddDate(0, 0, 1)
	case 6:
		return day.AddDate(0, 0, 2)
	default:
		return day.AddDate(0, 0, 1-w)
	}
}

// GetAbsenceWeek is the week of a site and a level at a glance (REQ-CUST-SAFE-017; UJ-09.S101): who is reported absent when, and the announced visits. Why
// somebody is absent stands on the page of the day alone.
func (s *Service) GetAbsenceWeek(ctx context.Context, req *absencesv1.GetAbsenceWeekRequest) (*absencesv1.GetAbsenceWeekResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	place := req.GetPlace()
	for _, id := range []struct{ field, id string }{{"site_id", place.GetSiteId()}, {"level_id", place.GetLevelId()}} {
		if id.id != "" && !command.IsUUID(id.id) {
			return nil, command.Invalid(id.field)
		}
	}
	out := &absencesv1.GetAbsenceWeekResponse{}
	err = s.run.Read(ctx, "reading the week of the absences", func(tx pgx.Tx, now time.Time) error {
		monday := shownWeek(command.Today(now))
		if req.GetMonday() != nil {
			var ok bool
			if monday, ok = command.Day(req.GetMonday()); !ok || monday.Weekday() != time.Monday {
				return command.Invalid("monday")
			}
		}
		out.Monday = command.WireDay(monday)
		r := lists.Reader{Now: now, Duty: s.Duty}
		seen, err := r.Enrolled(ctx, tx, lists.Viewer{UserID: p.UserID, Roles: p.Roles}, authz.ActionAbsencesRead)
		if err != nil {
			return err
		}
		if out.Head, err = r.Head(ctx, tx, p.UserID, lists.ListAbsences, seen); err != nil {
			return err
		}
		site, level := out.Head.Scope.GetSiteId(), out.Head.Scope.GetLevelId()
		if place != nil {
			site, level = place.GetSiteId(), place.GetLevelId()
		}
		own, err := ownChildren(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		times, err := settings.ReadDay(ctx, tx)
		if err != nil {
			return err
		}
		for i := range 5 {
			day := monday.AddDate(0, 0, i)
			w, err := s.weekDay(ctx, tx, now, day, site, level, own, times)
			if err != nil {
				return err
			}
			out.Days = append(out.Days, w)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) weekDay(ctx context.Context, tx pgx.Tx, now, day time.Time, site, level string, own map[string]bool, times settings.SchoolDay) (*absencesv1.AbsenceWeekDay, error) {
	w := &absencesv1.AbsenceWeekDay{Day: command.WireDay(day)}
	visits, err := onsite.VisitsOn(ctx, tx, now, day, times)
	if err != nil {
		return nil, err
	}
	for _, v := range visits {
		// A visit without a level is for the whole site.
		if site != "" && v.SiteID != site || level != "" && v.LevelID != "" && v.LevelID != level || len(v.Stays) == 0 {
			continue
		}
		w.Visits = append(w.Visits, &absencesv1.WeekVisit{Id: v.ID, Name: strings.TrimSpace(v.First + " " + v.Last), Remark: v.Remark, From: v.Stays[0].From, Until: v.Stays[len(v.Stays)-1].Until})
	}
	open, err := presence.SchoolDays(ctx, tx, day, day)
	if err != nil {
		return nil, err
	}
	if w.NoSchool = len(open) == 0; w.NoSchool {
		return w, nil
	}
	enrolled, err := people.EnrolledStudents(ctx, tx, day)
	if err != nil {
		return nil, err
	}
	enrolled = slices.DeleteFunc(enrolled, func(c people.ListedStudent) bool {
		reads, isOwn := own[c.ID]
		return site != "" && c.SiteID != site || level != "" && c.LevelID != level || isOwn && !reads
	})
	ids := make([]string, len(enrolled))
	for i, c := range enrolled {
		ids[i] = c.ID
	}
	there, err := s.Presence.On(ctx, tx, day, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range enrolled {
		if away := there[c.ID].AwayOn(presence.Absent); away != presence.None {
			w.Absent = append(w.Absent, &absencesv1.WeekAbsent{StudentId: c.ID, Name: c.FirstName + " " + c.LastName, ClassName: c.ClassName, Morning: away.Morning, Afternoon: away.Afternoon})
		}
	}
	slices.SortStableFunc(w.Absent, func(a, b *absencesv1.WeekAbsent) int {
		return strings.Compare(people.Sorted(a.Name), people.Sorted(b.Name))
	})
	return w, nil
}
