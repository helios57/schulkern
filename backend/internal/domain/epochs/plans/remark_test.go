package plans_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"google.golang.org/grpc/status"
)

// remarkSite is Lukas Meier's coachee Norah Keller on 2026-12-19, the day after Epoch 2.
type remarkSite struct {
	*coachSite
	coach *plans.CoachService
	epoch string
}

func newRemarkSite(t *testing.T) *remarkSite {
	t.Helper()
	c := newCoachSite(t)
	r := &remarkSite{coachSite: c, coach: plans.NewCoachService(c.site.svc),
		epoch: c.id(`SELECT epoch_id::text FROM epochs e JOIN academic_years y USING (academic_year_id) WHERE number = 2 AND y.period @> '2026-12-19'::date`)}
	r.clock.Set(time.Date(2026, 12, 19, 10, 0, 0, 0, clock.Zurich))
	return r
}

func (r *remarkSite) write(ctx context.Context, text string) (*epochsv1.CoachRemark, error) {
	return r.writeOver(ctx, text, r.version())
}

// version is that of the stored remark, as a form opened now holds it.
func (r *remarkSite) version() int64 {
	r.t.Helper()
	all, err := plans.RemarksOf(context.Background(), r.pool, []string{r.nora}, r.epoch)
	if err != nil {
		r.t.Fatal(err)
	}
	return all[r.nora].GetVersion()
}

func (r *remarkSite) writeOver(ctx context.Context, text string, version int64) (*epochsv1.CoachRemark, error) {
	a, err := r.coach.SetCoachRemark(ctx, &epochsv1.SetCoachRemarkRequest{IdempotencyKey: key(), StudentId: r.nora, EpochId: r.epoch, Text: text, Version: version})
	return a.GetRemark(), err
}

func (r *remarkSite) stored() string {
	r.t.Helper()
	return r.id(`SELECT coalesce((SELECT coach_remark FROM epoch_plans WHERE student_id = $1::uuid AND epoch_id = $2::uuid), '')`, r.nora, r.epoch)
}

func (r *remarkSite) told(kind, user string) int {
	r.t.Helper()
	return r.count(`SELECT count(*)::integer FROM notifications WHERE kind = $1 AND user_id = $2::uuid AND subject_id = $3::uuid AND related_id = $4::uuid`, kind, user, r.nora, r.epoch)
}

// UJ-16.S16: the coach writes the remark on the report of a student who has no plan yet; she and her mother are told once, the coach is not,
// and saving the same text again tells nobody. A new text tells them again; an empty one removes the remark.
func TestCoachRemark(t *testing.T) {
	t.Parallel()
	r := newRemarkSite(t)
	mother := r.user("mirjam@example.ch")
	all := func() int { return r.count(`SELECT count(*)::integer FROM notifications`) }
	before := all()
	got, err := r.write(r.lukas, "  Rechtschreibung in Epoche 3 nachholen \n")
	if err != nil || got.Text != "Rechtschreibung in Epoche 3 nachholen" || got.ByName != "Lukas Meier" || got.WrittenOn.Day != 19 {
		t.Fatalf("%v %v", got, err)
	}
	if r.told(plans.KindCoachRemark, r.noraUser) != 1 || r.told(plans.KindCoachRemark, mother) != 1 || all() != before+2 {
		t.Errorf("the family is told: %d, %d of %d", r.told(plans.KindCoachRemark, r.noraUser), r.told(plans.KindCoachRemark, mother), all()-before)
	}
	if n := r.count(`SELECT count(*)::integer FROM domain_events WHERE type = $1 AND scopes @> ARRAY['teachers']`, plans.PlanEventType); n != 1 {
		t.Errorf("%d live events for the readers of the report", n)
	}
	if _, err := r.write(r.lukas, "Rechtschreibung in Epoche 3 nachholen"); err != nil || all() != before+2 {
		t.Errorf("the same text tells nobody: %v, %d", err, all()-before)
	}
	if got, err = r.write(r.admin, "Gut gemacht"); err != nil || got.ByName == "Lukas Meier" || all() != before+4 {
		t.Errorf("the school admin's name stands under hers: %v %v", got, err)
	}
	if got, err = r.write(r.lukas, "   "); err != nil || got != nil || r.stored() != "" || r.told(plans.KindCoachRemarkGone, r.noraUser) != 1 || r.told(plans.KindCoachRemarkGone, mother) != 1 {
		t.Errorf("removed: %v %v", got, err)
	}
}

