package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// slotTitles are the titles of the offerings in one window, in order.
func slotTitles(v *epochsv1.GetTimetableResponse, weekday, position int32) string {
	titles := map[string]string{}
	for _, o := range v.GetOfferings() {
		titles[o.Id] = o.ModuleTitle
	}
	var out []string
	for _, s := range v.GetSlots() {
		if s.Weekday == weekday && s.Position == position {
			for _, id := range s.OfferingIds {
				out = append(out, titles[id])
			}
		}
	}
	return strings.Join(out, ", ")
}

// UJ-16.S67, UJ-15.S58, E57, UJ-17.S98, E96, REQ-CUST-ACAD-059: staff read every grid with the participants, a student and her
// guardians the grids she sees without any, while the school shows it; drafts and personal offerings are never in it.
func TestTimetable(t *testing.T) {
	s := newSite(t)
	svc := plans.NewTimetableService(s.svc)
	nora := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	noraUser := s.id(`SELECT user_id::text FROM students WHERE student_id = $1::uuid`, nora)
	other := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, nora)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	secretary := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))
	teacher := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)

	clay := s.offer("Töpfern", 2, 4, 5, 8, true)
	s.offer("Zeichnen", 2, 4, 4, 0, true)
	s.offer("Geometrie: Dreiecke", 2, 4, 4, 0, false) // a draft
	s.offerOwn("Holzwerkstatt III", 2, "14:00", "15:00")
	s.offerOwn("Theater", 4, "18:00", "19:00") // outside every window: an extra one
	for _, st := range []string{nora, other} {
		if _, err := s.svc.Enrol(admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: st, OfferingId: clay}); err != nil {
			t.Fatal(err)
		}
	}
	s.exec2(`UPDATE enrolments SET status = 'CONFIRMED' WHERE offering_id = $1::uuid`, clay)
	s.exec2(`UPDATE enrolments SET status = 'REQUESTED' WHERE offering_id = $1::uuid AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`, clay, other)
	// A second grid with one offering, which Nora does not see.
	far := s.id(`INSERT INTO time_grids (name, level_id) SELECT 'Anderes Raster', level_id FROM school_levels
		WHERE NOT EXISTS (SELECT 1 FROM student_enrollments e WHERE e.student_id = $1::uuid AND e.grade BETWEEN grade_from AND grade_to) ORDER BY grade_from LIMIT 1
		RETURNING time_grid_id::text`, nora)
	hidden, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`), ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Zeichnen'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), GridId: far, NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: hidden.Offering.Id}); err != nil {
		t.Fatal(err)
	}
	personal, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`), ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: true, PersonalForStudentId: nora}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: personal.Offering.Id}); err != nil {
		t.Fatal(err)
	}

	get := func(ctx context.Context, req *epochsv1.GetTimetableRequest) *epochsv1.GetTimetableResponse {
		t.Helper()
		got, err := svc.GetTimetable(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	clayOf := func(v *epochsv1.GetTimetableResponse) *epochsv1.Offering {
		for _, o := range v.Offerings {
			if o.Id == clay {
				return o
			}
		}
		t.Fatal("Töpfern is not in the timetable")
		return nil
	}
	// Staff: every grid, both windows of Töpfern, the own time by overlap, the numbers.
	for name, ctx := range map[string]context.Context{"teacher": teacher, "secretary": secretary, "admin": admin} {
		v := get(ctx, &epochsv1.GetTimetableRequest{})
		if !v.Participants || len(v.Grids) != 2 || v.GridId != def || v.Epoch.Number != 2 || len(v.Epochs) < 2 {
			t.Errorf("%s: %v %d grids, grid %s", name, v.Participants, len(v.Grids), v.GridId)
		}
		if a, b := slotTitles(v, 2, 4), slotTitles(v, 2, 5); a != "Holzwerkstatt III, Töpfern, Zeichnen" && a != "Töpfern, Zeichnen, Holzwerkstatt III" || !strings.Contains(b, "Töpfern") || strings.Contains(b, "Zeichnen") {
			t.Errorf("%s: Tue W4 %q, W5 %q", name, a, b)
		}
		if len(v.Offerings) != 4 || len(v.UnplacedOfferingIds) != 0 || slotTitles(v, 4, 0) != "Theater" {
			t.Errorf("%s: %d offerings, %d unplaced", name, len(v.Offerings), len(v.UnplacedOfferingIds))
		}
		if c := clayOf(v); c.Enrolled != 1 || c.Requested != 1 {
			t.Errorf("%s: %d enrolled, %d requested", name, c.Enrolled, c.Requested)
		}
	}
	// The view of a student marks her own enrolments and nobody else's; staff see no marks in their own view.
	for name, c := range map[string]struct {
		ctx            context.Context
		student, child string
		want           epochsv1.EnrolmentStatus
	}{
		"herself":     {s.as(noraUser), "", "", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED},
		"for Nora":    {admin, nora, s.id(`SELECT first_name FROM students WHERE student_id = $1::uuid`, nora), epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED},
		"for another": {admin, other, s.id(`SELECT first_name FROM students WHERE student_id = $1::uuid`, other), epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED},
	} {
		v := get(c.ctx, &epochsv1.GetTimetableRequest{StudentId: c.student})
		if len(v.Enrolments) != 1 || v.Enrolments[0].OfferingId != clay || v.Enrolments[0].Status != c.want || v.Enrolments[0].Trial || v.ChildName != c.child {
			t.Errorf("%s: %v %q", name, v.Enrolments, v.ChildName)
		}
	}
	if v := get(admin, &epochsv1.GetTimetableRequest{}); len(v.Enrolments) != 0 || v.ChildName != "" {
		t.Errorf("the staff view has marks: %v %q", v.Enrolments, v.ChildName)
	}
	if v := get(teacher, &epochsv1.GetTimetableRequest{GridId: far}); len(v.Offerings) != 1 || len(v.UnplacedOfferingIds) != 1 {
		t.Errorf("the other grid: %v", v.Offerings)
	}
	list, err := svc.ListTimetableParticipants(teacher, &epochsv1.ListTimetableParticipantsRequest{OfferingId: clay})
	if err != nil || len(list.Participants) != 2 || list.Participants[0].Name == "" || list.Participants[0].Requested == list.Participants[1].Requested {
		t.Errorf("the participants: %v %v", list, err)
	}

	// Nora, a guardian of a child, and a teacher who opens the family's view: no numbers, only her grid.
	child := get(s.as(noraUser), &epochsv1.GetTimetableRequest{})
	if child.Participants || len(child.Grids) != 1 || clayOf(child).Enrolled != 0 || clayOf(child).Requested != 0 || len(child.Offerings) != 4 {
		t.Errorf("Nora: %v %d grids, %v", child.Participants, len(child.Grids), clayOf(child))
	}
	if v := get(teacher, &epochsv1.GetTimetableRequest{StudentId: nora}); v.Participants || clayOf(v).Enrolled != 0 {
		t.Errorf("the family's view opened by a teacher: %v", v.Participants)
	}

	// The PDF never holds a participant; the one of a student has her own name, and nobody else's.
	for name, ctx := range map[string]context.Context{"teacher": teacher, "Nora": s.as(noraUser)} {
		pdf, err := svc.GetTimetablePdf(ctx, &epochsv1.GetTimetablePdfRequest{})
		if err != nil || pdf.File.ContentType != "application/pdf" || pdf.File.FileName != "angebote-nach-zeitfenstern-epoche-2.pdf" {
			t.Fatalf("%s: %v", name, err)
		}
		wants(t, pdf.File.Data, "Angebote nach Zeitfenstern", "Töpfern", "Holzwerkstatt III", "Theater")
		others := []string{list.Participants[0].Name, list.Participants[1].Name}
		if name == "Nora" {
			hers := s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, nora)
			wants(t, pdf.File.Data, hers, "eingeschrieben")
			others = slices.DeleteFunc(others, func(n string) bool { return n == hers })
		}
		lacks(t, pdf.File.Data, append(others, "Geometrie")...)
	}

	refused := func(name string, want codes.Code, message string, call func() error) {
		t.Helper()
		if err := call(); code(err) != want || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: %v, want %s %s", name, err, want, message)
		}
	}
	ask := func(ctx context.Context, req *epochsv1.GetTimetableRequest) func() error {
		return func() error { return second(svc.GetTimetable(ctx, req)) }
	}
	refused("a grid Nora does not see", codes.NotFound, "grid", ask(s.as(noraUser), &epochsv1.GetTimetableRequest{GridId: far}))
	refused("no such grid", codes.NotFound, "grid", ask(teacher, &epochsv1.GetTimetableRequest{GridId: key()}))
	refused("a malformed grid", codes.InvalidArgument, "grid", ask(teacher, &epochsv1.GetTimetableRequest{GridId: "x"}))
	refused("no such epoch", codes.NotFound, "epoch", ask(teacher, &epochsv1.GetTimetableRequest{EpochId: key()}))
	refused("another student", codes.PermissionDenied, "", ask(s.as(noraUser), &epochsv1.GetTimetableRequest{StudentId: other}))
	refused("no session", codes.Unauthenticated, "", ask(context.Background(), &epochsv1.GetTimetableRequest{}))
	refused("no session, PDF", codes.Unauthenticated, "", func() error {
		return second(svc.GetTimetablePdf(context.Background(), &epochsv1.GetTimetablePdfRequest{}))
	})
	refused("a grid Nora does not see, PDF", codes.NotFound, "grid", func() error {
		return second(svc.GetTimetablePdf(s.as(noraUser), &epochsv1.GetTimetablePdfRequest{GridId: far}))
	})
	names := func(ctx context.Context, id string) func() error {
		return func() error {
			return second(svc.ListTimetableParticipants(ctx, &epochsv1.ListTimetableParticipantsRequest{OfferingId: id}))
		}
	}
	refused("Nora asks for the names", codes.PermissionDenied, "", names(s.as(noraUser), clay))
	refused("the names without a session", codes.Unauthenticated, "", names(context.Background(), clay))
	refused("the names of a personal offering", codes.NotFound, "offering", names(teacher, personal.Offering.Id))
	refused("the names of no offering", codes.InvalidArgument, "offering_id", names(teacher, "x"))

	// Switched off: the family's view is refused, staff still read; one audit row, one event, and a repeat changes nothing.
	save := func(k string, on bool) (*epochsv1.SaveTimetableSettingsResponse, error) {
		return svc.SaveTimetableSettings(admin, &epochsv1.SaveTimetableSettingsRequest{IdempotencyKey: k, Families: on})
	}
	setting := func() bool {
		got, err := svc.GetTimetableSettings(s.as(noraUser), &epochsv1.GetTimetableSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Families
	}
	if !setting() {
		t.Error("the default is on")
	}
	k := key()
	for range 2 {
		if got, err := save(k, false); err != nil || got.Families {
			t.Fatalf("switching it off: %v %v", got, err)
		}
	}
	if got, err := save(key(), false); err != nil || got.Families || setting() {
		t.Errorf("off again: %v %v", got, err)
	}
	audits := `SELECT count(*)::text FROM admin_audit_log WHERE field = 'epoch_timetable_families'`
	if n := s.id(audits); n != "1" {
		t.Errorf("%s audit rows, want 1", n)
	}
	refused("switched off", codes.FailedPrecondition, "timetable_off", ask(s.as(noraUser), &epochsv1.GetTimetableRequest{}))
	refused("switched off, the family's view of a teacher", codes.FailedPrecondition, "timetable_off", ask(teacher, &epochsv1.GetTimetableRequest{StudentId: nora}))
	get(teacher, &epochsv1.GetTimetableRequest{})
	if _, err := save(key(), true); err != nil || !setting() || s.id(audits) != "2" {
		t.Errorf("on again: %v", err)
	}
	refused("a malformed key", codes.InvalidArgument, "idempotency_key", func() error { return second(save("x", true)) })
	// The school's own name of the Modulform Blockzeit (UJ-17.S182): it leaves the other setting alone, and the other one leaves it alone.
	named := func(name string) (*epochsv1.SaveTimetableSettingsResponse, error) {
		return svc.SaveTimetableSettings(admin, &epochsv1.SaveTimetableSettingsRequest{IdempotencyKey: key(), StudyTimeName: &name})
	}
	for range 2 {
		if got, err := named("  Atelier  zeit "); err != nil || got.StudyTimeName != "Atelier zeit" || !got.Families {
			t.Fatalf("the own name: %v %v", got, err)
		}
	}
	if got, err := save(key(), false); err != nil || got.StudyTimeName != "Atelier zeit" || got.Families {
		t.Errorf("the other setting: %v %v", got, err)
	}
	if got, err := svc.GetTimetableSettings(admin, &epochsv1.GetTimetableSettingsRequest{}); err != nil || got.StudyTimeName != "Atelier zeit" || got.Families {
		t.Errorf("as stored: %v %v", got, err)
	}
	refused("31 characters", codes.InvalidArgument, "study_time_name", func() error { return second(named(strings.Repeat("ü", 31))) })
	refused("a control character", codes.InvalidArgument, "study_time_name", func() error { return second(named("Atelier\x1fzeit")) })
	if got, err := named(""); err != nil || got.StudyTimeName != "" || got.Families {
		t.Errorf("the built-in name again: %v %v", got, err)
	}
	if n := s.id(`SELECT string_agg(coalesce(before_value, '') || '>' || coalesce(after_value, ''), ' ' ORDER BY at, entry_id) FROM admin_audit_log WHERE field = 'epoch_study_time_name'`); n != ">Atelier zeit Atelier zeit>" {
		t.Errorf("audit rows of the name: %q", n)
	}
	refused("no session, setting", codes.Unauthenticated, "", func() error {
		return second(svc.SaveTimetableSettings(context.Background(), &epochsv1.SaveTimetableSettingsRequest{IdempotencyKey: key()}))
	})
}
