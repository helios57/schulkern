package people_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *people.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	return &site{t: t, pool: pool, svc: people.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))}
}

// as is the context of a call by a seeded persona.
func (s *site) as(persona string) context.Context {
	s.t.Helper()
	p, _ := seed.ByPersona(persona)
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s-" + persona, Roles: p.Roles})
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

var today = time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)

func code(err error) codes.Code { return status.Code(err) }

func names(rows []*corev1.PersonRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.GetFirstName()+" "+r.GetLastName())
	}
	return out
}

// UJ-17.S2, S3: the groups, sorted by last name, with search, class and status filters.
func TestListPeople(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	list := func(req *corev1.ListPeopleRequest) *corev1.ListPeopleResponse {
		t.Helper()
		out, err := s.svc.ListPeople(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	students := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Limit: 10})
	if students.GetStudents() != 55 || students.GetGuardians() != 85 || students.GetStaff() != 13 || students.GetMatched() != 55 {
		t.Fatalf("counts %d · %d · %d, matched %d", students.GetStudents(), students.GetGuardians(), students.GetStaff(), students.GetMatched())
	}
	want := []string{"Tim Aebi", "Ben Aeschlimann", "Lia Bachmann", "Sofia Berisha", "Luca Bianchi", "Marco Bieri", "Elin Bucher",
		"Noel Christen", "Laura Dubach", "Simon Eggenberger"}
	if got := names(students.GetRows()); !slices.Equal(got, want) {
		t.Fatalf("first page %v, want %v", got, want)
	}
	tim := students.GetRows()[0]
	if tim.GetClassName() != "OS 7/8" || tim.GetCoachName() != "Lukas Meier" || tim.GetGrade() != 9 ||
		tim.GetStatus() != corev1.PersonStatus_PERSON_STATUS_ACTIVE || !tim.GetImported() {
		t.Fatalf("Tim Aebi: %v", tim)
	}
	if ben := students.GetRows()[1]; ben.GetStatus() != corev1.PersonStatus_PERSON_STATUS_NO_LOGIN || ben.GetCoachName() != "Miriam Hofer" {
		t.Fatalf("Ben Aeschlimann: %v", ben)
	}

	kel := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Query: "kel", Limit: 10})
	if got := names(kel.GetRows()); !slices.Equal(got, []string{"Leo Keller", "Nora Keller"}) || kel.GetMatched() != 2 {
		t.Fatalf("kel: %v (%d)", got, kel.GetMatched())
	}
	classes, err := s.svc.ListClasses(ctx, &corev1.ListClassesRequest{})
	if err != nil || len(classes.GetClasses()) != 5 || len(classes.GetTeachers()) != 6 {
		t.Fatalf("classes %v, %v", classes, err)
	}
	var os78 string
	for _, c := range classes.GetClasses() {
		if c.GetName() == "OS 7/8" {
			os78 = c.GetId()
			if c.GetClassTeacherName() != "Petra Lang" {
				t.Fatalf("OS 7/8 teacher %q", c.GetClassTeacherName())
			}
		}
	}
	both := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Query: "kel", ClassId: os78,
		Status: corev1.PersonStatus_PERSON_STATUS_INVITED, Limit: 10})
	if got := names(both.GetRows()); !slices.Equal(got, []string{"Nora Keller"}) {
		t.Fatalf("kel, OS 7/8, invited: %v", got)
	}
	none := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Query: "kel", ClassId: os78,
		Status: corev1.PersonStatus_PERSON_STATUS_ACTIVE, Limit: 10})
	if len(none.GetRows()) != 0 || none.GetMatched() != 0 {
		t.Fatalf("kel, OS 7/8, active: %v", names(none.GetRows()))
	}
	// A search term is text, never a pattern.
	if got := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, Query: "%", Limit: 10}); got.GetMatched() != 0 {
		t.Fatalf("%% matched %d", got.GetMatched())
	}

	guardians := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_GUARDIAN, Query: "Keller", Limit: 10})
	if len(guardians.GetRows()) != 1 {
		t.Fatalf("guardians Keller: %v", names(guardians.GetRows()))
	}
	mirjam := guardians.GetRows()[0]
	if mirjam.GetEmail() != "mirjam@example.ch" || len(mirjam.GetChildren()) != 2 || mirjam.GetChildren()[0].GetName() != "Leo Keller" ||
		!mirjam.GetChildren()[1].GetFlags().GetCustody() || !mirjam.GetChildren()[1].GetFlags().GetAcademicView() || mirjam.GetChildren()[1].GetFlags().GetBilling() {
		t.Fatalf("Mirjam: %v", mirjam)
	}
	favre := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_GUARDIAN, Status: corev1.PersonStatus_PERSON_STATUS_NOT_INVITED, Limit: 10})
	if got := names(favre.GetRows()); !slices.Equal(got, []string{"Hélène Favre"}) || favre.GetRows()[0].GetImported() {
		t.Fatalf("not invited guardians: %v", got)
	}

	staff := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STAFF, Query: "meier", Limit: 10})
	if len(staff.GetRows()) != 1 {
		t.Fatalf("staff meier: %v", names(staff.GetRows()))
	}
	lukas := staff.GetRows()[0]
	if !slices.Equal(lukas.GetRoles(), []corev1.Role{corev1.Role_ROLE_TEACHER}) || lukas.GetCoachees() != 10 ||
		!slices.Equal(lukas.GetClassTeacherOf(), []string{"3./4. Klasse"}) || lukas.GetSecondFactor() || !lukas.GetImported() {
		t.Fatalf("Lukas: %v", lukas)
	}
	all := list(&corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STAFF, Limit: 0})
	if all.GetMatched() != 13 || len(all.GetRows()) != 13 {
		t.Fatalf("staff: %d of %d", len(all.GetRows()), all.GetMatched())
	}

	if _, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{}); code(err) != codes.InvalidArgument {
		t.Fatalf("without a kind: %v", err)
	}
	if _, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, ClassId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("bad class: %v", err)
	}
}

