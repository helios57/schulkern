package chores_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/chores"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The lists by the epoch and by the day (REQ-CUST-OPS-040 to -044; UJ-19.S60 and following).

const (
	weeks  = corev1.ChorePeriod_CHORE_PERIOD_WEEKS
	epoch  = corev1.ChorePeriod_CHORE_PERIOD_EPOCH
	oneDay = corev1.ChorePeriod_CHORE_PERIOD_DAY
	never  = corev1.ChoreChecking_CHORE_CHECKING_NONE
	weekly = corev1.ChoreChecking_CHORE_CHECKING_WEEKLY
	daily  = corev1.ChoreChecking_CHORE_CHECKING_DAILY
	isDone = corev1.ChoreState_CHORE_STATE_DONE
	gone   = corev1.ChoreState_CHORE_STATE_SKIPPED
)

const (
	term1 = "11111111-1111-4111-8111-111111111111"
	term2 = "22222222-2222-4222-8222-222222222222"
)

func utc(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// epochsOf are two epochs with a week between them.
type epochsOf struct{}

func (epochsOf) NextEpochStart(context.Context, halfdays.Querier, time.Time) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (epochsOf) Epochs(context.Context, halfdays.Querier, time.Time, time.Time) ([]halfdays.Epoch, error) {
	return []halfdays.Epoch{{ID: term1, Number: 1, First: utc(2026, 8, 31), Last: utc(2026, 11, 13)}, {ID: term2, Number: 2, First: utc(2026, 11, 23), Last: utc(2027, 2, 12)}}, nil
}

// awayList is who is away when.
type awayList struct{ spans []presence.Span }

func (a *awayList) Away(_ context.Context, _ presence.Querier, first, last time.Time, students []string) ([]presence.Span, error) {
	var out []presence.Span
	for _, s := range a.spans {
		if slices.Contains(students, s.StudentID) && !s.Day.Before(first) && !s.Day.After(last) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (a *awayList) absent(student string, day time.Time) {
	a.spans = append(a.spans, presence.Span{StudentID: student, Day: day, Halves: presence.Whole, Why: presence.Absent})
}

// ticks is what the check-in says on Monday, 9 November.
type ticks map[string]onsite.Ticked

func (t ticks) CheckedIn(_ context.Context, _ pgx.Tx, now time.Time) (map[string]onsite.Ticked, error) {
	if now.Day() != 9 {
		return nil, nil
	}
	return t, nil
}

// Missed are those whom the check-in of Monday missed.
func (t ticks) Missed(_ context.Context, _ pgx.Tx, first, last time.Time, _ []string) (map[string]map[time.Time]presence.Halves, error) {
	out := map[string]map[time.Time]presence.Halves{}
	if monday := utc(2026, 11, 9); !monday.Before(first) && !monday.After(last) {
		for id, x := range t {
			if x == onsite.Lacking {
				out[id] = map[time.Time]presence.Halves{monday: presence.Whole}
			}
		}
	}
	return out, nil
}

// weekdaysOf are the half-days that somebody attends; everybody else is there all week.
type weekdaysOf map[string]map[time.Weekday]presence.Halves

func (w weekdaysOf) attends(context.Context, presence.Querier, []string, time.Time, time.Time) (func(string, time.Time) presence.Halves, error) {
	return func(id string, d time.Time) presence.Halves {
		if w[id] == nil {
			return presence.Whole
		}
		return w[id][d.Weekday()]
	}, nil
}

type list struct {
	*site
	level  string
	away   *awayList
	ticked ticks
	week   weekdaysOf
	chores map[string]string
	pupils map[string]string
}

// newList is a school on Monday, 9 November 2026, whose level keeps its chores by these rules.
func newList(t *testing.T, level string, rules *corev1.ChoreRules) *list {
	t.Helper()
	l := &list{site: newSite(t), away: &awayList{}, ticked: ticks{}, week: weekdaysOf{}, chores: map[string]string{}, pupils: map[string]string{}}
	l.clock.Set(time.Date(2026, 11, 9, 10, 0, 0, 0, clock.Zurich))
	terms, who := &halfdays.Hooks{}, &presence.Hooks{}
	terms.SetTerms(epochsOf{})
	who.AddSource(l.away)
	who.SetAttends(l.week.attends)
	there := onsite.NewHooks(who)
	there.SetCheckIn(l.ticked)
	l.svc.WithHooks(terms, who, there, &duty.Hooks{})
	l.level = l.id(`SELECT level_id::text FROM school_levels WHERE name = $1`, level)
	rules.LevelId = l.level
	if _, err := l.svc.SaveChoreRules(l.as(seed.Karin), &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: rules}); err != nil {
		t.Fatal(err)
	}
	rows, err := l.pool.Query(context.Background(), `SELECT first_name || ' ' || last_name, student_id::text FROM students`)
	if err != nil {
		t.Fatal(err)
	}
	var name, id string
	if _, err := pgx.ForEachRow(rows, []any{&name, &id}, func() error { l.pupils[name] = id; return nil }); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *list) add(ctx context.Context, c *corev1.Chore) error {
	out, err := l.svc.AddChore(ctx, &corev1.AddChoreRequest{IdempotencyKey: key(), LevelId: l.level, Name: c.Name, Weekdays: c.Weekdays, Parts: c.Parts, Seats: c.Seats, StandsIn: c.StandsIn, Extra: c.Extra})
	if err == nil {
		l.chores[c.Name] = out.Chore.Id
	}
	return err
}

func (l *list) must(err error) {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
}

func (l *list) give(ctx context.Context, name, chore string, req *corev1.AssignChoreRequest) (string, error) {
	req.IdempotencyKey, req.StudentId = key(), l.pupils[name]
	if chore != "" {
		req.ChoreId = l.chores[chore]
	} else {
		req.LevelId = l.level
	}
	out, err := l.svc.AssignChore(ctx, req)
	return out.GetAssignmentId(), err
}

func (l *list) mark(ctx context.Context, id string, state corev1.ChoreState) error {
	_, err := l.svc.MarkChore(ctx, &corev1.MarkChoreRequest{IdempotencyKey: key(), AssignmentId: id, State: state})
	return err
}

func (l *list) plan(ctx context.Context, day *commonv1.LocalDate, term string) *corev1.GetChorePlanResponse {
	l.t.Helper()
	out, err := l.svc.GetChorePlan(ctx, &corev1.GetChorePlanRequest{LevelId: l.level, Day: day, TermId: term})
	l.must(err)
	return out
}

// said is a day of a list in words: "Küche: Leo K., Mia T.? +1", with ? for a proposal, * for an extra, - for somebody who is not there, ! for a skipped one.
func said(p *corev1.GetChorePlanResponse, day *commonv1.LocalDate) string {
	name := map[string]string{}
	for _, c := range p.Chores {
		name[c.Id] = c.Name
	}
	var out []string
	for _, d := range p.Days {
		if !proto.Equal(d.Day, day) {
			continue
		}
		for _, x := range d.Duties {
			var who []string
			for _, y := range x.Doers {
				s := y.Name
				for mark, on := range map[string]bool{"?": y.Proposed, "-": y.Away, "!": y.State == gone} {
					if on {
						s += mark
					}
				}
				if y.Extra {
					s += "*"
				}
				who = append(who, s)
			}
			s := name[x.ChoreId] + ": " + strings.Join(who, ", ")
			if x.Free > 0 {
				s += " +" + string(rune('0'+x.Free))
			}
			out = append(out, s)
		}
	}
	return strings.Join(out, " | ")
}

func count(p *corev1.GetChorePlanResponse, first string) int32 {
	for _, x := range p.Pupils {
		if x.FirstName == first {
			return x.Count
		}
	}
	return -1
}

// notices are how many of a kind an account has.
func (l *list) notices(email, kind string) int {
	return l.count(`SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $2 AND u.email = $1`, email, kind)
}

// A list by the epoch: one chore for the whole epoch or none, who is missing, who stands in, and the chore of the epoch before.
//
// @UJ-19.E60
func TestPlan_epoch(t *testing.T) {
	l := newList(t, "Primarschule", &corev1.ChoreRules{ByLevel: true, Period: epoch, Checking: never, Parents: true})
	ruth, mirjam := l.as(seed.TeacherNamed("Ammann").Person()), l.as(seed.Mirjam)
	for _, c := range []*corev1.Chore{{Name: "Garderobe", Seats: 2}, {Name: "Abfall", Seats: 1, Weekdays: []int32{3}}, {Name: "Springer", StandsIn: true}} {
		l.must(l.add(ruth, c))
	}
	before := day(2026, 11, 9)
	give := func(name, chore, term string) {
		t.Helper()
		if _, err := l.give(ruth, name, chore, &corev1.AssignChoreRequest{TermId: term}); err != nil {
			t.Fatal(err)
		}
	}
	give("Leo Keller", "Garderobe", term1)
	give("Anna Nussbaum", "Garderobe", term1)
	give("Rafael Oberli", "Abfall", term1)
	give("Lea Pfister", "Springer", term1)
	give("Samuel Rüegg", "Springer", term1)
	give("Nina Schär", "", term1)

	p := l.plan(ruth, before, "")
	if p.TermId != term1 || len(p.Terms) != 2 || !p.Editable || len(p.Days) != 1 || p.Rules.Period != epoch {
		t.Fatalf("the plan: %v", p)
	}
	if got := said(p, before); got != "Garderobe: Anna N., Leo K. | Springer: Lea P., Samuel R." {
		t.Errorf("Monday: %s", got)
	}
	for _, x := range p.Pupils {
		if x.FirstName == "Nina" && (x.AssignmentId == "" || x.ChoreId != "") || x.FirstName == "Mael" && x.AssignmentId != "" {
			t.Errorf("%s: %v", x.FirstName, x)
		}
	}
	// Leo is ill: Lea is proposed, and who the teacher says stands in.
	l.away.absent(l.pupils["Leo Keller"], utc(2026, 11, 9))
	if got := said(l.plan(ruth, before, ""), before); got != "Garderobe: Anna N., Leo K.-, Lea P.? +1 | Springer: Lea P., Samuel R." {
		t.Errorf("Leo is ill: %s", got)
	}
	help, err := l.give(ruth, "Samuel Rüegg", "Garderobe", &corev1.AssignChoreRequest{Day: before})
	l.must(err)
	if got := said(l.plan(ruth, before, ""), before); got != "Garderobe: Anna N., Leo K.-, Samuel R. | Springer: Lea P., Samuel R." {
		t.Errorf("Samuel stands in: %s", got)
	}
	// Whoever helped least comes first.
	l.away.absent(l.pupils["Leo Keller"], utc(2026, 11, 10))
	if got := said(l.plan(ruth, day(2026, 11, 10), ""), day(2026, 11, 10)); !strings.Contains(got, "Lea P.?") {
		t.Errorf("Tuesday: %s", got)
	}
	if n := l.notices(seed.Mirjam.Email, "core.chore_assigned"); n != 1 {
		t.Errorf("Mirjam has %d notices, want one", n)
	}

	// Rafael has Wednesdays off: nobody carries the waste out, which is on Wednesday only.
	l.week[l.pupils["Rafael Oberli"]] = map[time.Weekday]presence.Halves{time.Monday: presence.Whole}
	p = l.plan(ruth, day(2026, 11, 11), "")
	for _, c := range p.Chores {
		if want := map[string][]int32{"Abfall": {3}}[c.Name]; !slices.Equal(c.Uncovered, want) {
			t.Errorf("%s: nobody on %v, want %v", c.Name, c.Uncovered, want)
		}
	}
	if got := said(p, day(2026, 11, 11)); !strings.HasPrefix(got, "Abfall: Lea P.? +1 |") {
		t.Errorf("Wednesday: %s", got)
	}

	// The next epoch begins empty and says what somebody had; the list stays.
	p = l.plan(ruth, before, term2)
	for _, x := range p.Pupils {
		if x.AssignmentId != "" || x.FirstName == "Leo" && x.PreviousChore != "Garderobe" || x.FirstName == "Nina" && x.PreviousChore != "" {
			t.Errorf("epoch 2: %v", x)
		}
	}
	if len(p.Chores) != 3 {
		t.Errorf("the list of epoch 2: %v", p.Chores)
	}

	// Another chore takes the place of the first, and none takes it away: both are told.
	give("Leo Keller", "Abfall", term1)
	if n := l.count(`SELECT count(*) FROM chore_assignments WHERE student_id = $1::uuid AND term_id IS NOT NULL`, l.pupils["Leo Keller"]); n != 1 {
		t.Errorf("Leo has %d chores in the epoch", n)
	}
	give("Leo Keller", "Abfall", term1)
	give("Leo Keller", "", term1)
	if a, r := l.notices(seed.Mirjam.Email, "core.chore_assigned"), l.notices(seed.Mirjam.Email, "core.chore_removed"); a != 2 || r != 1 {
		t.Errorf("Mirjam's notices: %d and %d", a, r)
	}
	give("Leo Keller", "Garderobe", term2)
	fam, err := l.svc.ListFamilyChores(mirjam, nil)
	l.must(err)
	var leo []string
	for _, x := range fam.Students {
		if x.FirstName == "Leo" {
			for _, a := range x.Assignments {
				leo = append(leo, a.ChoreName+" "+a.Term.Id)
			}
		}
	}
	if !slices.Equal(leo, []string{"Garderobe " + term2}) {
		t.Errorf("Mirjam reads of Leo: %v", leo)
	}

	// The papers: the list of a day, the chores and the week, with the first names and an initial.
	for paper, want := range map[corev1.ChorePaper][]string{
		corev1.ChorePaper_CHORE_PAPER_DAY:    {"(Anna N.)", "(Garderobe)", "(Notizen)", "Primarschule"},
		corev1.ChorePaper_CHORE_PAPER_CHORES: {"(Anna N.)", "(Garderobe)", "(Epoche 1)"},
		corev1.ChorePaper_CHORE_PAPER_WEEK:   {"(Anna N.)", "(Garderobe)", "(Mo 09.11.)", "(Fr 13.11.)"},
	} {
		doc, err := l.svc.ExportChoreGrid(ruth, &corev1.ExportChoreGridRequest{LevelId: l.level, Day: before, Paper: paper, NoteColumns: 1})
		l.must(err)
		for _, w := range want {
			if !strings.Contains(string(pdftest.Plain(doc.Pdf)), w) {
				t.Errorf("%s lacks %s", paper, w)
			}
		}
		if strings.Contains(string(pdftest.Plain(doc.Pdf)), "Nussbaum") {
			t.Errorf("%s names a last name", paper)
		}
	}

	// Whoever stood in is taken off again; a chore that is removed is taken from who has it.
	_, err = l.svc.RemoveChoreAssignment(ruth, &corev1.RemoveChoreAssignmentRequest{IdempotencyKey: key(), AssignmentId: help})
	l.must(err)
	out, err := l.svc.RemoveChore(ruth, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: l.chores["Garderobe"]})
	l.must(err)
	if out.Archived || l.notices(seed.Mirjam.Email, "core.chore_removed") != 2 {
		t.Errorf("the removal: %v, %d notices", out, l.notices(seed.Mirjam.Email, "core.chore_removed"))
	}
	l.clock.Set(time.Date(2026, 11, 16, 9, 0, 0, 0, clock.Zurich))
	if _, err := l.give(ruth, "Leo Keller", "Abfall", &corev1.AssignChoreRequest{TermId: term1}); message(err) != "term_over" {
		t.Errorf("an epoch that is over: %v", err)
	}
	if p := l.plan(ruth, nil, ""); p.TermId != term2 {
		t.Errorf("between two epochs the next one is shown: %s", p.TermId)
	}
}

// A list by the day: whoever had the fewest chores first; what is counted, and what a skipped chore brings (REQ-CUST-OPS-042, -043).
//
// @UJ-19.E61
func TestPlan_day(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily, Again: true})
	petra := l.as(seed.TeacherNamed("Lang").Person())
	for _, c := range []*corev1.Chore{{Name: "Küche", Seats: 2, Extra: true}, {Name: "oben"}, {Name: "unten"}} {
		l.must(l.add(petra, c))
	}
	mo, tu, we, th := day(2026, 11, 9), day(2026, 11, 10), day(2026, 11, 11), day(2026, 11, 12)
	give := func(name, chore string, d *commonv1.LocalDate) string {
		t.Helper()
		id, err := l.give(petra, name, chore, &corev1.AssignChoreRequest{Day: d})
		l.must(err)
		return id
	}
	at := func(d, hour int) { l.clock.Set(time.Date(2026, 11, d, hour, 0, 0, 0, clock.Zurich)) }

	nora, finn := give("Norah Keller", "oben", mo), give("Finn Gerber", "Küche", mo)
	p := l.plan(petra, mo, "")
	if got := said(p, mo); got != "Küche: Finn G. +1 | oben: Norah K. | unten:  +1" {
		t.Errorf("Monday: %s", got)
	}
	if count(p, "Norah") != 0 {
		t.Error("today counts before it is over")
	}
	// Without a word it counts when the day is over; whoever has fewest comes first.
	at(10, 8)
	p = l.plan(petra, tu, "")
	if count(p, "Norah") != 1 || count(p, "Finn") != 1 || p.Pupils[0].Count != 0 || p.Pupils[len(p.Pupils)-1].Count != 1 {
		t.Errorf("the counts on Tuesday: %v", p.Pupils)
	}
	// Nora skipped: hers again on the next day, and the extra chore on top.
	l.must(l.mark(petra, nora, gone))
	p = l.plan(petra, tu, "")
	if got := said(p, tu); got != "Küche: Norah K.?* +2 | oben: Norah K.? +1 | unten:  +1" || count(p, "Norah") != 0 {
		t.Errorf("Nora skipped: %s, %d", got, count(p, "Norah"))
	}
	// Finn skipped the extra chore itself: it comes on two days.
	l.must(l.mark(petra, finn, gone))
	p = l.plan(petra, tu, "")
	if got, next := said(p, tu), said(p, we); got != "Küche: Finn G.?, Norah K.?* +2 | oben: Norah K.? +1 | unten:  +1" || next != "Küche: Finn G.?* +2 | oben:  +1 | unten:  +1" {
		t.Errorf("Finn skipped: %s / %s", got, next)
	}
	// Nora is ill on Tuesday: it moves to Wednesday.
	l.away.absent(l.pupils["Norah Keller"], utc(2026, 11, 10))
	p = l.plan(petra, tu, "")
	if got := said(p, we); !strings.Contains(got, "oben: Norah K.?") || !strings.Contains(got, "Norah K.?*") {
		t.Errorf("Nora is ill on Tuesday: %s", got)
	}
	// Confirmed: her own counts, the extra does not.
	at(11, 8)
	confirm := func(chore string, extra bool) string {
		id, err := l.give(petra, "Norah Keller", chore, &corev1.AssignChoreRequest{Day: we, AgainOf: nora, Extra: extra})
		l.must(err)
		return id
	}
	again := confirm("oben", false)
	confirm("Küche", true)
	at(12, 8)
	if p = l.plan(petra, th, ""); count(p, "Norah") != 1 || strings.Contains(said(p, th), "Nora") {
		t.Errorf("confirmed: %d, %s", count(p, "Norah"), said(p, th))
	}
	// She was reported ill for that day after all: she has not skipped, nothing counts, and both are still open.
	l.away.absent(l.pupils["Norah Keller"], utc(2026, 11, 11))
	if p = l.plan(petra, th, ""); count(p, "Norah") != 0 || !strings.Contains(said(p, th), "oben: Norah K.?") || !strings.Contains(said(p, we), "Norah K.-") {
		t.Errorf("ill on Wednesday: %d, %s / %s", count(p, "Norah"), said(p, we), said(p, th))
	}
	if err := l.mark(petra, again, gone); message(err) != "excused" {
		t.Errorf("skipped while ill: %v", err)
	}
	// Nothing more is asked for.
	_, err := l.svc.WaiveChore(petra, &corev1.WaiveChoreRequest{IdempotencyKey: key(), AssignmentId: nora})
	l.must(err)
	if got := said(l.plan(petra, th, ""), th); strings.Contains(got, "Nora") {
		t.Errorf("waived: %s", got)
	}

	// Until the end of the week everything can be changed, never after it.
	l.must(l.mark(petra, finn, isDone))
	if _, err := l.svc.WaiveChore(petra, &corev1.WaiveChoreRequest{IdempotencyKey: key(), AssignmentId: finn}); message(err) != "not_skipped" {
		t.Errorf("nothing to waive: %v", err)
	}
	late, err := l.give(petra, "Finn Gerber", "oben", &corev1.AssignChoreRequest{Day: day(2026, 11, 13)})
	l.must(err)
	if err := l.mark(petra, late, isDone); message(err) != "day_not_started" {
		t.Errorf("tomorrow: %v", err)
	}
	at(16, 8)
	if err := l.mark(petra, finn, gone); message(err) != "week_over" {
		t.Errorf("the week is over: %v", err)
	}
	if _, err := l.svc.RemoveChoreAssignment(petra, &corev1.RemoveChoreAssignmentRequest{IdempotencyKey: key(), AssignmentId: finn}); message(err) != "week_over" {
		t.Errorf("taken off after the week: %v", err)
	}
	if _, err := l.give(petra, "Finn Gerber", "oben", &corev1.AssignChoreRequest{Day: we}); message(err) != "week_over" {
		t.Errorf("given after the week: %v", err)
	}
	// A new epoch begins at 0, and the numbers of the last one can still be read.
	at(23, 8)
	if now, then := l.plan(petra, nil, ""), l.plan(petra, nil, term1); count(now, "Finn") != 0 || count(then, "Finn") != 2 {
		t.Errorf("Finn's counts: %d and %d", count(now, "Finn"), count(then, "Finn"))
	}
}

