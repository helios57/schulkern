package people

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// EventType is the type of the live event of a change to the people (payload PeopleChanged, scope
// office): the office's pages load again.
var EventType = string((&corev1.PeopleChanged{}).ProtoReflect().Descriptor().FullName())

// RecentAudit is how many audit entries the dashboard lists.
const RecentAudit = 5

// Service implements MasterDataService.
type Service struct {
	corev1.UnimplementedMasterDataServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// domain is the public demo's mail domain ("" elsewhere): every address entered must be on it.
	domain notify.MailDomain
	// mailer sends the neutral emails of a lock (JobAccountNotice); wake starts the job runner
	// after a commit; endSessions closes the sockets of ended sessions (Attach).
	mailer      notify.Mailer
	wake        func()
	endSessions func(sessionIDs []string)
	// factsChanged tells the live streams of these accounts that their authorization facts changed
	// (AuthzFactsChanged, REALTIME-AND-TRANSPORT §3), after a commit (OnFactsChanged).
	factsChanged func(userIDs []string)
	// preview renders the email preview of the invitations page (OnInvitationPreview).
	preview Preview
	// keys seal and open the students' AHV numbers (SCHULKERN_FIELD_KEYS; WithFieldKeys).
	keys *crypto.Keys
	// hooks are what the enabled features add to the dashboard and the person page (WithHooks).
	hooks *Hooks
	// requests reads the open requests to the owners of soft rules for the dashboard: all for the school admin, those she decides for the secretary (WithRequests).
	requests func(ctx context.Context, db Querier, now time.Time, owner string) (int, *corev1.OldestRequest, error)
	// recoveries reads the open recoveries of staff members the school admin can approve (WithRecoveries).
	recoveries func(ctx context.Context, db Querier, adminID string) ([]*corev1.StaffRecovery, error)
	// invoiced reports whether a feature turns the billable lines into invoices (WithInvoices).
	invoiced func() bool
	// halfDays knows on which half-days a child is at school (WithHalfDays); nil: every one.
	halfDays WeekAttendance
	// handovers reads the handovers of staff members who left that are still open (WithHandovers).
	handovers func(ctx context.Context, db Querier) ([]*corev1.StaffHandover, error)
	// lastRole ends the access of a person whose last role has ended (OnLastRole).
	lastRole func(ctx context.Context, tx pgx.Tx, now time.Time, userID, givenBy string, lastDay time.Time) ([]string, error)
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

// WeekAttendance knows on which half-days of a day a child is at school by her week (core halfdays, which knows this package).
type WeekAttendance interface {
	AtSchool(ctx context.Context, db Querier, studentID string, day time.Time) (morning, afternoon bool, err error)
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

// checkDomain refuses an address outside the demo's mail domain (REQ-TECH-QA-012): FAILED_PRECONDITION
// with the domain, which the form names in the visitor's language. An empty address passes.
func (s *Service) checkDomain(emails ...string) error {
	for _, e := range emails {
		if strings.TrimSpace(e) != "" && !s.domain.Allows(strings.TrimSpace(e)) {
			return status.Error(codes.FailedPrecondition, "mail_domain:"+string(s.domain))
		}
	}
	return nil
}

// today is the date of the school in Zurich on the injected clock.
func (s *Service) today() time.Time {
	now := s.clock.Now().In(clock.Zurich)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) internal(what string, err error) error {
	return dbfail.Internal(s.log, "people", what, err)
}

func principal(ctx context.Context) (session.Principal, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return session.Principal{}, status.Error(codes.Unauthenticated, "no session")
	}
	return p, nil
}

func subject(p session.Principal) authz.Subject {
	return authz.Subject{UserID: p.UserID, Roles: p.Roles}
}

// GetDashboard counts what needs attention; the audit entries only for whom may read the trail.
func (s *Service) GetDashboard(ctx context.Context, _ *corev1.GetDashboardRequest) (*corev1.GetDashboardResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	a, err := CountAttention(ctx, s.pool, s.today())
	if err != nil {
		return nil, s.internal("the dashboard", err)
	}
	out := &corev1.GetDashboardResponse{InvitationsOpen: int32(a.InvitationsOpen), NotInvited: int32(a.NotInvited), Undeliverable: int32(a.Undeliverable)}
	if out.Enrolment, err = s.hooks.enrolment(ctx, s.pool, s.clock.Now()); err != nil {
		return nil, s.internal("the enrolment card", err)
	}
	if s.requests != nil {
		owner := p.UserID
		if p.Roles.Has(authz.RoleSchoolAdmin) {
			owner = ""
		}
		if n, oldest, err := s.requests(ctx, s.pool, s.clock.Now(), owner); err != nil {
			return nil, s.internal("the open requests", err)
		} else {
			out.OpenRequests, out.OldestRequest = int32(n), oldest
		}
	}
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		list, err := restrictions(ctx, s.pool, s.today(), p.UserID, "", false)
		if err == nil {
			err = openNamesakes(ctx, s.pool, s.today(), p.UserID, list)
		}
		if err != nil {
			return nil, s.internal("the pickup restrictions", err)
		}
		for _, r := range list {
			if len(r.Matches) > 0 {
				out.RestrictionMatches++
			}
		}
	}
	if s.recoveries != nil && p.Roles.Has(authz.RoleSchoolAdmin) {
		if out.Recoveries, err = s.recoveries(ctx, s.pool, p.UserID); err != nil {
			return nil, s.internal("the open recoveries", err)
		}
	}
	if s.handovers != nil && p.Roles.Has(authz.RoleSchoolAdmin) {
		if out.Handovers, err = s.handovers(ctx, s.pool); err != nil {
			return nil, s.internal("the open handovers", err)
		}
	}
	if !authz.Allow(subject(p), authz.ActionAuditRead) {
		return out, nil
	}
	out.AuditVisible = true
	rows, err := audit.RecentFor(ctx, s.pool, p.UserID, RecentAudit)
	if err != nil {
		return nil, s.internal("the audit entries", err)
	}
	for _, r := range rows {
		out.RecentAudit = append(out.RecentAudit, &corev1.AuditEntry{
			Id: r.ID, At: timestamppb.New(r.At), ActorName: r.ActorName, Action: string(r.Action),
			SubjectKind: kindProto(Kind(r.SubjectKind)), SubjectName: r.SubjectName, RelatedName: r.RelatedName,
			Field: r.Field, Before: r.Before, After: r.After, Reason: r.Reason, Override: r.Override, ActorRoles: session.Roles(r.ActorRoles), ViaApiKey: r.ViaAPIKey,
		})
	}
	return out, nil
}

