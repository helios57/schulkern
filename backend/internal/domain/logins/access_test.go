package logins_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
)

// Who may open whose logins when (REQ-CUST-GOV-060; UJ-17.S132, S133, E130, E131, E133): person × child × time. The columns are Norah, Jonas, Leo and
// Mael, rw to read and change, r to read, - nothing. Each cell is asked of the list, of the page of the child and of the call that uncovers a password,
// and all agree.
//
// @UJ-17.E131
func TestRights_personChildTime(t *testing.T) {
	type row struct{ person, rights string }
	deputy := func(period string) func(s *site) {
		return func(s *site) {
			s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, $3::text::daterange, '2026-11-01')`,
				s.person("Lukas Meier"), s.person("Daniel Ryser"), period)
		}
	}
	for _, c := range []struct {
		name string
		do   func(s *site)
		want []row
	}{
		{"while the epoch runs", func(*site) {}, []row{
			{"Karin Tobler", "rw rw rw rw"}, {"Andrea Brunner", "rw rw rw rw"}, // the office
			{"Lukas Meier", "rw rw rw rw"},                         // the coach of all four
			{"Petra Lang", "- r - -"}, {"Daniel Ryser", "- - - -"}, // she teaches Jonas, he none of them
			{"Nora Keller", "r - - -"}, {"Jonas Flury", "- r - -"},
			{"Mirjam Keller", "r - r -"}, {"Cornelia Flury", "- r - -"}, {"Reto Wyss", "- - - r"}, {"Sandra Wyss", "- - - r"},
			{"Marc Bühler", "- - - -"}, {"Elena Rossi", "- - - -"}}},
		{"on the last day of the epoch", func(s *site) { s.at(2026, 12, 18) }, []row{{"Petra Lang", "- r - -"}, {"Lukas Meier", "rw rw rw rw"}}},
		{"on the day after the epoch", func(s *site) { s.at(2026, 12, 19) }, []row{{"Petra Lang", "- - - -"}, {"Lukas Meier", "rw rw rw rw"}}},
		{"another coach for Leo", func(s *site) {
			s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, s.leo, s.person("Daniel Ryser"))
		}, []row{{"Lukas Meier", "rw rw - rw"}, {"Daniel Ryser", "- - rw -"}}},
		{"a deputy during her days", deputy("[2026-11-18,2026-11-19)"), []row{{"Daniel Ryser", "rw rw rw rw"}}},
		{"a deputy after her days", deputy("[2026-11-17,2026-11-18)"), []row{{"Daniel Ryser", "- - - -"}}},
		{"a guardian without custody, one for information only", func(s *site) {
			s.exec(`UPDATE student_guardians sg SET custody = false FROM guardians g WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`, s.person("Reto Wyss"))
			s.exec(`UPDATE student_guardians sg SET info_only = true FROM guardians g WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`, s.person("Sandra Wyss"))
		}, []row{{"Reto Wyss", "- - - -"}, {"Sandra Wyss", "- - - -"}}},
		{"a pickup restriction, also a coming one", func(s *site) {
			s.restrict("Reto Wyss", "[2026-11-01,)")
			s.restrict("Sandra Wyss", "[2027-02-01,2027-03-01)")
		}, []row{{"Reto Wyss", "- - - -"}, {"Sandra Wyss", "- - - -"}}},
		// The same for whoever is no guardian: what a person is at the school opens nothing a restriction keeps from her.
		{"a restriction against the staff", func(s *site) {
			deputy("[2026-11-18,2026-11-19)")(s)
			s.bar("Karin Tobler", s.nora, "[2026-11-01,)")
			s.bar("Andrea Brunner", s.leo, "[2027-02-01,)")
			s.bar("Lukas Meier", s.mael, "[2026-11-01,)")
			s.bar("Daniel Ryser", s.leo, "[2026-11-01,)")
			s.bar("Petra Lang", s.jonas, "[2026-11-01,)")
		}, []row{{"Karin Tobler", "- rw rw rw"}, {"Andrea Brunner", "rw rw - rw"}, {"Lukas Meier", "rw rw rw -"}, {"Daniel Ryser", "rw rw - rw"}, {"Petra Lang", "- - - -"},
			{"Reto Wyss", "- - - r"}}},
		{"a restriction against the staff that is over", func(s *site) { s.bar("Lukas Meier", s.mael, "[2026-11-01,2026-11-18)") }, []row{{"Lukas Meier", "rw rw rw rw"}}},
		{"a pickup restriction that is over", func(s *site) { s.restrict("Reto Wyss", "[2026-11-01,2026-11-18)") }, []row{{"Reto Wyss", "- - - r"}, {"Sandra Wyss", "- - - r"}}},
		// Whoever works at the school reads about her own child what she reads as its guardian: without custody nothing, with it nothing to change.
		{"an own child of the staff", func(s *site) {
			s.link("Lukas Meier", s.leo, true)
			s.link("Andrea Brunner", s.nora, true)
			s.link("Petra Lang", s.jonas, false)
		}, []row{{"Lukas Meier", "rw rw r rw"}, {"Andrea Brunner", "r rw rw rw"}, {"Petra Lang", "- - - -"}}},
		{"a link that ended", func(s *site) {
			s.exec(`UPDATE student_guardians sg SET valid_period = daterange(lower(valid_period), '2026-11-18') FROM guardians g
				WHERE g.guardian_id = sg.guardian_id AND g.user_id = $1::uuid`, s.person("Mirjam Keller"))
		}, []row{{"Mirjam Keller", "- - - -"}}},
		{"Jonas left yesterday", func(s *site) { s.leaves(s.jonas, "2026-11-18") }, []row{
			{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "rw - rw rw"}, {"Petra Lang", "- - - -"}, {"Jonas Flury", "- r - -"}, {"Cornelia Flury", "- r - -"}}},
		{"Jonas left 29 days ago", func(s *site) { s.leaves(s.jonas, "2026-10-20") }, []row{{"Karin Tobler", "rw rw rw rw"}, {"Cornelia Flury", "- r - -"}}},
		{"Jonas left 30 days ago", func(s *site) { s.leaves(s.jonas, "2026-10-19") }, []row{{"Karin Tobler", "rw - rw rw"}, {"Cornelia Flury", "- - - -"}}},
		// The school year ends on 2 July: nobody has left because of it.
		{"in the summer, before the new classes", func(s *site) { s.at(2027, 8, 10) }, []row{
			{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "rw rw rw rw"}, {"Mirjam Keller", "r - r -"}, {"Daniel Ryser", "- - - -"}}},
		{"in the summer, with the new classes", func(s *site) { s.nextYear(s.nora, s.leo, s.mael); s.at(2027, 8, 10) }, []row{
			{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "rw rw rw rw"}, {"Nora Keller", "r - - -"}}},
		{"in the summer, with a new year without classes", func(s *site) { s.nextYear(); s.at(2027, 9, 20) }, []row{{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "rw rw rw rw"}}},
		{"after a year that was made longer", func(s *site) { s.yearEnds("2027-07-17"); s.at(2027, 7, 10) }, []row{{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "rw rw rw rw"}, {"Nora Keller", "r - - -"}}},
		{"90 days after the year, without a next one", func(s *site) { s.at(2027, 9, 30) }, []row{{"Lukas Meier", "rw rw rw rw"}}},
		{"91 days after it", func(s *site) { s.at(2027, 10, 1) }, []row{{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "- - - -"}}},
		{"120 days after it", func(s *site) { s.at(2027, 10, 30) }, []row{{"Karin Tobler", "rw rw rw rw"}}},
		{"121 days after it", func(s *site) { s.at(2027, 10, 31) }, []row{{"Karin Tobler", "- - - -"}}},
		{"on the first day of the new year, without Jonas", func(s *site) { s.nextYear(s.nora, s.leo, s.mael); s.at(2027, 8, 17) }, []row{
			{"Karin Tobler", "rw rw rw rw"}, {"Lukas Meier", "rw - rw rw"}}},
		{"30 days into the new year, without Jonas", func(s *site) { s.nextYear(s.nora, s.leo, s.mael); s.at(2027, 9, 16) }, []row{{"Karin Tobler", "rw - rw rw"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSite(t)
			s.ok(s.save(s.as("Karin Tobler"), s.mael, s.account, set(s.covered2, "Neu-1"))) // so every cell can be asked for
			c.do(s)
			for _, r := range c.want {
				ctx := s.as(r.person)
				same(t, r.person, s.may(ctx), r.rights)
				for i, id := range []string{s.nora, s.jonas, s.leo, s.mael} {
					code := codes.OK
					if strings.Fields(r.rights)[i] == "-" {
						code = codes.PermissionDenied
					}
					_, err := s.reveal(ctx, id, s.account)
					want(t, r.person+" uncovers", err, code, "")
					_, err = s.svc.GetStudentLogins(ctx, &loginsv1.GetStudentLoginsRequest{StudentId: id})
					want(t, r.person+" opens", err, code, "")
				}
			}
		})
	}
}

// A teacher who is a mother reads her own child as a mother in that view, and as a teacher only whom she teaches.
func TestRights_inAView(t *testing.T) {
	s := newSite(t)
	s.link("Petra Lang", s.leo, true)
	ctx := s.as("Petra Lang")
	for view, rights := range map[corev1.Role]string{corev1.Role_ROLE_TEACHER: "- r - -", corev1.Role_ROLE_GUARDIAN: "- - r -", corev1.Role_ROLE_UNSPECIFIED: "- r r -"} {
		in, err := session.WithView(ctx, &loginsv1.ListLoginsRequest{View: view})
		s.ok(err)
		same(t, view.String(), s.may(in), rights)
	}
	_, err := s.svc.PrintLogins(ctx, &loginsv1.PrintLoginsRequest{StudentId: s.leo})
	want(t, "she prints nothing as a mother", err, codes.PermissionDenied, "student")
}

// UJ-17.S132, S133: what the pages show before anybody uncovers something, and what identifies the child for the staff alone.
func TestReads_coveredUntilUncovered(t *testing.T) {
	s := newSite(t)
	x := logins.Example
	out, err := s.svc.GetStudentLogins(s.as("Lukas Meier"), &loginsv1.GetStudentLoginsRequest{StudentId: s.nora})
	s.ok(err)
	if len(out.Logins) != 2 || !out.CanPrint || !out.Student.Writable || out.BirthDate == nil || out.Email == "" {
		t.Fatalf("Nora for her coach: %v", out)
	}
	same(t, "the first service", out.Logins[0].Service.Name+" "+out.Logins[0].Service.Address+" "+texts(out.Logins[0].Values),
		x.Account+" "+x.AccountAddress+" Benutzername=nora.keller Passwort=(stored)")
	same(t, "the second", texts(out.Logins[1].Values), "Benutzername=Nörli08 Passwort=(stored) Benutzername ohne Umlaute=Noerli08")
	s.exec(`UPDATE students SET mobile = '+41790001122' WHERE student_id = $1::uuid`, s.nora)
	out, err = s.svc.GetStudentLogins(s.as("Karin Tobler"), &loginsv1.GetStudentLoginsRequest{StudentId: s.nora})
	if s.ok(err); out.Mobile != "+41790001122" {
		t.Errorf("the number: %q", out.Mobile)
	}
	out, err = s.svc.GetStudentLogins(s.as("Petra Lang"), &loginsv1.GetStudentLoginsRequest{StudentId: s.jonas})
	if s.ok(err); out.Student.Writable || !out.CanPrint || out.BirthDate == nil {
		t.Errorf("Jonas for somebody who teaches him: %v", out)
	}
	for _, who := range []string{"Nora Keller", "Mirjam Keller"} {
		out, err = s.svc.GetStudentLogins(s.as(who), &loginsv1.GetStudentLoginsRequest{StudentId: s.nora})
		if s.ok(err); len(out.Logins) != 2 || out.CanPrint || out.Student.Writable || out.BirthDate != nil || out.Email != "" || out.Mobile != "" {
			t.Errorf("Nora for %s: %v", who, out)
		}
	}
	// The list says how much is stored: Nora both, Leo the one that holds for his level, Mael nothing.
	list, err := s.svc.ListLogins(s.as("Karin Tobler"), &loginsv1.ListLoginsRequest{})
	s.ok(err)
	states := map[string]string{}
	for _, c := range list.Students {
		for _, l := range c.Logins {
			states[c.Id] += strings.TrimPrefix(l.State.String(), "LOGIN_STATE_") + " "
		}
	}
	same(t, "the states", states[s.nora]+"|"+states[s.leo]+"|"+states[s.mael], "FULL FULL |FULL |EMPTY ")
	if !list.CanPrintClass || !list.CanEditServices || len(list.Services) != 2 || len(list.Levels) == 0 || len(list.Students) != 55 {
		t.Errorf("the list of the school admin: %d children, %v", len(list.Students), list.Services)
	}
	list, err = s.svc.ListLogins(s.as("Petra Lang"), &loginsv1.ListLoginsRequest{})
	if s.ok(err); list.CanPrintClass || list.CanEditServices || len(list.Students) != 55 {
		t.Errorf("the list of a teacher: %d children", len(list.Students))
	}
	same(t, "nothing of it is an uncovering", s.entries(), "")
}

// UJ-17.S132, E134: uncovering needs a second factor, or for somebody without one a sign-in, of the last ten minutes; every one is one entry.
func TestReveal_confirmedAndLogged(t *testing.T) {
	s := newSite(t)
	for _, c := range []struct {
		person string
		ago    time.Duration
		answer string
	}{
		{"Lukas Meier", 10 * time.Minute, ""}, {"Lukas Meier", 10*time.Minute + time.Second, auth.StepUpRequired},
		{"Nora Keller", 10 * time.Minute, ""}, {"Nora Keller", 10*time.Minute + time.Second, auth.SignInAgainRequired},
		{"Mirjam Keller", 10 * time.Minute, ""}, {"Mirjam Keller", time.Hour, auth.SignInAgainRequired},
	} {
		got, err := s.reveal(s.since(c.person, c.ago), s.nora, s.account)
		if c.answer != "" {
			want(t, c.person, err, codes.FailedPrecondition, c.answer)
			continue
		}
		s.ok(err)
		same(t, c.person, got, "Passwort="+logins.Example.Nora.Covered)
	}
	logged := "VIEWED Lukas Meier/TEACHER Norah Lernplattform\nVIEWED Nora Keller/STUDENT_OS Norah Lernplattform\nVIEWED Mirjam Keller/GUARDIAN Norah Lernplattform"
	same(t, "the log", s.entries(), logged)

	// Whoever may not look is told so before anybody asks for a code; an API key has no session and so no second factor.
	_, err := s.reveal(s.since("Petra Lang", time.Hour), s.nora, s.account)
	want(t, "a teacher who does not teach her", err, codes.PermissionDenied, "student")
	p, _ := session.PrincipalFrom(s.as("Karin Tobler"))
	p.SessionID, p.APIKeyID = "", key()
	_, err = s.reveal(session.WithPrincipal(context.Background(), p), s.nora, s.account)
	want(t, "an API key", err, codes.FailedPrecondition, auth.StepUpRequired)
	p.SessionID, p.APIKeyID = key(), ""
	_, err = s.reveal(session.WithPrincipal(context.Background(), p), s.nora, s.account)
	want(t, "a session that ended", err, codes.Unauthenticated, "")
	ctx := s.as("Karin Tobler")
	for _, c := range []struct {
		student, service string
		code             codes.Code
		message          string
	}{{"x", s.account, codes.InvalidArgument, "student_id"}, {s.nora, "x", codes.InvalidArgument, "service_id"}, {key(), s.account, codes.PermissionDenied, "student"},
		{s.nora, key(), codes.NotFound, "login"}, {s.mael, s.account, codes.NotFound, "login"}} {
		_, err := s.reveal(ctx, c.student, c.service)
		want(t, c.message, err, c.code, c.message)
	}
	same(t, "a refused call is no uncovering", s.entries(), logged)

	nobody := context.Background()
	_, err = s.svc.ListLogins(nobody, nil)
	want(t, "nobody", err, codes.Unauthenticated, "")
	_, err = s.reveal(nobody, s.nora, s.account)
	want(t, "nobody", err, codes.Unauthenticated, "")
	_, err = s.svc.GetStudentLogins(nobody, nil)
	want(t, "nobody", err, codes.Unauthenticated, "")
	_, err = s.svc.GetStudentLogins(ctx, &loginsv1.GetStudentLoginsRequest{StudentId: "x"})
	want(t, "no ID", err, codes.InvalidArgument, "student_id")
}

// A demo visitor signs in with one click as a persona that everybody shares, so she is not asked to sign in again (REQ-TECH-QA-012).
func TestReveal_demoIsNotAskedAgain(t *testing.T) {
	s := newSite(t)
	ctx := s.since("Mirjam Keller", time.Hour)
	p, _ := session.PrincipalFrom(ctx)
	s.exec(`UPDATE auth_sessions SET method = 'DEMO' WHERE session_id = $1::uuid`, p.SessionID)
	_, err := s.reveal(ctx, s.nora, s.account)
	s.ok(err)
}
