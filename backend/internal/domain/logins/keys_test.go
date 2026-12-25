package logins_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var (
	oldKey = "v1:" + strings.Repeat("1a", 32)
	newKey = "v2:" + strings.Repeat("2b", 32)
)

func parse(t *testing.T, spec string) *crypto.Keys {
	t.Helper()
	k, err := crypto.ParseKeys(spec)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// UJ-17.E136: a value opens only for its child, its service and its field, whoever moves it in the database; one that does not open is shown as such, on
// the page and on the slip, never as empty, and the operator hears of it.
//
// @UJ-17.E136
func TestSealed_boundToChildServiceAndField(t *testing.T) {
	const move = `UPDATE student_login_values a SET value_sealed = b.value_sealed FROM student_login_values b
		WHERE a.student_id = $1::uuid AND a.field_id = $2::uuid AND b.student_id = $3::uuid AND b.field_id = $4::uuid`
	for name, c := range map[string]func(s *site) (student, service, field string){
		"of another child": func(s *site) (string, string, string) {
			s.exec(move, s.leo, s.covered2, s.nora, s.covered2)
			return s.leo, s.account, s.covered2
		},
		"of another service": func(s *site) (string, string, string) {
			s.exec(move, s.nora, s.covered, s.nora, s.covered2)
			return s.nora, s.typing, s.covered
		},
		"of another field": func(s *site) (string, string, string) {
			s.exec(move, s.nora, s.covered, s.nora, s.user)
			return s.nora, s.typing, s.covered
		},
		"under another key": func(s *site) (string, string, string) {
			s.with(s.pool, parse(t, newKey))
			return s.nora, s.typing, s.covered
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			karin := s.as("Karin Tobler")
			student, service, field := c(s)
			got, err := s.reveal(karin, student, service)
			s.ok(err)
			same(t, "uncovered", got, "Passwort=(unreadable)")
			if !strings.HasPrefix(s.entries(), "UNREADABLE Karin Tobler/SCHOOL_ADMIN") {
				t.Errorf("the log: %s", s.entries())
			}
			same(t, "the alarms", s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = 'ops.security_alert'`), "1")
			out, err := s.svc.PrintLogins(karin, &loginsv1.PrintLoginsRequest{StudentId: student})
			if s.ok(err); !bytes.Contains(pdftest.Plain(out.Data), pdf.Literal(i18n.T(i18n.DeCH, i18n.LoginSlipUnreadable, nil))) {
				t.Error("the slip does not say that a value cannot be read")
			}
			// Somebody enters it anew: then it opens again.
			s.ok(s.save(karin, student, service, set(field, "Neu-1")))
			got, err = s.reveal(karin, student, service)
			s.ok(err)
			same(t, "entered anew", got, "Passwort=Neu-1")
		})
	}
}

// A user name that does not open is shown as such too.
func TestSealed_anOpenFieldThatDoesNotOpen(t *testing.T) {
	s := newSite(t)
	s.with(s.pool, parse(t, newKey))
	out, err := s.svc.GetStudentLogins(s.as("Nora Keller"), &loginsv1.GetStudentLoginsRequest{StudentId: s.nora})
	s.ok(err)
	same(t, "her login", texts(out.Logins[0].Values), "Benutzername=(unreadable) Passwort=(stored)")
}

// `schulkern rotate-keys` rotates the logins like every other sealed column, whether the feature is on or off; what the operator gave up stays unreadable
// without another alarm.
func TestSealed_rotation(t *testing.T) {
	s := newSite(t)
	ctx, columns := context.Background(), logins.Feature().Sealed
	out, err := sealed.Rotate(ctx, s.pool, parse(t, newKey+","+oldKey), s.clock.Now(), columns, sealed.GiveUp{})
	if s.ok(err); len(out) != 1 || out[0].Rotated != 9 {
		t.Fatalf("the rotation: %+v", out)
	}
	s.with(s.pool, parse(t, newKey))
	got, err := s.reveal(s.as("Lukas Meier"), s.nora, s.typing)
	s.ok(err)
	same(t, "with the new key alone", got, "Passwort="+logins.Example.NoraTyping.Covered)
	_, err = sealed.Rotate(ctx, s.pool, parse(t, "v3:"+strings.Repeat("3c", 32)), s.clock.Now(), columns, sealed.GiveUp{Lost: []uint16{2}})
	s.ok(err)
	got, err = s.reveal(s.as("Lukas Meier"), s.nora, s.typing)
	s.ok(err)
	same(t, "given up", got, "Passwort=(unreadable)")
	same(t, "the alarms", s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = 'ops.security_alert'`), "0")
}

// Without a field key nothing could be sealed: the installation does not start.
func TestFeature_needsAKey(t *testing.T) {
	if err := logins.Feature().Register(&feature.Registrar{Deps: feature.Deps{FieldKeys: &crypto.Keys{}}}); err == nil {
		t.Error("the feature starts without a field key")
	}
}

// UJ-17.E135: the logins go 30 days after the child left, the entries after a year; the summer deletes nothing.
//
// @UJ-17.E135
func TestRetention(t *testing.T) {
	s := newSite(t)
	run := func(y int, m time.Month, d int) string {
		t.Helper()
		s.at(y, m, d)
		s.ok(logins.Retention(context.Background(), s.pool, s.clock.Now()))
		return s.text(`SELECT coalesce(string_agg(DISTINCT s.first_name, ' ' ORDER BY s.first_name), '') FROM student_logins l JOIN students s USING (student_id)`)
	}
	same(t, "while everybody is here", run(2026, 11, 18), "Jonas Leo Norah")
	_, err := s.reveal(s.as("Karin Tobler"), s.jonas, s.account)
	s.ok(err)
	s.leaves(s.jonas, "2026-12-01")
	same(t, "29 days after", run(2026, 12, 30), "Jonas Leo Norah")
	same(t, "30 days after", run(2026, 12, 31), "Leo Norah")
	same(t, "the log", s.entries(), "VIEWED Karin Tobler/SCHOOL_ADMIN Jonas Lernplattform\nDELETED -/SYSTEM Jonas Lernplattform")
	same(t, "in the summer", run(2027, 8, 16), "Leo Norah")
	s.nextYear()
	same(t, "in the new year, without a class", run(2027, 8, 19), "Leo Norah")
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-20,2028-07-03)', 10, class_id FROM classes WHERE name = 'OS neu'`, s.nora)
	same(t, "half imported", run(2027, 9, 18), "Leo Norah")
	same(t, "a month later without Leo, who counts as gone from now on", run(2027, 10, 18), "Leo Norah")
	same(t, "30 days after that", run(2027, 10, 19), "Norah")
	run(2027, 11, 18)
	if !strings.HasPrefix(s.entries(), "VIEWED") {
		t.Error("the entry of a year ago is gone a day early")
	}
	run(2027, 11, 19)
	if strings.HasPrefix(s.entries(), "VIEWED") || !strings.Contains(s.entries(), "DELETED") {
		t.Errorf("the log after a year: %s", s.entries())
	}
	// Without any enrolment the last change counts.
	s.exec(`UPDATE student_logins SET updated_at = '2027-11-01'`)
	s.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid`, s.nora)
	same(t, "29 days after the change", run(2027, 11, 30), "Norah")
	same(t, "30 days after the change", run(2027, 12, 1), "")
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if err := logins.Retention(gone, s.pool, s.clock.Now()); err == nil {
		t.Error("the retention without a database")
	}
}

// The school admin moves the end of the running school year, or enters the next one late: nobody has left because of it. Whoever really left early goes 30
// days after her last day all the same.
func TestRetention_aCalendarThatChanges(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(s *site)
		// days are the days of the nightly run with whose logins are there after it.
		days [][2]string
	}{
		{"as it was", func(*site) {}, [][2]string{{"2027-08-02", "Jonas Leo Norah"}, {"2027-12-01", "Jonas Leo Norah"}}},
		{"a longer year", func(s *site) { s.yearEnds("2027-07-17") }, [][2]string{{"2027-08-02", "Jonas Leo Norah"}, {"2027-12-01", "Jonas Leo Norah"}}},
		{"a shorter year", func(s *site) { s.yearEnds("2027-06-19") }, [][2]string{{"2027-07-20", "Jonas Leo Norah"}, {"2027-08-02", "Jonas Leo Norah"}, {"2027-12-01", "Jonas Leo Norah"}}},
		{"a longer year and a child who left early", func(s *site) {
			s.leaves(s.jonas, "2026-12-01")
			s.yearEnds("2027-07-17")
		}, [][2]string{{"2026-12-30", "Jonas Leo Norah"}, {"2026-12-31", "Leo Norah"}, {"2027-08-02", "Leo Norah"}}},
		{"a shorter year and a child who left early", func(s *site) {
			s.leaves(s.jonas, "2026-12-01")
			s.yearEnds("2027-06-19")
		}, [][2]string{{"2026-12-31", "Leo Norah"}, {"2027-08-02", "Leo Norah"}}},
		{"a next year without pupils", func(s *site) { s.nextYear() }, [][2]string{{"2027-09-20", "Jonas Leo Norah"}, {"2027-12-01", "Jonas Leo Norah"}}},
		{"a next year with the others", func(s *site) { s.nextYear(s.nora, s.leo) }, [][2]string{{"2027-10-15", "Jonas Leo Norah"}, {"2027-10-16", "Leo Norah"}, {"2027-10-31", "Leo Norah"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSite(t)
			c.do(s)
			for _, d := range c.days {
				day, err := time.ParseInLocation(time.DateOnly, d[0], clock.Zurich)
				s.ok(err)
				s.ok(logins.Retention(context.Background(), s.pool, day.Add(3*time.Hour+30*time.Minute)))
				same(t, d[0], s.text(`SELECT coalesce(string_agg(DISTINCT s.first_name, ' ' ORDER BY s.first_name), '') FROM student_logins l JOIN students s USING (student_id)`), d[1])
			}
		})
	}
}

// A database that goes away in the middle: every call answers INTERNAL, nothing is half stored, and no error names a detail.
func TestFaults_nothingHalfDone(t *testing.T) {
	s := newSite(t)
	second, cut := testfx.Faulty(t, s.pool)
	x := s.services()[1]
	s.with(second, s.keys)
	const state = `SELECT (SELECT count(*) FROM student_logins) || ' ' || (SELECT string_agg(encode(value_sealed, 'hex'), ',' ORDER BY student_id, field_id) FROM student_login_values) || ' ' ||
		(SELECT count(*) FROM login_log) || ' ' || (SELECT string_agg(name || row_version, ',' ORDER BY name) FROM login_services) || ' ' ||
		(SELECT count(*) FROM notifications) || ' ' || (SELECT count(*) FROM processed_commands) || ' ' || (SELECT count(*) FROM login_list_scopes)`
	petra, karin, lukas, mirjam, nora := s.as("Petra Lang"), s.as("Karin Tobler"), s.as("Lukas Meier"), s.as("Mirjam Keller"), s.as("Nora Keller")
	list := func(ctx context.Context) func() error {
		return func() error { _, err := s.svc.ListLogins(ctx, &loginsv1.ListLoginsRequest{}); return err }
	}
	x.Fields = append(x.Fields[:2], &loginsv1.LoginField{Name: "Neu"})
	saved := &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: s.account, Rows: []*loginsv1.NewLogin{
		{StudentId: s.nora, RowVersion: 1, Values: []*loginsv1.NewLoginValue{set(s.covered2, "Neu-1"), {FieldId: s.user2, Clear: true}}},
		{StudentId: s.mael, Values: []*loginsv1.NewLoginValue{set(s.covered2, "Neu-2")}}}}
	class, changeKey, newKey, removeKey, scopeKey := s.classOf(s.nora), key(), key(), key(), key()
	level := s.text(`SELECT min(level_id::text) FROM school_levels`)
	// The writes stand in the order in which each finds the state the one before leaves.
	for _, c := range []struct {
		name string
		do   func() error
	}{
		{"the list of a teacher", list(petra)}, {"the list of a mother", list(mirjam)}, {"the list of a student", list(nora)},
		{"a child", func() error {
			_, err := s.svc.GetStudentLogins(karin, &loginsv1.GetStudentLoginsRequest{StudentId: s.nora})
			return err
		}},
		{"the table", func() error {
			_, err := s.svc.GetLoginEntry(karin, &loginsv1.GetLoginEntryRequest{ServiceId: s.account})
			return err
		}},
		{"the services", func() error {
			_, err := s.admin.ListLoginServices(karin, &loginsv1.ListLoginServicesRequest{})
			return err
		}},
		{"the log", func() error { _, err := s.admin.ListLoginLog(karin, &loginsv1.ListLoginLogRequest{}); return err }},
		{"a choice", func() error {
			_, err := s.svc.SetLoginScope(karin, &loginsv1.SetLoginScopeRequest{IdempotencyKey: scopeKey, Scope: &loginsv1.LoginScope{LevelId: level}})
			return err
		}},
		{"a save", func() error { _, err := s.svc.SaveLogins(lukas, saved); return err }},
		{"a changed service", func() error {
			_, err := s.admin.SaveLoginService(karin, &loginsv1.SaveLoginServiceRequest{IdempotencyKey: changeKey, Service: x, RemovedValues: 1})
			return err
		}},
		{"a new service", func() error {
			_, err := s.admin.SaveLoginService(karin, &loginsv1.SaveLoginServiceRequest{IdempotencyKey: newKey,
				Service: &loginsv1.LoginServiceSettings{Name: "Dienst", AllLevels: true, Fields: []*loginsv1.LoginField{{Name: "PIN"}}}})
			return err
		}},
		{"an uncovering", func() error { _, err := s.reveal(karin, s.nora, s.account); return err }},
		{"the slips", func() error {
			_, err := s.svc.PrintLogins(karin, &loginsv1.PrintLoginsRequest{ClassId: class})
			return err
		}},
		{"a removal", func() error {
			_, err := s.admin.DeleteLoginService(karin, &loginsv1.DeleteLoginServiceRequest{IdempotencyKey: removeKey, ServiceId: s.account, Children: 4})
			return err
		}},
	} {
		cut.EveryStatement(t, s.pool, c.name, state, c.do)
	}
	_, err := s.reveal(karin, s.leo, s.account)
	want(t, "the removed service", err, codes.NotFound, "login")
}
