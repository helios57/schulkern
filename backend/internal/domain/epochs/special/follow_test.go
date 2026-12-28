package special_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/special"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

var lessonStates = map[epochsv1.DayLessonState]string{
	epochsv1.DayLessonState_DAY_LESSON_STATE_HELD: "", epochsv1.DayLessonState_DAY_LESSON_STATE_DROPPED: " dropped",
	epochsv1.DayLessonState_DAY_LESSON_STATE_AWAY: " away", epochsv1.DayLessonState_DAY_LESSON_STATE_COVERED: " covered",
}

// on are the lessons of a day as a test reads them: "08:00 Title state (substitute)".
func on(list []*epochsv1.DayLesson, day int32) string {
	var out []string
	for _, l := range list {
		if l.Date.Day != day {
			continue
		}
		x := l.StartsAt + " " + l.Title + lessonStates[l.State]
		if l.SubstituteName != "" {
			x += " (" + l.SubstituteName + ")"
		}
		out = append(out, x)
	}
	return strings.Join(out, ", ")
}

// monday is what somebody reads of Monday 9 November in her special week, "none" without one. What it says takes place is what the calendar says.
func (s *site) monday(who, student string) string {
	s.t.Helper()
	list := s.weeks(s.as(who), student)
	if len(list) != 1 {
		return fmt.Sprintf("%d weeks", len(list))
	}
	var held []string
	for _, l := range list[0].Lessons {
		if l.Date.Day == 9 && l.State == epochsv1.DayLessonState_DAY_LESSON_STATE_HELD {
			held = append(held, l.Title)
		}
	}
	teacher := who
	if student != "" {
		teacher = ""
	}
	calendar := strings.Split(s.titles(student, teacher, 9), ", ")
	slices.Sort(calendar)
	slices.Sort(held)
	if got := strings.Join(held, ", "); got != strings.Join(calendar, ", ") {
		s.t.Errorf("the page says %q, the calendar %q", got, calendar)
	}
	return on(list[0].Lessons, 9)
}

func (s *site) changes(who, student string) string {
	s.t.Helper()
	out := must[*epochsv1.GetSpecialWeekResponse](s.t)(s.svc.GetSpecialWeek(s.as(who), &epochsv1.GetSpecialWeekRequest{EpochId: s.epoch, StudentId: student}))
	if len(out.Weeks) != 0 {
		s.t.Errorf("she has %d special weeks", len(out.Weeks))
	}
	return on(out.Changes, 9)
}

func (s *site) cover(d *epochsv1.SpecialDay, offering string, change func(r *epochsv1.SetOfferingCoverRequest)) ([]*epochsv1.SpecialClash, error) {
	r := &epochsv1.SetOfferingCoverRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: offering, Date: date(11, 9)}
	change(r)
	out, err := s.svc.SetOfferingCover(s.staff(authz.RoleSchoolAdmin), r)
	return out.GetClashes(), err
}