// What the check-in says today holds for the chores of today.
//
// @UJ-19.E62
func TestPlan_checkIn(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily})
	petra := l.as(seed.TeacherNamed("Lang").Person())
	l.must(l.add(petra, &corev1.Chore{Name: "oben", Seats: 1}))
	mo := day(2026, 11, 9)
	id := l.gives(petra, "Finn Gerber", "oben", mo)
	l.ticked[l.pupils["Finn Gerber"]] = onsite.Lacking
	l.ticked[l.pupils["Norah Keller"]] = onsite.Awaited
	l.week[l.pupils["Luca Bianchi"]] = map[time.Weekday]presence.Halves{time.Monday: {Morning: true}}
	l.week[l.pupils["Joel Stalder"]] = map[time.Weekday]presence.Halves{}
	p := l.plan(petra, nil, "")
	if got := said(p, mo); got != "oben: Finn G.- +1" {
		t.Errorf("today: %s", got)
	}
	want := map[string]corev1.ChorePresence{"Finn": corev1.ChorePresence_CHORE_PRESENCE_AWAY, "Norah": corev1.ChorePresence_CHORE_PRESENCE_OPEN,
		"Luca": corev1.ChorePresence_CHORE_PRESENCE_HERE, "Joel": corev1.ChorePresence_CHORE_PRESENCE_NOT_HER_DAY}
	for _, x := range p.Pupils {
		if w, ok := want[x.FirstName]; ok && x.Presence != w {
			t.Errorf("%s: %s, want %s", x.FirstName, x.Presence, w)
		}
		if x.FirstName == "Luca" && (x.Leaves != "12:00" || x.Comes != "") {
			t.Errorf("Luca goes at %q", x.Leaves)
		}
	}
	// On Tuesday the chore of Monday still counts for nobody, although nobody reported Finn absent, and nobody can say that he skipped it.
	l.at(10, 8)
	p = l.plan(petra, mo, "")
	if got := said(p, mo); got != "oben: Finn G.- +1" || count(p, "Finn") != 0 {
		t.Errorf("Monday, read on Tuesday: %s, %d", got, count(p, "Finn"))
	}
	for _, x := range p.Pupils {
		if x.FirstName == "Finn" && x.Presence != corev1.ChorePresence_CHORE_PRESENCE_AWAY {
			t.Errorf("Finn on Monday: %s", x.Presence)
		}
	}
	if err := l.mark(petra, id, gone); message(err) != "excused" {
		t.Errorf("skipped although he was not there: %v", err)
	}
}

