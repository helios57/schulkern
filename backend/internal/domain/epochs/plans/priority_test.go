package plans_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	ruleSchool = epochsv1.PriorityRule_PRIORITY_RULE_SCHOOL
	ruleNone   = epochsv1.PriorityRule_PRIORITY_RULE_NONE
	ruleLast   = epochsv1.PriorityRule_PRIORITY_RULE_LAST_OF_LEVEL
	ruleGrades = epochsv1.PriorityRule_PRIORITY_RULE_GRADES
)

func priority(rule epochsv1.PriorityRule, grades ...int32) *epochsv1.PlacePriority {
	return &epochsv1.PlacePriority{Rule: rule, Grades: grades}
}

// grade puts a student (a user) into a grade for all her enrolments.
func (s *site) grade(user string, grade int) {
	s.exec2(`UPDATE student_enrollments SET grade = $2 WHERE student_id = (SELECT student_id FROM students WHERE user_id = $1::uuid)`, user, grade)
}

func (s *site) schoolPriority(p *epochsv1.PlacePriority) error {
	_, err := plans.NewEnrolmentRuleService(s.svc).SavePlacePriority(s.schoolAdmin(), &epochsv1.SavePlacePriorityRequest{IdempotencyKey: key(), Priority: p})
	return err
}

// offeringPriority saves the form of an offering with another rule as the school admin.
func (s *site) offeringPriority(offering string, p *epochsv1.PlacePriority, more ...func(*epochsv1.OfferingFields)) error {
	s.t.Helper()
	got, err := s.off.GetOffering(s.schoolAdmin(), &epochsv1.GetOfferingRequest{OfferingId: offering})
	if err != nil {
		s.t.Fatal(err)
	}
	f := proto.Clone(got.Offering.Fields).(*epochsv1.OfferingFields)
	f.Priority = p
	for _, m := range more {
		m(f)
	}
	_, err = s.off.UpdateOffering(s.schoolAdmin(), &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: offering, Fields: f})
	return err
}

