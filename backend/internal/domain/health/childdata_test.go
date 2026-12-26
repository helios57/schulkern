package health_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// REQ-CUST-GOV-074: the two texts of the health tier in the directory have the rights, the seal, the notices and the access log of their own pages.
func TestChildData(t *testing.T) {
	s := newSite(t)
	in := func(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(context.Background(), s.pool, do) }
	for _, c := range []struct {
		name, notice string
		of           func() childdata.Field
		coach        bool
	}{
		{"important_info", health.KindImportantChanged, func() childdata.Field { return s.svc.EmergencyList().ChildData() }, true},
		{"diagnosis", health.KindDiagnosisChanged, func() childdata.Field { return s.svc.Diagnoses(&people.Hooks{}, nil, nil).ChildData() }, true},
	} {
		f := c.of()
		read := func() (v *corev1.ChildValue, err error) {
			err = in(func(tx pgx.Tx) (err error) {
				v, err = f.Read(context.Background(), tx, s.clock.Now(), "", s.leo)
				return err
			})
			return v, err
		}
		take := func(who, text string) error {
			ctx := s.as(who)
			p, _ := session.PrincipalFrom(ctx)
			return in(func(tx pgx.Tx) error {
				v, err := f.Clean(ctx, tx, s.clock.Now(), s.leo, childdata.Text(text))
				if err != nil {
					return err
				}
				return f.Take(ctx, tx, childdata.Taking{Now: s.clock.Now(), Actor: p, Asker: s.user("Mirjam Keller"), Student: s.leo, After: v})
			})
		}
		s.ok(take("Andrea Brunner", hint+"\r\n"))
		if v, err := read(); err != nil || v.GetText() != hint {
			t.Errorf("%s: %v, %v", c.name, v, err)
		}
		if n := s.text(`SELECT count(*)::text FROM notifications WHERE kind = $1`, c.notice); n == "0" {
			t.Errorf("%s: nobody is told", c.name)
		}
		if err := take("Lukas Meier", "x"); err == nil {
			t.Errorf("%s: the coach decides in the place of the office", c.name)
		}
		long := make([]byte, health.MaxDiagnosis+1)
		for i := range long {
			long[i] = 'x'
		}
		want(t, "a long text", take("Andrea Brunner", string(long)), codes.InvalidArgument, "text")
		for who, may := range map[string]bool{"Andrea Brunner": true, "Lukas Meier": c.coach, "Petra Lang": false} {
			p, _ := session.PrincipalFrom(s.as(who))
			var got bool
			if err := in(func(tx pgx.Tx) (err error) {
				got, err = f.ReadBy(context.Background(), tx, s.clock.Now(), p, s.leo)
				return err
			}); err != nil || got != may {
				t.Errorf("%s, %s: %t, %v", c.name, who, got, err)
			}
		}
		// Every look is an entry in the role in which she looked, and one that failed says so.
		s.exec(`UPDATE users SET roles = roles | 1 WHERE first_name = 'Karin' AND last_name = 'Tobler'`)
		before := s.text(`SELECT coalesce(max(entry_no), 0)::text FROM audit.entries`)
		for _, who := range []string{"Mirjam Keller", "Andrea Brunner", "Karin Tobler"} {
			p, _ := session.PrincipalFrom(s.as(who))
			s.ok(in(func(tx pgx.Tx) error {
				return f.Seen(context.Background(), tx, s.clock.Now(), p, "FAMILY_FORM", map[string]bool{s.leo: who != "Andrea Brunner"})
			}))
		}
		if got := s.text(`SELECT string_agg(actor_role || ' ' || action || ' ' || fields[1] || ' ' || purpose, ', ' ORDER BY entry_no) FROM audit.entries WHERE entry_no > $1::bigint`, before); got !=
			"GUARDIAN READ "+c.name+" FAMILY_FORM, SECRETARY FAILED "+c.name+" FAMILY_FORM, SCHOOL_ADMIN READ "+c.name+" FAMILY_FORM" {
			t.Errorf("the access log: %s", got)
		}
		// With another key the text does not open, so nothing takes its place.
		keys := s.keys
		other, _ := crypto.ParseKeys(crypto.NewKeySpec())
		s.with(other)
		f = c.of()
		if _, err := read(); err != childdata.ErrUnreadable {
			t.Errorf("%s with another key: %v", c.name, err)
		}
		want(t, "over a text that does not open", take("Andrea Brunner", "x"), codes.FailedPrecondition, "unreadable")
		s.with(keys)
		f = c.of()
		s.ok(take("Andrea Brunner", ""))
		if v, err := read(); err != nil || !childdata.Empty(v) {
			t.Errorf("%s taken away: %v, %v", c.name, v, err)
		}
	}
}

// After the last day the diagnoses are the school admin's alone, also in the form of the families, for its list and its page (childdata.Field.ReadBy).
func TestChildData_afterTheLastDay(t *testing.T) {
	s := newSite(t)
	f := s.svc.Diagnoses(&people.Hooks{}, nil, nil).ChildData()
	reads := func() string {
		t.Helper()
		out := ""
		for _, who := range []string{"Andrea Brunner", "Karin Tobler"} {
			p, _ := session.PrincipalFrom(s.as(who))
			if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
				may, err := f.ReadBy(context.Background(), tx, s.clock.Now(), p, s.leo)
				if may {
					out += who + "."
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	if got := reads(); got != "Andrea Brunner.Karin Tobler." {
		t.Errorf("while he is here: %s", got)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid`, s.leo)
	if got := reads(); got != "Karin Tobler." {
		t.Errorf("after his last day: %s", got)
	}
}
