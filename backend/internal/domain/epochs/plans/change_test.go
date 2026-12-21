package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Changing a released offering that has enrolments (slice 2D.2; UJ-14.E12, E13, UJ-17.S47) against a clone of
// the fixtures: the families, the coaches and the teachers are told once each, a double booking is counted
// before saving, a maximum below the confirmed students is held back until a reason is given, and a hand-over
// to another teacher.

func (w *decideWorld) fields() *epochsv1.OfferingFields {
	w.t.Helper()
	got, err := w.off.GetOffering(w.as(w.admin), &epochsv1.GetOfferingRequest{OfferingId: w.offering})
	if err != nil {
		w.t.Fatal(err)
	}
	return proto.Clone(got.Offering.Fields).(*epochsv1.OfferingFields)
}

func (w *decideWorld) update(who string, req *epochsv1.UpdateOfferingRequest) (*epochsv1.UpdateOfferingResponse, error) {
	req.IdempotencyKey, req.OfferingId = key(), w.offering
	return w.off.UpdateOffering(w.as(who), req)
}

// told lists the accounts with a notice of the kind, each with the number of notices.
func (w *decideWorld) told(kind string) map[string]int {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT user_id::text, count(*)::integer FROM notifications WHERE kind = $1 GROUP BY user_id`, kind)
	if err != nil {
		w.t.Fatal(err)
	}
	type count struct {
		id string
		n  int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c count, err error) { return c, r.Scan(&c.id, &c.n) })
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]int{}
	for _, x := range list {
		out[x.id] = x.n
	}
	return out
}

// circle lists the accounts that belong to the students of the accounts: the student, the guardians with custody
// or academic view and the coach.
func (w *decideWorld) circle(students ...string) map[string]bool {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `
		SELECT DISTINCT x.u FROM (
		    SELECT s.user_id::text AS u FROM students s WHERE s.user_id = ANY($1::uuid[])
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            JOIN students s ON s.student_id = sg.student_id
		            WHERE s.user_id = ANY($1::uuid[]) AND upper_inf(sg.valid_period) AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		    UNION ALL SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se
		            JOIN classes c ON c.class_id = se.class_id JOIN students s ON s.student_id = se.student_id WHERE s.user_id = ANY($1::uuid[])) x
		JOIN users ON users.user_id::text = x.u WHERE users.status <> 'NOT_INVITED'`, students)
	if err != nil {
		w.t.Fatal(err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]bool{}
	for _, u := range list {
		out[u] = true
	}
	return out
}

func TestChangeReleasedOffering(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	people := w.students(3)
	for _, u := range people {
		if got, err := w.enrol(w.as(u), w.offering, ""); err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
			t.Fatalf("enrol: %v %v", got, err)
		}
	}
	// The first student also holds Theater on Thursday in the window Töpfern is about to move to.
	theater := w.offer("Theater", 4, 3, 3, 0, true)
	if _, err := w.enrol(w.as(people[0]), theater, ""); err != nil {
		t.Fatal(err)
	}
	thursday := w.fields()
	thursday.Weekday, thursday.FirstWindow, thursday.LastWindow = 4, 3, 3

	// Denied: a teacher of another offering, a teacher handing it over, a message that is too long.
	if _, err := w.update(w.outsider, &epochsv1.UpdateOfferingRequest{Fields: thursday}); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher of another offering: %v", err)
	}
	if _, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: thursday, TeacherId: w.outsider}); code(err) != codes.PermissionDenied {
		t.Fatalf("a teacher hands it over: %v", err)
	}
	if _, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: thursday, Message: strings.Repeat("x", 201)}); code(err) != codes.InvalidArgument {
		t.Fatalf("a long message: %v", err)
	}

	// The preview names the effect and writes nothing.
	row := func() int64 {
		var v int64
		if err := w.pool.QueryRow(context.Background(), `SELECT row_version FROM module_offerings WHERE offering_id = $1::uuid`, w.offering).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	was := row()
	preview, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: thursday, Preview: true})
	if err != nil || preview.Effect == nil || preview.Effect.Enrolments != 3 || preview.Effect.Confirmed != 3 || !preview.Effect.Notifies || preview.Effect.ClashPlans != 1 {
		t.Fatalf("the preview: %v %v", preview, err)
	}
	if row() != was || len(w.told(offerings.KindOfferingChanged)) != 0 || w.auditRows("OFFERING_CHANGED") != 0 {
		t.Fatal("a preview wrote something")
	}

	// UJ-14.E12: the teacher moves it with a message: no reason, one audit row, and the three groups are told once each.
	moved, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: thursday, Message: " Der Werkraum ist am Dienstag besetzt. "})
	if err != nil || moved.Offering.Fields.Weekday != 4 || len(moved.Warnings) != 0 || moved.Effect.ClashPlans != 1 {
		t.Fatalf("moved: %v %v", moved, err)
	}
	got := w.told(offerings.KindOfferingChanged)
	want := w.circle(people...)
	if len(got) != len(want) {
		t.Fatalf("told %v, want the circle %v", got, want)
	}
	for u := range want {
		if got[u] != 1 {
			t.Errorf("%s got %d notices, want 1", u, got[u])
		}
	}
	if got[w.coach] != 1 {
		t.Errorf("the coach got %d notices", got[w.coach])
	}
	guardians := 0
	for u := range want {
		if u != w.coach && !slices.Contains(people, u) {
			guardians++
		}
	}
	if guardians == 0 {
		t.Fatal("the fixture has no guardian to tell")
	}
	if got[w.teacher] != 0 {
		t.Error("the teacher who made the change is told")
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND related_id = $2::uuid AND actor_user_id = $3::uuid`,
		offerings.KindOfferingChanged, w.offering, w.teacher); n != len(want) {
		t.Errorf("%d notices name the offering and the teacher", n)
	}
	// The text: the old and the new time and the message.
	var payload []byte
	if err := w.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingChanged, people[1]).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	params, err := notify.ParseParams(payload)
	if err != nil {
		t.Fatal(err)
	}
	shown := offerings.Renderers()[offerings.KindOfferingChanged].Render(i18n.DeCH, notify.View{Kind: offerings.KindOfferingChanged, Params: params})
	if !strings.HasPrefix(shown.What, "«Töpfern» wurde geändert: Zeit Di ") || !strings.Contains(shown.What, " → Do ") ||
		!strings.HasSuffix(shown.What, " «Der Werkraum ist am Dienstag besetzt.»") || shown.Topic != "Plan geändert" {
		t.Errorf("the text: %+v", shown)
	}
	if w.auditRows("OFFERING_CHANGED") != 1 || w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND NOT override AND before_value LIKE 'time=2 %' AND after_value LIKE 'time=4 %'`) != 1 {
		t.Fatal("the audit row of the move")
	}
	// The student with Theater keeps both enrolments: a warning, never a block.
	for _, o := range []string{theater, w.offering} {
		if st, _ := w.status(people[0], o); st != "CONFIRMED" {
			t.Fatalf("%s: %s", o, st)
		}
	}

	// A change of the topic alone tells nobody and writes no audit row.
	topic := w.fields()
	topic.Topic = "Glasuren"
	if _, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: topic}); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, offerings.KindOfferingChanged); n != len(want) || w.auditRows("OFFERING_CHANGED") != 1 {
		t.Fatalf("a topic tells nobody: %d notices, %d audit rows", n, w.auditRows("OFFERING_CHANGED"))
	}

	// UJ-14.E13: a maximum below the 3 confirmed students is held back without a reason.
	low := w.fields()
	low.MaxParticipants = 2
	held, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: low})
	if err != nil || len(held.Warnings) != 1 || held.Warnings[0] != offerings.WarningCapacity || held.Effect.Confirmed != 3 || held.Offering.Fields.MaxParticipants != 0 {
		t.Fatalf("held back: %v %v", held, err)
	}
	if w.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND max_participants IS NULL AND override_reason IS NULL`, w.offering) != 1 {
		t.Fatal("a held-back change was written")
	}
	// With the reason it is saved, marked and audited; nobody loses the place and nobody is told.
	saved, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: low, OverrideReason: "Nur zwei Töpferscheiben"})
	if err != nil || len(saved.Warnings) != 0 || saved.Offering.Fields.MaxParticipants != 2 || !saved.Offering.Overridden {
		t.Fatalf("saved over the maximum: %v %v", saved, err)
	}
	for _, u := range people {
		if st, _ := w.status(u, w.offering); st != "CONFIRMED" {
			t.Errorf("%s lost the place: %s", u, st)
		}
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, offerings.KindOfferingChanged); n != len(want) {
		t.Errorf("the maximum told %d people more", n-len(want))
	}
	if w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND override AND reason = 'Nur zwei Töpferscheiben' AND before_value = 'max=' AND after_value = 'max=2'`) != 1 {
		t.Fatal("the audit row of the override")
	}
	// A further change with the same maximum needs no reason again.
	again := w.fields()
	again.Topic = "Engoben"
	if r, err := w.update(w.teacher, &epochsv1.UpdateOfferingRequest{Fields: again}); err != nil || len(r.Warnings) != 0 {
		t.Fatalf("the maximum stays: %v %v", r, err)
	}

	// UJ-17.S47: the school admin hands it to another teacher and sets a room: the families are told again,
	// the former and the new lead each get the notice of that, and the admin none.
	handed := w.fields()
	handed.RoomId = w.id(`SELECT room_id::text FROM rooms ORDER BY name LIMIT 1`)
	before := w.told(offerings.KindOfferingChanged)
	if _, err := w.update(w.admin, &epochsv1.UpdateOfferingRequest{Fields: handed, TeacherId: w.outsider}); err != nil {
		t.Fatal(err)
	}
	after := w.told(offerings.KindOfferingChanged)
	for u := range want {
		if after[u] != before[u]+1 {
			t.Errorf("%s: %d notices after the hand-over, %d before", u, after[u], before[u])
		}
	}
	if after[w.teacher] != 0 || after[w.outsider] != 0 || after[w.admin] != 0 {
		t.Errorf("the lead teachers and the actor get no change notice: %v", after)
	}
	if w.notices(w.teacher, offerings.KindTeacherRemoved) != 1 || w.notices(w.outsider, offerings.KindTeacherAdded) != 1 {
		t.Error("the former and the new teacher are told once each")
	}
	if w.count(`SELECT count(*) FROM module_offering_teachers WHERE offering_id = $1::uuid AND lead AND user_id = $2::uuid`, w.offering, w.outsider) != 1 ||
		w.count(`SELECT count(*) FROM module_offering_teachers WHERE offering_id = $1::uuid`, w.offering) != 1 {
		t.Fatal("the new lead teacher is the only one")
	}
	// An account that is no teacher is refused.
	if _, err := w.update(w.admin, &epochsv1.UpdateOfferingRequest{Fields: handed, TeacherId: w.studentUser}); code(err) != codes.InvalidArgument {
		t.Fatalf("a student as teacher: %v", err)
	}
}
