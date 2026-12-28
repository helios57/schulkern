package dates_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// heard are the kinds of the notices somebody got since the last look, without the category.
func (s *site) heard(address string) string {
	s.t.Helper()
	out := s.text(`SELECT coalesce(string_agg(split_part(kind, '.', 2), ' ' ORDER BY notification_id), '') FROM notifications WHERE user_id = $1::uuid`, s.user(address))
	s.exec(`DELETE FROM notifications WHERE user_id = $1::uuid`, s.user(address))
	return out
}

// A meeting of the view *Team* (REQ-CUST-GOV-103) is a date for those who take part alone: whoever comes in, goes out or has it at another time hears, whoever
// made the change does not.
func TestMeeting(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	bg := context.Background()
	s.exec(`DELETE FROM notifications`)
	monday := time.Date(2027, 1, 18, 0, 0, 0, 0, time.UTC)
	p := session.Principal{UserID: s.user(karin), SessionID: "s", Roles: authz.RoleSchoolAdmin}
	in := func(change func(tx pgx.Tx) error) error { return pgx.BeginFunc(bg, s.pool, change) }
	save := func(id string, d dates.Date) error {
		return in(func(tx pgx.Tx) error {
			if id == "" {
				return dates.SaveMeeting(bg, tx, p, s.clock.Now(), nil, &d)
			}
			old, err := dates.Meeting(bg, tx, id)
			if err != nil {
				return err
			}
			return dates.SaveMeeting(bg, tx, p, s.clock.Now(), &old, &d)
		})
	}
	on := func(day time.Time) (out []dates.Date) {
		t.Helper()
		out, err := dates.TeamOn(bg, s.pool, day)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	heard := func(what, k, l, q string) {
		t.Helper()
		if a, b, c := s.heard(karin), s.heard(lukas), s.heard(petra); a != k || b != l || c != q {
			t.Errorf("%s: Karin heard %q, Lukas %q, Petra %q", what, a, b, c)
		}
	}

	if err := save("", dates.Date{Title: "Absprache", First: monday, Start: "16:00", End: "16:30", Team: []string{p.UserID, s.user(lukas)}}); err != nil {
		t.Fatal(err)
	}
	heard("a new meeting", "", "entered", "")
	list := on(monday)
	if len(list) != 1 || list[0].Title != "Absprache" || list[0].Start != "16:00" || len(list[0].Team) != 2 || !list[0].Meeting || !list[0].TeamOnly {
		t.Fatalf("the meetings of the day: %+v", list)
	}
	id, tuesday := list[0].ID, monday.AddDate(0, 0, 1)
	if err := save(id, dates.Date{Title: "Absprache", First: monday, Start: "16:00", End: "16:30", Team: []string{p.UserID, s.user(lukas)}}); err != nil {
		t.Fatal(err)
	}
	heard("the same again", "", "", "")
	if err := save(id, dates.Date{Title: "Absprache", First: tuesday, Start: "15:00", Team: []string{p.UserID, s.user(lukas), s.user(petra)}}); err != nil {
		t.Fatal(err)
	}
	heard("another day with one more", "", "moved", "entered")
	if len(on(monday)) != 0 || len(on(tuesday)) != 1 {
		t.Errorf("Monday %d, Tuesday %d", len(on(monday)), len(on(tuesday)))
	}
	if err := save(id, dates.Date{Title: "Absprache", First: tuesday, Start: "15:00", Team: []string{p.UserID, s.user(petra)}}); err != nil {
		t.Fatal(err)
	}
	heard("without Lukas", "", "taken_off", "")

	for name, x := range map[string]struct {
		err  error
		code codes.Code
		says string
	}{
		"no meeting":            {save(key(), dates.Date{}), codes.NotFound, "meeting"},
		"no ID":                 {save("x", dates.Date{}), codes.NotFound, "meeting"},
		"a day in no such year": {save("", dates.Date{Title: "Absprache", First: monday.AddDate(3, 0, 0), Start: "16:00", Team: []string{p.UserID}}), codes.InvalidArgument, "date"},
	} {
		if status.Code(x.err) != x.code || !strings.Contains(x.err.Error(), x.says) {
			t.Errorf("%s: %v", name, x.err)
		}
	}

	if err := in(func(tx pgx.Tx) error {
		d, err := dates.Meeting(bg, tx, id)
		if err != nil {
			return err
		}
		return dates.RemoveMeeting(bg, tx, p, s.clock.Now(), d)
	}); err != nil {
		t.Fatal(err)
	}
	heard("removed", "", "", "cancelled")
	if n := len(on(tuesday)); n != 0 {
		t.Errorf("%d meetings after the removal", n)
	}

	// A school whose every kind is a day off has none for a meeting.
	s.exec(`UPDATE date_kinds SET day_off = true`)
	if err := save("", dates.Date{Title: "Absprache", First: monday, Start: "16:00", Team: []string{p.UserID}}); status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "no_kind") {
		t.Errorf("without a kind: %v", err)
	}
	s.pool.Close()
	if _, err := dates.TeamOn(bg, s.pool, monday); err == nil {
		t.Error("TeamOn hides a database error")
	}
}