// The week of a teacher, of who stands in and of a child outside the special day is the answer of teacher_lessons and student_lessons, with what does not take
// place beside it: the same as in the calendar.
// @UJ-17.E236
func TestSpecialWeek_isTheDayAsItIs(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	emma, anna := s.student("Emma Vogel"), s.student("Anna Nussbaum")
	usual, teacher, title := s.normal(emma, anna)
	annas := s.parent(anna)
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	if w := s.weeks(s.as(teacher), ""); len(w) != 0 {
		t.Errorf("nothing of her week is another one, and she has %v", w)
	}
	// She holds a special offering in the afternoon; her usual one in the morning goes on for Anna.
	f := offer("Hütte bauen", 0, date(11, 9))
	f.TeacherIds, f.StartsAt, f.EndsAt = []string{teacher}, "13:30", "15:30"
	hut := s.offer(admin, d, f)
	if got := s.monday(teacher, ""); got != "08:00 "+title+", 13:30 Hütte bauen" {
		t.Errorf("the usual one and the special one: %q", got)
	}
	if got := s.changes(annas, anna); got != "" {
		t.Errorf("nothing changes for Anna, and her mother reads %q", got)
	}
	// Now both are in the morning: it is dropped, then somebody stands in.
	f.StartsAt, f.EndsAt = "08:00", "12:00"
	must[*epochsv1.SaveSpecialOfferingResponse](t)(s.svc.SaveSpecialOffering(admin, &epochsv1.SaveSpecialOfferingRequest{IdempotencyKey: key(), SpecialDayId: d.Id, OfferingId: hut.Id, RowVersion: hut.RowVersion, Fields: f}))
	must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.Dropped = true }))
	if got := s.monday(teacher, ""); got != "08:00 Hütte bauen, 08:00 "+title+" dropped" {
		t.Errorf("dropped, the teacher reads %q", got)
	}
	if got := s.changes(annas, anna); got != "08:00 "+title+" dropped" {
		t.Errorf("dropped, Anna's mother reads %q", got)
	}
	stand := s.user("Petra Lang")
	must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.SubstituteId = stand }))
	if got := s.monday(teacher, ""); got != "08:00 Hütte bauen, 08:00 "+title+" covered (Petra Lang)" {
		t.Errorf("covered, the teacher reads %q", got)
	}
	if got := s.monday(stand, ""); !strings.Contains(got, "08:00 "+title+" (Petra Lang)") {
		t.Errorf("who stands in reads %q", got)
	}
	if got := s.changes(annas, anna); got != "08:00 "+title+" (Petra Lang)" {
		t.Errorf("covered, Anna's mother reads %q", got)
	}
	if got := s.monday(s.parent(emma), emma); got != "" {
		t.Errorf("Emma has chosen nothing, and her mother reads %q", got)
	}
}

// All children of an offering are at the special day and its teacher holds nothing there: her week says that it does not take place.
func TestSpecialWeek_allChildrenAway(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	_, teacher, title := s.normal(s.student("Emma Vogel"), s.student("Leo Keller"))
	must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle, primary)))))
	if got := s.monday(teacher, ""); got != "08:00 "+title+" away" {
		t.Errorf("she reads %q", got)
	}
}

// Two teachers hold an offering: one is at a special offering at its time and somebody stands in for her, the other holds a special offering in the
// afternoon and keeps the usual one in the morning.
func TestSpecialDay_secondTeacherKeepsHers(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	usual, teacher, title := s.normal(s.student("Emma Vogel"), s.student("Anna Nussbaum"))
	second := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id <> $2::uuid AND last_name <> 'Lang' ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id, lead) VALUES ($1::uuid, $2::uuid, false)`, usual, second)
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	f := offer("Hütte bauen", 0, date(11, 9))
	f.TeacherIds = []string{teacher}
	s.offer(admin, d, f)
	f = offer("Tierspuren", 0, date(11, 9))
	f.TeacherIds, f.StartsAt, f.EndsAt = []string{second}, "13:30", "15:30"
	s.offer(admin, d, f)
	must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.SubstituteId = s.user("Petra Lang") }))
	if got := s.titles("", second, 9); got != title+", Tierspuren" && got != "Tierspuren, "+title {
		t.Errorf("the second teacher has %q", got)
	}
	if got := s.titles("", teacher, 9); got != "Hütte bauen" {
		t.Errorf("the first one has %q", got)
	}
}

// An offering that came with a copy is unseen by the family until the plan is confirmed: when it is dropped, the coach hears and the child does not.
func TestSpecialDay_droppedUnseen(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	anna := s.student("Anna Nussbaum")
	usual, teacher, _ := s.normal(s.student("Emma Vogel"), anna)
	account := s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY student_id LIMIT 1`)
	s.exec(`UPDATE students SET user_id = NULL WHERE user_id = $1::uuid`, account)
	s.exec(`UPDATE students SET user_id = $1::uuid WHERE student_id = $2::uuid`, account, anna)
	coach := s.id(`SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid`, anna)
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	f := offer("Hütte bauen", 0, date(11, 9))
	f.TeacherIds = []string{teacher}
	s.offer(admin, d, f)
	for _, x := range []struct {
		quiet bool
		child string
	}{{true, ""}, {false, "dropped"}} {
		s.exec(`UPDATE enrolments SET quiet = $2 WHERE offering_id = $1::uuid`, usual, x.quiet)
		s.exec(`DELETE FROM notifications`)
		must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.Dropped = true }))
		if a, b := s.told(account), s.told(coach); a != x.child || b != "dropped" {
			t.Errorf("unseen %v: the child heard %q, her coach %q", x.quiet, a, b)
		}
		must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) {}))
	}
}

