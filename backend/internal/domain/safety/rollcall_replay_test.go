package safety_test

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// words reads statements as they are written down: "08:05 da Daniel | 08:07 fehlt Petra | 08:12 Fertig OPEN | 08:20 zu FOUND | 08:30 da Karin!". A "!" is a decision,
// "da Daniel =08:20" says when she came, "am 14:10 da Petra" stands on the list of the morning.
func words(t *testing.T, text string) (out []safety.Word) {
	t.Helper()
	for _, x := range strings.Split(text, "|") {
		f := strings.Fields(x)
		if len(f) == 0 {
			continue
		}
		w := safety.Word{Half: settings.Morning}
		morning := f[0] == "am"
		if morning {
			f = f[1:]
		}
		if w.At = f[0]; !morning && w.At >= "13:00" {
			w.Half = settings.Afternoon
		}
		more := ""
		if len(f) > 2 {
			more = f[2]
		}
		switch f[1] {
		case "da", "fehlt", "offen":
			w.What = map[string]byte{"da": 'P', "fehlt": 'M', "offen": 'O'}[f[1]]
			w.Who, w.Decides = strings.CutSuffix(more, "!")
			if len(f) > 3 {
				w.Arrived = strings.TrimPrefix(f[3], "=")
			}
		case "Fertig":
			w.What, w.Held = 'D', more
		case "zu":
			w.What, w.Outcome = 'C', more
		case "Alarm":
			w.What = 'E'
		default:
			t.Fatalf("what is %q?", x)
		}
		out = append(out, w)
	}
	return out
}

