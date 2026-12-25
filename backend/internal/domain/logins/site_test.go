package logins_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// lessons is the feature with the epochs in these tests: Petra teaches Jonas since 19 October until 18 December, the last day of the epoch.
type lessons struct{ petra, jonas, enteredBy string }

func (l *lessons) Teaches(ctx context.Context, db duty.Querier, day time.Time, user, student string) (bool, error) {
	list, err := l.Taught(ctx, db, day, user)
	_, ok := list[student]
	return ok, err
}

func (l *lessons) Taught(_ context.Context, _ duty.Querier, day time.Time, user string) (map[string]duty.Taught, error) {
	if user != l.petra || day.After(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
		return nil, nil
	}
	return map[string]duty.Taught{l.jonas: {Since: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC), EnteredBy: l.enteredBy}}, nil
}

type site struct {
	t                      *testing.T
	pool                   *pgxpool.Pool
	clock                  *clocktest.FakeClock
	keys                   *crypto.Keys
	svc                    *logins.Service
	admin                  *logins.Services
	logged                 *lines
	lessons                *lessons
	nora, jonas, leo, mael string
	account, typing        string // the services
	user, covered, plain   string // the fields of typing
	user2, covered2        string // the fields of account
}

// lines is the log of the installation, written by several goroutines.
type lines struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// values are those of the fixtures and of these tests: nothing but the answer to somebody who may read them ever holds one (leaks).
var values = []string{logins.Example.Nora.Covered, logins.Example.Jonas.Covered, logins.Example.Leo.Covered, logins.Example.NoraTyping.Covered, "Neu-", "neuer.name"}

// newSite is the school on Wednesday 2026-11-18, 08:05, with the logins of the fixtures.
func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	s := &site{t: t, pool: pool, clock: clocktest.NewFakeClock(time.Date(2026, 11, 18, 8, 5, 0, 0, clock.Zurich)), keys: parse(t, oldKey), logged: &lines{}}
	if err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error { return logins.WriteExample(context.Background(), tx, s.keys, s.clock.Now()) }); err != nil {
		t.Fatal(err)
	}
	s.nora, s.jonas, s.leo, s.mael = s.student("Norah Keller"), s.student("Jonas Flury"), s.student("Leo Keller"), s.student("Mael Wyss")
	service := func(name string) string {
		return s.text(`SELECT service_id::text FROM login_services WHERE name = $1`, name)
	}
	x := logins.Example
	s.account, s.typing = service(x.Account), service(x.Typing)
	s.user, s.covered, s.plain = s.field(s.typing, x.UserField), s.field(s.typing, x.CoveredField), s.field(s.typing, x.PlainField)
	s.user2, s.covered2 = s.field(s.account, x.UserField), s.field(s.account, x.CoveredField)
	s.with(pool, s.keys)
	t.Cleanup(s.leaks)
	return s
}

// with is the installation with other field keys or on another pool.
func (s *site) with(pool *pgxpool.Pool, keys *crypto.Keys) {
	log := slog.New(slog.NewTextHandler(s.logged, nil))
	s.lessons = &lessons{petra: s.person("Petra Lang"), jonas: s.jonas}
	s.svc = logins.NewService(pool, s.clock, log, keys, &duty.Hooks{Teaching: s.lessons}, nil)
	s.admin = s.svc.Services()
}

// leaks looks for the values everywhere outside the sealed column: in every column of every table, and in the log of the installation.
func (s *site) leaks() {
	ctx := context.Background()
	rows, err := s.pool.Query(ctx, `SELECT c.relname::text FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r'`)
	if err != nil {
		s.t.Error(err)
		return
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.t.Error(err)
		return
	}
	for _, name := range tables {
		var found string
		// A row as text holds a bytea as hex, so the hex of the words is looked for too.
		if err := s.pool.QueryRow(ctx, `SELECT coalesce(min(w), '') FROM `+pgx.Identifier{name}.Sanitize()+` t, unnest($1::text[]) w
			WHERE position(w IN t::text) > 0 OR position(encode(convert_to(w, 'UTF8'), 'hex') IN t::text) > 0`, values).Scan(&found); err != nil {
			s.t.Errorf("%s: %v", name, err)
		}
		if found != "" {
			s.t.Errorf("the table %s holds %q in clear", name, found)
		}
	}
	for _, x := range append([]string{"Keller", "Flury"}, values...) {
		if strings.Contains(s.logged.String(), x) {
			s.t.Errorf("the log of the installation holds %q", x)
		}
	}
}