// Whoever changes her class or her level and does not belong any more gives her place back; the first of the waitlist has it. Taking somebody out works
// whatever changed.
// @UJ-17.E238
func TestSpecialDay_whoBelongsNoMore(t *testing.T) {
	s := newSite(t)
	admin, ruth := s.staff(authz.RoleSchoolAdmin), s.as(s.user("Ruth Ammann"))
	hooks := &people.Hooks{}
	hooks.AddContacts(s.svc)
	office := people.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), "").WithHooks(hooks)
	emma, julia, ben, marco := s.student("Emma Vogel"), s.student("Julia Widmer"), s.student("Ben Kaufmann"), s.student("Marco Bieri")
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	hut := s.offer(ruth, d, offer("Hütte bauen", 1, date(11, 9)))
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, emma, true))
	s.exec(`INSERT INTO special_enrolments (offering_id, student_id, status, draw_position, entered_at) VALUES ($1::uuid, $2::uuid, 'WAITLISTED', 1, '2026-10-05'), ($1::uuid, $3::uuid, 'WAITLISTED', 2, '2026-10-05')`, hut.Id, julia, ben)
	s.exec(`DELETE FROM notifications`)
	who := func() string {
		return s.id(`SELECT coalesce(string_agg(st.first_name || ' ' || en.status, ', ' ORDER BY en.status, en.draw_position), '') FROM special_enrolments en JOIN students st USING (student_id) WHERE en.offering_id = $1::uuid`, hut.Id)
	}
	must[*corev1.SetStudentClassResponse](t)(office.SetStudentClass(admin, &corev1.SetStudentClassRequest{IdempotencyKey: key(), StudentId: emma, Grade: 9, ClassId: s.class("OS 8/9"), Reason: "test"}))
	if got := who(); got != "Julia CONFIRMED, Ben WAITLISTED" {
		t.Fatalf("after Emma changed the class: %s", got)
	}
	if a, b := s.told(s.parent(emma)), s.told(s.parent(julia)); a != "place" || b != "place" {
		t.Errorf("Emma's mother heard %q, Julia's %q", a, b)
	}
	// What no service tells of (a setting of the school moved the class): the next look at the offering gives the place free, and removing never fails.
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, julia, s.class("OS 8/9"))
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, julia, false)); got != none {
		t.Errorf("taken out: %v", got)
	}
	if got := who(); got != "Ben CONFIRMED" {
		t.Errorf("after Julia: %s", got)
	}
	refused[epochsv1.SpecialEnrolmentState](t, "whom it does not hold for", codes.NotFound, "student")(s.enrol(ruth, hut.Id, julia, true))
	s.exec(`UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, ben, s.class("OS 8/9"))
	if got := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, marco, true)); got != confirmed {
		t.Errorf("the place of a child who went: %v", got)
	}
	// The same by the level, which holds from a day on.
	level := s.id(`SELECT student_level_id($1::uuid, '2026-11-09', '2026-10-26')::text`, marco)
	other := s.id(`SELECT level_id::text FROM school_levels WHERE level_id <> $1::uuid ORDER BY grade_from DESC LIMIT 1`, level)
	f := s.week()
	f.Name, f.FirstDay, f.LastDay, f.Places = "Lager", date(11, 16), date(11, 16), []*epochsv1.SpecialDayPlace{{LevelId: level}}
	camp := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, f))))
	tent := s.offer(ruth, camp, offer("Zelt", 1, date(11, 16)))
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, tent.Id, marco, true))
	must[*corev1.SetStudentLevelResponse](t)(office.SetStudentLevel(admin, &corev1.SetStudentLevelRequest{IdempotencyKey: key(), StudentId: marco, LevelId: other}))
	if n := s.id(`SELECT count(*)::text FROM special_enrolments WHERE offering_id = $1::uuid`, tent.Id); n != "0" {
		t.Errorf("after the level changed %s enrolments", n)
	}
}

// An offering without children takes place on a special day unless the special day covers its level and its site; then it is dropped like the others, and the
// school admin finds it in the same list and can keep it.
// @UJ-17.E237
func TestSpecialDay_offeringWithoutChildren(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	usual, teacher, title := s.normal()
	level, spot := s.id(`SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1`), s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	other := s.id(`SELECT level_id::text FROM school_levels ORDER BY grade_from DESC LIMIT 1`)
	grid := s.id(`WITH g AS (INSERT INTO time_grids (name, site_id, level_id) VALUES ('Test', $1::uuid, $2::uuid) ON CONFLICT ON CONSTRAINT time_grids_scope_key DO UPDATE SET name = 'Test' RETURNING time_grid_id) SELECT time_grid_id::text FROM g`, spot, level)
	s.exec(`UPDATE module_offerings SET grid_id = $2::uuid, room_id = NULL WHERE offering_id = $1::uuid`, usual, grid)
	for _, x := range []struct {
		what    string
		place   *epochsv1.SpecialDayPlace
		covered bool
	}{
		{"another level", &epochsv1.SpecialDayPlace{SiteId: spot, LevelId: other}, false}, {"its level at its site", &epochsv1.SpecialDayPlace{SiteId: spot, LevelId: level}, true},
		{"its level", &epochsv1.SpecialDayPlace{LevelId: level}, true}, {"its site", &epochsv1.SpecialDayPlace{SiteId: spot}, true}, {"the whole school", &epochsv1.SpecialDayPlace{}, true},
	} {
		f := s.week()
		f.Places = []*epochsv1.SpecialDayPlace{x.place}
		d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, f))))
		mine := func(list []*epochsv1.SpecialClash) *epochsv1.SpecialClash {
			for _, c := range list {
				if c.OfferingId == usual {
					return c
				}
			}
			return nil
		}
		c := mine(must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Clashes)
		want, reads := title, "0 weeks"
		if x.covered {
			want, reads = "", "08:00 "+title+" dropped"
		}
		if got := s.titles("", teacher, 9); got != want || (c != nil) != x.covered || c != nil && (!c.Covered || c.Kept || c.Children != 0) {
			t.Errorf("%s: the calendar has %q, the list %v", x.what, got, c)
		}
		if got := s.monday(teacher, ""); got != reads {
			t.Errorf("%s: her week says %q", x.what, got)
		}
		for what, change := range map[string]func(r *epochsv1.SetOfferingCoverRequest){
			"kept and dropped": func(r *epochsv1.SetOfferingCoverRequest) { r.Kept, r.Dropped = true, true }, "a substitute for nobody": func(r *epochsv1.SetOfferingCoverRequest) { r.SubstituteId = s.user("Petra Lang") },
		} {
			if _, err := s.cover(d, usual, change); x.covered && code(err) != codes.InvalidArgument || !x.covered && code(err) != codes.NotFound {
				t.Errorf("%s, %s: %v", x.what, what, err)
			}
		}
		if x.covered {
			s.told(teacher)
			c = mine(must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.Kept = true })))
			if got := s.titles("", teacher, 9); got != title || !c.Kept || s.told(teacher) != "cover" {
				t.Errorf("%s, kept: %q, %v", x.what, got, c)
			}
			must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) {}))
			if got := s.titles("", teacher, 9); got != "" || s.told(teacher) != "cover" {
				t.Errorf("%s, taken back: %q", x.what, got)
			}
		}
		d = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Day
		must[*epochsv1.DeleteSpecialDayResponse](t)(s.svc.DeleteSpecialDay(admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
	}
}

// An offering whose teacher is away goes on for others: it is dropped or somebody stands in, and is no offering to keep.
func TestSpecialDay_keptIsForTheCoveredOnes(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	usual, teacher, _ := s.normal(s.student("Emma Vogel"), s.student("Anna Nussbaum"))
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	f := offer("Hütte bauen", 0, date(11, 9))
	f.TeacherIds = []string{teacher}
	s.offer(admin, d, f)
	refused[[]*epochsv1.SpecialClash](t, "kept", codes.InvalidArgument, "kept")(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.Kept = true }))
}

// A teacher who leaves hands her special offerings after her last day to the successor, also one the successor holds already; the decision that somebody
// stands in for her goes with it, because nobody is away any more.
func TestHandover(t *testing.T) {
	s := newSite(t)
	admin, bg := s.staff(authz.RoleSchoolAdmin), context.Background()
	usual, teacher, _ := s.normal(s.student("Emma Vogel"), s.student("Anna Nussbaum"))
	next := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND status = 'ACTIVE' AND user_id <> $2::uuid AND last_name <> 'Lang' ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher), teacher)
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	add := func(title string, day int, teachers ...string) string {
		f := offer(title, 0, date(11, day))
		f.TeacherIds = teachers
		return s.offer(admin, d, f).Id
	}
	hut, both, before := add("Hütte bauen", 9, teacher), add("Spuren", 11, teacher, next), add("Feuer", 10, next)
	must[[]*epochsv1.SpecialClash](t)(s.cover(d, usual, func(r *epochsv1.SetOfferingCoverRequest) { r.SubstituteId = s.user("Petra Lang") }))
	x := special.Handover{}
	units := func(last string) (out []string) {
		on := must[time.Time](t)(time.Parse(time.DateOnly, last))
		for _, u := range must[[]people.HandoverUnit](t)(x.Units(bg, s.pool, teacher, on)) {
			out = append(out, u.ID)
		}
		return out
	}
	if a, b, c := units("2026-11-08"), units("2026-11-09"), units("2026-11-11"); !slices.Equal(a, []string{hut, both}) || !slices.Equal(b, []string{both}) || len(c) != 0 {
		t.Fatalf("she hands over %v, %v, %v", a, b, c)
	}
	h := people.Handover{From: teacher, To: people.Taker{ID: next, Teaches: true}, LastDay: time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)}
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		b := notify.NewBatch("", s.clock.Now())
		for _, id := range units("2026-11-08") {
			if err := x.HandOver(bg, tx, s.clock.Now(), h, people.HandoverUnit{ID: id}, b); err != nil {
				return err
			}
		}
		if err := (offerings.Handover{}).End(bg, tx, s.clock.Now(), people.HandoverPlan{}, b); err != nil {
			return err
		}
		return b.Close(bg, tx)
	}); err != nil {
		t.Fatal(err)
	}
	if n := s.id(`SELECT count(*)::text FROM special_offering_teachers WHERE offering_id = ANY($1::uuid[]) AND user_id = $2::uuid`, []string{hut, both, before}, next); n != "3" || len(units("2026-11-08")) != 0 {
		t.Errorf("the successor holds %s, she %v", n, units("2026-11-08"))
	}
	if n := s.id(`SELECT count(*)::text FROM offering_substitutes`); n != "0" {
		t.Errorf("%s still stand in for somebody who is not away", n)
	}
}

// The days of the school year move and a child is no longer at the school on the special day: her place is free.
func TestYearMoved(t *testing.T) {
	s := newSite(t)
	admin, bg := s.staff(authz.RoleSchoolAdmin), context.Background()
	emma, julia := s.student("Emma Vogel"), s.student("Julia Widmer")
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	hut := s.offer(s.as(s.user("Ruth Ammann")), d, offer("Hütte bauen", 1, date(11, 9)))
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(admin, hut.Id, emma, true))
	s.exec(`INSERT INTO special_enrolments (offering_id, student_id, status, draw_position, entered_at) VALUES ($1::uuid, $2::uuid, 'WAITLISTED', 1, '2026-10-05')`, hut.Id, julia)
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(bg, `SET CONSTRAINTS ALL DEFERRED`); err != nil {
			return err
		}
		if _, err := tx.Exec(bg, `UPDATE student_enrollments SET class_id = $2::uuid WHERE student_id = $1::uuid`, emma, s.class("OS 8/9")); err != nil {
			return err
		}
		return special.YearMoved(bg, tx, people.YearMove{At: s.clock.Now()}, true)
	}); err != nil {
		t.Fatal(err)
	}
	if got := s.id(`SELECT string_agg(student_id::text || status, ' ') FROM special_enrolments WHERE offering_id = $1::uuid`, hut.Id); got != julia+"CONFIRMED" {
		t.Errorf("after the year moved: %s", got)
	}
}

// Beside the offerings her week has the agreed coaching appointments, for both sides, and a teacher's the fixed blocks of her grids, which stand unless the
// special days of the day hold for every level at every site of the grid; the calendar has the same blocks.
func TestSpecialWeek_blocksAndCoaching(t *testing.T) {
	s := newSite(t)
	admin := s.staff(authz.RoleSchoolAdmin)
	emma, anna := s.student("Emma Vogel"), s.student("Anna Nussbaum")
	_, teacher, _ := s.normal(emma, anna)
	grid := s.id(`SELECT default_time_grid_id()::text`)
	s.exec(`INSERT INTO coaching_grid_settings (grid_id, enabled, updated_at) VALUES ($1::uuid, true, '2026-10-01') ON CONFLICT (grid_id) DO UPDATE SET enabled = true`, grid)
	talk := func(repeat string, first string, last any, from string) {
		id := s.id(`INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, starts_at, ends_at, repeat, first_day, last_day, updated_at, row_version)
			VALUES ($1::uuid, $2::uuid, 2, $3::time, $3::time + interval '30 minutes', $4, $5::date, $6::date, '2026-10-01', 1) RETURNING appointment_id::text`, teacher, grid, from, repeat, first, last)
		s.exec(`INSERT INTO coaching_appointment_students (appointment_id, student_id) SELECT $1::uuid, x FROM unnest(ARRAY[$2::uuid, $3::uuid]) x`, id, emma, anna)
	}
	talk("BIWEEKLY", "2026-10-27", nil, "14:00")
	talk("BIWEEKLY", "2026-11-03", nil, "15:00") // the weeks beside it
	talk("ONCE", "2026-11-10", "2026-11-10", "16:00")
	coach := s.id(`SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, teacher)
	f := s.week(middle)
	look := func(what, wednesday string) {
		t.Helper()
		d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, f))))
		o := offer("Hütte bauen", 0, date(11, 9))
		o.TeacherIds = []string{teacher}
		s.offer(admin, d, o)
		hers, theirs := s.weeks(s.as(teacher), ""), s.weeks(s.as(s.parent(emma)), emma)
		if len(hers) != 1 || len(theirs) != 1 {
			t.Fatalf("%s: %d and %d weeks", what, len(hers), len(theirs))
		}
		if got := on(hers[0].Lessons, 10); got != "14:00 Anna Nussbaum, Emma Vogel, 16:00 Anna Nussbaum, Emma Vogel" {
			t.Errorf("%s: the coach reads %q", what, got)
		}
		if got := on(theirs[0].Lessons, 10); got != "14:00 "+coach+", 16:00 "+coach {
			t.Errorf("%s: Emma's mother reads %q", what, got)
		}
		calendar := "Coaching"
		if wednesday != "11:00 Coaching" {
			calendar = ""
		}
		if got, has := on(hers[0].Lessons, 11), s.titles("", teacher, 11); got != wednesday || has != calendar {
			t.Errorf("%s: the block is %q, in the calendar %q", what, got, has)
		}
		if got := on(theirs[0].Lessons, 11); got != "" {
			t.Errorf("%s: a block of the usual grid holds for Emma: %q", what, got)
		}
		d = must[*epochsv1.GetSpecialDayResponse](t)(s.svc.GetSpecialDay(admin, &epochsv1.GetSpecialDayRequest{SpecialDayId: d.Id})).Day
		must[*epochsv1.DeleteSpecialDayResponse](t)(s.svc.DeleteSpecialDay(admin, &epochsv1.DeleteSpecialDayRequest{IdempotencyKey: key(), SpecialDayId: d.Id, RowVersion: d.RowVersion}))
	}
	look("one class", "11:00 Coaching")
	levels := strings.Fields(s.id(`SELECT string_agg(level_id::text, ' ' ORDER BY grade_from) FROM school_levels`))
	for _, id := range levels[1:] {
		f.Places = append(f.Places, &epochsv1.SpecialDayPlace{LevelId: id})
	}
	look("all levels but one", "11:00 Coaching")
	f.Places = append(f.Places, &epochsv1.SpecialDayPlace{LevelId: levels[0]})
	look("every level", "11:00 Coaching dropped")
	f = s.week()
	f.Places = []*epochsv1.SpecialDayPlace{{}}
	look("the whole school", "11:00 Coaching dropped")
}

