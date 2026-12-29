package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// What the notice of an entry by the staff says about the place (PROFILES §3, "Changes and who is informed"): enrolled, asked for before
// the draw, or on the waitlist of a full offering; also when the entry replaces a choice in a confirmed plan or ends a trial (#582).

// outcomesAbout is what the notices of the staff's entries about the student in the offering say, by the user who has them: Params.Before.
func (s *site) outcomesAbout(student, offering string) map[string][]string {
	s.t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT user_id::text, payload FROM notifications
		WHERE kind = $1 AND subject_id = $2::uuid AND related_id = $3::uuid ORDER BY created_at, notification_id`, plans.KindStaffEnrolment, student, offering)
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var user string
		var payload []byte
		if err := rows.Scan(&user, &payload); err != nil {
			s.t.Fatal(err)
		}
		p, err := notify.ParseParams(payload)
		if err != nil {
			s.t.Fatal(err)
		}
		out[user] = append(out[user], p.Before)
	}
	if err := rows.Err(); err != nil {
		s.t.Fatal(err)
	}
	return out
}

// everyoneTold checks that the family, the coach and the teachers of the offering, but not the actor, have one notice each, with this outcome.
func (s *site) everyoneTold(actor, student, offering, outcome string) {
	s.t.Helper()
	var want []string
	if err := s.pool.QueryRow(context.Background(), `SELECT array_agg(DISTINCT u) FROM (
		SELECT user_id::text u FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL
		UNION SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL
			AND (sg.custody OR sg.academic_view) AND NOT sg.info_only
		UNION SELECT coalesce(se.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid
		UNION SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $2::uuid) x WHERE u <> $3`, student, offering, actor).Scan(&want); err != nil {
		s.t.Fatal(err)
	}
	if len(want) < 3 {
		s.t.Fatalf("only %d people to tell", len(want))
	}
	got := s.outcomesAbout(student, offering)
	for _, u := range want {
		if !slices.Equal(got[u], []string{outcome}) {
			s.t.Errorf("%s hears %v, want %s", s.id(`SELECT email::text FROM users WHERE user_id = $1::uuid`, u), got[u], outcome)
		}
	}
	if len(got) != len(want) {
		s.t.Errorf("%d people told, want %d", len(got), len(want))
	}
}

// Before the draw the secretary asks for a place in an offering with a maximum: nobody reads that the student is enrolled.
func TestEnrolOnBehalf_beforeTheDraw(t *testing.T) {
	t.Parallel()
	w := decideSite(t, 0)
	secretary := w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	limited := w.offer("Mathematik: Prozentrechnen", 1, 4, 4, 5, true)
	got, err := w.behalf(secretary, limited, "", false)
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED {
		t.Fatalf("a place asked for: %v %v", got, err)
	}
	w.everyoneTold(secretary, w.student, limited, "behalf_requested")
}

// The coach replaces a choice in the confirmed plan of a student whom only she enrols: her mother hears once, old and new, and whether the
// new one is a place, a request before the draw or a rank on the waitlist.
func TestEnrolOnBehalf_theSwapSaysTheState(t *testing.T) {
	t.Parallel()
	r := newRuleSite(t)
	mirjam := r.user("mirjam@example.ch")
	clay, asked, full := r.offer("Töpfern", 1, 1, 1, 0, true), r.offer("Zeichnen", 1, 1, 1, 1, true), r.offer("Theater", 5, 1, 1, 1, true)
	r.set(r.leoLevel, false, false)
	if err := r.enrolFor(r.lukas, r.leo, clay); err != nil {
		t.Fatal(err)
	}
	if err := second(r.site.svc.SubmitPlan(r.lukas, &epochsv1.SubmitPlanRequest{IdempotencyKey: key(), StudentId: r.leo})); err != nil {
		t.Fatal(err)
	}
	if err := second(plans.NewCoachService(r.site.svc).ConfirmPlan(r.lukas, &epochsv1.ConfirmPlanRequest{IdempotencyKey: key(), StudentId: r.leo, OverrideReason: "so abgemacht"})); err != nil {
		t.Fatal(err)
	}
	for _, other := range r.students(2) {
		if err := second(r.site.svc.Enrol(r.as(other), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: full})); err != nil {
			t.Fatal(err)
		}
	}
	swap := func(from, to string, want epochsv1.EnrolmentStatus, says string) {
		t.Helper()
		got, err := r.site.svc.Enrol(r.lukas, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: r.leo, OfferingId: to,
			ReplaceEnrolmentId: r.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans p USING (plan_id) WHERE en.offering_id = $1::uuid AND p.student_id = $2::uuid`, from, r.leo)})
		if err != nil || got.Enrolment.Status != want {
			t.Fatalf("the swap: %v %v", got.GetEnrolment(), err)
		}
		if got := r.outcomesAbout(r.leo, to)[mirjam]; !slices.Equal(got, []string{says}) {
			t.Errorf("her mother hears %v, want %s", got, says)
		}
	}
	swap(clay, asked, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED, "behalf_swapped_requested")
	epoch, closes := r.closes()
	if err := catalog.ScheduleDraw(t.Context(), r.pool, r.clock.Now(), epoch, mustDates(t, r.site, epoch)); err != nil {
		t.Fatal(err)
	}
	if err := r.draw(closes); err != nil {
		t.Fatal(err)
	}
	// The window is extended after the draw: a swap is possible again, and the offering is full.
	r.clock.Set(closes.Add(-time.Minute))
	swap(asked, full, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED, "behalf_swapped_waitlisted")
}

