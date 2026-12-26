package people

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// worldDay is a day of November 2026.
func worldDay(n int) time.Time { return time.Date(2026, 11, n, 0, 0, 0, 0, time.UTC) }

const worldDays = 7

// deputyWorld is one child, the appointments of one coach and a family that knows only what it reads of them.
type deputyWorld struct {
	// plan says for each day who the coach of the child is: her own letter or another one, "g" for a gap between two school years, "." for a day before or
	// after her time at the school, "?" for the days after a school year while the next one is not released. A stretch of one letter is an enrolment. "" is this coach on every day.
	plan, letter string
	list         []worldDeputy
	known        []stint
	reads        [worldDays + 1]string // whom the family believes in on a day, by its notices alone
	log          []string
}

type worldDeputy struct {
	stint
	tell, covers bool
}

// real are the periods that hold for the child, with the days that have passed.
func (w *deputyWorld) real() (out []stint) {
	for _, d := range w.list {
		if d.covers {
			out = append(out, d.stint)
		}
	}
	return out
}

// hers reports whether the child is with the coach on a day; a gap belongs to the coach before it, and so do the days nobody knows
// anything of yet.
func (w *deputyWorld) hers(day int) bool {
	if w.plan == "" {
		return true
	}
	before := strings.TrimRight(w.plan[:day], "g?")
	return strings.HasSuffix(before, w.letter)
}

// days is the plan as the database has it.
func (w *deputyWorld) days() (out coacheeDays) {
	if w.plan == "" {
		return coacheeDays{{First: worldDay(1), Last: worldDay(worldDays), Hers: true}}
	}
	for d := 1; d <= worldDays; d++ {
		c := w.plan[d-1 : d]
		switch {
		case c == ".":
		case c == "?" || d > 1 && w.plan[d-2:d-1] == c:
			out[len(out)-1].Last = worldDay(d)
		default:
			out = append(out, stay{First: worldDay(d), Last: worldDay(d), Hers: c == w.letter, Gap: c == "g"})
		}
	}
	return out
}

// hears reports whether the family is to hear of said on a day: the child is with the coach, and a coachee on one of the days around it, not only in a gap.
func (w *deputyWorld) hears(said stint, day int) bool {
	in := func(d int) bool { return d >= 1 && d <= worldDays && said.has(worldDay(d)) && w.hers(d) }
	if !in(day) {
		return false
	}
	first, last := day, day
	for in(first - 1) {
		first--
	}
	for in(last + 1) {
		last++
	}
	return w.plan == "" || strings.ContainsAny(w.plan[first-1:last], w.letter+"?")
}

// at is who stands in for the coach at the child, "" when the child is not with her.
func (w *deputyWorld) at(day int) (who string, tell bool) {
	for _, d := range w.list {
		if d.covers && w.hers(day) && d.has(worldDay(day)) {
			return d.UserID, d.tell
		}
	}
	return "", false
}

