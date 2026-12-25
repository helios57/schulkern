package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/i18n"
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
		{"unknown in the release catalog", nil, `app: SCHULKERN_FEATURES names the unknown feature "fixture" (known: epochs, schedules, comm, meals, learning, health, logins, absences, bus, care, safety, weekplans)`},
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

// operatorEmail is the operator's address of an installation.
const operatorEmail = "betrieb@example.ch"

// installation starts the app with the fixture feature in its catalog and the given features enabled.
type installation struct {
	t    *testing.T
	app  *App
	base string
	box  *testfx.Mailbox
	// files is the directory of the blob store.
	files string
	// sockets are the open sockets of socket, closed by stop; stopped is set by stop.
	sockets []*testfx.Socket
	stopped bool
}

func startWithFixture(t *testing.T, enabled ...string) *installation {
	t.Helper()
	return startInstallation(t, testfx.NewPool(t), enabled, []feature.Feature{fixtureFeature(nil)})
}

// startInstallation starts the app on the database of pool with the catalog (nil: the release catalog) and the features enabled; stop
// shuts it down, which a later start on the same database waits for.
func startInstallation(t *testing.T, pool *pgxpool.Pool, enabled []string, catalog []feature.Feature) *installation {
	t.Helper()
	fake := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, fake)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	origin, _ := url.Parse(base)
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Env: EnvDevelopment, BaseURL: origin, BlobDir: t.TempDir(), Features: enabled, FieldKeys: keys, OperatorEmail: operatorEmail}
	a, err := Start(context.Background(), cfg, Options{
		Clock: fake, Listener: ln, DB: pool.Config().ConnConfig, Log: quiet(), Mailer: box,
		Features: catalog,
	})
	if err != nil {
		t.Fatal(err)
	}
	in := &installation{files: cfg.BlobDir, t: t, app: a, base: base, box: box}
	t.Cleanup(in.stop)
	return in
}

