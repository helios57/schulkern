package offerings_test

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// A personal offering (slice 2B.4; UJ-14.S13, E11; DATA-MODEL §4): only the student, her guardians and
// coach, its teachers, every other teacher once released (question 11, slice 2D.9), the office and the school
// admin see it; the circle is told when it is released and reached by its live event with every teacher; who
// it is for is fixed after the release.
func TestOfferings_personal(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	finn := s.id(`SELECT s.student_id::text FROM students s JOIN guardians g ON true JOIN student_guardians sg
		ON sg.student_id = s.student_id AND sg.guardian_id = g.guardian_id AND upper_inf(sg.valid_period)
		WHERE s.user_id IS NOT NULL ORDER BY s.student_id LIMIT 1`)
	finnUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, finn)
	guardian := s.id(`SELECT g.user_id::text FROM guardians g JOIN student_guardians sg ON sg.guardian_id = g.guardian_id
		WHERE sg.student_id = $1::uuid AND upper_inf(sg.valid_period) LIMIT 1`, finn)
	coach := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se
		JOIN classes c ON c.class_id = se.class_id WHERE se.student_id = $1::uuid ORDER BY lower(se.active_period) DESC LIMIT 1`, finn)
	stranger := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, finn)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	fields := func(student string) *epochsv1.OfferingFields {
		return &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true, PersonalForStudentId: student}
	}

	for _, bad := range []string{"nobody", "00000000-0000-4000-8000-000000000000"} {
		if _, err := s.svc.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher, Fields: fields(bad)}); code(err) != codes.InvalidArgument {
			t.Errorf("student %q: %v", bad, err)
		}
	}
	made, err := s.svc.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher, Fields: fields(finn)})
	if err != nil || made.Offering.PersonalStudentId != finn || made.Offering.PersonalStudentName == "" || made.Offering.Fields.PersonalForStudentId != finn {
		t.Fatalf("create: %v %v", made, err)
	}
	id := made.Offering.Id
	// A draft: its teacher and the office only, nobody of the circle.
	for who, user := range map[string]string{"student": finnUser, "guardian": guardian, "stranger": stranger} {
		if _, err := s.svc.GetOffering(s.as(user), &epochsv1.GetOfferingRequest{OfferingId: id}); code(err) != codes.NotFound {
			t.Errorf("draft for the %s: %v", who, err)
		}
	}
	if _, err := s.svc.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: id}); err != nil {
		t.Fatal(err)
	}
	for who, user := range map[string]string{"student": finnUser, "guardian": guardian, "coach": coach} {
		if _, err := s.svc.GetOffering(s.as(user), &epochsv1.GetOfferingRequest{OfferingId: id}); err != nil {
			t.Errorf("released for the %s: %v", who, err)
		}
		if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND related_id = $3::uuid`, offerings.KindPersonalOffering, user, id); n != 1 {
			t.Errorf("notices of the %s: %d", who, n)
		}
	}
	if _, err := s.svc.GetOffering(s.as(stranger), &epochsv1.GetOfferingRequest{OfferingId: id}); code(err) != codes.NotFound {
		t.Errorf("released for a stranger: %v", err)
	}
	// Every teacher reads it, also one who neither teaches it nor coaches the student; she is not told.
	uninvolved := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid AND user_id <> $3::uuid ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), coach, teacher)
	if _, err := s.svc.GetOffering(s.as(uninvolved), &epochsv1.GetOfferingRequest{OfferingId: id}); err != nil {
		t.Errorf("released for an uninvolved teacher: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindPersonalOffering, uninvolved); n != 0 {
		t.Errorf("notices of an uninvolved teacher: %d", n)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindPersonalOffering, stranger); n != 0 {
		t.Errorf("notices of a stranger: %d", n)
	}
	// It says when and where the student is: a teacher whom a pickup restriction names for her finds none (REQ-CUST-SAFE-012).
	namedfx.Named(t, s.as(uninvolved), s.pool, s.clk, finn)
	if _, err := s.svc.GetOffering(s.as(uninvolved), &epochsv1.GetOfferingRequest{OfferingId: id}); code(err) != codes.NotFound {
		t.Errorf("released for a teacher a restriction names: %v", err)
	}
	// The live event reaches the circle, not everyone.
	var scopes []string
	if err := s.pool.QueryRow(t.Context(), `SELECT scopes FROM domain_events WHERE type = $1 AND entity_id = $2::uuid ORDER BY published_seq DESC NULLS FIRST, event_id DESC LIMIT 1`,
		offerings.EventType, id).Scan(&scopes); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(scopes, "school") || !slices.Contains(scopes, "teachers") || len(scopes) < 4 {
		t.Errorf("scopes of a personal offering: %v", scopes)
	}
	// Fixed once released; the copy stays personal.
	if _, err := s.svc.UpdateOffering(admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: fields("")}); code(err) != codes.FailedPrecondition {
		t.Errorf("personal fixed: %v", err)
	}
	if circle, err := offerings.CircleOf(t.Context(), s.pool, catalog.Day(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich)), finn); err != nil || !slices.Contains(circle, guardian) || !slices.Contains(circle, coach) || !slices.Contains(circle, finnUser) {
		t.Errorf("circle: %v %v", circle, err)
	}
	// An info-only guardian is outside the circle: no notice, no live event, no sight of the offering.
	if _, err := s.pool.Exec(t.Context(), `UPDATE student_guardians SET custody = false, academic_view = false, info_only = true
		WHERE student_id = $1::uuid AND guardian_id IN (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, finn, guardian); err != nil {
		t.Fatal(err)
	}
	if circle, err := offerings.CircleOf(t.Context(), s.pool, catalog.Day(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich)), finn); err != nil || slices.Contains(circle, guardian) {
		t.Errorf("circle with an info-only guardian: %v %v", circle, err)
	}
	if _, err := s.svc.GetOffering(s.as(guardian), &epochsv1.GetOfferingRequest{OfferingId: id}); code(err) != codes.NotFound {
		t.Errorf("personal offering for an info-only guardian: %v", err)
	}
	// The programme of the offering is read for the offering page: the weeks of the epoch, none filled.
	if weeks, err := offerings.Programme(t.Context(), s.pool, id, epoch, catalog.Day(time.Date(2026, 10, 27, 9, 0, 0, 0, clock.Zurich))); err != nil || len(weeks) == 0 {
		t.Errorf("programme: %v %v", weeks, err)
	}
	// The person picker.
	if got, err := s.svc.SearchStudents(admin, &epochsv1.SearchStudentsRequest{Query: "  "}); err != nil || len(got.Students) != 0 {
		t.Errorf("an empty text lists none: %v %v", got, err)
	}
	last := s.id(`SELECT lower(left(last_name, 3)) FROM students WHERE student_id = $1::uuid`, finn)
	if got, err := s.svc.SearchStudents(admin, &epochsv1.SearchStudentsRequest{Query: last}); err != nil || !slices.ContainsFunc(got.Students, func(o *epochsv1.StudentOption) bool { return o.StudentId == finn }) {
		t.Errorf("picker: %v %v", got, err)
	}
	if _, err := s.svc.SearchStudents(t.Context(), &epochsv1.SearchStudentsRequest{Query: last}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
}