// step tells the family and checks what it reads against who stands in; "" when all is well.
// unread: nobody tells the family of the other coach.
func (w *deputyWorld) step(today int, unread bool, said ...stint) string {
	say, keep := childNews(worldDay(today), "Lukas Meier", unread, unread, w.days(), w.known, w.real(), said)
	w.known = keep
	days := func(p string) (int, int) {
		first, last, _ := strings.Cut(p, "|")
		a, err1 := time.Parse(time.DateOnly, first)
		b, err2 := time.Parse(time.DateOnly, last)
		if err1 != nil || err2 != nil {
			panic(p)
		}
		return a.Day(), b.Day()
	}
	for _, p := range say {
		w.log = append(w.log, fmt.Sprintf("  reads %s %q -> %q", p.Subject, p.Before, p.After))
		was := w.reads
		if p.Before != "" {
			a, b := days(p.Before)
			for d := a; d <= b; d++ {
				if w.reads[d] == p.Subject {
					w.reads[d] = ""
				}
			}
		}
		switch {
		case p.After != "":
			a, b := days(p.After)
			for d := a; d <= b; d++ {
				w.reads[d] = p.Subject
				// A child that was taken out of a period that runs has no deputy in it any more, also for the days that have passed.
				if who, _ := w.at(d); who != p.Subject && (who != "" || d >= today) {
					return fmt.Sprintf("reads that %s stands in on day %d, and it is %q", p.Subject, d, who)
				}
			}
		case p.Before == "":
			if who, _ := w.at(today); who != "" {
				return "reads that the coach is the coach again, and " + who + " stands in today"
			}
			if !w.hers(today) {
				return "reads that the coach is the coach again, and the child is with another one"
			}
			if w.reads[today] != p.Subject {
				return "reads the end of somebody it does not know of"
			}
			for d := today; d <= worldDays && w.reads[d] == p.Subject; d++ {
				w.reads[d] = ""
			}
		}
		if was == w.reads {
			return "reads something twice"
		}
	}
	for d := today; d <= worldDays; d++ {
		who, tell := w.at(d)
		if !w.hers(d) && !unread {
			continue // the family reads who the coach is on these days
		}
		switch knows := w.reads[d]; {
		case knows != "" && who == "":
			return fmt.Sprintf("believes in %s on day %d, and nobody stands in", knows, d)
		case knows != "" && knows != who && tell:
			return fmt.Sprintf("believes in %s on day %d, and it was to hear of %s", knows, d, who)
		}
		for _, x := range said {
			if w.hears(x, d) && w.reads[d] != x.UserID {
				return fmt.Sprintf("does not know of %s on day %d", x.UserID, d)
			}
		}
		stored := ""
		for _, k := range keep {
			if k.has(worldDay(d)) {
				if stored != "" {
					return fmt.Sprintf("two periods are written down for day %d", d)
				}
				stored = k.UserID
			}
		}
		if stored != w.reads[d] {
			return fmt.Sprintf("knows of %q on day %d, and %q is written down", w.reads[d], d, stored)
		}
	}
	return ""
}

// set does what SetCoachDeputy does with the appointment i (-1 for a new one); false when it refuses.
func (w *deputyWorld) set(today, i int, in worldDeputy) bool {
	if in.Last.Before(worldDay(today)) || i < 0 && in.First.Before(worldDay(today)) {
		return false
	}
	list := slices.Clone(w.list)
	if i >= 0 {
		old := list[i]
		started := old.First.Before(worldDay(today))
		switch {
		case old.Last.Before(worldDay(today)):
			return false
		case started && old.UserID == in.UserID:
			in.First = old.First
		case in.First.Before(worldDay(today)):
			in.First = worldDay(today)
		}
		if started && old.UserID != in.UserID {
			if end := in.First.AddDate(0, 0, -1); end.Before(old.Last) {
				list[i].Last = end
			}
			list = append(list, in)
		} else {
			list[i] = in
		}
	} else {
		list = append(list, in)
	}
	for a := range list {
		for b := range a {
			if list[a].meets(list[b].stint) {
				return false
			}
		}
	}
	w.list = list
	var said []stint
	if in.tell && in.covers {
		said = append(said, in.stint)
	}
	w.log = append(w.log, fmt.Sprintf("day %d: %s %s, tick %t, the child %t", today, in.UserID, in.period(), in.tell, in.covers))
	return w.check(today, false, said...)
}

// end does what RemoveCoachDeputy does.
func (w *deputyWorld) end(today, i int) bool {
	d := w.list[i]
	if d.Last.Before(worldDay(today)) {
		return false
	}
	w.list = slices.Clone(w.list)
	if d.First.Before(worldDay(today)) {
		w.list[i].Last = worldDay(today - 1)
	} else {
		w.list = slices.Delete(w.list, i, i+1)
	}
	w.log = append(w.log, fmt.Sprintf("day %d: %s %s ends", today, d.UserID, d.period()))
	return w.check(today, false)
}

func (w *deputyWorld) check(today int, unread bool, said ...stint) bool {
	if bad := w.step(today, unread, said...); bad != "" {
		w.log = append(w.log, "  WRONG: "+bad)
	}
	return true
}

func (w *deputyWorld) wrong() bool {
	return len(w.log) > 0 && strings.HasPrefix(w.log[len(w.log)-1], "  WRONG")
}

