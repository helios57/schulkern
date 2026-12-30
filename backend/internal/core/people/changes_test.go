package people_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The changes of slice 1A.2: corrections, guardian rights and links, account locks.

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (s *site) nora() string {
	return s.id(`SELECT student_id::text FROM students WHERE external_id = 'S-1042'`)
}

// student returns a student's ID by first and last name.
func (s *site) student(first, last string) string {
	return s.id(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

// guardian returns a guardian's ID and account by the account's address.
func (s *site) guardian(email string) (string, string) {
	s.t.Helper()
	var gid, uid string
	if err := s.pool.QueryRow(context.Background(), `
		SELECT g.guardian_id::text, u.user_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = $1`, email).Scan(&gid, &uid); err != nil {
		s.t.Fatal(err)
	}
	return gid, uid
}

func (s *site) person(id string) *corev1.Person {
	s.t.Helper()
	got, err := s.svc.GetPerson(s.as("UP-09"), &corev1.GetPersonRequest{Id: id})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.GetPerson()
}

// norahUpdate is Nora's master data as the form sends it, with the first name given.
func norahUpdate(n int, first string) *corev1.UpdateStudentRequest {
	return &corev1.UpdateStudentRequest{IdempotencyKey: key(n), FirstName: first, LastName: "Keller",
		BirthDate: &commonv1.LocalDate{Year: 2012, Month: 3, Day: 14}, Email: "nora.keller@example.ch", Locale: "de-CH"}
}

// UJ-17.E1 (Go): an empty name, a value that is none and an unknown child save nothing.
func TestUpdateStudent_refusals(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	nora := s.nora()
	audits := s.count(`SELECT count(*) FROM admin_audit_log`)
	cases := map[string]struct {
		edit func(*corev1.UpdateStudentRequest)
		want codes.Code
		msg  string
	}{
		"no last name":   {func(r *corev1.UpdateStudentRequest) { r.LastName = " " }, codes.InvalidArgument, "last_name"},
		"no first name":  {func(r *corev1.UpdateStudentRequest) { r.FirstName = "" }, codes.InvalidArgument, "first_name"},
		"a bad locale":   {func(r *corev1.UpdateStudentRequest) { r.Locale = "xx" }, codes.InvalidArgument, "locale"},
		"a bad email":    {func(r *corev1.UpdateStudentRequest) { r.Email = "nora@" }, codes.InvalidArgument, "email"},
		"a bad date":     {func(r *corev1.UpdateStudentRequest) { r.BirthDate = &commonv1.LocalDate{Year: 2012, Month: 2, Day: 30} }, codes.InvalidArgument, "birth_date"},
		"an unknown ID":  {func(r *corev1.UpdateStudentRequest) { r.Id = key(99) }, codes.NotFound, ""},
		"no ID":          {func(r *corev1.UpdateStudentRequest) { r.Id = "x" }, codes.NotFound, ""},
		"no idempotency": {func(r *corev1.UpdateStudentRequest) { r.IdempotencyKey = "" }, codes.InvalidArgument, "idempotency_key"},
	}
	n := 10
	for name, c := range cases {
		req := norahUpdate(n, "Nora")
		req.Id = nora
		n++
		c.edit(req)
		_, err := s.svc.UpdateStudent(ctx, req)
		if code(err) != c.want || (c.msg != "" && status.Convert(err).Message() != c.msg) {
			t.Errorf("%s: %v, want %v %q", name, err, c.want, c.msg)
		}
	}
	if s.count(`SELECT count(*) FROM admin_audit_log`) != audits || s.person(nora).GetFirstName() != "Norah" {
		t.Fatal("a refused change saved something")
	}
	// Other roles may not change people.
	req := norahUpdate(40, "Nora")
	req.Id = nora
	if _, err := s.svc.UpdateStudent(context.Background(), req); code(err) != codes.Unauthenticated {
		t.Fatalf("without a session: %v", err)
	}
}

// UJ-17.S5 (Go): the secretary changes a child from the import like any other; every changed field is one row of the trail, nobody is told personally, the
// office's pages and the start page of the guardian follow live; an unchanged form changes nothing.
func TestUpdateStudent_paths(t *testing.T) {
	s := newSite(t)
	secretary := s.as("UP-12")
	nora := s.nora()
	same := norahUpdate(1, "Norah")
	same.Id = nora
	if _, err := s.svc.UpdateStudent(secretary, same); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Fatalf("an unchanged form wrote %d audit rows", n)
	}
	// The open list of the kitchen follows the name, and nothing the kitchen does not show (core/kitchen).
	const kitchenHeard = `SELECT count(*) FROM domain_events WHERE type = 'schulkern.core.v1.KitchenListChanged' AND scopes = '{kitchen,care}' AND length(payload) = 0`
	if n := s.count(kitchenHeard); n != 0 {
		t.Fatalf("an unchanged form told the kitchen %d times", n)
	}
	fix := norahUpdate(2, "Nora")
	fix.Id, fix.Locale = nora, "fr-CH"
	if _, err := s.svc.UpdateStudent(secretary, fix); err != nil {
		t.Fatal(err)
	}
	if n := s.count(kitchenHeard); n != 1 {
		t.Fatalf("a new name told the kitchen %d times", n)
	}
	if p := s.person(nora); p.GetFirstName() != "Nora" || p.GetLocale() != "fr-CH" {
		t.Fatalf("after the change: %v", p)
	}
	if got, want := s.actions(), []string{"PERSON_UPDATED first_name", "PERSON_UPDATED locale"}; !slices.Equal(got, want) {
		t.Fatalf("audit %v, want %v", got, want)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'first_name' AND before_value = 'Norah' AND after_value = 'Nora' AND NOT override`); n != 1 {
		t.Fatalf("%d rows of the new name", n)
	}
	_, mirjam := s.guardian("mirjam@example.ch")
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND $2 = ANY(scopes)`, people.ChildrenEventType, "user:"+mirjam); n != 1 {
		t.Fatalf("%d events to Mirjam's start page", n)
	}

	// Milan, added by hand.
	created, err := s.svc.CreateStudent(s.as("UP-09"), &corev1.CreateStudentRequest{IdempotencyKey: key(5), FirstName: "Milan", LastName: "Kovac",
		Locale: "de-CH", Grade: 11, ClassId: s.class("OS 8/9")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.UpdateStudent(secretary, &corev1.UpdateStudentRequest{IdempotencyKey: key(6), Id: created.GetId(), FirstName: "Milan",
		LastName: "Kovač", Email: "milan.kovac@example.ch", BirthDate: &commonv1.LocalDate{Year: 2011, Month: 5, Day: 2}, Locale: "de-CH"}); err != nil {
		t.Fatal(err)
	}
	p := s.person(created.GetId())
	if p.GetLastName() != "Kovač" || p.GetEmail() != "milan.kovac@example.ch" || p.GetBirthDate().GetYear() != 2011 {
		t.Fatalf("Milan: %v", p)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'PERSON_UPDATED' AND subject_id = $1::uuid AND NOT override`, created.GetId()); n != 3 {
		t.Fatalf("%d audit rows for Milan, want 3", n)
	}
	// The demo's mail domain holds for the student's address too.
	demo := newSiteOn(t, "demo.example.ch")
	bad := norahUpdate(7, "Norah")
	bad.Id = demo.nora()
	if _, err := demo.svc.UpdateStudent(demo.as("UP-09"), bad); code(err) != codes.FailedPrecondition {
		t.Fatalf("an address outside the demo's domain: %v", err)
	}
}

// actions lists the audit trail's actions with their fields, oldest first.
func (s *site) actions() []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT action || ' ' || coalesce(field, '') FROM admin_audit_log ORDER BY at, entry_id`)
	if err != nil {
		s.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// UJ-17.S8 (Go): the school admin changes a guardian's rights; the history, the audit trail and
// the guardian's start page follow; the other guardian is not concerned.
func TestSetGuardianFlags(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	elin := s.student("Elin", "Bucher")
	stefan, stefanUser := s.guardian("stefan.bucher@example.ch")
	_, regulaUser := s.guardian("regula.bucher@example.ch")
	info := &corev1.GuardianFlags{InfoOnly: true}
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(1), StudentId: elin, GuardianId: stefan, Flags: info}); err != nil {
		t.Fatal(err)
	}
	children, err := s.svc.Family().ListMyChildren(s.asUser(stefanUser), &corev1.ListMyChildrenRequest{})
	if err != nil || len(children.GetChildren()) != 1 || !children.GetChildren()[0].GetInfoOnly() || !children.GetChildren()[0].GetSeesTimetable() || children.GetChildren()[0].GetFirstName() != "Elin" ||
		children.GetChildren()[0].GetClassName() != "OS 7/8" || children.GetChildren()[0].GetCoachName() != "Lukas Meier" ||
		children.GetChildren()[0].GetClassTeacherName() != "Petra Lang" {
		t.Fatalf("Stefan's children: %v, %v", children, err)
	}
	if n := s.count(`SELECT count(*) FROM guardian_link_history WHERE guardian_id = $1::uuid AND change = 'FLAGS' AND flags_before = 3 AND flags_after = 32`, stefan); n != 1 {
		t.Fatalf("%d history rows", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'GUARDIAN_FLAGS_CHANGED' AND before_value = 'custody,academic_view' AND after_value = 'info_only'`); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND $2 = ANY(scopes)`, people.ChildrenEventType, "user:"+stefanUser); n != 1 {
		t.Fatalf("%d events to Stefan", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE $1 = ANY(scopes)`, "user:"+regulaUser); n != 0 {
		t.Fatalf("%d events to Regula", n)
	}
	// The same rights again change nothing.
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(2), StudentId: elin, GuardianId: stefan, Flags: info}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM guardian_link_history WHERE change = 'FLAGS'`); n != 1 {
		t.Fatalf("%d history rows after the same rights", n)
	}
	// No link: Stefan is not Nora's guardian.
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(3), StudentId: s.nora(), GuardianId: stefan, Flags: info}); code(err) != codes.NotFound {
		t.Fatalf("without a link: %v", err)
	}
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(4), StudentId: "x", GuardianId: stefan, Flags: info}); code(err) != codes.NotFound {
		t.Fatalf("a bad ID: %v", err)
	}
	// A link for bills and pickup alone does not show the timetable (PROFILES §3).
	if _, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(41), StudentId: elin, GuardianId: stefan, RowVersion: 2,
		Flags: &corev1.GuardianFlags{Billing: true, Pickup: true}}); err != nil {
		t.Fatal(err)
	}
	if children, err = s.svc.Family().ListMyChildren(s.asUser(stefanUser), &corev1.ListMyChildrenRequest{}); err != nil || len(children.GetChildren()) != 1 ||
		children.GetChildren()[0].GetSeesTimetable() {
		t.Fatalf("a link for bills: %v, %v", children, err)
	}
	// Only the school admin.
	if _, err := s.svc.SetGuardianFlags(s.as("UP-12"), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(5), StudentId: elin, GuardianId: stefan}); code(err) != codes.PermissionDenied {
		t.Fatalf("the secretary: %v", err)
	}
}