// What somebody makes up for on a day on which the check-in missed her is still open.
func TestPlan_checkInAgain(t *testing.T) {
	l, petra := dailyList(t)
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	// The level has asked for it from the beginning.
	_, err := l.pool.Exec(context.Background(), `UPDATE chore_rules SET again_since = NULL`)
	l.must(err)
	l.clock.Set(time.Date(2026, 11, 6, 8, 0, 0, 0, clock.Zurich))
	id := l.gives(petra, "Finn Gerber", "oben", day(2026, 11, 6))
	l.must(l.mark(petra, id, gone))
	_, err = l.give(petra, "Finn Gerber", "oben", &corev1.AssignChoreRequest{Day: day(2026, 11, 9), AgainOf: id})
	l.must(err)
	l.at(10, 8)
	if p := l.plan(petra, nil, ""); count(p, "Finn") != 1 || strings.Contains(said(p, day(2026, 11, 10)), "?") {
		t.Errorf("made up for: %d, %s", count(p, "Finn"), said(p, day(2026, 11, 10)))
	}
	l.ticked[l.pupils["Finn Gerber"]] = onsite.Lacking
	l.at(11, 8)
	if p := l.plan(petra, day(2026, 11, 11), ""); count(p, "Finn") != 0 || !strings.Contains(said(p, day(2026, 11, 11)), "Finn G.?") {
		t.Errorf("he was missing on Monday: %d, %s", count(p, "Finn"), said(p, day(2026, 11, 11)))
	}
}

