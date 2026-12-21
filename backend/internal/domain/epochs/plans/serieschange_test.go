package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func (w *placesWorld) save(whole bool, anchor string, others ...string) error {
	_, err := w.off.SaveOfferingSeries(w.admin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: anchor, LinkedOfferingIds: others, WholeYear: whole})
	return err
}

func (w *placesWorld) told(kind, user string) int {
	return w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, kind, user)
}

func (w *placesWorld) coachOf(student string) string {
	return w.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
}

func (w *placesWorld) guardianOf(student string) string {
	return w.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL AND (sg.custody OR sg.academic_view) AND NOT sg.info_only ORDER BY g.user_id LIMIT 1`, student)
}

// UJ-14.S30 (Go side): the offering of a later epoch joins a whole-year series with enrolments: every student of the series is enrolled in
// it in the state of her series enrolment (a clash it causes only warns), with an audit row each; her family and coach are told once,
// the person who did it is not; a draft, another maximum, an epoch that has started and an offering with enrolments of its own are
// refused.
func TestSeriesJoin(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	// The series of Epochs 2-4 only; the offering of Epoch 5 is released on its own.
	five := w.offs[3]
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := w.enrol(w.as(w.users[0]), w.offs[0], ""); err != nil {
		t.Fatal(err)
	}
	if got := w.states(w.users[0]); !slices.Equal(got, []string{"CONFIRMED", "CONFIRMED", "CONFIRMED", "NONE"}) {
		t.Fatalf("before: %v", got)
	}
	// A clash in Epoch 5 with another choice of hers is only a warning.
	clash := w.offerInEpoch(5, "Töpfern", 2, 3, 3, 0)
	if _, err := w.enrol(w.as(w.users[0]), clash, ""); err != nil {
		t.Fatal(err)
	}
	// An epoch that is not later than the others is refused when it has started; another maximum too.
	started := w.offerInEpoch(1, "Zeichnen", 2, 3, 3, 0)
	w.clock.Set(time.Date(2026, 11, 2, 9, 0, 0, 0, clock.Zurich))
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], started); code(err) != codes.InvalidArgument || msg(err) != "series_invalid" {
		t.Fatalf("an epoch that has started: %v", err)
	}
	other := w.offerInEpoch(5, "Zeichnen", 2, 3, 3, 7)
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], other); code(err) != codes.InvalidArgument || msg(err) != "series_invalid" {
		t.Fatalf("another maximum: %v", err)
	}
	w.mustExec(`UPDATE module_offerings SET group_label = 'G1' WHERE offering_id = $1::uuid`, five)
	before := w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF'`)
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], five); err != nil {
		t.Fatal(err)
	}
	if got := w.states(w.users[0]); !slices.Equal(got, all("CONFIRMED", 4)) {
		t.Fatalf("after: %v", got)
	}
	var enteredBy, warnings string
	if err := w.pool.QueryRow(context.Background(), `SELECT coalesce(en.entered_by::text, ''), array_to_string(en.warnings, ',') FROM enrolments en JOIN epoch_plans p USING (plan_id)
		JOIN students s ON s.student_id = p.student_id WHERE s.user_id = $1::uuid AND en.offering_id = $2::uuid`, w.users[0], five).Scan(&enteredBy, &warnings); err != nil {
		t.Fatal(err)
	}
	adminID := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	if enteredBy != adminID || !strings.Contains(warnings, plans.WarnClash) {
		t.Errorf("entered by %s with the warnings %q", enteredBy, warnings)
	}
	if n := w.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'ENROLLED_ON_BEHALF'`) - before; n != 1 {
		t.Errorf("%d audit rows for the enrolment", n)
	}
	for who, user := range map[string]string{"student": w.users[0], "guardian": w.guardianOf(w.students[0]), "coach": w.coachOf(w.students[0])} {
		if n := w.told(plans.KindSeriesAdded, user); n != 1 {
			t.Errorf("%s was told %d times", who, n)
		}
	}
	if n := w.told(plans.KindSeriesAdded, adminID); n != 0 {
		t.Errorf("the one who did it was told %d times", n)
	}
	// Saved as it was: nothing more happens.
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], five); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindSeriesAdded); n != 3 {
		t.Errorf("%d notices", n)
	}
}

// UJ-14.S30 (Go side): a student on the waitlist of a series with a maximum is on it in the offering that joins, at her place; one whose
// enrolments all wait as PENDING stays out (TestSeriesJoin_pendingStudentStaysOut).
func TestSeriesJoin_places(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.save(true, w.offs[0], w.offs[1]); err != nil {
		t.Fatal(err)
	}
	// Nobody is enrolled yet: an epoch joins and leaves without enrolling or telling anyone.
	for _, linked := range [][]string{{w.offs[1], w.offs[2]}, {w.offs[1]}} {
		if err := w.save(true, w.offs[0], linked...); err != nil {
			t.Fatal(err)
		}
	}
	if w.count(`SELECT count(*) FROM notifications WHERE kind IN ($1, $2, $3)`, plans.KindSeriesAdded, plans.KindSeriesLoosened, plans.KindSeriesLoosenedStaff) != 0 {
		t.Fatal("somebody was told of a change nobody is enrolled in")
	}
	if err := w.setMax(w.offs[0], 1); err != nil {
		t.Fatal(err)
	}
	for _, u := range w.users[:2] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	w.drawAt(2)
	order := plans.Lottery(w.epochSeed(2), w.offs[0], w.students[:2])
	first, second := w.users[slices.Index(w.students, order[0])], w.users[slices.Index(w.students, order[1])]
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
		t.Fatal(err)
	}
	if a, b := w.states(first), w.states(second); !slices.Equal(a, []string{"CONFIRMED", "CONFIRMED", "CONFIRMED", "NONE"}) || !slices.Equal(b, []string{"WAITLISTED", "WAITLISTED", "WAITLISTED", "NONE"}) {
		t.Fatalf("the joined offering: %v %v", a, b)
	}
	if _, p1 := w.statusOr(second, w.offs[1]); true {
		if _, p2 := w.statusOr(second, w.offs[2]); p1 != p2 || p1 == 0 {
			t.Errorf("the waitlist place %d and %d", p1, p2)
		}
	}
	if got := w.count(`SELECT max_participants FROM module_offerings WHERE offering_id = $1::uuid`, w.offs[2]); got != 1 {
		t.Errorf("the joined offering took the maximum %d", got)
	}
}

// UJ-14.E27 (Go side): clearing the mark, removing an offering and dissolving a whole-year series with enrolments keep every enrolment as
// a plain one and tell the students' families and coaches and the teachers once each, never the one who did it; the family can remove
// a single epoch again.
func TestSeriesLoosened(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	student, user := w.students[0], w.users[0]
	if _, err := w.enrol(w.as(user), w.offs[0], ""); err != nil {
		t.Fatal(err)
	}
	teacher := w.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`)
	adminID := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	// The coach of the student teaches in the series too: she is told once, as her coach.
	w.mustExec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, w.offs[0], w.coachOf(student))
	// One offering leaves: Epoch 3 is no longer in the series; its enrolment stays.
	if err := w.save(true, w.offs[0], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if got := w.states(user); !slices.Equal(got, all("CONFIRMED", 4)) {
		t.Fatalf("after one left: %v", got)
	}
	if n := w.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND series_id IS NULL`, w.offs[1]); n != 1 {
		t.Fatal("it did not leave")
	}
	for who, u := range map[string]string{"student": user, "guardian": w.guardianOf(student), "coach": w.coachOf(student)} {
		if n := w.told(plans.KindSeriesLoosened, u); n != 1 {
			t.Errorf("%s was told %d times after one left", who, n)
		}
	}
	if n := w.told(plans.KindSeriesLoosenedStaff, teacher); n != 1 {
		t.Errorf("the teacher was told %d times", n)
	}
	// The family removes the epoch that left on her own.
	enrolment := w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, student, w.offs[1])
	if err := w.withdrawErr(w.as(user), enrolment); err != nil {
		t.Fatalf("withdraw of the epoch that left: %v", err)
	}
	// The mark is cleared: the enrolments stay.
	if err := w.save(false, w.offs[0], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if got := w.states(user); !slices.Equal(got, []string{"CONFIRMED", "CANCELLED", "CONFIRMED", "CONFIRMED"}) {
		t.Fatalf("after the mark was cleared: %v", got)
	}
	if n := w.told(plans.KindSeriesLoosened, user); n != 2 {
		t.Errorf("the student was told %d times", n)
	}
	if n := w.told(plans.KindSeriesLoosened, adminID); n != 0 {
		t.Errorf("the one who did it was told %d times", n)
	}
	// Marked again (nobody is enrolled in the others... she is): refused; dissolving tells everyone again, the series is gone.
	if err := w.save(true, w.offs[0], w.offs[2], w.offs[3]); code(err) != codes.FailedPrecondition || msg(err) != "series_has_enrolments" {
		t.Errorf("marking with enrolments: %v", err)
	}
	if _, err := w.off.DissolveOfferingSeries(w.admin, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: w.offs[0]}); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM offering_series`) != 0 {
		t.Fatal("the series was not dissolved")
	}
	if got := w.states(user); !slices.Equal(got, []string{"CONFIRMED", "CANCELLED", "CONFIRMED", "CONFIRMED"}) {
		t.Fatalf("after the dissolve: %v", got)
	}
	// An ordinary series that is dissolved tells nobody.
	if n := w.told(plans.KindSeriesLoosened, w.coachOf(student)); n != 2 {
		t.Errorf("the coach was told %d times over two changes", n)
	}
}