// A child who comes to the school after the first day of an offering stands in the list of its children, with her place and without one.
func TestSpecialDay_whoComesLater(t *testing.T) {
	s := newSite(t)
	admin, ruth := s.staff(authz.RoleSchoolAdmin), s.as(s.user("Ruth Ammann"))
	emma, julia := s.student("Emma Vogel"), s.student("Julia Widmer")
	s.exec(`UPDATE student_enrollments SET active_period = daterange('2026-11-11', upper(active_period)) WHERE student_id = ANY($1::uuid[])`, []string{emma, julia})
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	hut := s.offer(ruth, d, offer("Hütte bauen", 0, date(11, 9), date(11, 11)))
	must[epochsv1.SpecialEnrolmentState](t)(s.enrol(ruth, hut.Id, emma, true))
	got := map[string]epochsv1.SpecialEnrolmentState{}
	for _, c := range must[*epochsv1.ListSpecialParticipantsResponse](t)(s.svc.ListSpecialParticipants(ruth, &epochsv1.ListSpecialParticipantsRequest{OfferingId: hut.Id})).Children {
		if c.ClassName == middle {
			got[c.StudentId] = c.State
		}
	}
	if a, ok := got[emma]; !ok || a != confirmed {
		t.Errorf("Emma with her place: %v %v", ok, a)
	}
	if b, ok := got[julia]; !ok || b != none {
		t.Errorf("Julia, who may still be enrolled: %v %v", ok, b)
	}
}