// follow does what tellNewCoachDeputies does after a change of the plan: with the coach before (comes false) or the new one.
func (w *deputyWorld) follow(today int, plan string, comes, unread bool) {
	w.plan = plan
	w.log = append(w.log, fmt.Sprintf("day %d: the coaches are %s, seen from %s, read %t", today, plan, w.letter, !unread))
	var said []stint
	if comes {
		for _, d := range w.list {
			if d.tell && d.covers && !d.Last.Before(worldDay(today)) {
				said = append(said, d.stint)
			}
		}
	} else if !unread {
		w.known = w.days().all(w.known)
		for d := 1; d <= worldDays; d++ {
			if !w.hers(d) {
				w.reads[d] = ""
			}
		}
	}
	w.check(today, !comes && unread, said...)
}

func someone(who string, first, last int, tell, covers bool) worldDeputy {
	return worldDeputy{stint{UserID: who, Name: who, First: worldDay(first), Last: worldDay(last)}, tell, covers}
}

// After the notices the family never believes in a deputy on a day on which nobody stands in or somebody it was to hear of does, reads nothing false and nothing
// twice: every pair of changes to a period, and many longer chains, over seven days.
func TestFamilyNews_neverContradictsWhoStandsIn(t *testing.T) {
	var all []worldDeputy
	for _, who := range []string{"Petra", "Simon"} {
		for first := 1; first <= worldDays; first++ {
			for last := first; last <= worldDays; last++ {
				for _, tell := range []bool{true, false} {
					for _, covers := range []bool{true, false} {
						all = append(all, someone(who, first, last, tell, covers))
					}
				}
			}
		}
	}
	wrong := 0
	report := func(w deputyWorld) {
		if wrong++; wrong <= 5 {
			t.Errorf("\n%s", strings.Join(w.log, "\n"))
		}
	}
	fork := func(w deputyWorld) deputyWorld { w.log = slices.Clone(w.log); return w }
	tried := 0
	for _, a := range all {
		var begun deputyWorld
		if !begun.set(1, -1, a) {
			continue
		}
		if begun.wrong() {
			report(begun)
			continue
		}
		for _, today := range []int{1, 3} {
			for i := -1; i <= 0; i++ {
				for _, b := range all {
					w := fork(begun)
					if !w.set(today, i, b) {
						continue
					}
					if tried++; w.wrong() {
						report(w)
						continue
					}
					for _, later := range []int{today, 5} {
						for j := range w.list {
							if x := fork(w); x.end(later, j) {
								if tried++; x.wrong() {
									report(x)
								}
							}
						}
					}
				}
			}
			if w := fork(begun); w.end(today, 0) && w.wrong() {
				report(w)
			}
		}
	}
	dice := rand.New(rand.NewPCG(519, 30))
	for range 60000 {
		var w deputyWorld
		for today := 1; today <= worldDays && !w.wrong(); today += dice.IntN(3) {
			if len(w.list) > 0 && dice.IntN(4) == 0 {
				w.end(today, dice.IntN(len(w.list)))
			} else {
				w.set(today, dice.IntN(len(w.list)+1)-1, all[dice.IntN(len(all))])
			}
			tried++
		}
		if w.wrong() {
			report(w)
		}
	}
	// A child that changes the coach, joins or leaves with the next school year, or has a gap in the holidays, seen from both coaches.
	for range 60000 {
		plan := []string{"LLLLLLL", "LLgLLLL", "MMgLLLL", "LLgMMMM", ".ggLLLL", "..LLLLL", "LLLLg..", "LLL....", "LLggMMM", "MMMLLLL", "LLLMMMM", "LLMgLLL", "LLLL???", "MM?????", "LLLMM??"}[dice.IntN(15)]
		both := [2]deputyWorld{{plan: plan, letter: "L"}, {plan: plan, letter: "M"}}
		for today := 1; today <= worldDays && !both[0].wrong() && !both[1].wrong(); today += dice.IntN(3) {
			w := &both[dice.IntN(2)]
			switch n := dice.IntN(7); {
			case n == 0: // the coach of an enrolment that has not ended changes; only that of today is read
				d := today + dice.IntN(worldDays-today+1)
				was := plan[d-1 : d]
				if was != "L" && was != "M" { // nothing to change: the next day
					continue
				}
				first, last := d, d
				for first > 1 && plan[first-2:first-1] == was {
					first--
				}
				for last < worldDays && plan[last:last+1] == was {
					last++
				}
				from, to := 0, 1
				if was == "M" {
					from, to = 1, 0
				}
				plan = plan[:first-1] + strings.Repeat(both[to].letter, last-first+1) + plan[last:]
				both[from].follow(today, plan, false, first > today)
				both[to].follow(today, plan, true, first > today)
			case n == 1 && strings.Contains(plan, "?"): // the next school year is released, with a gap before it and either coach
				unknown := strings.Count(plan, "?")
				plan = strings.Replace(plan, "?", "g", 1)
				plan = strings.ReplaceAll(plan, "?", both[dice.IntN(2)].letter)
				for i := range both {
					w := &both[i]
					w.plan = plan
					w.log = append(w.log, fmt.Sprintf("day %d: the next year is released, the coaches are %s", today, plan))
					// The release tells nothing yet: what a family knew of the days on which another one is the coach now is left out here.
					w.known = w.days().all(w.known)
					for d := worldDays - unknown + 1; d <= worldDays; d++ {
						if !w.hers(d) {
							w.reads[d] = ""
						}
					}
				}
			case n == 2 && len(w.list) > 0:
				w.end(today, dice.IntN(len(w.list)))
			default:
				w.set(today, dice.IntN(len(w.list)+1)-1, all[dice.IntN(len(all))])
			}
			tried++
		}
		for _, w := range both {
			if w.wrong() {
				report(w)
			}
		}
	}
	if tried < 50000 {
		t.Errorf("only %d changes were tried", tried)
	}
	if wrong > 0 {
		t.Errorf("%d of %d are wrong", wrong, tried)
	}
}

