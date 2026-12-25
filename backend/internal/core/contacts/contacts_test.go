package contacts_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// standsIn is a substitution of Simon for some students.
type standsIn struct{ simon, student string }

func (x standsIn) StandsInFor(_ context.Context, _ duty.Querier, _ time.Time, userID string) ([]string, error) {
	if userID != x.simon {
		return nil, nil
	}
	return []string{x.student}, nil
}

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *contacts.Service
	hook *duty.Hooks
	mael string
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	s := &site{t: t, pool: pool, hook: &duty.Hooks{}}
	s.svc = contacts.NewService(pool, clocktest.NewFakeClock(testfx.FixtureStart()), slog.New(slog.NewTextHandler(io.Discard, nil)), s.hook)
	s.mael = s.text(`SELECT student_id::text FROM students WHERE first_name = 'Mael'`)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT g.guardian_id, k, n FROM guardians g JOIN users u USING (user_id),
		(VALUES ('WORK', '+41440004344'), ('MOBILE', '+41790004344')) AS p (k, n) WHERE u.first_name = 'Sandra'`)
	return s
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

func (s *site) as(name string) context.Context {
	s.t.Helper()
	var id string
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text, roles FROM users WHERE first_name || ' ' || last_name = $1`, name).Scan(&id, &roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || (message != "" && status.Convert(err).Message() != message) {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) list(ctx context.Context) *corev1.ListEmergencyContactsResponse {
	s.t.Helper()
	out, err := s.svc.ListEmergencyContacts(ctx, &corev1.ListEmergencyContactsRequest{StudentId: s.mael})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func names(l *corev1.EmergencyContacts) string {
	var out []string
	for _, c := range l.GetContacts() {
		out = append(out, c.Name)
	}
	return strings.Join(out, ", ")
}

func (s *site) save(ctx context.Context, version int64, in *corev1.SaveEmergencyContactRequest) (*corev1.EmergencyContacts, error) {
	in.IdempotencyKey, in.StudentId, in.RowVersion = key(), s.mael, version
	out, err := s.svc.SaveEmergencyContact(ctx, in)
	return out.GetList(), err
}

func (s *site) up(ctx context.Context, version int64, id string) (*corev1.EmergencyContacts, error) {
	out, err := s.svc.MoveEmergencyContact(ctx, &corev1.MoveEmergencyContactRequest{IdempotencyKey: key(), StudentId: s.mael, RowVersion: version, ContactId: id})
	return out.GetList(), err
}

func (s *site) remove(ctx context.Context, version int64, id string) (*corev1.EmergencyContacts, error) {
	out, err := s.svc.RemoveEmergencyContact(ctx, &corev1.RemoveEmergencyContactRequest{IdempotencyKey: key(), StudentId: s.mael, RowVersion: version, ContactId: id})
	return out.GetList(), err
}

// Step UJ-06.S20 (Go): the guardians with custody are on the list by themselves; others are added, moved and removed; the parents cannot take each other
// off, and one whose custody ends leaves the list.
func TestContacts(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	sandra, reto := s.as("Sandra Wyss"), s.as("Reto Wyss")
	first := s.list(sandra)
	if names(first.List) != "Reto Wyss, Sandra Wyss" || !first.CanEdit || first.List.RowVersion != 0 || strings.Join(first.List.Contacts[1].Phones, " ") != "+41790004344 +41440004344" ||
		len(first.List.Contacts[0].Phones) != 0 || !first.List.Contacts[0].Guardian {
		t.Fatalf("before any change: %+v", first)
	}
	l, err := s.save(sandra, 0, &corev1.SaveEmergencyContactRequest{Name: " Eva Stalder ", Relationship: "Tante", Phones: []string{"079 000 43 46", ""}, Pickup: true})
	if err != nil || names(l) != "Reto Wyss, Sandra Wyss, Eva Stalder" || l.RowVersion != 1 {
		t.Fatalf("Eva added: %+v, %v", l, err)
	}
	eva := l.Contacts[2]
	if !eva.Pickup || eva.Guardian || eva.Relationship != "Tante" || strings.Join(eva.Phones, " ") != "+41790004346" {
		t.Errorf("Eva: %+v", eva)
	}
	if l, err = s.up(sandra, 1, l.Contacts[1].Id); err != nil || names(l) != "Sandra Wyss, Reto Wyss, Eva Stalder" {
		t.Fatalf("Sandra first: %+v, %v", l, err)
	}
	if l, err = s.save(reto, 2, &corev1.SaveEmergencyContactRequest{Name: "Paul Wyss", Relationship: "Grossvater", Phones: []string{"+41 44 000 33 68"}, Place: 1}); err != nil || names(l) != "Paul Wyss, Sandra Wyss, Reto Wyss, Eva Stalder" {
		t.Fatalf("Paul first: %+v, %v", l, err)
	}
	if l, err = s.save(sandra, 3, &corev1.SaveEmergencyContactRequest{ContactId: eva.Id, Name: "Eva Stalder", Phones: []string{"079 000 43 46", "044 000 43 46"}}); err != nil || l.Contacts[3].Pickup || len(l.Contacts[3].Phones) != 2 {
		t.Fatalf("Eva changed: %+v, %v", l, err)
	}
	same := func(what, got, wanted string) {
		t.Helper()
		if got != wanted {
			t.Errorf("%s: %s, want %s", what, got, wanted)
		}
	}
	same("who set Paul", s.text(`SELECT u.first_name FROM emergency_contacts c JOIN users u ON u.user_id = c.set_by WHERE c.name = 'Paul Wyss'`), "Reto")
	same("who set Eva", s.text(`SELECT u.first_name FROM emergency_contacts c JOIN users u ON u.user_id = c.set_by WHERE c.name = 'Eva Stalder'`), "Sandra")

	sandraID := l.Contacts[1].Id
	_, err = s.remove(reto, 4, sandraID)
	want(t, "the other parent", err, codes.FailedPrecondition, "guardian")
	_, err = s.save(reto, 4, &corev1.SaveEmergencyContactRequest{ContactId: sandraID, Name: "Sandra", Phones: []string{"079 000 00 00"}})
	want(t, "changing the other parent", err, codes.FailedPrecondition, "guardian")
	_, err = s.up(sandra, 4, l.Contacts[0].Id)
	want(t, "the first one up", err, codes.FailedPrecondition, "first")
	_, err = s.up(sandra, 3, l.Contacts[2].Id)
	want(t, "an old version", err, codes.Aborted, "stale")
	_, err = s.remove(sandra, 4, key())
	want(t, "an unknown contact", err, codes.NotFound, "contact")
	_, err = s.up(sandra, 4, key())
	want(t, "an unknown contact up", err, codes.NotFound, "contact")
	_, err = s.save(sandra, 4, &corev1.SaveEmergencyContactRequest{ContactId: key(), Name: "X", Phones: []string{"079 000 00 00"}})
	want(t, "an unknown contact changed", err, codes.NotFound, "contact")

	// Reto's custody ends: he is no longer on the list, and may no longer change it.
	s.exec(`UPDATE student_guardians SET custody = false WHERE guardian_id = $1::uuid`, l.Contacts[2].Id)
	same("without Reto", names(s.list(sandra).List), "Paul Wyss, Sandra Wyss, Eva Stalder")
	_, err = s.remove(reto, 4, eva.Id)
	want(t, "Reto without custody", err, codes.PermissionDenied, "student")
	req := &corev1.RemoveEmergencyContactRequest{IdempotencyKey: key(), StudentId: s.mael, RowVersion: 4, ContactId: eva.Id}
	for range 2 {
		out, err := s.svc.RemoveEmergencyContact(sandra, req)
		if err != nil || names(out.List) != "Paul Wyss, Sandra Wyss" {
			t.Fatalf("Eva removed, and again with the same key: %+v, %v", out, err)
		}
	}
	_, err = s.svc.MoveEmergencyContact(sandra, &corev1.MoveEmergencyContactRequest{IdempotencyKey: req.IdempotencyKey, StudentId: s.mael, RowVersion: 5, ContactId: eva.Id})
	want(t, "the key of another command", err, codes.InvalidArgument, "idempotency_key")
	// A child nobody has custody of keeps one contact.
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid`, s.mael)
	if l, err := contacts.Of(context.Background(), s.pool, duty.DayOf(testfx.FixtureStart()), s.mael); err != nil || len(l.Contacts) != 1 || l.Contacts[0].Name != "Paul Wyss" {
		t.Errorf("without a guardian: %+v, %v", l, err)
	}
	same("the live events", s.text(`SELECT count(*)::text FROM domain_events WHERE type = $1`, contacts.EventChanged), "5")
}

// The values of the form, the limit and the last contact.
func TestSave_refusals(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	sandra := s.as("Sandra Wyss")
	phone := []string{"079 000 43 46"}
	for name, tc := range map[string]struct {
		in    *corev1.SaveEmergencyContactRequest
		field string
	}{
		"no name":              {&corev1.SaveEmergencyContactRequest{Name: " ", Phones: phone}, "name"},
		"a long name":          {&corev1.SaveEmergencyContactRequest{Name: strings.Repeat("ä", 81), Phones: phone}, "name"},
		"a long relationship":  {&corev1.SaveEmergencyContactRequest{Name: "Eva", Relationship: strings.Repeat("ä", 41), Phones: phone}, "relationship"},
		"no phone":             {&corev1.SaveEmergencyContactRequest{Name: "Eva", Phones: []string{" "}}, "phones"},
		"three phones":         {&corev1.SaveEmergencyContactRequest{Name: "Eva", Phones: []string{phone[0], phone[0], phone[0]}}, "phones"},
		"a phone that is none": {&corev1.SaveEmergencyContactRequest{Name: "Eva", Phones: []string{"abends"}}, "phones"},
		"a contact without ID": {&corev1.SaveEmergencyContactRequest{Name: "Eva", ContactId: "eva", Phones: phone}, "contact_id"},
	} {
		_, err := s.save(sandra, 0, tc.in)
		want(t, name, err, codes.InvalidArgument, tc.field)
	}
	_, err := s.up(sandra, 0, "eva")
	want(t, "no ID, up", err, codes.InvalidArgument, "contact_id")
	_, err = s.remove(sandra, 0, "eva")
	want(t, "no ID, remove", err, codes.InvalidArgument, "contact_id")
	for _, tc := range []struct{ key, student, field string }{{"x", s.mael, "idempotency_key"}, {key(), "mael", "student_id"}} {
		_, err := s.svc.RemoveEmergencyContact(sandra, &corev1.RemoveEmergencyContactRequest{IdempotencyKey: tc.key, StudentId: tc.student, ContactId: key()})
		want(t, tc.field, err, codes.InvalidArgument, tc.field)
	}
	for i := range int64(contacts.MaxContacts - 2) {
		if _, err := s.save(sandra, i, &corev1.SaveEmergencyContactRequest{Name: "Eva", Phones: phone}); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.save(sandra, contacts.MaxContacts-2, &corev1.SaveEmergencyContactRequest{Name: "Eva", Phones: phone})
	want(t, "an eleventh", err, codes.FailedPrecondition, "full")
	_, err = s.svc.SaveEmergencyContact(context.Background(), &corev1.SaveEmergencyContactRequest{})
	want(t, "nobody", err, codes.Unauthenticated, "")
	_, err = s.svc.ListEmergencyContacts(context.Background(), &corev1.ListEmergencyContactsRequest{})
	want(t, "nobody reading", err, codes.Unauthenticated, "")
	_, err = s.svc.ListEmergencyContacts(sandra, &corev1.ListEmergencyContactsRequest{StudentId: "mael"})
	want(t, "no ID, list", err, codes.InvalidArgument, "student_id")
}

// Who reads the list: the family, the class teacher, the coach, a substitute and the office; nobody else, and nobody but a guardian with custody changes it.
func TestList_whoReads(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	for _, who := range []string{"Lukas Meier", "Karin Tobler", "Andrea Brunner"} {
		if got := s.list(s.as(who)); got.CanEdit || len(got.List.Contacts) != 2 {
			t.Errorf("%s: %+v", who, got)
		}
		_, err := s.up(s.as(who), 0, key())
		want(t, who+" changes", err, codes.PermissionDenied, "student")
	}
	for _, who := range []string{"Mirjam Keller", "Nora Keller", "Simon Hunziker", "Thomas Frei", "Elena Rossi", "Marc Bühler"} {
		_, err := s.svc.ListEmergencyContacts(s.as(who), &corev1.ListEmergencyContactsRequest{StudentId: s.mael})
		want(t, who, err, codes.PermissionDenied, "student")
	}
	_, err := s.svc.ListEmergencyContacts(s.as("Karin Tobler"), &corev1.ListEmergencyContactsRequest{StudentId: key()})
	want(t, "an unknown child", err, codes.PermissionDenied, "student")
	nora := s.text(`SELECT student_id::text FROM students WHERE first_name = 'Norah'`)
	if got, err := s.svc.ListEmergencyContacts(s.as("Nora Keller"), &corev1.ListEmergencyContactsRequest{StudentId: nora}); err != nil || got.CanEdit || len(got.List.Contacts) != 1 {
		t.Errorf("Nora's own: %+v, %v", got, err)
	}
	// Lukas, the class teacher, is Mael's guardian too: he keeps the list as a guardian and reads it as staff.
	s.exec(`UPDATE guardians SET user_id = (SELECT user_id FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier')
		WHERE user_id = (SELECT user_id FROM users WHERE first_name = 'Reto' AND last_name = 'Wyss')`)
	s.exec(`UPDATE users SET roles = roles | $1 WHERE first_name = 'Lukas' AND last_name = 'Meier'`, int32(authz.RoleGuardian))
	for _, tc := range []struct {
		view  *corev1.Role
		edits bool
	}{{corev1.Role_ROLE_GUARDIAN.Enum(), true}, {corev1.Role_ROLE_TEACHER.Enum(), false}, {nil, true}} {
		got, err := s.svc.ListEmergencyContacts(s.as("Lukas Meier"), &corev1.ListEmergencyContactsRequest{StudentId: s.mael, View: tc.view})
		if err != nil || got.CanEdit != tc.edits || len(got.List.Contacts) != 2 {
			t.Errorf("Lukas in the view %v: %+v, %v", tc.view, got, err)
		}
	}
	s.hook.Substitutions = standsIn{s.text(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`), s.mael}
	if got := s.list(s.as("Simon Hunziker")); got.CanEdit {
		t.Errorf("a substitute: %+v", got)
	}
	s.pool.Close()
	_, err = s.svc.ListEmergencyContacts(session.WithPrincipal(context.Background(), session.Principal{UserID: key(), SessionID: "s"}), &corev1.ListEmergencyContactsRequest{StudentId: s.mael})
	want(t, "without a database", err, codes.Internal, "internal")
}

// Two parents change the list at the same moment: one of them is told that it changed, and no change is lost.
func TestSave_atTheSameMoment(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	results := make(chan error, 2)
	for name, ctx := range map[string]context.Context{"Eva Stalder": s.as("Sandra Wyss"), "Paul Wyss": s.as("Reto Wyss")} {
		go func() {
			_, err := s.save(ctx, 0, &corev1.SaveEmergencyContactRequest{Name: name, Phones: []string{"079 000 43 46"}})
			results <- err
		}()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil {
		t.Fatal(a)
	}
	want(t, "the second", b, codes.Aborted, "stale")
	if l := s.list(s.as("Sandra Wyss")).List; len(l.Contacts) != 3 || l.RowVersion != 1 {
		t.Errorf("the list: %+v", l)
	}
}

// The whole list at once (the form of the families): the family puts it in its order, a guardian with custody always stays, and who entered a contact stays
// while nothing about her changes.
func TestReplace(t *testing.T) {
	s := newSite(t)
	day := duty.DayOf(testfx.FixtureStart())
	sandra := s.text(`SELECT user_id::text FROM users WHERE email = 'sandra@example.ch'`)
	role := s.text(`SELECT role_id::text FROM contact_roles ORDER BY name LIMIT 1`)
	replace := func(version int64, in ...contacts.Input) (l contacts.List, err error) {
		return l, s.inTx(func(tx pgx.Tx) error {
			l, err = contacts.Replace(context.Background(), tx, testfx.FixtureStart(), day, s.mael, sandra, version, in)
			return err
		})
	}
	was, err := contacts.Of(context.Background(), s.pool, day, s.mael)
	if err != nil {
		t.Fatal(err)
	}
	first, second := contacts.Input{ID: was.Contacts[0].ID}, contacts.Input{ID: was.Contacts[1].ID}
	rosa := contacts.Input{Name: "Rosa", RoleID: role, Phones: []string{"026 000 11 22"}}
	l, err := replace(0, second, second, rosa, contacts.Input{ID: key()})
	if err != nil || len(l.Contacts) != 3 || l.Contacts[0].ID != second.ID || l.Contacts[1].Name != "Rosa" || l.Contacts[1].Relationship == "" || l.Contacts[2].ID != first.ID {
		t.Fatalf("the list: %+v, %v", l, err)
	}
	rosa.ID = l.Contacts[1].ID
	s.exec(`UPDATE emergency_contacts SET set_at = '2026-01-01' WHERE contact_id = $1::uuid`, rosa.ID)
	if l, err = replace(1, first, rosa, second); err != nil || l.Contacts[1].ID != rosa.ID || s.text(`SELECT set_at::date::text FROM emergency_contacts WHERE contact_id = $1::uuid`, rosa.ID) != "2026-01-01" {
		t.Errorf("only another order: %+v, %v", l, err)
	}
	if _, err := replace(1, first); !errors.Is(err, contacts.ErrStale) {
		t.Errorf("an old version: %v", err)
	}
	var field contacts.InvalidError
	for want, in := range map[string]contacts.Input{"name": {Phones: rosa.Phones}, "role_id": {Name: "x", RoleID: key(), Phones: rosa.Phones}} {
		if _, err := replace(2, in); !errors.As(err, &field) || field.Field != want {
			t.Errorf("%s: %v", want, err)
		}
	}
	many := make([]contacts.Input, contacts.MaxContacts)
	for i := range many {
		many[i] = contacts.Input{Name: "x", Phones: rosa.Phones}
	}
	if _, err := replace(2, many...); !errors.Is(err, contacts.ErrFull) {
		t.Errorf("too many: %v", err)
	}
	s.exec(`UPDATE student_guardians SET custody = false WHERE student_id = $1::uuid`, s.mael)
	if _, err := replace(2); !errors.Is(err, contacts.ErrLast) {
		t.Errorf("nobody: %v", err)
	}
}