// UJ-14.E28 (Go side): an offering leaves a series with a maximum before the series' draw: its requests go to the draw of its own epoch,
// due at once when that window has closed; the maximum and the other epochs stay; taking the maximum away confirms every request.
func TestSeriesLoosened_requestsGoToTheEpoch(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[0], 1); err != nil {
		t.Fatal(err)
	}
	for _, u := range w.users[:2] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	// The windows of Epochs 2 and 3 have closed without the draw jobs having run.
	w.clock.Set(time.Date(2026, 12, 20, 9, 0, 0, 0, clock.Zurich))
	jobs := w.count(`SELECT count(*) FROM background_jobs WHERE kind = 'epochs.draw'`)
	if err := w.save(true, w.offs[0], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM background_jobs WHERE kind = 'epochs.draw'`) - jobs; n != 1 {
		t.Fatalf("%d draws queued", n)
	}
	if got := w.states(w.users[0]); !slices.Equal(got, all("REQUESTED", 4)) {
		t.Fatalf("the requests: %v", got)
	}
	// The draw of its own epoch at its close places them in that offering alone.
	w.drawAt(3)
	if n := w.count(`SELECT count(*) FROM draw_runs WHERE offering_id = $1::uuid AND series_id IS NULL`, w.offs[1]); n != 1 {
		t.Fatalf("the epoch's draw: %d", n)
	}
	a, b := w.states(w.users[0]), w.states(w.users[1])
	if a[1] == "REQUESTED" || b[1] == "REQUESTED" || a[0] != "REQUESTED" {
		t.Fatalf("the draw of the epoch: %v %v", a, b)
	}
	// No maximum any more: the requests of the series are confirmed.
	if err := w.setMax(w.offs[0], 0); err != nil {
		t.Fatal(err)
	}
	if got := w.states(w.users[0]); got[0] != "CONFIRMED" || got[2] != "CONFIRMED" || got[3] != "CONFIRMED" {
		t.Fatalf("without a maximum: %v", got)
	}
}

// UJ-14.E28 (Go side): a maximum set when every window of the series' epochs has closed needs no draw: the places are settled at once, the
// confirmed enrolments stay (also above the maximum, with a reason), and a new enrolment waits at the end of the waitlist in every epoch
// that has not ended.
func TestSeriesMaxAfterTheWindows(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	w.clock.Set(time.Date(2027, 4, 19, 9, 0, 0, 0, clock.Zurich))
	got, err := w.off.GetOffering(w.admin, &epochsv1.GetOfferingRequest{OfferingId: w.offs[2]})
	if err != nil {
		t.Fatal(err)
	}
	f := got.Offering.Fields
	f.MaxParticipants = 2
	held, err := w.off.UpdateOffering(w.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: w.offs[2], Fields: f})
	if err != nil || len(held.Warnings) != 1 {
		t.Fatalf("the capacity warning: %v %v", held, err)
	}
	if _, err := w.off.UpdateOffering(w.admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: w.offs[2], Fields: f, OverrideReason: "Raum"}); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM offering_series WHERE settled_at IS NOT NULL`) != 1 {
		t.Fatal("not settled at once")
	}
	for _, u := range w.users[:3] {
		if got := w.states(u); !slices.Equal(got, all("CONFIRMED", 4)) {
			t.Fatalf("a confirmed enrolment changed: %v", got)
		}
	}
	// The coach enters a fourth student and accepts: Epochs 4 and 5 have not ended; Epochs 2 and 3 are over for her.
	coach := w.as(w.coachOf(w.students[3]))
	if _, err := w.svc.Enrol(coach, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: w.offs[3], StudentId: w.students[3]}); err != nil {
		t.Fatal(err)
	}
	if got := w.states(w.users[3]); !slices.Equal(got, []string{"NONE", "NONE", "WAITLISTED", "WAITLISTED"}) {
		t.Fatalf("after the windows: %v", got)
	}
	// Nobody queued a draw for the series.
	if w.count(`SELECT count(*) FROM offering_series WHERE max_set_at IS NOT NULL AND settled_at IS NULL`) != 0 {
		t.Fatal("a draw is due")
	}
}