// A coach who left is not the coach again: the family reads until when her deputy stood in, and that a period that was to come does not.
func TestFamilyNews_theCoachIsGone(t *testing.T) {
	known := []stint{someone("Petra", 1, 4, true, true).stint, someone("Simon", 5, 7, true, true).stint}
	real := []stint{someone("Petra", 1, 2, true, true).stint}
	say, keep := familyNews(worldDay(3), "Lukas Meier", true, known, real, nil)
	want := []notify.Params{{Subject: "Petra", Message: "Lukas Meier", Before: "2026-11-01|2026-11-04", After: "2026-11-01|2026-11-02"},
		{Subject: "Simon", Message: "Lukas Meier", Before: "2026-11-05|2026-11-07"}}
	if !slices.Equal(say, want) || len(keep) != 0 {
		t.Errorf("reads %+v, keeps %+v", say, keep)
	}
}

// Of a deputy who comes back later the family reads until when she was there, not that all is over: that would be false of the days she still comes.
func TestFamilyNews_sheComesBack(t *testing.T) {
	now, later := someone("Petra", 1, 4, true, true).stint, someone("Petra", 5, 7, true, true).stint
	say, keep := familyNews(worldDay(3), "Lukas Meier", false, []stint{now, later}, []stint{someone("Petra", 1, 2, true, true).stint, later}, nil)
	want := []notify.Params{{Subject: "Petra", Message: "Lukas Meier", Before: "2026-11-01|2026-11-04", After: "2026-11-01|2026-11-02"}}
	if !slices.Equal(say, want) || !slices.Equal(keep, []stint{later}) {
		t.Errorf("reads %+v, keeps %+v", say, keep)
	}
}

// Somebody else took over without a word before she began, and then the days get fewer: nothing came of hers.
func TestFamilyNews_sheNeverBegan(t *testing.T) {
	known := []stint{someone("Petra", 1, 4, true, true).stint}
	say, keep := familyNews(worldDay(2), "Lukas Meier", false, known, []stint{someone("Simon", 1, 2, false, true).stint}, nil)
	want := []notify.Params{{Subject: "Petra", Message: "Lukas Meier", Before: "2026-11-01|2026-11-04"}}
	if !slices.Equal(say, want) || len(keep) != 0 {
		t.Errorf("reads %+v, keeps %+v", say, keep)
	}
}