// UJ-16.E9: 500 characters are saved, 501 are refused and leave the earlier remark; and who may not write, and where there is no report.
func TestCoachRemark_refused(t *testing.T) {
	t.Parallel()
	r := newRemarkSite(t)
	longest := strings.Repeat("ä", 500)
	if _, err := r.write(r.lukas, longest); err != nil {
		t.Fatal(err)
	}
	notices := func() int { return r.count(`SELECT count(*)::integer FROM notifications`) }
	before := notices()
	is := func(who, want string, err error) {
		t.Helper()
		if got := status.Convert(err); got.Code().String()+" "+got.Message() != want {
			t.Errorf("%s: %s %s, want %s", who, got.Code(), got.Message(), want)
		}
	}
	_, err := r.write(r.lukas, longest+"ä")
	is("501 characters", "InvalidArgument text", err)
	for who, ctx := range map[string]context.Context{"another teacher": r.simon, "the student": r.noraCtx, "her mother": r.mirjam,
		"the secretary": r.as(r.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin)))} {
		_, err := r.write(ctx, "x")
		is(who, "PermissionDenied coachee", err)
	}
	_, err = r.write(context.Background(), "x")
	is("nobody", "Unauthenticated no session", err)
	one := func(epoch, student string) error {
		_, err := r.coach.SetCoachRemark(r.lukas, &epochsv1.SetCoachRemarkRequest{IdempotencyKey: key(), StudentId: student, EpochId: epoch, Text: "x"})
		return err
	}
	is("a malformed epoch", "InvalidArgument epoch_id", one("x", r.nora))
	is("an unknown epoch", "NotFound epoch", one(key(), r.nora))
	is("a planned epoch", "FailedPrecondition not_started", one(r.id(`SELECT epoch_id::text FROM epochs e JOIN academic_years y USING (academic_year_id) WHERE number = 3 AND y.period @> '2026-12-19'::date`), r.nora))
	r.exec(`INSERT INTO level_evaluations (level_id, mode, updated_at) SELECT l.level_id, 'FEEDBACK', $2 FROM school_levels l JOIN student_enrollments se ON se.grade BETWEEN l.grade_from AND l.grade_to
		WHERE se.student_id = $1::uuid`, r.mael, r.clock.Now())
	is("a feedback level", "FailedPrecondition feedback_level", one(r.epoch, r.mael))
	finn := r.id(`SELECT student_id::text FROM students WHERE first_name = 'Finn' AND last_name = 'Gerber'`)
	r.exec(`UPDATE student_enrollments SET active_period = daterange('2027-01-04', upper(active_period)) WHERE student_id = $1::uuid`, finn)
	r.clock.Set(time.Date(2027, 1, 11, 10, 0, 0, 0, clock.Zurich))
	is("an epoch before she came", "FailedPrecondition not_enrolled", one(r.epoch, finn))
	if r.stored() != longest || notices() != before {
		t.Error("a refused remark changes nothing and tells nobody")
	}
}

// UJ-16.S76: the deputy writes during her period, with her own name, and is refused the day after it.
func TestCoachRemark_deputy(t *testing.T) {
	t.Parallel()
	r := newRemarkSite(t)
	d := &deputy{s: r.site, coach: r.lukasID, user: r.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)}
	for when, allowed := range map[string]bool{"before": false, "in": true, "after": false} {
		d.period(when)
		got, err := r.write(r.petra, "Von der Stellvertretung ("+when+")")
		if allowed != (err == nil) || (allowed && got.ByName != "Petra Lang") {
			t.Errorf("%s her period: %v %v", when, got, err)
		}
	}
	if r.stored() != "Von der Stellvertretung (in)" {
		t.Errorf("stored: %q", r.stored())
	}
}

// The coach and the school admin have the same form open and write at the same moment: one is saved with the writer's own name, the other is
// refused as stale, and the family is told once.
func TestCoachRemark_twoWriters(t *testing.T) {
	t.Parallel()
	r := newRemarkSite(t)
	var wg sync.WaitGroup
	var stale atomic.Int32
	for text, ctx := range map[string]context.Context{"vom Coach": r.lukas, "von der Schulleitung": r.admin} {
		wg.Go(func() {
			_, err := r.writeOver(ctx, text, 0)
			if got := status.Convert(err); err != nil && got.Message() != "stale" {
				t.Errorf("%s: %v", text, err)
			} else if err != nil {
				stale.Add(1)
			}
		})
	}
	wg.Wait()
	if stale.Load() != 1 {
		t.Errorf("%d of two writers are refused", stale.Load())
	}
	by := r.id(`SELECT u.last_name FROM epoch_plans pl JOIN users u ON u.user_id = pl.coach_remark_by WHERE pl.student_id = $1::uuid`, r.nora)
	if (r.stored() == "vom Coach") != (by == "Meier") {
		t.Errorf("%q signed by %s", r.stored(), by)
	}
	if r.count(`SELECT count(*)::integer FROM epoch_plans WHERE student_id = $1::uuid`, r.nora) != 1 || r.told(plans.KindCoachRemark, r.noraUser) != 1 {
		t.Error("one plan and one notice")
	}
}

