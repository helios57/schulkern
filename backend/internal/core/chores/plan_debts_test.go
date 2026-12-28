package chores_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/chores"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// What the lists owe to each child (REQ-CUST-OPS-040 to -044): each proposal has a day of its own, what counted stays, and what concerns one child follows her level.

func (l *list) at(d, hour int) { l.clock.Set(time.Date(2026, 11, d, hour, 0, 0, 0, clock.Zurich)) }

// gives gives a chore for a day.
func (l *list) gives(ctx context.Context, name, chore string, d *commonv1.LocalDate) string {
	l.t.Helper()
	id, err := l.give(ctx, name, chore, &corev1.AssignChoreRequest{Day: d})
	l.must(err)
	return id
}

func dailyList(t *testing.T) (*list, context.Context) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily, Again: true})
	return l, l.as(seed.TeacherNamed("Lang").Person())
}

// Two skipped chores of one child: each brings its extra chore on a day of its own, a chore she has anyway stays what it is, and everything comes to an end.
//
// @UJ-19.E65
func TestDebts_twoSkipped(t *testing.T) {
	l, petra := dailyList(t)
	for _, c := range []*corev1.Chore{{Name: "Küche", Extra: true}, {Name: "oben"}, {Name: "unten"}} {
		l.must(l.add(petra, c))
	}
	mo, tu, we, th := day(2026, 11, 9), day(2026, 11, 10), day(2026, 11, 11), day(2026, 11, 12)
	oben, unten := l.gives(petra, "Finn Gerber", "oben", mo), l.gives(petra, "Finn Gerber", "unten", mo)
	l.at(10, 8)
	l.must(l.mark(petra, oben, gone))
	l.must(l.mark(petra, unten, gone))
	p := l.plan(petra, tu, "")
	if a, b := said(p, tu), said(p, we); a != "Küche: Finn G.?* +1 | oben: Finn G.? +1 | unten: Finn G.? +1" || b != "Küche: Finn G.?* +1 | oben:  +1 | unten:  +1" {
		t.Errorf("two skipped chores: %s / %s", a, b)
	}
	// On Tuesday the kitchen is hers anyway: that counts, and both extras move on.
	usual := l.gives(petra, "Finn Gerber", "Küche", tu)
	p = l.plan(petra, tu, "")
	if a, b, c := said(p, tu), said(p, we), said(p, th); !strings.HasPrefix(a, "Küche: Finn G. |") || !strings.HasPrefix(b, "Küche: Finn G.?* ") || !strings.HasPrefix(c, "Küche: Finn G.?* ") {
		t.Errorf("the kitchen is hers on Tuesday: %s / %s / %s", a, b, c)
	}
	// A page that still shows the old proposal does not turn it into the extra one.
	if _, err := l.give(petra, "Finn Gerber", "Küche", &corev1.AssignChoreRequest{Day: tu, AgainOf: oben, Extra: true}); message(err) != "has_it" {
		t.Errorf("the usual chore became the extra one: %v", err)
	}
	if n := l.count(`SELECT count(*) FROM chore_assignments WHERE assignment_id = $1::uuid AND NOT extra AND again_of IS NULL`, usual); n != 1 {
		t.Error("the usual chore is another one now")
	}
	take := func(chore, of string, extra bool, d *commonv1.LocalDate) {
		t.Helper()
		_, err := l.give(petra, "Finn Gerber", chore, &corev1.AssignChoreRequest{Day: d, AgainOf: of, Extra: extra})
		l.must(err)
	}
	take("oben", oben, false, tu)
	take("unten", unten, false, tu)
	take("Küche", oben, true, we)
	take("Küche", unten, true, th)
	l.at(13, 8)
	p = l.plan(petra, day(2026, 11, 13), "")
	for _, d := range p.Days {
		if strings.Contains(said(p, d.Day), "?") {
			t.Errorf("still proposed: %s", said(p, d.Day))
		}
	}
	if n := count(p, "Finn"); n != 3 {
		t.Errorf("Finn has %d, want 3: the kitchen of Tuesday and what he made up for", n)
	}
}