func (s *site) text(sql string, args ...any) string {
	s.t.Helper()
	var v string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) field(service, name string) string {
	s.t.Helper()
	return s.text(`SELECT field_id::text FROM login_fields WHERE service_id = $1::uuid AND name = $2`, service, name)
}

func (s *site) student(name string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) person(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) at(y int, m time.Month, d int) {
	s.clock.Set(time.Date(y, m, d, 8, 5, 0, 0, clock.Zurich))
}

// as is a call of a person whose sign-in (for staff with the second factor) is of now.
func (s *site) as(name string) context.Context { return s.since(name, 0) }

// since is a call of a person whose sign-in is of that long ago.
func (s *site) since(name string, ago time.Duration) context.Context {
	s.t.Helper()
	ctx, id, at := context.Background(), s.person(name), s.clock.Now().Add(-ago)
	var roles int32
	if err := s.pool.QueryRow(ctx, `UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid RETURNING roles`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	var factor *time.Time
	if authz.Role(roles).Staff() {
		factor = &at
		s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, at)
	}
	hash := make([]byte, 64)
	_, _ = rand.Read(hash)
	sid := s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
		VALUES ($1::uuid, $2, $4::timestamptz + interval '15 minutes', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $5) RETURNING session_id::text`,
		id, hash[:32], hash[32:], at, factor)
	return session.WithPrincipal(ctx, session.Principal{UserID: id, SessionID: sid, Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || (message != "" && status.Convert(err).Message() != message) {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) ok(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
	}
}

func (s *site) reveal(ctx context.Context, student, service string) (string, error) {
	out, err := s.svc.RevealLogin(ctx, &loginsv1.RevealLoginRequest{StudentId: student, ServiceId: service})
	return texts(out.GetValues()), err
}

// texts are the values of an answer: "name=text", "name=(stored)", "name=(unreadable)" or "name=".
func texts(list []*loginsv1.LoginValue) string {
	var out []string
	for _, v := range list {
		text := v.Text
		switch {
		case v.Unreadable:
			text = "(unreadable)"
		case v.Filled && v.Text == "":
			text = "(stored)"
		}
		out = append(out, v.Name+"="+text)
	}
	return strings.Join(out, " ")
}

func (s *site) version(student, service string) int64 {
	s.t.Helper()
	var v int64
	if err := s.pool.QueryRow(context.Background(), `SELECT coalesce((SELECT row_version FROM student_logins WHERE student_id = $1::uuid AND service_id = $2::uuid), 0)`, student, service).Scan(&v); err != nil {
		s.t.Fatal(err)
	}
	return v
}

func set(field, text string) *loginsv1.NewLoginValue {
	return &loginsv1.NewLoginValue{FieldId: field, Text: text}
}

// save saves the login of one child over the stored version.
func (s *site) save(ctx context.Context, student, service string, values ...*loginsv1.NewLoginValue) error {
	_, err := s.svc.SaveLogins(ctx, &loginsv1.SaveLoginsRequest{IdempotencyKey: key(), ServiceId: service,
		Rows: []*loginsv1.NewLogin{{StudentId: student, RowVersion: s.version(student, service), Values: values}}})
	return err
}

// entries are the entries of the log, oldest first: "VIEWED Lukas Meier/TEACHER Norah Lernplattform".
func (s *site) entries() string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(l.action || ' ' || coalesce(u.first_name || ' ' || u.last_name, '-') || '/' || l.actor_role || ' ' || st.first_name || ' ' ||
			array_to_string(l.services, ', '), E'\n' ORDER BY l.at, l.entry_id), '')
		FROM login_log l LEFT JOIN users u ON u.user_id = l.actor_user_id JOIN students st USING (student_id)`)
}

func (s *site) told() string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, logins.KindChanged)
}