// The notice names the child only by her first name, to her guardians, and leads to the report of the epoch.
func TestCoachRemark_texts(t *testing.T) {
	t.Parallel()
	texts := plans.RemarkRenderers()
	student := func(own bool) *notify.Student {
		return &notify.Student{ID: "s1", FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: own, Guardian: !own}}
	}
	for _, c := range []struct {
		kind       string
		own        bool
		what, link string
	}{
		{plans.KindCoachRemark, true, "Zu deiner Auswertung der Epoche 2 gibt es eine Bemerkung.", "/plan/report?epoch=e2"},
		{plans.KindCoachRemark, false, "Zur Auswertung von Nora in Epoche 2 gibt es eine Bemerkung.", "/plan/report?student=s1&epoch=e2"},
		{plans.KindCoachRemarkGone, true, "Die Bemerkung zu deiner Auswertung der Epoche 2 wurde entfernt.", "/plan/report?epoch=e2"},
	} {
		got := texts[c.kind].Render(i18n.DeCH, notify.View{Student: student(c.own), RelatedID: "e2", Params: notify.Params{Before: "2"}})
		if got.What != c.what || got.Link != c.link || got.Topic != "Auswertung" {
			t.Errorf("%v", got)
		}
	}
	if got := texts[plans.KindCoachRemark].Render(i18n.En, notify.View{RelatedID: "e2"}); got.What != "" {
		t.Errorf("a deleted student: %v", got)
	}
}

// On 5 July nobody is enrolled any more: her coach still writes the remark of Epoch 5, another teacher does not; so
// it is on the first day of the new school year, while no newer one is entered. A deputy is judged on today, not on the last school day.
func TestCoachRemark_summer(t *testing.T) {
	t.Parallel()
	r := newRemarkSite(t)
	r.epoch = r.id(`SELECT epoch_id::text FROM epochs e JOIN academic_years y USING (academic_year_id) WHERE number = 5 AND y.period @> '2026-12-19'::date`)
	for _, day := range []time.Time{time.Date(2027, 7, 5, 10, 0, 0, 0, clock.Zurich), time.Date(2027, 8, 16, 10, 0, 0, 0, clock.Zurich)} {
		r.clock.Set(day)
		if r.count(`SELECT count(*)::integer FROM student_enrollments WHERE active_period @> $1::date`, day.Format(time.DateOnly)) != 0 {
			t.Fatalf("somebody is enrolled on %v", day)
		}
		if _, err := r.write(r.lukas, "Schönen Sommer "+day.Format(time.DateOnly)); err != nil {
			t.Errorf("%v: %v", day, err)
		}
		if _, err := r.write(r.simon, "x"); status.Convert(err).Message() != "coachee" {
			t.Errorf("another teacher on %v: %v", day, err)
		}
	}
	r.clock.Set(time.Date(2027, 7, 5, 10, 0, 0, 0, clock.Zurich))
	petra := r.id(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`)
	r.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2027-06-01,2027-07-03)', $3)`, r.lukasID, petra, r.clock.Now())
	if _, err := r.write(r.petra, "x"); status.Convert(err).Message() != "coachee" {
		t.Errorf("a deputy whose period ended with the school year: %v", err)
	}
	r.exec(`UPDATE coach_deputies SET period = '[2027-07-05,2027-07-20)'`)
	if got, err := r.write(r.petra, "Von der Stellvertretung im Sommer"); err != nil || got.ByName != "Petra Lang" {
		t.Errorf("a deputy of the summer: %v %v", got, err)
	}
}

// Two remarks saved at the same moment are two versions: the form that holds the first one does not overwrite the second.
func TestCoachRemark_versionsOfOneMoment(t *testing.T) {
	t.Parallel()
	r := newRemarkSite(t)
	first, err := r.writeOver(r.lukas, "eins", 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.writeOver(r.admin, "zwei", first.Version)
	if err != nil || second.Version == first.Version || second.Version == 0 {
		t.Fatalf("%v %v", second, err)
	}
	if _, err := r.writeOver(r.lukas, "drei", first.Version); status.Convert(err).Message() != "stale" {
		t.Errorf("over an older remark: %v", err)
	}
	if again, err := r.writeOver(r.lukas, "zwei", first.Version); err != nil || again.Version != second.Version {
		t.Errorf("the same text again changes nothing: %v %v", again, err)
	}
}
