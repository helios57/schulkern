package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

func TestLoadConfig_features(t *testing.T) {
	vars := map[string]string{
		"SCHULKERN_ENV": "development", "SCHULKERN_BASE_URL": "http://127.0.0.1:8080", "SCHULKERN_DB_URL": "postgres://x@postgres/schulkern",
		"SMTP_HOST": "mailpit", "SMTP_FROM": "schule@demo.schulkern.test", "SCHULKERN_BLOB_DIR": "/tmp/blobs",
	}
	cfg, err := LoadConfig(env(vars))
	if err != nil || cfg.Features != nil {
		t.Fatalf("without SCHULKERN_FEATURES: %v %v", cfg.Features, err)
	}
	vars["SCHULKERN_FEATURES"] = " epochs , meals "
	if cfg, err = LoadConfig(env(vars)); err != nil || !slices.Equal(cfg.Features, []string{"epochs", "meals"}) {
		t.Fatalf("a list: %v %v", cfg.Features, err)
	}
	for _, bad := range []string{"epochs,,meals", "epochs,", ","} {
		vars["SCHULKERN_FEATURES"] = bad
		if _, err := LoadConfig(env(vars)); err == nil || !strings.Contains(err.Error(), "SCHULKERN_FEATURES must be a comma list of feature names without empty entries") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// The fixture feature of the wiring tests: one service, one route, one job.
var fixtureService = grpc.ServiceDesc{
	ServiceName: "schulkern.fixture.v1.FixtureService",
	HandlerType: (*any)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Ping",
		Handler: func(_ any, _ context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			in := new(commonv1.LocalDate)
			return in, dec(in)
		},
	}},
}

const fixturePing = "/schulkern.fixture.v1.FixtureService/Ping"

func fixtureFeature(register func(r *feature.Registrar) error) feature.Feature {
	if register == nil {
		register = func(r *feature.Registrar) error {
			r.Service(&fixtureService, struct{}{})
			r.Route("GET /api/v1/fixture/ping", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "pong")
			}))
			r.Job("fixture.tick", func(context.Context, jobs.Job) error { return nil })
			return nil
		}
	}
	return feature.Feature{Name: "fixture", Services: []*grpc.ServiceDesc{&fixtureService}, Register: register}
}

// A name the build does not know, and a feature that fails to register, refuse the start; the
// injected listener is closed and nothing keeps running.
func TestStart_refusesAnUnknownOrBrokenFeature(t *testing.T) {
	pool := testfx.NewPool(t)
	atRest := testfx.GoroutineBaseline(t)
	for _, c := range []struct {
		name    string
		catalog []feature.Feature
		want    string
	}{
		{"unknown in the release catalog", nil, `app: SCHULKERN_FEATURES names the unknown feature "fixture" (known: epochs)`},
		{"fails to register", []feature.Feature{fixtureFeature(func(*feature.Registrar) error { return errors.New("no settings") })},
			"app: feature: fixture: no settings"},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		cfg := Config{Env: EnvDevelopment, BlobDir: t.TempDir(), Features: []string{"fixture"}}
		_, err = Start(context.Background(), cfg, Options{Listener: ln, Log: quiet(), DB: pool.Config().ConnConfig, Features: c.catalog,
			Clock: clocktest.NewFakeClock(testfx.FixtureStart())})
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Fatalf("%s: %v, want %q", c.name, err, c.want)
		}
		if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("%s: the listener is open: %v", c.name, err)
		}
	}
	atRest()
}

// installation starts the app with the fixture feature in its catalog and the given features enabled.
type installation struct {
	t    *testing.T
	app  *App
	base string
	box  *testfx.Mailbox
}

func startWithFixture(t *testing.T, enabled ...string) *installation {
	t.Helper()
	pool := testfx.NewPool(t)
	fake := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, fake)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	origin, _ := url.Parse(base)
	cfg := Config{Env: EnvDevelopment, BaseURL: origin, BlobDir: t.TempDir(), Features: enabled}
	a, err := Start(context.Background(), cfg, Options{
		Clock: fake, Listener: ln, DB: pool.Config().ConnConfig, Log: quiet(), Mailer: box,
		Features: []feature.Feature{fixtureFeature(nil)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		http.DefaultClient.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
	})
	return &installation{t: t, app: a, base: base, box: box}
}

