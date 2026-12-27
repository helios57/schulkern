// Package feature is the switch of ADR-24: the installation is core plus the features that
// SCHULKERN_FEATURES lists. An enabled feature registers its RPC services, HTTP routes, jobs,
// in-transaction fact handlers, notice renderers and import kinds here; a disabled one registers
// nothing, and its RPC services answer UNIMPLEMENTED. Its data stays where it is.
//
// The registry is built once at start (internal/app) and read-only afterwards.
package feature

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/billing"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/ical"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// Feature is one switchable part, as the composition root (internal/app) lists it.
type Feature struct {
	// Name is the feature's name in SCHULKERN_FEATURES ("epochs"): lower-case letters and digits.
	Name string
	// Services are the proto services of the feature's package schulkern.<name>.v<n>. Enabled, the
	// feature registers each of them exactly once; disabled, each answers UNIMPLEMENTED.
	Services []*grpc.ServiceDesc
	// Register is called once at start when the feature is enabled, never when it is disabled.
	Register func(r *Registrar) error
	// Maintain is the feature's nightly maintenance (retention). It runs whether the feature is on or off, so no data is stranded (ADR-24,
	// *Maintenance hooks always run*); nil for a feature without one.
	Maintain func(ctx context.Context, pool *pgxpool.Pool, now time.Time) error
	// YearMoved runs in the transaction that changes the first or the last day of a school year, after the enrolments followed it: what the feature
	// keeps by the school year follows too, whether the feature is on or off (then it tells nobody and bills nothing); nil for a feature that keeps
	// nothing by it.
	YearMoved func(ctx context.Context, tx pgx.Tx, m people.YearMove, on bool) error
	// Sealed are the feature's columns of values sealed by internal/crypto: `schulkern rotate-keys` rotates them whether the feature is on or off.
	Sealed []sealed.Column
	// SchoolYear says what the feature does when the next school year begins (slice 11A.2a; REQ-CUST-GOV-064).
	SchoolYear SchoolYear
}

// SchoolYear is what a feature says about the change of the school year: exactly one of the two. Everything that hangs on an enrolment ends with
// the last school day, so a feature that keeps something per year would lose it without a word.
type SchoolYear struct {
	// Nothing is the reason why nothing of the feature ends with a school year.
	Nothing string
	// Owed names the slice that carries over what the feature keeps per school year. No year is released while a feature that is on owes it.
	Owed string
}

// Unready are the enabled features that would lose something with the change of the school year, by name: those that owe their part, and those
// that say nothing.
func (reg *Registry) Unready() []string {
	var out []string
	for _, f := range reg.catalog {
		if reg.enabled[f.Name] && f.SchoolYear.Nothing == "" {
			out = append(out, f.Name)
		}
	}
	slices.Sort(out)
	return out
}