// roleNames are the names of the roles in the language of the caller, the school's own ones first.
func (s *Service) roleNames(ctx context.Context) (map[authz.Role]string, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var locale string
	if err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT preferred_locale FROM users WHERE user_id = NULLIF($1, '')::uuid), '')`, p.UserID).Scan(&locale); err != nil {
		return nil, err
	}
	own, err := settings.ReadRoleNames(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	out := map[authz.Role]string{}
	for i, name := range authz.RoleNames() {
		out[1<<i] = own.Of(i18n.Parse(locale), name)
	}
	return out, nil
}

// ListPeople lists one group.
func (s *Service) ListPeople(ctx context.Context, req *corev1.ListPeopleRequest) (*corev1.ListPeopleResponse, error) {
	kind, ok := kindOf(req.GetKind())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "kind")
	}
	if req.GetClassId() != "" && !isUUID(req.GetClassId()) {
		return nil, status.Error(codes.InvalidArgument, "class_id")
	}
	if req.GetSiteId() != "" && !isUUID(req.GetSiteId()) {
		return nil, status.Error(codes.InvalidArgument, "site_id")
	}
	if utf8.RuneCountInString(req.GetQuery()) > maxQuery {
		return nil, status.Error(codes.InvalidArgument, "query")
	}
	today := s.today()
	var roles map[authz.Role]string
	if kind == KindStaff && strings.TrimSpace(req.GetQuery()) != "" {
		var err error
		if roles, err = s.roleNames(ctx); err != nil {
			return nil, s.internal("the names of the roles", err)
		}
	}
	rows, matched, err := List(ctx, s.pool, today, Filter{
		Kind: kind, Query: req.GetQuery(), RoleNames: roles, ClassID: req.GetClassId(), SiteID: req.GetSiteId(), Status: statusOf(req.GetStatus()), Limit: int(req.GetLimit()),
	})
	if err != nil {
		return nil, s.internal("the people list", err)
	}
	counts, err := CountAll(ctx, s.pool, today)
	if err != nil {
		return nil, s.internal("the counts", err)
	}
	out := &corev1.ListPeopleResponse{
		Matched: int32(matched), Students: int32(counts.Students), Guardians: int32(counts.Guardians), Staff: int32(counts.Staff),
	}
	for _, r := range rows {
		out.Rows = append(out.Rows, rowProto(r))
	}
	return out, nil
}

// GetPerson returns a person's page. The office reads every person's. Every teacher reads a student's, read-only
// (slice 2D.16; ADR-27, *Every teacher reads every student's school data*): the answer for her leaves out the AHV
// number, the tick *Im Bericht Vorname statt sie/er* (REQ-CUST-GOV-046), the external ID, the local corrections, the account and
// invitation and the guardians' rights, and the plan standing, so the server never sends what the page does not show. A teacher asking for a guardian's or a
// staff member's page is refused. Of a child who is her own she reads herself alone among the guardians, no address or number of the child
// (OwnChildren). Reading tells nobody and writes no audit row.
func (s *Service) GetPerson(ctx context.Context, req *corev1.GetPersonRequest) (*corev1.GetPersonResponse, error) {
	pr, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	p, err := Get(ctx, s.pool, s.today(), req.GetId())
	if errors.Is(err, ErrNotFound) {
		return nil, status.Error(codes.NotFound, "no such person")
	}
	if err != nil {
		return nil, s.internal("a person", err)
	}
	out := personProto(p)
	if p.Kind == KindStudent {
		lv, err := ReadStudentLevel(ctx, s.pool, s.today(), p.ID)
		if err != nil {
			return nil, s.internal("the student's level", err)
		}
		out.Level = LevelProto(lv)
		out.EnteredOn = isoDate(p.ReportFacts.EnteredOn)
	}
	if p.Kind == KindStaff {
		terms, err := readTerms(ctx, s.pool, p.ID, p.Roles)
		if err != nil {
			return nil, s.internal("the days of a person's roles", err)
		}
		// What holds today, whether the job of the day has run or not.
		terms = holding(terms, s.today())
		out.Roles = session.Roles(p.Roles&^authz.StaffRoles | maskToday(terms))
		out.RoleTerms, out.RolesState = termsProto(terms), authz.FormatTerms(terms)
	}
	own := map[string]bool{}
	if p.Kind == KindStudent {
		// Whom a restriction names, and a guardian of the child, never reads here that there is one (OwnChildren), whatever her role.
		if own, err = OwnChildren(ctx, s.pool, s.today(), pr.UserID); err != nil {
			return nil, s.internal("whose child she is", err)
		}
		notTo, err := NotToEach(ctx, s.pool, On(s.today()), []string{p.ID})
		if err != nil {
			return nil, s.internal("the pickup restrictions", err)
		}
		for _, n := range notTo[p.ID] {
			if !own[p.ID] && !slices.Contains(out.NotTo, n.Name) {
				out.NotTo = append(out.NotTo, n.Name)
			}
		}
	}
	if !authz.Allow(subject(pr), authz.ActionPeople) {
		if p.Kind != KindStudent {
			return nil, status.Error(codes.PermissionDenied, "a teacher reads students' pages only")
		}
		// A child who enters with a year in preparation is known to the office alone (REQ-CUST-GOV-062, slice 11A.2a).
		var waits bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_entries WHERE student_id = $1::uuid)`, p.ID).Scan(&waits); err != nil {
			return nil, s.internal("whether a student waits", err)
		}
		if waits {
			return nil, status.Error(codes.NotFound, "no such person")
		}
		stats := p.Statistics
		stats.AHV = ""
		// Her own child she reads as a guardian does, here as on the telephone list (REQ-CUST-GOV-049): herself, and not the other household.
		if own[p.ID] {
			var me string
			if err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid), '')`, pr.UserID).Scan(&me); err != nil {
				return nil, s.internal("whose child she is", err)
			}
			out.Email, out.Mobile = "", ""
			out.Guardians = slices.DeleteFunc(out.Guardians, func(g *corev1.GuardianLink) bool { return g.GuardianId != me })
			if len(out.Guardians) == 0 {
				// A restriction names her, and she is no guardian of the child: she reads who it is and her class.
				return &corev1.GetPersonResponse{Person: &corev1.Person{Id: out.Id, Kind: out.Kind, FirstName: out.FirstName, LastName: out.LastName, ClassName: out.ClassName}}, nil
			}
		}
		return &corev1.GetPersonResponse{Person: teacherView(out, stats)}, nil
	}
	if err := s.invitationProto(ctx, p.ID, out.Account); err != nil {
		return nil, s.internal("the invitation", err)
	}
	if p.Kind == KindStudent {
		ahv := ""
		// A sealed field never leaves the school through a personal API key (slice 1D.20, ADR-29).
		if !pr.ViaAPIKey() {
			var err error
			if ahv, err = OpenAHV(s.keys, p.ID, p.AHVSealed); err != nil {
				// A ciphertext that does not open (another row's, a lost key) is never shown as a number.
				s.log.Error("people: an AHV number does not open", "class", "crypto")
				return nil, status.Error(codes.Internal, "internal")
			}
		}
		st := p.Statistics
		st.AHV = ahv
		out.Statistics = statisticsProto(st)
		out.ReportFirstName = p.ReportFacts.FirstName
		// The official class is a hint for the school admin alone: nobody else gets it, also not the secretary (REQ-CUST-GOV-068).
		if pr.Roles.Has(authz.RoleSchoolAdmin) && p.BirthDate != nil {
			start, err := settings.ReadSchoolStart(ctx, s.pool)
			if err != nil {
				return nil, s.internal("the start of school", err)
			}
			out.OfficialGrade = &corev1.OfficialGrade{Grade: int32(start.Grade(*p.BirthDate, settings.YearOf(s.today()))), EntryYear: int32(start.EntryYear(*p.BirthDate))}
		}
		found, err := corrections(ctx, s.pool, s.today(), p)
		if err != nil {
			return nil, s.internal("the corrections", err)
		}
		for _, c := range found {
			out.Corrections = append(out.Corrections, &corev1.Correction{
				Field: c.Field, Value: c.Value, SourceValue: c.SourceValue, Reason: c.Reason, ByName: c.ByName, At: timestamppb.New(c.At),
			})
		}
	}
	switch p.Kind {
	case KindStudent:
		spans, err := CoachHistory(ctx, s.pool, s.today(), p.ID)
		if err != nil {
			return nil, s.internal("the coaches", err)
		}
		for _, c := range spans {
			span := &corev1.CoachSpan{Name: c.Name, ActorName: c.Actor}
			if !c.From.IsZero() {
				span.From = dateProto(&c.From)
			}
			out.CoachHistory = append(out.CoachHistory, span)
		}
	case KindStaff:
		rule, err := ReadCoachSettings(ctx, s.pool, false)
		if err != nil {
			return nil, s.internal("who can be a coach", err)
		}
		out.CoachRoleRequired = rule.RoleRequired
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coach_roles WHERE user_id = $1::uuid)`, p.ID).Scan(&out.CoachRole); err != nil {
			return nil, s.internal("the role coach", err)
		}
	}
	// Why the rights changed is for the school admin alone (UJ-10.S3).
	if !pr.Roles.Has(authz.RoleSchoolAdmin) {
		for _, g := range out.Guardians {
			g.ChangedReason = ""
		}
	}
	resp := &corev1.GetPersonResponse{Person: out}
	if p.Kind == KindStudent {
		if resp.Plan, err = s.hooks.plan(ctx, s.pool, s.clock.Now(), p.ID); err != nil {
			return nil, s.internal("the plan standing", err)
		}
	}
	return resp, nil
}

