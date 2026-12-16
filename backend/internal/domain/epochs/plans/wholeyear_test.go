package plans_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// wholeSeries marks the offerings as a whole-year series as the school admin (anchor and the others).
func (s *site) wholeSeries(anchor string, others ...string) error {
	_, err := s.off.SaveOfferingSeries(s.schoolAdmin(), &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: anchor, LinkedOfferingIds: others, WholeYear: true})
	return err
}

func msg(err error) string { return status.Convert(err).Message() }

// UJ-14.S29 UJ-14.E29 UJ-15.S42 UJ-15.E30 UJ-16.S38 UJ-16.E31 (Go side): a whole-year series takes only released offerings without a
// maximum and no enrolments yet; one Enrol or EnrolSeries enrols in every epoch that has not ended (the closed window waits as PENDING); the
// family's and every staff Withdraw, SetAlternative and MoveEnrolment answer series_whole_year; RemoveFromSeries ends the epochs from a
// chosen one on (REMOVED before the start, WITHDRAWN in the running one) for the coach, the offering's teacher and the school admin only.
func TestWholeYearSeries(t *testing.T) {
	s := newSite(t)
	s.clock.Set(time.Date(2026, 8, 20, 9, 0, 0, 0, clock.Zurich))
	s.yearPlanning(&commonv1.LocalDate{Year: 2026, Month: 8, Day: 17})
	noraID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	guardian := s.as(s.id(`SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL AND (sg.custody OR sg.academic_view) AND NOT sg.info_only ORDER BY g.user_id LIMIT 1`, noraID))
	coachID := s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, noraID)
	coach := s.as(coachID)
	admin := s.schoolAdmin()
	secretary := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))

	// A maximum cannot join a whole-year series.
	limited, plain := s.offerInEpoch(3, "Töpfern", 2, 4, 4, 1), s.offerInEpoch(4, "Töpfern", 2, 4, 4, 0)
	if err := s.wholeSeries(plain, limited); code(err) != codes.InvalidArgument || msg(err) != "series_invalid" {
		t.Fatalf("a maximum: %v", err)
	}
	// Zeichnen in every epoch.
	one, two, three, four, five := s.offerInEpoch(1, "Zeichnen", 2, 3, 3, 0), s.offerInEpoch(2, "Zeichnen", 2, 3, 3, 0),
		s.offerInEpoch(3, "Zeichnen", 2, 3, 3, 0), s.offerInEpoch(4, "Zeichnen", 2, 3, 3, 0), s.offerInEpoch(5, "Zeichnen", 2, 3, 3, 0)
	all := []string{one, two, three, four, five}
	draft := s.offer("Zeichnen", 2, 3, 3, 0, false)
	if err := s.wholeSeries(one, draft); code(err) != codes.InvalidArgument {
		t.Fatalf("a draft: %v", err)
	}
	// A teacher marks only what she teaches; a student is refused by the role check of the interceptor, here by the owner rule.
	if err := s.wholeSeries(one, two, three, four, five); err != nil {
		t.Fatal(err)
	}
	// The series reads whole-year and a UpdateOffering with a maximum is refused.
	got, err := s.off.GetOffering(admin, &epochsv1.GetOfferingRequest{OfferingId: three})
	if err != nil || !got.Offering.Series.WholeYear || got.Offering.Series.FirstEpoch != 1 || got.Offering.Series.LastEpoch != 5 {
		t.Fatalf("the series: %v %v", got, err)
	}
	fields := got.Offering.Fields
	fields.MaxParticipants = 2
	if _, err := s.off.UpdateOffering(admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: three, Fields: fields}); code(err) != codes.InvalidArgument || msg(err) != "series_invalid" {
		t.Fatalf("a maximum on a member: %v", err)
	}

	// One Enrol enrols in the whole series: Epochs 2-5 confirmed, Epoch 1 (window closed) PENDING with WINDOW_CLOSED.
	if _, err := s.svc.Enrol(nora, &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: two, Trial: true}); code(err) != codes.InvalidArgument {
		t.Fatalf("a trial: %v", err)
	}
	enrolled1, err := s.enrol(nora, two, "")
	if err != nil || enrolled1.Enrolment.OfferingId != two || enrolled1.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED {
		t.Fatalf("the enrolment: %v %v", enrolled1, err)
	}
	if enrolled(t, s, noraID, all...) != 5 {
		t.Fatal("not enrolled in every epoch")
	}
	var state string
	var warnings []string
	if err := s.pool.QueryRow(t.Context(), `SELECT en.status, en.warnings FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, noraID, one).Scan(&state, &warnings); err != nil ||
		state != "PENDING" || !slices.Contains(warnings, plans.WarnWindowClosed) {
		t.Fatalf("Epoch 1: %v %v %v", state, warnings, err)
	}
	// The same action again, with EnrolSeries and any from-epoch, changes nothing.
	if again, err := s.enrolSeries(nora, three, 4, ""); err != nil || !slices.Equal(again.EpochNumbers, []int32{1, 2, 3, 4, 5}) || enrolled(t, s, noraID, all...) != 5 {
		t.Fatalf("EnrolSeries: %v %v", again, err)
	}

	// Marking, clearing or dissolving a series with enrolments is refused.
	for name, call := range map[string]func() error{
		"clear": func() error {
			_, err := s.off.SaveOfferingSeries(admin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: one, LinkedOfferingIds: []string{two, three, four, five}})
			return err
		},
		"dissolve": func() error {
			_, err := s.off.DissolveOfferingSeries(admin, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: one})
			return err
		},
		"shorten": func() error {
			_, err := s.off.SaveOfferingSeries(admin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: one, LinkedOfferingIds: []string{two, three, four}, WholeYear: true})
			return err
		},
	} {
		if err := call(); code(err) != codes.FailedPrecondition || msg(err) != "series_has_enrolments" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The family and staff on her behalf cannot remove one epoch; nothing changes.
	var enrolment string
	if err := s.pool.QueryRow(t.Context(), `SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, noraID, four).Scan(&enrolment); err != nil {
		t.Fatal(err)
	}
	for who, ctx := range map[string]context.Context{"nora": nora, "guardian": guardian, "coach": coach, "admin": admin} {
		req := &epochsv1.WithdrawRequest{IdempotencyKey: key(), EnrolmentId: enrolment}
		if who != "nora" {
			req.StudentId = noraID
		}
		if _, err := s.svc.Withdraw(ctx, req); code(err) != codes.FailedPrecondition || msg(err) != plans.ReasonSeriesWholeYear {
			t.Errorf("withdraw as %s: %v", who, err)
		}
	}
	if _, err := s.svc.SetAlternative(nora, &epochsv1.SetAlternativeRequest{IdempotencyKey: key(), EnrolmentId: enrolment}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("alternative: %v", err)
	}
	if _, err := plans.NewAdminService(s.svc).MoveEnrolment(admin, &epochsv1.MoveEnrolmentRequest{IdempotencyKey: key(), OfferingId: four, StudentId: noraID, TargetOfferingId: plain, Reason: "x"}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("move: %v", err)
	}
	if _, err := plans.NewAdminService(s.svc).EnrolStudents(admin, &epochsv1.EnrolStudentsRequest{IdempotencyKey: key(), OfferingId: four, StudentIds: []string{noraID}}); msg(err) != plans.ReasonSeriesWholeYear {
		t.Errorf("enrol several: %v", err)
	}
	if enrolled(t, s, noraID, all...) != 5 {
		t.Fatal("a refusal removed an enrolment")
	}

	// RemoveFromSeries on 2027-01-12: Epoch 3 runs, Epoch 2 is over.
	s.clock.Set(time.Date(2027, 1, 12, 9, 0, 0, 0, clock.Zurich))
	remove := func(ctx context.Context, from int32, reason string) (*epochsv1.RemoveFromSeriesResponse, error) {
		return s.svc.RemoveFromSeries(ctx, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: noraID, OfferingId: five, FromEpochNumber: from, Reason: reason})
	}
	teacherOf := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Zeichnen'`)
	foreign := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 AND user_id <> $3::uuid AND user_id <> $4::uuid ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), int32(authz.RoleSchoolAdmin), teacherOf, coachID))
	for who, ctx := range map[string]context.Context{"nora": nora, "guardian": guardian, "secretary": secretary, "foreign teacher": foreign} {
		if _, err := remove(ctx, 3, "Wechsel"); code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", who, err)
		}
	}
	if _, err := remove(coach, 3, "  "); code(err) != codes.InvalidArgument || msg(err) != "reason" {
		t.Errorf("without a reason: %v", err)
	}
	if _, err := remove(coach, 2, "Wechsel"); code(err) != codes.InvalidArgument || msg(err) != "period" {
		t.Errorf("an epoch that has ended: %v", err)
	}
	if _, err := s.svc.RemoveFromSeries(coach, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: noraID, OfferingId: plain, FromEpochNumber: 3, Reason: "x"}); code(err) != codes.InvalidArgument || msg(err) != "series" {
		t.Errorf("no whole-year series: %v", err)
	}
	// The panel's read, for the coach and refused for the family.
	held, err := s.svc.GetSeriesEnrolments(coach, &epochsv1.GetSeriesEnrolmentsRequest{StudentId: noraID, OfferingId: five})
	if err != nil || len(held.Enrolments) != 5 || !held.Enrolments[1].Ended || held.Enrolments[2].Ended || !held.Enrolments[2].Started || held.Enrolments[3].Started {
		t.Fatalf("the enrolments: %v %v", held, err)
	}
	if _, err := s.svc.GetSeriesEnrolments(guardian, &epochsv1.GetSeriesEnrolmentsRequest{StudentId: noraID, OfferingId: five}); code(err) != codes.PermissionDenied {
		t.Errorf("the family reads: %v", err)
	}
	if enrolled(t, s, noraID, all...) != 5 {
		t.Fatal("a refusal removed an enrolment")
	}
	// A failure in the middle of the removal rolls everything back.
	for _, table := range []string{"enrolments", "notifications", "admin_audit_log", "domain_events"} {
		op := "INSERT"
		if table == "enrolments" {
			op = "UPDATE"
		}
		unplant := s.plant(table, op)
		if _, err := remove(coach, 3, "Wechsel"); code(err) != codes.Internal {
			t.Errorf("planted %s: %v", table, err)
		}
		unplant()
	}
	if enrolled(t, s, noraID, all...) != 5 {
		t.Fatal("a failed removal removed an enrolment")
	}

	// The coach removes from Epoch 3: the running epoch is withdrawn, the later ones removed; the earlier ones stay.
	before := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindSeriesRemoved)
	done, err := remove(coach, 3, "Wechsel in die Holzwerkstatt")
	if err != nil || !slices.Equal(done.EpochNumbers, []int32{3, 4, 5}) {
		t.Fatalf("remove: %v %v", done, err)
	}
	for offering, want := range map[string]string{three: "WITHDRAWN", four: "REMOVED", five: "REMOVED", one: "", two: ""} {
		var reason *string
		if err := s.pool.QueryRow(t.Context(), `SELECT en.cancel_reason FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE p.student_id = $1::uuid AND en.offering_id = $2::uuid`, noraID, offering).Scan(&reason); err != nil {
			t.Fatal(err)
		}
		if (reason == nil && want != "") || (reason != nil && *reason != want) {
			t.Errorf("offering %s: %v, want %q", offering, reason, want)
		}
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'REMOVED_ON_BEHALF' AND reason = 'Wechsel in die Holzwerkstatt'`); n != 3 {
		t.Errorf("audit rows: %d", n)
	}
	// Told once each: the student, the guardians, the teacher; not the coach who did it.
	told := s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, plans.KindSeriesRemoved) - before
	if told < 2 || s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSeriesRemoved, coachID) != 0 ||
		s.count(`SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, plans.KindSeriesRemoved, teacherOf) != 1 {
		t.Errorf("notices: %d", told)
	}
	if again, err := remove(coach, 3, "noch einmal"); code(err) != codes.NotFound {
		t.Errorf("nothing left: %v %v", again, err)
	}

	// Cancelling the offering of Epoch 1 takes it out of the series; the others stay in it.
	if _, err := s.off.CancelOffering(admin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: one, OverrideReason: "Epoche begonnen"}); err != nil {
		t.Fatal(err)
	}
	got, err = s.off.GetOffering(admin, &epochsv1.GetOfferingRequest{OfferingId: two})
	if err != nil || got.Offering.Series == nil || got.Offering.Series.FirstEpoch != 2 || !got.Offering.Series.WholeYear {
		t.Fatalf("after the cancel: %v %v", got.GetOffering().GetSeries(), err)
	}
}