// What the list says now holds from now on: a chore marked as the extra one and the making up switched on bring nothing for the days before, and another part of
// the day changes nothing that counted.
func TestDebts_fromNowOn(t *testing.T) {
	l, petra := dailyList(t)
	karin := l.as(seed.Karin)
	l.must(l.add(petra, &corev1.Chore{Name: "Küche"}))
	l.must(l.add(petra, &corev1.Chore{Name: "oben", Parts: []corev1.DayPart{corev1.DayPart_DAY_PART_MORNING}}))
	mo, tu, we := day(2026, 11, 9), day(2026, 11, 10), day(2026, 11, 11)
	finn := l.gives(petra, "Finn Gerber", "Küche", mo)
	l.gives(petra, "Norah Keller", "oben", mo)
	l.week[l.pupils["Norah Keller"]] = map[time.Weekday]presence.Halves{time.Monday: {Morning: true}, time.Tuesday: {Morning: true}}
	l.at(10, 8)
	l.must(l.mark(petra, finn, gone))
	change := func(c *corev1.Chore) {
		t.Helper()
		_, err := l.svc.ChangeChore(petra, &corev1.ChangeChoreRequest{IdempotencyKey: key(), Chore: c})
		l.must(err)
	}
	change(&corev1.Chore{Id: l.chores["Küche"], Name: "Küche", Extra: true, Version: 1})
	p := l.plan(petra, tu, "")
	if a, b := said(p, tu), said(p, we); a != "Küche: Finn G.? +1 | oben:  +1" || strings.Contains(b, "Finn") {
		t.Errorf("marked as the extra one afterwards: %s / %s", a, b)
	}
	change(&corev1.Chore{Id: l.chores["oben"], Name: "oben", Parts: []corev1.DayPart{corev1.DayPart_DAY_PART_AFTERNOON}, Version: 1})
	if n := count(l.plan(petra, tu, ""), "Norah"); n != 1 {
		t.Errorf("Norah has %d after the chore moved to the afternoon", n)
	}
	rules := func(again bool, version int64) {
		t.Helper()
		_, err := l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: l.level, ByLevel: true, Period: oneDay, Checking: daily, Again: again, Version: version}})
		l.must(err)
	}
	rules(false, 1)
	rules(true, 2)
	if got := said(l.plan(petra, tu, ""), tu); strings.Contains(got, "?") {
		t.Errorf("made up for a day before it was asked for: %s", got)
	}
	l.must(l.mark(petra, l.gives(petra, "Lara Wenger", "Küche", tu), gone))
	if got := said(l.plan(petra, tu, ""), we); !strings.Contains(got, "Lara W.?") {
		t.Errorf("from that day on: %s", got)
	}
}

// Two people take over the same proposal: one assignment and one notice.
func TestDebts_takenOverTwice(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily, Again: true, Parents: true})
	petra := l.as(seed.TeacherNamed("Lang").Person())
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	nora := l.gives(petra, "Norah Keller", "oben", day(2026, 11, 9))
	l.at(10, 8)
	l.must(l.mark(petra, nora, gone))
	before := l.notices(seed.Mirjam.Email, "core.chore_assigned")
	var wait sync.WaitGroup
	ids := make([]string, 2)
	for i := range ids {
		wait.Go(func() {
			out, err := l.svc.AssignChore(petra, &corev1.AssignChoreRequest{IdempotencyKey: key(), StudentId: l.pupils["Norah Keller"], ChoreId: l.chores["oben"], Day: day(2026, 11, 10), AgainOf: nora})
			if err != nil {
				t.Error(err)
			}
			ids[i] = out.GetAssignmentId()
		})
	}
	wait.Wait()
	if ids[0] == "" || ids[0] != ids[1] {
		t.Errorf("the assignments: %v", ids)
	}
	if n := l.notices(seed.Mirjam.Email, "core.chore_assigned") - before; n != 1 {
		t.Errorf("%d notices, want one", n)
	}
}

