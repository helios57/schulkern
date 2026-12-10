package offerings_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Changing a released offering (slice 2D.2; UJ-14.E12, E13, UJ-17.S47): the effect, the maximum below the
// confirmed students, the hand-over to another lead teacher, the notices and their texts in every locale.

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

// enrol puts a student of the roster into the offering with a status, on her plan of the epoch.
func (s *site) enrol(student, epoch, offering, status string) {
	s.t.Helper()
	s.exec(`INSERT INTO epoch_plans (student_id, epoch_id, target_min_ws, target_max_ws, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 22, 24, '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z') ON CONFLICT DO NOTHING`, student, epoch)
	s.exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, created_at, updated_at)
		SELECT plan_id, $3::uuid, $4, false, '2026-10-01T10:00:00Z'::timestamptz, '2026-10-01T10:00:00Z'::timestamptz
		FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid`, student, epoch, offering, status)
}

// students lists the first n students of the roster by ID.
func (s *site) students(n int) []string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT student_id::text FROM students ORDER BY student_id LIMIT $1`, n)
	if err != nil {
		s.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(out) != n {
		s.t.Fatalf("%d students: %v", len(out), err)
	}
	return out
}

func TestOfferings_changeReleased(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	lead := s.as(teacher)
	other := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher)
	third := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher, other)
	made, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher,
		Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 2, FirstWindow: 4, LastWindow: 4}})
	if err != nil {
		t.Fatal(err)
	}
	id := made.Offering.Id
	fields := func() *epochsv1.OfferingFields {
		got, err := s.svc.GetOffering(karin, &epochsv1.GetOfferingRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		return proto.Clone(got.Offering.Fields).(*epochsv1.OfferingFields)
	}
	update := func(ctx context.Context, f *epochsv1.OfferingFields, mod func(*epochsv1.UpdateOfferingRequest)) (*epochsv1.UpdateOfferingResponse, error) {
		req := &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: f}
		if mod != nil {
			mod(req)
		}
		return s.svc.UpdateOffering(ctx, req)
	}

	// A draft changes without a notice or an audit row; a preview of a draft writes nothing.
	draft := fields()
	draft.Weekday = 1
	if r, err := update(lead, draft, func(r *epochsv1.UpdateOfferingRequest) { r.Preview = true }); err != nil || r.Effect != nil || r.Offering.Fields.Weekday != 2 {
		t.Fatalf("a preview of a draft: %v %v", r, err)
	}
	if r, err := update(lead, draft, nil); err != nil || r.Effect != nil || r.Offering.Fields.Weekday != 1 {
		t.Fatalf("a draft: %v %v", r, err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, offerings.KindOfferingChanged) != 0 || s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED'`) != 0 {
		t.Fatal("a draft told people or was audited")
	}
	s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, id)

	// Three students: two confirmed, one waiting for the draw; the first also holds another choice and a self module.
	students := s.students(3)
	s.enrol(students[0], epoch2, id, "CONFIRMED")
	s.enrol(students[1], epoch2, id, "CONFIRMED")
	s.enrol(students[2], epoch2, id, "REQUESTED")
	busy, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: other,
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = 'Theater'`),
		Fields:   &epochsv1.OfferingFields{EpochId: epoch2, Weekday: 4, FirstWindow: 4, LastWindow: 4}})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, busy.Offering.Id)
	s.enrol(students[0], epoch2, busy.Offering.Id, "CONFIRMED")
	s.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, state, submitted_at, decided_at, created_at, updated_at)
		SELECT student_id, $2::uuid, 'Kurzfilm', 2, 4, 4, 'APPROVED', '2026-10-01T10:00:00Z', '2026-10-02T10:00:00Z', '2026-10-01T10:00:00Z', '2026-10-01T10:00:00Z'
		FROM students WHERE student_id = $1::uuid`, students[1], epoch2)

	thursday := fields()
	thursday.Weekday, thursday.FirstWindow, thursday.LastWindow = 4, 4, 4
	preview, err := update(lead, thursday, func(r *epochsv1.UpdateOfferingRequest) { r.Preview = true })
	if err != nil || preview.Effect.Enrolments != 3 || preview.Effect.Confirmed != 2 || !preview.Effect.Notifies || preview.Effect.ClashPlans != 2 {
		t.Fatalf("the preview: %v %v", preview, err)
	}
	// The preview wrote nothing: neither the offering, nor a notice, nor an audit row, nor a stored key.
	if s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND weekday = 1`, id) != 1 || s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, offerings.KindOfferingChanged) != 0 {
		t.Fatal("a preview wrote something")
	}

	// Denied and invalid input.
	pupil := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	for name, c := range map[string]struct {
		ctx  context.Context
		want codes.Code
		mod  func(*epochsv1.UpdateOfferingRequest)
	}{
		"a long message":     {lead, codes.InvalidArgument, func(r *epochsv1.UpdateOfferingRequest) { r.Message = strings.Repeat("x", 201) }},
		"a long reason":      {lead, codes.InvalidArgument, func(r *epochsv1.UpdateOfferingRequest) { r.OverrideReason = strings.Repeat("x", 501) }},
		"a teacher hands it": {lead, codes.PermissionDenied, func(r *epochsv1.UpdateOfferingRequest) { r.TeacherId = other }},
		"a bad teacher":      {karin, codes.InvalidArgument, func(r *epochsv1.UpdateOfferingRequest) { r.TeacherId = "x" }},
		"no teacher":         {karin, codes.InvalidArgument, func(r *epochsv1.UpdateOfferingRequest) { r.TeacherId = pupil }},
		"another teacher":    {s.as(other), codes.PermissionDenied, nil},
	} {
		if _, err := update(c.ctx, thursday, c.mod); code(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The move: with a message, the circle of the three students and the teachers who stay; nobody twice.
	moved, err := update(lead, thursday, func(r *epochsv1.UpdateOfferingRequest) { r.Message = " Werkraum besetzt " })
	if err != nil || moved.Effect.ClashPlans != 2 || len(moved.Warnings) != 0 {
		t.Fatalf("moved: %v %v", moved, err)
	}
	perUser := s.count(`SELECT max(n) FROM (SELECT count(*) AS n FROM notifications WHERE kind = $1 GROUP BY user_id) x`, offerings.KindOfferingChanged)
	if perUser != 1 || s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingChanged, teacher) != 0 {
		t.Fatalf("one notice each, none for the lead teacher who acted: %d", perUser)
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND NOT override AND before_value LIKE 'time=1 %' AND after_value LIKE 'time=4 %'`) != 1 {
		t.Fatal("the audit row")
	}
	// The same change by the school admin tells the lead teacher too (she stays on the offering).
	back := fields()
	back.Weekday = 1
	if _, err := update(karin, back, nil); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingChanged, teacher) != 1 {
		t.Fatal("the lead teacher is told of a change by the school admin")
	}

	// The maximum: below the 2 confirmed students it is held back without a reason, saved with one; a request
	// for the same maximum later needs no reason again; the preview shows the warning too.
	low := fields()
	low.MaxParticipants = 1
	held, err := update(lead, low, nil)
	if err != nil || len(held.Warnings) != 1 || held.Warnings[0] != offerings.WarningCapacity || held.Offering.Fields.MaxParticipants != 0 {
		t.Fatalf("held: %v %v", held, err)
	}
	if p, err := update(lead, low, func(r *epochsv1.UpdateOfferingRequest) { r.Preview, r.OverrideReason = true, "x" }); err != nil || len(p.Warnings) != 1 {
		t.Fatalf("the preview with a reason: %v %v", p, err)
	}
	saved, err := update(lead, low, func(r *epochsv1.UpdateOfferingRequest) { r.OverrideReason = " Nur eine Scheibe " })
	if err != nil || len(saved.Warnings) != 0 || !saved.Offering.Overridden || saved.Offering.Fields.MaxParticipants != 1 {
		t.Fatalf("saved over the maximum: %v %v", saved, err)
	}
	if s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND override AND reason = 'Nur eine Scheibe' AND before_value = 'max=' AND after_value = 'max=1'`) != 1 {
		t.Fatal("the audit row of the override")
	}
	topic := fields()
	topic.Topic = "Glasuren"
	if r, err := update(lead, topic, nil); err != nil || len(r.Warnings) != 0 || r.Effect.Notifies {
		t.Fatalf("the topic: %v %v", r, err)
	}
	// Raising it above the confirmed students needs no reason.
	if r, err := update(lead, func() *epochsv1.OfferingFields { f := fields(); f.MaxParticipants = 5; return f }(), nil); err != nil || len(r.Warnings) != 0 {
		t.Fatalf("raised: %v %v", r, err)
	}
	// The override ends with the maximum below the confirmed students; its audit row stays.
	if s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND override_reason IS NULL AND override_by IS NULL AND override_at IS NULL`, id) != 1 ||
		s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND override AND reason = 'Nur eine Scheibe'`) != 1 {
		t.Fatal("the override of the maximum did not end with it")
	}

	// The hand-over: the second teacher becomes the lead teacher, the former lead leaves; a teacher who already
	// leads changes nothing; an old lead who becomes the second teacher is told once.
	withSecond := fields()
	withSecond.SecondTeacherId = other
	if _, err := update(lead, withSecond, nil); err != nil {
		t.Fatal(err)
	}
	same := fields()
	if _, err := update(karin, same, func(r *epochsv1.UpdateOfferingRequest) { r.TeacherId = teacher }); err != nil {
		t.Fatalf("the lead teacher again: %v", err)
	}
	if _, err := update(karin, fields(), func(r *epochsv1.UpdateOfferingRequest) { r.TeacherId = other }); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM module_offering_teachers WHERE offering_id = $1::uuid AND ((lead AND user_id = $2::uuid) OR (NOT lead))`, id, other) != 1 ||
		s.count(`SELECT count(*) FROM module_offering_teachers WHERE offering_id = $1::uuid`, id) != 1 {
		t.Fatal("the second teacher leads alone now")
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindTeacherRemoved, teacher) != 1 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindTeacherAdded, other) != 1 {
		t.Fatal("the former lead is told she left, the new lead was the second teacher and is not told again")
	}
	// The former lead comes back as the second teacher: one notice of that, none of the removal.
	swapped := fields()
	swapped.SecondTeacherId = teacher
	if _, err := update(karin, swapped, func(r *epochsv1.UpdateOfferingRequest) { r.TeacherId = third }); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindTeacherAdded, teacher) != 1 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindTeacherRemoved, other) != 1 {
		t.Fatal("the teachers of the second hand-over")
	}
}

