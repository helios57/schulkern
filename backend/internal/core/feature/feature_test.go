package feature_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The fixture feature: one proto service with a unary and a server-streaming method (written by
// hand in the shape of generated code, so no proto package exists for it), a route, a job, a fact
// handler, a notice and an import kind. It records what reached it.

const (
	ping  = "/schulkern.fixture.v1.FixtureService/Ping"
	watch = "/schulkern.fixture.v1.FixtureService/Watch"
)

type fixtureServer interface {
	Ping(context.Context, *commonv1.LocalDate) (*commonv1.LocalDate, error)
}

var fixtureService = grpc.ServiceDesc{
	ServiceName: "schulkern.fixture.v1.FixtureService",
	HandlerType: (*fixtureServer)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Ping",
		Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			in := new(commonv1.LocalDate)
			if err := dec(in); err != nil {
				return nil, err
			}
			return srv.(fixtureServer).Ping(ctx, in)
		},
	}},
	Streams: []grpc.StreamDesc{{
		StreamName:    "Watch",
		ServerStreams: true,
		Handler: func(_ any, stream grpc.ServerStream) error {
			return stream.SendMsg(&commonv1.LocalDate{Year: 2027})
		},
	}},
}

type pinger struct{}

// Ping answers the next day.
func (pinger) Ping(_ context.Context, d *commonv1.LocalDate) (*commonv1.LocalDate, error) {
	return &commonv1.LocalDate{Year: d.Year, Month: d.Month, Day: d.Day + 1}, nil
}

type absenceChanged struct{ studentID string }

func (absenceChanged) FactName() string { return "StudentAbsenceChanged" }

type record struct {
	registered bool
	facts      []string
	jobs       int
}

