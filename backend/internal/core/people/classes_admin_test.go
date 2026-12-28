package people_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// The school's classes as a setting (slice 1D.17; UJ-17.S72, S73, E47, E48, E49, E53).

func (s *site) saveClass(ctx context.Context, n int, req *corev1.SaveClassRequest) (*corev1.SaveClassResponse, error) {
	req.IdempotencyKey = key(n)
	return s.svc.SaveClass(ctx, req)
}

func (s *site) mustSaveClass(ctx context.Context, n int, req *corev1.SaveClassRequest) *corev1.SchoolClass {
	s.t.Helper()
	got, err := s.saveClass(ctx, n, req)
	if err != nil {
		s.t.Fatalf("SaveClass %v: %v", req, err)
	}
	return got.GetClass()
}

func (s *site) auditRows(field string) int {
	return s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = $1`, field)
}

// UJ-17.S72 (Go): a class is created with a site and a class teacher; one audit row; the class teacher is told,
// nobody else; the class is in the lists.
func TestSaveClass_create(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	ruth := s.user("Ruth", "Ammann")
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	made := s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{Name: " Basisstufe B ", ClassTeacherId: ruth})
	if made.GetName() != "Basisstufe B" || made.GetClassTeacherName() != "Ruth Ammann" || made.GetStudents() != 0 {
		t.Fatalf("%v", made)
	}
	if s.auditRows("class") != 1 || s.count(`SELECT count(*) FROM classes WHERE name = 'Basisstufe B' AND NOT from_import`) != 1 {
		t.Fatal("one audit row, a class that is not the import's")
	}
	if got := s.notices(notify.KindClassTeacherChanged); !slices.Equal(got, []string{"Ruth Ammann: " + notify.KindClassTeacherChanged}) {
		t.Fatalf("notices: %v", got)
	}
	if !slices.Equal(facts, []string{ruth}) {
		t.Fatalf("facts: %v", facts)
	}
	list, err := s.svc.ListClasses(ctx, &corev1.ListClassesRequest{})
	if err != nil || len(list.GetClasses()) != 6 || len(list.GetArchived()) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	// The nine of OS 8/9 without a coach of their own follow another class teacher; in the new class there is nobody (UJ-17.E48).
	for name, want := range map[string]int32{"OS 8/9": 9, "Basisstufe B": 0} {
		i := slices.IndexFunc(list.GetClasses(), func(c *corev1.SchoolClass) bool { return c.GetName() == name })
		if got := list.GetClasses()[i].GetCoachedByTeacher(); got != want {
			t.Errorf("%s: another class teacher changes the coach of %d, want %d", name, got, want)
		}
	}
	// The same request again answers the first answer.
	if _, err := s.saveClass(ctx, 1, &corev1.SaveClassRequest{Name: "Basisstufe B", ClassTeacherId: ruth}); err != nil || s.auditRows("class") != 1 {
		t.Fatalf("replay: %v", err)
	}
}

// UJ-17.E49 (Go): a name another class has, the name the import uses for a renamed class and an empty one are refused.
func TestSaveClass_names(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	simon := s.user("Simon", "Hunziker")
	s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "Oberstufe 2", ClassTeacherId: simon})
	for i, c := range []struct{ name, msg string }{
		{"Basisstufe", "class_name_taken"}, {"OS 8/9", "class_name_taken:Oberstufe 2"}, {"  ", "class_name_empty"},
		{strings.Repeat("x", 41), "class_name_long"},
	} {
		_, err := s.saveClass(ctx, 10+i, &corev1.SaveClassRequest{Name: c.name})
		if code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), "desc = "+c.msg) {
			t.Errorf("%q: %v", c.name, err)
		}
	}
	// A rename to the name of another class is refused as well, and nothing was saved.
	if _, err := s.saveClass(ctx, 20, &corev1.SaveClassRequest{ClassId: s.class("OS 7/8"), Name: "Basisstufe", ClassTeacherId: s.user("Petra", "Lang")}); code(err) != codes.InvalidArgument {
		t.Errorf("rename: %v", err)
	}
	if s.count(`SELECT count(*) FROM classes`) != 5 || s.auditRows("class") != 1 {
		t.Fatal("something was saved")
	}
	for _, bad := range []*corev1.SaveClassRequest{
		{Name: "X", SiteId: "nope"}, {Name: "X", SiteId: "0190a3c4-0000-7000-8000-000000000001"},
		{Name: "X", ClassTeacherId: s.guardianUser()}, {Name: "X", ClassId: "nope"}, {Name: "X", ClassId: "0190a3c4-0000-7000-8000-000000000001"},
	} {
		if _, err := s.saveClass(ctx, 30, bad); code(err) != codes.InvalidArgument {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := s.svc.SaveClass(ctx, &corev1.SaveClassRequest{Name: "X"}); code(err) != codes.InvalidArgument {
		t.Errorf("no idempotency key: %v", err)
	}
}

func (s *site) guardianUser() string {
	return s.id(`SELECT user_id::text FROM users WHERE email = 'mirjam@example.ch'`)
}

// UJ-17.S73 (Go): an imported class is renamed as a local correction that remembers the import's name; setting the
// import's name back removes it. A class created by hand has no correction.
func TestSaveClass_renameKeepsTheImportName(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	simon := s.user("Simon", "Hunziker")
	got := s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "Oberstufe 2", ClassTeacherId: simon})
	if got.GetImportName() != "OS 8/9" || got.GetStudents() == 0 {
		t.Fatalf("%v", got)
	}
	if s.id(`SELECT source_value || '|' || reason FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'name'`, os89) !=
		"OS 8/9|Klasse umbenannt" {
		t.Fatal("the correction")
	}
	if s.count(`SELECT count(*) FROM notifications`) != 0 || s.auditRows("class") != 1 {
		t.Fatal("a rename tells nobody and is audited once")
	}
	// A second rename keeps the first import name.
	s.mustSaveClass(ctx, 2, &corev1.SaveClassRequest{ClassId: os89, Name: "Oberstufe zwei", ClassTeacherId: simon})
	if s.id(`SELECT source_value FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid`, os89) != "OS 8/9" {
		t.Fatal("the import name changed")
	}
	back := s.mustSaveClass(ctx, 3, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ClassTeacherId: simon})
	if back.GetImportName() != "" || s.count(`SELECT count(*) FROM field_overrides WHERE entity = 'CLASS'`) != 0 || s.auditRows("class") != 3 {
		t.Fatalf("%v", back)
	}
	// By hand: no correction.
	mine := s.mustSaveClass(ctx, 4, &corev1.SaveClassRequest{Name: "Werkgruppe"})
	s.mustSaveClass(ctx, 5, &corev1.SaveClassRequest{ClassId: mine.GetId(), Name: "Werkstatt"})
	if s.count(`SELECT count(*) FROM field_overrides WHERE entity = 'CLASS'`) != 0 {
		t.Fatal("a class created by hand has no correction")
	}
}

// UJ-17.E48 (Go): another class teacher writes no coach, tells the old and the new one and, as a coach change, the
// students without an own assignment (and their guardians); the facts of both change.
func TestSaveClass_classTeacherChange(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	petra, simon := s.user("Petra", "Lang"), s.user("Simon", "Hunziker")
	own := s.count(`SELECT count(*) FROM student_enrollments WHERE coach_user_id IS NOT NULL`)
	follow := s.count(`SELECT count(*) FROM student_enrollments WHERE class_id = $1::uuid AND coach_user_id IS NULL`, os89)
	if follow == 0 {
		t.Fatal("the seed has no student that follows the class teacher")
	}
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ClassTeacherId: petra})
	if s.count(`SELECT count(*) FROM student_enrollments WHERE coach_user_id IS NOT NULL`) != own {
		t.Fatal("a change of the class teacher wrote coach data")
	}
	if s.id(`SELECT class_teacher_user_id::text FROM classes WHERE class_id = $1::uuid`, os89) != petra {
		t.Fatal("not saved")
	}
	teachers := s.notices(notify.KindClassTeacherChanged)
	if !slices.Equal(teachers, []string{"Petra Lang: core.class_teacher_changed", "Simon Hunziker: core.class_teacher_changed"}) {
		t.Fatalf("%v", teachers)
	}
	if s.auditRows("class_teacher") != 1 || s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'COACH_CHANGED'`) != follow {
		t.Fatal("one audit row for the class, one per student for the coach")
	}
	coach := s.notices(notify.KindCoachChanged)
	for _, who := range []string{"Petra Lang", "Simon Hunziker"} {
		if n := strings.Count(strings.Join(coach, "\n"), who+":"); n != follow {
			t.Errorf("%s got %d coach changes, want %d", who, n, follow)
		}
	}
	if len(facts) != 2 || !slices.Contains(facts, petra) || !slices.Contains(facts, simon) {
		t.Fatalf("facts %v", facts)
	}
	// The correction remembers the roster's teacher; giving it back removes it.
	if s.id(`SELECT source_value FROM field_overrides WHERE entity = 'CLASS' AND entity_id = $1::uuid AND field = 'class_teacher'`, os89) != simon {
		t.Fatal("the correction")
	}
	s.mustSaveClass(ctx, 2, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ClassTeacherId: simon})
	if s.count(`SELECT count(*) FROM field_overrides WHERE entity = 'CLASS'`) != 0 {
		t.Fatal("the correction stays")
	}
	// The same teacher again changes and tells nothing.
	before := s.count(`SELECT count(*) FROM notifications`)
	s.mustSaveClass(ctx, 3, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ClassTeacherId: simon})
	if s.count(`SELECT count(*) FROM notifications`) != before {
		t.Fatal("told again")
	}
}

