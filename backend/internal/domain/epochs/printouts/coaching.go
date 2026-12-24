package printouts

import (
	"fmt"
	"strings"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// layoutCoaching places the coaching appointments of the student on the week plan (REQ-CUST-ACAD-054, REQ-CUST-ACAD-023): a card
// *Coaching* with the time, the coach's name and the note in each window its real time overlaps, without WS; one that does not hold
// every week of the epoch also prints its repetition and days.
func (c Context) layoutCoaching(out *plan, v *epochsv1.GetCoacheePlanResponse, covered func(weekday, first, last int, start, end string, byTime, beside bool) (int, int, string)) {
	epoch := v.GetGrid().GetEpoch().GetDates()
	for _, a := range c.Coaching[v.GetStudentId()] {
		info := a.GetCoachName()
		if a.GetNote() != "" {
			info += " · " + a.GetNote()
		}
		lines := []string{info}
		first, last := a.GetFirstDay(), a.GetLastDay()
		partial := a.GetRepeat() != epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY || key(first) > key(epoch.GetFirstDay()) || key(last) < key(epoch.GetLastDay())
		if partial {
			rep := ""
			switch a.GetRepeat() {
			case epochsv1.CoachingRepeat_COACHING_REPEAT_BIWEEKLY:
				rep = c.t(i18n.PrintCoachingBiweekly, nil) + " · "
			case epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE:
				rep = c.t(i18n.PrintCoachingOnce, nil) + " · " + dayText(first)
			default:
				rep = c.t(i18n.PrintCoachingWeekly, nil) + " · "
			}
			if a.GetRepeat() != epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE {
				rep += dayText(first) + "–" + dayText(last)
			}
			lines = append(lines, rep)
		}
		wd := int(a.GetWeekday())
		entry := &epochsv1.PlanOverviewEntry{Title: c.t(i18n.PrintCoaching, nil), StartsAt: a.GetStartsAt(), EndsAt: a.GetEndsAt()}
		if a.GetRepeat() == epochsv1.CoachingRepeat_COACHING_REPEAT_ONCE {
			entry.OnceOn = first
		}
		from, to, _ := covered(wd, 0, 0, a.GetStartsAt(), a.GetEndsAt(), true, true)
		if from < 0 {
			out.untimed = append(out.untimed, entry)
			out.outside = append(out.outside, c.t(i18n.PrintCoaching, nil)+" · "+c.weekday(wd)+" "+a.GetStartsAt()+"–"+a.GetEndsAt()+" · "+strings.Join(lines, " · "))
			continue
		}
		b := &planBlock{weekday: wd, from: from, to: to, lead: c.t(i18n.PrintCoaching, nil),
			when: a.GetStartsAt() + "–" + a.GetEndsAt(), info: lines, entry: entry}
		b.fill, b.tinted = Tint(a.GetColour())
		out.blocks = append(out.blocks, b)
	}
}

// key orders a calendar day.
func key(d interface {
	GetYear() int32
	GetMonth() int32
	GetDay() int32
}) int32 {
	return d.GetYear()*10000 + d.GetMonth()*100 + d.GetDay()
}

// dayText writes a day as "20.10.2026".
func dayText(d interface {
	GetYear() int32
	GetMonth() int32
	GetDay() int32
}) string {
	return fmt.Sprintf("%02d.%02d.%d", d.GetDay(), d.GetMonth(), d.GetYear())
}
