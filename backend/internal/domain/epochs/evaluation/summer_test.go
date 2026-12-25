package evaluation_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/completions"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The enrolments end with the school year on 2 July, and the completions of its last epoch are recorded after it (UJ-16.E61).

// list is what the person reads in her notices on the day of the clock.
func (s *site) list(user string) []notify.Entry {
	s.t.Helper()
	registry := notify.NewRegistry()
	for kind, r := range evaluation.Renderers() {
		registry.Register(kind, r)
	}
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, user).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	out, _, err := notify.NewReader(registry).List(context.Background(), s.pool, authz.Subject{UserID: user, Roles: authz.Role(roles)},
		catalog.Day(s.clock.Now()), i18n.DeCH, 0)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// links are the links of the notices with a text.
func (s *site) links(user, what string) (out []string) {
	s.t.Helper()
	for _, e := range s.list(user) {
		if e.What == what {
			out = append(out, e.Link)
		}
	}
	return out
}

// summer is the last epoch of 2026/27 with Olivia and Tim in *Holzwerkstatt III* and self modules of Olivia and Finn, all open, and the school
// year 2027/28 with its first epoch from 16 August.
type summer struct {
	*site
	last                              catalog.Epoch
	next, nextYear, wood              string
	olivia, tim, finn, self, finnsOwn string
	teacher, coach, finnsCoach, other string
	mother, account                   string
}

func newSummer(t *testing.T) summer {
	t.Helper()
	w := summer{site: newSite(t)}
	w.olivia, w.tim, w.finn = w.student("Olivia", "Nyffeler"), w.student("Tim", "Aebi"), w.student("Finn", "Gerber")
	id := w.epoch(w.n(`SELECT max(number)::integer FROM epochs`))
	var err error
	if w.last, err = catalog.Find(context.Background(), w.pool, id); err != nil {
		t.Fatal(err)
	}
	w.clock.Set(catalog.StartOf(w.last.EnrolFirst, 1).Add(9 * time.Hour))
	w.wood = w.offeringIn(id, "Holzwerkstatt III", 4, 1, 2, w.olivia, w.tim)
	w.self, w.finnsOwn = w.selfModuleIn(w.olivia, id), w.selfModuleIn(w.finn, id)
	w.teacher, w.coach, w.finnsCoach = w.teacherOf(w.wood), w.coachOf(w.olivia), w.coachOf(w.finn)
	w.other = w.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 AND NOT (user_id = ANY($3::uuid[])) ORDER BY user_id LIMIT 1`,
		int32(authz.RoleTeacher), int32(authz.Office), []string{w.teacher, w.coach, w.finnsCoach, w.coachOf(w.tim)})
	w.account, w.mother = w.accountOf(w.olivia), w.parents(w.olivia)[0]
	// The school admin plans the next year in June; its epoch queues the notice of the last one.
	w.at(2027, 6, 15, 9)
	w.nextYear = w.id(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17') RETURNING academic_year_id::text`)
	w.next = w.newEpoch(w.nextYear, day(2027, 8, 16), day(2027, 10, 8), day(2027, 7, 20))
	return w
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// newEpoch saves a new epoch as the school admin; its window of 11 days begins on enrol and its closing week is its last 5 days.
func (s *site) newEpoch(year string, first, last, enrol time.Time) string {
	s.t.Helper()
	d := &epochsv1.EpochDates{FirstDay: catalog.DateProto(first), LastDay: catalog.DateProto(last), EnrolmentFirstDay: catalog.DateProto(enrol),
		EnrolmentLastDay: catalog.DateProto(enrol.AddDate(0, 0, 10)), EnrolmentClosesAt: "18:00", ClosingFirstDay: catalog.DateProto(last.AddDate(0, 0, -4)),
		ClosingLastDay: catalog.DateProto(last)}
	r, err := catalog.NewService(s.pool, s.clock, quietLog()).SaveEpoch(s.staff(authz.RoleSchoolAdmin), &epochsv1.SaveEpochRequest{IdempotencyKey: key(), YearId: year, Dates: d})
	if err != nil || r.Epoch == nil {
		s.t.Fatalf("a new epoch: %v %v", r, err)
	}
	return r.Epoch.Id
}

