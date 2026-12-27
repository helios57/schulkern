package comm_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The communication (milestone 8A) on a clone of the fixtures. The feature is registered the way the installation does it
// (feature.Registry), so a test that goes through site also proves the wiring.

// monday is the day of UJ-04.S1: Lukas publishes on Monday 21 September 2026.
var monday = time.Date(2026, 9, 21, 10, 12, 0, 0, clock.Zurich)

type services struct {
	announcements commv1.AnnouncementServiceServer
	conferences   commv1.ConferenceServiceServer
	phones        commv1.PhoneListServiceServer
	consents      commv1.ConsentServiceServer
	messages      commv1.MessageServiceServer
	settings      commv1.CommSettingsServiceServer
	rounds        commv1.ConferenceRoundServiceServer
	notes         commv1.ConferenceNoteServiceServer
	childCalendar commv1.ChildCalendarServiceServer
	asks          commv1.ListRequestServiceServer
}

// RegisterService takes the feature's services from its registration.
func (s *services) RegisterService(_ *grpc.ServiceDesc, impl any) {
	if x, ok := impl.(commv1.AnnouncementServiceServer); ok {
		s.announcements = x
	}
	if x, ok := impl.(commv1.ConferenceServiceServer); ok {
		s.conferences = x
	}
	if x, ok := impl.(commv1.ConferenceRoundServiceServer); ok {
		s.rounds = x
	}
	if x, ok := impl.(commv1.ConferenceNoteServiceServer); ok {
		s.notes = x
	}
	if x, ok := impl.(commv1.PhoneListServiceServer); ok {
		s.phones = x
	}
	if x, ok := impl.(commv1.ConsentServiceServer); ok {
		s.consents = x
	}
	if x, ok := impl.(commv1.ChildCalendarServiceServer); ok {
		s.childCalendar = x
	}
	if x, ok := impl.(commv1.ListRequestServiceServer); ok {
		s.asks = x
	}
	if x, ok := impl.(commv1.MessageServiceServer); ok {
		s.messages = x
	}
	if x, ok := impl.(commv1.CommSettingsServiceServer); ok {
		s.settings = x
	}
}

type site struct {
	permissions *permissions.Service
	lists       *childlists.Service
	// directory is what a list is made of; a test adds fields of its own.
	directory *childdata.Directory
	hooks     *people.Hooks
	services
	t         *testing.T
	pool      *pgxpool.Pool
	clock     *clocktest.FakeClock
	runner    *jobs.Runner
	requests  *override.Service
	notices   *notify.Registry
	calendars *ical.Sources
	blobs     *blob.Store
	mux       *http.ServeMux
	people    *people.Service
	// groups are whom a teacher teaches beyond her class, as a feature with lessons would tell it, by teacher.
	groups map[string][]people.TaughtGroup
	// onDuty are the duties, as the care or a camp would tell them.
	onDuty []people.Duty
	// person is who the HTTP requests come from.
	person session.Principal
	woken  atomic.Int32
}

func newSite(t *testing.T) *site {
	t.Helper()
	return wire(t, testfx.NewPool(t), clocktest.NewFakeClock(monday))
}

// wire starts the feature on a pool.
func wire(t *testing.T, pool *pgxpool.Pool, c *clocktest.FakeClock) *site {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &site{t: t, pool: pool, clock: c, notices: notify.NewRegistry(), calendars: &ical.Sources{}, mux: http.NewServeMux()}
	var err error
	if s.blobs, err = blob.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.blobs.Close() })
	s.runner = jobs.NewRunner(s.pool, s.clock, log)
	registry := override.NewRegistry()
	hooks := &people.Hooks{}
	hooks.AddTaught(s)
	hooks.AddDuties(s)
	s.hooks = hooks
	s.people = people.NewService(pool, c, log, "").WithHooks(hooks)
	topics := notify.NewTopics()
	permissions.Register(s.notices, topics)
	s.permissions = permissions.NewService(pool, c, log, hooks, func() {})
	reg, err := feature.New([]feature.Feature{comm.Feature()}, []string{comm.Name})
	if err != nil {
		t.Fatal(err)
	}
	fields, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	directory := &childdata.Directory{}
	s.directory = directory
	directory.Add(childdata.School(hooks)...)
	s.lists = childlists.NewService(pool, c, log, directory, &duty.Hooks{}, fields)
	if err := reg.Start(feature.Deps{FieldKeys: fields, ChildLists: s.lists, Pool: s.pool, Clock: s.clock, Log: log, Notices: s.notices, Overrides: registry, Calendar: s.calendars, Topics: topics,
		People: hooks, Blobs: s.blobs, Wake: func() { s.woken.Add(1) },
		Person: func(*http.Request) (session.Principal, bool) { return s.person, s.person.UserID != "" }}, &s.services, s.runner); err != nil {
		t.Fatal(err)
	}
	reg.Routes(s.mux.Handle)
	s.requests = override.NewService(s.pool, s.clock, log, registry, nil)
	return s
}