// The requests of RemoveFromSeries and GetSeriesEnrolments are checked field by field (UJ-16.E31).
func TestWholeYearSeries_requestFields(t *testing.T) {
	s := newSite(t)
	noraID := s.id(`SELECT student_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`)
	coach := s.as(s.id(`SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, noraID))
	offering := s.offerInEpoch(2, "Zeichnen", 2, 3, 3, 0)
	remove := func(student, off string, from int32, reason string) error {
		_, err := s.svc.RemoveFromSeries(coach, &epochsv1.RemoveFromSeriesRequest{IdempotencyKey: key(), StudentId: student, OfferingId: off, FromEpochNumber: from, Reason: reason})
		return err
	}
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"offering": {remove(noraID, "x", 2, "Grund"), "offering_id"},
		"student":  {remove("x", offering, 2, "Grund"), "student_id"},
		"epoch":    {remove(noraID, offering, 0, "Grund"), "from_epoch_number"},
		"reason":   {remove(noraID, offering, 2, "  "), "reason"},
	} {
		if code(c.err) != codes.InvalidArgument || msg(c.err) != c.want {
			t.Errorf("%s: %v", name, c.err)
		}
	}
	if _, err := s.svc.GetSeriesEnrolments(coach, &epochsv1.GetSeriesEnrolmentsRequest{StudentId: noraID, OfferingId: "x"}); msg(err) != "offering_id" {
		t.Errorf("get offering: %v", err)
	}
	if _, err := s.svc.GetSeriesEnrolments(coach, &epochsv1.GetSeriesEnrolmentsRequest{StudentId: "x", OfferingId: offering}); msg(err) != "student_id" {
		t.Errorf("get student: %v", err)
	}
	if _, err := s.svc.RemoveFromSeries(context.Background(), &epochsv1.RemoveFromSeriesRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
}

// The texts of the series notice and of the notices around it, with and without the student the reader may see.
func TestWholeYearSeries_texts(t *testing.T) {
	r := plans.DrawRenderers()
	student := func(own bool) *notify.Student {
		return &notify.Student{FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: own, Guardian: !own}}
	}
	params := notify.Params{Message: "Frau Keller", Before: "Epoche 3", After: "Zeichnen", Subject: "Umzug"}
	for _, kind := range []string{plans.KindSeriesRemoved, plans.KindMoved} {
		if text := r[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: params}); text.Topic == "" || text.What != "" {
			t.Errorf("%s without a student: %+v", kind, text)
		}
		for _, own := range []bool{true, false} {
			if text := r[kind].Render(i18n.DeCH, notify.View{Kind: kind, Params: params, Student: student(own)}); text.What == "" {
				t.Errorf("%s own=%v: %+v", kind, own, text)
			}
		}
	}
	// A run with only waiting or only requested entries reads one sentence each.
	for _, subject := range []string{"Leo Keller", "Leo Keller" + "\x1f" + "Mia Roth"} {
		v := notify.View{Kind: plans.KindStaffEnrolments, Params: notify.Params{Message: "Ruth Ammann", Before: "Mia Roth", After: "Zeichnen", Subject: subject}}
		if text := r[plans.KindStaffEnrolments].Render(i18n.DeCH, v).What; text == "" {
			t.Errorf("the run %q: empty", subject)
		}
	}
}