func (w summer) recordSelf(who, self string) error {
	_, err := w.sheets.RecordSelfModuleCompletion(w.as(who), &epochsv1.RecordSelfModuleCompletionRequest{IdempotencyKey: key(), SelfModuleId: self, Status: done})
	return err
}

func (w summer) mine(user, student, epoch string) *epochsv1.GetMyCompletionsResponse {
	w.t.Helper()
	r, err := w.sheets.GetMyCompletions(w.as(user), &epochsv1.GetMyCompletionsRequest{StudentId: student, EpochId: epoch})
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// toRecord is what the teacher's start page names as open.
func (w summer) toRecord() []*epochsv1.CompletionToRecord {
	w.t.Helper()
	week, err := plansTeacher(w.site).GetTeacherWeek(w.as(w.teacher), &epochsv1.GetTeacherWeekRequest{})
	if err != nil {
		w.t.Fatal(err)
	}
	return week.CompletionsToRecord
}

// UJ-16.E61: on 5 July nobody is enrolled. The coach of the epoch's last day records the self module, is told once the teacher recorded the
// last sheet, finds the notice, opens the plan read-only and tells the parents; the family's notice leads to the school year that ended.
func TestTheLastEpochInTheSummer(t *testing.T) {
	w := newSummer(t)
	w.at(2027, 7, 5, 9)
	if w.n(`SELECT count(*) FROM student_enrollments WHERE active_period @> '2027-07-05'::date`) != 0 {
		t.Fatal("the fixtures: the enrolments end with the school year")
	}
	coachSide, selfSide, epoch := plans.NewCoachService(w.plans), plans.NewSelfModuleService(w.plans), w.last.ID
	if got := w.toRecord(); len(got) != 1 || got[0].OfferingId != w.wood || got[0].Open != 2 {
		t.Errorf("the teacher's start page: %v", got)
	}
	// She opens the offering: its participants with the class and coach they had, and nothing to enrol or decide.
	if r, err := plansTeacher(w.site).GetTeacherOffering(w.as(w.teacher), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.wood, WithPool: true}); err != nil ||
		len(r.Participants) != 2 || r.Participants[0].ClassName == "" || r.Participants[0].CoachName == "" || r.CanEnrol || r.CanEnrolClass || len(r.Pool) != 0 {
		t.Errorf("the teacher's offering: %v %v", r, err)
	}
	if err := w.recordSelf(w.other, w.self); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher records the self module: %v", err)
	}
	for who, may := range map[string]bool{w.coach: true, w.other: false} {
		_, err := selfSide.GetSelfModule(w.as(who), &epochsv1.GetSelfModuleRequest{Id: w.self})
		if (err == nil) != may || (err != nil && code(err) != codes.PermissionDenied) {
			t.Errorf("reading the self module, coach %v: %v", may, err)
		}
		r, err := coachSide.GetCoacheePlan(w.as(who), &epochsv1.GetCoacheePlanRequest{StudentId: w.olivia, EpochId: epoch})
		if (err == nil) != may || (err != nil && code(err) != codes.PermissionDenied) || (may && !r.ReadOnly) {
			t.Errorf("reading the plan, coach %v: %v, read-only %v", may, err, r.GetReadOnly())
		}
	}
	if err := w.recordSelf(w.coach, w.self); err != nil {
		t.Fatalf("the coach records the self module: %v", err)
	}
	if n := w.all(evaluation.KindCompletionsDone); n != 0 {
		t.Fatalf("%d told while a sheet is open", n)
	}
	w.record(w.teacher, w.wood, done, w.olivia)
	const own, childs = "Die Abschlüsse der Epoche 5 sind eingetragen.", "Die Abschlüsse von Olivia in Epoche 5 sind eingetragen."
	if got := w.links(w.account, own); !slices.Equal(got, []string{"/plan/completions?epoch=" + epoch}) {
		t.Errorf("the student's notice: %v of %v", got, w.list(w.account))
	}
	if got := w.links(w.coach, own); !slices.Equal(got, []string{"/coachees?epoch=" + epoch + "&student=" + w.olivia}) {
		t.Errorf("the coach's notice: %v of %v", got, w.list(w.coach))
	}
	list, err := coachSide.ListCoachees(w.as(w.coach), &epochsv1.ListCoacheesRequest{EpochId: epoch})
	if err != nil || !slices.ContainsFunc(list.Coachees, func(c *epochsv1.Coachee) bool { return c.StudentId == w.olivia }) {
		t.Errorf("the coachees of the epoch: %v %v", list, err)
	}
	if r, err := coachSide.ListCoachees(w.as(w.coach), &epochsv1.ListCoacheesRequest{EpochId: w.next}); err != nil || len(r.Coachees) != 0 {
		t.Errorf("the coachees of the epoch to come: %v %v", r, err)
	}
	tell := func(ctx context.Context, student string) error {
		_, err := w.svc.NotifyParents(ctx, &epochsv1.NotifyParentsRequest{IdempotencyKey: key(), StudentId: student, EpochId: epoch})
		return err
	}
	if err := tell(w.as(w.other), w.olivia); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher tells the parents: %v", err)
	}
	if err := tell(w.as(w.coach), w.olivia); err != nil {
		t.Fatalf("the coach tells the parents: %v", err)
	}
	if got := w.links(w.mother, childs); !slices.Equal(got, []string{"/plan/completions?student=" + w.olivia + "&epoch=" + epoch}) {
		t.Errorf("the mother's notice: %v of %v", got, w.list(w.mother))
	}
	w.record(w.teacher, w.wood, notDone, w.tim)
	if err := tell(w.staff(authz.RoleSchoolAdmin), w.tim); err != nil {
		t.Errorf("the school admin tells the parents: %v", err)
	}
	// The page shows the year that ended: by the link, and in the summer without it.
	for _, asked := range []string{epoch, ""} {
		r := w.mine(w.mother, w.olivia, asked)
		if r.YearFirst.GetYear() != 2026 || len(r.Epochs) != 5 || r.Epochs[4].Epoch.Id != epoch || len(r.Epochs[4].Rows) != 2 || r.CoachName == "" || r.ClassName == "" {
			t.Errorf("asked for %q: %v, %d epochs, coach %q", asked, r.YearFirst, len(r.Epochs), r.CoachName)
		}
	}
	for asked, want := range map[string]codes.Code{key(): codes.NotFound, "5": codes.InvalidArgument} {
		if _, err := w.sheets.GetMyCompletions(w.as(w.mother), &epochsv1.GetMyCompletionsRequest{StudentId: w.olivia, EpochId: asked}); code(err) != want {
			t.Errorf("asked for %q: %v", asked, err)
		}
	}
	// Her level at the end of the year says whether the family has the page.
	mayRead := func() bool {
		r, err := w.svc.GetMyEvaluation(w.as(w.mother), &epochsv1.GetMyEvaluationRequest{StudentId: w.olivia})
		if err != nil {
			t.Fatal(err)
		}
		return r.Completions
	}
	if !mayRead() {
		t.Error("no completions for the family of a child with sheets")
	}
	w.evaluate(w.olivia, feedback)
	if mayRead() {
		t.Error("completions for the family of a child on a feedback level")
	}
}