// Nobody enrols the own child as staff, neither as her coach nor in the office, inside the window or outside; as her mother she does.
func TestSpecialDay_ownChild(t *testing.T) {
	s := newSite(t)
	admin, emma := s.staff(authz.RoleSchoolAdmin), s.student("Emma Vogel")
	coach := s.id(`SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid`, emma)
	secretary := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSecretary), int32(authz.RoleSchoolAdmin))
	d := must[*epochsv1.SpecialDay](t)(s.release(admin, must[*epochsv1.SpecialDay](t)(s.save(admin, nil, s.week(middle)))))
	hut := s.offer(s.as(s.user("Ruth Ammann")), d, offer("Hütte bauen", 0, date(11, 9))).Id
	in := func(user string, roles authz.Role) context.Context {
		return session.WithPrincipal(context.Background(), session.Principal{UserID: user, SessionID: "s", Roles: roles})
	}
	s.at(10, 12, 9) // the window is open
	for user, role := range map[string]authz.Role{coach: authz.RoleTeacher, secretary: authz.RoleSecretary} {
		must[epochsv1.SpecialEnrolmentState](t)(s.enrol(in(user, role), hut, emma, true)) // a child of somebody else
		s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-08-01', '2026-08-01') RETURNING guardian_id)
			INSERT INTO student_guardians SELECT $2::uuid, guardian_id, true, true, false, false, false, false, '[2026-08-01,)' FROM g`, user, emma)
		for _, enrolled := range []bool{true, false} {
			refused[epochsv1.SpecialEnrolmentState](t, "her own child", codes.PermissionDenied, "student")(s.enrol(in(user, role), hut, emma, enrolled))
		}
		mother := in(user, authz.RoleGuardian)
		if a, b := must[epochsv1.SpecialEnrolmentState](t)(s.enrol(mother, hut, emma, false)), must[epochsv1.SpecialEnrolmentState](t)(s.enrol(mother, hut, emma, true)); a != none || b != confirmed {
			t.Errorf("as her mother: %v, %v", a, b)
		}
	}
	s.at(10, 20, 9) // and closed
	refused[epochsv1.SpecialEnrolmentState](t, "outside the window", codes.PermissionDenied, "student")(s.enrol(in(secretary, authz.RoleSecretary), hut, emma, false))
}