// stop shuts the installation down once.
func (in *installation) stop() {
	if in.stopped {
		return
	}
	in.stopped = true
	http.DefaultClient.CloseIdleConnections()
	for _, s := range in.sockets {
		s.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := in.app.Shutdown(ctx); err != nil {
		in.t.Errorf("Shutdown: %v", err)
	}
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

// signIn signs Mirjam (a guardian: no second factor) in with a link and returns her cookies.
func (in *installation) signIn() []*http.Cookie {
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
	return res.Cookies()
}

// socket signs Mirjam in and opens the app's socket.
func (in *installation) socket() *testfx.RPC {
	in.t.Helper()
	ticketRes := in.post("/auth/ws-ticket", "", in.signIn())
	var ticket struct{ Ticket string }
	if err := json.NewDecoder(ticketRes.Body).Decode(&ticket); err != nil || ticketRes.StatusCode != 200 {
		in.t.Fatalf("ticket: %d %v", ticketRes.StatusCode, err)
	}
	s := testfx.Handshake(in.t, in.base+httpapi.RPCPath, in.base, httpapi.Subprotocol, httpapi.TicketPrefix+ticket.Ticket)
	if s.Status != http.StatusSwitchingProtocols {
		in.t.Fatalf("upgrade: %d", s.Status)
	}
	in.sockets = append(in.sockets, s)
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

// UJ-13.E2: a client calls GetPlan of epochs.v1 on an installation where epochs is disabled: UNIMPLEMENTED, and its job stays
// queued. The same database started again with epochs enabled serves the feature on the people it holds, without a migration step.
//
// @UJ-13.E2
func TestStart_aDisabledFeatureIsUnimplementedAndEnablingItNeedsNoMigration(t *testing.T) {
	const getPlan = "/schulkern.epochs.v1.PlanService/GetPlan"
	pool := testfx.NewPool(t)
	ctx := context.Background()
	migrations := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	people := func() (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM students`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before, students := migrations(), people()

	off := startInstallation(t, pool, nil, nil)
	rpc := off.socket()
	var me corev1.WhoAmIResponse
	if code, msg := rpc.Unary("/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &me); code != 0 || len(me.Features) != 0 {
		t.Fatalf("WhoAmI: %d %s, features %v", code, msg, me.Features)
	}
	if code, _ := rpc.Unary(getPlan, &epochsv1.GetPlanRequest{}, &epochsv1.GetPlanResponse{}); code != int(codes.Unimplemented) {
		t.Fatalf("GetPlan with epochs off answers %d, want UNIMPLEMENTED", code)
	}
	if err := jobs.Enqueue(ctx, pool, off.app.clock.Now(), jobs.New{Feature: "epochs", Kind: "epochs.enrolment_open"}); err != nil {
		t.Fatal(err)
	}
	if err := off.app.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := pool.QueryRow(ctx, `SELECT status FROM background_jobs WHERE kind = 'epochs.enrolment_open'`).Scan(&state); err != nil || state != "QUEUED" {
		t.Fatalf("a job of the disabled feature is %s (%v), want QUEUED", state, err)
	}
	// Criterion 4, no route while off: the real route of the API, PlanService/GetPlan with a personal key, is refused as
	// not implemented while epochs is off, and works once it is on. The job above is the only handler of the feature and stays
	// queued; the maintenance hook, which runs while a feature is off, is TestNight_theRetentionRunsWhileHealthIsOff.
	secret := personalKey(t, pool, "mirjam@example.ch")
	if code, body := callAPI(t, off.base, secret, getPlan); code != http.StatusNotImplemented {
		t.Fatalf("GetPlan through the API with epochs off answers %d %s, want 501", code, body)
	}
	off.stop()

	on := startInstallation(t, pool, []string{"epochs"}, nil)
	rpc = on.socket()
	me = corev1.WhoAmIResponse{}
	if code, msg := rpc.Unary("/schulkern.core.v1.SessionService/WhoAmI", &corev1.WhoAmIRequest{}, &me); code != 0 || !slices.Equal(me.Features, []string{"epochs"}) {
		t.Fatalf("WhoAmI: %d %s, features %v", code, msg, me.Features)
	}
	if code, _ := rpc.Unary(getPlan, &epochsv1.GetPlanRequest{}, &epochsv1.GetPlanResponse{}); code == int(codes.Unimplemented) {
		t.Fatal("GetPlan with epochs on is still UNIMPLEMENTED")
	}
	if code, body := callAPI(t, on.base, secret, getPlan); code == http.StatusNotImplemented || code == http.StatusNotFound || code >= 500 {
		t.Fatalf("GetPlan through the API with epochs on answers %d %s, want the feature to answer", code, body)
	}
	if migrations() != before || people() != students {
		t.Fatalf("enabling the feature changed the database: %d migrations (was %d), %d students (was %d)", migrations(), before, people(), students)
	}
}

// personalKey gives the person a valid personal API key (the school's API access set to all) and returns its text.
func personalKey(t *testing.T, pool *pgxpool.Pool, email string) string {
	t.Helper()
	secret := auth.APIKeyPrefix + strings.Repeat("A", auth.APIKeyLength-len(auth.APIKeyPrefix))
	sum := sha256.Sum256([]byte(secret))
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE school_settings SET api_access = 'all'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO api_keys (user_id, name, key_hash, mode, roles, created_at, expires_at)
		SELECT user_id, 'Test', $2, 'WRITE', roles, $3, $4 FROM users WHERE email = $1`,
		email, sum[:], testfx.FixtureStart(), testfx.FixtureStart().AddDate(0, 0, 30)); err != nil {
		t.Fatal(err)
	}
	return secret
}

// callAPI posts an empty request to a method of the REST API with the key.
func callAPI(t *testing.T, base, secret, fullMethod string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1"+fullMethod, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// A push is read on a locked phone, by anybody: its text is the topic of the kind and never what a renderer writes, which can name a child. A new
// kind of notice needs a topic of its own (notify.RegisterTopic).
func TestNotices_everyKindHasANeutralTopic(t *testing.T) {
	var names []string
	for _, f := range Catalog() {
		names = append(names, f.Name)
	}
	x := startInstallation(t, testfx.NewPool(t), names, nil)
	kinds := x.app.notices.Kinds()
	if len(kinds) < 60 {
		t.Fatalf("only %d kinds", len(kinds))
	}
	for kind := range kinds {
		for _, l := range i18n.Locales {
			topic, known := notify.NeutralTopic(l, kind)
			if !known || topic == "" || strings.ContainsAny(topic, "{}·") {
				t.Errorf("%s in %s: %q, known %v", kind, l, topic, known)
			}
			text, err := push.Text(l, kind, "01a29e53-d6f6-7d80-b6c7-47448ca07b82")
			if err != nil || string(text) != `{"title":"`+topic+`","url":"/notifications/01a29e53-d6f6-7d80-b6c7-47448ca07b82","tag":"01a29e53-d6f6-7d80-b6c7-47448ca07b82"}` {
				t.Errorf("%s in %s: %s, %v", kind, l, text, err)
			}
		}
	}
}

// The calendar of a child holds what the enabled features know (ADR-24): core's holidays alone, and the half-days as soon as the school switches
// them on.
func TestCalendar_followsTheFeatures(t *testing.T) {
	for _, c := range []struct {
		features []string
		kinds    string
	}{{[]string{"comm"}, "holiday"}, {[]string{"comm", "schedules"}, "holiday lesson"}} {
		in := startInstallation(t, testfx.NewPool(t), c.features, nil)
		var got commv1.GetChildCalendarResponse
		if code, msg := in.socket().Unary("/schulkern.comm.v1.ChildCalendarService/GetChildCalendar", &commv1.GetChildCalendarRequest{
			From: &commonv1.LocalDate{Year: 2027, Month: 2, Day: 15}, Until: &commonv1.LocalDate{Year: 2027, Month: 2, Day: 28}}, &got); code != 0 {
			t.Fatalf("%v: %d %s", c.features, code, msg)
		}
		var kinds []string
		for _, e := range got.Entries {
			kinds = append(kinds, e.Kind)
		}
		slices.Sort(kinds)
		if text := strings.Join(slices.Compact(kinds), " "); text != c.kinds {
			t.Errorf("%v: %s, want %s", c.features, text, c.kinds)
		}
		in.stop()
	}
}

// REQ-CUST-GOV-064, #418: whatever hangs on an enrolment ends with the last school day, so every feature says what it does with the next school
// year. A new feature without a word fails here; one that owes its part keeps every year from being released while it is on.
func TestCatalog_everyFeatureSaysWhatItDoesWithTheNextSchoolYear(t *testing.T) {
	var all, owing []string
	for _, f := range Catalog() {
		all = append(all, f.Name)
		switch y := f.SchoolYear; {
		case y.Nothing == "" && y.Owed == "":
			t.Errorf("the feature %s does not say what it keeps per school year: set feature.Feature.SchoolYear (docs/architecture/SCHOOL-YEAR.md §6)", f.Name)
		case y.Nothing != "" && y.Owed != "":
			t.Errorf("the feature %s keeps nothing per school year and owes something all the same", f.Name)
		case y.Owed != "":
			owing = append(owing, f.Name)
		}
	}
	slices.Sort(owing)
	reg, err := feature.New(Catalog(), all)
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.Unready(); !slices.Equal(got, owing) {
		t.Errorf("a release would wait for %v, want %v", got, owing)
	}
	if reg, err = feature.New(Catalog(), []string{"epochs"}); err != nil || len(reg.Unready()) != 0 {
		t.Errorf("a feature that is off keeps no year from being released: %v %v", reg.Unready(), err)
	}
}

// UJ-11.S70, issue #509: the page of a notice has one button that says where it leads, for every kind, every role it is read in and every language. A kind that
// leads to a page without a text of its own (notify leads.go) fails here.
func TestNotices_everyKindSaysWhereItLeads(t *testing.T) {
	var names []string
	for _, f := range Catalog() {
		names = append(names, f.Name)
	}
	x := startInstallation(t, testfx.NewPool(t), names, nil)
	id := "01a29e53-d6f6-7d80-b6c7-47448ca07b82"
	readers := map[string]struct {
		roles authz.Role
		sight authz.StudentSight
	}{
		"the student": {authz.RoleStudentOS, authz.StudentSight{Own: true}}, "a guardian": {authz.RoleGuardian, authz.StudentSight{Guardian: true}},
		"a teacher": {authz.RoleTeacher, authz.StudentSight{}}, "a secretary": {authz.RoleSecretary, authz.StudentSight{}}, "a school admin": {authz.RoleSchoolAdmin, authz.StudentSight{}},
		"the care staff": {authz.RoleCareStaff, authz.StudentSight{}}, "the kitchen": {authz.RoleKitchenStaff, authz.StudentSight{}},
	}
	seen := map[string]bool{}
	for kind, renderer := range x.app.notices.Kinds() {
		for who, r := range readers {
			for _, p := range []notify.Params{{}, {Before: "1", After: "2", Subject: "3", Message: "x"}, {Before: "2026-11-02|2026-11-13", After: "2026-11-02|2026-11-13", Subject: "OPENED"}, {After: "left"}} {
				for _, student := range []*notify.Student{{ID: id, FirstName: "Leo", LastName: "Keller", Sight: r.sight}, nil} {
					if student == nil && renderer.AboutStudent {
						continue // such an entry without its student is not listed
					}
					for _, l := range i18n.Locales {
						text, ok := x.app.notices.Render(l, notify.View{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: id, Params: p, Student: student,
							Reader: authz.Subject{UserID: id, Roles: r.roles}})
						if !ok || text.Link == notify.NotificationsPath {
							continue
						}
						seen[text.Link] = true
						if text.Button == "" || text.Button == i18n.T(l, i18n.NoticeToPage, nil) || strings.ContainsAny(text.Button, "{}") {
							t.Errorf("%s for %s in %s leads to %s: %q", kind, who, l, text.Link, text.Button)
						}
					}
				}
			}
		}
	}
	if len(seen) < 30 || !seen["/?student="+id] {
		t.Errorf("only %d pages: %v", len(seen), slices.Sorted(maps.Keys(seen)))
	}
}

// What a text says itself does not stand below it a second time, as if the person who made the change had written it.
func TestNotices_noMessageTwice(t *testing.T) {
	var names []string
	for _, f := range Catalog() {
		names = append(names, f.Name)
	}
	x := startInstallation(t, testfx.NewPool(t), names, nil)
	id := "01a29e53-d6f6-7d80-b6c7-47448ca07b82"
	for kind := range x.app.notices.Kinds() {
		for _, before := range []string{"", "1", "2026-11-02|2026-11-13", "approved", "2|2026-11-02", "BEHALF", "WAITLISTED"} {
			for _, after := range []string{"", "2", "2026-11-02|2026-11-13"} {
				v := notify.View{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: id,
					Params:  notify.Params{Before: before, After: after, Message: "ZMESSAGE", Subject: "3"},
					Student: &notify.Student{ID: id, FirstName: "Leo", LastName: "Keller", Sight: authz.StudentSight{Guardian: true}},
					Reader:  authz.Subject{UserID: id, Roles: authz.RoleGuardian | authz.RoleTeacher}}
				text, _ := x.app.notices.Render(i18n.DeCH, v)
				if strings.Contains(text.What, "ZMESSAGE") && x.app.notices.Message(i18n.DeCH, v) != "" {
					t.Errorf("%s (%q, %q) says the message in its text and shows it once more", kind, before, after)
				}
			}
		}
	}
	v := notify.View{Kind: notify.KindCoachChanged, Params: notify.Params{Before: "A", After: "B", Message: "ZMESSAGE"}, Student: &notify.Student{ID: id, FirstName: "Leo"}}
	if got := x.app.notices.Message(i18n.DeCH, v); got != "ZMESSAGE" {
		t.Errorf("what somebody wrote to the change of a coach: %q", got)
	}
}
