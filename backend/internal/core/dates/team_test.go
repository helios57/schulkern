package dates_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

func (s *site) team(address, date string, add, remove []string) (int32, error) {
	out, err := s.svc.ChangeDateTeam(s.as(address), &corev1.ChangeDateTeamRequest{IdempotencyKey: key(), DateId: date, AddUserIds: add, RemoveUserIds: remove})
	return out.GetTold(), err
}

// there is who of the team is on a date, as somebody reads it.
func (s *site) there(address, year, date string) string {
	s.t.Helper()
	for _, d := range s.list(address, year).GetDates() {
		if d.GetId() == date {
			var out []string
			for _, m := range d.GetTeam() {
				out = append(out, m.GetName())
			}
			return strings.Join(out, ", ")
		}
	}
	return "no such date"
}

// Step UJ-17.E166 (Go): who enters whom on a date and who reads it: the office anybody of the staff, the staff themselves, a family nobody and nothing.
//
// @UJ-17.E166
func TestTeam_whoMay(t *testing.T) {
	s := newSite(t)
	d, _ := s.save(&corev1.SchoolDate{Title: "Startfest", KindId: s.evening, FirstDay: day("2027-06-04"), StartsAt: "17:00", Places: at(s.spielhausen, "")})
	s.exec(`INSERT INTO staff_places (user_id, site_id) SELECT user_id, $2::uuid FROM users WHERE email = $1`, lukas, s.lernwil)
	hers, his, hernew := s.user(petra), s.user(lukas), s.user(office)
	for _, c := range []struct {
		what, who, date, why string
		add, remove          []string
		code                 codes.Code
	}{
		{"a guardian herself", mirjam, d.Id, "others", []string{s.user(mirjam)}, nil, codes.PermissionDenied},
		{"a student herself", nora, d.Id, "others", []string{s.user(nora)}, nil, codes.PermissionDenied},
		{"a teacher another one", petra, d.Id, "others", []string{his}, nil, codes.PermissionDenied},
		{"a teacher another one off", petra, d.Id, "others", nil, []string{his}, codes.PermissionDenied},
		{"a teacher on a date she does not see", lukas, d.Id, "date", []string{his}, nil, codes.NotFound},
		{"nobody", office, d.Id, "user_ids", nil, nil, codes.InvalidArgument},
		{"both", office, d.Id, "user_ids", []string{his}, []string{his}, codes.InvalidArgument},
		{"no person", office, d.Id, "person", []string{"x"}, nil, codes.NotFound},
		{"no person off", office, d.Id, "person", nil, []string{"x"}, codes.NotFound},
		{"no date", office, "x", "date", []string{his}, nil, codes.NotFound},
		{"a date that is none", office, key(), "date", []string{his}, nil, codes.NotFound},
	} {
		_, err := s.team(c.who, c.date, c.add, c.remove)
		s.refused(c.what, err, c.code, c.why)
	}
	_, err := s.svc.ChangeDateTeam(context.Background(), &corev1.ChangeDateTeamRequest{DateId: d.Id, AddUserIds: []string{his}})
	s.refused("nobody signed in", err, codes.Unauthenticated, "no session")

	// The secretary enters two: each gets a notice, also Lukas, who works elsewhere and sees the date from now on.
	s.forget()
	families := func() string {
		return s.text(`SELECT count(*)::text FROM domain_events e JOIN users u ON e.scopes @> ARRAY['user:' || u.user_id] WHERE u.roles & $1 = 0`, int32(authz.StaffRoles))
	}
	before := families()
	if told, err := s.team(office, d.Id, []string{his, hers, his}, nil); err != nil || told != 2 || s.told(dates.KindEntered) != lukas+" "+petra {
		t.Fatalf("entered: %d %v, %s", told, err, s.told(dates.KindEntered))
	}
	if got := s.there(lukas, "", d.Id); got != "Lukas Meier, Petra Lang" {
		t.Errorf("Lukas reads %q", got)
	}
	if told, err := s.team(office, d.Id, []string{his}, nil); err != nil || told != 0 {
		t.Errorf("a second time: %d %v", told, err)
	}
	// Whoever is not of the staff any more is left out and named to the page; the others of the same save are entered.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, hers)
	if _, err := s.team(office, d.Id, nil, []string{hers, his}); err != nil {
		t.Fatal(err)
	}
	out, err := s.svc.ChangeDateTeam(s.as(office), &corev1.ChangeDateTeamRequest{IdempotencyKey: key(), DateId: d.Id, AddUserIds: []string{hers, his, s.user(mirjam)}})
	if err != nil || !slices.Equal(out.GetLeftOutUserIds(), []string{hers, s.user(mirjam)}) || s.there(office, "", d.Id) != "Lukas Meier" {
		t.Errorf("somebody who left: %v %v, there: %s", out, err, s.there(office, "", d.Id))
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, hers)
	if _, err := s.team(office, d.Id, []string{hers}, nil); err != nil {
		t.Fatal(err)
	}
	staff := s.list(office, "").GetStaff()
	if len(staff) < 8 || !slices.ContainsFunc(staff, func(x *corev1.DateStaff) bool { return x.UserId == his && len(x.Places) == 1 }) || len(s.list(petra, "").GetStaff()) != 0 {
		t.Errorf("the list to choose from: %v", staff)
	}
	// The families read the date and nothing of the team, in whatever capacity: also a guardian who is of the staff, in her view as a guardian.
	for _, who := range []string{mirjam, nora, sandra} {
		out := s.list(who, "")
		text := out.String()
		if strings.Contains(text, "Petra") || strings.Contains(text, hers) || strings.Contains(text, his) {
			t.Errorf("%s reads who is there: %s", who, text)
		}
	}
	both := session.WithPrincipal(context.Background(), session.Principal{UserID: s.user(mirjam), SessionID: "s", Roles: authz.RoleGuardian | authz.RoleTeacher})
	for view, want := range map[corev1.Role]int{corev1.Role_ROLE_GUARDIAN: 0, corev1.Role_ROLE_TEACHER: 2} {
		out, err := s.svc.ListSchoolDates(both, &corev1.ListSchoolDatesRequest{View: view.Enum()})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range out.Dates {
			n += len(x.Team)
		}
		if n != want {
			t.Errorf("as %s she reads %d of the team, want %d", view, n, want)
		}
	}
	_, err = s.svc.ChangeDateTeam(both, &corev1.ChangeDateTeamRequest{IdempotencyKey: key(), DateId: d.Id, AddUserIds: []string{s.user(mirjam)}, View: corev1.Role_ROLE_GUARDIAN.Enum()})
	s.refused("in her view as a guardian", err, codes.PermissionDenied, "others")
	// Nor does a calendar say it: the entry of the date is the same with a team and without one.
	q := ical.Asked{From: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)}
	entry := func() []ical.Event {
		of, err := dates.CalendarSource{Clock: s.clock}.TeacherEvents(context.Background(), s.pool, q, his)
		if err != nil {
			t.Fatal(err)
		}
		return of
	}
	if got := entry(); len(got) != 1 || got[0].Summary != "Startfest" {
		t.Errorf("the calendar of Lukas: %v", got)
	}
	// The live event of a change goes to the staff and carries nothing.
	if got := families(); got != before {
		t.Errorf("%s events for the families, before %s", got, before)
	}

	// Herself: a hint to the school admin each time, none to whoever does it; a secretary who enters herself is no exception.
	s.forget()
	for _, c := range []struct {
		who         string
		add, remove []string
		kind, to    string
	}{{petra, nil, []string{hers}, dates.KindSelfOut, karin}, {petra, []string{hers}, nil, dates.KindSelfIn, karin}, {office, []string{hernew}, nil, dates.KindSelfIn, karin},
		{karin, []string{s.user(karin)}, nil, dates.KindSelfIn, ""}, {karin, nil, []string{hers}, dates.KindTakenOff, petra}} {
		s.forget()
		if _, err := s.team(c.who, d.Id, c.add, c.remove); err != nil || s.told(c.kind) != c.to || s.text(`SELECT count(*)::text FROM notifications`) != map[bool]string{true: "0", false: "1"}[c.to == ""] {
			t.Errorf("%s %s: %v, told %q", c.who, c.kind, err, s.told(c.kind))
		}
	}
	// On a date that is over the office and the staff still say who was there; nobody hears of it.
	was, _ := s.save(&corev1.SchoolDate{Title: "Lichterfest", KindId: s.evening, FirstDay: day("2027-01-05")})
	s.forget()
	for _, c := range []struct {
		who         string
		add, remove []string
		there       string
	}{{office, []string{his, hers}, nil, "Lukas Meier, Petra Lang"}, {petra, nil, []string{hers}, "Lukas Meier"}, {petra, []string{hers}, nil, "Lukas Meier, Petra Lang"}, {office, nil, []string{hers}, "Lukas Meier"}} {
		if told, err := s.team(c.who, was.Id, c.add, c.remove); err != nil || told != 0 || s.there(lukas, "", was.Id) != c.there || s.text(`SELECT count(*)::text FROM notifications`) != "0" {
			t.Errorf("a date that is over, %s: %d told, %v, %s", c.who, told, err, s.there(lukas, "", was.Id))
		}
	}

	// Whoever leaves the school is there no more, and she can still be taken off.
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE email = $1`, lukas)
	if got := s.there(petra, "", d.Id); strings.Contains(got, "Lukas") {
		t.Errorf("after she left: %q", got)
	}
	if told, err := s.team(office, d.Id, []string{his}, nil); err != nil || told != 0 || strings.Contains(s.there(petra, "", d.Id), "Lukas") {
		t.Errorf("somebody who left is entered again: %d %v", told, err)
	}
	if _, err := s.team(office, d.Id, nil, []string{his}); err != nil {
		t.Error(err)
	}
	// A year that is over stays as it was.
	s.nextYear()
	s.clock.Set(time.Date(2027, 9, 1, 8, 0, 0, 0, time.UTC))
	_, err = s.team(office, d.Id, []string{hers}, nil)
	s.refused("a year that is over", err, codes.FailedPrecondition, "year_over")
}

// The team stays with its date: through a save, the release of a draft and of a holiday from a draft, a move, and until the date goes.
func TestTeam_staysWithTheDate(t *testing.T) {
	s := newSite(t)
	hers, his := s.user(petra), s.user(lukas)
	release := func(id string) {
		t.Helper()
		if _, err := s.svc.ReleaseSchoolDates(s.as(karin), &corev1.ReleaseSchoolDatesRequest{IdempotencyKey: key(), YearId: s.year, DateIds: []string{id}}); err != nil {
			t.Fatal(err)
		}
	}
	draft, _ := s.save(&corev1.SchoolDate{Title: "Lager", KindId: s.evening, FirstDay: day("2027-06-07"), Draft: true, Places: at(s.lernwil, "")})
	s.exec(`INSERT INTO staff_places (user_id, site_id) SELECT user_id, $2::uuid FROM users WHERE email = $1`, petra, s.spielhausen)
	s.forget()
	if told, err := s.team(office, draft.Id, []string{hers}, nil); err != nil || told != 0 {
		t.Fatalf("of a draft nobody hears: %d %v", told, err)
	}
	if told, err := s.team(office, draft.Id, []string{his}, []string{hers}); err != nil || told != 0 {
		t.Fatalf("nor that she is taken off again: %d %v", told, err)
	}
	if _, err := s.team(office, draft.Id, []string{hers}, nil); err != nil {
		t.Fatal(err)
	}
	// Whoever has left before the release hears of nothing, also when she still has an account as a mother.
	const elena = "elena.rossi@example.ch"
	gone := s.user(elena)
	if _, err := s.team(office, draft.Id, []string{gone}, nil); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE users SET roles = $2 WHERE email = $1`, elena, int32(authz.RoleGuardian))
	release(draft.Id)
	if s.told(dates.KindEntered) != lukas+" "+petra || s.there(petra, "", draft.Id) != "Lukas Meier, Petra Lang" {
		t.Errorf("released: %s, %s", s.told(dates.KindEntered), s.there(petra, "", draft.Id))
	}
	// She works in Spielhausen, but she is there: of a move she hears.
	s.forget()
	moved := s.find(draft.Id)
	moved.FirstDay, moved.LastDay = day("2027-06-08"), day("2027-06-08")
	if s.save(moved); !has(s.told(dates.KindMoved), petra) || s.there(petra, "", draft.Id) != "Lukas Meier, Petra Lang" {
		t.Errorf("moved: %s", s.told(dates.KindMoved))
	}
	// A day off from a file, first as a draft: the row moves to the holidays with its team, also when it changes a holiday that is there.
	if _, err := s.take(s.year, icsFile("s Auffahrtsferien 2027-05-13 2027-05-14"), "Auffahrtsferien"); err != nil {
		t.Fatal(err)
	}
	off := s.titled(s.year, "Auffahrtsferien")
	if _, err := s.team(office, off.Id, []string{his}, nil); err != nil {
		t.Fatal(err)
	}
	s.forget()
	release(off.Id)
	if s.there(petra, "", off.Id) != "Lukas Meier" || s.told(dates.KindEntered) != lukas {
		t.Errorf("the holiday: %s", s.there(petra, "", off.Id))
	}
	if _, err := s.take(s.year, icsFile("s Auffahrtsferien 2027-05-13 2027-05-15"), "Auffahrtsferien"); err != nil {
		t.Fatal(err)
	}
	for _, d := range s.list(karin, "").GetDates() {
		if d.Replaces == off.Id {
			if _, err := s.team(office, d.Id, []string{hers}, nil); err != nil {
				t.Fatal(err)
			}
			release(d.Id)
		}
	}
	if got := s.there(petra, "", off.Id); got != "Lukas Meier, Petra Lang" {
		t.Errorf("the changed holiday: %q", got)
	}
	s.forget()
	if _, err := s.remove(s.find(draft.Id)); err != nil || !has(s.told(dates.KindCancelled), petra) {
		t.Errorf("removed: %v, %s", err, s.told(dates.KindCancelled))
	}
	if _, err := s.remove(s.find(off.Id)); err != nil || s.text(`SELECT count(*)::text FROM school_date_team`) != "0" {
		t.Errorf("the team of a date that is gone: %v", err)
	}
	// The paper for the families says nothing of the team: it is made of the same dates with a team and without one.
	d, _ := s.save(&corev1.SchoolDate{Title: "Startfest", KindId: s.evening, FirstDay: day("2027-06-04")})
	letter := func() string {
		out, err := s.svc.GetDateLetter(s.as(office), &corev1.GetDateLetterRequest{GuardianId: s.guardian(mirjam)})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(out)
		return string(b)
	}
	before := letter()
	if _, err := s.team(office, d.Id, []string{hers}, nil); err != nil || letter() != before {
		t.Errorf("the letter knows the team: %v", err)
	}
}