// teacherView is what a teacher reads of a student's page: the master data, the class and coach by name, her
// contact address, the guardians' names, address, phone numbers and email, and the statistics without the AHV number, the nationality (the office alone) and the
// first language (the coach and the teachers of the child, childdata.Teachers). Everything else is left out on the server.
func teacherView(p *corev1.Person, st Statistics) *corev1.Person {
	st.Nationality, st.FirstLanguage = "", ""
	out := &corev1.Person{
		Id: p.Id, Kind: p.Kind, FirstName: p.FirstName, LastName: p.LastName, BirthDate: p.BirthDate, Grade: p.Grade,
		ClassName: p.ClassName, ClassTeacherName: p.ClassTeacherName, CoachName: p.CoachName,
		CoachIsClassTeacher: p.CoachIsClassTeacher, Email: p.Email, Statistics: statisticsProto(st), Level: p.Level, EnteredOn: p.EnteredOn, Mobile: p.Mobile, NotTo: p.NotTo,
	}
	for _, g := range p.Guardians {
		if g.ValidFrom != nil {
			continue // a guardian who is linked from a later day on
		}
		out.Guardians = append(out.Guardians, &corev1.GuardianLink{Name: g.Name, Email: g.Email, Address: g.Address, Phones: g.Phones})
	}
	return out
}