// The coaches of the last epoch are reminded of the open self modules in the summer. On 16 August whoever was not told hears it, the new coach for
// a child who stays and no coach for a child who left; the link of the notice opens the year that ended, the page without it the new one, and
// the teacher's start page begins anew.
func TestTheFirstDayOfTheNewSchoolYear(t *testing.T) {
	w := newSummer(t)
	epoch := w.last.ID
	w.clock.Set(catalog.StartOf(w.last.ClosingLast, 7).Add(6 * time.Hour))
	w.run()
	for coach, self := range map[string]string{w.coach: w.self, w.finnsCoach: w.finnsOwn} {
		if n := w.told(evaluation.KindSelfCompletionOpen, coach, self); n != 1 {
			t.Errorf("a coach has %d reminders of the self module", n)
		}
		if !slices.ContainsFunc(w.list(coach), func(e notify.Entry) bool { return e.Link == "/coachees/self-modules/"+self }) {
			t.Errorf("the coach does not find the reminder: %v", w.list(coach))
		}
	}
	if n := w.told(evaluation.KindCompletionsOpen, w.teacher, w.wood); n != 1 {
		t.Errorf("the teacher has %d reminders", n)
	}
	// Olivia stays, with Petra Lang as her new class teacher; Tim leaves with the school year.
	petra := w.userID("Petra", "Lang")
	if petra == w.coach || petra == w.coachOf(w.tim) {
		t.Fatal("the fixtures: Petra Lang coaches neither of them")
	}
	class := w.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) VALUES ($1::uuid, 'neu', $2::uuid) RETURNING class_id::text`, w.nextYear, petra)
	w.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-08)', 9, $2::uuid)`, w.olivia, class)
	w.at(2027, 8, 16, 6)
	w.run()
	for _, c := range []struct {
		name, user, student string
		want                int
	}{{"Olivia", w.account, w.olivia, 1}, {"her new coach", petra, w.olivia, 1}, {"her earlier coach", w.coach, w.olivia, 0}, {"her mother", w.mother, w.olivia, 1},
		{"Tim's last coach", w.coachOf(w.tim), w.tim, 0}, {"Tim's parents", w.parents(w.tim)[0], w.tim, 1}} {
		if got := w.told(evaluation.KindCompletionsDone, c.user, c.student); got != c.want {
			t.Errorf("%s has %d notices, want %d", c.name, got, c.want)
		}
		// Whoever is told finds the notice in her list: nobody hears of a student she may not see any more.
		in := 0
		for _, e := range w.list(c.user) {
			if strings.Contains(e.Link, "student="+c.student) || (c.user == w.account && strings.Contains(e.Link, "/plan/completions?epoch=")) {
				in++
			}
		}
		if in != c.want {
			t.Errorf("%s finds %d in her list, want %d: %v", c.name, in, c.want, w.list(c.user))
		}
	}
	if r := w.mine(w.mother, w.olivia, epoch); r.YearFirst.GetYear() != 2026 || len(r.Epochs) != 5 {
		t.Errorf("by the link: %v", r.YearFirst)
	}
	if r := w.mine(w.mother, w.olivia, ""); r.YearFirst.GetYear() != 2027 || len(r.Epochs) != 1 {
		t.Errorf("without the link: %v", r.YearFirst)
	}
	if got := w.toRecord(); len(got) != 0 {
		t.Errorf("the start page of the new year: %v", got)
	}
	progress := func(who string) error {
		_, err := w.svc.GetCompletionProgress(w.as(who), &epochsv1.GetCompletionProgressRequest{StudentId: w.olivia, EpochId: epoch})
		return err
	}
	if err := progress(petra); err != nil {
		t.Errorf("the new coach reads: %v", err)
	}
	if err := progress(w.coach); code(err) != codes.PermissionDenied {
		t.Errorf("the earlier coach reads: %v", err)
	}
}