// Whoever stands in for a day is told by nobody, neither of that nor of its end (PROFILES §3), and is proposed only on the days of the chore that stands in.
func TestStandIn(t *testing.T) {
	l := newList(t, "Primarschule", &corev1.ChoreRules{ByLevel: true, Period: epoch, Checking: never, Parents: true})
	ruth := l.as(seed.TeacherNamed("Ammann").Person())
	l.must(l.add(ruth, &corev1.Chore{Name: "Garderobe"}))
	l.must(l.add(ruth, &corev1.Chore{Name: "Springer", StandsIn: true, Weekdays: []int32{2}}))
	for name, chore := range map[string]string{"Anna Nussbaum": "Garderobe", "Leo Keller": "Springer"} {
		_, err := l.give(ruth, name, chore, &corev1.AssignChoreRequest{TermId: term1})
		l.must(err)
	}
	for _, d := range []int{9, 10} {
		l.away.absent(l.pupils["Anna Nussbaum"], utc(2026, 11, d))
	}
	if got := said(l.plan(ruth, day(2026, 11, 9), ""), day(2026, 11, 9)); got != "Garderobe: Anna N.- +1" {
		t.Errorf("Monday, on which nobody stands in: %s", got)
	}
	if got := said(l.plan(ruth, day(2026, 11, 10), ""), day(2026, 11, 10)); !strings.Contains(got, "Leo K.? +1") {
		t.Errorf("Tuesday: %s", got)
	}
	notes := func() int { return l.count(`SELECT count(*) FROM notifications`) }
	before := notes()
	id := l.gives(ruth, "Leo Keller", "Garderobe", day(2026, 11, 10))
	_, err := l.svc.RemoveChoreAssignment(ruth, &corev1.RemoveChoreAssignmentRequest{IdempotencyKey: key(), AssignmentId: id})
	l.must(err)
	if n := notes() - before; n != 0 {
		t.Errorf("%d notices of standing in for a day", n)
	}
}

// In a class with children of two levels each child's guardians see and hear what her level says, whatever most of the class has.
//
// @UJ-19.E66
func TestMixedClass(t *testing.T) {
	for _, hers := range []bool{true, false} {
		l := newList(t, "Orientierungsschule", &corev1.ChoreRules{Period: weeks, Checking: weekly, Parents: hers})
		karin, mirjam := l.as(seed.Karin), l.as(seed.Mirjam)
		primary := l.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
		_, err := l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: primary, Period: weeks, Checking: weekly, Parents: !hers}})
		l.must(err)
		_, err = l.pool.Exec(context.Background(), `INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at) SELECT $1::uuid, academic_year_id, $2::uuid, '2026-09-01' FROM academic_years`, l.pupils["Leo Keller"], l.level)
		l.must(err)
		made, err := l.svc.AddChore(karin, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: l.class("3./4. Klasse"), Name: "Tafel"})
		l.must(err)
		_, err = l.svc.AssignChore(karin, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id, StudentId: l.pupils["Leo Keller"], FirstWeek: day(2026, 11, 9), LastWeek: day(2026, 11, 9)})
		l.must(err)
		if n := l.notices(seed.Mirjam.Email, "core.chore_assigned"); n == 1 != hers {
			t.Errorf("her level %v: %d notices", hers, n)
		}
		fam, err := l.svc.ListFamilyChores(mirjam, nil)
		l.must(err)
		listed := false
		for _, x := range fam.Students {
			listed = listed || x.FirstName == "Leo" && len(x.Assignments) == 1
		}
		if listed != hers {
			t.Errorf("her level %v: Mirjam reads %v", hers, fam)
		}
		if has, err := chores.InMenu(context.Background(), l.pool, l.clock.Now(), l.id(`SELECT user_id::text FROM users WHERE email = $1`, seed.Mirjam.Email)); err != nil || has != hers {
			t.Errorf("her level %v: in the menu %v, %v", hers, has, err)
		}
		// The teacher of the class is his mother: she finds him on the list only where his level shows the guardians the chores.
		_, err = l.pool.Exec(context.Background(), `UPDATE guardians SET user_id = (SELECT user_id FROM users WHERE email = $1) WHERE user_id = (SELECT user_id FROM users WHERE email = $2)`, seed.Lukas.Email, seed.Mirjam.Email)
		l.must(err)
		view, err := l.svc.GetClassChores(l.as(seed.Lukas), &corev1.GetClassChoresRequest{ClassId: l.class("3./4. Klasse")})
		l.must(err)
		listed = false
		for _, x := range view.Students {
			listed = listed || x.FirstName == "Leo"
		}
		if listed != hers {
			t.Errorf("her level %v: his mother finds him: %v", hers, listed)
		}
	}
}