func schoolClass(c Class) *corev1.SchoolClass {
	return &corev1.SchoolClass{Id: c.ID, Name: c.Name, ClassTeacherId: c.ClassTeacherID, ClassTeacherName: c.ClassTeacherName, SiteId: c.SiteID,
		ImportName: c.ImportName, Students: int32(c.Students), Levels: c.Levels, CoachedByTeacher: int32(c.CoachedByTeacher)}
}

// ListClasses returns the classes of the current year and the teachers.
func (s *Service) ListClasses(ctx context.Context, _ *corev1.ListClassesRequest) (*corev1.ListClassesResponse, error) {
	classes, archived, teachers, err := Classes(ctx, s.pool, s.today())
	if err != nil {
		return nil, s.internal("the classes", err)
	}
	sites, err := Sites(ctx, s.pool)
	if err != nil {
		return nil, s.internal("the sites", err)
	}
	out := &corev1.ListClassesResponse{}
	for _, c := range classes {
		out.Classes = append(out.Classes, schoolClass(c))
	}
	for _, c := range archived {
		out.Archived = append(out.Archived, schoolClass(c))
	}
	for _, x := range sites {
		out.Sites = append(out.Sites, &corev1.SiteRef{Id: x.ID, Name: x.Name})
	}
	for _, t := range teachers {
		out.Teachers = append(out.Teachers, &corev1.StaffRef{Id: t.ID, Name: t.Name, MayCoach: t.MayCoach})
	}
	return out, nil
}

