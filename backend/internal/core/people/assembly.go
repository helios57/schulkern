package people

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// lockRows runs a locking SELECT on a Querier (which has no Exec) and discards its rows.
func lockRows(ctx context.Context, db Querier, sql string, args ...any) error {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}

// FamilyChanges returns the FamilyChangeService of the same installation.
func (s *Service) FamilyChanges() *FamilyChanges { return &FamilyChanges{people: s} }

// AddLifecycle registers a feature's Lifecycle.
func (h *Hooks) AddLifecycle(x Lifecycle) { h.lifecycles = append(h.lifecycles, x) }

// AddContacts registers a feature's ContactObserver.
func (h *Hooks) AddContacts(x ContactObserver) { h.contacts = append(h.contacts, x) }

// AddFamilies registers a feature's FamilyObserver.
func (h *Hooks) AddFamilies(x FamilyObserver) { h.families = append(h.families, x) }

// AddTaught registers a feature's TaughtGroups.
func (h *Hooks) AddTaught(x TaughtGroups) { h.taught = append(h.taught, x) }

// AddPlans registers a feature's PlanFacts.
func (h *Hooks) AddPlans(x PlanFacts) { h.plans = append(h.plans, x) }

// LockStudents locks the students' rows in the order of their IDs, before their enrolments and anything a feature keeps of them:
// the lock order of every change of a student's coach. It is the lock a coaching appointment is saved under, so the coach a save
// checked stays the coach until it commits. FOR NO KEY UPDATE, like every lock of a student: a row that only refers to the student
// (a level, an unlocked grid) is written without waiting.
func LockStudents(ctx context.Context, db Querier, ids []string) error {
	if err := lockRows(ctx, db, `SELECT 1 FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY student_id FOR NO KEY UPDATE`, ids); err != nil {
		return fmt.Errorf("people: locking the students: %w", err)
	}
	return nil
}

// AddHidden registers such a table of a feature.
func (h *Hooks) AddHidden(more ...Hidden) { h.hidden = append(h.hidden, more...) }

// NewKeeper returns the keeper; hooks may be filled until the installation serves.
func NewKeeper(clk clock.Clock, log *slog.Logger, hooks *Hooks) *Keeper {
	return &Keeper{clock: clk, log: log, hooks: hooks}
}

// Guard returns what the transport asks before every RPC, once the request is decoded: the context the method runs in, or the refusal.
func (x *Keeper) Guard(pool *pgxpool.Pool) func(ctx context.Context, method string, req any) (context.Context, error) {
	return func(ctx context.Context, method string, req any) (context.Context, error) {
		p, ok := session.PrincipalFrom(ctx)
		open := p.Roles.Has(authz.RoleGuardian) && authz.OpenToNamed(method)
		if ok {
			ctx = asFamily(ctx, p, method)
		}
		if authz.Reads(method) {
			ctx = context.WithValue(ctx, readsKey{}, true)
		}
		if !ok || p.Device != "" || open && p.Roles == authz.RoleGuardian || authz.JudgesEverybody(method) {
			return ctx, nil // a shared tablet is no person (ADR-23)
		}
		m, ok := req.(proto.Message)
		if !ok {
			return ctx, status.Error(codes.Internal, "internal")
		}
		k, err := readKept(ctx, pool, x.clock.Now(), p.UserID)
		if err != nil {
			return ctx, x.failed(err)
		}
		if len(k.students) == 0 {
			if !open && !authz.Reads(method) {
				ctx = context.WithValue(ctx, askedKey{}, asked{p.UserID, x.clock.Now().In(clock.Zurich)})
			}
			return ctx, nil
		}
		if open {
			// Whoever works at the school too reads and does it as a guardian alone: the lists of the staff are not open to her.
			if !authz.JudgesNamed(method) {
				p = p.InView(corev1.Role_ROLE_GUARDIAN)
			}
			return session.WithPrincipal(ctx, p), nil
		}
		if authz.ClosedToNamed(method) {
			return ctx, status.Error(codes.PermissionDenied, "student")
		}
		reads := authz.Reads(method)
		named, err := x.names(ctx, pool, k, namedIn(m.ProtoReflect(), nil), !reads)
		if err != nil {
			return ctx, x.failed(err)
		}
		if named {
			return ctx, status.Error(codes.PermissionDenied, "student")
		}
		if reads {
			return context.WithValue(ctx, keptOutKey{}, k), nil
		}
		return context.WithValue(ctx, keptForKey{}, k), nil
	}
}

