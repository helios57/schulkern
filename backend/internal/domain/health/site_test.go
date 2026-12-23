package health_test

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
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The texts of the health tier in these tests: nothing but the answer to somebody who may read them ever holds one (leaks).
const (
	hint = "EpiPen im Rucksack"
	note = "Kinderallergologe, jährliche Kontrolle"
)

// away are the features that are on in some tests: absences, substitutions (of Ruth), lessons.
type away struct{ absent, standsIn, teaches []string }

func (a *away) AbsentAllDay(context.Context, duty.Querier, time.Time) ([]string, error) {
	return a.absent, nil
}

func (a *away) StandsInFor(ctx context.Context, db duty.Querier, _ time.Time, userID string) ([]string, error) {
	var ruth bool
	if err := db.QueryRow(ctx, `SELECT first_name = 'Ruth' FROM users WHERE user_id = $1::uuid`, userID).Scan(&ruth); err != nil || !ruth {
		return nil, err
	}
	return a.standsIn, nil
}

func (a *away) Taught(context.Context, duty.Querier, time.Time, string) (map[string]duty.Taught, error) {
	return nil, nil
}

func (a *away) Teaches(_ context.Context, _ duty.Querier, _ time.Time, _, student string) (bool, error) {
	for _, id := range a.teaches {
		if id == student {
			return true, nil
		}
	}
	return false, nil
}

type site struct {
	t        *testing.T
	pool     *pgxpool.Pool
	clock    *clocktest.FakeClock
	keys     *crypto.Keys
	away     *away
	svc      *health.Service
	dpo      *health.Log
	logged   *lines
	sessions map[string]string
	leo      string
	nora     string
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

// newSite is the school on Wednesday 2026-11-18, 08:05.
func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: pool, clock: clocktest.NewFakeClock(time.Date(2026, 11, 18, 8, 5, 0, 0, clock.Zurich)), keys: keys, away: &away{}, logged: &lines{},
		sessions: map[string]string{}}
	s.with(keys)
	s.leo, s.nora = s.student("Leo", "Keller"), s.student("Norah", "Keller")
	// The seed gives two pupils a tag with a consent, for the kitchen; these tests start without any.
	for _, table := range []string{"student_diet_tags", "consents"} {
		if _, err := pool.Exec(context.Background(), `DELETE FROM `+table); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(s.leaks)
	return s
}

// with is the installation with other field keys.
func (s *site) with(keys *crypto.Keys) {
	log := slog.New(slog.NewTextHandler(s.logged, nil))
	s.svc = health.NewService(s.pool, s.clock, log, keys, &duty.Hooks{Absences: s.away, Substitutions: s.away, Teaching: s.away})
	s.dpo = s.svc.Log()
}