// Deps are the parts of core a feature receives.
type Deps struct {
	Pool  *pgxpool.Pool
	Clock clock.Clock
	Log   *slog.Logger
	// Notices is the notification list's registry of renderers: an enabled feature registers the
	// kinds of its notices there ("<feature>.<kind>"); nil where no list is served.
	Notices *notify.Registry
	// Usages count what uses the rooms, subjects and time windows of the settings: an enabled feature
	// whose data names them adds its settings.Usage there; nil where the settings are not served.
	Usages *settings.Usages
	// People are the hooks of the people pages (the dashboard, the person page, a coach move): an enabled
	// feature that plans a student's epoch adds its PlanFacts there; nil where the people are not served.
	People *people.Hooks
	// Events is the live stream: an enabled feature that changes what a student sees tells the streams of the people
	// concerned (FactsChanged) and adds the grids it unlocks to their scopes (AddGridSource); nil where no stream is served.
	Events *events.Service
	// Overrides are the requests to the owners of soft rules (slice 2D.4; ADR-23): an enabled feature registers the kinds of
	// request it owns there; nil where no requests are served.
	Overrides *override.Registry
	// Calendar are the sources of the calendar files and subscriptions (slice 2E.2; CalendarSource, ADR-24): an enabled feature that has
	// timetable entries adds its ical.Source; nil where no calendar is served.
	Calendar *ical.Sources
	// Topics are the topics a person chooses a way of being mailed for (slice 2E.3; REQ-CUST-COMM-011): an enabled feature with
	// notices adds its topic (its feature name is the category of its notice kinds); nil where no account page is served.
	Topics *notify.Topics
	// HalfDays is what the features tell each other about the half-days of the students (milestone 5B; Presence, ADR-24): the
	// feature that keeps them sets its Presence, a feature that a change touches adds its Effects, the one with the epochs sets its
	// Terms; nil where nothing asks.
	HalfDays *halfdays.Hooks
	// Blobs is the file store for the files a feature takes and serves (slice 8A.1); nil where none is open.
	Blobs *blob.Store
	// Person is who an HTTP request of a feature's route belongs to: a full browser session, never an API key (slice 8A.1). ok is
	// false without one. Nil where no route is served.
	Person func(r *http.Request) (session.Principal, bool)
	// Around wraps every GET route of a feature: what a pickup restriction keeps from the person is not there while she reads
	// (people.Keeper.Reading, REQ-CUST-SAFE-012). Nil where no route is served.
	Around func(h http.Handler) http.Handler
	// Wake makes the job runner look at once; a feature calls it after a commit that queued a job. Nil: the next look finds it.
	Wake func()
	// Billing says who takes the billable lines (slice 3A.6; BillingSink, ADR-24): the feature that turns them into invoices calls
	// Invoice, and no CSV takes a line any more; nil means nobody does.
	Billing *billing.Sink
	// FieldKeys seal the fields of a feature that stores the health tier or bank data (ADR-07).
	FieldKeys *crypto.Keys
	// Duty answers who is on duty and who is at school today (slice 6A.1; REQ-CUST-GOV-004): the feature that knows the absences, the
	// substitutions or the lessons sets its source there; nil where nothing asks.
	Duty *duty.Hooks
	// Presence is who is expected at the school when (slice 6C.1; Presence, ADR-24): the feature that keeps the absences adds its Source, a
	// feature that an absence touches its Effects, and whoever needs to know asks it; never nil where a feature starts.
	Presence *presence.Hooks
	// Onsite answers who is where; a feature that knows the place of a child during the day registers itself (AddPlaces).
	Onsite *onsite.Hooks
	// ChildData is the directory of the data of a child (slice 9B.18; REQ-CUST-GOV-074): a feature that keeps some of it adds its fields; nil where nothing
	// asks.
	ChildData *childdata.Directory
	// Letters says who signs a paper of the school about a child, and with which picture (slice 9B.51; REQ-CUST-COMM-031); nil where nothing asks.
	Letters *letters.Service
	// ChildLists are the lists the team puts together (slice 9B.22): the feature that asks the parents to fill in the own fields of one registers itself (SetAsking);
	// nil where nothing asks.
	ChildLists *childlists.Service
}

// WakeJobs calls Wake when there is one.
func (d Deps) WakeJobs() {
	if d.Wake != nil {
		d.Wake()
	}
}

// DeniedHandler learns that authz refused a call to an RPC of the feature before it reached the service.
type DeniedHandler func(ctx context.Context, p session.Principal, fullMethod string, req any)

// Fact is a business fact that core declares (REALTIME-AND-TRANSPORT §2), such as
// StudentAbsenceChanged: IDs and dates, never a reason text.
type Fact interface {
	FactName() string
}

// FactHandler reacts to a fact inside the transaction that caused it. An error rolls the
// whole transaction back.
type FactHandler func(ctx context.Context, tx pgx.Tx, fact Fact) error

// Notice is the text of one notification in the portal and the email (ADR-12).
type Notice struct {
	Title string
	Body  string
}

// NoticeRenderer renders a notification of the feature from its stored payload, in a locale.
type NoticeRenderer func(locale string, payload []byte) (Notice, error)

// Importer applies one upload of an import kind (ADR-24, adapters): the files by name; with
// dryRun the transaction is rolled back by the caller.
type Importer func(ctx context.Context, tx pgx.Tx, files map[string][]byte, dryRun bool) error

var validName = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