// UJ-17.S4: a student's page; a guardian's and a staff member's.
func TestGetPerson(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	noraID := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: noraID})
	if err != nil {
		t.Fatal(err)
	}
	n := got.GetPerson()
	if n.GetKind() != corev1.PersonKind_PERSON_KIND_STUDENT || n.GetFirstName() != "Nora" || n.GetGrade() != 10 ||
		n.GetBirthDate().GetYear() != 2012 || n.GetBirthDate().GetMonth() != 3 || n.GetBirthDate().GetDay() != 14 ||
		n.GetClassName() != "OS 7/8" || n.GetClassTeacherName() != "Petra Lang" || n.GetCoachName() != "Lukas Meier" || n.GetCoachIsClassTeacher() ||
		n.GetEmail() != "nora.keller@example.ch" || n.GetLocale() != "de-CH" || n.GetExternalId() != "S-1042" || !n.GetImported() ||
		n.GetLastSyncedAt() == nil || n.GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_INVITED ||
		n.GetAccount().GetSignInLink() || n.GetAccount().GetSecondFactorRequired() {
		t.Fatalf("Nora: %v", n)
	}
	if len(n.GetGuardians()) != 1 || n.GetGuardians()[0].GetName() != "Mirjam Keller" || !n.GetGuardians()[0].GetFlags().GetCustody() {
		t.Fatalf("Nora's guardians: %v", n.GetGuardians())
	}

	mirjamID := s.id(`SELECT g.guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'mirjam@example.ch'`)
	got, err = s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: mirjamID})
	if err != nil || got.GetPerson().GetKind() != corev1.PersonKind_PERSON_KIND_GUARDIAN || len(got.GetPerson().GetChildren()) != 2 ||
		got.GetPerson().GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_ACTIVE || !got.GetPerson().GetAccount().GetSignInLink() ||
		got.GetPerson().GetExternalId() != "mirjam@example.ch" {
		t.Fatalf("Mirjam: %v, %v", got, err)
	}

	lukasID := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	got, err = s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: lukasID})
	if err != nil || got.GetPerson().GetKind() != corev1.PersonKind_PERSON_KIND_STAFF || got.GetPerson().GetExternalId() != "P-104" ||
		got.GetPerson().GetCoachees() != 10 || !got.GetPerson().GetAccount().GetSecondFactorRequired() {
		t.Fatalf("Lukas: %v, %v", got, err)
	}

	for _, id := range []string{"", "not-a-uuid", "00000000-0000-7000-8000-000000000000"} {
		if _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: id}); code(err) != codes.NotFound {
			t.Errorf("%q: %v", id, err)
		}
	}
	// A guardian is no staff member: Mirjam's account ID names nobody on its own.
	if _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: s.id(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)}); code(err) != codes.NotFound {
		t.Fatalf("Mirjam's account ID: %v", err)
	}
}