// Two children who would read alike on a paper get as many letters of the last name as tells them apart, and no more.
func TestPaper_names(t *testing.T) {
	l, petra := dailyList(t)
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	for id, last := range map[string]string{"Finn Gerber": "Gerber", "Lara Wenger": "Gerster", "Norah Keller": "Ger"} {
		_, err := l.pool.Exec(context.Background(), `UPDATE students SET first_name = 'Finn', last_name = $2 WHERE student_id = $1::uuid`, l.pupils[id], last)
		l.must(err)
	}
	mo := day(2026, 11, 9)
	for _, name := range []string{"Finn Gerber", "Lara Wenger", "Norah Keller"} {
		l.gives(petra, name, "oben", mo)
	}
	doc, err := l.svc.ExportChoreGrid(petra, &corev1.ExportChoreGridRequest{LevelId: l.level, Day: mo, Paper: corev1.ChorePaper_CHORE_PAPER_DAY})
	l.must(err)
	text := string(pdftest.Plain(doc.Pdf))
	for _, want := range []string{"(Finn Gerb.)", "(Finn Gers.)", "(Finn Ger)"} {
		if !strings.Contains(text, want) {
			t.Errorf("the paper lacks %s", want)
		}
	}
	if strings.Contains(text, "Gerber") || strings.Contains(text, "Gerster") {
		t.Error("the paper has a whole last name where fewer letters do")
	}
}

