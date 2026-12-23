package logins_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
)

func (s *site) services() []*loginsv1.LoginServiceSettings {
	s.t.Helper()
	out, err := s.admin.ListLoginServices(s.as("Karin Tobler"), &loginsv1.ListLoginServicesRequest{})
	s.ok(err)
	return out.Services
}

func (s *site) saveService(x *loginsv1.LoginServiceSettings, removed int32) (*loginsv1.SaveLoginServiceResponse, error) {
	return s.admin.SaveLoginService(s.as("Karin Tobler"), &loginsv1.SaveLoginServiceRequest{IdempotencyKey: key(), Service: x, RemovedValues: removed})
}

func (s *site) remove(id string, children int32) error {
	_, err := s.admin.DeleteLoginService(s.as("Karin Tobler"), &loginsv1.DeleteLoginServiceRequest{IdempotencyKey: key(), ServiceId: id, Children: children})
	return err
}

func shown(x *loginsv1.LoginServiceSettings) string {
	var fields []string
	for _, f := range x.Fields {
		fields = append(fields, fmt.Sprintf("%s/%t/%d", f.Name, f.Secret, f.Filled))
	}
	return fmt.Sprintf("%s v%d %t %d %d: %s", x.Name, x.RowVersion, x.AllLevels, len(x.LevelIds), x.Children, strings.Join(fields, " "))
}

// UJ-17.S130, S136: the school admin keeps the services; a removed field and a removed service take their values along, as many as she was told.
func TestServices_keepAndRemove(t *testing.T) {
	s := newSite(t)
	list := s.services()
	same(t, "the services", shown(list[0])+"\n"+shown(list[1]), "Lernplattform v1 true 0 3: Benutzername/false/3 Passwort/true/3\n"+
		"Tipptrainer v1 false 1 1: Benutzername/false/1 Passwort/true/1 Benutzername ohne Umlaute/false/1")
	added, err := s.saveService(&loginsv1.LoginServiceSettings{Name: " Bibliothek ", Address: "https://bibliothek.example.ch/start", LevelIds: list[1].LevelIds,
		Fields: []*loginsv1.LoginField{{Name: "Kartennummer"}, {Name: "PIN", Secret: true}}}, 0)
	s.ok(err)
	got := s.services()[0]
	same(t, "the new one", shown(got)+" "+got.Address, "Bibliothek v1 false 1 0: Kartennummer/false/0 PIN/true/0 https://bibliothek.example.ch/start")
	if added.ServiceId != got.Id || added.RowVersion != 1 {
		t.Errorf("the answer: %v", added)
	}
	// Renamed, for everybody, its fields the other way round.
	s.clock.Advance(time.Minute)
	got.Name, got.AllLevels, got.Address, got.Fields[0], got.Fields[1] = "Schulbibliothek", true, "", got.Fields[1], got.Fields[0]
	_, err = s.saveService(got, 0)
	s.ok(err)
	same(t, "changed", shown(s.services()[1]), "Schulbibliothek v2 true 0 0: PIN/true/0 Kartennummer/false/0")
	same(t, "the audit trail", s.text(`SELECT string_agg(coalesce(before_value, '-') || ' -> ' || coalesce(after_value, '-'), E'\n' ORDER BY at, entry_id) FROM admin_audit_log WHERE action = 'LOGIN_SERVICE_CHANGED'`),
		"- -> Bibliothek · https://bibliothek.example.ch/start · Kartennummer, PIN*\nBibliothek · https://bibliothek.example.ch/start · Kartennummer, PIN* -> Schulbibliothek · PIN*, Kartennummer")

	// A field with a value goes only with the number she was told; the children who lose it have an entry and another version.
	x := s.services()[2]
	x.Fields = x.Fields[:2]
	_, err = s.saveService(x, 0)
	want(t, "without the number", err, codes.Aborted, "stale")
	_, err = s.saveService(x, 1)
	s.ok(err)
	same(t, "the log", s.entries(), "CHANGED Karin Tobler/SCHOOL_ADMIN Norah Tipptrainer")
	if s.version(s.nora, s.typing) != 2 {
		t.Error("the version of her login stands still")
	}
	want(t, "another number", s.remove(s.account, 2), codes.Aborted, "stale")
	s.ok(s.remove(s.account, 3))
	want(t, "gone", s.remove(s.account, 0), codes.NotFound, "service")
	if n := s.text(`SELECT count(*)::text FROM student_login_values`); n != "2" { // Nora's other login, without the removed field
		t.Errorf("%s values", n)
	}
	if n := strings.Count(s.entries(), "DELETED Karin Tobler/SCHOOL_ADMIN"); n != 3 {
		t.Errorf("the log: %s", s.entries())
	}
}