func (s *site) class(name string) string {
	return s.id(`SELECT class_id::text FROM classes WHERE name = $1`, name)
}

func key(n int) string {
	return "0190a3c4-0000-7000-8000-" + time.Date(2000, 1, 1, 0, 0, n, 0, time.UTC).Format("150405") + "000000"
}

// UJ-17.S7: a student by hand with a new guardian and a known one; audited; no duplicate.
func TestCreateStudent(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	ctxBG := context.Background()
	before, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{})
	if err != nil || before.GetInvitationsOpen() != 17 || before.GetNotInvited() != 1 || !before.GetAuditVisible() || len(before.GetRecentAudit()) != 0 {
		t.Fatalf("dashboard before: %v, %v", before, err)
	}
	req := &corev1.CreateStudentRequest{
		IdempotencyKey: key(1), FirstName: "Milan", LastName: "Kovac", Locale: "de-CH", Grade: 11, ClassId: s.class("OS 8/9"),
		BirthDate: &commonv1.LocalDate{Year: 2011, Month: 5, Day: 2},
		Guardians: []*corev1.NewGuardian{
			{FirstName: "Jana", LastName: "Kovac", Email: "jana.kovac@example.ch"},
			{FirstName: "Mirjam", LastName: "Keller", Email: "MIRJAM@example.ch"},
		},
	}
	created, err := s.svc.CreateStudent(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.svc.CreateStudent(ctx, req)
	if err != nil || again.GetId() != created.GetId() {
		t.Fatalf("the repeated request: %v, %v", again, err)
	}
	milan, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: created.GetId()})
	if err != nil {
		t.Fatal(err)
	}
	m := milan.GetPerson()
	if m.GetImported() || m.GetExternalId() != "" || m.GetCoachName() != "Simon Hunziker" || !m.GetCoachIsClassTeacher() ||
		m.GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_NOT_INVITED || m.GetCreatedByName() != "Karin Tobler" || len(m.GetGuardians()) != 2 {
		t.Fatalf("Milan: %v", m)
	}
	for _, g := range m.GetGuardians() {
		if !g.GetFlags().GetCustody() || !g.GetFlags().GetAcademicView() || g.GetFlags().GetInfoOnly() {
			t.Errorf("%s: %v", g.GetName(), g.GetFlags())
		}
	}
	var mirjams, guardians int
	if err := s.pool.QueryRow(ctxBG, `SELECT (SELECT count(*) FROM users WHERE email = 'mirjam@example.ch'), (SELECT count(*) FROM guardians)`).
		Scan(&mirjams, &guardians); err != nil || mirjams != 1 || guardians != 86 {
		t.Fatalf("%d Mirjams, %d guardians (%v)", mirjams, guardians, err)
	}
	var mails int
	if err := s.pool.QueryRow(ctxBG, `SELECT count(*) FROM background_jobs`).Scan(&mails); err != nil || mails != 0 {
		t.Fatalf("%d jobs queued: no invitation is sent on saving (%v)", mails, err)
	}
	after, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{})
	if err != nil || after.GetNotInvited() != 3 {
		t.Fatalf("dashboard after: %v, %v", after, err)
	}
	var actions []string
	for _, e := range after.GetRecentAudit() {
		actions = append(actions, e.GetAction()+" "+e.GetSubjectName()+" "+e.GetRelatedName())
		if e.GetActorName() != "Karin Tobler" || e.GetReason() != "" || e.GetOverride() {
			t.Errorf("entry %v", e)
		}
	}
	want := []string{"GUARDIAN_LINKED Mirjam Keller Milan Kovac", "GUARDIAN_LINKED Jana Kovac Milan Kovac", "PERSON_CREATED Jana Kovac ",
		"PERSON_CREATED Milan Kovac "}
	if !slices.Equal(actions, want) {
		t.Fatalf("audit %v, want %v", actions, want)
	}
	var events int
	if err := s.pool.QueryRow(ctxBG, `SELECT count(*) FROM domain_events WHERE type = $1 AND 'office' = ANY(scopes)`, people.EventType).Scan(&events); err != nil || events != 1 {
		t.Fatalf("%d events (%v)", events, err)
	}
}