// Who may do what: the team of the level and nobody else, and nobody about an own child.
//
// @UJ-19.E63
func TestPlan_rights(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily, Again: true})
	karin, petra, ruth, andrea, mirjam := l.as(seed.Karin), l.as(seed.TeacherNamed("Lang").Person()), l.as(seed.TeacherNamed("Ammann").Person()), l.as(seed.Andrea), l.as(seed.Mirjam)
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	mo := day(2026, 11, 9)
	id, err := l.give(petra, "Norah Keller", "oben", &corev1.AssignChoreRequest{Day: mo})
	l.must(err)
	if n := l.notices(seed.Mirjam.Email, "core.chore_assigned"); n != 0 {
		t.Errorf("the guardians were told %d times, where the level shows them nothing", n)
	}
	read := func(ctx context.Context) error {
		_, err := l.svc.GetChorePlan(ctx, &corev1.GetChorePlanRequest{LevelId: l.level})
		return err
	}
	for name, c := range map[string]struct {
		ctx         context.Context
		read, write codes.Code
	}{"the school admin": {karin, codes.OK, codes.OK}, "the secretary": {andrea, codes.OK, codes.PermissionDenied},
		"a teacher of another level": {ruth, codes.PermissionDenied, codes.PermissionDenied}, "a guardian": {mirjam, codes.PermissionDenied, codes.PermissionDenied}} {
		if err := read(c.ctx); code(err) != c.read {
			t.Errorf("%s reads: %v", name, err)
		}
		if err := l.mark(c.ctx, id, isDone); code(err) != c.write {
			t.Errorf("%s marks: %v", name, err)
		}
	}
	lists, err := l.svc.ListChoreClasses(petra, nil)
	l.must(err)
	if x := lists.Classes[len(lists.Classes)-1]; len(lists.Classes) != 4 || x.ClassId != "" || !x.Own || !x.Editable || x.Rules.LevelName != "Orientierungsschule" {
		t.Errorf("Petra's lists: %v", lists)
	}
	if lists, err := l.svc.ListChoreClasses(ruth, nil); err != nil || len(lists.Classes) != 3 {
		t.Errorf("Ruth's lists: %v %v", lists, err)
	}
	// The guardians read nothing, the student her own, and never what was skipped.
	fam, err := l.svc.ListFamilyChores(mirjam, nil)
	l.must(err)
	if slices.ContainsFunc(fam.Students, func(x *corev1.ChoreStudent) bool { return x.FirstName == "Norah" }) {
		t.Errorf("Mirjam reads of Nora: %v", fam)
	}
	menu := func(p seed.Person) bool {
		var user string
		l.must(l.pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&user))
		has, err := chores.InMenu(context.Background(), l.pool, l.clock.Now(), user)
		l.must(err)
		return has
	}
	if menu(seed.Mirjam) || !menu(seed.Nora) {
		t.Errorf("in the menu: Mirjam %v, Nora %v", menu(seed.Mirjam), menu(seed.Nora))
	}
	l.must(l.mark(petra, id, gone))
	nora := seed.Nora
	own, err := l.svc.ListFamilyChores(l.as(nora), nil)
	l.must(err)
	if len(own.Students) != 1 || len(own.Students[0].Assignments) != 1 || !proto.Equal(own.Students[0].Assignments[0].Day, mo) || own.Students[0].NotDone != 0 {
		t.Errorf("Nora reads: %v", own)
	}

	// Petra is Nora's mother: while the level shows the guardians nothing, Nora is not there; where it does, without anything that is counted.
	if _, err := l.pool.Exec(context.Background(), `UPDATE guardians SET user_id = (SELECT user_id FROM users WHERE email = $1) WHERE user_id = (SELECT user_id FROM users WHERE email = $2)`,
		seed.TeacherNamed("Lang").Person().Email, seed.Mirjam.Email); err != nil {
		t.Fatal(err)
	}
	p := l.plan(petra, mo, "")
	if got := said(p, mo); strings.Contains(got, "Nora") || count(p, "Norah") != -1 {
		t.Errorf("Petra reads of her own child: %s", got)
	}
	if err := l.mark(petra, id, isDone); message(err) != "own_child" {
		t.Errorf("Petra marks her own child: %v", err)
	}
	if _, err := l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: l.level, ByLevel: true, Period: oneDay, Checking: daily, Again: true,
		Parents: true, Version: 1}}); err != nil {
		t.Fatal(err)
	}
	l.clock.Set(time.Date(2026, 11, 10, 10, 0, 0, 0, clock.Zurich))
	p = l.plan(petra, mo, "")
	last := p.Pupils[len(p.Pupils)-1]
	if got := said(p, mo); got != "oben: Norah K." || !last.OwnChild || last.FirstName != "Norah" || last.Count != 0 || strings.Contains(said(p, day(2026, 11, 10)), "Nora") {
		t.Errorf("Petra reads of her own child, as a guardian: %s, %v", got, last)
	}
}