// CreateStudent adds a student by hand with her guardians in one transaction, audits every person
// and link it adds, and tells the office's open pages. Linking guardians is the school admin's.
func (s *Service) CreateStudent(ctx context.Context, req *corev1.CreateStudentRequest) (*corev1.CreateStudentResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if len(req.GetGuardians()) > 0 && !authz.Allow(subject(p), authz.ActionStaffAndLinks) {
		return nil, status.Error(codes.PermissionDenied, "only the school admin links guardians")
	}
	if len(req.GetGuardians()) > 4 {
		return nil, status.Error(codes.InvalidArgument, "guardians")
	}
	if err := s.checkDomain(req.GetEmail()); err != nil {
		return nil, err
	}
	for _, g := range req.GetGuardians() {
		if err := s.checkDomain(g.GetEmail()); err != nil {
			return nil, err
		}
	}
	var birth *time.Time
	if d := req.GetBirthDate(); d != nil {
		t, ok := localDate(d)
		if !ok {
			return nil, status.Error(codes.InvalidArgument, "birth_date")
		}
		birth = &t
	}
	out := &corev1.CreateStudentResponse{}
	var linkedUsers []string
	// The office names a language; only the roster leaves it to the school's default one.
	if req.GetLocale() == "" {
		return nil, s.commandError(invalid("locale"), "adding a student")
	}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CreateStudent", out, func(tx pgx.Tx, now time.Time) error {
		class, err := s.classOfThisYear(ctx, tx, req.GetClassId())
		if err != nil {
			return err
		}
		if coach := req.GetCoachUserId(); coach != "" {
			if _, err := heldCoach(ctx, tx, coach, "coach_user_id"); err != nil {
				return err
			}
		}
		today := s.today()
		id, err := AddStudent(ctx, tx, now, NewStudent{
			FirstName: req.GetFirstName(), LastName: req.GetLastName(), BirthDate: birth, Email: req.GetEmail(),
			Locale: i18n.Locale(req.GetLocale()), CreatedBy: p.UserID,
			Enrolment: Enrolment{From: class.from, To: class.to, Grade: int(req.GetGrade()), ClassID: req.GetClassId(), CoachUserID: req.GetCoachUserId()},
		})
		if err != nil {
			return err
		}
		if err := auditCreated(ctx, tx, now, p.UserID, p.Roles, audit.KindStudent, id, ""); err != nil {
			return err
		}
		for _, g := range req.GetGuardians() {
			guardianID, created, linked, err := LinkGuardian(ctx, tx, now, today, id, NewGuardian{
				FirstName: g.GetFirstName(), LastName: g.GetLastName(), Email: g.GetEmail(), Locale: i18n.Locale(req.GetLocale()),
				Flags: DefaultFlags, CreatedBy: p.UserID,
			})
			if err != nil {
				return err
			}
			if created {
				if err := auditCreated(ctx, tx, now, p.UserID, p.Roles, audit.KindGuardian, guardianID, ""); err != nil {
					return err
				}
			}
			if linked {
				if err := audit.Append(ctx, tx, now, audit.Entry{
					ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.GuardianLinked, SubjectKind: audit.KindGuardian, SubjectID: guardianID,
					RelatedID: id, Field: "flags", After: strings.Join(DefaultFlags.Names(), ","),
				}); err != nil {
					return err
				}
				// UJ-11.E18: a guardian the school knows is told that the child is now linked to her
				// account, with her rights; one not yet invited is not (notify).
				var userID string
				if err := tx.QueryRow(ctx, `SELECT user_id::text FROM guardians WHERE guardian_id = $1::uuid`, guardianID).Scan(&userID); err != nil {
					return err
				}
				if err := s.tellGuardian(ctx, tx, now, p, notify.KindGuardianLinked, userID, id, notify.Params{
					After: strings.Join(DefaultFlags.Names(), ","),
				}); err != nil {
					return err
				}
				if err := childrenChanged(ctx, tx, now, id, userID); err != nil {
					return err
				}
				linkedUsers = append(linkedUsers, userID)
			}
		}
		out.Id = id
		return changed(ctx, tx, now, id)
	})
	if err != nil {
		return nil, s.commandError(err, "adding a student")
	}
	s.facts(linkedUsers...)
	s.wake()
	return out, nil
}