// A trial that the coach ends after the draw in an offering that is full now: the student is on the waitlist, not enrolled definitively.
func TestConvertTrial_onBehalfSaysTheState(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	people := s.students(2)
	full := s.offer("Töpfern", 2, 4, 4, 1, true)
	if err := second(s.svc.Enrol(s.as(people[0]), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: full})); err != nil {
		t.Fatal(err)
	}
	trial, err := s.svc.Enrol(s.as(people[1]), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: full, Trial: true})
	if err != nil {
		t.Fatal(err)
	}
	epoch, closes := s.closes()
	if err := catalog.ScheduleDraw(t.Context(), s.pool, s.clock.Now(), epoch, mustDates(t, s, epoch)); err != nil {
		t.Fatal(err)
	}
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	student := s.studentOf(people[1])
	coach := s.coachOf(student)
	got, err := s.svc.ConvertTrial(s.as(coach), &epochsv1.ConvertTrialRequest{IdempotencyKey: key(), StudentId: student, EnrolmentId: trial.Enrolment.Id})
	if err != nil || got.Enrolment.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED {
		t.Fatalf("the trial ends on the waitlist: %v %v", got.GetEnrolment(), err)
	}
	s.everyoneTold(coach, student, full, "behalf_waitlisted")
}

// The texts, for the student, her family and the staff, and none empty in any language.
func TestEnrolOnBehalf_theTextsOfTheState(t *testing.T) {
	render := plans.DrawRenderers()[plans.KindStaffEnrolment].Render
	view := func(outcome string, sight authz.StudentSight) notify.View {
		return notify.View{Kind: plans.KindStaffEnrolment, Student: &notify.Student{ID: "yara", FirstName: "Yara", LastName: "Sommer", Sight: sight},
			Params: notify.Params{Before: outcome, After: "Robotik-Labor", Subject: "Chor", Message: "Karin Tobler"}}
	}
	own, mother, staff := authz.StudentSight{Own: true}, authz.StudentSight{Guardian: true}, authz.StudentSight{Enrolled: true}
	for _, c := range []struct {
		outcome string
		sight   authz.StudentSight
		want    string
	}{
		{"behalf_waitlisted", own, "Karin Tobler hat dich auf die Warteliste von «Robotik-Labor» gesetzt."},
		{"behalf_waitlisted", mother, "Karin Tobler hat Yara auf die Warteliste von «Robotik-Labor» gesetzt."},
		{"behalf_waitlisted", staff, "Karin Tobler hat Yara Sommer auf die Warteliste von «Robotik-Labor» gesetzt."},
		{"behalf_swapped_waitlisted", own, "Karin Tobler hat in deinem bestätigten Plan «Chor» entfernt und dich auf die Warteliste von «Robotik-Labor» gesetzt."},
		{"behalf_swapped_waitlisted", mother, "Karin Tobler hat im bestätigten Plan von Yara «Chor» entfernt. Yara ist neu auf der Warteliste von «Robotik-Labor»."},
		{"behalf_swapped_requested", own, "Karin Tobler hat in deinem bestätigten Plan «Chor» entfernt und dich für einen Platz in «Robotik-Labor» angemeldet. Die Plätze werden bei der Ziehung vergeben."},
		{"behalf_swapped_requested", mother, "Karin Tobler hat im bestätigten Plan von Yara «Chor» entfernt. Yara ist neu für einen Platz in «Robotik-Labor» angemeldet. Die Plätze werden bei der Ziehung vergeben."},
	} {
		if got := render(i18n.DeCH, view(c.outcome, c.sight)).What; got != c.want {
			t.Errorf("%s reads %q, want %q", c.outcome, got, c.want)
		}
		for _, l := range []i18n.Locale{i18n.FrCH, i18n.ItCH, i18n.En} {
			got := render(l, view(c.outcome, c.sight)).What
			if !strings.Contains(got, "Karin Tobler") || !strings.Contains(got, "Robotik-Labor") || strings.Contains(got, "{") ||
				strings.Contains(c.outcome, "swapped") != strings.Contains(got, "Chor") {
				t.Errorf("%s in %s reads %q", c.outcome, l, got)
			}
		}
	}
}