// UJ-15.S43 UJ-14.S30 UJ-14.E27 (Go side): the texts of the notices of a whole-year series, with and without the student the reader may
// see.
func TestSeriesNotices_texts(t *testing.T) {
	t.Parallel()
	r := plans.DrawRenderers()
	student := func(own bool) *notify.Student {
		return &notify.Student{FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: own, Guardian: !own}}
	}
	want := map[string]struct {
		params notify.Params
		text   string
	}{
		plans.KindSeriesAdded:        {notify.Params{Before: "Theater", After: "5", Subject: "4 13:30 15:45"}, "«Theater» geht weiter: Nora ist auch in Epoche 5 eingeschrieben (Do 13:30–15:45)."},
		plans.KindSeriesEpochRemoved: {notify.Params{Message: "Lukas Meier", Before: "4", After: "Theater", Subject: "Klassenlager in Epoche 4"}, "Lukas Meier hat Nora für Epoche 4 von «Theater» abgemeldet: Klassenlager in Epoche 4"},
		plans.KindSeriesLoosened:     {notify.Params{Before: "Theater", After: "1–5"}, "«Theater» gilt nicht mehr nur für alle Epochen: Nora bleibt in Epoche 1–5 eingeschrieben und kann einzelne Epochen entfernen."},
	}
	for kind, c := range want {
		for _, own := range []bool{true, false} {
			if got := r[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: c.params, Student: student(own)}).What; got != c.text {
				t.Errorf("%s own=%v: %q", kind, own, got)
			}
		}
		if got := r[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: c.params}); got.Topic == "" || got.What != "" {
			t.Errorf("%s without a student: %+v", kind, got)
		}
	}
	left := r[plans.KindSeriesLoosened].Render(i18n.DeCH, notify.View{Params: notify.Params{Before: "Theater", After: "3", Subject: "left"}, Student: student(false)}).What
	if !strings.Contains(left, "Epoche 3 gehört nicht mehr zur Reihe «Theater»") {
		t.Errorf("an offering that left: %q", left)
	}
	staff := r[plans.KindSeriesLoosenedStaff].Render(i18n.DeCH, notify.View{Params: notify.Params{Before: "Theater", After: "2"}}).What
	if !strings.Contains(staff, "2 eingeschriebene Personen") {
		t.Errorf("the teachers' notice: %q", staff)
	}
	for _, l := range []i18n.Locale{i18n.FrCH, i18n.ItCH, i18n.En} {
		for kind := range want {
			if r[kind].Render(l, notify.View{Kind: kind, Params: want[kind].params, Student: student(true)}).What == "" {
				t.Errorf("%s in %s", kind, l)
			}
		}
	}
}