// *Bitte abmelden* in July: the coach at the end of the school year hears it, finds the student and takes her out for good; a stranger, the
// teacher herself and the student do not, and an enrolment nobody reported stays closed.
func TestARemovalReportedInTheSummer(t *testing.T) {
	w := newSummer(t)
	w.at(2027, 7, 5, 9)
	enrolment := func(student string) string {
		return w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid`,
			w.wood, student)
	}
	withdraw := func(who, student string) error {
		_, err := w.plans.Withdraw(w.as(who), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: student, EnrolmentId: enrolment(student)})
		return err
	}
	if err := withdraw(w.coach, w.olivia); err == nil {
		t.Error("an enrolment of the past year that nobody reported is removed")
	}
	if err := w.recordSelf(w.coach, w.self); err != nil {
		t.Fatal(err)
	}
	w.record(w.teacher, w.wood, remove, w.olivia)
	if n := w.told(completions.KindRemovalRequested, w.coach, w.olivia); n != 1 {
		t.Fatalf("the coach has %d requests", n)
	}
	registry := notify.NewRegistry()
	for kind, r := range completions.Renderers() {
		registry.Register(kind, r)
	}
	entries, _, err := notify.NewReader(registry).List(context.Background(), w.pool, authz.Subject{UserID: w.coach, Roles: authz.RoleTeacher}, catalog.Day(w.clock.Now()), i18n.DeCH, 0)
	if err != nil || !slices.ContainsFunc(entries, func(e notify.Entry) bool { return e.Link == "/coachees?epoch="+w.last.ID+"&student="+w.olivia }) {
		t.Errorf("the coach's list: %v %v", entries, err)
	}
	plan, err := plans.NewCoachService(w.plans).GetCoacheePlan(w.as(w.coach), &epochsv1.GetCoacheePlanRequest{StudentId: w.olivia, EpochId: w.last.ID})
	if err != nil || len(plan.RemovalRequests) != 1 {
		t.Errorf("the request in the plan: %v %v", plan.GetRemovalRequests(), err)
	}
	for name, who := range map[string]string{"another teacher": w.other, "the teacher": w.teacher, "Olivia": w.account} {
		if err := withdraw(who, w.olivia); err == nil {
			t.Errorf("%s removes her", name)
		}
	}
	unplant := w.plant("notifications", "INSERT")
	if err := withdraw(w.coach, w.olivia); code(err) != codes.Internal {
		t.Errorf("a notice that cannot be written: %v", err)
	}
	unplant()
	if err := withdraw(w.coach, w.olivia); err != nil {
		t.Fatalf("the coach removes her: %v", err)
	}
	if n := w.n(`SELECT count(*) FROM enrolments WHERE enrolment_id = $1::uuid AND status = 'CANCELLED' AND cancel_reason = 'REMOVED'`, enrolment(w.olivia)); n != 1 {
		t.Error("she is still enrolled")
	}
	// Her self module was the only other one: the set is complete, and she hears both.
	if w.told(evaluation.KindCompletionsDone, w.account, w.olivia) != 1 || w.told(plans.KindStaffEnrolment, w.mother, w.olivia) == 0 {
		t.Error("the family is not told")
	}
	// The school admin removes in the same way, and the coach hears it.
	w.record(w.teacher, w.wood, remove, w.tim)
	coach := w.coachOf(w.tim)
	before := w.told(plans.KindStaffEnrolment, coach, w.tim)
	if _, err := w.plans.Withdraw(w.staff(authz.RoleSchoolAdmin), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.tim, EnrolmentId: enrolment(w.tim)}); err != nil {
		t.Errorf("the school admin removes him: %v", err)
	}
	if got := w.told(plans.KindStaffEnrolment, coach, w.tim); got != before+1 {
		t.Errorf("the coach has %d notices of the removal, before %d", got, before)
	}
}

// The to-do *Abmelden* of a report in July: the last coach has it, also when she reported it herself and before the next school year is planned;
// from 16 August the new coach has it and takes the student out, and the earlier one has it no more.
func TestTheToDoOfAReportInTheSummer(t *testing.T) {
	w := newSummer(t)
	w.at(2027, 7, 5, 9)
	todo := func(who string) (names []string) {
		t.Helper()
		week, err := plansTeacher(w.site).GetTeacherWeek(w.as(who), &epochsv1.GetTeacherWeekRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range week.RemovalsToDo {
			names = append(names, r.Name)
		}
		return names
	}
	want := []string{"Olivia Nyffeler"}
	w.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, w.wood, w.coach)
	w.record(w.coach, w.wood, remove, w.olivia)
	if got := todo(w.coach); !slices.Equal(got, want) {
		t.Errorf("the coach who reported her own coachee: %v", got)
	}
	if got := todo(w.other); len(got) != 0 {
		t.Errorf("another teacher: %v", got)
	}
	// The next year has no epoch yet: the page opens on the last epoch.
	w.exec(`DELETE FROM epochs WHERE epoch_id = $1::uuid`, w.next)
	if got := todo(w.coach); !slices.Equal(got, want) {
		t.Errorf("before the next year is planned: %v", got)
	}
	w.next = w.newEpoch(w.nextYear, day(2027, 8, 16), day(2027, 10, 8), day(2027, 7, 20))
	petra := w.userID("Petra", "Lang")
	class := w.id(`INSERT INTO classes (academic_year_id, name, class_teacher_user_id) VALUES ($1::uuid, 'neu', $2::uuid) RETURNING class_id::text`, w.nextYear, petra)
	w.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-08)', 9, $2::uuid)`, w.olivia, class)
	w.at(2027, 8, 16, 9)
	if got := todo(petra); !slices.Equal(got, want) {
		t.Errorf("the new coach in August: %v", got)
	}
	if got := todo(w.coach); len(got) != 0 {
		t.Errorf("the earlier coach in August: %v", got)
	}
	enrolment := w.id(`SELECT en.enrolment_id::text FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid`, w.wood, w.olivia)
	if _, err := w.plans.Withdraw(w.as(petra), &epochsv1.WithdrawRequest{IdempotencyKey: key(), StudentId: w.olivia, EnrolmentId: enrolment}); err != nil {
		t.Errorf("the new coach removes her: %v", err)
	}
	if got := todo(petra); len(got) != 0 {
		t.Errorf("after the removal: %v", got)
	}
}