func TestCreateStudent_refusals(t *testing.T) {
	s := newSite(t)
	admin, secretary := s.as("UP-09"), s.as("UP-12")
	class := s.class("OS 8/9")
	base := func() *corev1.CreateStudentRequest {
		return &corev1.CreateStudentRequest{IdempotencyKey: key(2), FirstName: "Milan", LastName: "Kovac", Locale: "de-CH", Grade: 11, ClassId: class}
	}
	cases := map[string]struct {
		ctx  context.Context
		edit func(*corev1.CreateStudentRequest)
		want codes.Code
		msg  string
	}{
		"secretary links": {secretary, func(r *corev1.CreateStudentRequest) {
			r.Guardians = []*corev1.NewGuardian{{Email: "jana.kovac@example.ch"}}
		}, codes.PermissionDenied, ""},
		"no first name":  {admin, func(r *corev1.CreateStudentRequest) { r.FirstName = " " }, codes.InvalidArgument, "first_name"},
		"no last name":   {admin, func(r *corev1.CreateStudentRequest) { r.LastName = "" }, codes.InvalidArgument, "last_name"},
		"no grade":       {admin, func(r *corev1.CreateStudentRequest) { r.Grade = 0 }, codes.InvalidArgument, "grade"},
		"no class":       {admin, func(r *corev1.CreateStudentRequest) { r.ClassId = "" }, codes.InvalidArgument, "class_id"},
		"unknown class":  {admin, func(r *corev1.CreateStudentRequest) { r.ClassId = "00000000-0000-7000-8000-000000000000" }, codes.InvalidArgument, "class_id"},
		"bad locale":     {admin, func(r *corev1.CreateStudentRequest) { r.Locale = "rm" }, codes.InvalidArgument, "locale"},
		"bad email":      {admin, func(r *corev1.CreateStudentRequest) { r.Email = "milan@" }, codes.InvalidArgument, "email"},
		"taken email":    {admin, func(r *corev1.CreateStudentRequest) { r.Email = "lukas.meier@example.ch" }, codes.AlreadyExists, "email"},
		"bad coach":      {admin, func(r *corev1.CreateStudentRequest) { r.CoachUserId = "x" }, codes.InvalidArgument, "coach_user_id"},
		"bad birth date": {admin, func(r *corev1.CreateStudentRequest) { r.BirthDate = &commonv1.LocalDate{Year: 2011, Month: 2, Day: 30} }, codes.InvalidArgument, "birth_date"},
		"no key":         {admin, func(r *corev1.CreateStudentRequest) { r.IdempotencyKey = "" }, codes.InvalidArgument, "idempotency_key"},
		"bad guardian": {admin, func(r *corev1.CreateStudentRequest) {
			r.Guardians = []*corev1.NewGuardian{{FirstName: "Jana", Email: "jana@"}}
		}, codes.InvalidArgument, "guardian_email"},
		"nameless": {admin, func(r *corev1.CreateStudentRequest) {
			r.Guardians = []*corev1.NewGuardian{{Email: "jana.kovac@example.ch"}}
		}, codes.InvalidArgument, "guardian_name"},
		"student guardian": {admin, func(r *corev1.CreateStudentRequest) {
			r.Guardians = []*corev1.NewGuardian{{Email: "jonas.flury@example.ch"}}
		}, codes.AlreadyExists, "email"},
		"many guardians": {admin, func(r *corev1.CreateStudentRequest) {
			r.Guardians = make([]*corev1.NewGuardian, 5)
		}, codes.InvalidArgument, "guardians"},
	}
	for name, c := range cases {
		req := base()
		c.edit(req)
		_, err := s.svc.CreateStudent(c.ctx, req)
		if code(err) != c.want || (c.msg != "" && status.Convert(err).Message() != c.msg) {
			t.Errorf("%s: %v, want %s %s", name, err, c.want, c.msg)
		}
	}
	var students int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM students`).Scan(&students); err != nil || students != 55 {
		t.Fatalf("%d students after the refusals (%v)", students, err)
	}
	// The secretary adds a student without guardians; the key of another person's command is refused.
	ok := base()
	ok.IdempotencyKey = key(3)
	if _, err := s.svc.CreateStudent(secretary, ok); err != nil {
		t.Fatalf("secretary: %v", err)
	}
	if _, err := s.svc.CreateStudent(admin, ok); code(err) != codes.InvalidArgument {
		t.Fatalf("another person's key: %v", err)
	}
	// The secretary's dashboard has no audit entries.
	d, err := s.svc.GetDashboard(secretary, &corev1.GetDashboardRequest{})
	if err != nil || d.GetAuditVisible() || len(d.GetRecentAudit()) != 0 || d.GetNotInvited() != 2 {
		t.Fatalf("secretary's dashboard: %v, %v", d, err)
	}
	if _, err := s.svc.CreateStudent(context.Background(), ok); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if _, err := s.svc.GetDashboard(context.Background(), &corev1.GetDashboardRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
}

// UJ-17.S9: a staff member by hand.
func TestCreateStaff(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	req := &corev1.CreateStaffRequest{IdempotencyKey: key(4), FirstName: "Nadia", LastName: "Röthlisberger",
		Email: "nadia.roethlisberger@example.ch", Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_SECRETARY}}
	created, err := s.svc.CreateStaff(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: created.GetId()})
	if err != nil {
		t.Fatal(err)
	}
	n := got.GetPerson()
	if n.GetKind() != corev1.PersonKind_PERSON_KIND_STAFF || !slices.Equal(n.GetRoles(), []corev1.Role{corev1.Role_ROLE_SECRETARY}) ||
		n.GetImported() || n.GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_NOT_INVITED || n.GetAccount().GetSecondFactor() ||
		n.GetCreatedByName() != "Karin Tobler" {
		t.Fatalf("Nadia: %v", n)
	}
	d, _ := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{})
	if len(d.GetRecentAudit()) != 1 || d.GetRecentAudit()[0].GetAfter() != "SECRETARY" || d.GetRecentAudit()[0].GetSubjectKind() != corev1.PersonKind_PERSON_KIND_STAFF {
		t.Fatalf("audit %v", d.GetRecentAudit())
	}
	req.IdempotencyKey = key(5)
	if _, err := s.svc.CreateStaff(ctx, req); code(err) != codes.AlreadyExists {
		t.Fatalf("the same address again: %v", err)
	}
	for name, edit := range map[string]func(*corev1.CreateStaffRequest){
		"guardian role": func(r *corev1.CreateStaffRequest) { r.Roles = []corev1.Role{corev1.Role_ROLE_GUARDIAN} },
		"no role":       func(r *corev1.CreateStaffRequest) { r.Roles = nil },
		"no name":       func(r *corev1.CreateStaffRequest) { r.FirstName = "" },
		"no last name":  func(r *corev1.CreateStaffRequest) { r.LastName = "" },
		"no email":      func(r *corev1.CreateStaffRequest) { r.Email = "" },
		"bad locale":    func(r *corev1.CreateStaffRequest) { r.Locale = "" },
	} {
		r := &corev1.CreateStaffRequest{IdempotencyKey: key(6), FirstName: "Nadia", LastName: "R", Email: "n@example.ch", Locale: "de-CH",
			Roles: []corev1.Role{corev1.Role_ROLE_TEACHER, corev1.Role_ROLE_SCHOOL_ADMIN}}
		edit(r)
		if _, err := s.svc.CreateStaff(ctx, r); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.CreateStaff(context.Background(), req); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
}

// The relationship facts: Mirjam is a guardian of Leo and Nora; Lukas coaches 10 and teaches the
// 3./4. Klasse, whose Ruth Ammann coachees are no coachees of his.
func TestRelations(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	mirjam := s.id(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)
	lukas := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	nora := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	anna := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1013'`)
	r, err := people.Relations(ctx, s.pool, today, mirjam)
	if err != nil || len(r.Guardian) != 2 || !r.GuardianOf(nora) || !r.ActsFor(nora) || r.CoachOf(nora) {
		t.Fatalf("Mirjam: %+v, %v", r, err)
	}
	r, err = people.Relations(ctx, s.pool, today, lukas)
	if err != nil || len(r.Coachees) != 10 || !r.CoachOf(nora) || r.ClassTeacherOf(nora) || !r.ClassTeacherOf(anna) || r.CoachOf(anna) ||
		len(r.ClassMembers) != 9 || r.GuardianOf(nora) {
		t.Fatalf("Lukas: %d coachees, %d class members, %v", len(r.Coachees), len(r.ClassMembers), err)
	}
	info := authz.Relations{Guardian: map[string]authz.GuardianRights{nora: {InfoOnly: true}}}
	if !info.GuardianOf(nora) || info.ActsFor(nora) {
		t.Fatal("an info-only guardian is a guardian who does not act for the child")
	}
}

