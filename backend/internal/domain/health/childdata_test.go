package health_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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

// Who reads a field is asked for all children of a list at once: as many statements for the whole school as for one child, and the same answer as one after the other.
func TestChildData_readersAtOnce(t *testing.T) {
	ctx := context.Background()
	s := newSite(t)
	s.exec(`INSERT INTO consents (student_id, purpose, given_at) SELECT student_id, 'DIAGNOSIS_TEAM', '2026-09-01' FROM students WHERE student_id <> $1::uuid ON CONFLICT DO NOTHING`, s.nora)
	rows, err := s.pool.Query(ctx, `SELECT student_id::text FROM students ORDER BY 1`)
	s.ok(err)
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	s.ok(err)
	sent := &trip{}
	cfg := s.pool.Config().Copy()
	cfg.ConnConfig.Tracer = sent
	traced, err := pgxpool.NewWithConfig(ctx, cfg)
	s.ok(err)
	defer traced.Close()
	for _, f := range []childdata.Field{s.svc.EmergencyList().ChildData(), s.svc.Diagnoses(&people.Hooks{}, nil, nil).ChildData()} {
		readers := 0
		for _, who := range []string{"Andrea Brunner", "Karin Tobler", "Lukas Meier", "Miriam Hofer", "Claudia Schmid"} {
			p, _ := session.PrincipalFrom(s.as(who))
			ask := func(ids []string) (may map[string]bool, n int64) {
				before := sent.calls.Load()
				s.ok(pgx.BeginFunc(ctx, traced, func(tx pgx.Tx) (err error) {
					may, err = f.ReadableOf(ctx, tx, s.clock.Now(), p, ids)
					return err
				}))
				return may, sent.calls.Load() - before
			}
			all, many := ask(students)
			_, one := ask(students[:1])
			t.Logf("%s, %s: %d statements for %d children, %d for one", f.Key, who, many, len(students), one)
			if many > one+2 {
				t.Errorf("%s, %s: %d statements for %d children, %d for one", f.Key, who, many, len(students), one)
			}
			for _, id := range students {
				s.ok(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
					may, err := f.ReadBy(ctx, tx, s.clock.Now(), p, id)
					if may != all[id] {
						t.Errorf("%s, %s: %v at once, %v alone", f.Key, who, all[id], may)
					}
					if may {
						readers++
					}
					return err
				}))
			}
		}
		if readers == 0 || readers == 5*len(students) {
			t.Errorf("%s: %d readers", f.Key, readers)
		}
	}
}