// A name with the separator of the list never breaks it, and a class of a school year that is over is not saved.
func TestSaveClass_separatorAndYearOver(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	follow := s.count(`SELECT count(*) FROM student_enrollments WHERE class_id = $1::uuid AND coach_user_id IS NULL`, os89)
	if _, err := s.pool.Exec(context.Background(), `UPDATE students SET last_name = 'Muster|Test' WHERE student_id = (SELECT student_id FROM student_enrollments WHERE class_id = $1::uuid AND coach_user_id IS NULL LIMIT 1)`, os89); err != nil {
		t.Fatal(err)
	}
	_, err := s.saveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9"})
	if code(err) != codes.FailedPrecondition || strings.Count(err.Error(), "|") != follow-1 || !strings.Contains(err.Error(), "Muster/Test") {
		t.Fatalf("the names of the list: %v (%d students follow)", err, follow)
	}
	year := s.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2025/26', daterange('2025-08-17', '2026-07-12'), '2026-08-17') RETURNING academic_year_id::text`)
	old := s.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id, site_id)
		SELECT $2::uuid, c.name, c.class_teacher_user_id, c.site_id FROM classes c WHERE c.class_id = $1::uuid RETURNING class_id::text`, os89, year)
	if _, err := s.saveClass(ctx, 2, &corev1.SaveClassRequest{ClassId: old, Name: "OS 8/9 alt"}); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "class_year_over") {
		t.Fatalf("a class of a year that is over: %v", err)
	}
}

// REQ-CUST-GOV-062: a class of a school year in preparation does not exist for the settings: a change there would tell the class teacher.
func TestSaveClass_yearInPreparation(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	year := s.id(`INSERT INTO academic_years (name, period) VALUES ('2027/28', daterange('2027-08-16', '2028-07-08')) RETURNING academic_year_id::text`)
	if _, err := s.pool.Exec(context.Background(), `SELECT prepare_year($1::uuid)`, year); err != nil {
		t.Fatal(err)
	}
	next := s.id(`SELECT class_id::text FROM classes WHERE academic_year_id = $1::uuid AND name = 'OS 8/9'`, year)
	refused := map[string]error{}
	_, refused["saving"] = s.saveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: next, Name: "OS 9", ClassTeacherId: s.user("Petra", "Lang")})
	_, refused["archiving"] = s.svc.ArchiveClass(ctx, &corev1.ArchiveClassRequest{IdempotencyKey: key(2), ClassId: next})
	if _, err := s.pool.Exec(context.Background(), `UPDATE classes SET archived_at = '2027-01-11' WHERE class_id = $1::uuid`, next); err != nil {
		t.Fatal(err)
	}
	_, refused["restoring"] = s.svc.RestoreClass(ctx, &corev1.RestoreClassRequest{IdempotencyKey: key(3), ClassId: next})
	for what, err := range refused {
		if code(err) != codes.InvalidArgument || !strings.HasSuffix(err.Error(), "class_id") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if n := s.count(`SELECT (SELECT count(*) FROM notifications) + (SELECT count(*) FROM classes WHERE name = 'OS 9')`); n != 0 {
		t.Errorf("%d notices and changes", n)
	}
}

// UJ-17.E53 (Go): clearing the class teacher names the students that would have no coach; the confirmation saves it
// and the former class teacher reads the notice and the coach changes.
func TestSaveClass_noCoach(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	simon := s.user("Simon", "Hunziker")
	follow := s.count(`SELECT count(*) FROM student_enrollments WHERE class_id = $1::uuid AND coach_user_id IS NULL`, os89)
	_, err := s.saveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9"})
	if code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "no_coach:") ||
		strings.Count(err.Error(), "|") != follow-1 {
		t.Fatalf("%v (%d students follow)", err, follow)
	}
	// Whoever a pickup restriction names for one of them reads the names of the others only (REQ-CUST-SAFE-012).
	kept := s.id(`SELECT student_id::text FROM student_enrollments WHERE class_id = $1::uuid AND coach_user_id IS NULL ORDER BY 1 LIMIT 1`, os89)
	name := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, kept)
	req := &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9"}
	_, guard := namedfx.Named(t, ctx, s.pool, s.clock, kept)
	_, named := s.saveClass(guard(ctx, "/schulkern.core.v1.MasterDataService/SaveClass", req), 5, req)
	if !strings.Contains(err.Error(), name) || code(named) != codes.FailedPrecondition || strings.Contains(named.Error(), name) || strings.Count(named.Error(), "|") != follow-2 {
		t.Errorf("somebody named reads %v", named)
	}
	// Also when she is the only one: somebody has to confirm, and nobody is named.
	s.exec(`UPDATE student_enrollments SET coach_user_id = $3::uuid WHERE class_id = $1::uuid AND student_id <> $2::uuid AND coach_user_id IS NULL`, os89, kept, simon)
	if _, only := s.saveClass(guard(ctx, "/schulkern.core.v1.MasterDataService/SaveClass", req), 6, req); code(only) != codes.FailedPrecondition || !strings.HasSuffix(only.Error(), "no_coach:") {
		t.Errorf("the only child: %v", only)
	}
	if s.id(`SELECT class_teacher_user_id::text FROM classes WHERE class_id = $1::uuid`, os89) != simon || s.auditRows("class_teacher") != 0 {
		t.Fatal("saved without the confirmation")
	}
	s.mustSaveClass(ctx, 2, &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ConfirmNoCoach: true})
	if s.count(`SELECT count(*) FROM classes WHERE class_id = $1::uuid AND class_teacher_user_id IS NULL`, os89) != 1 ||
		s.auditRows("class_teacher") != 1 {
		t.Fatal("not cleared")
	}
	if got := s.notices(notify.KindClassTeacherChanged); !slices.Equal(got, []string{"Simon Hunziker: core.class_teacher_changed"}) {
		t.Fatalf("%v", got)
	}
	// An empty class needs no confirmation.
	made := s.mustSaveClass(ctx, 3, &corev1.SaveClassRequest{Name: "Werkgruppe", ClassTeacherId: simon})
	s.mustSaveClass(ctx, 4, &corev1.SaveClassRequest{ClassId: made.GetId(), Name: "Werkgruppe"})

	// The numbers of a class do without the child kept from the caller: how many are in it, whom a teacher coaches, and why the class is not archived.
	all := s.count(`SELECT count(*) FROM student_enrollments WHERE class_id = $1::uuid`, os89)
	req = &corev1.SaveClassRequest{ClassId: os89, Name: "OS 8/9", ConfirmNoCoach: true}
	if got, err := s.saveClass(guard(ctx, "/schulkern.core.v1.MasterDataService/SaveClass", req), 7, req); err != nil || got.GetClass().GetStudents() != int32(all-1) {
		t.Errorf("the class of %d with somebody kept from the caller: %v %v", all, got, err)
	}
	arch := &corev1.ArchiveClassRequest{IdempotencyKey: key(8), ClassId: os89}
	if _, err := s.svc.ArchiveClass(guard(ctx, "/schulkern.core.v1.MasterDataService/ArchiveClass", arch), arch); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), fmt.Sprintf("class_in_use:%d", all-1)) {
		t.Errorf("archiving it: %v", err)
	}
	// Nor whether she is the only one: a class without the others is refused to her like an empty one, with who does it instead.
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid, coach_user_id = $3::uuid WHERE student_id = $2::uuid`, made.GetId(), kept, simon)
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Leer' FROM classes WHERE class_id = $1::uuid`, os89)
	for i, id := range []string{made.GetId(), s.class("Leer")} {
		arch := &corev1.ArchiveClassRequest{IdempotencyKey: key(9 + i), ClassId: id}
		if _, err := s.svc.ArchiveClass(guard(ctx, "/schulkern.core.v1.MasterDataService/ArchiveClass", arch), arch); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "someone_else") {
			t.Errorf("archiving a class without the others: %v", err)
		}
	}
}

