package seed

import (
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
)

// FixtureStart is the instant every fixture begins at: Monday, 11 January 2027, 08:00 in Zurich,
// the first lesson of an ordinary school week (winter time, the Christmas holidays are over). The
// fixture template is built at this instant (internal/testfx), and the test build's clock starts
// there unless a test sets another one, so no fixture and no test depends on the day it runs. The
// roster's school year and birth dates follow from it.
func FixtureStart() time.Time {
	return time.Date(2027, time.January, 11, 8, 0, 0, 0, clock.Zurich)
}

type exportedStudent struct {
	// Persona is the persona whose account the student has ("" for the others).
	Persona      string `json:"persona,omitempty"`
	FirstName    string `json:"firstName"`
	LastName     string `json:"lastName"`
	Name         string `json:"name"`
	Grade        int    `json:"grade"`
	Class        string `json:"class"`
	ClassTeacher string `json:"classTeacher"`
	Coach        string `json:"coach"`
	Email        string `json:"email"`
	ExternalID   string `json:"externalId"`
	BirthDate    string `json:"birthDate"`
	Status       string `json:"status"`
}

type exportedGuardian struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	// Children are the names joined by ", " (a JSON list of short strings would be reformatted by Prettier).
	Children string `json:"children"`
	Status   string `json:"status"`
	Imported bool   `json:"imported"`
}

type exportedStaff struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Imported bool   `json:"imported"`
}

type exportedClass struct {
	Name         string `json:"name"`
	ClassTeacher string `json:"classTeacher"`
}

// A person the journeys add by hand (UJ-17.S1, S7, S9): not in the database, named here so no test
// spells a name.
type exportedAddition struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Name      string `json:"name"`
	Email     string `json:"email,omitempty"`
	Grade     int    `json:"grade,omitempty"`
	Class     string `json:"class,omitempty"`
}

type exportedRoster struct {
	SchoolYear string             `json:"schoolYear"`
	Classes    []exportedClass    `json:"classes"`
	Students   []exportedStudent  `json:"students"`
	Guardians  []exportedGuardian `json:"guardians"`
	Staff      []exportedStaff    `json:"staff"`
	// Accounts invited and not signed in yet; people with a login to come and no invitation.
	InvitationsOpen int                         `json:"invitationsOpen"`
	NotInvited      int                         `json:"notInvited"`
	Additions       map[string]exportedAddition `json:"additions"`
	// Cast names the roster students a journey acts on by their external IDs (UJ-17.S8, S10, S49).
	Cast map[string]string `json:"cast"`
	// Sync is the second export of the roster files (UJ-17.S11–S13, E2–E4).
	Sync exportedSync `json:"sync"`
	// Waves are the two sent invitation waves, newest first (slice 1A.7, UJ-17.S14–S16).
	Waves []exportedWave `json:"waves"`
}

// exportedWave is a sent wave as the invitations page shows it.
type exportedWave struct {
	Number int `json:"number"`
	// SentAt as the page shows it: "15.09.2026, 10:30".
	SentAt        string `json:"sentAt"`
	Sent          int    `json:"sent"`
	Accepted      int    `json:"accepted"`
	Open          int    `json:"open"`
	Undeliverable int    `json:"undeliverable"`
}

// Cast names the roster students the journeys act on: Elin Bucher (her guardians, UJ-17.S8, S49),
// Robin Portmann (his account is locked, UJ-17.S10), and Lara Wenger and Tim Aebi (moved to another
// coach, UJ-17.S18).
var Cast = map[string]string{"elin": "S-1032", "robin": "S-1053", "lara": "S-1034", "tim": "S-1036"}

// Additions are the people the journeys add by hand. Lina Graf with Anna and Daniel Graf is the family
// of UP-14 (PROFILES §1), added by the office in UJ-11.E13: Daniel's link is info-only.
var Additions = map[string]exportedAddition{
	"lina":   {FirstName: "Lina", LastName: "Graf", Name: "Lina Graf", Grade: 2, Class: "Basisstufe"},
	"anna":   {FirstName: "Anna", LastName: "Graf", Name: "Anna Graf", Email: "anna.graf@example.ch"},
	"daniel": {FirstName: "Daniel", LastName: "Graf", Name: "Daniel Graf", Email: "daniel.graf@example.ch"},
	"milan":  {FirstName: "Milan", LastName: "Kovac", Name: "Milan Kovac", Grade: 11, Class: "OS 8/9"},
	"jana":   {FirstName: "Jana", LastName: "Kovac", Name: "Jana Kovac", Email: "jana.kovac@example.ch"},
	"nadia":  {FirstName: "Nadia", LastName: "Röthlisberger", Name: "Nadia Röthlisberger", Email: "nadia.roethlisberger@example.ch"},
}

