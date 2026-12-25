package onsite

import (
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// A day of the two sites L and S: morning 07:30–11:45, midday to 13:30, afternoon to 16:00, half an hour around each border.
func testDay(people ...Somebody) Day {
	return Day{School: true, Times: settings.SchoolDay{Parts: settings.Parts{Noon: "12:00", From: "11:45", Until: "13:30"}, Begins: "07:30", Ends: "16:00", Overlap: 30}, People: people}
}

func child(name, site string, stays ...Stay) Somebody {
	return Somebody{Kind: Child, ID: name, First: name, Last: "Muster", SiteID: site, LevelID: "P", Stays: stays}
}

func here(site, from, until string) Stay { return Stay{from, until, Here, site, "P"} }

func told(list []Entry) string {
	var out []string
	for _, e := range list {
		s := e.ID
		switch e.Why {
		case Partly:
			s += "[" + e.From + "-" + e.Until + "]"
		case OtherSite:
			s += "[" + e.SiteID + " " + e.From + "-" + e.Until + "]"
		case OnTrip:
			s += "[trip " + e.Until + "]"
		case Later:
			s += "[at " + e.Until + "]"
		case Between:
			s += "[not " + e.From + "-" + e.Until + "]"
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (v View) told() string {
	return told(v.Here) + " | " + told(v.Away) + " | " + told(v.JustLeft) + " " + v.LeftUntil + " | " + told(v.Coming) + " " + v.ComingFrom
}

func TestView(t *testing.T) {
	all := []Stay{here("L", "07:30", "11:45"), here("L", "11:45", "13:30"), here("L", "13:30", "16:00")}
	d := testDay(
		Somebody{Kind: Grownup, ID: "Petra", First: "Petra", Last: "Lang", SiteID: "L", LevelID: "O", Login: true, Stays: []Stay{{"07:30", "11:45", Here, "L", "O"}, {"13:30", "16:00", Here, "S", ""}}},
		child("Ganz", "L", all...),
		child("Vor", "L", all[0]),
		child("Nach", "L", all[2]),
		child("Beide", "L", all[0], all[1]),
		// The dentist from nine to ten; ill in the morning; home at half past two; late.
		child("Zahn", "L", here("L", "07:30", "09:00"), Stay{From: "09:00", Until: "10:00", State: Gone}, here("L", "10:00", "11:45"), all[1], all[2]),
		child("Krank", "L", Stay{From: "07:30", Until: "11:45", State: Gone}, all[1], all[2]),
		// The dentist over the border of the midday, and one that ends with it.
		child("Lang", "L", all[0], here("L", "11:45", "13:00"), Stay{From: "13:00", Until: "14:30", State: Gone}, here("L", "14:30", "16:00")),
		child("Kurz", "L", all[0], here("L", "11:45", "12:30"), Stay{From: "12:30", Until: "13:30", State: Gone}, all[2]),
		child("Weg", "L", all[0], all[1], here("L", "13:30", "14:30"), Stay{From: "14:30", Until: "16:00", State: Gone}),
		// A module at the other site from half past one to three.
		child("Leo", "S", here("S", "07:30", "11:45"), here("S", "11:45", "13:30"), here("L", "13:30", "15:00"), here("S", "15:00", "16:00")),
		// A module at the other site in the middle of the morning.
		child("Mia", "S", here("S", "07:30", "10:00"), here("L", "10:00", "11:00"), here("S", "11:00", "11:45")),
		child("Reise", "L", Stay{From: "07:30", Until: "16:00", State: Trip}),
	)
	for _, c := range []struct {
		site, at, want string
		phase          Phase
		next           string
	}{
		{"L", "06:00", " |  |   |  ", Before, "07:00"},
		{"L", "07:10", " |  |   | Beide Ganz Kurz Lang Petra Vor Weg Zahn 07:30", Before, "07:30"},
		{"L", "09:30", "Beide Ganz Kurz Lang Petra Vor Weg | Reise[trip ] Zahn[at 10:00] |   |  ", During, "10:00"},
		{"L", "08:30", "Beide Ganz Kurz Lang Petra Vor Weg Zahn[-09:00] | Reise[trip ] |   |  ", During, "09:00"},
		{"L", "12:05", "Beide Ganz Krank Kurz[-12:30] Lang[-13:00] Weg Zahn | Reise[trip ] | Petra Vor 12:15 |  ", During, "12:15"},
		{"L", "13:20", "Beide Ganz Krank Weg Zahn | Kurz[at 13:30] Lang[at 14:30] Reise[trip ] |   | Leo Nach 13:30", During, "13:30"},
		{"L", "14:00", "Ganz Krank Kurz Leo[-15:00] Nach Weg[-14:30] Zahn | Lang[at 14:30] Reise[trip ] |   |  ", During, "14:30"},
		{"S", "14:00", "Petra | Leo[L 13:30-15:00] |   |  ", During, "14:30"},
		{"S", "15:05", "Leo Petra |  |   |  ", During, "15:30"},
		{"L", "13:10", "Beide Ganz Krank Weg Zahn | Kurz[at 13:30] Lang[at 14:30] Reise[trip ] |   | Leo Nach 13:30", During, "13:30"},
		{"L", "13:35", "Ganz Krank Kurz Leo[-15:00] Nach Weg[-14:30] Zahn | Lang[at 14:30] Reise[trip ] | Beide 14:00 |  ", During, "14:00"},
		{"L", "17:10", " |  | Ganz Krank Kurz Lang Nach Zahn  |  ", After, ""},
	} {
		v := d.At(c.site, c.at)
		if got := v.told(); got != c.want || v.Phase != c.phase || v.Next != c.next {
			t.Errorf("%s at %s: %q phase %d next %s,\nwant %q phase %d next %s", c.site, c.at, got, v.Phase, v.Next, c.want, c.phase, c.next)
		}
	}
	for _, c := range []struct {
		site string
		part settings.Part
		want string
	}{
		{"L", settings.Morning, "Beide Ganz Kurz Lang Petra Vor Weg Zahn[not 09:00-10:00] | Mia[10:00-11:00] Reise[trip ] |   |  "},
		{"L", settings.Midday, "Beide Ganz Krank Kurz[-12:30] Lang[-13:00] Weg Zahn | Reise[trip ] |   |  "},
		{"L", settings.Afternoon, "Ganz Krank Kurz Lang[14:30-] Leo[-15:00] Nach Weg[-14:30] Zahn | Reise[trip ] |   |  "},
		{"S", settings.Morning, "Leo Mia[L 10:00-11:00] |  |   |  "},
		{"S", settings.Afternoon, "Petra | Leo[L 13:30-15:00] |   |  "},
	} {
		if got := d.In(c.site, c.part).told(); got != c.want {
			t.Errorf("%s in part %d: %q,\nwant %q", c.site, c.part, got, c.want)
		}
	}
}

// Without an *Übergang* nobody stands apart inside the day; in a school without a midday the morning meets the afternoon at noon.
func TestView_borders(t *testing.T) {
	d := testDay(child("Vor", "", here("", "07:30", "12:00")), child("Nach", "", here("", "12:00", "16:00")))
	d.Times.Parts = settings.Parts{Noon: "12:00"}
	if got := d.At("", "12:10").told(); got != "Nach |  | Vor 12:30 |  " {
		t.Errorf("after noon: %q", got)
	}
	d.Times.Overlap = 0
	for at, want := range map[string]string{"12:00": "Nach |  |   |  ", "11:59": "Vor |  |   |  ", "07:29": " |  |   |  ", "16:00": " |  | Nach  |  "} {
		if got := d.At("", at).told(); got != want {
			t.Errorf("without a time around the borders at %s: %q, want %q", at, got, want)
		}
	}
}

func TestView_names(t *testing.T) {
	who := func(id, first, last string) Entry { return Entry{Somebody: Somebody{ID: id, First: first, Last: last}} }
	v := View{Here: []Entry{who("1", "Lena", "Meier"), who("2", "Lena", "Müller"), who("3", "Lara", "Wenger"), who("4", "Élodie", "Roth")},
		Away: []Entry{who("5", "lara", "Weber")}, JustLeft: []Entry{who("6", "Mia", "")}, Coming: []Entry{who("4", "Élodie", "Roth")}}
	want := map[string]string{"1": "Lena Meier", "2": "Lena Müller", "3": "Lara Wenger", "4": "Élodie R.", "5": "lara Weber", "6": "Mia"}
	got := v.Names()
	for id, name := range want {
		if got[id] != name {
			t.Errorf("%s reads %q, want %q", id, got[id], name)
		}
	}
}

func TestPlaced(t *testing.T) {
	s := Stay{"13:30", "16:00", Here, "S", "P"}
	for _, c := range []struct {
		in   []Elsewhere
		want string
	}{
		{nil, "S 13:30-16:00"},
		{[]Elsewhere{{SiteID: "S", From: "13:30", Until: "15:00"}}, "S 13:30-16:00"},
		{[]Elsewhere{{SiteID: "L", From: "08:00", Until: "09:00"}}, "S 13:30-16:00"},
		{[]Elsewhere{{SiteID: "L", From: "13:00", Until: "15:00"}}, "L 13:30-15:00 S 15:00-16:00"},
		{[]Elsewhere{{SiteID: "L", From: "14:00", Until: "15:00"}, {SiteID: "M", From: "14:30", Until: "15:30"}}, "S 13:30-14:00 L 14:00-15:00 M 15:00-15:30 S 15:30-16:00"},
	} {
		var out []string
		for _, x := range placed(s, c.in) {
			out = append(out, x.SiteID+" "+x.From+"-"+x.Until)
		}
		if got := strings.Join(out, " "); got != c.want {
			t.Errorf("%v: %s, want %s", c.in, got, c.want)
		}
	}
}