// A deputy has the rights of the coach in the summer only during her own period (PROFILES §3): one whose period ended with the school year has
// none, one of July has them.
func TestTheDeputyInTheSummer(t *testing.T) {
	w := newSummer(t)
	w.at(2027, 7, 5, 9)
	w.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2027-06-01,2027-07-03)', $3)`, w.coach, w.other, w.clock.Now())
	coachSide, selfSide := plans.NewCoachService(w.plans), plans.NewSelfModuleService(w.plans)
	may := func() (out []bool) {
		ctx := w.as(w.other)
		_, progress := w.svc.GetCompletionProgress(ctx, &epochsv1.GetCompletionProgressRequest{StudentId: w.olivia, EpochId: w.last.ID})
		_, plan := coachSide.GetCoacheePlan(ctx, &epochsv1.GetCoacheePlanRequest{StudentId: w.olivia, EpochId: w.last.ID})
		_, self := selfSide.GetSelfModule(ctx, &epochsv1.GetSelfModuleRequest{Id: w.self})
		list, err := coachSide.ListCoachees(ctx, &epochsv1.ListCoacheesRequest{EpochId: w.last.ID})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range list.DeputyFor {
			found = found || slices.ContainsFunc(d.Coachees, func(c *epochsv1.Coachee) bool { return c.StudentId == w.olivia })
		}
		return []bool{progress == nil, plan == nil, self == nil, found}
	}
	if got := may(); slices.Contains(got, true) {
		t.Errorf("a deputy whose period is over: %v", got)
	}
	w.exec(`UPDATE coach_deputies SET period = '[2027-07-03,2027-07-20)'`)
	if got := may(); slices.Contains(got, false) {
		t.Errorf("a deputy of July: %v", got)
	}
}