func (in *installation) post(path, body string, cookies []*http.Cookie) *http.Response {
	in.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, in.base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		in.t.Fatal(err)
	}
	in.t.Cleanup(func() { res.Body.Close() })
	return res
}

// socket signs Mirjam (a guardian: no second factor) in with a link and opens the app's socket.
func (in *installation) socket() *testfx.RPC {
	in.t.Helper()
	const mirjam = "mirjam@example.ch"
	if res := in.post("/auth/magic-link", `{"email":"`+mirjam+`"}`, nil); res.StatusCode != 200 {
		in.t.Fatalf("magic link: %d", res.StatusCode)
	}
	if err := in.app.Quiesce(context.Background()); err != nil {
		in.t.Fatal(err)
	}
	mails := in.box.To(in.t, mirjam)
	_, token, found := strings.Cut(mails[len(mails)-1].Text, in.base+"/login/confirm#")
	if !found {
		in.t.Fatal("no sign-in link")
	}
	res := in.post("/auth/magic-link/confirm", `{"token":"`+strings.Fields(token)[0]+`"}`, nil)
	if res.StatusCode != 200 {
		in.t.Fatalf("confirm: %d", res.StatusCode)
	}
	ticketRes := in.post("/auth/ws-ticket", "", res.Cookies())
	var ticket struct{ Ticket string }
	if err := json.NewDecoder(ticketRes.Body).Decode(&ticket); err != nil || ticketRes.StatusCode != 200 {
		in.t.Fatalf("ticket: %d %v", ticketRes.StatusCode, err)
	}
	s := testfx.Handshake(in.t, in.base+httpapi.RPCPath, in.base, httpapi.Subprotocol, httpapi.TicketPrefix+ticket.Ticket)
	if s.Status != http.StatusSwitchingProtocols {
		in.t.Fatalf("upgrade: %d", s.Status)
	}
	return testfx.NewRPC(in.t, s)
}

// The feature switch through the whole wiring (slice K7): the same build with the fixture feature
// enabled and disabled. Enabled: WhoAmI lists it, its route answers, its job runs, its service
// exists (and is authorised like every RPC: the fixture has no rule, so it is denied). Disabled:
// WhoAmI lists nothing, its RPC is UNIMPLEMENTED, its route is the page's, its job stays queued.
func TestStart_theFeatureSwitchThroughTheWholeWiring(t *testing.T) {
	for _, c := range []struct {
		enabled  []string
		features []string
		rpc      int
		route    bool
		job      string
	}{
		{[]string{"fixture"}, []string{"fixture"}, 7, true, "DONE"},
		{nil, nil, 12, false, "QUEUED"},
	} {
		in := startWithFixture(t, c.enabled...)
		rpc := in.socket()
		var me corev1.WhoAmIResponse
		if code, msg := rpc.Unary("/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &me); code != 0 || !slices.Equal(me.Features, c.features) {
			t.Fatalf("enabled %v: WhoAmI %d %s, features %v, want %v", c.enabled, code, msg, me.Features, c.features)
		}
		var out commonv1.LocalDate
		if code, _ := rpc.Unary(fixturePing, &commonv1.LocalDate{}, &out); code != c.rpc {
			t.Fatalf("enabled %v: the fixture's RPC answers %d, want %d", c.enabled, code, c.rpc)
		}
		if code, body := status(t, in.base+"/api/v1/fixture/ping"); (code == 200 && body == "pong") != c.route {
			t.Fatalf("enabled %v: the fixture's route: %d %q", c.enabled, code, body)
		}
		ctx := context.Background()
		if err := jobs.Enqueue(ctx, in.app.pool, in.app.clock.Now(), jobs.New{Feature: "fixture", Kind: "fixture.tick"}); err != nil {
			t.Fatal(err)
		}
		if err := in.app.Quiesce(ctx); err != nil {
			t.Fatal(err)
		}
		var state string
		if err := in.app.pool.QueryRow(ctx, `SELECT status FROM background_jobs WHERE kind = 'fixture.tick'`).Scan(&state); err != nil || state != c.job {
			t.Fatalf("enabled %v: the fixture's job is %s (%v), want %s", c.enabled, state, err, c.job)
		}
	}
}
