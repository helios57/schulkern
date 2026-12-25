package people_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *people.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	return newSiteOn(t, "")
}

// newSiteOn is the service of a public demo with its mail domain ("" for none).
func newSiteOn(t *testing.T, domain notify.MailDomain) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	return &site{t: t, pool: pool, clock: clk, svc: people.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), domain)}
}

// as is the context of a call by a seeded persona.
func (s *site) as(persona string) context.Context {
	s.t.Helper()
	p, _ := seed.ByPersona(persona)
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: openSession(s.t, s.pool, s.clock.Now(), id), Roles: p.Roles})
}

// openSession stores a signed-in session of the account whose second factor was entered at now, as
// a sign-in does: a sensitive action (SetRoles) checks its step-up against the session (UJ-11.S2).
func openSession(t *testing.T, pool *pgxpool.Pool, now time.Time, userID string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation,
		                           method, created_at, last_seen_at, second_factor_at)
		VALUES ($1::uuid, sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '15 minutes',
		        sha256(gen_random_uuid()::text::bytea), $2::timestamptz + interval '7 days', 1, 'MAGIC_LINK', $2, $2, $2)
		RETURNING session_id::text`, userID, now).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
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
	if got := names(kel.GetRows()); !slices.Equal(got, []string{"Leo Keller", "Norah Keller"}) || kel.GetMatched() != 2 {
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
	if got := names(both.GetRows()); !slices.Equal(got, []string{"Norah Keller"}) {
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
		!mirjam.GetChildren()[1].GetFlags().GetCustody() || !mirjam.GetChildren()[1].GetFlags().GetAcademicView() || !mirjam.GetChildren()[1].GetFlags().GetBilling() {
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
	// Every word counts, in any order and without accents: a name with a class, a guardian, a role as the caller reads it (UJ-17.S170).
	student, guardian, member := corev1.PersonKind_PERSON_KIND_STUDENT, corev1.PersonKind_PERSON_KIND_GUARDIAN, corev1.PersonKind_PERSON_KIND_STAFF
	for _, c := range []struct {
		kind  corev1.PersonKind
		query string
		want  []string
	}{{student, "keller nora os 7", []string{"Norah Keller"}}, {student, "keller 5./6.", nil}, {guardian, "favre helene", []string{"Hélène Favre"}},
		{member, "meier lehrperson", []string{"Lukas Meier"}}, {member, "sekretariat", []string{"Andrea Brunner"}}, {member, "meier sekretariat", nil}} {
		if got := names(list(&corev1.ListPeopleRequest{Kind: c.kind, Query: c.query, Limit: 10}).GetRows()); !slices.Equal(got, c.want) {
			t.Errorf("%q finds %v, want %v", c.query, got, c.want)
		}
	}
	if _, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: student, Query: strings.Repeat("a", 101)}); code(err) != codes.InvalidArgument {
		t.Errorf("a long search: %v", err)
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
	if _, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, SiteId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("bad site: %v", err)
	}
}

// UJ-17.S62: the classes carry their site (the first one for a class without one), the sites come
// with the classes, and the students filter by their class's site.
func TestListPeople_bySite(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12")
	classes, err := s.svc.ListClasses(ctx, &corev1.ListClassesRequest{})
	if err != nil || len(classes.GetSites()) != 0 || classes.GetClasses()[0].GetSiteId() != "" {
		t.Fatalf("no sites: %v %v", classes, err)
	}
	main := s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	spielhausen := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	if _, err := s.pool.Exec(context.Background(), `UPDATE classes SET site_id = $1::uuid WHERE name = 'Basisstufe'`, spielhausen); err != nil {
		t.Fatal(err)
	}
	classes, err = s.svc.ListClasses(ctx, &corev1.ListClassesRequest{})
	if err != nil || len(classes.GetSites()) != 2 || classes.GetSites()[0].GetName() != "Lernwil" {
		t.Fatalf("sites %v %v", classes.GetSites(), err)
	}
	for _, c := range classes.GetClasses() {
		if want := map[bool]string{true: spielhausen, false: main}[c.GetName() == "Basisstufe"]; c.GetSiteId() != want {
			t.Fatalf("%s at %s", c.GetName(), c.GetSiteId())
		}
	}
	list := func(site string) *corev1.ListPeopleResponse {
		out, err := s.svc.ListPeople(ctx, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, SiteId: site, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	at, rest := list(spielhausen), list(main)
	if at.GetMatched() == 0 || at.GetMatched()+rest.GetMatched() != at.GetStudents() {
		t.Fatalf("Spielhausen %d, Lernwil %d of %d", at.GetMatched(), rest.GetMatched(), at.GetStudents())
	}
	for _, r := range at.GetRows() {
		if r.GetClassName() != "Basisstufe" {
			t.Fatalf("Spielhausen lists %s of %s", r.GetLastName(), r.GetClassName())
		}
	}
	// The sites cannot be read: the classes fail too.
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE sites RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ListClasses(ctx, &corev1.ListClassesRequest{}); code(err) != codes.Internal {
		t.Fatalf("without sites: %v", err)
	}
	if _, err := people.Sites(context.Background(), s.pool); err == nil {
		t.Fatal("read the sites of a missing table")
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
	if n.GetKind() != corev1.PersonKind_PERSON_KIND_STUDENT || n.GetFirstName() != "Norah" || n.GetGrade() != 10 ||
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
	if err != nil || before.GetInvitationsOpen() != 18 || before.GetNotInvited() != 1 || !before.GetAuditVisible() || len(before.GetRecentAudit()) != 0 {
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
	// No invitation is sent on saving: the one job is the neutral email of Mirjam's notice that Milan
	// is now linked to her account (UJ-11.E18); Jana, not yet invited, gets no notice.
	var kinds []string
	if err := s.pool.QueryRow(ctxBG, `SELECT coalesce(array_agg(kind ORDER BY kind), '{}') FROM background_jobs`).Scan(&kinds); err != nil ||
		len(kinds) != 1 || kinds[0] != notify.JobNoticeEmail {
		t.Fatalf("jobs queued: %v (%v)", kinds, err)
	}
	var notices []string
	if err := s.pool.QueryRow(ctxBG, `
		SELECT coalesce(array_agg(u.email::text || ' ' || n.kind || ' ' || n.related_id::text), '{}')
		FROM notifications n JOIN users u USING (user_id)`).Scan(&notices); err != nil ||
		len(notices) != 1 || notices[0] != "mirjam@example.ch "+notify.KindGuardianLinked+" "+created.GetId() {
		t.Fatalf("notices: %v (%v)", notices, err)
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
	// Each entry names the role the actor acted in.
	if n := s.id(`SELECT count(*)::text FROM admin_audit_log WHERE actor_roles = $1`, int32(authz.RoleSchoolAdmin)); n != "4" {
		t.Fatalf("%s entries in the school admin's role, want 4", n)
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
		"grade 13":       {admin, func(r *corev1.CreateStudentRequest) { r.Grade = 13 }, codes.InvalidArgument, "grade"},
		"grade -1":       {admin, func(r *corev1.CreateStudentRequest) { r.Grade = -1 }, codes.InvalidArgument, "grade"},
		"no class":       {admin, func(r *corev1.CreateStudentRequest) { r.ClassId = "" }, codes.InvalidArgument, "class_id"},
		"unknown class":  {admin, func(r *corev1.CreateStudentRequest) { r.ClassId = "00000000-0000-7000-8000-000000000000" }, codes.InvalidArgument, "class_id"},
		"bad locale":     {admin, func(r *corev1.CreateStudentRequest) { r.Locale = "rm" }, codes.InvalidArgument, "locale"},
		"bad email":      {admin, func(r *corev1.CreateStudentRequest) { r.Email = "milan@" }, codes.InvalidArgument, "email"},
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

// Families share addresses (owner, 2026-12-08): a student's contact address may be a staff member's,
// her guardian's or another student's, and a guardian or staff member may have a student's contact
// address. Only the address of a student's own sign-in account stays hers.
func TestSharedAddresses(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	class := s.class("OS 8/9")
	student := func(n int, first, email string, guardians ...*corev1.NewGuardian) string {
		t.Helper()
		out, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(20 + n), FirstName: first, LastName: "Kovac",
			Locale: "de-CH", Grade: 11, ClassId: class, Email: email, Guardians: guardians})
		if err != nil {
			t.Fatalf("%s: %v", first, err)
		}
		return out.GetId()
	}
	family := "familie.kovac@example.ch"
	// Milan has the family's address, and so has his guardian Jana, in one request.
	milan := student(1, "Milan", family, &corev1.NewGuardian{FirstName: "Jana", LastName: "Kovac", Email: family})
	// His sister Lea shares it; Ivo has his teacher's address.
	student(2, "Lea", family)
	student(3, "Ivo", "lukas.meier@example.ch")
	got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: milan})
	if err != nil || got.GetPerson().GetEmail() != family || len(got.GetPerson().GetGuardians()) != 1 || got.GetPerson().GetGuardians()[0].GetEmail() != family {
		t.Fatalf("Milan: %v, %v", got, err)
	}
	// A staff member with a student's contact address is accepted too.
	if _, err := s.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(24), FirstName: "Lea", LastName: "Kovac",
		Email: "lea.k@example.ch", Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}}); err != nil {
		t.Fatal(err)
	}
	student(5, "Tara", "lea.k@example.ch")
	shared := s.id(`SELECT count(*)::text FROM students WHERE email = $1`, family)
	if shared != "2" {
		t.Fatalf("%s students with the family's address, want 2", shared)
	}
}

// Besides HarmoS 1–11 a student may be in the playgroup year (0) or a voluntary 10th school year (12)
// (owner, 2026-12-08).
func TestGrades_playgroupAndTenthYear(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	for i, grade := range []int32{0, 12} {
		out, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(50 + i), FirstName: "Mia", LastName: "Kovac",
			Locale: "de-CH", Grade: grade, ClassId: s.class("OS 8/9")})
		if err != nil {
			t.Fatalf("grade %d: %v", grade, err)
		}
		got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: out.GetId()})
		if err != nil || got.GetPerson().GetGrade() != grade {
			t.Fatalf("grade %d: %v, %v", grade, got, err)
		}
	}
	// The 10th year is past the login grade: she will get a login; the playgroup child will not.
	d, err := s.svc.GetDashboard(ctx, &corev1.GetDashboardRequest{})
	if err != nil || d.GetNotInvited() != 2 {
		t.Fatalf("dashboard: %v, %v", d, err)
	}
}

// On the public demo every address entered must be on its mail domain (REQ-TECH-QA-012).
func TestDemoMailDomain(t *testing.T) {
	s := newSiteOn(t, "demo.schulkern.test")
	ctx := s.as("UP-09")
	class := s.class("OS 8/9")
	refused := func(what string, err error) {
		t.Helper()
		if code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "mail_domain:demo.schulkern.test" {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(30), FirstName: "Milan", LastName: "Kovac",
		Locale: "de-CH", Grade: 11, ClassId: class,
		Guardians: []*corev1.NewGuardian{{FirstName: "Jana", LastName: "Kovac", Email: "jana.kovac@example.ch"}}})
	refused("a guardian @example.ch", err)
	_, err = s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(31), FirstName: "Milan", LastName: "Kovac",
		Locale: "de-CH", Grade: 11, ClassId: class, Email: "milan@example.org"})
	refused("a student @example.org", err)
	_, err = s.svc.CreateStaff(ctx, &corev1.CreateStaffRequest{IdempotencyKey: key(32), FirstName: "Nadia", LastName: "R",
		Email: "nadia@demo.schulkern.test.example.ch", Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}})
	refused("a staff member on a longer domain", err)
	if n := s.id(`SELECT count(*)::text FROM users WHERE email LIKE '%kovac%' OR email LIKE 'nadia%'`); n != "0" {
		t.Fatalf("%s accounts written by refused requests", n)
	}
	// On the domain (any case) it is saved.
	if _, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(33), FirstName: "Milan", LastName: "Kovac",
		Locale: "de-CH", Grade: 11, ClassId: class, Email: "milan@Demo.Schulkern.test",
		Guardians: []*corev1.NewGuardian{{FirstName: "Jana", LastName: "Kovac", Email: "jana@demo.schulkern.test"}}}); err != nil {
		t.Fatal(err)
	}
}

// Two requests that create the same new guardian at once: the second finds the address taken by an
// account committed after it looked, and answers ABORTED, so the form sends it again; sent again,
// it links the account.
func TestCreateStudent_concurrentNewGuardian(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	bg := context.Background()
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(bg)
	if _, err := tx.Exec(bg, `INSERT INTO users (email, first_name, last_name, roles, status, preferred_locale, created_at, updated_at)
		VALUES ('jana.kovac@example.ch', 'Jana', 'Kovac', $1, 'NOT_INVITED', 'de-CH', $2, $2)`, int32(authz.RoleGuardian), testfx.FixtureStart()); err != nil {
		t.Fatal(err)
	}
	req := &corev1.CreateStudentRequest{IdempotencyKey: key(40), FirstName: "Milan", LastName: "Kovac", Locale: "de-CH", Grade: 11,
		ClassId: s.class("OS 8/9"), Guardians: []*corev1.NewGuardian{{FirstName: "Jana", LastName: "Kovac", Email: "jana.kovac@example.ch"}}}
	done := make(chan error, 1)
	go func() {
		_, err := s.svc.CreateStudent(ctx, req)
		done <- err
	}()
	testfx.Eventually(t, "the request waits for the other account", func() bool {
		var waiting int
		_ = s.pool.QueryRow(bg, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return waiting > 0
	})
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; code(err) != codes.Aborted {
		t.Fatalf("the concurrent request: %v, want ABORTED", err)
	}
	created, err := s.svc.CreateStudent(ctx, req)
	if err != nil {
		t.Fatalf("sent again: %v", err)
	}
	got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: created.GetId()})
	if err != nil || len(got.GetPerson().GetGuardians()) != 1 || s.id(`SELECT count(*)::text FROM users WHERE email = 'jana.kovac@example.ch'`) != "1" {
		t.Fatalf("Milan after the retry: %v, %v", got, err)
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

// A teacher's account that goes (the demo reset deletes accounts outside its seed, an offboarding
// later) leaves her class without a class teacher and hands her coachees back to their class
// teachers; the classes, students and enrolments stay (ON DELETE SET NULL, migration 0020).
func TestDeletedTeacher_leavesClassAndCoacheesWithoutHer(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	lukas := s.id(`SELECT user_id::text FROM users WHERE email = $1`, seed.Lukas.Email)
	nora := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	anna := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1013'`)
	// Before: Lukas is the class teacher of Anna's class and Nora's own coach.
	class := s.id(`SELECT e.class_id::text FROM student_enrollments e JOIN classes c USING (class_id)
		WHERE e.student_id = $1::uuid AND c.class_teacher_user_id = $2::uuid`, anna, lukas)
	s.id(`SELECT student_id::text FROM student_enrollments WHERE student_id = $1::uuid AND coach_user_id = $2::uuid`, nora, lukas)
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := s.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	students, enrolments := count(`SELECT count(*) FROM students`), count(`SELECT count(*) FROM student_enrollments`)

	if _, err := s.pool.Exec(ctx, `DELETE FROM users WHERE user_id = $1::uuid`, lukas); err != nil {
		t.Fatalf("deleting the teacher's account: %v", err)
	}
	if n := count(`SELECT count(*) FROM classes WHERE class_id = $1::uuid AND class_teacher_user_id IS NULL`, class); n != 1 {
		t.Fatal("the class still has a class teacher, or is gone")
	}
	if n := count(`SELECT count(*) FROM student_enrollments WHERE student_id = $1::uuid AND coach_user_id IS NULL`, nora); n == 0 {
		t.Fatal("Nora's coach is not cleared")
	}
	if n := count(`SELECT count(*) FROM student_enrollments WHERE coach_user_id = $1::uuid`, lukas); n != 0 {
		t.Fatalf("%d enrolments still name the deleted coach", n)
	}
	if count(`SELECT count(*) FROM students`) != students || count(`SELECT count(*) FROM student_enrollments`) != enrolments {
		t.Fatal("students or enrolments went with the teacher's account")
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

// UJ-17.S78, UJ-17.E55, UJ-17.E56: a teacher who is neither Nora's class teacher nor her coach reads her page without
// the AHV number, the external ID, the corrections, the account and the guardians' rights; a guardian's and a staff
// member's page stay closed to her, and she changes nothing.
func TestGetPerson_teacherReadsStudentOnly(t *testing.T) {
	s := newSite(t)
	office := s.as("UP-09")
	noraID := s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
	s.withKeys()
	mirjam, _ := s.guardian("mirjam@example.ch")
	if _, err := s.svc.UpdateGuardianContact(office, mirjamContact(1, mirjam)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.UpdateStudent(office, noraStatistics(2, noraID, exampleAHV)); err != nil {
		t.Fatal(err)
	}
	// A local correction of an imported field: the office's answer lists it, the teacher's must not.
	corr := norahUpdate(3, "Nora", map[string]string{"first_name": "Schreibweise gemäss Pass"})
	corr.Id = noraID
	if _, err := s.svc.UpdateStudent(office, corr); err != nil {
		t.Fatal(err)
	}
	// The office's page holds what the teacher must not get, so an empty answer is not an empty record.
	full, err := s.svc.GetPerson(office, &corev1.GetPersonRequest{Id: noraID})
	if err != nil || full.GetPerson().GetStatistics().GetAhvNumber() == "" || full.GetPerson().GetExternalId() == "" || len(full.GetPerson().GetCorrections()) == 0 || full.GetPerson().GetAccount() == nil ||
		full.GetPerson().GetGuardians()[0].GetFlags() == nil {
		t.Fatalf("office page: %v, %v", full, err)
	}

	// Simon Hunziker teaches Nora neither as her class teacher nor as her coach.
	var simonID string
	if err := s.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = 'simon.hunziker@example.ch'`).Scan(&simonID); err != nil {
		t.Fatal(err)
	}
	ctx := session.WithPrincipal(context.Background(), session.Principal{UserID: simonID, SessionID: openSession(t, s.pool, s.clock.Now(), simonID), Roles: authz.RoleTeacher})
	got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: noraID})
	if err != nil {
		t.Fatal(err)
	}
	n := got.GetPerson()
	if n.GetFirstName() != "Nora" || n.GetClassName() != "OS 7/8" || n.GetClassTeacherName() != "Petra Lang" ||
		n.GetCoachName() != "Lukas Meier" || n.GetBirthDate().GetYear() != 2012 || n.GetEmail() != "nora.keller@example.ch" {
		t.Fatalf("Nora: %v", n)
	}
	if len(n.GetGuardians()) != 1 || n.GetGuardians()[0].GetName() != "Mirjam Keller" || n.GetGuardians()[0].GetEmail() == "" ||
		n.GetGuardians()[0].GetAddress().GetPostalCode() == "" || len(n.GetGuardians()[0].GetPhones()) != 2 {
		t.Fatalf("guardians: %v", n.GetGuardians())
	}
	if st := n.GetStatistics(); st.GetSex() == "" || st.GetNationality() != "" || st.GetFirstLanguage() != "" || st.GetCurriculumStatus() == "" {
		t.Fatalf("statistics: %v", st)
	}
	// Every sensitive field is absent, not only empty in the page.
	g := n.GetGuardians()[0]
	if n.GetStatistics().GetAhvNumber() != "" || n.GetExternalId() != "" || n.GetLastSyncedAt() != nil || n.GetImported() ||
		n.GetCreatedByName() != "" || n.GetCreatedAt() != nil || n.GetAccount() != nil || n.GetSignInEmail() != "" ||
		n.GetMissingSince() != nil || n.GetCoachUserId() != "" || len(n.GetCorrections()) != 0 ||
		g.GetFlags() != nil || g.GetGuardianId() != "" || g.GetStatus() != corev1.PersonStatus_PERSON_STATUS_UNSPECIFIED || got.GetPlan() != nil {
		t.Fatalf("a field a teacher must not read: %v", got)
	}

	mirjamID := s.id(`SELECT g.guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'mirjam@example.ch'`)
	lukasID := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	for _, id := range []string{mirjamID, lukasID} {
		if _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: id}); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", id, err)
		}
	}
	// The writes of the office stay refused to her (the interceptor's rule, ActionPeople).
	for _, a := range []authz.Action{authz.ActionPeople, authz.ActionStaffAndLinks} {
		p, _ := session.PrincipalFrom(ctx)
		if authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, a) {
			t.Errorf("a teacher is allowed %s", a)
		}
	}
	// Reading wrote no audit row.
	var audits int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit_log WHERE actor_user_id = $1::uuid`, simonID).Scan(&audits); err != nil || audits != 0 {
		t.Fatalf("audit rows of a read: %d, %v", audits, err)
	}
}