// asUser is the context of a call by a guardian of the roster.
func (s *site) asUser(userID string) context.Context {
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s-" + userID, Roles: authz.RoleGuardian})
}

// UJ-17.S49 (Go): a link made by mistake is removed; an older link keeps its row, closed.
func TestLinkAndUnlinkGuardian(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	elin := s.student("Elin", "Bucher")
	_, mirjamUser := s.guardian("mirjam@example.ch")
	linked, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(1), StudentId: elin, FirstName: "Mirjam", LastName: "Keller",
		Email: "Mirjam@Example.ch", Flags: &corev1.GuardianFlags{Custody: true, AcademicView: true}})
	if err != nil {
		t.Fatal(err)
	}
	mine := func() []string {
		got, err := s.svc.Family().ListMyChildren(s.asUser(mirjamUser), &corev1.ListMyChildrenRequest{})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range got.GetChildren() {
			out = append(out, c.GetFirstName())
		}
		return out
	}
	if got := mine(); !slices.Equal(got, []string{"Elin", "Leo", "Norah"}) {
		t.Fatalf("Mirjam's children after the link: %v", got)
	}
	if _, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(2), StudentId: elin, Email: "mirjam@example.ch"}); code(err) != codes.AlreadyExists {
		t.Fatalf("linked twice: %v", err)
	}
	if _, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(3), StudentId: key(77), Email: "mirjam@example.ch"}); code(err) != codes.NotFound {
		t.Fatalf("an unknown student: %v", err)
	}
	if _, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(4), StudentId: elin, Email: "nobody@example.ch"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a new guardian without a name: %v", err)
	}
	// A new person is created and linked with the rights chosen.
	jana, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(5), StudentId: elin, FirstName: "Jana", LastName: "Kovac",
		Email: "jana.kovac@example.ch", Flags: &corev1.GuardianFlags{Pickup: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(6), StudentId: elin, GuardianId: linked.GetGuardianId()}); err != nil {
		t.Fatal(err)
	}
	if got := mine(); !slices.Equal(got, []string{"Leo", "Norah"}) {
		t.Fatalf("Mirjam's children after the unlink: %v", got)
	}
	// Linked today and removed today: the row goes, the history stays.
	if n := s.count(`SELECT count(*) FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, elin, linked.GetGuardianId()); n != 0 {
		t.Fatalf("%d link rows left", n)
	}
	if n := s.count(`SELECT count(*) FROM guardian_link_history WHERE guardian_id = $1::uuid AND student_id = $2::uuid`, linked.GetGuardianId(), elin); n != 2 {
		t.Fatalf("%d history rows", n)
	}
	// A day later, Jana's link is older: it keeps its row, closed today; she no longer has Elin.
	s.clock.Advance(24 * time.Hour)
	if _, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(7), StudentId: elin, GuardianId: jana.GetGuardianId()}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM student_guardians WHERE guardian_id = $1::uuid AND valid_period = daterange('2027-01-11', '2027-01-12')`,
		jana.GetGuardianId()); n != 1 {
		t.Fatalf("Jana's closed link: %d rows", n)
	}
	regula, _ := s.guardian("regula.bucher@example.ch")
	if _, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(8), StudentId: elin, GuardianId: linked.GetGuardianId()}); code(err) != codes.NotFound {
		t.Fatalf("unlinked twice: %v", err)
	}
	if _, err := s.svc.UnlinkGuardian(s.as("UP-12"), &corev1.UnlinkGuardianRequest{IdempotencyKey: key(9), StudentId: elin, GuardianId: regula}); code(err) != codes.PermissionDenied {
		t.Fatalf("the secretary: %v", err)
	}
	if _, err := s.svc.LinkGuardian(s.as("UP-12"), &corev1.LinkGuardianRequest{IdempotencyKey: key(10), StudentId: elin}); code(err) != codes.PermissionDenied {
		t.Fatalf("the secretary links: %v", err)
	}
	want := []string{"GUARDIAN_LINKED flags", "PERSON_CREATED ", "GUARDIAN_LINKED flags", "GUARDIAN_UNLINKED flags", "GUARDIAN_UNLINKED flags"}
	if got := s.actions(); !slices.Equal(got, want) {
		t.Fatalf("audit %v, want %v", got, want)
	}
}

