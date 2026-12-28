// Package app wires one installation: configuration, the database pool, the
// migrations, the job runner with the mailer, the session engine and the HTTP
// server. cmd/schulkern (release) and
// cmd/schulkern-e2e (test build, ADR-11) start the same wiring; the test
// build only injects a settable clock, a listener on a free port and its
// database clone.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	wsgrpc "github.com/helios57/NgGoRPC/wsgrpc/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/account"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/audit/auditrpc"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/auth/oidc"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/chores"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/feedback"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/push"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear/yearrpc"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	"github.com/helios57/schulkern/backend/internal/core/staff"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	epochcatalog "github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	eventsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	"github.com/helios57/schulkern/backend/internal/httpapi"
	"github.com/helios57/schulkern/backend/internal/migrate"
	"github.com/helios57/schulkern/backend/migrations"
	"github.com/helios57/schulkern/backend/web"
)

// poolMaxConns is the pool size of OPERATIONS-AND-DEPLOYMENT §1.
const poolMaxConns = 16

// Options are the injected parts. The zero value is the release wiring.
type Options struct {
	Clock    clock.Clock     // default: clock.SystemClock
	Listener net.Listener    // default: listen on Config.ListenAddr
	DB       *pgx.ConnConfig // default: parsed from Config.DBURL
	Log      *slog.Logger    // default: slog.Default()
	// Mailer sends the emails; default: SMTP as configured (Config.SMTP). The test build passes one
	// that tags every recipient with its database (cmd/schulkern-e2e).
	Mailer notify.Mailer
	// Features is the catalog of features the installation knows; nil: the build's (Catalog).
	// Config.Features picks the enabled ones from it.
	Features []feature.Feature
	// OAuth are the sign-in providers (Google, Microsoft); nil: the ones configured (Config.Google,
	// Config.Microsoft) at their real endpoints. The test build passes its local providers.
	OAuth []oidc.Provider
	// PushAllowed decides which push services are called; nil: those of the browsers (push.KnownService). The test build passes its local one.
	PushAllowed func(*url.URL) bool
	// Substitutions says who stands in for whom now; nil: nobody, as long as no feature knows it. The test build passes the one its test names.
	Substitutions duty.Substitutions
}

// App is a running installation.
type App struct {
	clock      clock.Clock
	log        *slog.Logger
	pool       *pgxpool.Pool
	http       *http.Server
	rpc        *wsgrpc.Server
	api        *httpapi.API
	listener   net.Listener
	jobs       *jobs.Runner
	notices    *notify.Registry
	stopJobs   context.CancelFunc
	jobsDone   <-chan struct{}     // closed when the job runner has stopped
	migrations []migrate.Migration // loaded once at start; /readyz compares the database with them
	served     chan struct{}       // closed when the server has stopped serving
	serveErr   error               // why it stopped, nil after a Shutdown; read only after served is closed
	busyMu     sync.Mutex
	busy       map[net.Conn]struct{} // HTTP connections with a request in flight
	blobs      *blob.Store
	hub        *events.Hub
	relay      *events.Relay
	stopRelay  context.CancelFunc
	relayDone  chan struct{} // closed when the relay has stopped
	features   *feature.Registry
}

// minFreeDisk is the share of the blob volume that must be free for /readyz (OPERATIONS §3.8).
const minFreeDisk = 0.10

// Stats are the figures the leak check reads after every test (AGENTS.md §6.6).
type Stats struct {
	Connections int64 `json:"connections"` // open connections with a request or a socket on them
	Streams     int64 `json:"streams"`     // open RPC streams
	Subscribers int64 `json:"subscribers"` // event subscribers (slice K4)
	// Refused socket handshakes since the start: by the ticket check (AuthRejected) and by the
	// Origin policy (ConnectionsRejected); UJ-01.E2 and E3 read them.
	AuthRejected        uint64 `json:"auth_rejected"`
	ConnectionsRejected uint64 `json:"connections_rejected"`
}