// CreateStaff adds a staff member by hand with roles, audited, and tells the office's open pages.
func (s *Service) CreateStaff(ctx context.Context, req *corev1.CreateStaffRequest) (*corev1.CreateStaffResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var roles authz.Role
	for _, r := range req.GetRoles() {
		one := staffRole(r)
		if one == 0 {
			return nil, status.Error(codes.InvalidArgument, "roles")
		}
		roles |= one
	}
	if err := s.checkDomain(req.GetEmail()); err != nil {
		return nil, err
	}
	// Granting roles is a sensitive action (REQ-TECH-SEC-010, UJ-11.S2), also when the account is new.
	if roles != 0 {
		if err := s.stepUp(ctx, p); err != nil {
			return nil, err
		}
	}
	out := &corev1.CreateStaffResponse{}
	if req.GetLocale() == "" {
		return nil, s.commandError(invalid("locale"), "adding a staff member")
	}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CreateStaff", out, func(tx pgx.Tx, now time.Time) error {
		if !req.GetRestrictedPersonConfirmed() {
			if may, err := mayBeRestricted(ctx, tx, s.today(), p.UserID, req.GetFirstName(), req.GetLastName(), req.GetEmail()); err != nil {
				return err
			} else if may {
				return errRestrictedPerson
			}
		}
		id, err := AddStaff(ctx, tx, now, NewStaff{
			FirstName: req.GetFirstName(), LastName: req.GetLastName(), Email: req.GetEmail(), Locale: i18n.Locale(req.GetLocale()),
			Roles: roles, CreatedBy: p.UserID,
		})
		if err != nil {
			return err
		}
		if err := auditCreated(ctx, tx, now, p.UserID, p.Roles, audit.KindStaff, id, strings.Join(roles.Names(), ",")); err != nil {
			return err
		}
		out.Id = id
		if err := changed(ctx, tx, now, id); err != nil {
			return err
		}
		if roles == 0 {
			return nil
		}
		// Last (the lock order): still her session, still within the step-up, and held until the commit.
		return auth.StepUpHeld(ctx, tx, p.SessionID, now)
	})
	if err != nil {
		return nil, s.commandError(err, "adding a staff member")
	}
	return out, nil
}

// changed tells the office's open pages that a person changed (scope office, IDs only).
func changed(ctx context.Context, tx TxDB, now time.Time, id string) error {
	payload, err := proto.Marshal(&corev1.PeopleChanged{})
	if err != nil {
		return err
	}
	if err := events.Append(ctx, tx, now, events.New{
		Scopes: []string{events.ScopeOffice}, Type: EventType, EntityID: id, RowVersion: 1, Payload: payload,
	}); err != nil {
		return err
	}
	return AnnounceLists(ctx, tx, now)
}

// listsType is the live event of the lists of the children (REQ-CUST-GOV-049, -052).
var listsType = string((&corev1.ContactListsChanged{}).ProtoReflect().Descriptor().FullName())

// AnnounceLists tells the open lists of the children in tx that a contact person or a child changed. It names nobody: a teacher must not learn
// from it that something about her own child was recorded.
func AnnounceLists(ctx context.Context, tx TxDB, now time.Time) error {
	return listsChanged(ctx, tx, now, events.ScopeOffice, events.ScopeTeachers, events.ScopeCare)
}

func listsChanged(ctx context.Context, tx TxDB, now time.Time, scopes ...string) error {
	payload, err := proto.Marshal(&corev1.ContactListsChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: listsType, EntityID: audit.SchoolID, RowVersion: 1, Payload: payload})
}

// Announce tells the office's open pages in tx that something about the person changed (package staff).
func Announce(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	return changed(ctx, tx, now, id)
}

type schoolYear struct{ from, to time.Time }