// Registry holds the features of the catalog, which of them are enabled, and what the enabled
// ones registered.
type Registry struct {
	catalog  []Feature
	enabled  map[string]bool
	disabled map[string]bool // proto service names of the disabled features

	started bool
	routes  []route
	facts   map[string][]FactHandler
	notices map[string]NoticeRenderer
	imports map[string]Importer
	denied  map[string][]DeniedHandler // by feature
}

type route struct {
	pattern string
	handler http.Handler
}

// New checks the catalog and the list of SCHULKERN_FEATURES. A name that is not in the
// catalog, or one named twice, is an error: the installation does not start.
func New(catalog []Feature, enabled []string) (*Registry, error) {
	reg := &Registry{
		catalog: catalog, enabled: map[string]bool{}, disabled: map[string]bool{},
		facts: map[string][]FactHandler{}, notices: map[string]NoticeRenderer{}, imports: map[string]Importer{},
		denied: map[string][]DeniedHandler{},
	}
	known := map[string]bool{}
	for _, f := range catalog {
		if !validName.MatchString(f.Name) {
			return nil, fmt.Errorf("feature: the name %q is not lower-case letters and digits", f.Name)
		}
		if known[f.Name] || f.Name == jobs.FeatureCore {
			return nil, fmt.Errorf("feature: the name %q is taken", f.Name)
		}
		known[f.Name] = true
		if f.Register == nil {
			return nil, fmt.Errorf("feature: %s has no Register", f.Name)
		}
		for _, sd := range f.Services {
			if !strings.HasPrefix(sd.ServiceName, "schulkern."+f.Name+".") {
				return nil, fmt.Errorf("feature: %s declares the service %s outside its package schulkern.%s", f.Name, sd.ServiceName, f.Name)
			}
		}
	}
	for _, name := range enabled {
		switch {
		case !known[name]:
			return nil, fmt.Errorf("SCHULKERN_FEATURES names the unknown feature %q (known: %s)", name, knownNames(catalog))
		case reg.enabled[name]:
			return nil, fmt.Errorf("SCHULKERN_FEATURES names the feature %q twice", name)
		}
		reg.enabled[name] = true
	}
	for _, f := range catalog {
		if !reg.enabled[f.Name] {
			for _, sd := range f.Services {
				reg.disabled[sd.ServiceName] = true
			}
		}
	}
	return reg, nil
}

func knownNames(catalog []Feature) string {
	if len(catalog) == 0 {
		return "none"
	}
	names := make([]string, 0, len(catalog))
	for _, f := range catalog {
		names = append(names, f.Name)
	}
	return strings.Join(names, ", ")
}

// Enabled lists the enabled features in catalog order (WhoAmI.features).
func (reg *Registry) Enabled() []string {
	var out []string
	for _, f := range reg.catalog {
		if reg.enabled[f.Name] {
			out = append(out, f.Name)
		}
	}
	return out
}

// Unimplemented reports whether a full method name ("/schulkern.x.v1.S/M") belongs to a disabled
// feature. The transport answers such a call UNIMPLEMENTED before it is authorised.
func (reg *Registry) Unimplemented(fullMethod string) bool {
	service, _, ok := strings.Cut(strings.TrimPrefix(fullMethod, "/"), "/")
	return ok && reg.disabled[service]
}

// Denied tells the enabled feature that owns the RPC that authz refused a call (the health tier logs refusals, REQ-CUST-GOV-005).
func (reg *Registry) Denied(ctx context.Context, p session.Principal, fullMethod string, req any) {
	name, _, _ := strings.Cut(strings.TrimPrefix(fullMethod, "/schulkern."), ".")
	for _, h := range reg.denied[name] {
		h(ctx, p, fullMethod, req)
	}
}

// YearMoved lets every feature of the catalog, enabled or not, follow the changed days of a school year.
func (reg *Registry) YearMoved(ctx context.Context, tx pgx.Tx, m people.YearMove) error {
	for _, f := range reg.catalog {
		if f.YearMoved == nil {
			continue
		}
		if err := f.YearMoved(ctx, tx, m, reg.enabled[f.Name]); err != nil {
			return fmt.Errorf("feature: %s: %w", f.Name, err)
		}
	}
	return nil
}