// Where the level shows the guardians the chores, one who is there for information only reads none, and whoever a pickup restriction names learns no day on which
// the child is there, in the list and in the menu.
func TestPlan_guardians(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily, Parents: true})
	petra, mirjam := l.as(seed.TeacherNamed("Lang").Person()), l.as(seed.Mirjam)
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
	_, err := l.give(petra, "Norah Keller", "oben", &corev1.AssignChoreRequest{Day: day(2026, 11, 9)})
	l.must(err)
	bg := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if tag, err := l.pool.Exec(bg, sql, args...); err != nil || tag.RowsAffected() == 0 {
			t.Fatal(tag, err)
		}
	}
	check := func(what string, listed bool, days int, menu bool) {
		t.Helper()
		fam, err := l.svc.ListFamilyChores(mirjam, nil)
		l.must(err)
		i := slices.IndexFunc(fam.Students, func(x *corev1.ChoreStudent) bool { return x.FirstName == "Norah" })
		if (i >= 0) != listed || i >= 0 && len(fam.Students[i].Assignments) != days {
			t.Errorf("%s: %v", what, fam)
		}
		var user string
		l.must(l.pool.QueryRow(bg, `SELECT user_id::text FROM users WHERE email = $1`, seed.Mirjam.Email).Scan(&user))
		if has, err := chores.InMenu(bg, l.pool, l.clock.Now(), user); err != nil || has != menu {
			t.Errorf("%s: in the menu %v, %v", what, has, err)
		}
	}
	const hers = `(SELECT guardian_id FROM guardians JOIN users USING (user_id) WHERE users.email = $1)`
	const nora = `(SELECT student_id FROM students WHERE first_name = 'Norah' AND last_name = 'Keller')`
	check("a guardian", true, 1, true)
	exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at) VALUES (`+nora+`, `+hers+`, 'KESB 1', '[2026-11-01,)', $2)`,
		seed.Mirjam.Email, l.clock.Now())
	check("whoever is kept from her", true, 0, false)
	exec(`DELETE FROM pickup_restrictions`)
	exec(`UPDATE student_guardians SET info_only = true WHERE guardian_id = `+hers+` AND student_id = `+nora, seed.Mirjam.Email)
	check("for information only", false, 0, false)
}

// The rules of a level and their limits.
//
// @UJ-19.E64
func TestRules(t *testing.T) {
	l := newList(t, "Primarschule", &corev1.ChoreRules{ByLevel: true, Period: epoch, Checking: never})
	karin := l.as(seed.Karin)
	save := func(r *corev1.ChoreRules) error {
		_, err := l.svc.SaveChoreRules(karin, &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: r})
		return err
	}
	for want, r := range map[string]*corev1.ChoreRules{
		"level_id": {Period: weeks, Checking: weekly},
		"level":    {LevelId: term1, Period: weeks, Checking: weekly},
		"period":   {LevelId: l.level, Checking: weekly},
		"checking": {LevelId: l.level, Period: epoch, Checking: weekly},
		"again":    {LevelId: l.level, Period: epoch, Checking: never, Again: true},
		"stale":    {LevelId: l.level, Period: epoch, Checking: never},
	} {
		if err := save(r); message(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	if n := l.count(`SELECT count(*) FROM admin_audit_log WHERE field = 'chores'`); n != 1 {
		t.Errorf("%d entries in the audit trail, want one", n)
	}
	got, err := l.svc.ListChoreRules(karin, nil)
	l.must(err)
	for _, r := range got.Rules {
		own := r.LevelId == l.level
		if r.ByLevel != own || (r.Period == weeks) == own || r.Parents == own {
			t.Errorf("the rules of %s: %v", r.LevelName, r)
		}
	}
	// Without the epochs no level can have them.
	bare := newSite(t)
	level := bare.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`)
	if _, err := bare.svc.SaveChoreRules(bare.as(seed.Karin), &corev1.SaveChoreRulesRequest{IdempotencyKey: key(), Rules: &corev1.ChoreRules{LevelId: level, Period: epoch, Checking: never}}); message(err) != "no_epochs" {
		t.Errorf("without epochs: %v", err)
	}
	if out, err := bare.svc.ListChoreRules(bare.as(seed.Karin), nil); err != nil || out.Epochs {
		t.Errorf("without epochs: %v %v", out, err)
	}
}