// leaks looks for the texts of the health tier everywhere outside the sealed columns: in every column of every table, the access log and
// the log of the installation.
func (s *site) leaks() {
	ctx := context.Background()
	if s.pool.Ping(ctx) != nil {
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT n.nspname, c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname IN ('public', 'audit') AND c.relkind = 'r'`)
	if err != nil {
		s.t.Error(err)
		return
	}
	type table struct{ Schema, Name string }
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[table])
	if err != nil {
		s.t.Error(err)
		return
	}
	for _, x := range tables {
		name := pgx.Identifier{x.Schema, x.Name}.Sanitize()
		var found bool
		// A row as text holds a bytea as hex, so the hex of the words is looked for too.
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+name+` t, unnest(ARRAY['EpiPen', 'Rucksack', 'Kinderallergologe', 'Kontrolle']) w
			WHERE position(w IN t::text) > 0 OR position(encode(convert_to(w, 'UTF8'), 'hex') IN t::text) > 0)`).Scan(&found); err != nil {
			s.t.Errorf("%s: %v", name, err)
		}
		if found {
			s.t.Errorf("the table %s holds a text of the health tier in clear", name)
		}
	}
	for _, secret := range []string{"EpiPen", "Kinderallergologe", "Leo", "Keller"} {
		if strings.Contains(s.logged.String(), secret) {
			s.t.Errorf("the log of the installation holds %q", secret)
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

func (s *site) student(first, last string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) user(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a person of the fixtures with a session, whose second factor she gave when she first came; staff have one.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	ctx, id := context.Background(), s.user(name)
	var roles int32
	if err := s.pool.QueryRow(ctx, `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	now := s.clock.Now()
	if s.sessions[name] == "" {
		hash := make([]byte, 64)
		_, _ = rand.Read(hash)
		s.sessions[name] = s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
			VALUES ($1::uuid, $2, $4::timestamptz + interval '15 minutes', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $4) RETURNING session_id::text`,
			id, hash[:32], hash[32:], now)
		s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, id)
		if authz.Role(roles).Staff() {
			s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, now)
		}
	}
	return session.WithPrincipal(ctx, session.Principal{UserID: id, SessionID: s.sessions[name], Roles: authz.Role(roles)})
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

func (s *site) give(ctx context.Context, student string) error {
	_, err := s.svc.GiveHealthConsent(ctx, &healthv1.GiveHealthConsentRequest{IdempotencyKey: key(), StudentId: student})
	return err
}

func (s *site) revoke(ctx context.Context, student string) error {
	_, err := s.svc.RevokeHealthConsent(ctx, &healthv1.RevokeHealthConsentRequest{IdempotencyKey: key(), StudentId: student})
	return err
}

func (s *site) profile(ctx context.Context, student string) *healthv1.GetHealthProfileResponse {
	s.t.Helper()
	out, err := s.svc.GetHealthProfile(ctx, &healthv1.GetHealthProfileRequest{StudentId: student})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) save(ctx context.Context, student string, version int64, hint, note string, allergies ...*healthv1.Allergy) (int64, error) {
	out, err := s.svc.SaveHealthData(ctx, &healthv1.SaveHealthDataRequest{IdempotencyKey: key(), StudentId: student, RowVersion: version, EmergencyHint: hint,
		ParentsNote: note, Allergies: allergies})
	return out.GetRowVersion(), err
}

func peanuts() *healthv1.Allergy {
	return &healthv1.Allergy{Allergen: healthv1.Allergen_ALLERGEN_PEANUTS, LifeThreatening: true}
}

// filled gives Leo's profile the state of UJ-06.S1: the consent, the allergy, the hint and the note.
func (s *site) filled() {
	s.t.Helper()
	mirjam := s.as("Mirjam Keller")
	s.ok(s.give(mirjam, s.leo))
	_, err := s.save(mirjam, s.leo, 0, hint, note, peanuts())
	s.ok(err)
}

func (s *site) card(ctx context.Context, student string) (*healthv1.OpenEmergencyCardResponse, error) {
	return s.svc.OpenEmergencyCard(ctx, &healthv1.OpenEmergencyCardRequest{StudentId: student})
}

func (s *site) note(ctx context.Context, student string) (*healthv1.ReadParentsNoteResponse, error) {
	return s.svc.ReadParentsNote(ctx, &healthv1.ReadParentsNoteRequest{StudentId: student})
}

func (s *site) emergency(ctx context.Context, idempotencyKey, student string) (*healthv1.OpenEmergencyCardInEmergencyResponse, error) {
	return s.svc.OpenEmergencyCardInEmergency(ctx, &healthv1.OpenEmergencyCardInEmergencyRequest{IdempotencyKey: idempotencyKey, StudentId: student})
}

// entries are the entries of the log about students, oldest first, one per line:
// "READ Lukas Meier/TEACHER Leo emergency_card,emergency_hint EMERGENCY_CARD".
func (s *site) entries() string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(concat_ws(' ', e.action, coalesce(u.first_name || ' ' || u.last_name, '-') || '/' || e.actor_role, st.first_name,
			array_to_string(e.fields, ','), e.purpose, e.reason), E'\n' ORDER BY e.entry_no), '')
		FROM audit.entries e LEFT JOIN users u ON u.user_id = e.actor_id JOIN students st USING (student_id)`)
}

// since are the entries that do adds.
func (s *site) since(do func()) string {
	s.t.Helper()
	before := s.entries()
	do()
	return strings.TrimPrefix(strings.TrimPrefix(s.entries(), before), "\n")
}

func (s *site) told(kind string) string {
	s.t.Helper()
	return s.text(`SELECT coalesce(string_agg(u.first_name || ' ' || u.last_name, ', ' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func (s *site) valid() {
	s.t.Helper()
	if c, err := accesslog.Verify(context.Background(), s.pool); err != nil || !c.Valid() {
		s.t.Errorf("the chain: %+v, %v", c, err)
	}
}

func allergies(list []*healthv1.Allergy) string {
	var out []string
	for _, a := range list {
		text := strings.TrimPrefix(a.Allergen.String(), "ALLERGEN_")
		if a.LifeThreatening {
			text += "!"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
	}
}