// A teacher who is added or removed and also coaches an enrolled student gets the notice of that, not a second one
// of the change; a draft hand-over tells both teachers too.
func TestOfferings_changeOnePerPerson(t *testing.T) {
	s := newSite(t)
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	epoch2 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	other := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id <> $2::uuid ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher)
	third := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND user_id NOT IN ($2::uuid, $3::uuid) ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher, other)
	create := func(day int32) string {
		made, err := s.svc.CreateOffering(karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher,
			Fields: &epochsv1.OfferingFields{EpochId: epoch2, Weekday: day, FirstWindow: 4, LastWindow: 4}})
		if err != nil {
			t.Fatal(err)
		}
		return made.Offering.Id
	}
	handOver := func(id, to, second string) {
		t.Helper()
		got, err := s.svc.GetOffering(karin, &epochsv1.GetOfferingRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		f := proto.Clone(got.Offering.Fields).(*epochsv1.OfferingFields)
		f.SecondTeacherId = second
		if _, err := s.svc.UpdateOffering(karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: id, Fields: f, TeacherId: to}); err != nil {
			t.Fatal(err)
		}
	}
	about := func(id, kind, user string) int {
		return s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND related_id = $3::uuid`, kind, user, id)
	}

	// A draft: the former and the new lead teacher are told.
	draft := create(4)
	handOver(draft, other, "")
	if about(draft, offerings.KindTeacherRemoved, teacher) != 1 || about(draft, offerings.KindTeacherAdded, other) != 1 {
		t.Fatal("a hand-over of a draft tells both teachers")
	}

	// Released with two students whose coaches are the teachers who come and go.
	id := create(2)
	s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, id)
	students := s.students(2)
	s.enrol(students[0], epoch2, id, "CONFIRMED")
	s.enrol(students[1], epoch2, id, "CONFIRMED")
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, students[0], other)
	s.exec(`UPDATE student_enrollments SET coach_user_id = $2::uuid WHERE student_id = $1::uuid`, students[1], teacher)
	handOver(id, other, "")
	for _, c := range []struct {
		user, kind string
	}{{teacher, offerings.KindTeacherRemoved}, {other, offerings.KindTeacherAdded}} {
		if about(id, c.kind, c.user) != 1 || about(id, offerings.KindOfferingChanged, c.user) != 0 {
			t.Fatalf("one notice for %s: the teacher notice, not the change as well", c.kind)
		}
	}
	// The lead teacher who becomes the second teacher (and coaches a student) is told of that only.
	handOver(id, third, other)
	if about(id, offerings.KindTeacherAdded, other) != 2 || about(id, offerings.KindOfferingChanged, other) != 0 {
		t.Fatal("the former lead who stays as the second teacher gets one notice")
	}
}

// The texts of the notice in every locale, with an unknown line and the fallback of a time.
func TestOfferings_changeRenderers(t *testing.T) {
	render := offerings.Renderers()[offerings.KindOfferingChanged].Render
	lines := strings.Join([]string{
		strings.Join([]string{"time", "2 13:30 15:45", ""}, "\x1f"),
		strings.Join([]string{"room", "Aula", ""}, "\x1f"),
		strings.Join([]string{"teachers", "Ruth Ammann", "Petra Lang"}, "\x1f"),
		"unknown\x1fa\x1fb", "broken",
	}, "\n")
	want := map[i18n.Locale]string{
		i18n.DeCH: "«Töpfern» wurde geändert: Zeit Di 13:30–15:45 → ohne feste Zeit; Raum Aula → kein Raum; Lehrperson Ruth Ammann → Petra Lang «Danke»",
		i18n.FrCH: "« Töpfern » a été modifiée : horaire ma 13:30–15:45 → sans horaire fixe; salle Aula → pas de salle; enseignant·e Ruth Ammann → Petra Lang «Danke»",
		i18n.ItCH: "«Töpfern» è stata modificata: orario ma 13:30–15:45 → senza orario fisso; aula Aula → nessuna aula; docente Ruth Ammann → Petra Lang «Danke»",
		i18n.En:   "“Töpfern” was changed: time Tue 13:30–15:45 → no fixed time; room Aula → no room; teacher Ruth Ammann → Petra Lang «Danke»",
	}
	for l, text := range want {
		got := render(l, notify.View{Params: notify.Params{Before: "Töpfern", After: lines, Message: "Danke"}})
		if got.What != text || got.Topic == "" || got.Link != "/" {
			t.Errorf("%s: %+v", l, got)
		}
	}
	if got := render("xx", notify.View{Params: notify.Params{Before: "T", After: "time\x1f9 a b\x1f"}}); !strings.Contains(got.What, "ohne feste Zeit") {
		t.Errorf("a locale without texts and a bad weekday: %q", got.What)
	}
}