// UJ-02.S117, REQ-CUST-ACAD-090: the grades with priority are drawn first, then the others, each in the order of the lottery; without a rule the
// draw is the lottery's alone, and an offering overrides the school's default also with nobody.
func TestPriority_draw(t *testing.T) {
	t.Parallel()
	grades := []int{9, 10, 11, 12, 11}
	for name, c := range map[string]struct {
		school, own *epochsv1.PlacePriority
		first       []int32
	}{
		"no rule at all":                     {nil, nil, nil},
		"the school says nobody":             {priority(ruleNone), nil, nil},
		"the last grade of the level":        {priority(ruleLast), nil, []int32{12}},
		"grades the school chose":            {priority(ruleGrades, 11, 9, 11), nil, []int32{9, 11}},
		"grades of the offering":             {priority(ruleLast), priority(ruleGrades, 11), []int32{11}},
		"nobody here, whatever the school":   {priority(ruleGrades, 11), priority(ruleNone), nil},
		"a grade nobody of the requests has": {nil, priority(ruleGrades, 3), []int32{3}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			users := s.students(len(grades))
			limited := s.offer("Töpfern", 2, 4, 4, 2, true)
			byStudent := map[string]string{}
			gradeOf := map[string]int32{}
			var students []string
			for i, u := range users {
				s.grade(u, grades[i])
				st := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, u)
				byStudent[st], gradeOf[st] = u, int32(grades[i])
				students = append(students, st)
			}
			if c.school != nil {
				if err := s.schoolPriority(c.school); err != nil {
					t.Fatal(err)
				}
			}
			if c.own != nil {
				if err := s.offeringPriority(limited, c.own); err != nil {
					t.Fatal(err)
				}
			}
			for _, u := range users {
				if _, err := s.enrol(s.as(u), limited, ""); err != nil {
					t.Fatal(err)
				}
			}
			_, closes := s.closes()
			if err := s.draw(closes); err != nil {
				t.Fatal(err)
			}
			lottery := plans.Lottery(s.epochSeed(2), limited, students)
			var want []string
			for _, first := range []bool{true, false} {
				for _, st := range lottery {
					if slices.Contains(c.first, gradeOf[st]) == first {
						want = append(want, st)
					}
				}
			}
			if len(c.first) == 0 && !slices.Equal(want, lottery) {
				t.Fatal("without a rule the order is the lottery's")
			}
			for i, st := range want {
				state, pos := s.status(byStudent[st], limited)
				if wantState := map[bool]string{true: "CONFIRMED", false: "WAITLISTED"}[i < 2]; state != wantState || pos != i+1 {
					t.Errorf("place %d: %s at %d, want %s", i+1, state, pos, wantState)
				}
			}
			// The notice names the grades only to somebody without the priority, when somebody with it had a place.
			reason := len(c.first) > 0 && slices.Contains(c.first, gradeOf[want[0]])
			for i, st := range want[2:] {
				var params []byte
				if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`,
					plans.KindDrawResult, byStudent[st]).Scan(&params); err != nil {
					t.Fatal(err)
				}
				got, err := notify.ParseParams(params)
				if err != nil {
					t.Fatal(err)
				}
				if told := got.Subject != ""; told != (reason && !slices.Contains(c.first, gradeOf[st])) {
					t.Errorf("waitlist %d (grade %d): the notice says %q", i+1, gradeOf[st], got.Subject)
				}
			}
		})
	}
}

func (s *site) priorityOf(offering string) []int32 {
	s.t.Helper()
	got, err := s.off.GetOffering(s.schoolAdmin(), &epochsv1.GetOfferingRequest{OfferingId: offering})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Offering.PriorityGrades
}

// UJ-02.S117, E108: after the draw its rule stands: no change of the school or of the offering moves anybody, a student with priority who asks
// later stands before the others, and a freed place goes to her.
func TestPriority_waitlistAndFixedDraw(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	users := s.students(4)
	for i, g := range []int{9, 10, 11, 11} {
		s.grade(users[i], g)
	}
	limited := s.offer("Töpfern", 2, 4, 4, 1, true)
	if err := s.offeringPriority(limited, priority(ruleGrades, 11)); err != nil {
		t.Fatal(err)
	}
	for _, u := range users[:3] {
		if _, err := s.enrol(s.as(u), limited, ""); err != nil {
			t.Fatal(err)
		}
	}
	_, closes := s.closes()
	if err := s.draw(closes); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.status(users[2], limited); st != "CONFIRMED" {
		t.Fatalf("grade 11 is %s", st)
	}
	admin := plans.NewAdminService(s.svc)
	student := func(u string) string {
		return s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, u)
	}
	roster, err := admin.AddToWaitlist(s.schoolAdmin(), &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: limited, StudentId: student(users[3])})
	if err != nil {
		t.Fatal(err)
	}
	if len(roster.Offering.Waitlist) != 3 || roster.Offering.Waitlist[0].StudentId != student(users[3]) {
		t.Fatalf("the waitlist: %v", roster.Offering.Waitlist)
	}
	plan, err := s.svc.GetPlan(s.as(users[3]), &epochsv1.GetPlanRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)})
	if err != nil || plan.Plan.Enrolments[0].WaitlistPosition != 1 {
		t.Fatalf("her place: %v %v", plan.GetPlan(), err)
	}
	// Later settings: the offering keeps what it was drawn with, and its own rule is fixed.
	if err := s.schoolPriority(priority(ruleGrades, 9)); err != nil {
		t.Fatal(err)
	}
	if err := s.offeringPriority(limited, priority(ruleNone)); status.Convert(err).Message() != "drawn" {
		t.Fatalf("a change after the draw: %v", err)
	}
	s.exec2(`UPDATE module_offerings SET priority_grades = '{9}' WHERE offering_id = $1::uuid`, limited)
	if got := s.priorityOf(limited); !slices.Equal(got, []int32{11}) {
		t.Fatalf("the priority after the draw: %v", got)
	}
	// Another change of the form is no change of the rule. Two more places: hers first, then the lottery's next.
	if err := s.offeringPriority(limited, nil, func(f *epochsv1.OfferingFields) { f.MaxParticipants = 2 }); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.status(users[3], limited); st != "CONFIRMED" {
		t.Fatalf("the freed place: she is %s", st)
	}
}

// UJ-02.S117, E108: from the close of the window on an offering keeps who had priority, whether it was drawn or everybody had a place, alone or
// in a series, also when the series is dissolved: another default changes neither the grades nor the waitlist, and no rule is accepted.
func TestPriority_settledPlacesKeepTheirGrades(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		series, dissolve bool
		// asked are the grades of the requests before the close, later of those who come on the waitlist after it.
		asked, later  []int
		before, after *epochsv1.PlacePriority
		want          []int32
		// first is the grade that stands on top of the waitlist.
		first int
	}{
		"everybody had a place, nobody had priority":     {asked: []int{10}, later: []int{9, 11}, after: priority(ruleGrades, 11), first: 9},
		"everybody had a place, 11 had priority":         {asked: []int{10}, later: []int{9, 11}, before: priority(ruleGrades, 11), after: priority(ruleNone), want: []int32{11}, first: 11},
		"nobody asked":                                   {later: []int{12, 9, 11}, before: priority(ruleGrades, 11), after: priority(ruleGrades, 9), want: []int32{11}, first: 11},
		"a series that was drawn":                        {series: true, asked: []int{9, 10, 11}, before: priority(ruleGrades, 11), after: priority(ruleNone), want: []int32{11}},
		"a dissolved series":                             {series: true, dissolve: true, asked: []int{9, 10, 11}, before: priority(ruleGrades, 11), after: priority(ruleNone), want: []int32{11}},
		"a dissolved series where everybody had a place": {series: true, dissolve: true, asked: []int{10}, before: priority(ruleGrades, 11), after: priority(ruleGrades, 9), want: []int32{11}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var s *site
			var offs []string
			if c.series {
				w := newPlacesWorld(t)
				if err := w.setMax(w.offs[0], 1); err != nil {
					t.Fatal(err)
				}
				s, offs = w.site, w.offs
			} else {
				s = newSite(t)
				offs = []string{s.offer("Töpfern", 2, 4, 4, 1, true)}
			}
			if c.before != nil {
				if err := s.schoolPriority(c.before); err != nil {
					t.Fatal(err)
				}
			}
			users := s.students(len(c.asked) + len(c.later))
			for i, u := range users {
				s.grade(u, slices.Concat(c.asked, c.later)[i])
			}
			for _, u := range users[:len(c.asked)] {
				if _, err := s.enrol(s.as(u), offs[0], ""); err != nil {
					t.Fatal(err)
				}
			}
			_, closes := s.closes()
			if err := s.draw(closes); err != nil {
				t.Fatal(err)
			}
			if c.dissolve {
				if _, err := s.off.DissolveOfferingSeries(s.schoolAdmin(), &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: offs[0]}); err != nil {
					t.Fatal(err)
				}
			}
			top := func() int {
				return s.count(`SELECT coalesce((SELECT se.grade FROM enrolments en JOIN epoch_plans pl USING (plan_id) JOIN student_enrollments se USING (student_id)
					WHERE en.offering_id = $1::uuid AND en.status = 'WAITLISTED' ORDER BY stands_behind(en.offering_id, en.plan_id), en.draw_position LIMIT 1), 0)::integer`, offs[0])
			}
			for _, u := range users[len(c.asked):] {
				// The place is taken by hand when nobody asked; then each comes on the waitlist.
				st := s.id(`SELECT student_id::text FROM students WHERE user_id = $1::uuid`, u)
				_, err := plans.NewAdminService(s.svc).AddToWaitlist(s.schoolAdmin(), &epochsv1.AddToWaitlistRequest{IdempotencyKey: key(), OfferingId: offs[0], StudentId: st})
				if status.Convert(err).Message() == "not_full" {
					_, err = s.svc.Enrol(s.schoolAdmin(), &epochsv1.EnrolRequest{IdempotencyKey: key(), OfferingId: offs[0], StudentId: st})
					s.exec2(`UPDATE enrolments SET status = 'CONFIRMED', warnings = '{}' WHERE offering_id = $1::uuid`, offs[0])
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(c.later) > 0 && top() != c.first {
				t.Fatalf("grade %d is on top, want %d", top(), c.first)
			}
			if err := s.schoolPriority(c.after); err != nil {
				t.Fatal(err)
			}
			if len(c.later) > 0 && top() != c.first {
				t.Errorf("another default put grade %d on top", top())
			}
			for i, o := range offs {
				got, err := s.off.GetOffering(s.schoolAdmin(), &epochsv1.GetOfferingRequest{OfferingId: o})
				if err != nil || !got.Offering.PriorityFixed || !slices.Equal(got.Offering.PriorityGrades, c.want) {
					t.Errorf("offering %d: %v, fixed %v, %v", i+1, got.GetOffering().GetPriorityGrades(), got.GetOffering().GetPriorityFixed(), err)
				}
				if err := s.offeringPriority(o, priority(ruleGrades, 12)); status.Convert(err).Message() != "drawn" {
					t.Errorf("offering %d takes a new rule: %v", i+1, err)
				}
			}
		})
	}
}

// UJ-02.S117: the default changes in the middle of the draw, held at the requests: an offering alone and a series are sorted by the very grades
// they keep.
func TestPriority_defaultChangesDuringTheDraw(t *testing.T) {
	t.Parallel()
	for name, series := range map[string]bool{"an offering alone": false, "a whole-year series": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			var s *site
			var offering string
			if series {
				w := newPlacesWorld(t)
				if err := w.setMax(w.offs[0], 1); err != nil {
					t.Fatal(err)
				}
				s, offering = w.site, w.offs[0]
			} else {
				s = newSite(t)
				offering = s.offer("Töpfern", 2, 4, 4, 1, true)
			}
			users := s.students(4)
			for i, g := range []int{9, 9, 11, 11} {
				s.grade(users[i], g)
				if _, err := s.enrol(s.as(users[i]), offering, ""); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.schoolPriority(priority(ruleGrades, 9)); err != nil {
				t.Fatal(err)
			}
			_, closes := s.closes()
			held, err := s.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = held.Rollback(ctx) }()
			if _, err := held.Exec(ctx, `SELECT 1 FROM enrolments WHERE offering_id = $1::uuid ORDER BY enrolment_id FOR UPDATE`, offering); err != nil {
				t.Fatal(err)
			}
			drawn := make(chan error, 1)
			go func() { drawn <- s.draw(closes) }()
			testfx.Eventually(t, "the draw waits for the requests", func() bool {
				return s.count(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
			})
			if err := s.schoolPriority(priority(ruleGrades, 11)); err != nil {
				t.Fatal(err)
			}
			if err := held.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-drawn; err != nil {
				t.Fatal(err)
			}
			if got := s.priorityOf(offering); len(got) != 1 {
				t.Fatalf("the offering keeps %v", got)
			}
			if n := s.count(`SELECT count(*) FROM enrolments en JOIN epoch_plans pl USING (plan_id) JOIN student_enrollments se USING (student_id)
				JOIN module_offerings o USING (offering_id) WHERE en.offering_id = $1::uuid AND (se.grade = ANY(o.settled_priority)) <> (en.draw_position <= 2)`, offering); n != 0 {
				t.Errorf("%d students stand against the grades the offering keeps", n)
			}
		})
	}
}

// UJ-02.S117: a whole-year series has one draw and so one rule: a save on one offering writes it on all.
func TestPriority_series(t *testing.T) {
	t.Parallel()
	w := newPlacesWorld(t)
	if err := w.setMax(w.offs[1], 1); err != nil {
		t.Fatal(err)
	}
	for i, u := range w.users[:3] {
		w.grade(u, 9+i)
	}
	if err := w.offeringPriority(w.offs[2], priority(ruleGrades, 11)); err != nil {
		t.Fatal(err)
	}
	for _, o := range w.offs {
		if got := w.priorityOf(o); !slices.Equal(got, []int32{11}) {
			t.Fatalf("an offering of the series: %v", got)
		}
	}
	for _, u := range w.users[:3] {
		if _, err := w.enrol(w.as(u), w.offs[0], ""); err != nil {
			t.Fatal(err)
		}
	}
	w.drawAt(2)
	if got := w.states(w.users[2]); !slices.Equal(got, all("CONFIRMED", 4)) {
		t.Fatalf("grade 11: %v", got)
	}
	for _, u := range w.users[:2] {
		if got := w.states(u); !slices.Equal(got, all("WAITLISTED", 4)) {
			t.Fatalf("without priority: %v", got)
		}
	}
	if err := w.offeringPriority(w.offs[3], priority(ruleNone)); status.Convert(err).Message() != "drawn" {
		t.Fatalf("a change after the draw of the series: %v", err)
	}
}

// UJ-02.S116, E108: who sets what, and what is refused.
func TestPriority_settings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	rules := plans.NewEnrolmentRuleService(s.svc)
	limited := s.offer("Töpfern", 2, 4, 4, 2, true)
	teacher := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`))
	got, err := rules.GetPlacePriority(teacher, &epochsv1.GetPlacePriorityRequest{})
	if err != nil || got.Priority.Rule != ruleNone || len(got.Grids) == 0 || len(got.Grids[0].Grades) != 0 {
		t.Fatalf("nothing set: %v %v", got, err)
	}
	if _, err := rules.SavePlacePriority(teacher, &epochsv1.SavePlacePriorityRequest{IdempotencyKey: key(), Priority: priority(ruleLast)}); code(err) != codes.PermissionDenied {
		t.Errorf("a teacher sets the school's default: %v", err)
	}
	for _, bad := range []*epochsv1.PlacePriority{nil, priority(ruleSchool), priority(ruleGrades), priority(ruleGrades, 13), priority(ruleNone, 11), priority(ruleLast, 11)} {
		if err := s.schoolPriority(bad); status.Convert(err).Message() != "priority" {
			t.Errorf("the school's default %v: %v", bad, err)
		}
	}
	for _, bad := range []*epochsv1.PlacePriority{{}, priority(ruleLast), priority(ruleGrades), priority(ruleGrades, -1), priority(ruleSchool, 11)} {
		if err := s.offeringPriority(limited, bad); status.Convert(err).Message() != "priority" {
			t.Errorf("the rule of an offering %v: %v", bad, err)
		}
	}
	// The last grade of each level: in a grid of a level only its own, in one without a level every level's.
	level := s.id(`INSERT INTO time_grids (name, level_id) SELECT 'Raster der Stufe', level_id FROM school_levels WHERE 9 BETWEEN grade_from AND grade_to RETURNING time_grid_id::text`)
	saved, err := rules.SavePlacePriority(s.schoolAdmin(), &epochsv1.SavePlacePriorityRequest{IdempotencyKey: key(), Priority: priority(ruleLast)})
	if err != nil || len(saved.Grids) != 2 {
		t.Fatalf("the last grade of each level: %v %v", saved, err)
	}
	for _, g := range saved.Grids {
		if one := slices.Equal(g.Grades, []int32{12}); one != (g.GridId == level) || !slices.Contains(g.Grades, 12) {
			t.Errorf("the last grades of a grid (with a level: %v): %v", g.GridId == level, g.Grades)
		}
	}
	audits := func() int {
		return s.count(`SELECT count(*) FROM admin_audit_log WHERE field = $1 AND after_value = '10,11'`, plans.PriorityAuditField)
	}
	for range 2 {
		if err := s.schoolPriority(priority(ruleGrades, 11, 10)); err != nil {
			t.Fatal(err)
		}
	}
	if audits() != 1 || !slices.Equal(s.priorityOf(limited), []int32{10, 11}) {
		t.Fatalf("%d audit rows, the offering has %v", audits(), s.priorityOf(limited))
	}
	// Another teacher does not change it; without a maximum there is no priority to show; a save without the field leaves the rule.
	other := s.as(s.id(`SELECT user_id::text FROM users WHERE roles = $1 AND user_id <> (SELECT owner_user_id FROM modules WHERE title = 'Töpfern') ORDER BY user_id LIMIT 1`, int32(authz.RoleTeacher)))
	info, err := s.off.GetOffering(other, &epochsv1.GetOfferingRequest{OfferingId: limited})
	if err != nil || info.Offering.Fields.Priority.Rule != ruleSchool {
		t.Fatalf("read by another teacher: %v %v", info, err)
	}
	if _, err := s.off.UpdateOffering(other, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: limited, Fields: info.Offering.Fields}); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher: %v", err)
	}
	if err := s.offeringPriority(limited, priority(ruleNone)); err != nil {
		t.Fatal(err)
	}
	if err := s.offeringPriority(limited, nil); err != nil || len(s.priorityOf(limited)) != 0 {
		t.Fatalf("a save without the field: %v, %v", err, s.priorityOf(limited))
	}
	if err := s.offeringPriority(limited, priority(ruleSchool), func(f *epochsv1.OfferingFields) { f.MaxParticipants = 0 }); err != nil || len(s.priorityOf(limited)) != 0 {
		t.Fatalf("without a maximum: %v, %v", err, s.priorityOf(limited))
	}
}