// UJ-17.E47 (Go): a class with students is not archived; an empty one is, leaves the lists and comes back.
func TestArchiveAndRestoreClass(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os78 := s.class("OS 7/8")
	n := s.count(`SELECT count(*) FROM student_enrollments WHERE class_id = $1::uuid`, os78)
	_, err := s.svc.ArchiveClass(ctx, &corev1.ArchiveClassRequest{IdempotencyKey: key(1), ClassId: os78})
	if code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "class_in_use:14") || n != 14 {
		t.Fatalf("%v (%d students)", err, n)
	}
	made := s.mustSaveClass(ctx, 2, &corev1.SaveClassRequest{Name: "Werkgruppe"})
	if _, err := s.svc.ArchiveClass(ctx, &corev1.ArchiveClassRequest{IdempotencyKey: key(3), ClassId: made.GetId()}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.svc.ListClasses(ctx, &corev1.ListClassesRequest{})
	if len(list.GetClasses()) != 5 || len(list.GetArchived()) != 1 || list.GetArchived()[0].GetName() != "Werkgruppe" {
		t.Fatalf("%v", list)
	}
	if c, _ := s.svc.GetCoaching(ctx, &corev1.GetCoachingRequest{}); len(c.GetClasses()) != 5 {
		t.Fatal("Klassen und Coaches lists the archived class")
	}
	// An archived class is not changed, and its name still counts.
	if _, err := s.saveClass(ctx, 4, &corev1.SaveClassRequest{ClassId: made.GetId(), Name: "Werkgruppe 2"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("%v", err)
	}
	if _, err := s.saveClass(ctx, 5, &corev1.SaveClassRequest{Name: "Werkgruppe"}); code(err) != codes.InvalidArgument {
		t.Fatalf("%v", err)
	}
	if _, err := s.svc.ArchiveClass(ctx, &corev1.ArchiveClassRequest{IdempotencyKey: key(6), ClassId: made.GetId()}); code(err) != codes.InvalidArgument {
		t.Fatalf("archived twice: %v", err)
	}
	// An archived class takes no student.
	if _, err := s.svc.CreateStudent(ctx, &corev1.CreateStudentRequest{IdempotencyKey: key(11), FirstName: "Mila", LastName: "Gerster", Locale: "de-CH",
		Grade: 1, ClassId: made.GetId()}); code(err) != codes.FailedPrecondition || !strings.HasSuffix(err.Error(), "class_archived") {
		t.Fatalf("a student into an archived class: %v", err)
	}
	if _, err := s.svc.RestoreClass(ctx, &corev1.RestoreClassRequest{IdempotencyKey: key(7), ClassId: made.GetId()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.RestoreClass(ctx, &corev1.RestoreClassRequest{IdempotencyKey: key(8), ClassId: made.GetId()}); code(err) != codes.InvalidArgument {
		t.Fatalf("restored twice: %v", err)
	}
	list, _ = s.svc.ListClasses(ctx, &corev1.ListClassesRequest{})
	if len(list.GetClasses()) != 6 || len(list.GetArchived()) != 0 {
		t.Fatalf("%v", list)
	}
	if s.auditRows("class_archived") != 1 || s.auditRows("class_restored") != 1 || s.count(`SELECT count(*) FROM notifications`) != 0 {
		t.Fatal("one audit row per change, nobody told")
	}
	if _, err := s.svc.ArchiveClass(ctx, &corev1.ArchiveClassRequest{IdempotencyKey: key(9), ClassId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("%v", err)
	}
	if _, err := s.svc.RestoreClass(ctx, &corev1.RestoreClassRequest{IdempotencyKey: key(10), ClassId: "x"}); code(err) != codes.InvalidArgument {
		t.Fatalf("%v", err)
	}
}

// A class whose class teacher was locked meanwhile can still be renamed; only a change to a locked teacher is refused.
func TestSaveClass_lockedTeacherStays(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	simon, petra := s.user("Simon", "Hunziker"), s.user("Petra", "Lang")
	if _, err := s.pool.Exec(context.Background(), `UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, simon); err != nil {
		t.Fatal(err)
	}
	s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "Oberstufe 2", ClassTeacherId: simon})
	if _, err := s.saveClass(ctx, 2, &corev1.SaveClassRequest{Name: "Neu", ClassTeacherId: simon}); code(err) != codes.InvalidArgument {
		t.Fatalf("a new class with a locked teacher: %v", err)
	}
	s.mustSaveClass(ctx, 3, &corev1.SaveClassRequest{ClassId: os89, Name: "Oberstufe 2", ClassTeacherId: petra})
}

// UJ-17.S73 (Go): a class that moves to another site changes the time grid of its students; their accounts and their
// guardians' (custody or academic view, not info-only) get new facts, an unchanged site tells no family.
func TestSaveClass_siteChangeFactsTheFamilies(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	// Mirjam is a guardian of Nora, so Nora's class has a family with an account.
	os89 := s.id(`SELECT e.class_id::text FROM student_enrollments e JOIN students s ON s.student_id = e.student_id WHERE s.external_id = 'S-1042'`)
	name := s.id(`SELECT name FROM classes WHERE class_id = $1::uuid`, os89)
	simon := s.id(`SELECT coalesce(class_teacher_user_id::text, '') FROM classes WHERE class_id = $1::uuid`, os89)
	mirjam := s.guardianUser()
	s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`) // the first site, where classes sit unless set
	spielhausen := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	// The same site again (the first site of the school): no family.
	s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: name, ClassTeacherId: simon})
	if len(facts) != 0 {
		t.Fatalf("an unchanged site named %v", facts)
	}
	s.mustSaveClass(ctx, 2, &corev1.SaveClassRequest{ClassId: os89, Name: name, ClassTeacherId: simon, SiteId: spielhausen})
	want := s.count(`
		SELECT count(DISTINCT u) FROM (
		  SELECT s.user_id AS u FROM student_enrollments e JOIN students s ON s.student_id = e.student_id
		  WHERE e.class_id = $1::uuid AND (upper_inf(e.active_period) OR upper(e.active_period) > '2027-01-11'::date)
		  UNION SELECT g.user_id FROM student_enrollments e JOIN student_guardians sg ON sg.student_id = e.student_id
		  JOIN guardians g ON g.guardian_id = sg.guardian_id
		  WHERE e.class_id = $1::uuid AND (upper_inf(e.active_period) OR upper(e.active_period) > '2027-01-11'::date) AND sg.valid_period @> '2027-01-11'::date
		  AND (sg.custody OR sg.academic_view) AND NOT sg.info_only) x WHERE u IS NOT NULL`, os89)
	if want == 0 || len(facts) == 0 || len(slices.Compact(slices.Sorted(slices.Values(facts)))) != len(facts) {
		t.Fatalf("facts %v, want %d accounts", facts, want)
	}
	if !slices.Contains(facts, mirjam) || (simon != "" && slices.Contains(facts, simon)) {
		t.Fatalf("Mirjam is named, the unchanged class teacher is not: %v", facts)
	}
	if len(facts) != want {
		t.Fatalf("%d facts, want exactly the %d accounts of the class: %v", len(facts), want, facts)
	}
	var in int
	if err := s.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM unnest($1::uuid[]) f WHERE f IN (
		  SELECT s.user_id FROM student_enrollments e JOIN students s ON s.student_id = e.student_id WHERE e.class_id = $2::uuid
		  UNION SELECT g.user_id FROM student_enrollments e JOIN student_guardians sg ON sg.student_id = e.student_id
		  JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE e.class_id = $2::uuid)`, facts, os89).Scan(&in); err != nil || in != len(facts) {
		t.Fatalf("%d of %d facts belong to the class: %v", in, len(facts), err)
	}
}

// UJ-17.S73 (Go): one SaveClass changes site and class teacher; the coaches are only the old and the new teacher, and
// no family is told about another child's coach.
func TestSaveClass_siteAndTeacherTogether(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.id(`SELECT e.class_id::text FROM student_enrollments e JOIN students s ON s.student_id = e.student_id WHERE s.external_id = 'S-1042'`)
	name := s.id(`SELECT name FROM classes WHERE class_id = $1::uuid`, os89)
	simon := s.id(`SELECT coalesce(class_teacher_user_id::text, '') FROM classes WHERE class_id = $1::uuid`, os89)
	petra := s.user("Petra", "Lang")
	if petra == simon {
		petra = s.user("Lukas", "Meier")
	}
	s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	spielhausen := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	s.mustSaveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: name, ClassTeacherId: petra, SiteId: spielhausen})
	if !slices.Contains(facts, petra) {
		t.Fatalf("the new class teacher is named: %v", facts)
	}
	// A notice about a student goes to the student, the family of that student and the two teachers, nobody else.
	stray := s.count(`
		SELECT count(*) FROM notifications n WHERE n.kind = 'core.coach_changed' AND n.subject_kind = 'STUDENT'
		AND n.user_id <> ALL ($2::uuid[]) AND n.user_id NOT IN (
		  SELECT s.user_id FROM students s WHERE s.student_id = n.subject_id
		  UNION SELECT g.user_id FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id WHERE sg.student_id = n.subject_id)
		AND n.subject_id IN (SELECT student_id FROM student_enrollments WHERE class_id = $1::uuid)`, os89, []string{simon, petra})
	if stray != 0 {
		t.Fatalf("%d coach notices went to people outside the child's circle", stray)
	}
}

// UJ-17.S73 (Go): a save of a class that cannot be written to the end (a table fails under it) answers INTERNAL and leaves the name,
// the site, the class teacher and the coaches as they were, tells nobody and names no facts; with the table back the same save works.
func TestSaveClass_wholeOrNotAtAll(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := s.as("UP-09")
	os89 := s.class("OS 8/9")
	petra := s.user("Petra", "Lang")
	s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	spielhausen := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	var facts []string
	s.svc.OnFactsChanged(func(ids []string) { facts = append(facts, ids...) })
	state := func() string {
		return s.id(`SELECT (SELECT c::text FROM classes c WHERE class_id = $1::uuid) || (SELECT string_agg(e::text, E'\n' ORDER BY e::text) FROM student_enrollments e)
			|| (SELECT count(*) FROM field_overrides) || '/' || (SELECT count(*) FROM admin_audit_log) || '/' || (SELECT count(*) FROM notifications)`, os89)
	}
	save := func() error {
		_, err := s.saveClass(ctx, 1, &corev1.SaveClassRequest{ClassId: os89, Name: "Oberstufe 2", ClassTeacherId: petra, SiteId: spielhausen})
		return err
	}
	before := state()
	for _, table := range []string{"academic_years", "field_overrides", "admin_audit_log", "sites", "student_enrollments", "student_guardians", "notifications", "users"} {
		if _, err := s.pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO gone_`+table); err != nil {
			t.Fatal(err)
		}
		if err := save(); code(err) != codes.Internal {
			t.Errorf("without %s: %v", table, err)
		}
		if _, err := s.pool.Exec(ctx, `ALTER TABLE gone_`+table+` RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
		if state() != before || len(facts) != 0 {
			t.Errorf("without %s something was written, facts %v", table, facts)
		}
	}
	if err := save(); err != nil || state() == before || len(facts) == 0 {
		t.Errorf("with every table back: %v, facts %v", err, facts)
	}
}