// Teaching follows from the groups, whoever asks for a teacher or a student.
func (s *site) Teaching(_ context.Context, _ people.Querier, _ time.Time, teacher, student string) ([]people.Teaches, error) {
	var out []people.Teaches
	for t, groups := range s.groups {
		for _, g := range groups {
			for _, x := range g.Students {
				if (teacher == "" || teacher == t) && (student == "" || student == x) {
					out = append(out, people.Teaches{Teacher: t, Student: x})
				}
			}
		}
	}
	return out, nil
}

// Duties makes the site the feature with duties: those of the test that run at the moment, for every child.
func (s *site) Duties(_ context.Context, _ people.Querier, now time.Time, _ string) ([]people.Duty, error) {
	return slices.DeleteFunc(slices.Clone(s.onDuty), func(d people.Duty) bool { return !now.Before(d.Until) }), nil
}

// TaughtGroups makes the site the feature with lessons.
func (s *site) TaughtGroups(_ context.Context, _ people.Querier, _ time.Time, teacher string) ([]people.TaughtGroup, error) {
	if teacher != "" {
		return s.groups[teacher], nil
	}
	var all []people.TaughtGroup
	for _, groups := range s.groups {
		for _, g := range groups {
			if !slices.ContainsFunc(all, func(x people.TaughtGroup) bool { return x.ID == g.ID }) {
				all = append(all, g)
			}
		}
	}
	return all, nil
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func get[T any](s *site, sql string, args ...any) T {
	s.t.Helper()
	var x T
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&x); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return x
}

func (s *site) user(email string) string {
	s.t.Helper()
	return get[string](s, `SELECT user_id::text FROM users WHERE email = $1`, email)
}

func (s *site) principal(email string) session.Principal {
	s.t.Helper()
	return session.Principal{UserID: s.user(email), SessionID: "s", Roles: authz.Role(get[int32](s, `SELECT roles FROM users WHERE email = $1`, email))}
}

// as is the context of a call by the account with the address.
func (s *site) as(email string) context.Context {
	s.t.Helper()
	return session.WithPrincipal(context.Background(), s.principal(email))
}

// The people of the tests, by their addresses.
const (
	mirjam = "mirjam@example.ch"
	reto   = "reto@example.ch"
	sandra = "sandra@example.ch"
	daniel = "daniel.graf@example.ch"
	lukas  = "lukas.meier@example.ch"
	karin  = "karin.tobler@example.ch"
	andrea = "andrea.brunner@example.ch"
	nora   = "nora.keller@example.ch"
	hofer  = "miriam.hofer@example.ch"
)

func (s *site) class(name string) string {
	return get[string](s, `SELECT class_id::text FROM classes WHERE name = $1`, name)
}

func (s *site) student(first, last string) string {
	return get[string](s, `SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

// graf links Daniel Graf, information-only, to Ben Aeschlimann (UP-14: he reads and never acts).
func (s *site) graf(student string) {
	s.t.Helper()
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, _, _, err := people.LinkGuardian(context.Background(), tx, s.clock.Now(), time.Date(2026, 8, 17, 0, 0, 0, 0, time.UTC), student, people.NewGuardian{
			FirstName: "Daniel", LastName: "Graf", Email: daniel, Locale: i18n.DeCH, Status: "ACTIVE", Flags: people.Flags{InfoOnly: true}})
		return err
	}); err != nil {
		s.t.Fatal(err)
	}
}

// apart gives Reto and Sandra a household record each (PROFILES, UP-02).
func (s *site) apart() {
	s.t.Helper()
	for email, town := range map[string]string{reto: "Hofmatt", sandra: "Thun"} {
		s.exec(`WITH h AS (INSERT INTO households (street, postal_code, town, country_code) VALUES ('Dorfweg', '3000', $2, 'CH') RETURNING household_id)
			UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = $1::uuid`, s.user(email), town)
	}
}

func key() string { return uuid.New().String() }

func day(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

// want checks the code and the message of an error.
func (s *site) want(what string, err error, code codes.Code, message string) {
	s.t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		s.t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) run() {
	s.t.Helper()
	if _, err := s.runner.RunDue(context.Background()); err != nil {
		s.t.Fatal(err)
	}
}

// told lists the notices of a person as "what [message]", oldest first, as her list shows them.
func (s *site) told(email string) []string {
	s.t.Helper()
	p := s.principal(email)
	var out []string
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		z := s.clock.Now().In(clock.Zurich)
		list, _, err := notify.NewReader(s.notices).List(context.Background(), tx, authz.Subject{UserID: p.UserID, Roles: p.Roles},
			time.Date(z.Year(), z.Month(), z.Day(), 0, 0, 0, 0, time.UTC), i18n.DeCH, 0)
		for _, e := range list {
			if e.Message != "" {
				e.What += " [" + e.Message + "]"
			}
			out = append(out, e.What)
		}
		return err
	}); err != nil {
		s.t.Fatal(err)
	}
	slices.Reverse(out)
	return out
}

func (s *site) wantTold(email string, want ...string) {
	s.t.Helper()
	if got := s.told(email); !slices.Equal(got, want) {
		s.t.Errorf("%s was told:\n%s\nwant:\n%s", email, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