func TestServices_refusals(t *testing.T) {
	s := newSite(t)
	pin := []*loginsv1.LoginField{{Name: "PIN", Secret: true}}
	old := s.services()
	opened, other := s.services()[0], s.services()[0]
	opened.Fields[1].Secret = false
	other.Fields[0].Id = s.user
	for name, c := range map[string]struct {
		x       *loginsv1.LoginServiceSettings
		code    codes.Code
		message string
	}{
		"no name":              {&loginsv1.LoginServiceSettings{AllLevels: true, Fields: pin}, codes.InvalidArgument, "name"},
		"a name that is taken": {&loginsv1.LoginServiceSettings{Name: "LERNPLATTFORM", AllLevels: true, Fields: pin}, codes.AlreadyExists, "name"},
		"a script":             {&loginsv1.LoginServiceSettings{Name: "x", Address: "javascript:alert(1)", AllLevels: true, Fields: pin}, codes.InvalidArgument, "address"},
		"a user in it":         {&loginsv1.LoginServiceSettings{Name: "x", Address: "https://a@example.ch", AllLevels: true, Fields: pin}, codes.InvalidArgument, "address"},
		"a long address":       {&loginsv1.LoginServiceSettings{Name: "x", Address: "https://example.ch/" + strings.Repeat("a", 300), AllLevels: true, Fields: pin}, codes.InvalidArgument, "address"},
		"no level":             {&loginsv1.LoginServiceSettings{Name: "x", Fields: pin}, codes.InvalidArgument, "level_ids"},
		"a level that is gone": {&loginsv1.LoginServiceSettings{Name: "x", LevelIds: []string{key()}, Fields: pin}, codes.Aborted, "stale"},
		"no field":             {&loginsv1.LoginServiceSettings{Name: "x", AllLevels: true}, codes.InvalidArgument, "fields"},
		"a field twice":        {&loginsv1.LoginServiceSettings{Name: "x", AllLevels: true, Fields: []*loginsv1.LoginField{{Name: "PIN"}, {Name: "pin"}}}, codes.InvalidArgument, "fields"},
		"no such service":      {&loginsv1.LoginServiceSettings{Id: key(), Name: "x", AllLevels: true, Fields: pin}, codes.NotFound, "service"},
		"no ID":                {&loginsv1.LoginServiceSettings{Id: "x", Name: "x", AllLevels: true, Fields: pin}, codes.NotFound, "service"},
		"an older version":     {&loginsv1.LoginServiceSettings{Id: s.account, Name: "x", AllLevels: true, Fields: pin}, codes.Aborted, "stale"},
		// The stored passwords would stand open on every page, without anybody uncovering them.
		"a covered field opened": {opened, codes.FailedPrecondition, "field_open"},
		"a field of another":     {other, codes.Aborted, "stale"},
	} {
		_, err := s.saveService(c.x, 0)
		want(t, name, err, c.code, c.message)
	}
	same(t, "nothing changed", fmt.Sprint(s.services()), fmt.Sprint(old))
	_, err := s.admin.SaveLoginService(context.Background(), nil)
	want(t, "nobody", err, codes.Unauthenticated, "")
	_, err = s.admin.DeleteLoginService(context.Background(), nil)
	want(t, "nobody", err, codes.Unauthenticated, "")
	want(t, "no service", s.remove("x", 0), codes.InvalidArgument, "service_id")
}