// classOfThisYear returns the school year of an active class of the current year; ErrClassArchived for an archived one, ErrInvalid for any other.
func (s *Service) classOfThisYear(ctx context.Context, tx pgx.Tx, classID string) (schoolYear, error) {
	if !isUUID(classID) {
		return schoolYear{}, invalid("class_id")
	}
	var y schoolYear
	err := tx.QueryRow(ctx, `
		SELECT lower(y.period), upper(y.period)
		FROM classes c JOIN released_years y USING (academic_year_id)
		WHERE c.class_id = $1::uuid AND y.period @> $2::date AND c.archived_at IS NULL
		FOR SHARE OF c`, classID, s.today().Format(time.DateOnly)).Scan(&y.from, &y.to)
	if errors.Is(err, pgx.ErrNoRows) {
		// An archived class takes no student; ArchiveClass locks the row, so the two never race (slice 1D.17).
		var archived bool
		if e := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM classes WHERE class_id = $1::uuid`, classID).Scan(&archived); e == nil && archived {
			return schoolYear{}, ErrClassArchived
		}
		return schoolYear{}, invalid("class_id")
	}
	return y, err
}

// command runs a command once per idempotency key (PROTO-CONTRACTS §4): the answer is stored in
// processed_commands in the command's own transaction, so a repeated request gets the first answer
// and a failed one can be sent again with the same key.
func (s *Service) command(ctx context.Context, p session.Principal, key, method string, out proto.Message, do func(pgx.Tx, time.Time) error) error {
	if !isUUID(key) {
		return invalid("idempotency_key")
	}
	now := s.clock.Now()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Two requests with one key run one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, storedMethod string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &storedMethod)
		if err == nil {
			if owner != p.UserID || storedMethod != method {
				return invalid("idempotency_key")
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// Whoever gets a language here gets one the school still offers when this commits (slice 5A.3).
		if _, err := settings.HoldLanguages(ctx, tx); err != nil {
			return err
		}
		if err := do(tx, now); err != nil {
			return err
		}
		if err := AskAgain(ctx, tx); err != nil {
			return err
		}
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
}

// commandError maps a command's error to its status: the field of an invalid argument as the
// message (the form shows it next to the field), never SQL.
func (s *Service) commandError(err error, what string) error {
	var inUse *ClassInUseError
	var noCoach *NoCoachError
	var left *LeftError
	switch {
	case errors.As(err, &inUse):
		return status.Error(codes.FailedPrecondition, fmt.Sprintf("class_in_use:%d", inUse.Students))
	case errors.As(err, &noCoach):
		// The names are joined by "|": one that holds it shows a "/" instead, so the list never breaks.
		names := make([]string, len(noCoach.Names))
		for i, n := range noCoach.Names {
			names[i] = strings.ReplaceAll(n, "|", "/")
		}
		return status.Error(codes.FailedPrecondition, "no_coach:"+strings.Join(names, "|"))
	case errors.Is(err, ErrInvalid):
		return status.Error(codes.InvalidArgument, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
	case errors.As(err, &left):
		// The form leads to her page, where she is hired again.
		return status.Error(codes.AlreadyExists, "email_left:"+left.UserID)
	case errors.Is(err, ErrWaits):
		return status.Error(codes.FailedPrecondition, "student_waits")
	case errors.Is(err, ErrEmailTaken):
		return status.Error(codes.AlreadyExists, "email")
	case errors.Is(err, ErrUndoOver):
		return status.Error(codes.FailedPrecondition, "undo_over")
	case errors.Is(err, ErrMovedAgain):
		return status.Error(codes.FailedPrecondition, "moved_again")
	case errors.Is(err, settings.ErrStale):
		return status.Error(codes.Aborted, "stale")
	case errors.Is(err, ErrConflict):
		return status.Error(codes.Aborted, "conflict")
	case errors.Is(err, ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, ErrNoAccount):
		return status.Error(codes.FailedPrecondition, "no_account")
	case errors.Is(err, ErrLeft):
		return status.Error(codes.FailedPrecondition, "left")
	case errors.Is(err, ErrOwnAccount):
		return status.Error(codes.FailedPrecondition, "self")
	case errors.Is(err, ErrNotAdmin):
		return status.Error(codes.PermissionDenied, "not_admin")
	case errors.Is(err, ErrAdminRole):
		return status.Error(codes.PermissionDenied, "admin_role")
	case errors.Is(err, ErrLastAdmin):
		return status.Error(codes.FailedPrecondition, "last_admin")
	case errors.Is(err, errSimilar):
		return status.Error(codes.FailedPrecondition, "similar_person")
	case errors.Is(err, errRestrictedPerson):
		return status.Error(codes.FailedPrecondition, "restricted_person")
	case errors.Is(err, errLinked):
		return status.Error(codes.AlreadyExists, "linked")
	case errors.Is(err, ErrClassYearOver):
		return status.Error(codes.FailedPrecondition, "class_year_over")
	case errors.Is(err, ErrClassArchived):
		return status.Error(codes.FailedPrecondition, "class_archived")
	case errors.Is(err, ErrSameCoach):
		return status.Error(codes.FailedPrecondition, "same_coach")
	case errors.Is(err, ErrSameClass):
		return status.Error(codes.FailedPrecondition, "same_class")
	case errors.Is(err, ErrSameLevel):
		return status.Error(codes.FailedPrecondition, "same_level")
	case errors.Is(err, ErrNoFieldKeys):
		return status.Error(codes.FailedPrecondition, "no_field_keys")
	case errors.Is(err, auth.ErrStepUpRequired):
		return status.Error(codes.FailedPrecondition, auth.StepUpRequired)
	case errors.Is(err, auth.ErrNoSession):
		return status.Error(codes.Unauthenticated, "no session")
	}
	return s.internal(what, err)
}

func localDate(d *commonv1.LocalDate) (time.Time, bool) {
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	return t, d.GetYear() >= 1900 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
}

// isoDate is a day kept as text ("" for none).
func isoDate(day string) *commonv1.LocalDate {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil
	}
	return dateProto(&t)
}

func dateProto(t *time.Time) *commonv1.LocalDate {
	if t == nil {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

func timeProto(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

func kindOf(k corev1.PersonKind) (Kind, bool) {
	switch k {
	case corev1.PersonKind_PERSON_KIND_STUDENT:
		return KindStudent, true
	case corev1.PersonKind_PERSON_KIND_GUARDIAN:
		return KindGuardian, true
	case corev1.PersonKind_PERSON_KIND_STAFF:
		return KindStaff, true
	}
	return "", false
}

func kindProto(k Kind) corev1.PersonKind {
	return corev1.PersonKind(corev1.PersonKind_value["PERSON_KIND_"+string(k)])
}

func statusOf(st corev1.PersonStatus) Status {
	if st == corev1.PersonStatus_PERSON_STATUS_UNSPECIFIED {
		return ""
	}
	return Status(strings.TrimPrefix(st.String(), "PERSON_STATUS_"))
}

func statusProto(st Status) corev1.PersonStatus {
	return corev1.PersonStatus(corev1.PersonStatus_value["PERSON_STATUS_"+string(st)])
}

func flagsProto(f Flags) *corev1.GuardianFlags {
	return &corev1.GuardianFlags{
		Custody: f.Custody, AcademicView: f.AcademicView, Billing: f.Billing, Pickup: f.Pickup,
		ConsentAuthority: f.ConsentAuthority, InfoOnly: f.InfoOnly,
	}
}

func childrenProto(children []Child) []*corev1.ChildLink {
	var out []*corev1.ChildLink
	for _, c := range children {
		out = append(out, &corev1.ChildLink{StudentId: c.StudentID, Name: c.Name, Grade: int32(c.Grade), Flags: flagsProto(c.Flags)})
	}
	return out
}

func rowProto(r Row) *corev1.PersonRow {
	return &corev1.PersonRow{
		Id: r.ID, Kind: kindProto(r.Kind), FirstName: r.FirstName, LastName: r.LastName, Status: statusProto(r.Status),
		Imported: r.Imported, Grade: int32(r.Grade), ClassName: r.ClassName, CoachName: r.CoachName, Email: r.Email,
		Children: childrenProto(r.Children), Roles: session.Roles(r.Roles), Coachees: int32(r.Coachees),
		ClassTeacherOf: r.ClassTeacherOf, SecondFactor: r.SecondFactor,
	}
}

func personProto(p Person) *corev1.Person {
	out := &corev1.Person{
		Id: p.ID, Kind: kindProto(p.Kind), FirstName: p.FirstName, LastName: p.LastName, BirthDate: dateProto(p.BirthDate),
		Grade: int32(p.Grade), ClassName: p.ClassName, ClassTeacherName: p.ClassTeacherName, CoachName: p.CoachName,
		CoachIsClassTeacher: p.CoachIsClassTeacher, Email: p.Email, Locale: p.Locale, ExternalId: p.ExternalID,
		LastSyncedAt: timeProto(p.LastSyncedAt), CreatedByName: p.CreatedByName, CreatedAt: timestamppb.New(p.CreatedAt),
		Account: &corev1.Account{
			Status:               statusProto(p.Status),
			SecondFactorRequired: p.Kind == KindStaff,
			SecondFactor:         p.SecondFactor,
			Passkey:              p.Passkey,
			Recovering:           p.Recovering,
			SignInLink:           p.HasAccount && p.Status == StatusActive && !p.Recovering,
			LastSignInAt:         timeProto(p.LastSignInAt),
			HasAccount:           p.HasAccount,
		},
		Children: childrenProto(p.Children), Roles: session.Roles(p.Roles), Coachees: int32(p.Coachees),
		ClassTeacherOf: p.ClassTeacherOf, Imported: p.Imported, SignInEmail: p.SignInEmail, MissingSince: timeProto(p.MissingSince),
		CoachUserId: p.CoachUserID, Mobile: p.Mobile,
	}
	for _, g := range p.Guardians {
		l := &corev1.GuardianLink{
			GuardianId: g.GuardianID, Name: g.Name, Email: g.Email, Status: statusProto(g.Status), Flags: flagsProto(g.Flags),
			Address: addressProto(g.Contact.Address), Phones: phonesProto(g.Contact.Phones), RowVersion: g.Version, Informed: g.Informed, PlannedInformed: g.PlannedInformed,
			ValidFrom: dateProto(g.From), PlannedFrom: dateProto(g.PlannedFrom), ChangedByName: g.ChangedBy, ChangedAt: timeProto(g.ChangedAt), ChangedReason: g.Reason,
		}
		if g.Until != nil {
			last := g.Until.AddDate(0, 0, -1)
			l.ValidUntil = dateProto(&last)
		}
		if g.Planned != nil {
			l.PlannedFlags = flagsProto(*g.Planned)
		}
		out.Guardians = append(out.Guardians, l)
	}
	if p.Kind == KindGuardian {
		out.Address, out.Phones = addressProto(p.Contact.Address), phonesProto(p.Contact.Phones)
	}
	return out
}

// isUUID reports whether s is a UUID in its text form.
func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}
