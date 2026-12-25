package health_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// Steps UJ-06.S1, S21, E21 (Go): the class teacher and the coach open card and note, a substitute the card alone; a coach's deputy, another
// teacher and everybody else neither. Without a fresh second factor nothing opens.
func TestCard_whoOpensIt(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT guardian_id, 'MOBILE', '+41790001122' FROM guardians WHERE user_id = $1::uuid`, s.user("Mirjam Keller"))
	lukas, ruth := s.as("Lukas Meier"), s.as("Ruth Ammann")
	out, err := s.card(lukas, s.leo)
	if err != nil {
		t.Fatal(err)
	}
	c := out.Card
	if c.EmergencyHint.Text != hint || allergies(c.Allergies) != "PEANUTS!" || c.SafetyFlag || !out.CanReadNote || c.Student.CoachName != "Lukas Meier" || c.Student.BirthDate == nil ||
		len(c.Contacts) != 1 || c.Contacts[0].Name != "Mirjam Keller" || strings.Join(c.Contacts[0].Phones, " ") != "+41790001122" {
		t.Errorf("the card: %+v", out)
	}
	if n, err := s.note(lukas, s.leo); err != nil || n.ParentsNote.Text != note {
		t.Errorf("the note: %+v, %v", n, err)
	}

	// Anna's coach is Ruth, her class teacher Lukas: both.
	anna := s.student("Anna", "Nussbaum")
	for _, who := range []context.Context{lukas, ruth} {
		if out, err := s.card(who, anna); err != nil || !out.CanReadNote {
			t.Errorf("Anna's card: %+v, %v", out, err)
		}
	}

	refused := func(what string) {
		t.Helper()
		// The same refusal within a minute is counted, and a look at the log writes the counts of the minute before.
		s.clock.Advance(time.Minute)
		s.list(&healthv1.ListHealthAccessRequest{})
		got := s.since(func() {
			_, err := s.card(ruth, s.leo)
			want(t, what+", card", err, codes.PermissionDenied, "student")
			_, err = s.note(ruth, s.leo)
			want(t, what+", note", err, codes.PermissionDenied, "student")
		})
		same(t, "the entries of "+what, got, "DENIED Ruth Ammann/TEACHER Leo emergency_card NO_RIGHT\nDENIED Ruth Ammann/TEACHER Leo parents_note NO_RIGHT")
	}
	refused("another teacher")
	// A coach's deputy does what the coach may during her days (issue #519), the health tier included; before and after them she reads nothing.
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_by, set_at) VALUES ($1::uuid, $2::uuid, '[2026-11-16,2026-11-20]', $1::uuid, $3)`,
		s.user("Lukas Meier"), s.user("Ruth Ammann"), s.clock.Now())
	if out, err := s.card(ruth, s.leo); err != nil || !out.CanReadNote {
		t.Errorf("the coach's deputy: %+v, %v", out, err)
	}
	s.exec(`UPDATE coach_deputies SET selected = true`)
	refused("the coach's deputy for other coachees")
	s.exec(`UPDATE coach_deputies SET selected = false, period = '[2026-11-01,2026-11-05]'`)
	refused("the coach's deputy after her days")

	// A substitute in her window reads the card, the note stays closed.
	s.away.standsIn = []string{s.leo}
	if out, err := s.card(ruth, s.leo); err != nil || out.CanReadNote || out.Card.EmergencyHint.Text != hint {
		t.Errorf("the substitute: %+v, %v", out, err)
	}
	_, err = s.note(ruth, s.leo)
	want(t, "the substitute, note", err, codes.PermissionDenied, "student")
	s.away.standsIn = nil
	refused("a substitute after her window")

	_, err = s.card(lukas, key())
	want(t, "an unknown child", err, codes.PermissionDenied, "student")
	_, err = s.card(lukas, "leo")
	want(t, "no ID", err, codes.InvalidArgument, "student_id")
	_, err = s.note(lukas, "leo")
	want(t, "no ID, note", err, codes.InvalidArgument, "student_id")

	// Ten minutes after the second factor both ask for it again, and that is no access.
	s.clock.Advance(10*time.Minute + time.Second)
	got := s.since(func() {
		_, err := s.card(lukas, s.leo)
		want(t, "the card without a fresh factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
		_, err = s.note(lukas, s.leo)
		want(t, "the note without a fresh factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	})
	same(t, "the entries without a fresh factor", got, "")
	_, err = s.card(session.WithPrincipal(context.Background(), session.Principal{UserID: s.user("Lukas Meier"), SessionID: key(), Roles: authz.RoleTeacher}), s.leo)
	want(t, "an ended session", err, codes.Unauthenticated, "")
	s.valid()
}

// After the last school day nobody is the class teacher or coach of anyone, and no card opens; the family's page stays.
func TestCard_inTheSummer(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	lukas := s.as("Lukas Meier")
	s.clock.Set(time.Date(2027, 7, 5, 9, 0, 0, 0, clock.Zurich))
	s.exec(`UPDATE auth_sessions SET second_factor_at = $1`, s.clock.Now())
	_, err := s.card(lukas, s.leo)
	want(t, "a card in July", err, codes.PermissionDenied, "student")
	_, err = s.emergency(lukas, key(), s.leo)
	want(t, "Notfall in July", err, codes.PermissionDenied, "not_on_duty")
	list, err := s.svc.ListEmergencyCards(lukas, &healthv1.ListEmergencyCardsRequest{})
	if err != nil || len(list.Rows) != 0 || list.OnDuty {
		t.Errorf("the list in July: %+v, %v", list, err)
	}
	if p := s.profile(s.as("Mirjam Keller"), s.leo); p.EmergencyHint.Text != hint || p.Student.ClassName != "" {
		t.Errorf("the page in July: %+v", p)
	}
}

// The teacher's list: her class, her coachees and those she stands in for, with the allergies and nothing of the health tier.
func TestListEmergencyCards(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	s.away.standsIn = []string{s.student("Lia", "Bachmann")}
	before := s.entries()
	list, err := s.svc.ListEmergencyCards(s.as("Lukas Meier"), &healthv1.ListEmergencyCardsRequest{})
	if err != nil || !list.OnDuty {
		t.Fatalf("Lukas: %+v, %v", list, err)
	}
	rows := map[string]*healthv1.EmergencyCardRow{}
	for _, r := range list.Rows {
		rows[r.Student.FirstName+" "+r.Student.LastName] = r
	}
	if leo := rows["Leo Keller"]; leo == nil || !leo.OwnClass || !leo.Coachee || leo.Substitute || allergies(leo.Allergies) != "PEANUTS!" {
		t.Errorf("Leo: %+v", leo)
	}
	if anna := rows["Anna Nussbaum"]; anna == nil || !anna.OwnClass || anna.Coachee {
		t.Errorf("Anna, his class but not his coachee: %+v", anna)
	}
	if finn := rows["Finn Gerber"]; finn == nil || finn.OwnClass || !finn.Coachee {
		t.Errorf("Finn, his coachee in another class: %+v", finn)
	}
	if rows["Ben Aeschlimann"] != nil || rows["Lia Bachmann"] != nil {
		t.Error("children he has nothing to do with")
	}
	list, err = s.svc.ListEmergencyCards(s.as("Ruth Ammann"), &healthv1.ListEmergencyCardsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range list.Rows {
		found = found || (r.Student.FirstName == "Lia" && r.Substitute)
	}
	if !found {
		t.Errorf("Ruth stands in for Lia: %+v", list.Rows)
	}
	same(t, "a list is no access", s.entries(), before)
}

// The student's page: the allergies for every teacher of the student and the office, and what the reader may open.
func TestGetHealthSummary(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	before := s.entries()
	get := func(who string) (*healthv1.GetHealthSummaryResponse, error) {
		return s.svc.GetHealthSummary(s.as(who), &healthv1.GetHealthSummaryRequest{StudentId: s.leo})
	}
	for who, may := range map[string][2]bool{"Lukas Meier": {true, false}, "Karin Tobler": {false, true}, "Andrea Brunner": {false, false}} {
		if got, err := get(who); err != nil || allergies(got.Allergies) != "PEANUTS!" || got.CanOpenCard != may[0] || got.CanReadSingleCase != may[1] {
			t.Errorf("%s: %+v, %v", who, got, err)
		}
	}
	_, err := get("Simon Hunziker")
	want(t, "a teacher who does not teach Leo", err, codes.PermissionDenied, "student")
	s.away.teaches = []string{s.leo}
	if got, err := get("Simon Hunziker"); err != nil || allergies(got.Allergies) != "PEANUTS!" || got.CanOpenCard {
		t.Errorf("a teacher of one of Leo's lessons: %+v, %v", got, err)
	}
	_, err = s.svc.GetHealthSummary(s.as("Karin Tobler"), &healthv1.GetHealthSummaryRequest{StudentId: key()})
	want(t, "an unknown child", err, codes.PermissionDenied, "student")
	_, err = s.svc.GetHealthSummary(s.as("Karin Tobler"), &healthv1.GetHealthSummaryRequest{})
	want(t, "no child", err, codes.InvalidArgument, "student_id")
	same(t, "the allergies are no health tier", s.entries(), before)
}

// Step UJ-06.S27 (Go): the school admin reads in a single case, with a reason that stands in the log and a fresh second factor.
func TestSingleCase(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	karin := s.as("Karin Tobler")
	read := func(student, reason string) (*healthv1.ReadHealthInSingleCaseResponse, error) {
		return s.svc.ReadHealthInSingleCase(karin, &healthv1.ReadHealthInSingleCaseRequest{StudentId: student, Reason: reason})
	}
	got := s.since(func() {
		for _, reason := range []string{"", "  ", strings.Repeat("x", 201)} {
			_, err := read(s.leo, reason)
			want(t, "without a reason", err, codes.InvalidArgument, "reason")
		}
		_, err := read(key(), "Gespräch")
		want(t, "an unknown child", err, codes.NotFound, "student")
		_, err = read("leo", "Gespräch")
		want(t, "no ID", err, codes.InvalidArgument, "student_id")
	})
	same(t, "nothing was read", got, "")
	got = s.since(func() {
		out, err := read(s.leo, " Gespräch mit dem Rettungsdienst ")
		if err != nil || out.EmergencyHint.Text != hint || out.ParentsNote.Text != note || allergies(out.Allergies) != "PEANUTS!" || out.Student.FirstName != "Leo" {
			t.Fatalf("the single case: %+v, %v", out, err)
		}
	})
	same(t, "the entry", got, "READ Karin Tobler/SCHOOL_ADMIN Leo health_profile,emergency_hint,parents_note SINGLE_CASE Gespräch mit dem Rettungsdienst")
	s.clock.Advance(11 * time.Minute)
	_, err := read(s.leo, "Nochmals")
	want(t, "after ten minutes", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	if n := s.text(`SELECT count(*)::text FROM notifications`); n != "0" {
		t.Errorf("%s people were told", n)
	}
}

// Steps UJ-06.S60 and E60 (Go): *Notfall* opens any child's card for a teacher on duty without a second factor; the school admins and the
// guardians are told once, without a health detail; the log holds her name.
func TestEmergency(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.filled()
	simon := s.as("Simon Hunziker")
	s.clock.Advance(2 * time.Hour) // his second factor is old: nobody asks for it
	names, err := s.svc.ListStudentsInEmergency(simon, &healthv1.ListStudentsInEmergencyRequest{})
	if err != nil || len(names.Students) != 55 {
		t.Fatalf("the children at school: %d, %v", len(names.GetStudents()), err)
	}
	k := key()
	got := s.since(func() {
		for range 2 {
			out, err := s.emergency(simon, k, s.leo)
			if err != nil || out.Card.EmergencyHint.Text != hint || strings.Join(out.ToldNames, ",") != "Mirjam Keller" {
				t.Fatalf("the card: %+v, %v", out, err)
			}
		}
	})
	entry := "READ Simon Hunziker/TEACHER Leo emergency_card,emergency_hint EMERGENCY"
	same(t, "the entries", got, entry+"\n"+entry)
	same(t, "told, once each", s.told("health.emergency")+" | "+s.told("health.emergency_family"), "Karin Tobler | Mirjam Keller")

	// The key never opens a card silently: for another child or in other hands it is refused, and an hour later the people are told again.
	_, err = s.emergency(simon, k, s.nora)
	want(t, "the key of Leo's card for Nora", err, codes.InvalidArgument, "idempotency_key")
	_, err = s.emergency(s.as("Petra Lang"), k, s.leo)
	want(t, "the key in other hands", err, codes.InvalidArgument, "idempotency_key")
	notices := func() string {
		return s.text(`SELECT count(*)::text FROM notifications WHERE kind = 'health.emergency_family'`)
	}
	s.clock.Advance(59 * time.Minute)
	if _, err := s.emergency(simon, k, s.leo); err != nil || notices() != "1" {
		t.Errorf("within the hour: %v, %s notices", err, notices())
	}
	s.clock.Advance(time.Minute)
	if _, err := s.emergency(simon, k, s.leo); err != nil || notices() != "2" {
		t.Errorf("an hour later: %v, %s notices", err, notices())
	}

	// A child without the consent: the contacts, and that nothing is there.
	if out, err := s.emergency(simon, key(), s.nora); err != nil || out.Card.EmergencyHint.Text != "" || len(out.Card.Allergies) != 0 || len(out.Card.Contacts) != 1 {
		t.Errorf("a child without the consent: %+v, %v", out, err)
	}
	// A child who is reported absent for the whole day is not at school; a guardian without custody is not told.
	s.away.absent = []string{s.leo}
	got = s.since(func() {
		_, err := s.emergency(simon, key(), s.leo)
		want(t, "an absent child", err, codes.PermissionDenied, "student")
	})
	same(t, "the refusal", got, "DENIED Simon Hunziker/TEACHER Leo emergency_card NO_RIGHT")
	mael := s.student("Mael", "Wyss")
	// Whoever cannot read the notice (not invited, invited but never signed in, locked) is not named as told but as somebody to call, also when the
	// key comes again.
	for _, status := range []string{"NOT_INVITED", "INVITED", "LOCKED"} {
		s.exec(`UPDATE users SET status = $2 WHERE user_id = $1::uuid`, s.user("Reto Wyss"), status)
		again := key()
		for range 2 {
			if out, err := s.emergency(simon, again, mael); err != nil || strings.Join(out.ToldNames, ",") != "Sandra Wyss" || strings.Join(out.CallNames, ",") != "Reto Wyss" || !out.SchoolAdminsTold {
				t.Errorf("Mael's card, Reto %s: told %v, call %v, %t, %v", status, out.GetToldNames(), out.GetCallNames(), out.GetSchoolAdminsTold(), err)
			}
		}
	}
	s.exec(`UPDATE users SET status = 'NOT_INVITED' WHERE user_id = ANY($1::uuid[])`, []string{s.user("Sandra Wyss"), s.user("Karin Tobler")})
	if out, err := s.emergency(simon, key(), mael); err != nil || len(out.ToldNames) != 0 || len(out.CallNames) != 2 || out.SchoolAdminsTold {
		t.Errorf("nobody was told: %v %t, %v", out.GetToldNames(), out.GetSchoolAdminsTold(), err)
	}
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = ANY($1::uuid[])`, []string{s.user("Reto Wyss"), s.user("Sandra Wyss"), s.user("Karin Tobler")})
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, mael, s.user("Reto Wyss"))
	his := func() string {
		return s.text(`SELECT count(*)::text FROM notifications WHERE kind = 'health.emergency_family' AND user_id = $1::uuid`, s.user("Reto Wyss"))
	}
	before := his()
	if out, err := s.emergency(simon, key(), mael); err != nil || strings.Join(out.ToldNames, ",") != "Sandra Wyss" || len(out.CallNames) != 0 || his() != before {
		t.Errorf("Mael's card told %v, %v", out.GetToldNames(), err)
	}

	// On a Saturday nobody is on duty.
	s.clock.Set(time.Date(2026, 11, 21, 10, 0, 0, 0, clock.Zurich))
	_, err = s.emergency(simon, key(), mael)
	want(t, "on a Saturday", err, codes.PermissionDenied, "not_on_duty")
	_, err = s.svc.ListStudentsInEmergency(simon, &healthv1.ListStudentsInEmergencyRequest{})
	want(t, "the list on a Saturday", err, codes.PermissionDenied, "not_on_duty")
	_, err = s.emergency(simon, key(), "leo")
	want(t, "no ID", err, codes.InvalidArgument, "student_id")
	_, err = s.emergency(simon, "", mael)
	want(t, "no key", err, codes.InvalidArgument, "idempotency_key")
	s.valid()
}