// A service whose only level is removed from the settings of the school holds for nobody, never for everybody, and what is stored stays in sight.
func TestServices_aLevelThatIsRemoved(t *testing.T) {
	s := newSite(t)
	s.exec(`DELETE FROM school_levels WHERE name = $1`, logins.Example.UpperLevel)
	list, err := s.svc.ListLogins(s.as("Karin Tobler"), &loginsv1.ListLoginsRequest{})
	s.ok(err)
	n := 0
	for _, c := range list.Students {
		for _, l := range c.Logins {
			if l.ServiceId == s.typing {
				n++
			}
		}
	}
	out, err := s.svc.GetStudentLogins(s.as("Karin Tobler"), &loginsv1.GetStudentLoginsRequest{StudentId: s.nora})
	if s.ok(err); n != 1 || len(out.Logins) != 2 || !out.Logins[1].OutsideLevel || out.Logins[0].OutsideLevel {
		t.Errorf("%d children have the service, Nora %v", n, out.Logins)
	}
}

// Somebody enters a login while the school admin removes the service: either she is asked again with the new number, or it comes too late.
func TestServices_removedWhileSomebodySaves(t *testing.T) {
	s := newSite(t)
	andrea := s.as("Andrea Brunner")
	for range 5 {
		var saved, removed error
		children := int32(s.services()[0].Children)
		var wg sync.WaitGroup
		wg.Go(func() { saved = s.save(andrea, s.mael, s.account, set(s.covered2, "Neu-1")) })
		wg.Go(func() { removed = s.remove(s.account, children) })
		wg.Wait()
		if saved == nil && status.Code(removed) == codes.Aborted {
			s.ok(s.save(andrea, s.mael, s.account, &loginsv1.NewLoginValue{FieldId: s.covered2, Clear: true}))
			continue // she was first: once more
		}
		if removed != nil || status.Code(saved) != codes.NotFound {
			t.Errorf("saved: %v, removed: %v", saved, removed)
		}
		return
	}
}