// The school year, classes and an imported persona, as the roster writes them: a second year that
// overlaps and a class name twice are refused by the database.
func TestYearsClassesAndImports(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	if _, err := people.AddYear(ctx, s.pool, "2026/27 bis", today, today.AddDate(0, 1, 0)); err == nil {
		t.Fatal("an overlapping school year was stored")
	}
	year, err := people.AddYear(ctx, s.pool, "2027/28", time.Date(2027, 8, 16, 0, 0, 0, 0, time.UTC), time.Date(2028, 7, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := people.AddClass(ctx, s.pool, year, "OS 7/8", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := people.AddClass(ctx, s.pool, year, "OS 7/8", ""); err == nil {
		t.Fatal("a class name was stored twice in one year")
	}
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	if err := people.MarkImported(ctx, s.pool, karin, people.External{Source: people.SourceRoster, ID: "P-100", SyncedAt: testfx.FixtureStart()}); err != nil {
		t.Fatal(err)
	}
	got, err := s.svc.GetPerson(s.as("UP-09"), &corev1.GetPersonRequest{Id: karin})
	if err != nil || !got.GetPerson().GetImported() || got.GetPerson().GetExternalId() != "P-100" {
		t.Fatalf("Karin: %v, %v", got, err)
	}
	if err := people.MarkImported(ctx, s.pool, "x", people.External{Source: people.SourceRoster, ID: "P-1"}); err == nil {
		t.Fatal("an account that is no UUID was marked")
	}
}

// Without its database every RPC answers INTERNAL and names no SQL.
func TestService_databaseDown(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	nora := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	class := s.class("OS 8/9")
	s.pool.Close()
	calls := map[string]func() error{
		"GetDashboard": func() error { _, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{}); return err },
		"ListPeople": func() error {
			_, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_GUARDIAN})
			return err
		},
		"ListStudents": func() error {
			_, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT})
			return err
		},
		"ListStaff": func() error {
			_, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STAFF})
			return err
		},
		"GetPerson":   func() error { _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: nora}); return err },
		"ListClasses": func() error { _, err := s.svc.ListClasses(ctx, &corev1.ListClassesRequest{}); return err },
		"CreateStudent": func() error {
			_, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(7), FirstName: "M", LastName: "K",
				Locale: "de-CH", Grade: 11, ClassId: class})
			return err
		},
		"CreateStaff": func() error {
			_, err := s.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(8), FirstName: "N", LastName: "R",
				Email: "n.r@example.ch", Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}})
			return err
		},
	}
	if _, err := people.Relations(context.Background(), s.pool, today, nora); err == nil {
		t.Error("Relations without a database")
	}
	for name, call := range calls {
		if err := call(); code(err) != codes.Internal || status.Convert(err).Message() != "internal" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