// UJ-15.S43 (Go side): requests that fit the places of the series are confirmed at the close without a lottery, a run or a position; a
// student whose series enrolments all wait for a decision does not join a later epoch (UJ-14.S30).
func TestSeriesDraw_requestsThatFit(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[1], 5); err != nil {
		t.Fatal(err)
	}
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	// A place freed before the draw moves nobody: the coach takes the third student out of Epoch 5.
	if _, err := w.svc.RemoveFromSeries(w.as(w.coachOf(w.students[2])), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: w.students[2],
		OfferingId: w.offs[0], FromEpochNumber: 5, OnlyThisEpoch: true, Reason: "Lager"}); err != nil {
		t.Fatal(err)
	}
	w.drawAt(2)
	if got := w.states(w.users[2]); !slices.Equal(got, []string{"CONFIRMED", "CONFIRMED", "CONFIRMED", "CANCELLED"}) {
		t.Fatalf("the student of three epochs: %v", got)
	}
	for _, u := range w.users[:2] {
		if got := w.states(u); !slices.Equal(got, all("CONFIRMED", 4)) {
			t.Fatalf("fits: %v", got)
		}
		if _, pos := w.statusOr(u, w.offs[0]); pos != 0 {
			t.Errorf("a position without a lottery: %d", pos)
		}
	}
	if w.count(`SELECT count(*) FROM draw_runs`) != 0 || w.count(`SELECT count(*) FROM offering_series WHERE settled_at IS NOT NULL`) != 1 {
		t.Fatal("a run was written, or the series is not settled")
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = 'epochs.enrolment_accepted'`); n < 2 {
		t.Errorf("the plain confirmation told %d people", n)
	}
	// The last epoch leaves the series (its enrolments end), every other enrolment of the first student waits for a decision, and the
	// epoch joins again: she stays out of it until she is accepted, the other student takes the state of her series enrolments.
	w.clock.Set(time.Date(2026, 10, 20, 9, 0, 0, 0, clock.Zurich))
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
		t.Fatal(err)
	}
	w.mustExec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = now(), cancel_reason = 'REMOVED', draw_position = NULL WHERE offering_id = $1::uuid`, w.offs[3])
	w.mustExec(`UPDATE enrolments SET status = 'PENDING', warnings = ARRAY['CLASH'] WHERE offering_id = ANY($1::uuid[]) AND plan_id IN (SELECT plan_id FROM epoch_plans WHERE student_id = $2::uuid)`,
		w.offs[:3], w.students[0])
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if a, b := w.states(w.users[0]), w.states(w.users[1]); !slices.Equal(a, []string{"PENDING", "PENDING", "PENDING", "CANCELLED"}) || !slices.Equal(b, all("CONFIRMED", 4)) {
		t.Fatalf("the joining epoch: %v %v", a, b)
	}
	// Without a maximum she stays out as well.
	if err := w.setMax(w.offs[0], 0); err != nil {
		t.Fatal(err)
	}
	w.mustExec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = now(), cancel_reason = 'REMOVED' WHERE offering_id = $1::uuid`, w.offs[3])
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
		t.Fatal(err)
	}
	w.mustExec(`UPDATE enrolments SET status = 'CANCELLED', cancelled_at = now(), cancel_reason = 'REMOVED' WHERE offering_id = $1::uuid`, w.offs[3])
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if got := w.states(w.users[0]); !slices.Equal(got, []string{"PENDING", "PENDING", "PENDING", "CANCELLED"}) {
		t.Fatalf("without a maximum: %v", got)
	}
}

// UJ-14.S30 (Go side): a student who was removed from the series from an epoch on is not enrolled in an epoch that joins later and is
// told nothing; the student who stays is.
func TestSeriesJoin_removedFromAnEpochOnStaysOut(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2]); err != nil {
		t.Fatal(err)
	}
	gone, stays := w.users[0], w.users[1]
	for _, u := range []string{gone, stays} {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.svc.RemoveFromSeries(w.as(w.coachOf(w.students[0])), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: w.students[0],
		OfferingId: w.offs[0], FromEpochNumber: 3, Reason: "Umzug"}); err != nil {
		t.Fatal(err)
	}
	if got := w.states(gone); !slices.Equal(got, []string{"CONFIRMED", "CANCELLED", "CANCELLED", "NONE"}) {
		t.Fatalf("after the removal: %v", got)
	}
	// Before the epochs started it is REMOVED, never WITHDRAWN (UJ-16.S39).
	if n := w.count(`SELECT count(*) FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id WHERE pl.student_id = $1::uuid AND en.status = 'CANCELLED' AND en.cancel_reason = 'REMOVED'`, w.students[0]); n != 2 {
		t.Fatalf("%d enrolments are REMOVED", n)
	}
	about := func() int {
		return w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, plans.KindSeriesAdded, w.students[0])
	}
	before := about()
	if err := w.save(true, w.offs[0], w.offs[1], w.offs[2], w.offs[3]); err != nil {
		t.Fatal(err)
	}
	if got := w.states(gone); !slices.Equal(got, []string{"CONFIRMED", "CANCELLED", "CANCELLED", "NONE"}) {
		t.Fatalf("she was enrolled in the joining epoch: %v", got)
	}
	if got := w.states(stays); !slices.Equal(got, []string{"CONFIRMED", "CONFIRMED", "CONFIRMED", "CONFIRMED"}) {
		t.Fatalf("the student who stays: %v", got)
	}
	if after := about(); after != before {
		t.Errorf("her family and coach were told: %d -> %d", before, after)
	}
	if n := w.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND subject_id = $2::uuid`, plans.KindSeriesAdded, w.students[1]); n == 0 {
		t.Error("the student who stays was not told")
	}
}

// UJ-14.E27 (Go side): the notice that a whole-year series was loosened gives the epochs a student stays in as a range only when they
// follow each other, else lists them.
func TestSeriesLoosened_epochsThatDoNotFollow(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	user := w.users[0]
	if _, err := w.enrol(w.as(user), w.offs[0], ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RemoveFromSeries(w.as(w.coachOf(w.students[0])), &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: w.students[0],
		OfferingId: w.offs[0], FromEpochNumber: 3, OnlyThisEpoch: true, Reason: "Lager"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.off.DissolveOfferingSeries(w.admin, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: w.offs[0]}); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := w.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid ORDER BY created_at DESC LIMIT 1`,
		plans.KindSeriesLoosened, user).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	p2, err := notify.ParseParams(payload)
	if err != nil {
		t.Fatal(err)
	}
	if p2.After != "2, 4, 5" {
		t.Fatalf("epochs that do not follow each other: %q", p2.After)
	}
}
