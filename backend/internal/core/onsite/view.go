package onsite

import (
	"slices"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Phase is where an instant lies in the school day.
type Phase int

// The phases.
const (
	Before Phase = iota + 1
	During
	After
)

// Why says what stands beside a name.
type Why int

// What stands beside a name.
const (
	// Plain: nothing.
	Plain Why = iota
	// Partly: she is here only from From to Until; one of them is "" for the border of the part.
	Partly
	// OtherSite: she is at the site SiteID from From to Until; on a list of a part also of somebody who is here before and after it.
	OtherSite
	// OnTrip: she is away with the school; Until is when she is back, "" when that is not today.
	OnTrip
	// Later: she comes (back) at Until.
	Later
	// Between: she is here, but not from From to Until.
	Between
	// MissedMorning and MissedMidday: she is here, and was reported absent for that part of the day.
	MissedMorning
	MissedMidday
)

// Entry is a person of a list with what stands beside her name.
type Entry struct {
	Somebody
	// Level is the level she stands with on this list.
	Level       string
	Why         Why
	SiteID      string
	From, Until string
}

// View is who is at a site at an instant or in a part of a day.
type View struct {
	Phase Phase
	// Part is the part of the day it is about; 0 before and after the school day.
	Part settings.Part
	// Here are the people who are expected: the only ones that are counted.
	Here []Entry
	// Away belong to the site and are somewhere else for a time (Unterwegs): at the instant, or, on a list of a part of the day, for most of it; there
	// also a child of another site who is here for a while.
	Away []Entry
	// JustLeft are the people of the part that has just ended, until LeftUntil ("" to the end of the day); Coming those of the part that begins at
	// ComingFrom.
	JustLeft, Coming      []Entry
	LeftUntil, ComingFrom string
	// Next is when the answer changes by itself, "HH:MM"; "" for no more today.
	Next string
}

// shifted moves "HH:MM" by minutes, inside the day.
func shifted(clock string, minutes int) string {
	t, err := time.Parse("15:04", clock)
	if err != nil {
		return clock
	}
	m := min(max(t.Hour()*60+t.Minute()+minutes, 0), 24*60-1)
	return time.Date(0, 1, 1, 0, m, 0, 0, time.UTC).Format("15:04")
}

// at is the stay that holds the instant.
func (s Somebody) at(clock string) (Stay, bool) {
	i := slices.IndexFunc(s.Stays, func(x Stay) bool { return x.From <= clock && clock < x.Until })
	if i < 0 {
		return Stay{}, false
	}
	return s.Stays[i], true
}

// through is until when she is at the site of the stay without a break, from since when.
func (s Somebody) through(at Stay) (from, until string) {
	from, until = at.From, at.Until
	for moved := true; moved; {
		moved = false
		for _, x := range s.Stays {
			if x.State != at.State || x.SiteID != at.SiteID {
				continue
			}
			if x.From == until {
				until, moved = x.Until, true
			}
			if x.Until == from {
				from, moved = x.From, true
			}
		}
	}
	return from, until
}

// borders are the instants at which a part of the day begins or ends, in order.
func (d Day) borders() []string {
	p := d.Times
	if !p.HasMidday() {
		return []string{p.Begins, p.Noon, p.Ends}
	}
	return []string{p.Begins, p.From, p.Until, p.Ends}
}

// At is who is at the site at the instant "HH:MM" of the day.
func (d Day) At(siteID, clock string) View {
	v := View{Phase: During}
	switch p := d.Times; {
	case clock < p.Begins:
		v.Phase = Before
	case clock >= p.Ends:
		v.Phase = After
	default:
		v.Part = p.At(clock)
	}
	borders := d.borders()
	var left, coming string
	for _, b := range borders {
		if b <= clock && (clock < shifted(b, d.Times.Overlap) || v.Phase == After) {
			left = b
		}
		if b > clock && coming == "" && clock >= shifted(b, -d.Times.Overlap) && b != d.Times.Ends {
			coming = b
		}
	}
	if left != "" && v.Phase != After {
		v.LeftUntil = shifted(left, d.Times.Overlap)
	}
	v.ComingFrom = coming
	_, end := d.Times.Window(v.Part)
	for _, s := range d.People {
		now, there := s.at(clock)
		if there && now.State == Here && now.SiteID == siteID {
			e := Entry{Somebody: s, Level: now.LevelID}
			if _, until := s.through(now); until < end {
				e.Why, e.Until = Partly, until
			} else {
				e.Why = s.missed(d.Times, clock)
			}
			v.Here = append(v.Here, e)
			continue
		}
		if s.SiteID == siteID && there && s.Kind == Child {
			if e, ok := s.somewhere(now, borders); ok {
				v.Away = append(v.Away, e)
				continue
			}
		}
		i := slices.IndexFunc(s.Stays, func(x Stay) bool { return x.State == Here && x.SiteID == siteID && x.Until == left })
		if left != "" && i >= 0 {
			v.JustLeft = append(v.JustLeft, Entry{Somebody: s, Level: s.Stays[i].LevelID})
			continue
		}
		i = slices.IndexFunc(s.Stays, func(x Stay) bool { return x.State == Here && x.SiteID == siteID && x.From == coming })
		if coming != "" && i >= 0 {
			v.Coming = append(v.Coming, Entry{Somebody: s, Level: s.Stays[i].LevelID})
		}
	}
	// The next instant at which any of this can read otherwise.
	soon := func(at string) {
		if at > clock && (v.Next == "" || at < v.Next) {
			v.Next = at
		}
	}
	for _, b := range borders {
		soon(b)
		soon(shifted(b, d.Times.Overlap))
		soon(shifted(b, -d.Times.Overlap))
	}
	for _, s := range d.People {
		for _, x := range s.Stays {
			soon(x.From)
			soon(x.Until)
		}
	}
	return v
}

// missed is the part of the day before the instant for which a child who is here now was reported absent; Plain for none.
func (s Somebody) missed(p settings.SchoolDay, clock string) Why {
	for _, x := range []struct {
		part settings.Part
		why  Why
	}{{settings.Morning, MissedMorning}, {settings.Midday, MissedMidday}} {
		from, until := p.Window(x.part)
		if from < until && until <= clock && slices.ContainsFunc(s.Stays, func(y Stay) bool { return y.State == Gone && y.From <= from && y.Until >= until }) {
			return x.why
		}
	}
	return Plain
}

// somewhere is where a child of the site is now, when that is worth a line: at another site, on a trip, or away for a time and back on the day, also
// over a border of it. An absence of whole parts, from border to border, is none: nobody waits for her now.
func (s Somebody) somewhere(now Stay, borders []string) (Entry, bool) {
	e := Entry{Somebody: s, Level: s.LevelID}
	from, until := s.through(now)
	back := slices.IndexFunc(s.Stays, func(x Stay) bool { return x.State == Here && x.From == until })
	switch now.State {
	case Here:
		e.Why, e.SiteID, e.From, e.Until = OtherSite, now.SiteID, from, until
	case Trip:
		e.Why = OnTrip
		if back >= 0 {
			e.Until = until
		}
	default:
		if back < 0 || slices.Contains(borders, from) && slices.Contains(borders, until) {
			return e, false
		}
		e.Why, e.Until = Later, until
	}
	return e, true
}

// In is who is at the site in a part of the day. Somebody who is at two sites in it stands where she is longer, and at the other one, when it is
// hers or she is a child, under Away; so nobody is counted twice. Whoever is somewhere else in the middle of it has that beside her name.
func (d Day) In(siteID string, part settings.Part) View {
	v := View{Phase: During, Part: part}
	begin, end := d.Times.Window(part)
	for _, s := range d.People {
		minutes, first, last := map[string]int{}, map[string]string{}, map[string]string{}
		main, trip := "", false
		var level string
		for _, x := range s.Stays {
			from, until := max(x.From, begin), min(x.Until, end)
			if from >= until || x.State == Gone {
				continue
			}
			if x.State == Trip {
				trip = true
				continue
			}
			minutes[x.SiteID] += between(from, until)
			if first[x.SiteID] == "" {
				first[x.SiteID] = from
			}
			last[x.SiteID] = until
			if len(minutes) == 1 || minutes[x.SiteID] > minutes[main] {
				main = x.SiteID
			}
			if x.SiteID == siteID {
				level = x.LevelID
			}
		}
		e := Entry{Somebody: s, Level: s.LevelID}
		switch {
		case len(minutes) > 0 && main == siteID:
			e.Level = level
			if first[main] > begin {
				e.Why, e.From = Partly, first[main]
			}
			if last[main] < end {
				e.Why, e.Until = Partly, last[main]
			}
			if e.Why == Plain {
				s.gap(&e, main, begin, end)
			}
			v.Here = append(v.Here, e)
		case s.Kind != Child:
		case s.SiteID != siteID && minutes[siteID] > 0:
			e.Why, e.Level, e.From, e.Until = Partly, level, first[siteID], last[siteID]
			v.Away = append(v.Away, e)
		case s.SiteID != siteID:
		case len(minutes) > 0:
			e.Why, e.SiteID, e.From, e.Until = OtherSite, main, first[main], last[main]
			v.Away = append(v.Away, e)
		case trip:
			e.Why = OnTrip
			v.Away = append(v.Away, e)
		}
	}
	return v
}

// gap says where somebody who is at the site before and after it is in the middle of a part.
func (s Somebody) gap(e *Entry, siteID, begin, end string) {
	for _, x := range s.Stays {
		if x.State == Here && x.SiteID == siteID || x.Until <= begin || x.From >= end {
			continue
		}
		e.From, e.Until = s.through(x)
		switch x.State {
		case Here:
			e.Why, e.SiteID = OtherSite, x.SiteID
		case Trip:
			e.Why = OnTrip
		default:
			e.Why = Between
		}
		return
	}
}

func between(from, until string) int {
	a, err1 := time.Parse("15:04", from)
	b, err2 := time.Parse("15:04", until)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(b.Sub(a).Minutes())
}

// Names are the names of the people of a list, by ID: the first name with the initial of the last name, and only where two of them would read alike
// both with the whole last name (REQ-CUST-SAFE-013).
func (v View) Names() map[string]string {
	short := func(e Entry) string {
		for _, r := range e.Last {
			return e.First + " " + string(r) + "."
		}
		return e.First
	}
	all := slices.Concat(v.Here, v.Away, v.JustLeft, v.Coming)
	reads := map[string]map[string]bool{}
	for _, e := range all {
		k := strings.ToLower(short(e))
		if reads[k] == nil {
			reads[k] = map[string]bool{}
		}
		reads[k][e.ID] = true
	}
	out := make(map[string]string, len(all))
	for _, e := range all {
		if out[e.ID] = short(e); len(reads[strings.ToLower(short(e))]) > 1 {
			out[e.ID] = strings.TrimSpace(e.First + " " + e.Last)
		}
	}
	return out
}