// The rules of rollcall_verdict.go (REQ-CUST-SAFE-001, -002), row by row and written from them by hand. OPEN beside Fertig: she was awaited and not ticked; HERE:
// everybody is there by default; EXCUSED or nothing: nobody waits for her.
func TestVerdict(t *testing.T) {
	const (
		here, missing, open, excused, away = isHere, isMissing, isOpen, isExcused, safetyv1.RollCallState_ROLL_CALL_STATE_AWAY

		roll, gone, alarm, none = "ROLL_CALL", "GONE", "EVACUATION", ""
	)
	ticks, byDefault, noon := safety.Known{Ticking: true, Rest: "OPEN"}, safety.Known{Rest: "HERE"}, safety.Known{Ticking: true, Rest: "OPEN", Noon: true}
	excusedNow := safety.Known{Ticking: true, Excused: true}
	for _, c := range []struct {
		rule, words string
		k           safety.Known
		half        settings.Part
		state       safetyv1.RollCallState
		result      string
		source      string // of the case that is open at the end; none: no case is open
		since       string
		differ      string
	}{
		{"R1 nobody has said anything, everybody is ticked", "", ticks, 1, open, "", none, "", ""},
		{"R1 nobody has said anything, everybody is there", "", byDefault, 1, here, "", none, "", ""},
		{"R1 one is there", "08:05 da Daniel", ticks, 1, here, "", none, "", ""},
		{"R1 one is marked missing", "08:05 fehlt Daniel", byDefault, 1, missing, "", none, "", ""},
		{"R1 the last word of one person", "08:05 da Daniel | 08:06 fehlt Daniel", ticks, 1, missing, "", none, "", ""},
		{"R1 corrected twice", "08:05 fehlt Daniel | 08:06 da Daniel", ticks, 1, here, "", none, "", ""},
		{"R1 the morning is before the afternoon", "am 14:10 da Petra | 13:45 Fertig OPEN", ticks, 3, missing, "UNREPORTED", roll, "13:45", ""},

		{"R2 the last statement holds, whoever says it", "08:02 fehlt Petra | 08:06 da Daniel", ticks, 1, here, "", none, "", ""},
		{"R2 taken back", "08:02 da Petra | 08:06 offen Petra", ticks, 1, open, "", none, "", ""},
		{"R2 nobody has seen her by the end", "08:12 Fertig OPEN", ticks, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R2 there by default at the end", "08:12 Fertig HERE", byDefault, 1, here, "PRESENT", none, "", ""},
		{"R2 seen before the end, arrived after it", "08:05 da Lukas | 08:12 Fertig OPEN", ticks, 1, here, "PRESENT", none, "", ""},
		{"R2 marked missing before the end", "08:05 fehlt Daniel | 08:12 Fertig HERE", byDefault, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R2 marked missing before the end, and excused", "08:05 fehlt Petra | 08:12 Fertig EXCUSED", excusedNow, 1, excused, "REPORTED", none, "", ""},
		{"R2 excused, and marked before the end", "08:05 fehlt Petra", excusedNow, 1, excused, "", none, "", ""},
		{"R2 a report after the end about an excused child", "08:12 Fertig EXCUSED | 09:00 fehlt Petra", excusedNow, 1, missing, "UNREPORTED", roll, "09:00", ""},
		{"R2 excused, and there all the same", "08:05 da Petra | 08:12 Fertig EXCUSED", excusedNow, 1, here, "PRESENT", none, "", ""},
		{"R2 answered in the same half-day, and then the end", "13:32 Alarm | 13:40 zu WITH_PARENT | 13:45 Fertig OPEN", ticks, 3, open, "UNREPORTED", none, "", ""},
		{"R2 nobody waits for her at the end", "08:05 fehlt Petra | 08:12 Fertig", safety.Known{Ticking: true, Await: onsite.Coming}, 1, open, "", none, "", ""},

		{"R2 marked missing before the end, and away for an hour just now", "08:05 fehlt Petra | 08:12 Fertig BEEN", safety.Known{Been: true, Await: onsite.Coming}, 1, open, "", none, "", ""},
		{"R2 there by default, and away for an hour just now", "08:12 Fertig BEEN", safety.Known{Been: true, Await: onsite.Coming}, 1, here, "PRESENT", none, "", ""},
		{"R2 her absence was entered, and withdrawn", "08:12 Fertig OPEN | 08:20 zu REPORTED", ticks, 1, open, "UNREPORTED", none, "", ""},
		{"R8 her absence was entered, and withdrawn", "08:12 Fertig OPEN | 08:20 zu REPORTED", byDefault, 3, open, "", none, "", ""},

		{"R3 before the end", "08:03 da Daniel | 08:05 fehlt Petra", ticks, 1, missing, "", none, "", "Daniel Petra"},
		{"R3 fifteen minutes are a contradiction", "08:03 da Daniel | 08:18 fehlt Petra", ticks, 1, missing, "", none, "", "Daniel Petra"},
		{"R3 sixteen are none", "08:03 da Daniel | 08:19 fehlt Petra", ticks, 1, missing, "", none, "", ""},
		{"R3 the end is no statement about her", "08:03 da Daniel | 08:12 Fertig OPEN | 08:15 fehlt Petra", ticks, 1, missing, "UNREPORTED", roll, "08:12", "Daniel Petra"},
		{"R3 the end where everybody is there by default", "08:03 da Daniel | 08:12 Fertig HERE | 08:15 fehlt Petra", byDefault, 1, missing, "PRESENT", gone, "08:15", "Daniel Petra"},
		{"R3 on an open case", "08:12 Fertig OPEN | 08:20 da Daniel | 08:25 fehlt Petra", ticks, 1, missing, "UNREPORTED", roll, "08:12", "Daniel Petra"},
		{"R3 decided as there, before the end", "08:03 da Daniel | 08:05 fehlt Petra | 08:06 da Karin! | 08:12 Fertig OPEN", ticks, 1, here, "PRESENT", none, "", ""},
		{"R3 decided as missing, before the end", "08:03 da Daniel | 08:05 fehlt Petra | 08:06 fehlt Karin! | 08:12 Fertig OPEN", ticks, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R3 decided as there, on the open case", "08:12 Fertig OPEN | 08:20 da Daniel | 08:25 fehlt Petra | 08:30 da Karin!", ticks, 1, here, "LATE", none, "", ""},
		{"R3 decided as missing, on the open case", "08:12 Fertig OPEN | 08:20 da Daniel | 08:25 fehlt Petra | 08:30 fehlt Karin!", ticks, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R3 a statement after the decision is judged anew", "08:03 da Daniel | 08:05 fehlt Petra | 08:06 da Karin! | 08:09 fehlt Petra", ticks, 1, missing, "", none, "", "Karin Petra"},
		{"R3 the one who saw her says so herself", "08:03 da Daniel | 08:05 fehlt Petra | 08:07 fehlt Daniel", ticks, 1, missing, "", none, "", ""},
		{"R4 a contradicted sighting is given up later", "08:12 Fertig OPEN | 08:15 da Petra | 08:20 fehlt Daniel | 08:40 offen Petra", ticks, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R4 the report is taken back, which is no sighting", "08:03 da Daniel | 08:12 Fertig OPEN | 08:15 fehlt Petra | 08:16 offen Petra", ticks, 1, missing, "PRESENT", gone, "08:15", ""},
		{"R3 closed by the office", "08:12 Fertig OPEN | 08:20 da Daniel | 08:25 fehlt Petra | 08:30 zu EXCUSED", ticks, 1, open, "UNREPORTED", none, "", ""},

		{"R4 seen after the end", "08:12 Fertig OPEN | 08:20 da Daniel", ticks, 1, here, "LATE", none, "", ""},
		{"R4 seen before the report on which the case stands", "08:12 Fertig HERE | 10:10 da Daniel | 10:40 fehlt Petra", byDefault, 1, missing, "PRESENT", gone, "10:40", ""},
		{"R4 taken back at once", "08:12 Fertig OPEN | 08:20 da Daniel | 08:21 offen Daniel", ticks, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R4 confirmed by a later sighting", "08:12 Fertig OPEN | 08:20 da Daniel | 08:25 fehlt Petra | 09:10 da Karin", ticks, 1, here, "LATE", none, "", ""},
		{"R4 missing in the morning, seen in the afternoon", "08:12 Fertig OPEN | 13:40 da Daniel", ticks, 3, here, "", none, "", ""},
		{"R4 the list of the morning says so too", "08:12 Fertig OPEN | 13:40 da Daniel", ticks, 1, here, "UNREPORTED", none, "", ""},
		{"R4 after an alarm", "09:00 Alarm | 09:20 da Daniel", ticks, 1, here, "", none, "", ""},
		{"R4 the list of the morning finds nobody of the afternoon", "13:45 Fertig OPEN | am 14:10 da Petra", ticks, 3, missing, "UNREPORTED", roll, "13:45", ""},

		{"R5 a report from before the closing", "08:12 Fertig HERE | 10:20 fehlt Daniel | 10:25 fehlt Petra | 10:30 zu EXCUSED", byDefault, 1, open, "PRESENT", none, "", ""},
		{"R5 a report from after the closing", "08:12 Fertig HERE | 10:20 fehlt Daniel | 10:30 zu EXCUSED | 10:40 fehlt Petra", byDefault, 1, missing, "PRESENT", gone, "10:40", ""},
		{"R5 found by the office", "08:12 Fertig OPEN | 10:30 zu FOUND", ticks, 1, here, "UNREPORTED", none, "", ""},
		{"R5 found by the office before the end", "13:32 Alarm | 13:40 zu FOUND | 13:45 Fertig OPEN", ticks, 3, here, "PRESENT", none, "", ""},
		{"R5 the end of the afternoon after an answer of the morning", "08:12 Fertig OPEN | 10:30 zu EXCUSED | 13:45 Fertig OPEN", ticks, 3, missing, "UNREPORTED", roll, "13:45", ""},

		{"R6 late, then gone", "08:12 Fertig OPEN | 10:10 da Daniel | 10:20 fehlt Daniel", ticks, 1, missing, "LATE", gone, "10:20", ""},
		{"R6 late, then gone, says somebody else", "08:12 Fertig OPEN | 10:10 da Daniel | 10:40 fehlt Petra", ticks, 1, missing, "LATE", gone, "10:40", ""},
		{"R6 a slip before the end", "08:05 da Daniel | 08:06 fehlt Daniel | 08:12 Fertig OPEN", ticks, 1, missing, "UNREPORTED", roll, "08:12", ""},
		{"R6 no slip after more than fifteen minutes", "07:50 da Daniel | 08:06 fehlt Daniel | 08:12 Fertig OPEN", ticks, 1, missing, "PRESENT", gone, "08:12", ""},
		{"R6 no slip after the end", "08:05 da Daniel | 08:12 Fertig OPEN | 08:14 fehlt Daniel", ticks, 1, missing, "PRESENT", gone, "08:14", ""},
		{"R6 gone, and back", "08:05 da Daniel | 08:12 Fertig OPEN | 09:00 fehlt Petra | 11:00 da Petra", ticks, 1, here, "PRESENT", none, "", ""},
		{"R6 seen by one, contradicted by another one", "07:40 da Karin | 08:20 da Daniel | 08:12 Fertig OPEN | 08:25 fehlt Petra", ticks, 1, missing, "PRESENT", gone, "08:25", "Daniel Petra"},
		{"R6 late with a time", "08:05 da Daniel =08:20 | 08:12 Fertig OPEN", ticks, 1, here, "LATE", none, "", ""},
		{"R6 the time comes with a second tick", "08:05 da Daniel | 08:06 da Daniel =08:20 | 08:12 Fertig OPEN", ticks, 1, here, "LATE", none, "", ""},
		{"R6 not back after eating at home", "08:05 da Daniel | 08:12 Fertig OPEN | 13:45 Fertig OPEN", ticks, 3, missing, "UNREPORTED", roll, "13:45", ""},
		{"R6 gone after eating at the school", "08:05 da Daniel | 08:12 Fertig OPEN | 13:45 Fertig OPEN", noon, 3, missing, "UNREPORTED", gone, "13:45", ""},
		{"R6 eats at the school, and was never there", "08:12 Fertig OPEN | 10:00 zu EXCUSED | 13:45 Fertig OPEN", noon, 3, missing, "UNREPORTED", roll, "13:45", ""},
		{"R6 seen in the afternoon already", "13:35 da Daniel | 13:45 Fertig OPEN | 14:30 fehlt Petra", ticks, 3, missing, "PRESENT", gone, "14:30", ""},

		{"R8 missing since the morning: the afternoon does not move the case", "08:12 Fertig OPEN | 13:45 Fertig OPEN", ticks, 3, missing, "UNREPORTED", roll, "08:12", ""},
		{"R8 marked in the morning, and nobody finished it", "08:05 fehlt Daniel", byDefault, 3, open, "", none, "", ""},
		{"R8 nobody ticked her in the morning", "", safety.Known{Rest: "OPEN"}, 3, open, "", none, "", ""},
		{"R8 a contradiction of the morning is a doubt", "08:03 da Daniel | 08:05 fehlt Petra", byDefault, 3, open, "", none, "", ""},
		{"R8 doubt at the end of the afternoon", "08:05 fehlt Daniel | 13:45 Fertig HERE", byDefault, 3, missing, "UNREPORTED", roll, "13:45", ""},
		{"R8 a contradiction on an open case goes on", "08:12 Fertig OPEN | 08:20 da Daniel | 08:25 fehlt Petra", ticks, 3, missing, "", roll, "08:12", "Daniel Petra"},
		{"R8 the case of yesterday", "", safety.Known{Rest: "HERE", Doubt: true}, 1, open, "", none, "", ""},
		{"R8 the case of yesterday, seen today", "08:05 da Daniel", safety.Known{Rest: "HERE", Doubt: true}, 3, here, "", none, "", ""},
		{"R8 away with the school in the morning", "", safety.Known{Rest: ""}, 3, here, "", none, "", ""},
		{"away with the school", "", safety.Known{Trip: true, Await: onsite.Away}, 1, away, "", none, "", ""},
		{"an alarm after the check-in", "08:05 da Daniel | 08:12 Fertig OPEN | 09:00 Alarm", ticks, 1, missing, "PRESENT", alarm, "09:00", ""},
	} {
		list := words(t, c.words)
		got := safety.Judge(c.k, list, c.half)
		differ := strings.TrimSpace(got.Had + " " + got.Lacks)
		if got.State != c.state || got.Result != c.result || got.Source != c.source || got.Since != c.since || got.Open != (c.source != none) || differ != c.differ {
			t.Errorf("%s (%s):\n  got  %v %q, case %q since %q, differ %q\n  want %v %q, case %q since %q, differ %q", c.rule, c.words, got.State, got.Result, got.Source, got.Since, differ,
				c.state, c.result, c.source, c.since, c.differ)
		}
		slices.Reverse(list)
		if back := safety.Judge(c.k, list, c.half); back != got {
			t.Errorf("%s: %+v when it arrives the other way round, not %+v", c.rule, back, got)
		}
	}
}

// oracle is a second, naive reading of the rules R1 to R6: it asks backwards and with words where the code goes forward once.
type oracle struct {
	k    safety.Known
	list []safety.Word
}

func newOracle(k safety.Known, list []safety.Word) oracle {
	list = slices.Clone(list)
	place := func(what byte) int { return strings.IndexByte("PMOE  DC", what) / 3 } // at the same time
	slices.SortStableFunc(list, func(a, b safety.Word) int {
		return cmp.Or(cmp.Compare(a.Half, b.Half), strings.Compare(a.At, b.At), cmp.Compare(place(a.What), place(b.What)))
	})
	return oracle{k, list}
}

func (o oracle) find(from, to int, ok func(i int, w safety.Word) bool) int {
	for i := max(from, 0); i < min(to, len(o.list)); i++ {
		if ok(i, o.list[i]) {
			return i
		}
	}
	return -1
}

func (o oracle) soon(i, j int) bool {
	return minuteOf(o.list[j].At)-minuteOf(o.list[i].At) <= 15
}

// minuteOf is the minute of the day of an "HH:MM".
func minuteOf(at string) int {
	return (int(at[0]-'0')*10+int(at[1]-'0'))*60 + int(at[3]-'0')*10 + int(at[4]-'0')
}

// against is the report of somebody else that contradicts the sighting i; -1 for none.
func (o oracle) against(i int) int {
	me := o.list[i]
	j := o.find(i+1, len(o.list), func(j int, w safety.Word) bool {
		withdrawn := o.find(j+1, len(o.list), func(_ int, x safety.Word) bool { return x.What == 'O' && x.Who == w.Who && x.Half == w.Half }) >= 0
		return w.What == 'M' && w.Half == me.Half && w.Who != me.Who && o.soon(i, j) && !withdrawn
	})
	if j < 0 || o.find(i+1, j, func(_ int, w safety.Word) bool { return w.Half == me.Half && (w.What == 'C' || w.Decides) }) >= 0 {
		return -1
	}
	return j
}

// counts reports whether a sighting is one.
func (o oracle) counts(i int) bool {
	me := o.list[i]
	own := o.find(i+1, len(o.list), func(_ int, w safety.Word) bool {
		return w.Half == me.Half && w.Who == me.Who && (w.What == 'M' || w.What == 'O')
	})
	j, until := o.against(i), len(o.list)
	if own >= 0 {
		if until = own; j > own {
			j = -1
		}
		ended := o.find(0, own, func(_ int, w safety.Word) bool { return w.What == 'D' && w.Half == me.Half }) >= 0
		if o.soon(i, own) && (o.list[own].What == 'O' || !ended) {
			return false
		}
	}
	return j < 0 || o.find(j+1, until, func(k int, w safety.Word) bool {
		return w.What == 'P' && w.Half == me.Half && (w.Decides || o.counts(k))
	}) >= 0
}

// word is what the last statement of the half-day before place n says: 0 for none, 'h' when the end of the list found her there by default, 'R' when her absence ended
// the case, which says nothing about her once it is withdrawn.
func (o oracle) word(n int, half settings.Part) byte {
	for i := n - 1; i >= 0 && o.list[i].Half == half; i-- {
		switch w := o.list[i]; {
		case w.What == 'D' && o.byDefault(i):
			return 'h'
		case w.What == 'D' || w.What == 'P' && !o.counts(i):
			continue
		case w.What == 'O' && o.open(i):
			continue
		case w.What == 'C' && w.Outcome == "FOUND":
			return 'P'
		case w.What == 'C' && w.Outcome == "REPORTED":
			return 'R'
		default:
			return w.What
		}
	}
	return 0
}

func (o oracle) byDefault(i int) bool {
	w := o.list[i]
	return w.What == 'D' && (w.Held == "HERE" || w.Held == "BEEN") && o.word(i, w.Half) == 0 && !o.open(i-1) && !o.doubt(w.Half)
}

// doubt: nobody knows of her at the beginning of the half-day.
func (o oracle) doubt(half settings.Part) bool {
	if half == settings.Morning {
		return o.k.Doubt
	}
	noon := o.find(0, len(o.list), func(_ int, w safety.Word) bool { return w.Half == settings.Afternoon })
	if noon < 0 {
		noon = len(o.list)
	}
	// The case of yesterday, or one that an absence ended, is no doubt any more once somebody has seen her since.
	last, seen := -1, -1
	for i := range noon {
		switch w := o.list[i]; {
		case w.What == 'P' && o.counts(i) || w.What == 'C' && w.Outcome == "FOUND":
			seen = i
		case w.What == 'C' && w.Outcome == "REPORTED":
			last = i
		}
	}
	old := last > seen || o.k.Doubt && seen < 0
	switch o.word(noon, settings.Morning) {
	case 'P', 'h':
		return false
	case 0:
		return old || o.k.Rest == "OPEN"
	}
	return old || o.k.Rest != ""
}

// open reports whether a case is open after the statement n.
func (o oracle) open(n int) bool {
	if n < 0 {
		return false
	}
	w := o.list[n]
	switch w.What {
	case 'E':
		return true
	case 'C':
		return false
	case 'P':
		return !o.counts(n) && o.open(n-1)
	case 'O':
		return o.open(n - 1)
	case 'M':
		return o.open(n-1) || o.find(0, n, func(_ int, x safety.Word) bool { return x.What == 'D' && x.Half == w.Half }) >= 0
	}
	if o.open(n - 1) {
		return true
	}
	last := o.word(n, w.Half)
	return w.Held == "OPEN" && last != 'P' && last != 'C' || w.Held == "HERE" && (last == 'M' || last == 'O' || last == 'R' || last == 0 && o.doubt(w.Half))
}

// seen reports whether somebody had seen her before the statement n: in the same half-day, or in the morning when she stays over noon.
func (o oracle) seen(n int) bool {
	return o.find(0, n, func(i int, w safety.Word) bool {
		return (w.Half == o.list[n].Half || o.k.Noon) && (w.What == 'P' && o.counts(i) || w.What == 'C' && w.Outcome == "FOUND" || o.byDefault(i))
	}) >= 0
}

// settled reports whether something after place n, before place end, says where she is or which of two holds.
func (o oracle) settled(n, end int) bool {
	return o.find(n, end, func(i int, w safety.Word) bool {
		return w.What == 'C' || w.Decides || i > n && w.What == 'P' && o.counts(i)
	}) >= 0
}

// differ are the last two who contradict each other at the end of a half-day, while nobody has decided.
func (o oracle) differ(half settings.Part, end int) (had, lacks string) {
	for i := end - 1; i >= 0; i-- {
		w := o.list[i]
		if w.What != 'P' || o.counts(i) {
			continue
		}
		j := o.against(i)
		if j < 0 || j >= end || o.find(i+1, len(o.list), func(_ int, x safety.Word) bool {
			return x.Half == w.Half && x.Who == w.Who && (x.What == 'M' || x.What == 'O')
		}) >= 0 {
			continue // she took it back herself
		}
		// One of the morning goes on in the afternoon only on a case that has been open since then.
		noon := o.find(0, end, func(_ int, x safety.Word) bool { return x.Half > w.Half })
		if w.Half < half && noon >= 0 && o.find(noon-1, end, func(k int, _ safety.Word) bool { return !o.open(k) }) >= 0 {
			continue
		}
		if w.Half < half && noon < 0 && !o.open(end-1) || o.settled(j, end) {
			continue
		}
		return w.Who, o.list[j].Who
	}
	return "", ""
}

// judge says what holds on the list of a half-day.
func (o oracle) judge(half settings.Part) (out safety.Verdict) {
	n := len(o.list) - 1
	out.Open = o.open(n)
	if i := o.find(0, len(o.list), func(i int, w safety.Word) bool { return w.What == 'P' && o.counts(i) }); i >= 0 && !out.Open {
		out.Found = o.list[i].At // somebody has seen her on the day
	}
	if out.Open {
		for n > 0 && o.open(n-1) {
			n--
		}
		w := o.list[n]
		out.Since, out.Source = w.At, map[bool]string{true: "GONE", false: "ROLL_CALL"}[o.seen(n)]
		if w.What == 'E' {
			out.Source = "EVACUATION"
		}
	}
	stop := len(o.list)
	if noon := o.find(0, stop, func(_ int, w safety.Word) bool { return w.Half > half }); noon >= 0 {
		stop = noon
	}
	// The case of the morning ends in the afternoon: the list of the morning says so when she was seen or found.
	open, back := o.open(stop-1), false
	if open {
		if i := o.find(stop, len(o.list), func(i int, _ safety.Word) bool { return !o.open(i) }); i >= 0 {
			open, back = false, o.list[i].What == 'P' || o.list[i].Outcome == "FOUND"
		}
	}
	last := o.word(stop, half)
	if (o.open(stop-1) || last == 'M') && !(stop < len(o.list) && o.settled(stop-1, len(o.list))) {
		out.Had, out.Lacks = o.differ(half, stop)
	}
	end := o.find(0, len(o.list), func(_ int, w safety.Word) bool { return w.What == 'D' && w.Half == half })
	switch {
	case open:
		out.State = isMissing
	case back || last == 'P' || last == 'h' || last == 0 && end < 0 && !o.k.Ticking && !o.doubt(half):
		out.State = isHere
	case (last == 'M' || last == 'E') && end < 0:
		out.State = isMissing
	default:
		out.State = isOpen
	}
	if end < 0 {
		return out
	}
	first := o.find(0, len(o.list), func(i int, w safety.Word) bool {
		return w.Half == half && (w.What == 'P' && o.counts(i) || o.byDefault(i))
	})
	switch {
	case o.word(end, half) == 'P': // also when the office found her
		out.Result = "PRESENT"
	case first >= 0 && o.list[first].At > o.list[end].At && o.list[first].What == 'P':
		out.Result = "LATE"
	case first >= 0:
		out.Result = "PRESENT"
	case o.list[end].Held == "HERE" || o.list[end].Held == "OPEN" || o.find(end+1, stop, func(i int, _ safety.Word) bool { return o.open(i) && !o.open(i-1) }) >= 0:
		out.Result = "UNREPORTED" // she was awaited at the end, or somebody has missed her since
	case o.list[end].Held == "EXCUSED":
		out.Result = "REPORTED"
	}
	return out
}

// A walk over many days: several people tick on several devices in both half-days, and what they say arrives in any order, before and after the ends of the lists, a
// closing by the office and decisions. After every arrival the code and the oracle say the same: what holds, the result, whether a case is open, from where and
// since when, and so who is alarmed how often. Only the last follows from the order of arrival (R7): the parents hear of a case that opens when the news arrives,
// the office at once of one who is gone, each once per case. No day is left out.
func TestVerdict_everyOrder(t *testing.T) {
	// The days are not split over goroutines: they would count the coverage of the same few lines, and under the race detector the counters then wait for each
	// other, so that on four of them it takes longer than on one.
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2)) // the same walk on every run
	at := func(minute int) string {
		return string([]byte{'0' + byte(minute/600), '0' + byte(minute/60%10), ':', '0' + byte(minute%60/10), '0' + byte(minute%10)})
	}
	written := func(list []safety.Word) string { // only a failure prints it
		var text []string
		for _, w := range list {
			text = append(text, fmt.Sprintf("%s %c %s half %d comes %s decides %t %s%s", w.At, w.What, w.Who, w.Half, w.Comes, w.Decides, w.Held, w.Outcome))
		}
		return strings.Join(text, "\n")
	}
	steps, reopened, differed, late, silent := 0, 0, 0, 0, 0
	for range 30000 {
		k := safety.Known{Ticking: r.IntN(2) == 0, Noon: r.IntN(2) == 0, Doubt: r.IntN(8) == 0}
		held := map[bool]string{true: "OPEN", false: "HERE"}[k.Ticking]
		if k.Rest = held; r.IntN(8) == 0 {
			k.Rest = ""
		}
		var all []safety.Word
		for _, half := range []settings.Part{settings.Morning, settings.Afternoon} {
			begins := map[settings.Part]int{settings.Morning: 8 * 60, settings.Afternoon: 13*60 + 30}[half]
			minutes := r.Perm(60)[:r.IntN(6)+3]
			used := 0
			next := func() string { used++; return at(begins + minutes[used-1]) }
			if r.IntN(5) > 0 {
				d := next()
				all = append(all, safety.Word{What: 'D', Half: half, At: d, Comes: d, Held: []string{held, held, held, held, "EXCUSED", "BEEN"}[r.IntN(6)]})
			}
			if r.IntN(3) == 0 {
				c := next()
				all = append(all, safety.Word{What: 'C', Half: half, At: c, Comes: c, Outcome: []string{"FOUND", "EXCUSED", "WITH_PARENT", "REPORTED"}[r.IntN(4)]})
			}
			if used < len(minutes) && r.IntN(3) == 0 {
				e := next()
				all = append(all, safety.Word{What: 'E', Half: half, At: e, Comes: e})
			}
			for used < len(minutes) {
				w := safety.Word{What: "PPMMO"[r.IntN(5)], Half: half, At: next(), Who: []string{"Daniel", "Petra", "Karin"}[r.IntN(3)]}
				w.Decides = w.What != 'O' && r.IntN(6) == 0
				if w.Comes = w.At; r.IntN(2) == 0 {
					w.Comes = max(w.At, at(begins+r.IntN(400)))
				}
				all = append(all, w)
			}
		}
		slices.SortStableFunc(all, func(a, b safety.Word) int { return strings.Compare(a.Comes+a.At, b.Comes+b.At) })

		// got and want are who was told: P the parents of a child who did not arrive, O the office at once.
		play := func(judge func([]safety.Word) safety.Verdict, told *string, open *string, known []safety.Word, w safety.Word) ([]safety.Word, safety.Verdict) {
			if w.What == 'C' && *open == "" {
				return known, judge(known) // nobody can close what is not open
			}
			if known = append(known, w); w.What == 'C' {
				*open = ""
			}
			v := judge(known)
			switch {
			case v.Open && *open == "":
				*told += map[string]string{"ROLL_CALL": " parents", "GONE": " parents office"}[v.Source]
			case v.Open && *open == "ROLL_CALL" && v.Source == "GONE":
				*told += " office"
			}
			*open = v.Source
			return known, v
		}
		var gotTold, wantTold, gotOpen, wantOpen string
		var known, other []safety.Word
		var cases []safety.Case // that are open: at most one of the check-in, and one of every alarm
		for i, w := range all {
			var got, want safety.Verdict
			var day safety.Heard
			var o oracle
			known, got = play(func(l []safety.Word) safety.Verdict { day = safety.Hear(k, l); return day.Judge(settings.Afternoon) }, &gotTold, &gotOpen, known, w)
			other, want = play(func(l []safety.Word) safety.Verdict { o = newOracle(k, l); return o.judge(settings.Afternoon) }, &wantTold, &wantOpen, other, w)
			steps++
			// Both have heard the same: they agreed after the statement before, so also on whether there was a case to close.
			am, wantAM := day.Judge(settings.Morning), o.judge(settings.Morning)
			if am.State != wantAM.State || am.Result != wantAM.Result || am.Had != wantAM.Had || am.Lacks != wantAM.Lacks || got.Had != want.Had || got.Lacks != want.Lacks {
				t.Fatalf("%+v\n%s\nmorning   %+v\nthe oracle %+v\nafternoon %+v\nthe oracle %+v", k, written(all[:i+1]), am, wantAM, got, want)
			}
			if got.State != want.State || got.Result != want.Result || got.Open != want.Open || got.Source != want.Source || got.Since != want.Since || gotTold != wantTold {
				t.Fatalf("%+v\n%s\n%+v, told%s\nthe oracle: %+v, told%s", k, written(all[:i+1]), got, gotTold, want, wantTold)
			}
			switch {
			case w.What == 'E':
				cases = append(cases, safety.Case{Alarm: true, Since: w.At})
			case w.What == 'C':
				if gotOpen == "" {
					cases = nil
				}
			default:
				left, ended, stays := day.Over(cases)
				for _, c := range ended {
					// An alarm ends only by a sighting after it.
					if i := o.find(0, len(o.list), func(_ int, x safety.Word) bool { return x.What == 'E' && x.At == c.Since }); c.Alarm && !o.settled(i, len(o.list)) {
						t.Fatalf("%s\nthe alarm of %s ends, and nobody has seen her since", written(all[:i+1]), c.Since)
					}
				}
				switch {
				case len(ended) > 0 && !stays && want.Open:
					t.Fatalf("%s\nshe is missing, and everybody reads that she is found", written(all[:i+1]))
				case !want.Open && want.Found != "" && len(left) > 0:
					t.Fatalf("%s\nshe is there, and %v stay open", written(all[:i+1]), left)
				case len(ended) > 0 && stays:
					silent++
				}
				if cases = left; want.Open && len(cases) == 0 {
					cases = append(cases, safety.Case{Since: want.Since})
				}
			}
			if got.Had != "" {
				differed++
				// Whoever is excused, or away for an hour, when the list ends is made missing by no mark from before it (R2).
				awaited := !slices.ContainsFunc(known, func(w safety.Word) bool { return w.What == 'D' && (w.Held == "EXCUSED" || w.Held == "BEEN") })
				if awaited && got.State != isMissing {
					t.Fatalf("%s\ntwo contradict each other, and she is not missing: %+v", written(all[:i+1]), got)
				}
			}
			if got.Result == "LATE" && got.Open {
				late++
			}
		}
		if strings.Count(gotTold, "parents") > 1 {
			reopened++
		}
	}
	if steps < 200000 || reopened < 100 || differed < 1000 || late < 100 || silent < 100 {
		t.Errorf("%d steps, %d days with more than one case, %d with a contradiction, %d late and gone, %d with a case that ends silently", steps, reopened, differed, late, silent)
	}
}

// Two hundred ticks that contradict each other in turn are judged at once: nothing goes round in a circle.
func TestVerdict_manyTicks(t *testing.T) {
	var list []safety.Word
	for i := range 200 {
		list = append(list, safety.Word{What: "PM"[i%2], Half: settings.Morning, At: fmt.Sprintf("08:%02d", i*14/200), Who: fmt.Sprint(i % 4)})
	}
	start := make(chan safety.Verdict, 1)
	go func() { start <- safety.Judge(safety.Known{Ticking: true}, list, settings.Morning) }()
	select {
	case got := <-start:
		if got.State != isMissing || got.Had == "" {
			t.Errorf("%+v", got)
		}
	case <-t.Context().Done():
		t.Error("it does not end")
	}
}