// PrepareConn gives a read of somebody named a connection on which the children kept from her are not there: a temporary view stands in front of
// every table about them. Every other call, also her own question who is kept from her, gets the tables: on a connection with views they go behind first.
// They are built once for a connection, because building them takes longer than most calls: a family reads through those of somebody named too, which then leave
// out only what no family sees yet (Hidden.Unseen), and for another person named they are written anew. A command of a family writes through its views, which
// a masked column does not allow: it never gets those of somebody named, whose connection is closed. It is the PrepareConn of the pool.
func (x *Keeper) PrepareConn(ctx context.Context, conn *pgx.Conn) (bool, error) {
	k, named := ctx.Value(keptOutKey{}).(keptOut)
	reader := x.familyOf(ctx)
	front := named || reader != "" && x.unseen()
	have, _ := conn.PgConn().CustomData()[keptConn].(keptViews)
	if reads, _ := ctx.Value(readsKey{}).(bool); front && !named && !reads && have.signature != "" && have.signature != familyViews {
		return false, nil
	}
	built := !front || have.signature != "" && (!named || have.signature == k.signature())
	if built && have.front == front && (!front || have.named == named && have.reader == reader) {
		return true, nil
	}
	sql := viewsBehind
	if front {
		sql = viewsInFront(named, reader)
		have.named, have.reader = named, reader
	}
	if !built {
		s, err := x.schemaOf(ctx, conn)
		if err != nil {
			return false, err
		}
		if named {
			sql, have.signature = s.views(k, x.hidden())+sql, k.signature()
		} else {
			sql, have.signature = s.familyViews(x.hidden())+sql, familyViews
		}
	}
	have.front = front
	// Noted before it runs: a connection on which it failed is closed.
	conn.PgConn().CustomData()[keptConn] = have
	_, err := conn.Exec(ctx, sql)
	return err == nil, err
}

// SetOfferingTexts and SetYearReportFields register the parts of the enabled features.
func (h *Hooks) SetOfferingTexts(x OfferingTexts) { h.texts = x }

func (h *Hooks) SetYearReportFields(x YearReportFields) { h.fields = x }

// Pickup returns the PickupService of the same installation.
func (s *Service) Pickup() *Pickup { return &Pickup{people: s} }

// AddReportFollower registers a feature's ReportFollower.
func (h *Hooks) AddReportFollower(f ReportFollower) { h.reports = append(h.reports, f) }