// UJ-17.S10 (Go): a lock ends the sessions, a locked account gets no sign-in link, unlocking gives
// back the state it had, and the person gets the neutral emails.
func TestLockAndUnlock(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	var ended []string
	s.svc.Attach(box, runner, func(ids []string) { ended = append(ended, ids...) })
	sessions := auth.New(auth.Options{Pool: s.pool, Clock: clk, Log: quietLog(), Mailer: box, BaseURL: "https://schule.example.ch"})
	sessions.Register(runner)
	run := func() {
		t.Helper()
		if _, err := runner.RunDue(bg); err != nil {
			t.Fatal(err)
		}
	}
	robin := s.student("Robin", "Portmann")
	const email = "robin.portmann@example.ch"
	// Robin is signed in.
	if err := sessions.RequestLink(bg, email); err != nil {
		t.Fatal(err)
	}
	run()
	link := box.To(t, email)
	if len(link) != 1 {
		t.Fatalf("%d sign-in mails", len(link))
	}
	token := link[0].Text[strings.Index(link[0].Text, "#")+1:]
	token = token[:43]
	if _, _, err := sessions.ConfirmLink(bg, token); err != nil {
		t.Fatal(err)
	}

	if _, err := s.svc.LockAccount(ctx, &corev1.LockAccountRequest{IdempotencyKey: key(1), Id: robin}); err != nil {
		t.Fatal(err)
	}
	if len(ended) != 1 || s.count(`SELECT count(*) FROM auth_sessions s JOIN users u USING (user_id) WHERE u.email = $1`, email) != 0 {
		t.Fatalf("sessions ended %v", ended)
	}
	if p := s.person(robin); p.GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_LOCKED || !p.GetAccount().GetHasAccount() ||
		p.GetFirstName() != "Robin" || p.GetClassName() != "OS 8/9" {
		t.Fatalf("Robin locked: %v", p)
	}
	run()
	mails := box.To(t, email)
	if len(mails) != 2 || mails[0].Subject != "Konto gesperrt" || !strings.Contains(mails[0].Text, "Hallo Robin") ||
		!strings.Contains(mails[0].Text, "Sekretariat von Spiel-Schule") || strings.Contains(mails[0].Text, "Karin") {
		t.Fatalf("lock mail: %v", mails)
	}
	// Locked: the sign-in form answers as always, but no link is sent. Locking again does nothing.
	if err := sessions.RequestLink(bg, email); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.LockAccount(ctx, &corev1.LockAccountRequest{IdempotencyKey: key(2), Id: robin}); err != nil {
		t.Fatal(err)
	}
	run()
	if n := len(box.To(t, email)); n != 2 {
		t.Fatalf("%d mails while locked, want 2", n)
	}

	if _, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(3), Id: robin}); err != nil {
		t.Fatal(err)
	}
	run()
	mails = box.To(t, email)
	if len(mails) != 3 || mails[0].Subject != "Konto entsperrt" || s.person(robin).GetAccount().GetStatus() != corev1.PersonStatus_PERSON_STATUS_ACTIVE {
		t.Fatalf("unlock: %v", mails)
	}
	if _, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(4), Id: robin}); err != nil {
		t.Fatal(err)
	}
	want := []string{"ACCOUNT_LOCKED status", "ACCOUNT_UNLOCKED status"}
	if got := s.actions(); !slices.Equal(got, want) {
		t.Fatalf("audit %v, want %v", got, want)
	}

	// An invited guardian stays invited after an unlock; staff and guardians are locked by their IDs.
	_, carlaUser := s.guardian("carla.bianchi@example.ch")
	carla := s.id(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, carlaUser)
	for i, call := range []func() error{
		func() error {
			_, err := s.svc.LockAccount(ctx, &corev1.LockAccountRequest{IdempotencyKey: key(5), Id: carla})
			return err
		},
		func() error {
			_, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(6), Id: carla})
			return err
		},
	} {
		if err := call(); err != nil {
			t.Fatalf("Carla %d: %v", i, err)
		}
	}
	if st := s.person(carla).GetAccount().GetStatus(); st != corev1.PersonStatus_PERSON_STATUS_INVITED {
		t.Fatalf("Carla after the unlock: %v", st)
	}
	lukas := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	if _, err := s.svc.LockAccount(ctx, &corev1.LockAccountRequest{IdempotencyKey: key(7), Id: lukas}); err != nil {
		t.Fatal(err)
	}
	if st := s.person(lukas).GetAccount().GetStatus(); st != corev1.PersonStatus_PERSON_STATUS_LOCKED {
		t.Fatalf("Lukas: %v", st)
	}

	// Refusals: the own account, a person without an account, an unknown ID, the secretary.
	karin := s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`)
	leo := s.student("Leo", "Keller")
	n := 60
	for name, c := range map[string]struct {
		ctx  context.Context
		id   string
		want codes.Code
		msg  string
	}{
		"own":        {ctx, karin, codes.FailedPrecondition, "self"},
		"no account": {ctx, leo, codes.FailedPrecondition, "no_account"},
		"unknown":    {ctx, key(55), codes.NotFound, ""},
		"bad ID":     {ctx, "x", codes.NotFound, ""},
		"secretary":  {s.as("UP-12"), robin, codes.PermissionDenied, ""},
	} {
		n += 2
		_, err := s.svc.LockAccount(c.ctx, &corev1.LockAccountRequest{IdempotencyKey: key(n), Id: c.id})
		if code(err) != c.want || (c.msg != "" && status.Convert(err).Message() != c.msg) {
			t.Errorf("lock %s: %v", name, err)
		}
		_, err = s.svc.UnlockAccount(c.ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(n + 1), Id: c.id})
		if name != "own" && code(err) != c.want {
			t.Errorf("unlock %s: %v", name, err)
		}
	}
}

// A notice job that cannot be read ends without a mail; one for a deleted account too.
func TestAccountNotice_unreadableAndGone(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	clk := clocktest.NewFakeClock(testfx.FixtureStart())
	box := testfx.NewMailbox(t, clk)
	runner := jobs.NewRunner(s.pool, clk, quietLog())
	s.svc.Attach(box, runner, nil)
	for i, payload := range [][]byte{{0xff}, {0x0a, 0x03, 'a', 'b', 'c'}, {0x10, 0x01}, {0x0a, 0x05, 'a'}, {0x10}, {0x1a, 0x00}} {
		if err := jobs.Enqueue(bg, s.pool, clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: people.JobAccountNotice, Payload: payload,
			IdempotencyKey: key(i)}); err != nil {
			t.Fatal(err)
		}
	}
	// A valid job for an account that is gone by the time it runs.
	gone := key(40)
	valid := append([]byte{0x0a, byte(len(gone))}, gone...)
	valid = append(valid, 0x10, 0x01, 0x1a, 0x00)
	if err := jobs.Enqueue(bg, s.pool, clk.Now(), jobs.New{Feature: jobs.FeatureCore, Kind: people.JobAccountNotice, Payload: valid}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunDue(bg); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs WHERE kind = $1 AND status <> 'DONE'`, people.JobAccountNotice); n != 0 {
		t.Fatalf("%d notice jobs not done", n)
	}
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// A change whose transaction fails reports the error and changes nothing (every step of the
// changes runs in the caller's transaction; a broken one stops at its first statement).
func TestChanges_brokenTransaction(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	nora, elin := s.nora(), s.student("Elin", "Bucher")
	stefan, stefanUser := s.guardian("stefan.bucher@example.ch")
	actor := people.Actor{UserID: stefanUser}
	now, day := s.clock.Now(), time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)
	broken := func() pgx.Tx {
		tx, err := s.pool.Begin(bg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(bg, `SELECT 1/0`); err == nil {
			t.Fatal("the division did not fail")
		}
		return tx
	}
	calls := map[string]func(tx pgx.Tx) error{
		"UpdateStudent": func(tx pgx.Tx) error {
			_, err := people.UpdateStudent(bg, tx, now, actor, nora, people.StudentChange{FirstName: "Nora", LastName: "Keller", Locale: "de-CH"})
			return err
		},
		"SetStudentField": func(tx pgx.Tx) error { return people.SetStudentField(bg, tx, nora, "first_name", "Norah") },
		"SetFlags": func(tx pgx.Tx) error {
			_, err := people.SetRights(bg, tx, now, day, actor, elin, stefan, people.Rights{Flags: people.Flags{InfoOnly: true}})
			return err
		},
		"Lock": func(tx pgx.Tx) error {
			_, _, err := people.Lock(bg, tx, now, actor, elin)
			return err
		},
		"Unlock": func(tx pgx.Tx) error {
			_, err := people.Unlock(bg, tx, now, actor, elin)
			return err
		},
		"MyChildren": func(tx pgx.Tx) error {
			_, err := people.MyChildren(bg, tx, day, stefanUser)
			return err
		},
	}
	for name, call := range calls {
		tx := broken()
		if err := call(tx); err == nil || errors.Is(err, people.ErrNotFound) {
			t.Errorf("%s in a broken transaction: %v", name, err)
		}
		// Its connection goes back to the pool, which closes below.
		_ = tx.Rollback(bg)
	}
	// Without its database the new RPCs answer INTERNAL too.
	ctx := s.as("UP-09")
	s.pool.Close()
	rpcs := map[string]func() error{
		"ListMyChildren": func() error {
			_, err := s.svc.Family().ListMyChildren(s.asUser(stefanUser), &corev1.ListMyChildrenRequest{})
			return err
		},
		"UpdateStudent": func() error {
			req := norahUpdate(1, "Nora")
			req.Id = nora
			_, err := s.svc.UpdateStudent(ctx, req)
			return err
		},
		"LinkGuardian": func() error {
			_, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(3), StudentId: elin, Email: "x@example.ch"})
			return err
		},
		"SetGuardianFlags": func() error {
			_, err := s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(4), StudentId: elin, GuardianId: stefan})
			return err
		},
		"UnlinkGuardian": func() error {
			_, err := s.svc.UnlinkGuardian(ctx, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(5), StudentId: elin, GuardianId: stefan})
			return err
		},
		"LockAccount": func() error {
			_, err := s.svc.LockAccount(ctx, &corev1.LockAccountRequest{IdempotencyKey: key(6), Id: elin})
			return err
		},
		"UnlockAccount": func() error {
			_, err := s.svc.UnlockAccount(ctx, &corev1.UnlockAccountRequest{IdempotencyKey: key(7), Id: elin})
			return err
		},
	}
	for name, call := range rpcs {
		if err := call(); code(err) != codes.Internal || status.Convert(err).Message() != "internal" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Without a session every RPC of the slice answers UNAUTHENTICATED.
func TestChanges_withoutASession(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	calls := map[string]func() error{
		"LinkGuardian":     func() error { _, err := s.svc.LinkGuardian(bg, &corev1.LinkGuardianRequest{}); return err },
		"SetGuardianFlags": func() error { _, err := s.svc.SetGuardianFlags(bg, &corev1.SetGuardianFlagsRequest{}); return err },
		"UnlinkGuardian":   func() error { _, err := s.svc.UnlinkGuardian(bg, &corev1.UnlinkGuardianRequest{}); return err },
		"LockAccount":      func() error { _, err := s.svc.LockAccount(bg, &corev1.LockAccountRequest{}); return err },
		"UnlockAccount":    func() error { _, err := s.svc.UnlockAccount(bg, &corev1.UnlockAccountRequest{}); return err },
		"ListMyChildren":   func() error { _, err := s.svc.Family().ListMyChildren(bg, &corev1.ListMyChildrenRequest{}); return err },
	}
	for name, call := range calls {
		if err := call(); code(err) != codes.Unauthenticated {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The secretary may not lock or unlock either (the service checks the rule too).
	if _, err := s.svc.UnlockAccount(s.as("UP-12"), &corev1.UnlockAccountRequest{IdempotencyKey: key(1)}); code(err) != codes.PermissionDenied {
		t.Fatalf("the secretary unlocks: %v", err)
	}
}

// The contact address is the student's own: a student without one shows none (her sign-in
// address is its own field), and saving another field leaves it empty.
func TestUpdateStudent_keepsTheContactAddressApart(t *testing.T) {
	s := newSite(t)
	robin := s.student("Robin", "Portmann")
	if _, err := s.pool.Exec(context.Background(), `UPDATE students SET email = NULL WHERE student_id = $1::uuid`, robin); err != nil {
		t.Fatal(err)
	}
	p := s.person(robin)
	if p.GetEmail() != "" || p.GetSignInEmail() != "robin.portmann@example.ch" {
		t.Fatalf("Robin's addresses: %q, %q", p.GetEmail(), p.GetSignInEmail())
	}
	// The form sends what it shows: no contact address, and another language.
	if _, err := s.svc.UpdateStudent(s.as("UP-09"), &corev1.UpdateStudentRequest{IdempotencyKey: key(1), Id: robin, FirstName: p.GetFirstName(),
		LastName: p.GetLastName(), BirthDate: p.GetBirthDate(), Email: p.GetEmail(), Locale: "fr-CH"}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND email IS NULL AND preferred_locale = 'fr-CH'`, robin); n != 1 {
		t.Fatal("saving the language changed the contact address")
	}
	if n := s.count(`SELECT count(*) FROM users WHERE email = 'robin.portmann@example.ch'`); n != 1 {
		t.Fatal("the sign-in address changed")
	}
}

// Linking a guardian by hand locks the student's row before the guardian's account (the lock order of the
// auth tables): the roster commit and an invitation wave take students first, and the link's own foreign
// key takes the student's row anyway. While the student's row is held, the link waits at it and has
// locked no account yet (the holder's NOWAIT probe of the guardian's account succeeds).
func TestLinkGuardian_locksTheStudentBeforeTheAccount(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	ctx := s.as("UP-09")
	elin := s.student("Elin", "Bucher")
	_, mirjamUser := s.guardian("mirjam@example.ch")
	tx, err := s.pool.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(bg, `SELECT 1 FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, elin); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.svc.LinkGuardian(ctx, &corev1.LinkGuardianRequest{IdempotencyKey: key(41), StudentId: elin, FirstName: "Mirjam", LastName: "Keller",
			Email: "mirjam@example.ch", Flags: &corev1.GuardianFlags{Custody: true}})
		done <- err
	}()
	testfx.Eventually(t, "the link waits for the student's row", func() bool {
		return s.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0
	})
	if _, err := tx.Exec(bg, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR UPDATE NOWAIT`, mirjamUser); err != nil {
		t.Fatalf("the link already held the guardian's account: %v", err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the link: %v", err)
	}
}

// UJ-19.S52 (Go side): a trial child who is enrolled takes her letters along, and her parents the address of the trial; with one who is gone nothing is written.
func TestCreateStudent_fromATrial(t *testing.T) {
	s := newSite(t)
	const trial, letter = "00000000-0000-7000-8000-0000000000a1", "00000000-0000-7000-8000-0000000000a2"
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO trial_children (trial_child_id, first_name, last_name, first_day, last_day, street, building_number, postal_code, town, country_code, entered_at)
		VALUES ($1::uuid, 'Lina', 'Baumann', '2027-03-03', '2027-03-05', 'Ahornweg', '7', '9999', 'Spielwil', 'CH', '2027-01-11')`, trial); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(context.Background(), `INSERT INTO letters (letter_id, trial_child_id, name, title, addressed_to, dated_on, pdf_sealed, written_at)
		VALUES ($1::uuid, $2::uuid, 'Brief', 'Brief', 'Eva Baumann', '2027-01-11', decode(repeat('01', 40), 'hex'), '2027-01-11')`, letter, trial); err != nil {
		t.Fatal(err)
	}
	add := func(n int, first *commonv1.LocalDate) (*corev1.CreateStudentResponse, error) {
		id := trial
		return s.svc.CreateStudent(s.as("UP-09"), &corev1.CreateStudentRequest{IdempotencyKey: key(n), FirstName: "Lina", LastName: "Baumann", Locale: "de-CH", Grade: 11, ClassId: s.class("OS 8/9"), TrialChildId: &id, EnteredOn: first,
			Guardians: []*corev1.NewGuardian{{FirstName: "Eva", LastName: "Baumann", Email: "eva.baumann@example.ch", TrialAddress: true}, {FirstName: "Jan", LastName: "Baumann", Email: "jan.baumann@example.ch"}}})
	}
	for n, first := range []*commonv1.LocalDate{nil, {Year: 1949, Month: 8, Day: 1}, {Year: 2027, Month: 2, Day: 30}, {Year: 2027, Month: 9, Day: 1}} {
		if _, err := add(10+n, first); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "entered_on" {
			t.Errorf("the first day %v: %v", first, err)
		}
	}
	march := &commonv1.LocalDate{Year: 2027, Month: 3, Day: 8}
	lina, err := add(1, march)
	if err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM letters WHERE student_id = $1::uuid AND trial_child_id IS NULL`, lina.GetId()); n != 1 {
		t.Errorf("%d letters of the student", n)
	}
	if n := s.count(`SELECT count(*) FROM student_guardians JOIN guardians USING (guardian_id) JOIN households USING (household_id) WHERE student_id = $1::uuid AND street = 'Ahornweg' AND town = 'Spielwil'`, lina.GetId()); n != 1 {
		t.Errorf("%d parents with the address of the trial", n)
	}
	if n := s.count(`SELECT count(*) FROM student_guardians JOIN guardians USING (guardian_id) JOIN users USING (user_id) WHERE student_id = $1::uuid AND first_name = 'Jan' AND household_id IS NULL`, lina.GetId()); n != 1 {
		t.Error("the father got an address nobody gave him")
	}
	if n := s.count(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND entered_on = '2027-03-08'`, lina.GetId()); n != 1 {
		t.Error("her first day is not stored")
	}
	// The admin links somebody later and says that the address is his too: one household. A day that comes stays when the form is saved unchanged.
	if _, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(20), StudentId: lina.GetId(), FirstName: "Urs", LastName: "Baumann", Email: "urs.baumann@example.ch",
		Flags: &corev1.GuardianFlags{Custody: true}, TrialAddress: true}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(DISTINCT household_id) * 10 + count(household_id) FROM student_guardians JOIN guardians USING (guardian_id) WHERE student_id = $1::uuid`, lina.GetId()); n != 12 {
		t.Errorf("households and guardians in one: %d", n)
	}
	for who, want := range map[string]string{"UP-09": "Ahornweg", "UP-08": ""} {
		p, err := s.svc.GetPerson(s.as(who), &corev1.GetPersonRequest{Id: lina.GetId()})
		if err != nil || p.GetPerson().GetTrialAddress().GetStreet() != want {
			t.Errorf("%s reads the address of the trial: %v, %v", who, p.GetPerson().GetTrialAddress(), err)
		}
	}
	if _, err := add(2, march); code(err) != codes.NotFound {
		t.Errorf("a second time: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM students WHERE last_name = 'Baumann'`); n != 1 {
		t.Errorf("%d students", n)
	}
}