// UJ-17.S135: the log names who, when, which child and which service, and of how many children somebody looked at logins that day.
func TestLog_listsAndFilters(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	for _, id := range []string{s.nora, s.leo, s.nora} {
		_, err := s.reveal(lukas, id, s.account)
		s.ok(err)
		s.clock.Advance(time.Minute)
	}
	_, err := s.svc.PrintLogins(s.as("Karin Tobler"), &loginsv1.PrintLoginsRequest{StudentId: s.nora})
	s.ok(err)
	s.clock.Advance(24 * time.Hour)
	_, err = s.reveal(s.as("Lukas Meier"), s.jonas, s.account)
	s.ok(err)
	show := func(req *loginsv1.ListLoginLogRequest) string {
		t.Helper()
		out, err := s.admin.ListLoginLog(s.as("Karin Tobler"), req)
		s.ok(err)
		var got []string
		for _, e := range out.Entries {
			got = append(got, fmt.Sprintf("%s %s %s %s %s %d", e.At.AsTime().In(clock.Zurich).Format("02.01. 15:04"), e.ActorName, strings.TrimPrefix(e.Action.String(), "LOGIN_ACTION_"),
				e.StudentName, strings.Join(e.Services, ", "), e.ChildrenThatDay)+" "+strings.TrimPrefix(e.Reason.String(), "LOGIN_REASON_"))
		}
		return strings.Join(got, "\n")
	}
	first, printed, jonas := "18.11. 08:05 Lukas Meier VIEWED Norah Keller Lernplattform 2 COACH", "18.11. 08:08 Karin Tobler PRINTED Norah Keller Lernplattform, Tipptrainer 1 OFFICE", "19.11. 08:08 Lukas Meier VIEWED Jonas Flury Lernplattform 1 COACH"
	same(t, "all", show(&loginsv1.ListLoginLogRequest{}), jonas+"\n"+printed+"\n18.11. 08:07 Lukas Meier VIEWED Norah Keller Lernplattform 2 COACH\n18.11. 08:06 Lukas Meier VIEWED Leo Keller Lernplattform 2 COACH\n"+first)
	same(t, "one child", show(&loginsv1.ListLoginLogRequest{StudentId: s.jonas}), jonas)
	same(t, "one person", show(&loginsv1.ListLoginLogRequest{ActorUserId: s.person("Karin Tobler")}), printed)
	// The next page goes on behind the last entry, and the entries outlive the services.
	s.exec(`DELETE FROM login_services`)
	last := s.text(`SELECT entry_id::text FROM login_log ORDER BY at OFFSET 1 LIMIT 1`)
	same(t, "the next page", show(&loginsv1.ListLoginLogRequest{After: last}), first)
	s.exec(`INSERT INTO login_log (at, actor_user_id, actor_role, action, reason, student_id, services)
		SELECT $1::timestamptz + n * interval '1 second', $2::uuid, 'TEACHER', 'VIEWED', 'COACH', $3::uuid, '{x}' FROM generate_series(1, 60) n`, s.clock.Now(), s.person("Lukas Meier"), s.nora)
	karin := s.as("Karin Tobler")
	out, err := s.admin.ListLoginLog(karin, &loginsv1.ListLoginLogRequest{})
	if s.ok(err); len(out.Entries) != 50 || !out.More || len(out.Actors) != 2 || len(out.Students) != 3 {
		t.Errorf("%d entries, more %t, %d people, %d children", len(out.Entries), out.More, len(out.Actors), len(out.Students))
	}
	for _, req := range []*loginsv1.ListLoginLogRequest{{StudentId: "x"}, {ActorUserId: "x"}, {After: "x"}} {
		_, err := s.admin.ListLoginLog(karin, req)
		want(t, "no ID", err, codes.InvalidArgument, "")
	}
	// Nobody changes an entry, whatever program tries.
	if _, err := s.pool.Exec(context.Background(), `UPDATE login_log SET action = 'CHANGED'`); err == nil || !strings.Contains(err.Error(), "never changed") {
		t.Errorf("an entry was changed: %v", err)
	}
}

// The log says what gave somebody the right, and marks a teacher who entered the child into her lesson herself (AUTH-AND-SECURITY §4).
func TestLog_why(t *testing.T) {
	s := newSite(t)
	s.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2026-11-18,2026-11-19)', '2026-11-01')`,
		s.person("Lukas Meier"), s.person("Daniel Ryser"))
	for _, c := range []struct{ person, enteredBy, want string }{
		{"Karin Tobler", "", "OFFICE  "}, {"Lukas Meier", "", "COACH  "}, {"Daniel Ryser", "", "DEPUTY  "}, {"Jonas Flury", "", "OWN  "}, {"Cornelia Flury", "", "CUSTODY  "},
		{"Petra Lang", "", "TEACHES 19.10. "}, {"Petra Lang", "Lukas Meier", "TEACHES 19.10. Lukas Meier"}, {"Petra Lang", "Petra Lang", "TEACHES 19.10. Petra Lang herself"},
	} {
		if s.lessons.enteredBy = ""; c.enteredBy != "" {
			s.lessons.enteredBy = s.person(c.enteredBy)
		}
		s.clock.Advance(time.Second)
		_, err := s.reveal(s.as(c.person), s.jonas, s.account)
		s.ok(err)
		out, err := s.admin.ListLoginLog(s.as("Karin Tobler"), &loginsv1.ListLoginLogRequest{})
		s.ok(err)
		e := out.Entries[0]
		got := strings.TrimPrefix(e.Reason.String(), "LOGIN_REASON_") + " "
		if e.Since != nil {
			got += fmt.Sprintf("%d.%d.", e.Since.Day, e.Since.Month)
		}
		if got += " " + e.EnteredByName; e.EnteredHerself {
			got += " herself"
		}
		same(t, c.person, got, c.want)
	}
}