// nextYear is the rollover: a new school year from 17 August 2027 whose class, Lukas's, has the children named.
func (s *site) nextYear(students ...string) {
	s.t.Helper()
	year := s.text(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-17,2028-07-03)', '2026-08-17') RETURNING academic_year_id::text`)
	class := s.text(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) VALUES ($1::uuid, 'OS neu', $2::uuid) RETURNING class_id::text`, year, s.person("Lukas Meier"))
	for _, id := range students {
		s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-17,2028-07-03)', 10, $2::uuid)`, id, class)
	}
}

// yearEnds moves the end of the running school year as SaveCalendar does: the enrolments that ended with it follow.
func (s *site) yearEnds(firstDayAfter string) {
	s.t.Helper()
	ctx, m := context.Background(), people.YearMove{At: s.clock.Now(), ActorID: s.person("Karin Tobler")}
	to, err := time.Parse(time.DateOnly, firstDayAfter)
	s.ok(err)
	s.ok(s.pool.QueryRow(ctx, `SELECT academic_year_id::text, lower(period), upper(period) FROM academic_years WHERE period @> '2026-11-18'::date`).Scan(&m.YearID, &m.Was.From, &m.Was.To))
	m.Is = people.Days{From: m.Was.From, To: to}
	s.ok(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE academic_years SET period = daterange(lower(period), $2::date) WHERE academic_year_id = $1::uuid`, m.YearID, firstDayAfter); err != nil {
			return err
		}
		return people.MoveYear(ctx, tx, m)
	}))
}

// link makes somebody of the staff a guardian of a child too.
func (s *site) link(name, student string, custody bool) {
	s.t.Helper()
	id := s.person(name)
	s.exec(`UPDATE users SET roles = roles | (SELECT roles FROM users WHERE user_id = $2::uuid) WHERE user_id = $1::uuid`, id, s.person("Mirjam Keller"))
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, $2, $2)`, id, s.clock.Now())
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, $3, true, false, true, $3, false, '[2026-01-01,)' FROM guardians WHERE user_id = $2::uuid`, student, id, custody)
}

func (s *site) leaves(student, firstDayAway string) {
	s.t.Helper()
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date) WHERE student_id = $1::uuid`, student, firstDayAway)
}

func (s *site) restrict(name, period string) {
	s.t.Helper()
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2026-1', $3::text::daterange, '2026-11-01' FROM guardians WHERE user_id = $2::uuid`, s.mael, s.person(name), period)
}

// bar is a pickup restriction of a child against somebody who is no guardian of hers.
func (s *site) bar(name, student, period string) {
	s.t.Helper()
	s.exec(`INSERT INTO pickup_restrictions (student_id, user_id, person_name, reference, valid_period, recorded_at)
		VALUES ($1::uuid, $2::uuid, $3, 'KESB 2026-2', $4::text::daterange, '2026-11-01')`, student, s.person(name), name, period)
}

// may is what the person may do with the logins of Norah, Jonas, Leo and Mael, by the list: "rw r - -".
func (s *site) may(ctx context.Context) string {
	s.t.Helper()
	list, err := s.svc.ListLogins(ctx, &loginsv1.ListLoginsRequest{})
	s.ok(err)
	rights := map[string]string{}
	for _, c := range list.Students {
		switch {
		case c.Writable:
			rights[c.Id] = "rw"
		case c.Readable:
			rights[c.Id] = "r"
		}
		if !c.Readable && (len(c.Logins) > 0 || c.LeftOn != nil) {
			s.t.Errorf("the list says something about the logins of %s %s", c.FirstName, c.LastName)
		}
	}
	var out []string
	for _, id := range []string{s.nora, s.jonas, s.leo, s.mael} {
		r := rights[id]
		if r == "" {
			r = "-"
		}
		out = append(out, r)
	}
	return strings.Join(out, " ")
}

func (s *site) counts() string {
	s.t.Helper()
	return s.text(`SELECT (SELECT count(*) FROM student_logins) || ' ' || (SELECT count(*) FROM student_login_values) || ' ' || (SELECT count(*) FROM login_log) || ' ' ||
		(SELECT count(*) FROM notifications) || ' ' || (SELECT count(*) FROM domain_events) || ' ' || (SELECT count(*) FROM processed_commands)`)
}