// A change of the rules reaches every open page, the parents' too.
func TestSaveChoreRules_reachesEverybody(t *testing.T) {
	l, _ := dailyList(t)
	if n := l.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND $2 = ANY(scopes)`, chores.EventType, events.ScopeSchool); n != 1 {
		t.Errorf("%d events for the whole school, want one", n)
	}
}

// Who has a chore already says so, in the order of who had the fewest, and stands behind the others with as many; nobody is locked.
func TestPlan_hasOneToday(t *testing.T) {
	l, petra := dailyList(t)
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	l.must(l.add(petra, &corev1.Chore{Name: "unten"}))
	first := l.plan(petra, nil, "").Pupils[0]
	name := first.FirstName + " " + first.LastName
	l.gives(petra, name, "unten", day(2026, 11, 9))
	l.gives(petra, name, "oben", day(2026, 11, 9))
	for _, d := range []int{9, 10} {
		p := l.plan(petra, day(2026, 11, d), "")
		at, last := -1, len(p.Pupils)-1
		for i, x := range p.Pupils {
			if x.StudentId == first.StudentId {
				at = i
			}
		}
		if got := strings.Join(p.Pupils[at].Today, ","); d == 9 && (got != "oben,unten" || at != last) || d == 10 && (got != "" || at != 0) {
			t.Errorf("November %d: %s has %q at place %d of %d", d, name, got, at, last)
		}
	}
}

// A teacher whose own child is on a list on which the guardians read nothing is told that somebody is left out, on the page and on each paper, and by no chore.
func TestPlan_ownLeftOut(t *testing.T) {
	l := newList(t, "Primarschule", &corev1.ChoreRules{ByLevel: true, Period: epoch, Checking: never})
	ruth, karin := l.as(seed.TeacherNamed("Ammann").Person()), l.as(seed.Karin)
	l.must(l.add(ruth, &corev1.Chore{Name: "Garderobe", Seats: 2}))
	_, err := l.give(ruth, "Leo Keller", "Garderobe", &corev1.AssignChoreRequest{TermId: term1})
	l.must(err)
	_, err = l.pool.Exec(context.Background(), `UPDATE guardians SET user_id = (SELECT user_id FROM users WHERE email = $1) WHERE user_id = (SELECT user_id FROM users WHERE email = $2)`,
		seed.TeacherNamed("Ammann").Person().Email, seed.Mirjam.Email)
	l.must(err)
	for _, who := range []struct {
		ctx context.Context
		out bool
	}{{ruth, true}, {karin, false}} {
		p := l.plan(who.ctx, nil, "")
		if p.OwnLeftOut != who.out || p.Chores[0].Missing != 1 || strings.Contains(said(p, day(2026, 11, 9)), "Leo") == who.out {
			t.Errorf("left out %v: %v, %d missing, %s", who.out, p.OwnLeftOut, p.Chores[0].Missing, said(p, day(2026, 11, 9)))
		}
		for _, paper := range []corev1.ChorePaper{corev1.ChorePaper_CHORE_PAPER_DAY, corev1.ChorePaper_CHORE_PAPER_CHORES, corev1.ChorePaper_CHORE_PAPER_WEEK} {
			doc, err := l.svc.ExportChoreGrid(who.ctx, &corev1.ExportChoreGridRequest{LevelId: l.level, Day: day(2026, 11, 9), Paper: paper})
			l.must(err)
			if text := string(pdftest.Plain(doc.Pdf)); strings.Contains(text, "vollst") != who.out || strings.Contains(text, "Leo") == who.out {
				t.Errorf("%s, left out %v: the paper does not say so", paper, who.out)
			}
		}
	}
	// The list of a class by the weeks, and its paper.
	_, err = l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: l.level, Period: weeks, Checking: weekly, Version: 1}})
	l.must(err)
	class := l.class("3./4. Klasse")
	_, err = l.pool.Exec(context.Background(), `UPDATE classes SET class_teacher_user_id = (SELECT user_id FROM users WHERE email = $2) WHERE class_id = $1::uuid`, class, seed.TeacherNamed("Ammann").Person().Email)
	l.must(err)
	view, err := l.svc.GetClassChores(ruth, &corev1.GetClassChoresRequest{ClassId: class})
	l.must(err)
	doc, err := l.svc.ExportChoreGrid(ruth, &corev1.ExportChoreGridRequest{ClassId: class, FirstWeek: day(2026, 11, 9), LastWeek: day(2026, 11, 9)})
	l.must(err)
	if !view.OwnLeftOut || !strings.Contains(string(pdftest.Plain(doc.Pdf)), "vollst") {
		t.Errorf("the class does not say that her child is left out: %v", view.OwnLeftOut)
	}
}

// Whoever has left the school is no part of a day after that, and a year after the end of the school year nobody knows any more who had what (OPERATIONAL).
func TestMaintain(t *testing.T) {
	l, petra := dailyList(t)
	bg := context.Background()
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	l.must(l.add(petra, &corev1.Chore{Name: "leer"}))
	l.gives(petra, "Finn Gerber", "oben", day(2026, 11, 13))
	l.gives(petra, "Lara Wenger", "oben", day(2026, 11, 13))
	_, err := l.pool.Exec(bg, `UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-12') WHERE student_id = $1::uuid`, l.pupils["Finn Gerber"])
	l.must(err)
	if got := said(l.plan(petra, day(2026, 11, 13), ""), day(2026, 11, 13)); !strings.Contains(got, "Lara") || strings.Contains(got, "Finn") {
		t.Errorf("after Finn has left: %s", got)
	}
	// Once the day is over, the chore is kept for it.
	l.at(16, 8)
	_, err = l.svc.RemoveChore(petra, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: l.chores["oben"]})
	l.must(err)
	_, err = l.pool.Exec(bg, `INSERT INTO chore_assignments (chore_id, student_id, term_id, created_at) VALUES ($1::uuid, $2::uuid, $3::uuid, '2026-10-01'), (NULL, $4::uuid, $5::uuid, '2027-08-20')`,
		l.chores["oben"], l.pupils["Finn Gerber"], term1, l.pupils["Lara Wenger"], key())
	l.must(err)
	var end time.Time
	l.must(l.pool.QueryRow(bg, `SELECT max(upper(period)) FROM released_years`).Scan(&end))
	left := func(now time.Time) [2]int {
		t.Helper()
		l.must(l.svc.Maintain(bg, now))
		return [2]int{l.count(`SELECT count(*) FROM chore_assignments`), l.count(`SELECT count(*) FROM chores`)}
	}
	if got := left(end.AddDate(1, 0, -1).Add(3 * time.Hour)); got != [2]int{4, 2} {
		t.Errorf("a day before the year is over: %v", got)
	}
	// What belongs to an epoch of a later year stays, and so does a chore of the list that is still there.
	if got := left(end.AddDate(1, 0, 0).Add(3 * time.Hour)); got != [2]int{1, 1} {
		t.Errorf("a year after the end: %v", got)
	}
}