// Both tabs of an offering name the class of the epoch's last day, in the summer too, and sort by it; a teacher of another offering opens it
// read-only.
func TestThePastOffering(t *testing.T) {
	w := newSummer(t)
	w.evaluate(w.olivia, feedback)
	w.at(2027, 7, 5, 9)
	sheets, err := w.sheets.GetCompletions(w.as(w.teacher), &epochsv1.GetCompletionsRequest{OfferingId: w.wood})
	if err != nil {
		t.Fatal(err)
	}
	texts, err := w.feedbackOf(w.as(w.teacher), w.wood)
	if err != nil {
		t.Fatal(err)
	}
	classes := map[string]string{}
	for _, r := range sheets.Rows {
		classes[r.StudentId] = r.ClassName
	}
	for _, r := range texts.Rows {
		classes[r.StudentId] = r.ClassName
	}
	for _, student := range []string{w.olivia, w.tim} {
		want := w.id(`SELECT c.name FROM student_enrollments se JOIN classes c USING (class_id) WHERE se.student_id = $1::uuid`, student)
		if classes[student] != want || want == "" {
			t.Errorf("class %q, want %q", classes[student], want)
		}
	}
	r, err := plansTeacher(w.site).GetTeacherOffering(w.as(w.other), &epochsv1.GetTeacherOfferingRequest{OfferingId: w.wood})
	if err != nil || !r.ReadOnly || r.CanEnrol || r.CanEnrolClass || len(r.Participants) != 2 {
		t.Errorf("a teacher of another offering: %v %v", r, err)
	}
	if err := w.recordErr(w.other, w.wood, done, w.tim); code(err) != codes.PermissionDenied {
		t.Errorf("she records: %v", err)
	}
}