// Maintain runs the nightly maintenance of every feature of the catalog, enabled or not. One that fails does not stop the others.
func (reg *Registry) Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	var errs []error
	for _, f := range reg.catalog {
		if f.Maintain == nil {
			continue
		}
		if err := f.Maintain(ctx, pool, now); err != nil {
			errs = append(errs, fmt.Errorf("feature: maintaining %s: %w", f.Name, err))
		}
	}
	return errors.Join(errs...)
}

// Start registers the enabled features: their services on rpc, their jobs on runner, and the
// rest in the registry. The services of a disabled feature are registered as stubs that answer
// UNIMPLEMENTED. It is called once, before the installation serves.
func (reg *Registry) Start(deps Deps, rpc grpc.ServiceRegistrar, runner *jobs.Runner) error {
	if reg.started {
		return errors.New("feature: Start was called twice")
	}
	reg.started = true
	var errs []error
	for _, f := range reg.catalog {
		if !reg.enabled[f.Name] {
			for _, sd := range f.Services {
				rpc.RegisterService(unimplemented(sd), nil)
			}
			continue
		}
		r := &Registrar{Deps: deps, feature: f, reg: reg, rpc: rpc, runner: runner, services: map[string]bool{}, jobs: map[string]bool{}}
		if err := f.Register(r); err != nil {
			errs = append(errs, fmt.Errorf("feature: %s: %w", f.Name, err))
		}
		r.closed = true
		errs = append(errs, r.errs...)
		for _, sd := range f.Services {
			if !r.services[sd.ServiceName] {
				errs = append(errs, fmt.Errorf("feature: %s did not register its service %s", f.Name, sd.ServiceName))
			}
		}
	}
	return errors.Join(errs...)
}

// unimplemented is sd with every method answering UNIMPLEMENTED.
func unimplemented(sd *grpc.ServiceDesc) *grpc.ServiceDesc {
	stub := &grpc.ServiceDesc{ServiceName: sd.ServiceName, HandlerType: sd.HandlerType, Metadata: sd.Metadata}
	for _, m := range sd.Methods {
		stub.Methods = append(stub.Methods, grpc.MethodDesc{
			MethodName: m.MethodName,
			Handler: func(any, context.Context, func(any) error, grpc.UnaryServerInterceptor) (any, error) {
				return nil, errDisabled
			},
		})
	}
	for _, s := range sd.Streams {
		stub.Streams = append(stub.Streams, grpc.StreamDesc{
			StreamName: s.StreamName, ServerStreams: s.ServerStreams, ClientStreams: s.ClientStreams,
			Handler: func(any, grpc.ServerStream) error { return errDisabled },
		})
	}
	return stub
}

// errDisabled is the answer of a disabled feature's RPC.
var errDisabled = status.Error(codes.Unimplemented, "the feature is not enabled")

// Routes hands the enabled features' HTTP routes to handle, each with its pattern as http.ServeMux takes it.
func (reg *Registry) Routes(handle func(pattern string, h http.Handler)) {
	for _, r := range reg.routes {
		handle(r.pattern, r.handler)
	}
}

// Publish runs the enabled features' handlers of a fact inside tx, in catalog order. The first
// error stops and is returned: the caller rolls tx back.
func (reg *Registry) Publish(ctx context.Context, tx pgx.Tx, fact Fact) error {
	for _, h := range reg.facts[fact.FactName()] {
		if err := h(ctx, tx, fact); err != nil {
			return fmt.Errorf("feature: a handler of %s: %w", fact.FactName(), err)
		}
	}
	return nil
}

// RenderNotice renders a notification of a kind. ok is false when no enabled feature renders
// that kind (its feature is disabled).
func (reg *Registry) RenderNotice(kind, locale string, payload []byte) (n Notice, ok bool, err error) {
	render, ok := reg.notices[kind]
	if !ok {
		return Notice{}, false, nil
	}
	n, err = render(locale, payload)
	return n, true, err
}

// Importer returns the importer of an import kind; ok is false when no enabled feature has it.
func (reg *Registry) Importer(kind string) (imp Importer, ok bool) {
	imp, ok = reg.imports[kind]
	return imp, ok
}