// The form of a chore: what it refuses, one extra chore for a list, and the version that was opened.
func TestChangeChore(t *testing.T) {
	l := newList(t, "Orientierungsschule", &corev1.ChoreRules{ByLevel: true, Period: oneDay, Checking: daily})
	petra := l.as(seed.TeacherNamed("Lang").Person())
	for want, c := range map[string]*corev1.Chore{"name": {}, "weekdays": {Name: "a", Weekdays: []int32{6}}, "parts": {Name: "a", Parts: []corev1.DayPart{0}},
		"seats": {Name: "a", Seats: 31}, "extra": {Name: "a", Extra: true, StandsIn: true}} {
		if err := l.add(petra, c); code(err) != codes.InvalidArgument || message(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	l.must(l.add(petra, &corev1.Chore{Name: "oben", Extra: true}))
	l.must(l.add(petra, &corev1.Chore{Name: "unten"}))
	change := func(c *corev1.Chore) error {
		_, err := l.svc.ChangeChore(petra, &corev1.ChangeChoreRequest{IdempotencyKey: key(), Chore: c})
		return err
	}
	unten := &corev1.Chore{Id: l.chores["unten"], Name: "Keller", Extra: true, Seats: 2, Weekdays: []int32{1, 5}, Parts: []corev1.DayPart{corev1.DayPart_DAY_PART_AFTERNOON}, Version: 1}
	l.must(change(unten))
	if err := change(unten); code(err) != codes.Aborted {
		t.Errorf("an old version: %v", err)
	}
	p := l.plan(petra, nil, "")
	if len(p.Chores) != 2 || p.Chores[0].Name != "Keller" || !p.Chores[0].Extra || p.Chores[0].Seats != 2 || !slices.Equal(p.Chores[0].Weekdays, []int32{1, 5}) || len(p.Chores[0].Parts) != 1 || p.Chores[1].Extra {
		t.Errorf("the chores: %v", p.Chores)
	}
	if err := change(&corev1.Chore{Id: l.chores["unten"], Name: "oben", Version: 2}); code(err) != codes.AlreadyExists {
		t.Errorf("a name twice: %v", err)
	}
	if err := change(&corev1.Chore{Id: term1, Name: "oben", Version: 2}); message(err) != "chore" {
		t.Errorf("no chore: %v", err)
	}
	// Somebody had it on a day: it is kept for that day, and nothing changes in it any more.
	if _, err := l.give(petra, "Finn Gerber", "oben", &corev1.AssignChoreRequest{Day: day(2026, 11, 9)}); err != nil {
		t.Fatal(err)
	}
	l.clock.Set(time.Date(2026, 11, 10, 10, 0, 0, 0, clock.Zurich))
	if out, err := l.svc.RemoveChore(petra, &corev1.RemoveChoreRequest{IdempotencyKey: key(), ChoreId: l.chores["oben"]}); err != nil || !out.Archived {
		t.Errorf("the removal: %v %v", out, err)
	}
	if err := change(&corev1.Chore{Id: l.chores["oben"], Name: "oben", Version: 3}); message(err) != "archived" {
		t.Errorf("a removed chore: %v", err)
	}
	l.must(l.add(petra, &corev1.Chore{Name: "oben"}))
}

// UJ-19.E2, E23, E28: weeks that overlap need a reason, a week of holidays is no chore week, and whoever was told of an assignment hears of its end.
func TestWeeks(t *testing.T) {
	s := newSite(t)
	lukas, karin := s.as(seed.Lukas), s.as(seed.Karin)
	made, err := s.svc.AddChore(lukas, &corev1.AddChoreRequest{IdempotencyKey: key(), ClassId: s.class("3./4. Klasse"), Name: "Tafel"})
	if err != nil {
		t.Fatal(err)
	}
	leo := s.student("Leo", "Keller")
	give := func(ctx context.Context, first, last *commonv1.LocalDate, reason string) (*corev1.AssignChoreResponse, error) {
		return s.svc.AssignChore(ctx, &corev1.AssignChoreRequest{IdempotencyKey: key(), ChoreId: made.Chore.Id, StudentId: leo, FirstWeek: first, LastWeek: last, OverrideReason: reason})
	}
	first, err := give(karin, day(2026, 10, 5), day(2026, 10, 26), "not needed")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := give(lukas, day(2026, 10, 26), day(2026, 11, 2), ""); err != nil || !out.Overlap || out.AssignmentId != "" {
		t.Fatalf("an overlap: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM chore_assignments`); n != 1 {
		t.Fatalf("%d assignments after a warning", n)
	}
	if out, err := give(lukas, day(2026, 10, 26), day(2026, 11, 2), "Leo will es"); err != nil || out.Overlap || out.AssignmentId == "" {
		t.Fatalf("an overlap with a reason: %v %v", out, err)
	}
	if n := s.count(`SELECT count(*) FROM chore_assignments WHERE override_reason IS NOT NULL AND override_by IS NOT NULL`); n != 1 {
		t.Errorf("%d reasons are stored, want one", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'CHORE_OVERLAP' AND reason = 'Leo will es' AND override`); n != 1 {
		t.Errorf("%d reasons in the audit trail, want one", n)
	}
	if _, err := give(lukas, day(2026, 10, 12), day(2026, 10, 19), ""); message(err) != "holiday_weeks" {
		t.Errorf("only holidays: %v", err)
	}
	s.clock.Set(time.Date(2026, 11, 2, 9, 0, 0, 0, clock.Zurich))
	check := func(w *commonv1.LocalDate) error {
		_, err := s.svc.SetChoreCheck(lukas, &corev1.SetChoreCheckRequest{IdempotencyKey: key(), AssignmentId: first.AssignmentId, WeekStart: w})
		return err
	}
	if err := check(day(2026, 10, 12)); message(err) != "holiday_week" {
		t.Errorf("a week of holidays: %v", err)
	}
	if err := check(day(2026, 10, 5)); err != nil {
		t.Fatal(err)
	}
	view, err := s.svc.GetClassChores(lukas, &corev1.GetClassChoresRequest{ClassId: s.class("3./4. Klasse")})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(view.Weeks, func(w *commonv1.LocalDate) bool { return proto.Equal(w, day(2026, 10, 12)) }) || len(view.Weeks) < 30 {
		t.Errorf("the weeks: %v", view.Weeks)
	}
	for _, x := range view.Students {
		if x.FirstName == "Leo" && x.Assignments[0].Weeks != 2 {
			t.Errorf("Leo's weeks: %v", x.Assignments)
		}
	}
	doc, err := s.svc.ExportChoreGrid(lukas, &corev1.ExportChoreGridRequest{ClassId: s.class("3./4. Klasse"), FirstWeek: day(2026, 10, 5), LastWeek: day(2026, 10, 26)})
	if err != nil || strings.Contains(string(pdftest.Plain(doc.Pdf)), "(Woche 42)") || !strings.Contains(string(pdftest.Plain(doc.Pdf)), "(Woche 44)") {
		t.Errorf("the grid: %v", err)
	}
	// What was checked stays: the period ends with it.
	off := func() error {
		_, err := s.svc.RemoveChoreAssignment(karin, &corev1.RemoveChoreAssignmentRequest{IdempotencyKey: key(), AssignmentId: first.AssignmentId})
		return err
	}
	if err := off(); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM chore_assignments WHERE last_week = '2026-10-05'`); n != 1 {
		t.Error("the checked week is gone")
	}
	if err := off(); message(err) != "checked" {
		t.Errorf("nothing is left to take off: %v", err)
	}
	for _, email := range []string{seed.Mirjam.Email, seed.Lukas.Email} {
		if n := s.count(`SELECT count(*) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = 'core.chore_removed' AND u.email = $1`, email); n != 1 {
			t.Errorf("%s: %d notices of the end", email, n)
		}
	}
	// The notice names the week that is taken off, not the checked one.
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = 'core.chore_removed' LIMIT 1`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if told, err := notify.ParseParams(payload); err != nil || told.Before != "44-44" {
		t.Errorf("the notice names %q, %v", told.Before, err)
	}
	// Only holidays are left after the checked week: the period ends, and there is nothing to tell.
	if first, err = give(karin, day(2026, 10, 5), day(2026, 10, 19), "Leo will es"); err != nil {
		t.Fatal(err)
	}
	if err := check(day(2026, 10, 5)); err != nil {
		t.Fatal(err)
	}
	if err := off(); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE kind = 'core.chore_removed'`); n != 2 {
		t.Errorf("%d notices, want the two of the first period", n)
	}
	if n := s.count(`SELECT count(*) FROM chore_assignments WHERE last_week = '2026-10-05'`); n != 2 {
		t.Errorf("%d periods end with their checked week, want 2", n)
	}
	for _, paper := range []corev1.ChorePaper{corev1.ChorePaper_CHORE_PAPER_DAY, corev1.ChorePaper_CHORE_PAPER_CHORES} {
		doc, err := s.svc.ExportChoreGrid(lukas, &corev1.ExportChoreGridRequest{ClassId: s.class("3./4. Klasse"), Paper: paper, Day: day(2026, 11, 3), FirstWeek: day(2026, 11, 2), LastWeek: day(2026, 11, 2)})
		if err != nil || !strings.Contains(string(pdftest.Plain(doc.Pdf)), "(Leo K.)") {
			t.Errorf("%s: %v", paper, err)
		}
	}
}