// foldings are the letters that are written in more than one way.
func foldings() []string {
	out := []string{"ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "ł", "l", "đ", "d", "'", "", "’", ""}
	for to, from := range map[string]string{"a": "àáâãåăą", "c": "çčćĉ", "d": "ď", "e": "èéêëěęė", "g": "ğ", "i": "ìíîïıį", "l": "ľĺ", "n": "ñńň",
		"o": "òóôõő", "r": "řŕ", "s": "śšşș", "t": "ťțţ", "u": "ùúûůűū", "y": "ýÿ", "z": "žźż"} {
		for _, r := range from {
			out = append(out, string(r), to)
		}
	}
	return out
}

// dayOf is the day of the school at an instant (UTC midnight).
func dayOf(at time.Time) time.Time {
	d := at.In(clock.Zurich)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// OnLastRole sets what ends the access of a person whose last role has ended, in the transaction of the end: the exit of package staff, which leaves only
// the handover to its own job. givenBy is who set the day, lastDay the last day of the role; it returns the ended sessions.
func (s *Service) OnLastRole(end func(ctx context.Context, tx pgx.Tx, now time.Time, userID, givenBy string, lastDay time.Time) ([]string, error)) *Service {
	s.lastRole = end
	return s
}

// ApplyRoleTerms carries out every day that has come: one transaction per person, so one that fails holds up nobody else. A second run finds nothing. The
// job of the day calls it, and the nightly maintenance for what a job left behind. The school admins are told once of a person for whom it failed.
func (s *Service) ApplyRoleTerms(ctx context.Context) error {
	now := s.clock.Now()
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT user_id::text FROM role_terms WHERE `+dueTerm+` ORDER BY 1`, dayOf(now).Format(time.DateOnly))
	if err != nil {
		return fmt.Errorf("people: reading the days of roles: %w", err)
	}
	due, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("people: reading the days of roles: %w", err)
	}
	var failed error
	for _, id := range due {
		var change *RoleChange
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
			change, err = s.applyTerms(ctx, tx, now, id)
			return err
		}); err != nil {
			failed = err
			if told := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return tellTermsFailed(ctx, tx, now, id) }); told != nil {
				s.log.Error("people: a day of a role that failed was not told", "class", "database")
			}
			continue
		}
		if change != nil {
			s.endSessions(change.Sessions)
			s.facts(append(change.Coaches, change.UserID)...)
		}
	}
	s.wake()
	return failed
}

// WithHandovers sets the reader of the open handovers every school admin sees on her dashboard (slice 5C.3, UJ-11.S4).
func (s *Service) WithHandovers(f func(ctx context.Context, db Querier) ([]*corev1.StaffHandover, error)) *Service {
	s.handovers = f
	return s
}

// WithInvoices sets what tells whether a feature turns the billable lines into invoices (billing.Sink, ADR-24): only then finance has
// something to check when a family changes (slice 9B.2).
func (s *Service) WithInvoices(f func() bool) *Service {
	s.invoiced = f
	return s
}

// WithHalfDays sets the hooks of the half-days, for the person who collects a child (slice 9B.2); they are filled while the features start.
func (s *Service) WithHalfDays(h WeekAttendance) *Service {
	s.halfDays = h
	return s
}

// WithRecoveries sets the reader of the recoveries the school admin can approve (slice 5C.2, UJ-11.S3).
func (s *Service) WithRecoveries(f func(ctx context.Context, db Querier, adminID string) ([]*corev1.StaffRecovery, error)) *Service {
	s.recoveries = f
	return s
}

// WithRequests sets the reader of the open requests the dashboard names (slice 2D.4, UJ-17.S45).
func (s *Service) WithRequests(f func(ctx context.Context, db Querier, now time.Time, owner string) (int, *corev1.OldestRequest, error)) *Service {
	s.requests = f
	return s
}

// WithHooks sets what the enabled features add (the plan standing of the dashboard and the person page,
// the follow-up of a coach move); the registry is filled while the installation starts.
func (s *Service) WithHooks(h *Hooks) *Service {
	s.hooks = h
	return s
}

// OnFactsChanged sets what runs after a change of roles, a lock or a guardian's link or rights
// committed: the live streams of these accounts revise their scopes (events.Service.FactsChanged).
func (s *Service) OnFactsChanged(fn func(userIDs []string)) *Service {
	if fn != nil {
		s.factsChanged = fn
	}
	return s
}

// NewService returns the service. domain is the public demo's mail domain (SCHULKERN_DEMO_MAIL_DOMAIN;
// "" allows every address).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, domain notify.MailDomain) *Service {
	return &Service{pool: pool, clock: c, log: log, domain: domain, wake: func() {}, endSessions: func([]string) {}, factsChanged: func([]string) {}, invoiced: func() bool { return false }}
}

// Attach gives the service what account locks need: the mailer and the job runner of the neutral
// emails (JobAccountNotice is registered with it), and what closes the sockets of the sessions a
// lock ended. Call it before the first request.
func (s *Service) Attach(mailer notify.Mailer, runner *jobs.Runner, endSessions func(sessionIDs []string)) *Service {
	s.mailer, s.wake = mailer, runner.Wake
	if endSessions != nil {
		s.endSessions = endSessions
	}
	runner.Register(JobAccountNotice, s.sendNotice)
	runner.Register(JobRolesNotice, s.sendRolesNotice)
	runner.Register(JobRoleTerms, s.runRoleTerms)
	runner.Register(JobCoachNotices, s.sendCoachNotices)
	runner.Register(JobRecoveryNotice, s.sendRecoveryNotice)
	return s
}

// Family returns the FamilyService of the same installation.
func (s *Service) Family() *Family { return &Family{people: s} }

// WithFieldKeys gives the service the field keys that seal the students' AHV numbers
// (SCHULKERN_FIELD_KEYS). Without them no AHV number can be stored or shown.
func (s *Service) WithFieldKeys(keys *crypto.Keys) *Service {
	s.keys = keys
	return s
}

// OnInvitationPreview sets what renders the email preview of the invitations page. Set it before the
// first request; without it the page shows no preview.
func (s *Service) OnInvitationPreview(fn Preview) *Service {
	s.preview = fn
	return s
}

// SetWeekPlans and SetGoals register the parts of the enabled features.
func (h *Hooks) SetWeekPlans(x WeekPlans) { h.weekPlans = x }

func (h *Hooks) SetGoals(x Goals) { h.goals = x }

// SetStudyTimeName registers where the own name of the Modulform Blockzeit is read.
func (h *Hooks) SetStudyTimeName(x StudyTimeName) { h.studyTime = x }