func fixture(rec *record) feature.Feature {
	return feature.Feature{
		Name:     "fixture",
		Services: []*grpc.ServiceDesc{&fixtureService},
		Register: func(r *feature.Registrar) error {
			rec.registered = true
			if r.Name() != "fixture" || r.Pool == nil || r.Clock == nil || r.Log == nil {
				return errors.New("the registrar lacks core's parts")
			}
			r.Service(&fixtureService, pinger{})
			r.Route("GET /api/v1/fixture/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "pong")
			}))
			r.Job("fixture.tick", func(context.Context, jobs.Job) error {
				rec.jobs++
				return nil
			})
			r.OnFact("StudentAbsenceChanged", func(ctx context.Context, tx pgx.Tx, f feature.Fact) error {
				// The handler runs in the source transaction: it sees what the transaction wrote.
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_temp.absences`).Scan(&n); err != nil {
					return err
				}
				if n != 1 {
					return errors.New("the handler does not see the source transaction")
				}
				rec.facts = append(rec.facts, f.(absenceChanged).studentID)
				return nil
			})
			r.Notice("fixture.reminder", func(locale string, payload []byte) (feature.Notice, error) {
				return feature.Notice{Title: "Erinnerung", Body: locale + ":" + string(payload)}, nil
			})
			r.ImportKind("fixture.catalog", func(context.Context, pgx.Tx, map[string][]byte, bool) error { return nil })
			return nil
		},
	}
}

type site struct {
	t      *testing.T
	pool   *pgxpool.Pool
	runner *jobs.Runner
	reg    *feature.Registry
	rpc    *wsgrpc.Server
	web    *httptest.Server
	fake   *clocktest.FakeClock
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// start builds the registry for the catalog with the enabled names and starts it on a plain
// NgGoRPC server (no authorization) and a real job runner.
func start(t *testing.T, catalog []feature.Feature, enabled ...string) *site {
	t.Helper()
	s := &site{t: t, pool: testfx.NewPool(t), fake: clocktest.NewFakeClock(testfx.FixtureStart()), rpc: wsgrpc.NewServer(wsgrpc.ServerOption{})}
	s.runner = jobs.NewRunner(s.pool, s.fake, quiet())
	reg, err := feature.New(catalog, enabled)
	if err != nil {
		t.Fatal(err)
	}
	s.reg = reg
	if err := reg.Start(feature.Deps{Pool: s.pool, Clock: s.fake, Log: quiet()}, s.rpc, s.runner); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	reg.Routes(mux.Handle)
	s.web = httptest.NewServer(mux)
	t.Cleanup(func() {
		s.web.Close()
		_ = s.rpc.Shutdown(context.Background())
	})
	return s
}

func (s *site) get(path string) (int, string) {
	s.t.Helper()
	res, err := http.Get(s.web.URL + path)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// enqueue queues a job of the fixture and runs what is due; it returns the job's status.
func (s *site) enqueueAndRun() string {
	s.t.Helper()
	ctx := context.Background()
	if err := jobs.Enqueue(ctx, s.pool, s.fake.Now(), jobs.New{Feature: "fixture", Kind: "fixture.tick"}); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.runner.RunDue(ctx); err != nil {
		s.t.Fatal(err)
	}
	var state string
	if err := s.pool.QueryRow(ctx, `SELECT status FROM background_jobs WHERE kind = 'fixture.tick'`).Scan(&state); err != nil {
		s.t.Fatal(err)
	}
	return state
}

// publish writes a row and publishes the fact in one transaction, which commits only without error.
func (s *site) publish(f feature.Fact) error {
	s.t.Helper()
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE absences (student_id text) ON COMMIT DROP; INSERT INTO absences VALUES ('s1')`); err != nil {
		s.t.Fatal(err)
	}
	if err := s.reg.Publish(ctx, tx, f); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func TestRegistry_anEnabledFeatureRegistersEverything(t *testing.T) {
	rec := &record{}
	s := start(t, []feature.Feature{fixture(rec)}, "fixture")
	if !rec.registered || !slices.Equal(s.reg.Enabled(), []string{"fixture"}) {
		t.Fatalf("registered %v, enabled %v", rec.registered, s.reg.Enabled())
	}
	if s.reg.Unimplemented(ping) {
		t.Fatal("an enabled feature's method is reported as unimplemented")
	}

	rpc, _ := testfx.ServePipe(t, s.rpc, nil)
	var next commonv1.LocalDate
	if code, msg := rpc.Unary(ping, &commonv1.LocalDate{Year: 2027, Month: 1, Day: 11}, &next); code != 0 || next.Day != 12 {
		t.Fatalf("Ping: %d %s, %v", code, msg, &next)
	}

	if code, body := s.get("/api/v1/fixture/ping"); code != 200 || body != "pong" {
		t.Fatalf("the route: %d %q", code, body)
	}
	if state := s.enqueueAndRun(); state != "DONE" || rec.jobs != 1 {
		t.Fatalf("the job is %s after %d runs", state, rec.jobs)
	}
	if err := s.publish(absenceChanged{studentID: "s1"}); err != nil || !slices.Equal(rec.facts, []string{"s1"}) {
		t.Fatalf("the fact: %v, handled %v", err, rec.facts)
	}
	n, ok, err := s.reg.RenderNotice("fixture.reminder", "de-CH", []byte("x"))
	if !ok || err != nil || n != (feature.Notice{Title: "Erinnerung", Body: "de-CH:x"}) {
		t.Fatalf("the notice: %v %v %v", n, ok, err)
	}
	if imp, ok := s.reg.Importer("fixture.catalog"); !ok || imp(context.Background(), nil, nil, true) != nil {
		t.Fatal("the import kind is missing")
	}
}

func TestRegistry_aDisabledFeatureRegistersNothingAndAnswersUnimplemented(t *testing.T) {
	rec := &record{}
	s := start(t, []feature.Feature{fixture(rec)})
	if rec.registered || len(s.reg.Enabled()) != 0 {
		t.Fatalf("registered %v, enabled %v", rec.registered, s.reg.Enabled())
	}
	for method, want := range map[string]bool{
		ping: true, watch: true, "/schulkern.core.v1.SessionService/WhoAmI": false, "schulkern.fixture.v1.FixtureService": false, "": false,
	} {
		if got := s.reg.Unimplemented(method); got != want {
			t.Errorf("Unimplemented(%q) = %v", method, got)
		}
	}

	// The service's stubs answer UNIMPLEMENTED (12), the unary and the stream method.
	rpc, _ := testfx.ServePipe(t, s.rpc, nil)
	var next commonv1.LocalDate
	if code, _ := rpc.Unary(ping, &commonv1.LocalDate{Year: 2027}, &next); code != 12 {
		t.Fatalf("Ping: %d, want 12", code)
	}
	stream := rpc.Open(watch, &commonv1.LocalDate{})
	if r := rpc.Next(stream); !r.Done || r.Code != 12 {
		t.Fatalf("Watch: %+v, want UNIMPLEMENTED", r)
	}

	if code, _ := s.get("/api/v1/fixture/ping"); code != 404 {
		t.Fatalf("the route: %d, want 404", code)
	}
	// The job's data is kept: it stays queued, nobody runs it.
	if state := s.enqueueAndRun(); state != "QUEUED" || rec.jobs != 0 {
		t.Fatalf("the job is %s after %d runs", state, rec.jobs)
	}
	if err := s.publish(absenceChanged{studentID: "s1"}); err != nil || len(rec.facts) != 0 {
		t.Fatalf("the fact: %v, handled %v", err, rec.facts)
	}
	if _, ok, err := s.reg.RenderNotice("fixture.reminder", "de-CH", nil); ok || err != nil {
		t.Fatal("a disabled feature renders a notice")
	}
	if _, ok := s.reg.Importer("fixture.catalog"); ok {
		t.Fatal("a disabled feature has an import kind")
	}
}

// On the installation's transport a disabled feature's RPC is UNIMPLEMENTED for everyone, before
// authorization; an enabled one is authorised as usual (no rule for the fixture: denied).
func TestRegistry_unimplementedComesBeforeAuthorization(t *testing.T) {
	claims := &wsgrpc.TicketClaims{Subject: "u1", SessionID: "s1", Roles: []string{"GUARDIAN"}}
	for _, c := range []struct {
		enabled []string
		code    int
	}{{nil, 12}, {[]string{"fixture"}, 7}} {
		reg, err := feature.New([]feature.Feature{fixture(&record{})}, c.enabled)
		if err != nil {
			t.Fatal(err)
		}
		srv := httpapi.NewRPCServer(nil, nil, reg.Unimplemented)
		pool := testfx.NewPool(t)
		fake := clocktest.NewFakeClock(testfx.FixtureStart())
		if err := reg.Start(feature.Deps{Pool: pool, Clock: fake, Log: quiet()}, srv, jobs.NewRunner(pool, fake, quiet())); err != nil {
			t.Fatal(err)
		}
		rpc, disconnect := testfx.ServePipe(t, srv, claims)
		var next commonv1.LocalDate
		if code, _ := rpc.Unary(ping, &commonv1.LocalDate{}, &next); code != c.code {
			t.Errorf("enabled %v: Ping %d, want %d", c.enabled, code, c.code)
		}
		stream := rpc.Open(watch, &commonv1.LocalDate{})
		if r := rpc.Next(stream); !r.Done || r.Code != c.code {
			t.Errorf("enabled %v: Watch %+v, want %d", c.enabled, r, c.code)
		}
		disconnect()
		_ = srv.Shutdown(context.Background())
	}
}

// A failing handler stops the others and its error reaches the caller, which rolls back.
func TestRegistry_aFailingFactHandlerRollsBack(t *testing.T) {
	second := false
	failing := feature.Feature{Name: "first", Register: func(r *feature.Registrar) error {
		r.OnFact("StudentAbsenceChanged", func(context.Context, pgx.Tx, feature.Fact) error { return errors.New("no meal plan") })
		return nil
	}}
	other := feature.Feature{Name: "second", Register: func(r *feature.Registrar) error {
		r.OnFact("StudentAbsenceChanged", func(context.Context, pgx.Tx, feature.Fact) error { second = true; return nil })
		return nil
	}}
	s := start(t, []feature.Feature{failing, other}, "second", "first")
	if !slices.Equal(s.reg.Enabled(), []string{"first", "second"}) {
		t.Fatalf("enabled %v, want catalog order", s.reg.Enabled())
	}
	err := s.publish(absenceChanged{studentID: "s1"})
	if err == nil || !strings.Contains(err.Error(), "a handler of StudentAbsenceChanged: no meal plan") || second {
		t.Fatalf("publish: %v, second handler ran %v", err, second)
	}
}

func TestNew_refusesWhatItDoesNotKnow(t *testing.T) {
	ok := fixture(&record{})
	noop := func(*feature.Registrar) error { return nil }
	for _, c := range []struct {
		name    string
		catalog []feature.Feature
		enabled []string
		want    string
	}{
		{"an unknown name", []feature.Feature{ok}, []string{"nope"}, `SCHULKERN_FEATURES names the unknown feature "nope" (known: fixture)`},
		{"a name without a catalog", nil, []string{"epochs"}, `SCHULKERN_FEATURES names the unknown feature "epochs" (known: none)`},
		{"a name twice", []feature.Feature{ok}, []string{"fixture", "fixture"}, `SCHULKERN_FEATURES names the feature "fixture" twice`},
		{"an upper-case name", []feature.Feature{{Name: "Epochs", Register: noop}}, nil, `the name "Epochs" is not lower-case`},
		{"the core's name", []feature.Feature{{Name: "core", Register: noop}}, nil, `the name "core" is taken`},
		{"two features of one name", []feature.Feature{ok, ok}, nil, `the name "fixture" is taken`},
		{"no Register", []feature.Feature{{Name: "x"}}, nil, `x has no Register`},
		{"a service outside its package", []feature.Feature{{Name: "other", Services: []*grpc.ServiceDesc{&fixtureService}, Register: noop}}, nil,
			`other declares the service schulkern.fixture.v1.FixtureService outside its package schulkern.other`},
	} {
		if _, err := feature.New(c.catalog, c.enabled); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	reg, err := feature.New(nil, nil)
	if err != nil || reg.Enabled() != nil {
		t.Fatalf("core only: %v %v", reg.Enabled(), err)
	}
}

func TestStart_refusesWrongRegistrations(t *testing.T) {
	handler := func(context.Context, jobs.Job) error { return nil }
	render := func(string, []byte) (feature.Notice, error) { return feature.Notice{}, nil }
	importer := func(context.Context, pgx.Tx, map[string][]byte, bool) error { return nil }
	for _, c := range []struct {
		name     string
		services []*grpc.ServiceDesc
		register func(r *feature.Registrar) error
		want     string
	}{
		{"an undeclared service", nil, func(r *feature.Registrar) error { r.Service(&fixtureService, pinger{}); return nil },
			"the service schulkern.fixture.v1.FixtureService is not in its Services"},
		{"a declared service left out", []*grpc.ServiceDesc{&fixtureService}, func(*feature.Registrar) error { return nil },
			"fixture did not register its service schulkern.fixture.v1.FixtureService"},
		{"a service twice", []*grpc.ServiceDesc{&fixtureService}, func(r *feature.Registrar) error {
			r.Service(&fixtureService, pinger{})
			r.Service(&fixtureService, pinger{})
			return nil
		}, "the service schulkern.fixture.v1.FixtureService is registered twice"},
		{"a job of another name", nil, func(r *feature.Registrar) error { r.Job("epochs.draw", handler); return nil },
			`the job kind "epochs.draw" does not start with "fixture."`},
		{"a job named only by the prefix", nil, func(r *feature.Registrar) error { r.Job("fixture.", handler); return nil },
			`the job kind "fixture." does not start with "fixture."`},
		{"a job twice", nil, func(r *feature.Registrar) error { r.Job("fixture.a", handler); r.Job("fixture.a", handler); return nil },
			`the job kind "fixture.a" is registered twice`},
		{"a notice of another name", nil, func(r *feature.Registrar) error { r.Notice("reminder", render); return nil },
			`the notice kind "reminder" does not start with "fixture."`},
		{"a notice twice", nil, func(r *feature.Registrar) error {
			r.Notice("fixture.a", render)
			r.Notice("fixture.a", render)
			return nil
		},
			`the notice kind "fixture.a" is registered twice`},
		{"an import kind of another name", nil, func(r *feature.Registrar) error { r.ImportKind("roster", importer); return nil },
			`the import kind "roster" does not start with "fixture."`},
		{"an import kind twice", nil, func(r *feature.Registrar) error {
			r.ImportKind("fixture.a", importer)
			r.ImportKind("fixture.a", importer)
			return nil
		}, `the import kind "fixture.a" is registered twice`},
		{"Register fails", nil, func(*feature.Registrar) error { return errors.New("no settings") }, "feature: fixture: no settings"},
	} {
		reg, err := feature.New([]feature.Feature{{Name: "fixture", Services: c.services, Register: c.register}}, []string{"fixture"})
		if err != nil {
			t.Fatal(err)
		}
		srv := wsgrpc.NewServer(wsgrpc.ServerOption{})
		err = reg.Start(feature.Deps{}, srv, jobs.NewRunner(nil, nil, quiet()))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

func TestStart_onceAndNoRegistrationAfterwards(t *testing.T) {
	var kept *feature.Registrar
	reg, err := feature.New([]feature.Feature{{Name: "fixture", Register: func(r *feature.Registrar) error { kept = r; return nil }}}, []string{"fixture"})
	if err != nil {
		t.Fatal(err)
	}
	srv := wsgrpc.NewServer(wsgrpc.ServerOption{})
	runner := jobs.NewRunner(nil, nil, quiet())
	if err := reg.Start(feature.Deps{}, srv, runner); err != nil {
		t.Fatal(err)
	}
	if err := reg.Start(feature.Deps{}, srv, runner); err == nil || !strings.Contains(err.Error(), "Start was called twice") {
		t.Fatalf("a second Start: %v", err)
	}
	for name, late := range map[string]func(){
		"service": func() { kept.Service(&fixtureService, pinger{}) },
		"route":   func() { kept.Route("GET /x", http.NotFoundHandler()) },
		"job":     func() { kept.Job("fixture.x", nil) },
		"fact":    func() { kept.OnFact("X", nil) },
		"notice":  func() { kept.Notice("fixture.x", nil) },
		"import":  func() { kept.ImportKind("fixture.x", nil) },
		"denied":  func() { kept.OnDenied(nil) },
	} {
		func() {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(r.(string), "registered after Register returned") {
					t.Errorf("a %s after Register: %v", name, r)
				}
			}()
			late()
		}()
	}
}

// WakeJobs is safe where nothing runs jobs, and wakes the runner where one does (slice 8A.1).
func TestDeps_WakeJobs(t *testing.T) {
	feature.Deps{}.WakeJobs()
	woken := 0
	feature.Deps{Wake: func() { woken++ }}.WakeJobs()
	if woken != 1 {
		t.Errorf("woken %d times", woken)
	}
}

// A changed school year reaches every feature that keeps something by it, on or off, in their order; the first refusal ends it, and it is found again
// (people.YearHeldError).
func TestRegistry_everyFeatureFollowsTheSchoolYear(t *testing.T) {
	var followed []string
	part := func(name string, refuse error) feature.Feature {
		return feature.Feature{Name: name, Register: func(*feature.Registrar) error { return nil },
			YearMoved: func(_ context.Context, _ pgx.Tx, m people.YearMove, on bool) error {
				followed = append(followed, fmt.Sprint(name, " ", m.YearID, " ", on))
				return refuse
			}}
	}
	plain := feature.Feature{Name: "plain", Register: func(*feature.Registrar) error { return nil }}
	reg, err := feature.New([]feature.Feature{part("on", nil), plain, part("off", &people.YearHeldError{Names: []string{"Leo Keller"}}), part("last", nil)}, []string{"on"})
	if err != nil {
		t.Fatal(err)
	}
	var held *people.YearHeldError
	if err := reg.YearMoved(context.Background(), nil, people.YearMove{YearID: "y"}); !errors.As(err, &held) || held.Names[0] != "Leo Keller" {
		t.Errorf("the refusal: %v", err)
	}
	if want := []string{"on y true", "off y false"}; !slices.Equal(followed, want) {
		t.Errorf("followed %q, want %q", followed, want)
	}
}

// Slice 6A.1: the maintenance of every feature runs, on or off, and one that fails does not stop the next; a refused call reaches the enabled feature
// that owns the RPC and no other.
func TestRegistry_maintainsEveryFeatureAndTellsWhoWasRefused(t *testing.T) {
	ctx, now := context.Background(), testfx.FixtureStart()
	var ran, told []string
	part := func(name string, fail error) feature.Feature {
		return feature.Feature{
			Name: name,
			Register: func(r *feature.Registrar) error {
				r.OnDenied(func(_ context.Context, p session.Principal, method string, _ any) {
					told = append(told, name+" "+p.UserID+" "+method)
				})
				return nil
			},
			Maintain: func(_ context.Context, _ *pgxpool.Pool, at time.Time) error {
				ran = append(ran, name+" "+at.Format(time.TimeOnly))
				return fail
			},
		}
	}
	plain := feature.Feature{Name: "plain", Register: func(*feature.Registrar) error { return nil }}
	reg, err := feature.New([]feature.Feature{part("on", errors.New("no space")), plain, part("off", nil)}, []string{"on", "plain"})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Start(feature.Deps{}, wsgrpc.NewServer(wsgrpc.ServerOption{}), jobs.NewRunner(nil, nil, quiet())); err != nil {
		t.Fatal(err)
	}
	if err := reg.Maintain(ctx, nil, now); err == nil || err.Error() != "feature: maintaining on: no space" {
		t.Errorf("the failing part is not named: %v", err)
	}
	if want := []string{"on 08:00:00", "off 08:00:00"}; !slices.Equal(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
	for _, method := range []string{"/schulkern.on.v1.S/M", "/schulkern.off.v1.S/M", "/schulkern.plain.v1.S/M", "/schulkern.core.v1.S/M"} {
		reg.Denied(ctx, session.Principal{UserID: "u"}, method, nil)
	}
	if want := []string{"on u /schulkern.on.v1.S/M"}; !slices.Equal(told, want) {
		t.Errorf("told %q, want %q", told, want)
	}
}