// UJ-02.S116: whoever asked for a place hears that others go first now, with the school's own label of the grade.
func TestPriority_notices(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.exec2(`INSERT INTO grade_labels (grade, label) VALUES (11, '11H') ON CONFLICT (grade) DO UPDATE SET label = '11H'`)
	s.exec2(`DELETE FROM grade_labels WHERE grade = 9`)
	limited := s.offer("Töpfern", 2, 4, 4, 2, true)
	user := s.students(1)[0]
	if _, err := s.enrol(s.as(user), limited, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.offeringPriority(limited, priority(ruleGrades, 9, 11)); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2::uuid`, offerings.KindOfferingChanged, user).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	params, err := notify.ParseParams(raw)
	if err != nil {
		t.Fatal(err)
	}
	text := offerings.Renderers()[offerings.KindOfferingChanged].Render(i18n.DeCH, notify.View{Params: params}).What
	if !strings.Contains(text, "Vortritt für Klassenstufen: niemand → OS 7, 11H") {
		t.Errorf("the notice: %q", text)
	}
	st := func(own bool) *notify.Student {
		return &notify.Student{FirstName: "Nora", LastName: "Keller", Sight: authz.StudentSight{Own: own, Guardian: !own}}
	}
	for _, c := range []struct {
		before, subject string
		own             bool
		want            string
	}{
		{"waitlisted", "11:11H", true, "«Robotik»: Die Plätze gingen zuerst an die Klassenstufe 11H. Du bist auf der Warteliste."},
		{"waitlisted", "10:10H,11:11H", false, "«Robotik»: Die Plätze gingen zuerst an die Klassenstufen 10H, 11H. Nora ist auf der Warteliste."},
		{"moved", "11:11H", true, "Die Plätze gingen zuerst an die Klassenstufe 11H. Du bist bei der Ziehung auf der Warteliste von «Robotik» und stattdessen in «Zeichnen» eingeschrieben."},
	} {
		got := plans.DrawRenderers()[plans.KindDrawResult].Render(i18n.DeCH, notify.View{Kind: plans.KindDrawResult, Student: st(c.own),
			Params: notify.Params{Before: c.before, After: "Robotik", Subject: c.subject, Message: "Zeichnen"}})
		if got.What != c.want {
			t.Errorf("%s: %q", c.before, got.What)
		}
	}
}