// Registrar is what an enabled feature's Register receives: core's parts and the registration
// points. Kinds of jobs, notices and imports start with the feature's name and a dot
// ("epochs.draw"), so two features never collide. It is valid only during Register.
type Registrar struct {
	Deps

	feature  Feature
	reg      *Registry
	rpc      grpc.ServiceRegistrar
	runner   *jobs.Runner
	services map[string]bool
	jobs     map[string]bool
	closed   bool
	errs     []error
}

// Name is the feature's name: the value of background_jobs.feature for its jobs.
func (r *Registrar) Name() string { return r.feature.Name }

func (r *Registrar) fail(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf("feature: "+r.feature.Name+": "+format, args...))
}

// open panics when Register has returned: the registry is read without a lock while serving.
func (r *Registrar) open(what string) bool {
	if r.closed {
		panic("feature: " + r.feature.Name + ": " + what + " registered after Register returned")
	}
	return true
}

func (r *Registrar) ownKind(what, kind string) bool {
	if !strings.HasPrefix(kind, r.feature.Name+".") || len(kind) == len(r.feature.Name)+1 {
		r.fail("the %s %q does not start with %q", what, kind, r.feature.Name+".")
		return false
	}
	return true
}

// Service registers one of the feature's declared proto services.
func (r *Registrar) Service(sd *grpc.ServiceDesc, impl any) {
	if !r.open("the service " + sd.ServiceName) {
		return
	}
	if !slices.ContainsFunc(r.feature.Services, func(d *grpc.ServiceDesc) bool { return d.ServiceName == sd.ServiceName }) {
		r.fail("the service %s is not in its Services", sd.ServiceName)
		return
	}
	if r.services[sd.ServiceName] {
		r.fail("the service %s is registered twice", sd.ServiceName)
		return
	}
	r.services[sd.ServiceName] = true
	r.rpc.RegisterService(sd, impl)
}

// Route registers an HTTP route (a http.ServeMux pattern such as "GET /api/v1/invoices/{id}/qr.pdf").
func (r *Registrar) Route(pattern string, h http.Handler) {
	if !r.open("the route " + pattern) {
		return
	}
	if r.Around != nil && strings.HasPrefix(pattern, "GET ") {
		h = r.Around(h)
	}
	r.reg.routes = append(r.reg.routes, route{pattern: pattern, handler: h})
}

// Job registers the handler of a job kind. The feature enqueues its jobs with Feature: r.Name().
func (r *Registrar) Job(kind string, h jobs.Handler) {
	if !r.open("the job "+kind) || !r.ownKind("job kind", kind) {
		return
	}
	if r.jobs[kind] {
		r.fail("the job kind %q is registered twice", kind)
		return
	}
	r.jobs[kind] = true
	r.runner.Register(kind, h)
}

// OnFact registers a handler of a fact that core declares.
func (r *Registrar) OnFact(name string, h FactHandler) {
	if !r.open("a handler of " + name) {
		return
	}
	r.reg.facts[name] = append(r.reg.facts[name], h)
}

// OnDenied registers a handler of the calls to the feature's RPCs that authz refuses.
func (r *Registrar) OnDenied(h DeniedHandler) {
	if !r.open("a handler of refused calls") {
		return
	}
	r.reg.denied[r.feature.Name] = append(r.reg.denied[r.feature.Name], h)
}

// Publish runs the handlers of a fact inside tx, as Registry.Publish: the feature that owns the fact calls it while serving.
func (r *Registrar) Publish(ctx context.Context, tx pgx.Tx, fact Fact) error {
	return r.reg.Publish(ctx, tx, fact)
}

// Notice registers the renderer of a notification kind.
func (r *Registrar) Notice(kind string, render NoticeRenderer) {
	if !r.open("the notice "+kind) || !r.ownKind("notice kind", kind) {
		return
	}
	if _, dup := r.reg.notices[kind]; dup {
		r.fail("the notice kind %q is registered twice", kind)
		return
	}
	r.reg.notices[kind] = render
}

// ImportKind registers an import kind for the adapter runner.
func (r *Registrar) ImportKind(kind string, imp Importer) {
	if !r.open("the import kind "+kind) || !r.ownKind("import kind", kind) {
		return
	}
	if _, dup := r.reg.imports[kind]; dup {
		r.fail("the import kind %q is registered twice", kind)
		return
	}
	r.reg.imports[kind] = imp
}
