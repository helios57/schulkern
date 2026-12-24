package comm

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// ChildCalendarService is the calendar of a child in the portal (slice 8A.7; REQ-CUST-COMM-008; UJ-04.S4): the entries of every enabled
// feature (ADR-24, CalendarSource), the same ones that stand in the iCal feed.
type ChildCalendarService struct {
	commv1.UnimplementedChildCalendarServiceServer
	*Service
}

// maxDays is the longest range a page asks for: a month with the days around it, twice.
const maxDays = 62

// GetChildCalendar reads the days of a child.
func (s ChildCalendarService) GetChildCalendar(ctx context.Context, req *commv1.GetChildCalendarRequest) (*commv1.GetChildCalendarResponse, error) {
	out := &commv1.GetChildCalendarResponse{}
	from, ok1 := parseDay(req.GetFrom())
	until, ok2 := parseDay(req.GetUntil())
	if !ok1 || !ok2 || until.Before(from) || until.Sub(from) >= maxDays*24*time.Hour {
		return nil, invalid("days")
	}
	return out, s.read(ctx, "reading the calendar of a child", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		p = p.InView(req.GetView())
		var err error
		if out.Children, err = calendarChildren(ctx, tx, p, dayOf(now)); err != nil {
			return err
		}
		out.StudentId = req.GetStudentId()
		if out.StudentId == "" {
			if len(out.Children) == 0 {
				return nil
			}
			out.StudentId = out.Children[0].Id
		}
		hers := false
		for _, c := range out.Children {
			hers = hers || c.Id == out.StudentId
		}
		if !hers {
			return denied("student")
		}
		out.Live = s.Calendar.Live()
		// Whom a pickup restriction names gets nothing about the child from the school's pages (REQ-CUST-SAFE-012); the page says whom to ask.
		held, err := people.RestrictedFor(ctx, tx, people.Days{From: dayOf(now)}, p.UserID)
		if err != nil {
			return err
		}
		if out.Withheld = held[out.StudentId]; out.Withheld {
			return nil
		}
		var locale string
		if err := tx.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&locale); err != nil {
			return err
		}
		events, err := s.Calendar.Child(ctx, tx, ical.Asked{From: from, Until: until, Today: dayOf(now), Reader: p.UserID}, out.StudentId, i18n.Parse(locale))
		if err != nil {
			return err
		}
		for _, e := range events {
			first, last := e.Start, e.End
			x := &commv1.CalendarEntry{Id: e.UID, Title: e.Summary, Place: e.Location, Kind: e.Kind}
			if !e.AllDay {
				first, last = dayOf(e.Start), dayOf(e.End)
				x.StartsAt, x.EndsAt = e.Start.In(clock.Zurich).Format("15:04"), e.End.In(clock.Zurich).Format("15:04")
			}
			x.FirstDay, x.LastDay = wireDay(&first), wireDay(&last)
			out.Entries = append(out.Entries, x)
		}
		return nil
	})
}

// calendarChildren are the children whose calendar the caller reads, by first name: herself, or every child she is linked to, also for
// information only (PROFILES §3, "View child schedule & calendar"; authz.Relations.SeesCalendarOf).
func calendarChildren(ctx context.Context, tx pgx.Tx, p session.Principal, today time.Time) ([]*commv1.CalendarChild, error) {
	ids := []string{}
	if p.Roles.Has(authz.RoleGuardian) {
		rel, err := people.Relations(ctx, tx, today, p.UserID)
		if err != nil {
			return nil, err
		}
		for id := range rel.Guardian {
			// Whom a pickup restriction names finds the child here too, and reads that the school tells it by phone.
			if rel.SeesCalendarOf(id) || rel.WhereaboutsWithheld(id) {
				ids = append(ids, id)
			}
		}
	}
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[]) OR ($2 AND user_id = $3::uuid) ORDER BY first_name, student_id`,
		ids, p.Roles.Has(authz.RoleStudentOS), p.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.CalendarChild, error) {
		c := &commv1.CalendarChild{}
		return c, r.Scan(&c.Id, &c.FirstName)
	})
}