func exportRoster() exportedRoster {
	from, _, year := SchoolYear(FixtureStart())
	names := map[string]string{}
	for _, t := range Teachers {
		names[t.LastName] = t.FirstName + " " + t.LastName
	}
	out := exportedRoster{SchoolYear: year, Additions: Additions, Cast: Cast, Sync: exportSync()}
	classTeacher := map[string]string{}
	for _, c := range Classes {
		classTeacher[c.Name] = names[c.ClassTeacher]
		out.Classes = append(out.Classes, exportedClass{Name: c.Name, ClassTeacher: names[c.ClassTeacher]})
	}
	status := func(s auth.Status) string { return string(s) }
	guardians := map[string]int{}
	for i, p := range Pupils {
		st := ""
		switch {
		case p.Persona != "":
			person, _ := ByPersona(p.Persona)
			st = status(person.Status)
		case p.Status != "":
			st = status(p.Status)
		default:
			st = "NO_LOGIN"
		}
		email := p.Email()
		out.Students = append(out.Students, exportedStudent{
			Persona: p.Persona, FirstName: p.FirstName, LastName: p.LastName, Name: p.FirstName + " " + p.LastName, Grade: p.Grade, Class: p.Class,
			ClassTeacher: classTeacher[p.Class], Coach: names[p.Coach], Email: email, ExternalID: p.ExternalID,
			BirthDate: p.BirthDate(from, i).Format(time.DateOnly), Status: st,
		})
		if st == string(auth.StatusInvited) {
			out.InvitationsOpen++
		}
		for _, g := range p.Parents {
			first, last := g.name(p)
			gs, address := status(g.Status), g.Address(p)
			if g.Bounced {
				gs = "UNDELIVERABLE"
			}
			if g.Persona != "" {
				person, _ := ByPersona(g.Persona)
				first, last, gs, address = person.FirstName, person.LastName, status(person.Status), person.Email
			}
			if at, ok := guardians[address]; ok {
				out.Guardians[at].Children += ", " + p.FirstName + " " + p.LastName
				continue
			}
			guardians[address] = len(out.Guardians)
			out.Guardians = append(out.Guardians, exportedGuardian{
				Name: first + " " + last, Email: address, Children: p.FirstName + " " + p.LastName, Status: gs, Imported: !g.Manual,
			})
			switch gs {
			case string(auth.StatusInvited), "UNDELIVERABLE":
				out.InvitationsOpen++
			case string(auth.StatusNotInvited):
				out.NotInvited++
			}
		}
	}
	imported := map[string]bool{}
	for _, t := range Teachers {
		imported[t.FirstName+" "+t.LastName] = true
		if t.Persona == "" {
			out.Staff = append(out.Staff, exportedStaff{Name: t.FirstName + " " + t.LastName, Email: address(t.FirstName, t.LastName), Imported: true})
		}
	}
	for _, p := range People() {
		if p.Roles.Staff() {
			out.Staff = append(out.Staff, exportedStaff{Name: p.Name(), Email: p.Email, Imported: imported[p.Name()]})
		}
	}
	out.Waves = exportWaves(out)
	return out
}

// exportWaves counts the seed's waves (writeWaves): wave 1 holds every student and guardian with an
// account and the six teachers, wave 2 the secretary.
func exportWaves(r exportedRoster) []exportedWave {
	from, _, _ := SchoolYear(FixtureStart())
	at := func(days, hour, minute int) string {
		return waveAt(from, days, hour, minute, FixtureStart()).In(clock.Zurich).Format("02.01.2006, 15:04")
	}
	first := exportedWave{Number: 1, SentAt: at(29, 10, 30), Sent: len(Teachers), Accepted: len(Teachers)}
	count := func(status string) {
		switch status {
		case string(auth.StatusActive):
			first.Accepted++
		case string(auth.StatusInvited):
			first.Open++
		case "UNDELIVERABLE":
			first.Undeliverable++
		default:
			return
		}
		first.Sent++
	}
	for _, st := range r.Students {
		count(st.Status)
	}
	for _, g := range r.Guardians {
		count(g.Status)
	}
	second := exportedWave{Number: 2, SentAt: at(45, 9, 5), Sent: 1, Accepted: 1}
	return []exportedWave{second, first}
}