// Start connects to the database, applies pending migrations and serves. It
// owns an injected listener from the first line on: when Start fails, the
// listener is closed.
func Start(ctx context.Context, cfg Config, opts Options) (_ *App, err error) {
	a := &App{clock: opts.Clock, log: opts.Log, listener: opts.Listener, served: make(chan struct{}), busy: map[net.Conn]struct{}{},
		relayDone: make(chan struct{})}
	defer func() {
		if err == nil {
			return
		}
		if a.listener != nil {
			_ = a.listener.Close()
		}
		if a.stopJobs != nil {
			a.stopJobs()
			<-a.jobsDone
		}
		if a.stopRelay != nil {
			a.stopRelay()
			<-a.relayDone
		}
		if a.pool != nil {
			a.pool.Close()
		}
		if a.blobs != nil {
			_ = a.blobs.Close()
		}
	}()
	if a.clock == nil {
		a.clock = clock.SystemClock{}
	}
	if a.log == nil {
		a.log = slog.Default()
	}
	// A school's installation never has the demo mode, whatever built the Config (REQ-TECH-QA-012).
	if cfg.Demo && cfg.Env == EnvProduction {
		return nil, errors.New("app: SCHULKERN_DEMO is refused in production")
	}
	// The feature switch first: a name the build does not know refuses the start (ADR-24).
	catalog := opts.Features
	if catalog == nil {
		catalog = Catalog()
	}
	if a.features, err = feature.New(catalog, cfg.Features); err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.DBURL)
	if err != nil {
		// pgx repeats the DSN in its error; it may hold a password.
		return nil, errors.New("app: SCHULKERN_DB_URL is not a valid PostgreSQL connection string")
	}
	if opts.DB != nil {
		poolCfg.ConnConfig = opts.DB
	}
	poolCfg.MaxConns = poolMaxConns
	// Only a mode of pgx that nothing here uses reads this cache; each connection would hold it empty, 100 KB.
	poolCfg.ConnConfig.DescriptionCacheCapacity = 0
	// Whoever a pickup restriction names reads a school without the child (REQ-CUST-SAFE-012).
	peopleHooks := &people.Hooks{}
	keeper := people.NewKeeper(a.clock, a.log, peopleHooks)
	poolCfg.PrepareConn = keeper.PrepareConn

	if a.migrations, err = migrate.Load(migrations.FS); err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if err := a.migrate(ctx, poolCfg.ConnConfig); err != nil {
		return nil, err
	}
	if a.pool, err = pgxpool.NewWithConfig(ctx, poolCfg); err != nil {
		return nil, fmt.Errorf("app: creating the database pool: %w", err)
	}
	// The pool's first connection is made here, not by whoever asks first: the job runner looks at
	// once, and an installation that says "serving" has reached its database.
	if err := a.pool.Ping(ctx); err != nil {
		return nil, errors.New("app: the database pool cannot connect")
	}
	if err := recordKeys(ctx, a.pool, a.clock.Now(), cfg.FieldKeys); err != nil {
		return nil, err
	}
	if a.blobs, err = blob.Open(cfg.BlobDir); err != nil {
		return nil, errors.New("app: SCHULKERN_BLOB_DIR cannot be opened as the blob directory")
	}

	// The job runner, the mailer and the session engine (slice K2).
	mailer := opts.Mailer
	if mailer == nil {
		mailer = &notify.SMTP{
			Addr: cfg.SMTP.Addr(), User: cfg.SMTP.User, Password: cfg.SMTP.Password, From: cfg.SMTP.From,
			Clock: a.clock, Log: a.log,
			// Mail to the demo domains leaves only in development, where the server is Mailpit (REQ-TECH-DB-007).
			DeliverReserved: cfg.Env == EnvDevelopment,
		}
	}
	// The watchdog's mail goes to the operator, whom the installation names; everything else passes
	// the demo's guard: on the public demo, mail to any other domain is never sent (REQ-TECH-QA-012).
	operatorMailer := mailer
	// Every other mail carries the school's logo and colour (slice 5A.1).
	mailer = notify.NewBranded(mailer, a.pool)
	if cfg.Demo && cfg.DemoMailDomain != "" {
		mailer = notify.Guard{Next: mailer, Domain: cfg.DemoMailDomain, Log: a.log}
	}
	a.jobs = jobs.NewRunner(a.pool, a.clock, a.log)
	baseURL := ""
	if cfg.BaseURL != nil {
		baseURL = cfg.BaseURL.String()
	}
	// The demo sign-in exists only on a demo instance (SCHULKERN_DEMO=1, never in production).
	demo := cfg.Demo && cfg.Env != EnvProduction
	// Google and Microsoft (slice 1C.4), never on a demo instance: its personas are shared.
	providers := opts.OAuth
	if providers == nil {
		providers = cfg.OAuthProviders()
	}
	if demo {
		providers = nil
	}
	sessions := auth.New(auth.Options{Pool: a.pool, Clock: a.clock, Log: a.log, Mailer: mailer, BaseURL: baseURL, Wake: a.jobs.Wake, FieldKeys: cfg.FieldKeys, Demo: demo, OAuth: providers})
	sessions.Register(a.jobs)
	// The neutral emails of notices (slice 1A.8): written by the changes, mailed by the job runner.
	notify.NewSender(a.pool, mailer, baseURL, a.log).Register(a.jobs)
	// The watchdog (slice K8): the backup age and the restore-test results, mailed to the operator.
	dog := &watchdog{pool: a.pool, clock: a.clock, log: a.log, mailer: operatorMailer, operator: cfg.OperatorEmail, wake: a.jobs.Wake}
	dog.register(a.jobs)
	if err := dog.start(ctx); err != nil {
		return nil, fmt.Errorf("app: starting the watchdog: %w", err)
	}

	// The nightly maintenance of every feature, on or off, and the alarms about sealed data and the access log (slice 6A.1).
	// With it the visits that are over (REQ-CUST-GOV-056), and the days of the roles that a job of the day left behind (REQ-CUST-GOV-066); the runner starts when the people service is there.
	var peopleService *people.Service
	var permissionService *permissions.Service
	var choreService *chores.Service
	maintain := func(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
		// The files that no record names any more go last, when the features have dropped theirs.
		err := errors.Join(a.features.Maintain(ctx, pool, now), peopleService.ApplyRoleTerms(ctx), onsite.ForgetVisits(ctx, pool, now), familyform.Maintain(ctx, pool, now), permissionService.Maintain(ctx, now), choreService.Maintain(ctx, now), papers.Maintain(ctx, pool, now), childlists.Maintain(ctx, pool, now), letters.Maintain(ctx, pool, now))
		_, unused := a.blobs.RemoveUnused(ctx, pool, now)
		_, broken := a.blobs.RemoveBroken(now)
		return errors.Join(err, unused, broken)
	}
	guard := &security{pool: a.pool, clock: a.clock, log: a.log, ops: operatorMailer, mailer: mailer, operator: cfg.OperatorEmail, maintain: maintain, wake: a.jobs.Wake,
		logged: slices.Contains(a.features.Enabled(), accessLogFeature)}
	guard.register(a.jobs)
	if err := guard.start(ctx); err != nil {
		return nil, fmt.Errorf("app: starting the maintenance: %w", err)
	}

	// NgGoRPC on the shared mux (slice K3): tickets in PostgreSQL, every call through authz.
	// A refused call about the documents of somebody is noted, by whomever it was refused (slice 9B.47).
	var files *papers.Service
	refusedDocuments := func(ctx context.Context, p session.Principal, method string, req any) {
		files.Denied(ctx, p, method, req)
	}
	a.rpc = httpapi.NewRPCServer(cfg.BaseURL, sessions.Tickets(), a.features.Unimplemented, a.features.Denied, refusedDocuments)
	// The JSON API with personal keys (slice 1D.20, ADR-29): every service registers with both, so every RPC is
	// also POST /api/v1/{service}/{method}, through the same feature switch and authz.
	a.api = httpapi.NewAPI(sessions, a.clock, a.log, a.features.Unimplemented, a.features.Denied, refusedDocuments)
	ask := keeper.Guard(a.pool)
	rpc := httpapi.Registrar(a.rpc, a.api, func(ctx context.Context, method string, req any) (context.Context, error) {
		in, err := ask(ctx, method, req)
		if p, ok := session.PrincipalFrom(ctx); ok && grpcstatus.Code(err) == codes.PermissionDenied {
			refusedDocuments(ctx, p, method, req)
		}
		return in, err
	}, ranBefore(a.pool, a.log))
	build := Build()
	a.api.SetBuild(build)
	// The own account (slice 1C.2): appearance and language, read again by every WhoAmI.
	// The notification list (slice 1A.9): the core's renderers; an enabled feature registers its own.
	notices := notify.NewRegistry()
	a.notices = notices
	topics := notify.NewTopics() // the topics of the enabled features (slice 2E.3): the account page lists them
	accounts := account.NewService(a.pool, a.clock, a.log).WithNotifications(notify.NewReader(notices)).WithTopics(topics).
		WithSessions(sessions) // the session list and signing out (slice 1C.3)
	// Web Push (slice 8A.5), never on a demo instance: its personas are shared.
	pushes := push.New(push.Options{Pool: a.pool, Clock: a.clock, Log: a.log, Keys: cfg.FieldKeys, Notices: notify.NewReader(notices), BaseURL: baseURL, Off: demo, Allowed: opts.PushAllowed})
	pushes.Register(a.jobs)
	accountv1.RegisterAccountServiceServer(rpc, accounts.WithPush(pushes))
	// The shared tablets of the school (slice 3A.5), with the views of the enabled features.
	devices := account.NewDeviceService(a.pool, a.clock, a.log, sessions, func() []string { return authz.DeviceViews(a.features.Enabled()) })
	accountv1.RegisterDeviceServiceServer(rpc, devices)
	if err := devices.Register(ctx, a.jobs); err != nil {
		return nil, fmt.Errorf("app: starting the job of the devices: %w", err)
	}
	corev1.RegisterSessionServiceServer(rpc, session.New(sessions, a.clock, a.features.Enabled).Installation(string(cfg.Env), build).WithPreferences(accounts.Preferences).WithGradeLabels(func(ctx context.Context) ([]*corev1.GradeLabel, error) {
		labels, err := settings.ReadGradeLabels(ctx, a.pool)
		out := make([]*corev1.GradeLabel, 0, len(labels))
		for _, l := range labels {
			out = append(out, &corev1.GradeLabel{Grade: int32(l.Grade), Label: l.Label})
		}
		return out, err
	}).WithRoleNames(func(ctx context.Context) ([]*corev1.RoleName, error) {
		names, err := settings.ReadRoleNames(ctx, a.pool)
		return settingsrpc.RoleNamesProto(names), err
	}).WithYearReports(func(ctx context.Context, userID string, roles authz.Role) (bool, error) {
		if roles&(authz.RoleTeacher|authz.RoleCareStaff) == 0 {
			return false, nil
		}
		return peopleHooks.WritesReports(ctx, a.pool, a.clock.Now(), userID, roles.Has(authz.RoleTeacher))
	}).WithWeekPlans(func(ctx context.Context, userID string, roles authz.Role) (bool, error) {
		return peopleHooks.ShowsWeekPlans(ctx, a.pool, a.clock.Now(), userID, roles)
	}).WithChores(func(ctx context.Context, userID string, roles authz.Role) (bool, error) {
		if roles&(authz.RoleGuardian|authz.RoleStudentOS) == 0 {
			return false, nil
		}
		return chores.InMenu(ctx, a.pool, a.clock.Now(), userID)
	}).WithStudyTimeName(func(ctx context.Context) (string, error) { return peopleHooks.StudyTimeName(ctx, a.pool) }))
	// Signing out closes the session's sockets with 1008; its tickets go with the session row.
	sessions.OnSessionEnd(func(id string) { httpapi.CloseSession(a.rpc, id) })

	// The live chain (slice K4): the relay stamps the outbox and feeds the hub, the hub the streams.
	// The relay's first attempt to lead is awaited, so the installation serves with it settled.
	a.hub = events.NewHub()
	a.relay = events.NewRelay(a.pool, nil, a.hub, a.log)
	var runRelay context.Context
	runRelay, a.stopRelay = context.WithCancel(context.WithoutCancel(ctx))
	relayReady := make(chan struct{})
	go func() {
		a.relay.Run(runRelay, relayReady)
		close(a.relayDone)
	}()
	select {
	case <-relayReady:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	eventService := events.NewService(a.pool, a.hub).WithClock(a.clock).WithKept(func(ctx context.Context, userID string) ([]string, error) {
		return keeper.KeptFrom(ctx, a.pool, userID)
	}, people.KeptEventType).WithAlive(func(ctx context.Context, p session.Principal) {
		err := error(nil)
		if p.Device != "" {
			err = sessions.TouchDevice(ctx, p.SessionID)
		} else if p.SessionID != "" {
			err = sessions.EndIdle(ctx, p.SessionID)
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("a heartbeat failed", "class", "database")
		}
	})
	eventsv1.RegisterEventServiceServer(rpc, eventService)
	// The people (slices 1A.1–1A.3): a lock or a role change ends the person's sessions and closes
	// their sockets with 1008; a change of roles or of a guardian's link or rights revises the
	// person's live streams (AuthzFactsChanged).
	// Which half-days the children attend and who takes the billable lines: filled while the enabled features start.
	halfDays, invoices := &halfdays.Hooks{}, new(billing.Sink)
	// The requests to the owners of soft rules (slice 2D.4): the enabled features register the kinds they own.
	overrides := override.NewRegistry()
	corev1.RegisterOverrideServiceServer(rpc, override.NewService(a.pool, a.clock, a.log, overrides, a.jobs.Wake))
	endSessions := func(ids []string) {
		for _, id := range ids {
			httpapi.CloseSession(a.rpc, id)
		}
	}
	peopleService = people.NewService(a.pool, a.clock, a.log, cfg.DemoMailDomain).Attach(mailer, a.jobs, endSessions).OnFactsChanged(func(userIDs []string) {
		eventService.FactsChanged(context.WithoutCancel(ctx), userIDs)
	}).WithFieldKeys(cfg.FieldKeys).WithHooks(peopleHooks).WithRequests(func(ctx context.Context, db people.Querier, now time.Time, owner string) (int, *corev1.OldestRequest, error) {
		return overrides.Summary(ctx, db, now, owner)
	}).WithRecoveries(staff.OpenRecoveries).WithHalfDays(halfDays).WithInvoices(invoices.Invoiced)
	corev1.RegisterPickupServiceServer(rpc, peopleService.Pickup())
	// A staff member's recovery with two people (slice 5C.2): its approval ends her sessions with 1008.
	staffService := staff.NewService(a.pool, a.clock, a.log, cfg.DemoMailDomain, a.jobs.Wake, endSessions).WithPeople(peopleService).Register(a.jobs)
	peopleService.WithHandovers(staffService.OpenHandovers).OnLastRole(staffService.EndLastRole)
	corev1.RegisterStaffServiceServer(rpc, staffService)
	corev1.RegisterMasterDataServiceServer(rpc, peopleService)
	sessions.OnInvitationAccepted(people.InvitationAccepted)
	sessions.OnInvitationUndeliverable(people.InvitationUndeliverable)
	peopleService.OnInvitationPreview(sessions.InvitationPreview)
	corev1.RegisterFamilyServiceServer(rpc, peopleService.Family())
	corev1.RegisterFamilyChangeServiceServer(rpc, peopleService.FamilyChanges())
	// The school settings (slice 1B.1); the enabled features count what uses the lists (slice 2A.8).
	usages := &settings.Usages{}
	// A change of the time grids, the levels or the sites moves students to another grid: the streams of the
	// students and their guardians follow (AuthzFactsChanged, slice 2D.10).
	var schoolDates *dates.Service
	schoolSettings := settingsrpc.NewService(a.pool, a.clock, a.log, cfg.DemoMailDomain).WithUsages(usages).OnAPIAccessChanged(a.api.AccessChanged).OnCoDecideGradeChanged(func(ctx context.Context, tx pgx.Tx, change settings.CoDecideGradeChanged) error {
		return a.features.Publish(ctx, tx, change)
	}).OnYearMoved(func(ctx context.Context, tx pgx.Tx, now time.Time, actorID, yearID string, was, is settings.Calendar) error {
		days := func(c settings.Calendar) people.Days { return people.Days{From: c.First, To: c.Last.AddDate(0, 0, 1)} }
		m := people.YearMove{YearID: yearID, Was: days(was), Is: days(is), At: now, ActorID: actorID}
		err := people.MoveYear(ctx, tx, m)
		if err == nil {
			err = a.features.YearMoved(ctx, tx, m)
		}
		if held := (*people.YearHeldError)(nil); errors.As(err, &held) {
			return &settings.YearInUseError{Names: held.Names}
		}
		return err
	}).OnGridsChanged(func(ctx context.Context) {
		// It runs to its end also when whoever saved has gone (context.WithoutCancel), so every failure is one.
		rows, err := a.pool.Query(ctx, `
			SELECT user_id::text FROM students WHERE user_id IS NOT NULL UNION SELECT user_id::text FROM guardians WHERE user_id IS NOT NULL`)
		if err != nil {
			a.log.Error("grids: listing the families failed", "class", "database")
			return
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			a.log.Error("grids: listing the families failed", "class", "database")
			return
		}
		eventService.FactsChanged(ctx, ids)
	}).OnDaysOffChanged(func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, yearID string, before, after []settings.DayOff) error {
		return schoolDates.DaysOffChanged(ctx, tx, now, p, yearID, before, after)
	})
	corev1.RegisterSettingsServiceServer(rpc, schoolSettings)
	// The dates of the school year (issue #447): a holiday saved there or here is the same row, and a move tells the same people.
	schoolDates = dates.NewService(a.pool, a.clock, a.log, schoolSettings, a.jobs.Wake)
	corev1.RegisterSchoolDatesServiceServer(rpc, schoolDates)
	dates.Register(notices, topics)
	// The parts of the next school year that the team reads before its release (slice 9B.44), and the reminder after the deadline.
	parts := yearparts.NewService(a.pool, a.clock, a.log, a.jobs.Wake, map[yearparts.Part]yearparts.Content{yearparts.Dates: schoolDates.EarlyPart(),
		yearparts.Coaches: lists.EarlyCoaches(), yearparts.Classes: lists.EarlyClasses()})
	lists.Register(notices)
	corev1.RegisterYearPartServiceServer(rpc, parts)
	a.jobs.Register(yearparts.JobRemind, parts.Remind)
	// The audit trail (slice 1B.3): the school admin and the DPO read it; nothing changes an entry.
	corev1.RegisterGovernanceServiceServer(rpc, auditrpc.NewService(a.pool, a.log).WithKeys(sessions, a.clock))
	corev1.RegisterSchoolYearServiceServer(rpc, yearrpc.NewService(a.pool, a.clock, a.log).KeptBy(epochcatalog.HasEpochs, dates.HasDates, yearreport.HasTemplates).BeforeRemoval(parts.YearLeaves, a.jobs.Wake).Tells(parts.ChildrenChanged))
	// Who is expected and who is where: the features register what they know at start.
	who := &presence.Hooks{}
	there := onsite.NewHooks(who)
	// The staff plan (slice 7B.2): the settings keep the sites and levels it names.
	corev1.RegisterStaffPlanServiceServer(rpc, onsite.NewService(a.pool, a.clock, a.log, a.jobs.Wake).WithHooks(there))
	// The announced visits (slice 7B.8): their team is reminded by a job, and the night deletes them after their day.
	visits := onsite.NewVisits(a.pool, a.clock, a.log, a.jobs.Wake).WithHooks(there)
	corev1.RegisterVisitServiceServer(rpc, visits)
	a.jobs.Register(onsite.JobVisitRemind, visits.Remind)
	usages.Add(onsite.Uses{})
	usages.AddCalendar(onsite.Uses{})
	// The roster sync (slice 1A.4): dry run, commit and report of the two roster files.
	// A commit that changes classes or guardian links revises the live streams concerned.
	corev1.RegisterAdapterServiceServer(rpc, adapters.NewService(a.pool, a.clock, a.log, cfg.DemoMailDomain, peopleHooks).OnFactsChanged(func(userIDs []string) {
		eventService.FactsChanged(context.WithoutCancel(ctx), userIDs)
	}).WithFieldKeys(cfg.FieldKeys).Attach(a.jobs))

	// Whom the school calls about a student (slice 6A.1), and who is on duty and at school today: the enabled features say who is absent.
	dutyHooks := &duty.Hooks{Substitutions: opts.Substitutions}
	corev1.RegisterEmergencyContactServiceServer(rpc, contacts.NewService(a.pool, a.clock, a.log, dutyHooks))
	// The chore lists (slice 1D.1): an assignment's notices mail through the job runner; the settings keep the sites and levels a list names.
	choreService = chores.NewService(a.pool, a.clock, a.log, a.jobs.Wake).WithHooks(halfDays, who, there, dutyHooks)
	corev1.RegisterChoreServiceServer(rpc, choreService)
	usages.Add(chores.Uses{})
	corev1.RegisterContactListServiceServer(rpc, lists.NewService(a.pool, a.clock, a.log, dutyHooks))

	// The directory of the data of a child and the form of the families that fills it (slice 9B.18): the enabled features add their fields below.
	childData := &childdata.Directory{}
	childData.Add(childdata.Core(cfg.FieldKeys, peopleHooks, peopleService.DataChanged)...)
	childData.Add(childdata.School(peopleHooks)...)
	childData.AddSource(permissions.ChildData)
	// The lists the team puts together from it (slice 9B.21).
	childLists := childlists.NewService(a.pool, a.clock, a.log, childData, dutyHooks, cfg.FieldKeys)
	corev1.RegisterChildListServiceServer(rpc, childLists)
	forms := familyform.NewService(a.pool, a.clock, a.log, cfg.FieldKeys, childData, peopleHooks, a.jobs.Wake)
	corev1.RegisterFamilyFormServiceServer(rpc, forms)
	if err := forms.Start(ctx, a.jobs); err != nil {
		return nil, fmt.Errorf("app: starting the reminders of the form of the families: %w", err)
	}
	familyform.Register(notices, topics)
	// What the families allow (slice 9B.20): photos, the village at noon, whatever the school asks; what holds is one rule for core and the features.
	permissionService = permissions.NewService(a.pool, a.clock, a.log, peopleHooks, a.jobs.Wake)
	corev1.RegisterPermissionServiceServer(rpc, permissionService)
	permissions.Register(notices, topics)
	// The documents of the school (slice 9B.47): the settings keep the sites and levels its kinds name; a job of each morning reminds.
	files = papers.NewService(a.pool, a.clock, a.log, cfg.FieldKeys, a.blobs, childData, a.jobs.Wake).WithPerson(httpapi.PersonOf(sessions, a.log))
	corev1.RegisterDocumentServiceServer(rpc, files)
	papers.Register(notices, topics)
	usages.Add(papers.Uses{})
	if err := files.RegisterJobs(ctx, a.jobs); err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	// The letters of the school (slice 9B.49); the documents of a child say how many there are.
	letterService := letters.NewService(a.pool, a.clock, a.log, cfg.FieldKeys, childData, a.jobs.Wake)
	corev1.RegisterLetterServiceServer(rpc, letterService)
	corev1.RegisterCommuneServiceServer(rpc, letterService.Communes())
	if err := letterService.Start(ctx, a.jobs); err != nil {
		return nil, fmt.Errorf("app: starting the confirmations for the communes: %w", err)
	}
	letters.Register(notices)
	childData.AddFiles(letterService.Kept)

	// Feedback on a test build (ADR-25): everywhere but in production, which answers 404 and UNIMPLEMENTED.
	feedbackStore := feedback.NewStore(a.pool)
	routes := feedback.Disabled
	if cfg.Feedback() {
		corev1.RegisterFeedbackServiceServer(rpc, feedback.NewService(feedbackStore, a.blobs, a.clock, build, a.log))
		api := &feedback.HTTP{Store: feedbackStore, Blobs: a.blobs, Clock: a.clock, Log: a.log, Token: cfg.FeedbackToken}
		if cfg.BaseURL != nil {
			api.Base = cfg.BaseURL.String()
		}
		routes = api.Register
	}

	// The calendar files and subscriptions (slice 2E.2): core's, filled by the sources of the enabled features.
	calendar := &ical.Sources{}
	calendar.Add(ical.Holidays{}) // the school's calendar is core's
	calendar.Add(dates.CalendarSource{Clock: a.clock})
	calendars := ical.NewService(a.pool, a.clock, a.log, calendar).WithReading(func(ctx context.Context, p session.Principal) (context.Context, error) {
		return keeper.Reading(ctx, a.pool, p)
	})
	accountv1.RegisterCalendarServiceServer(rpc, calendars)
	corev1.RegisterOfficeCalendarServiceServer(rpc, ical.NewOffice(calendars, a.jobs.Wake))

	person := httpapi.PersonOf(sessions, a.log)
	around := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, _ := person(r) // nobody signed in reads as a family, whatever the route lets her read
			ctx, err := keeper.Reading(r.Context(), a.pool, p)
			if err != nil {
				dbfail.Log(a.log, "app", "reading a file of a feature", err)
				http.Error(w, "internal", http.StatusInternalServerError)
				return
			}
			h.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	// The enabled features (slice K7): services, jobs, routes, fact handlers, notices, import kinds.
	who.SetAttends(presence.ByWeek(halfDays))
	who.SetMiddays(presence.MiddaysByWeek(halfDays))
	if err := a.features.Start(feature.Deps{Pool: a.pool, Clock: a.clock, Log: a.log, Notices: notices, Usages: usages, People: peopleHooks, Events: eventService, Overrides: overrides, Calendar: calendar, Topics: topics, HalfDays: halfDays, Presence: who, Onsite: there, Billing: invoices,
		FieldKeys: cfg.FieldKeys, Duty: dutyHooks, Blobs: a.blobs, Person: person, Around: around, Wake: a.jobs.Wake, ChildData: childData, Letters: letterService, ChildLists: childLists}, rpc, a.jobs); err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	allRoutes := func(mux httpapi.Routes) {
		routes(mux)
		// A page of another account than the cookies uses none of them, as under /auth/.
		own := func(pattern string, h http.Handler) {
			mux.Handle(pattern, httpapi.OwnPage(sessions, a.log, pattern, h))
		}
		files.Routes(own)
		a.features.Routes(own)
	}

	if a.listener == nil {
		// The one place under internal/ that opens a listening socket (gate in ci/gates-inner.sh).
		if a.listener, err = net.Listen("tcp", cfg.ListenAddr); err != nil {
			return nil, fmt.Errorf("app: listening: %w", err)
		}
	}
	a.http = &http.Server{
		Handler: httpapi.NewHandler(httpapi.Options{
			Ready: a.Ready, Web: web.FS(), BaseURL: cfg.BaseURL,
			Auth: sessions, Clock: a.clock, Log: a.log, RPC: a.rpc, API: a.api, ICal: calendars, Routes: allRoutes,
			School: httpapi.SchoolSource{
				School:    func(ctx context.Context) (settings.School, error) { return settings.ReadSchool(ctx, a.pool) },
				ThemeCSS:  func(ctx context.Context) (string, error) { return settings.ThemeCSS(ctx, a.pool) },
				Theme:     func(ctx context.Context) (*corev1.ThemeState, error) { return settings.ReadTheme(ctx, a.pool) },
				Logo:      func(ctx context.Context) ([]byte, error) { return settings.ReadLogo(ctx, a.pool) },
				Languages: func(ctx context.Context) (settings.Languages, error) { return settings.ReadLanguages(ctx, a.pool) },
				Testing:   testBuild(cfg, build, demo),
				Providers: sessions.ProvidersOn,
			},
			Demo:    demoRoutes(demo, cfg.DemoMailDomain),
			Gallery: gallery(cfg, build),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnState:         a.trackConn,
	}
	// What only the start needed (the tables it built from) goes back to the system before the server says that it is
	// ready. Go would collect it by itself, but in an idle server only after about two minutes (REQ-TECH-SYS-001).
	debug.FreeOSMemory()
	// The runner looks for due jobs until Shutdown; what is due is decided by the clock.
	var runJobs context.Context
	runJobs, a.stopJobs = context.WithCancel(context.WithoutCancel(ctx))
	a.jobsDone = a.jobs.Start(runJobs)
	go func() {
		if err := a.http.Serve(a.listener); !errors.Is(err, http.ErrServerClosed) {
			a.serveErr = err
		}
		close(a.served)
	}()
	a.log.Info("serving", "addr", a.listener.Addr().String(), "env", string(cfg.Env))
	return a, nil
}

func (a *App) migrate(ctx context.Context, db *pgx.ConnConfig) error {
	conn, err := a.connect(ctx, db)
	if err != nil {
		return fmt.Errorf("app: connecting to the database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	applied, err := migrate.ApplyLoaded(ctx, conn, migrations.FS, a.migrations, a.clock.Now())
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	if applied > 0 {
		a.log.Info("migrations applied", "count", applied)
	}
	return nil
}

// connectPatience bounds the first connect at start: a new pod may reach its database only after
// the cluster's network policy has taken effect (OPERATIONS-AND-DEPLOYMENT §4).
const connectPatience = 60 * time.Second

// connect is pgx.ConnectConfig that retries, with a growing pause, while the database cannot be
// reached (connection refused, timeout, starting up). A refusal by the server itself (bad password,
// no such database) is final. The log line names no host and no credential.
func (a *App) connect(ctx context.Context, db *pgx.ConnConfig) (*pgx.Conn, error) {
	return connectPatiently(ctx, db, a.log)
}

// connectPatiently is connect for the commands that run without an App, such as `schulkern
// bootstrap`: the bootstrap Job starts next to a database that may not accept connections yet.
func connectPatiently(ctx context.Context, db *pgx.ConnConfig, log *slog.Logger) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, connectPatience)
	defer cancel()
	pause := 500 * time.Millisecond
	for {
		conn, err := pgx.ConnectConfig(ctx, db)
		if err == nil {
			return conn, nil
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code != "57P03" {
			return nil, err
		}
		log.Info("database not reachable yet, retrying", "in", pause.String())
		if clock.Wait(ctx, pause) != nil {
			// pgx repeats the DSN in some errors; the last one is not wrapped.
			return nil, errors.New("the database stayed unreachable")
		}
		pause = min(pause*2, 5*time.Second)
	}
}

// trackConn counts connections that carry a request; sockets are counted by wsgrpc.
func (a *App) trackConn(c net.Conn, state http.ConnState) {
	a.busyMu.Lock()
	defer a.busyMu.Unlock()
	if state == http.StateActive {
		a.busy[c] = struct{}{}
	} else {
		// Idle, closed or hijacked (a hijacked socket is counted by wsgrpc).
		delete(a.busy, c)
	}
}

// Addr is the address the server listens on.
func (a *App) Addr() net.Addr { return a.listener.Addr() }

// Done is closed when the server has stopped serving: after Shutdown, or by
// itself when its listener failed. Shutdown then returns why.
func (a *App) Done() <-chan struct{} { return a.served }

// Ready is the /readyz check: the database answers, the schema is current, the blob directory is
// writable and its volume more than 10 % free.
func (a *App) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	pending, err := migrate.Pending(ctx, a.pool, a.migrations)
	if err != nil {
		a.log.Warn("not ready", "check", "database")
		return err
	}
	if pending > 0 {
		a.log.Warn("not ready", "check", "migrations", "pending", pending)
		return fmt.Errorf("app: %d migrations pending", pending)
	}
	if err := a.blobs.Writable(); err != nil {
		a.log.Warn("not ready", "check", "blob_dir")
		return err
	}
	if free, err := a.blobs.FreeFraction(); err != nil || free < minFreeDisk {
		a.log.Warn("not ready", "check", "disk")
		return errors.New("app: the blob volume is nearly full")
	}
	return nil
}

// NoticeKinds are the kinds of notices the running installation renders, by name: a test walks them all (REQ-CUST-SAFE-012).
func (a *App) NoticeKinds() []string { return slices.Sorted(maps.Keys(a.notices.Kinds())) }

// Quiesce returns when the installation has nothing left to do at the current
// clock time: every due job has run, also one the runner had already started,
// and the outbox is drained: every committed event is stamped and handed to
// the streams. It runs the due work itself and does not wait for the runner's
// or the relay's next look. The test build calls it after moving the clock.
func (a *App) Quiesce(ctx context.Context) error {
	if _, err := a.jobs.RunDue(ctx); err != nil {
		return err
	}
	return a.relay.Drain(ctx)
}

// Settled returns when what starts with the server has come to rest: the first look of the job runner and what the relay stamps.
func (a *App) Settled(ctx context.Context) error {
	if err := a.jobs.Settled(ctx); err != nil {
		return err
	}
	return a.relay.Drain(ctx)
}

// Stats returns the live counters.
func (a *App) Stats() Stats {
	var rpc wsgrpc.ServerStats
	if a.rpc != nil {
		rpc = a.rpc.Stats()
	}
	var subscribers int64
	if a.hub != nil {
		subscribers = int64(a.hub.Count())
	}
	a.busyMu.Lock()
	defer a.busyMu.Unlock()
	return Stats{
		Connections: int64(len(a.busy)) + rpc.ActiveConnections, Streams: rpc.ActiveStreams, Subscribers: subscribers,
		AuthRejected: rpc.AuthRejected, ConnectionsRejected: rpc.ConnectionsRejected,
	}
}

// IdleDBConns is the number of database connections that wait for work: the pool's idle ones and
// the relay's own, which waits for notifications (the test build's leak check reads it).
func (a *App) IdleDBConns() int {
	if a.pool == nil {
		return 0
	}
	return int(a.pool.Stat().IdleConns()) + 1
}

// Shutdown stops accepting, lets running requests finish, stops the job runner
// (a job under way is cut and queued again) and closes the pool.
// When ctx expires first, the remaining connections are cut and ctx's error is
// returned; Shutdown never waits longer than ctx allows, also not for a pool
// connection that is still borrowed (the pool then closes in the background
// once it is returned). It may be called again, and after the server ended by
// itself; it then returns at once with the error that ended the server, if any.
// It calls wsgrpcSrv.Shutdown before httpSrv.Shutdown (AGENTS.md §5): the sockets' streams end
// with UNAVAILABLE (the client resumes after the restart), then the HTTP server stops.
func (a *App) Shutdown(ctx context.Context) error {
	rpcErr := a.rpc.Shutdown(ctx)
	err := a.http.Shutdown(ctx)
	if err == nil {
		err = rpcErr
	}
	if err != nil {
		// Requests that outlive the grace period must not keep the process (and its pool) alive.
		_ = a.http.Close()
	}
	<-a.served
	if err == nil {
		err = a.serveErr
	}
	// After the requests, so that none enqueues a job nobody looks at before the next start.
	a.stopJobs()
	select {
	case <-a.jobsDone:
	case <-ctx.Done():
		if err == nil {
			err = ctx.Err()
		}
	}
	a.stopRelay()
	select {
	case <-a.relayDone:
	case <-ctx.Done():
		if err == nil {
			err = ctx.Err()
		}
	}
	defer a.blobs.Close()
	// pool.Close waits until every borrowed connection is back.
	closed := make(chan struct{})
	go func() {
		a.pool.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-ctx.Done():
		if err == nil {
			err = ctx.Err()
		}
	}
	return err
}

// ranBefore reports whether a command of the caller is kept under a key as she sent it (httpapi.Ran).
func ranBefore(pool *pgxpool.Pool, log *slog.Logger) httpapi.Ran {
	return func(ctx context.Context, key string) (ran bool, err error) {
		p, _ := session.PrincipalFrom(ctx)
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM processed_commands WHERE idempotency_key = $1::uuid AND user_id = NULLIF($2, '')::uuid)`, key, p.UserID).Scan(&ran); err != nil {
			dbfail.Log(log, "app", "looking for a command that ran before", err)
			return false, err
		}
		return ran, nil
	}
}
