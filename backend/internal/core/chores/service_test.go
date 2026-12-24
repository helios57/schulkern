package chores_test

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/chores"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The chore lists of slice 1D.1 against a clone of the fixtures (UJ-19.S1–S3, S20, E1): the class
// teacher keeps, assigns and checks; the family reads its own; the secretary reads; everyone else is
// refused.

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *chores.Service
	woken int
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 9, 21, 10, 0, 0, 0, clock.Zurich))
	s := &site{t: t, pool: pool, clock: clk}
	s.svc = chores.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), func() { s.woken++ })
	return s
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// as is the context of a call by the account with the address.
func (s *site) as(p seed.Person) context.Context {
	s.t.Helper()
	id := s.id(`SELECT user_id::text FROM users WHERE email = $1`, p.Email)
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s", Roles: p.Roles})
}

func (s *site) class(name string) string {
	return s.id(`SELECT class_id::text FROM classes WHERE name = $1`, name)
}

func (s *site) student(first, last string) string {
	return s.id(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func day(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

func message(err error) string { return status.Convert(err).Message() }

func TestChores(t *testing.T) {
	s := newSite(t)
	lukas, karin, andrea, mirjam := s.as(seed.Lukas), s.as(seed.Karin), s.as(seed.Andrea), s.as(seed.Mirjam)
	daniel := s.as(seed.TeacherNamed("Ryser").Person())
	elena := s.as(seed.Elena)
	claudia := s.as(seed.Claudia)
	c34, c56 := s.class("3./4. Klasse"), s.class("5./6. Klasse")
	leo, mael, simon := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Simon", "Eggenberger")

	// The classes each one reads.
	list := func(ctx context.Context) []*corev1.ChoreClass {
		t.Helper()
		out, err := s.svc.ListChoreClasses(ctx, &corev1.ListChoreClassesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return out.Classes
	}
	if got := list(lukas); len(got) != 5 {
		t.Fatalf("Lukas's classes: %v", got)
	} else {
		for _, c := range got {
			if c.Editable != (c.Name == "3./4. Klasse") {
				t.Errorf("Lukas edits %s: %v", c.Name, c.Editable)
			}
		}
	}
	if got := list(andrea); len(got) != 5 || got[0].Editable {
		t.Fatalf("Andrea's classes: %v", got)
	}
	if got := list(karin); len(got) != 5 || !got[0].Editable {
		t.Fatalf("Karin's classes: %v", got)
	}
	if got := list(mirjam); len(got) != 0 {
		t.Fatalf("Mirjam's classes: %v", got)
	}

	// S1: three chores, one with a note.
	add := func(ctx context.Context, class, name, note string) (*corev1.AddChoreResponse, error) {
		return s.svc.AddChore(ctx, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: class, Name: name, Note: note})
	}
	tafel, err := add(lukas, c34, "Tafel putzen", "Freitag nach der letzten Lektion")
	if err != nil {
		t.Fatal(err)
	}
	pflanzen, err := add(lukas, c34, "  Pflanzen giessen ", "")
	if err != nil || pflanzen.Chore.Name != "Pflanzen giessen" {
		t.Fatalf("%v %v", pflanzen, err)
	}
	if _, err := add(lukas, c34, "Znüni-Tisch abräumen", ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ctx         context.Context
		class, name string
		note        string
		want        codes.Code
		msg         string
	}{
		{lukas, c34, "Tafel putzen", "", codes.AlreadyExists, "name"},
		{lukas, c34, "", "", codes.InvalidArgument, "name"},
		{lukas, c34, strings.Repeat("x", 61), "", codes.InvalidArgument, "name"},
		{lukas, c34, "Ok", strings.Repeat("x", 201), codes.InvalidArgument, "note"},
		{daniel, c34, "Fremd", "", codes.PermissionDenied, "class"},
		{andrea, c34, "Sekretariat", "", codes.PermissionDenied, "class"},
		{lukas, "nope", "X", "", codes.InvalidArgument, "class_id"},
		{lukas, uuid.New().String(), "X", "", codes.NotFound, "class"},
	} {
		if _, err := add(c.ctx, c.class, c.name, c.note); code(err) != c.want || message(err) != c.msg {
			t.Errorf("AddChore %q: %v, want %s %s", c.name, err, c.want, c.msg)
		}
	}
	if _, err := s.svc.AddChore(context.Background(), &corev1.AddChoreRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("without a session: %v", err)
	}

	jobs := `SELECT count(*) FROM background_jobs WHERE kind = 'notify.notice_email'`
	jobsBefore := s.count(jobs)
	assign := func(ctx context.Context, chore, student string, first, last *commonv1.LocalDate) (*corev1.AssignChoreResponse, error) {
		return s.svc.AssignChore(ctx, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: chore, StudentId: student, FirstWeek: first, LastWeek: last})
	}
	leoTafel, err := assign(lukas, tafel.Chore.Id, leo, day(2026, 9, 21), day(2026, 9, 28))
	if err != nil {
		t.Fatal(err)
	}
	maelPflanzen, err := assign(lukas, pflanzen.Chore.Id, mael, day(2026, 9, 21), day(2026, 10, 5))
	if err != nil {
		t.Fatal(err)
	}
	if s.woken != 2 {
		t.Fatalf("the job runner was woken %d times", s.woken)
	}
	// Mirjam and Reto and Sandra are told; Lukas made the change and is not; one email per active
	// account (Mirjam, Sandra; Reto is invited).
	notices := `SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'core.chore_assigned' AND u.email = $1`
	for email, want := range map[string]int{seed.Mirjam.Email: 1, parent("Mael", "Wyss", 0): 1, parent("Mael", "Wyss", 1): 1, seed.Lukas.Email: 0} {
		if got := s.count(notices, email); got != want {
			t.Errorf("notices to %s: %d, want %d", email, got, want)
		}
	}
	if got := s.count(jobs) - jobsBefore; got != 3 {
		t.Errorf("notice emails queued: %d, want 3", got)
	}

	// E1: another class's teacher, a student of another class, the school admin.
	if _, err := assign(daniel, tafel.Chore.Id, leo, day(2026, 9, 21), day(2026, 9, 21)); code(err) != codes.PermissionDenied {
		t.Fatalf("Daniel assigns in 3./4.: %v", err)
	}
	if _, err := assign(lukas, tafel.Chore.Id, simon, day(2026, 9, 21), day(2026, 9, 21)); code(err) != codes.FailedPrecondition || message(err) != "not_in_class" {
		t.Fatalf("Lukas assigns Simon: %v", err)
	}
	for _, c := range []struct {
		chore, student string
		first, last    *commonv1.LocalDate
		want           codes.Code
		msg            string
	}{
		{tafel.Chore.Id, leo, day(2026, 9, 22), day(2026, 9, 28), codes.InvalidArgument, "weeks"},
		{tafel.Chore.Id, leo, day(2026, 9, 28), day(2026, 9, 21), codes.InvalidArgument, "weeks"},
		{tafel.Chore.Id, leo, nil, day(2026, 9, 21), codes.InvalidArgument, "weeks"},
		{tafel.Chore.Id, leo, day(2026, 8, 3), day(2026, 8, 10), codes.InvalidArgument, "weeks"},
		{tafel.Chore.Id, "x", day(2026, 9, 21), day(2026, 9, 21), codes.InvalidArgument, "student_id"},
		{"x", leo, day(2026, 9, 21), day(2026, 9, 21), codes.InvalidArgument, "chore_id"},
		{uuid.New().String(), leo, day(2026, 9, 21), day(2026, 9, 21), codes.NotFound, "chore"},
	} {
		if _, err := assign(lukas, c.chore, c.student, c.first, c.last); code(err) != c.want || message(err) != c.msg {
			t.Errorf("AssignChore %v–%v: %v, want %s %s", c.first, c.last, err, c.want, c.msg)
		}
	}
	dienst, err := add(karin, c56, "Tafel putzen", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := assign(karin, dienst.Chore.Id, simon, day(2026, 9, 21), day(2026, 9, 21)); err != nil {
		t.Fatal(err)
	}
	ryser := seed.TeacherNamed("Ryser").Person().Email
	for email, want := range map[string]int{parent("Simon", "Eggenberger", 0): 1, parent("Simon", "Eggenberger", 1): 1, ryser: 1, seed.Karin.Email: 0} {
		if got := s.count(notices, email); got != want {
			t.Errorf("notices of Karin's assignment to %s: %d, want %d", email, got, want)
		}
	}

	// S2: the weekly check, a week later.
	s.clock.Set(time.Date(2026, 9, 28, 9, 0, 0, 0, clock.Zurich))
	check := func(ctx context.Context, assignment string, week *commonv1.LocalDate, done bool) error {
		_, err := s.svc.SetChoreCheck(ctx, &corev1.SetChoreCheckRequest{IdempotencyKey: key(), AssignmentId: assignment, WeekStart: week, Done: done})
		return err
	}
	if err := check(lukas, leoTafel.AssignmentId, day(2026, 9, 21), true); err != nil {
		t.Fatal(err)
	}
	if err := check(lukas, maelPflanzen.AssignmentId, day(2026, 9, 21), true); err != nil {
		t.Fatal(err)
	}
	if err := check(lukas, maelPflanzen.AssignmentId, day(2026, 9, 21), false); err != nil { // changed to nicht erledigt
		t.Fatal(err)
	}
	for _, c := range []struct {
		ctx        context.Context
		assignment string
		week       *commonv1.LocalDate
		want       codes.Code
		msg        string
	}{
		{lukas, maelPflanzen.AssignmentId, day(2026, 10, 5), codes.FailedPrecondition, "week_not_started"},
		{lukas, leoTafel.AssignmentId, day(2026, 9, 14), codes.FailedPrecondition, "outside_assignment"},
		{lukas, leoTafel.AssignmentId, day(2026, 9, 22), codes.InvalidArgument, "week_start"},
		{lukas, "x", day(2026, 9, 21), codes.InvalidArgument, "assignment_id"},
		{lukas, uuid.New().String(), day(2026, 9, 21), codes.NotFound, "assignment"},
		{daniel, leoTafel.AssignmentId, day(2026, 9, 21), codes.PermissionDenied, "class"},
	} {
		if err := check(c.ctx, c.assignment, c.week, true); code(err) != c.want || message(err) != c.msg {
			t.Errorf("SetChoreCheck %v: %v, want %s %s", c.week, err, c.want, c.msg)
		}
	}
	if got := s.count(`SELECT count(*) FROM chore_checks`); got != 2 {
		t.Fatalf("%d checks stored, want 2", got)
	}
	if got := s.count(`SELECT count(*) FROM notifications WHERE kind <> 'core.chore_assigned'`); got != 0 {
		t.Fatalf("a check wrote %d notices", got)
	}
	if got := s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, chores.EventType); got == 0 {
		t.Fatal("no live event")
	}

	// The class view: the chores with the note, the students with their checks and counts.
	view := func(ctx context.Context) (*corev1.GetClassChoresResponse, error) {
		return s.svc.GetClassChores(ctx, &corev1.GetClassChoresRequest{ClassId: c34})
	}
	v, err := view(lukas)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Editable || len(v.Chores) != 3 || len(v.Students) != 9 || v.ClassName != "3./4. Klasse" {
		t.Fatalf("the class view: %v", v)
	}
	notes := map[string]string{}
	for _, c := range v.Chores {
		notes[c.Name] = c.Note
	}
	if notes["Tafel putzen"] != "Freitag nach der letzten Lektion" || notes["Pflanzen giessen"] != "" || notes["Znüni-Tisch abräumen"] != "" {
		t.Fatalf("the notes: %v", notes)
	}
	byName := map[string]*corev1.ChoreStudent{}
	for _, st := range v.Students {
		byName[st.FirstName] = st
	}
	if l := byName["Leo"]; len(l.Assignments) != 1 || l.NotDone != 0 || len(l.Assignments[0].Checks) != 1 || !l.Assignments[0].Checks[0].Done {
		t.Fatalf("Leo: %v", l)
	}
	if m := byName["Mael"]; len(m.Assignments) != 1 || m.NotDone != 1 || m.Assignments[0].ChoreName != "Pflanzen giessen" {
		t.Fatalf("Mael: %v", m)
	}
	if v, err := view(andrea); err != nil || v.Editable || len(v.Students) != 9 {
		t.Fatalf("Andrea's view: %v %v", v, err)
	}
	// ADR-27: every teacher reads every class, read-only; a stranger of the family does not.
	if v, err := view(daniel); err != nil || v.Editable || len(v.Students) != 9 {
		t.Fatalf("Daniel reads the other class: %v %v", v, err)
	}
	// Owner, 2026-12-18: a care person reads every class too (read-only); a stranger of the family does not.
	if v, err := view(claudia); err != nil || v.Editable || len(v.Students) != 9 {
		t.Fatalf("Claudia (care) reads the class: %v %v", v, err)
	}
	if list, err := s.svc.ListChoreClasses(claudia, &corev1.ListChoreClassesRequest{}); err != nil || len(list.Classes) < 2 || list.Classes[0].Editable {
		t.Fatalf("Claudia's classes: %v %v", list, err)
	}
	for _, ctx := range []context.Context{mirjam, elena} {
		if _, err := view(ctx); code(err) != codes.PermissionDenied {
			t.Errorf("a stranger's view: %v", err)
		}
	}

	// S3: the family view and the PDF.
	fam, err := s.svc.ListFamilyChores(mirjam, &corev1.ListFamilyChoresRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var leoView *corev1.ChoreStudent
	for _, st := range fam.Students {
		if st.StudentId == mael {
			t.Fatal("Mirjam sees Mael")
		}
		if st.StudentId == leo {
			leoView = st
		}
	}
	if leoView == nil || len(leoView.Assignments) != 1 || leoView.Assignments[0].Note != "Freitag nach der letzten Lektion" {
		t.Fatalf("Mirjam's view: %v", fam)
	}
	if fam, err := s.svc.ListFamilyChores(lukas, &corev1.ListFamilyChoresRequest{}); err != nil || len(fam.Students) != 0 {
		t.Fatalf("Lukas's family view: %v %v", fam, err)
	}
	export := func(ctx context.Context, first, last *commonv1.LocalDate) (*corev1.ExportChoreGridResponse, error) {
		return s.svc.ExportChoreGrid(ctx, &corev1.ExportChoreGridRequest{ClassId: c34, FirstWeek: first, LastWeek: last})
	}
	pdf, err := export(lukas, day(2026, 9, 21), day(2026, 10, 5))
	if err != nil {
		t.Fatal(err)
	}
	if pdf.FileName != "chores-2026-w39-41.pdf" || !strings.HasPrefix(string(pdf.Pdf), "%PDF-1.4") ||
		strings.Count(string(pdf.Pdf), "/Type /Page ") != 1 {
		t.Fatalf("the grid: %s, %d bytes", pdf.FileName, len(pdf.Pdf))
	}
	for _, want := range []string{"(Keller Leo)", "(Tafel putzen)", "(erledigt)", "(Pflanzen giessen)", "(nicht erledigt)", "(offen)", "(Woche 41)"} {
		if !strings.Contains(string(pdftest.Plain(pdf.Pdf)), want) {
			t.Errorf("the grid lacks %s", want)
		}
	}
	if _, err := export(andrea, day(2026, 9, 21), day(2026, 9, 21)); err != nil {
		t.Fatalf("Andrea prints: %v", err)
	}
	for _, c := range []struct {
		ctx         context.Context
		first, last *commonv1.LocalDate
		want        codes.Code
	}{
		{lukas, day(2026, 9, 21), day(2026, 11, 2), codes.InvalidArgument},
		{lukas, day(2026, 9, 21), day(2026, 9, 14), codes.InvalidArgument},
		{lukas, day(2026, 9, 21), day(2026, 9, 23), codes.InvalidArgument},
		{mirjam, day(2026, 9, 21), day(2026, 9, 21), codes.PermissionDenied},
		{daniel, day(2026, 9, 21), day(2026, 9, 21), codes.OK},
	} {
		if _, err := export(c.ctx, c.first, c.last); code(err) != c.want {
			t.Errorf("ExportChoreGrid %v–%v: %v, want %s", c.first, c.last, err, c.want)
		}
	}

	// S20: a chore with a check is archived and stays in the past weeks; one without is deleted.
	remove := func(ctx context.Context, chore string) (*corev1.RemoveChoreResponse, error) {
		return s.svc.RemoveChore(ctx, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: chore})
	}
	if out, err := remove(lukas, pflanzen.Chore.Id); err != nil || !out.Archived {
		t.Fatalf("removing Pflanzen giessen: %v %v", out, err)
	}
	if out, err := remove(lukas, pflanzen.Chore.Id); err != nil || !out.Archived {
		t.Fatalf("removing it again: %v %v", out, err)
	}
	if out, err := remove(lukas, dienst.Chore.Id); code(err) != codes.PermissionDenied {
		t.Fatalf("Lukas removes in 5./6.: %v %v", out, err)
	}
	if out, err := remove(karin, dienst.Chore.Id); err != nil || out.Archived {
		t.Fatalf("removing an unchecked chore: %v %v", out, err)
	}
	if s.count(`SELECT count(*) FROM chores WHERE chore_id = $1::uuid`, dienst.Chore.Id) != 0 {
		t.Fatal("the unchecked chore was kept")
	}
	if _, err := assign(lukas, pflanzen.Chore.Id, mael, day(2026, 10, 26), day(2026, 10, 26)); code(err) != codes.FailedPrecondition || message(err) != "archived" {
		t.Fatalf("assigning an archived chore: %v", err)
	}
	v, err = view(lukas)
	if err != nil || len(v.Chores) != 2 {
		t.Fatalf("the active list after the removal: %v %v", v, err)
	}
	for _, st := range v.Students {
		if st.FirstName == "Mael" && (len(st.Assignments) != 1 || !st.Assignments[0].ChoreArchived) {
			t.Fatalf("Mael's past weeks: %v", st)
		}
	}
	if pdf, err := export(lukas, day(2026, 9, 21), day(2026, 10, 5)); err != nil || !strings.Contains(string(pdftest.Plain(pdf.Pdf)), "(Pflanzen giessen)") {
		t.Fatalf("the PDF of the period after the archiving: %v", err)
	}
	if got := s.count(`SELECT count(*) FROM notifications WHERE kind <> 'core.chore_assigned'`); got != 0 {
		t.Fatal("the removal told someone")
	}
}

// A repeated command gets the first answer; a key of another command is refused.
func TestChores_idempotency(t *testing.T) {
	s := newSite(t)
	lukas := s.as(seed.Lukas)
	req := &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: s.class("3./4. Klasse"), Name: "Tafel putzen"}
	first, err := s.svc.AddChore(lukas, req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.svc.AddChore(lukas, req)
	if err != nil || again.Chore.Id != first.Chore.Id {
		t.Fatalf("the repeat: %v %v", again, err)
	}
	if _, err := s.svc.RemoveChore(lukas, &corev1.RemoveChoreRequest{IdempotencyKey: req.IdempotencyKey, ChoreId: first.Chore.Id}); code(err) != codes.InvalidArgument {
		t.Fatalf("a reused key: %v", err)
	}
	if _, err := s.svc.RemoveChore(lukas, &corev1.RemoveChoreRequest{IdempotencyKey: "x", ChoreId: first.Chore.Id}); code(err) != codes.InvalidArgument {
		t.Fatalf("no key: %v", err)
	}
	for _, call := range []func() error{
		func() error { _, err := s.svc.ListChoreClasses(context.Background(), nil); return err },
		func() error { _, err := s.svc.GetClassChores(context.Background(), nil); return err },
		func() error { _, err := s.svc.ListFamilyChores(context.Background(), nil); return err },
		func() error { _, err := s.svc.AssignChore(context.Background(), nil); return err },
		func() error { _, err := s.svc.SetChoreCheck(context.Background(), nil); return err },
		func() error { _, err := s.svc.RemoveChore(context.Background(), nil); return err },
		func() error { _, err := s.svc.ExportChoreGrid(context.Background(), nil); return err },
	} {
		if err := call(); code(err) != codes.Unauthenticated {
			t.Errorf("a call without a session: %v", err)
		}
	}
}

// The student herself reads her own chores; a teacher who is no class teacher reads none.
func TestChores_ownAndNoClass(t *testing.T) {
	s := newSite(t)
	nora := seed.Nora
	nora.Status = "ACTIVE"
	ctx := s.as(nora)
	out, err := s.svc.ListFamilyChores(ctx, &corev1.ListFamilyChoresRequest{})
	if err != nil || len(out.Students) != 1 || out.Students[0].LastName != seed.Nora.LastName {
		t.Fatalf("Nora's own: %v %v", out, err)
	}
	ammann := s.as(seed.TeacherNamed("Ammann").Person())
	if got, err := s.svc.ListChoreClasses(ammann, &corev1.ListChoreClassesRequest{}); err != nil || len(got.Classes) != 5 {
		t.Fatalf("Ruth Ammann's classes: %v %v", got, err)
	} else {
		for _, c := range got.Classes {
			if c.Editable {
				t.Errorf("Ruth Ammann edits %s", c.Name)
			}
		}
	}
	// A mistaken mask (a guardian who holds no teacher role) lists no class.
	g := session.WithPrincipal(context.Background(), session.Principal{UserID: uuid.New().String(), SessionID: "s", Roles: authz.RoleGuardian})
	if got, err := s.svc.ListChoreClasses(g, &corev1.ListChoreClassesRequest{}); err != nil || len(got.Classes) != 0 {
		t.Fatalf("a guardian's classes: %v %v", got, err)
	}
	if chores.Monday(time.Date(2026, 9, 27, 0, 0, 0, 0, time.UTC)) != time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC) || chores.Week(time.Date(2026, 9, 21, 0, 0, 0, 0, time.UTC)) != 39 {
		t.Fatal("Monday or Week")
	}
}

// parent is the address of a roster pupil's guardian.
func parent(first, last string, i int) string {
	p := seed.PupilNamed(first, last)
	return p.Parents[i].Address(p)
}

// A database that is gone answers INTERNAL, never a detail; a service without a job runner still works.
func TestChores_databaseGone(t *testing.T) {
	s := newSite(t)
	ctx := s.as(seed.Karin)
	class := s.class("3./4. Klasse")
	s.pool.Close()
	w := day(2026, 9, 21)
	svc := chores.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	for name, call := range map[string]func() error{
		"ListChoreClasses": func() error { _, err := svc.ListChoreClasses(ctx, nil); return err },
		"GetClassChores": func() error {
			_, err := svc.GetClassChores(ctx, &corev1.GetClassChoresRequest{ClassId: class})
			return err
		},
		"ListFamilyChores": func() error { _, err := svc.ListFamilyChores(ctx, nil); return err },
		"AddChore": func() error {
			_, err := svc.AddChore(ctx, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: class, Name: "X"})
			return err
		},
		"AssignChore": func() error {
			_, err := svc.AssignChore(ctx, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: key(), StudentId: key(), FirstWeek: w, LastWeek: w})
			return err
		},
		"SetChoreCheck": func() error {
			_, err := svc.SetChoreCheck(ctx, &corev1.SetChoreCheckRequest{IdempotencyKey: key(), AssignmentId: key(), WeekStart: w})
			return err
		},
		"RemoveChore": func() error {
			_, err := svc.RemoveChore(ctx, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: key()})
			return err
		},
		"ExportChoreGrid": func() error {
			_, err := svc.ExportChoreGrid(ctx, &corev1.ExportChoreGridRequest{ClassId: class, FirstWeek: w, LastWeek: w})
			return err
		},
	} {
		if err := call(); code(err) != codes.Internal || message(err) != "internal" {
			t.Errorf("%s without a database: %v", name, err)
		}
	}
}

// PROFILES §3, UJ-10.S52: a guardian who is only informed hears of a chore exactly while the school has switched the notices on for her.
func TestChores_anInformedGuardian(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	lukas := s.as(seed.Lukas)
	links := `UPDATE student_guardians sg SET custody = false, academic_view = false, info_only = true, informed = $2 FROM guardians g JOIN users u USING (user_id)
		WHERE sg.guardian_id = g.guardian_id AND u.email = 'reto@example.ch' AND sg.student_id = $1::uuid`
	for i, informed := range []bool{false, true} {
		if _, err := s.pool.Exec(context.Background(), links, mael, informed); err != nil {
			t.Fatal(err)
		}
		made, err := s.svc.AddChore(lukas, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: s.class("3./4. Klasse"), Name: "Tafel " + strconv.Itoa(i)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.svc.AssignChore(lukas, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id, StudentId: mael, FirstWeek: day(2026, 9, 21), LastWeek: day(2026, 9, 21)}); err != nil {
			t.Fatal(err)
		}
		if got := s.count(`SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'core.chore_assigned' AND u.email = 'reto@example.ch'`); got != i {
			t.Errorf("informed %t: %d notices", informed, got)
		}
	}
}
