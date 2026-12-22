package lists_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// standsIn lets one person stand in for the coach of one student.
type standsIn struct{ user, student string }

func (x standsIn) StandsInFor(_ context.Context, _ duty.Querier, _ time.Time, userID string) ([]string, error) {
	if userID != x.user {
		return nil, nil
	}
	return []string{x.student}, nil
}

type school struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	hooks *duty.Hooks
	svc   *lists.Service
	// The sites, two levels of the school and Mael, whose parents live apart.
	lernwil, spielhausen, mittelstufe, oberstufe, mael string
}

// newSchool is the school of UJ-17.S120: two sites, *3./4. Klasse* and *Basisstufe* in Spielhausen, and the levels Unterstufe, Mittelstufe and
// Oberstufe.
func newSchool(t *testing.T) *school {
	t.Helper()
	s := &school{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart()), hooks: &duty.Hooks{}}
	s.svc = lists.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), s.hooks)
	s.lernwil = s.text(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	s.spielhausen = s.text(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.exec(`UPDATE classes SET site_id = $1::uuid WHERE name IN ('Basisstufe', '3./4. Klasse')`, s.spielhausen)
	s.exec(`UPDATE school_levels SET name = 'Unterstufe', grade_from = 3, grade_to = 4 WHERE name = 'Primarschule'`)
	s.exec(`UPDATE school_levels SET name = 'Oberstufe' WHERE name = 'Orientierungsschule'`)
	s.mittelstufe = s.text(`INSERT INTO school_levels (name, grade_from, grade_to) VALUES ('Mittelstufe', 5, 8) RETURNING level_id::text`)
	s.oberstufe = s.text(`SELECT level_id::text FROM school_levels WHERE name = 'Oberstufe'`)
	s.mael = s.student("Mael Wyss")
	return s
}

func (s *school) text(sql string, args ...any) string {
	s.t.Helper()
	var v string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *school) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *school) student(name string) string {
	s.t.Helper()
	return s.text(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *school) user(name string) string {
	s.t.Helper()
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *school) guardian(name string) string {
	s.t.Helper()
	return s.text(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, s.user(name))
}

// as is the session of somebody by name with the roles of her account.
func (s *school) as(name string) context.Context {
	s.t.Helper()
	var roles int32
	id := s.user(name)
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}

// link makes somebody a guardian of a student with the rights.
func (s *school) link(name, student string, f people.Flags) {
	s.t.Helper()
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, _, _, err := people.LinkGuardian(ctx, tx, s.clock.Now(), duty.DayOf(s.clock.Now()), student, people.NewGuardian{UserID: s.user(name), Flags: f}); err != nil {
		s.t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		s.t.Fatal(err)
	}
}

func (s *school) role(guardian, student, role string) {
	s.t.Helper()
	s.exec(`INSERT INTO guardian_roles (student_id, guardian_id, role_id) SELECT $1::uuid, $2::uuid, role_id FROM contact_roles WHERE name = $3`, student, s.guardian(guardian), role)
}

// forbid records a pickup restriction of a guardian (by her name) or of somebody without an account.
func (s *school) forbid(student, name, period string) {
	s.t.Helper()
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, person_name, reference, valid_period, recorded_at)
		SELECT $1::uuid, g.id, CASE WHEN g.id IS NULL THEN $2::text END, 'KESB 2027-1', $3::daterange, '2027-01-01'
		FROM (SELECT (SELECT guardian_id FROM guardians JOIN users u USING (user_id) WHERE u.first_name || ' ' || u.last_name = $2::text) AS id) g`, student, name, period)
}

func idem() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// sent collects what a stream sends; the message number broken fails, 0 for none.
type sent[T any] struct {
	grpc.ServerStream
	ctx    context.Context
	got    []*T
	broken int
}

func (s *sent[T]) Context() context.Context { return s.ctx }
func (s *sent[T]) Send(m *T) error {
	if s.got = append(s.got, m); s.broken == len(s.got) {
		return status.Error(codes.Canceled, "gone")
	}
	return nil
}

func (s *school) phones(ctx context.Context) (*corev1.ListHead, []*corev1.PhoneListChild) {
	s.t.Helper()
	out := &sent[corev1.GetPhoneListResponse]{ctx: ctx}
	if err := s.svc.GetPhoneList(&corev1.GetPhoneListRequest{}, out); err != nil {
		s.t.Fatal(err)
	}
	var children []*corev1.PhoneListChild
	for i, m := range out.got {
		if (m.Head != nil) != (i == 0) {
			s.t.Errorf("piece %d: head %v", i, m.Head)
		}
		children = append(children, m.Children...)
	}
	return out.got[0].Head, children
}

func (s *school) child(ctx context.Context, id string) *corev1.PhoneListChild {
	s.t.Helper()
	_, list := s.phones(ctx)
	at := slices.IndexFunc(list, func(c *corev1.PhoneListChild) bool { return c.StudentId == id })
	if at < 0 {
		s.t.Fatalf("no child %s", id)
	}
	return list[at]
}

func (s *school) pdf(ctx context.Context, site, level string, ids ...string) string {
	s.t.Helper()
	out := &sent[corev1.ExportPhoneListResponse]{ctx: ctx}
	if err := s.svc.ExportPhoneList(&corev1.ExportPhoneListRequest{SiteId: site, LevelId: level, StudentIds: ids}, out); err != nil {
		s.t.Fatal(err)
	}
	var data []byte
	for _, m := range out.got {
		if m.File.FileName != "telefonliste-2027-01-11.pdf" {
			s.t.Errorf("the file is %q", m.File.FileName)
		}
		data = append(data, m.File.Data...)
	}
	return string(pdftest.Plain(data))
}

// person is a contact person in one line: "Vater Reto Wyss | MOBILE +41790004341 | reto@example.ch | ohne Sorgerecht".
func person(p *corev1.ContactPerson) string {
	parts := []string{strings.Join(strings.Fields(p.Role+" "+p.FirstName+" "+p.LastName), " ")}
	for _, n := range p.Phones {
		parts = append(parts, strings.TrimPrefix(n.Kind.String(), "PHONE_KIND_")+" "+n.Number)
	}
	if p.Email != "" {
		parts = append(parts, p.Email)
	}
	if p.NoCustody {
		parts = append(parts, "ohne Sorgerecht")
	}
	return strings.Join(parts, " | ")
}

func persons(list []*corev1.ContactPerson) []string {
	var out []string
	for _, p := range list {
		out = append(out, person(p))
	}
	return out
}

func homes(c *corev1.PhoneListChild) []string {
	var out []string
	for _, h := range c.Homes {
		out = append(out, strings.Join([]string{h.GetAddress().GetStreet(), h.GetAddress().GetTown(), strings.Join(h.Phones, "+"), strings.Join(h.Guardians, "+")}, "|"))
	}
	return out
}

// family gives Mael what UJ-17.S122 says: two homes, a grandmother and his mother's partner. The parents keep the order: Sandra first, then the
// grandmother, then Reto, then the partner.
func (s *school) family() {
	s.t.Helper()
	for _, x := range [][3]string{{"Reto", "Hofmatt", "Lernwil"}, {"Sandra", "Bernstrasse", "Thun"}} {
		s.exec(`WITH h AS (INSERT INTO households (street, postal_code, town, country_code) VALUES ($2, '3600', $3, 'CH') RETURNING household_id)
			UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE guardian_id = $1::uuid`, s.guardian(x[0]+" Wyss"), x[1], x[2])
	}
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, 'MOBILE', '+41790004341'), ($1::uuid, 'WORK', '+41440004342'),
		($2::uuid, 'MOBILE', '+41790004344'), ($2::uuid, 'PRIVATE', '+41330004345')`, s.guardian("Reto Wyss"), s.guardian("Sandra Wyss"))
	s.role("Reto Wyss", s.mael, "Vater")
	s.role("Sandra Wyss", s.mael, "Mutter")
	s.exec(`INSERT INTO emergency_contacts (student_id, contact_id, place, guardian_id, set_at) VALUES ($1::uuid, $2::uuid, 1, $2::uuid, '2027-01-01'), ($1::uuid, $3::uuid, 3, $3::uuid, '2027-01-01')`,
		s.mael, s.guardian("Sandra Wyss"), s.guardian("Reto Wyss"))
	s.exec(`INSERT INTO emergency_contacts (student_id, contact_id, place, name, relationship, phones, phone_kinds, email, role_id, set_at) VALUES
		($1::uuid, uuidv7(), 2, 'Verena Muster', 'Grossmutter', '{+41330004350,+41790004351}', '{}', NULL, NULL, '2027-01-01'),
		($1::uuid, uuidv7(), 4, 'Urs Hug', '', '{+41790004360,+41440004361}', '{MOBILE,WORK}', 'urs.hug@example.ch', (SELECT role_id FROM contact_roles WHERE name = 'Partner:in'), '2027-01-01')`, s.mael)
	s.exec(`INSERT INTO emergency_contact_lists VALUES ($1::uuid, 4)`, s.mael)
	s.exec(`UPDATE students SET mobile = '+41790004370', email = 'mael@example.ch' WHERE student_id = $1::uuid`, s.mael)
}

const (
	sandra = "Mutter Sandra Wyss | MOBILE +41790004344 | PRIVATE +41330004345 | sandra@example.ch"
	reto   = "Vater Reto Wyss | MOBILE +41790004341 | WORK +41440004342 | reto@example.ch"
	verena = "Grossmutter Verena Muster | PRIVATE +41330004350 | MOBILE +41790004351"
	urs    = "Partner:in Urs Hug | MOBILE +41790004360 | WORK +41440004361 | urs.hug@example.ch"
)
