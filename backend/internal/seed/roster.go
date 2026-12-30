package seed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The roster of seed v2 (slice 1A.1): the cast of design/AUTHORING.md §6, as the day-1 import and the
// invitations left it (UJ-17 preconditions). 55 students in 5 classes, 85 guardians, the six
// teachers; with the personas of the other roles 13 staff. Synthetic only: invented names, addresses
// under example.ch.

// Teacher is a teacher of the roster.
type Teacher struct {
	Persona    string // "" for a teacher without a persona
	FirstName  string
	LastName   string
	ExternalID string
}

// Teachers are the six teachers, all imported and active.
var Teachers = []Teacher{
	{FirstName: "Miriam", LastName: "Hofer", ExternalID: "P-101"},
	{FirstName: "Ruth", LastName: "Ammann", ExternalID: "P-102"},
	{FirstName: "Simon", LastName: "Hunziker", ExternalID: "P-103"},
	{Persona: "UP-04", FirstName: "Lukas", LastName: "Meier", ExternalID: "P-104"},
	{FirstName: "Petra", LastName: "Lang", ExternalID: "P-105"},
	{FirstName: "Daniel", LastName: "Ryser", ExternalID: "P-106"},
}

// Class is a class of the roster with its class teacher (a last name of Teachers).
type Class struct {
	Name         string
	ClassTeacher string
}

// Classes are the five classes of the school year.
var Classes = []Class{
	{"Basisstufe", "Hofer"}, {"3./4. Klasse", "Meier"}, {"5./6. Klasse", "Ryser"}, {"OS 7/8", "Lang"}, {"OS 8/9", "Hunziker"},
}

// Parent is a guardian of a roster student. Email "" means first.last@example.ch; Persona names a
// seeded persona instead (her account is linked).
type Parent struct {
	Persona   string
	FirstName string
	LastName  string // "" for the child's last name
	Email     string
	Status    auth.Status
	Locale    i18n.Locale // "" for de-CH
	Manual    bool        // added by hand, not by the roster
	// Bounced: the mail server refused the address of the invitation (UJ-17 preconditions); the guardian is invited and "E-Mail unzustellbar".
	Bounced bool
	// Billing: the guardian has the right billing for the child besides the default rights (she pays, slice 3A.1).
	Billing bool
}

// Pupil is a student of the roster. Grade is HarmoS 1–11; Coach is a teacher's last name; Status is
// the account of an OS student ("" below the login grade, who has none).
type Pupil struct {
	Persona    string
	FirstName  string
	LastName   string
	Grade      int
	Class      string
	Coach      string
	ExternalID string
	Status     auth.Status
	Locale     i18n.Locale
	BirthDay   [2]int // day, month
	// Tags are the allergen tags the parents consented to (slice 3A.4; PROFILES: Leo's peanut anaphylaxis).
	Tags    []diet.Tag
	Parents []Parent
}

const (
	active     = auth.StatusActive
	invited    = auth.StatusInvited
	notInvited = auth.StatusNotInvited
)

func p(first string, status auth.Status) Parent { return Parent{FirstName: first, Status: status} }

// bounced is an invited guardian whose address the mail server refused.
func bounced(first string) Parent { return Parent{FirstName: first, Status: invited, Bounced: true} }

// Pupils are the 55 students, in the order of the People board.
var Pupils = []Pupil{
	{FirstName: "Ben", LastName: "Aeschlimann", Grade: 2, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1001", Parents: []Parent{p("Daniela", active), p("Marco", active)}},
	{FirstName: "Lia", LastName: "Bachmann", Grade: 3, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1002", Parents: []Parent{p("Sabine", active)}},
	{FirstName: "Noel", LastName: "Christen", Grade: 4, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1003", Parents: []Parent{p("Monika", active), p("Urs", active)}},
	{FirstName: "Mara", LastName: "Egli", Grade: 2, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1004", Parents: []Parent{p("Barbara", active), p("Roman", active)}},
	{FirstName: "Jan", LastName: "Fischer", Grade: 3, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1005", Parents: []Parent{p("Nadine", active)}},
	{FirstName: "Zoe", LastName: "Hug", Grade: 4, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1006", Parents: []Parent{p("Corinne", active), p("Patrick", active)}},
	{FirstName: "Nils", LastName: "Jost", Grade: 2, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1007", Parents: []Parent{p("Martina", active)}},
	{FirstName: "Ida", LastName: "Kälin", Grade: 3, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1008", Parents: []Parent{p("Simone", active), p("Matthias", active)}},
	{FirstName: "Max", LastName: "Lauber", Grade: 4, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1009", Parents: []Parent{p("Franziska", active), p("Adrian", active)}},
	{FirstName: "Ella", LastName: "Mathys", Grade: 2, Class: "Basisstufe", Coach: "Hofer", ExternalID: "S-1010", Parents: []Parent{p("Jacqueline", active)}},
	{FirstName: "Leo", LastName: "Keller", Grade: 5, Class: "3./4. Klasse", Coach: "Meier", ExternalID: "S-1011", Tags: []diet.Tag{{Allergen: diet.Peanuts, LifeThreatening: true}}, Parents: []Parent{{Persona: "UP-01", Billing: true}}},
	{FirstName: "Mael", LastName: "Wyss", Grade: 6, Class: "3./4. Klasse", Coach: "Meier", ExternalID: "S-1012",
		// Reto is invited: he accepts and connects his Google account (UJ-01.S2, slice 1C.4).
		Parents: []Parent{{FirstName: "Reto", Email: "reto@example.ch", Status: invited, Billing: true}, {FirstName: "Sandra", Email: "sandra@example.ch", Status: active, Billing: true}}},
	{FirstName: "Anna", LastName: "Nussbaum", Grade: 5, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1013", Parents: []Parent{p("Esther", active), p("Bruno", active)}},
	{FirstName: "Rafael", LastName: "Oberli", Grade: 6, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1014", Parents: []Parent{p("Heidi", active)}},
	{FirstName: "Lea", LastName: "Pfister", Grade: 5, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1015", Parents: []Parent{p("Irene", active), p("Michael", active)}},
	{FirstName: "Samuel", LastName: "Rüegg", Grade: 6, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1016", Parents: []Parent{p("Brigitte", active), p("Hans", active)}},
	{FirstName: "Nina", LastName: "Schär", Grade: 5, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1017", Parents: []Parent{p("Yvonne", active)}},
	{FirstName: "Tobias", LastName: "Suter", Grade: 6, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1018", Parents: []Parent{p("Anita", active), p("Rolf", active)}},
	{FirstName: "Alina", LastName: "Tanner", Grade: 5, Class: "3./4. Klasse", Coach: "Ammann", ExternalID: "S-1021", Parents: []Parent{p("Manuela", active)}},
	{FirstName: "Emma", LastName: "Vogel", Grade: 8, Class: "5./6. Klasse", Coach: "Lang", ExternalID: "S-1020", Parents: []Parent{p("Silvia", active), p("Markus", active)}},
	{FirstName: "Levin", LastName: "Kaufmann", Grade: 7, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1019", Parents: []Parent{p("Nicole", active), p("Peter", active)}},
	{FirstName: "Julia", LastName: "Widmer", Grade: 8, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1022", Parents: []Parent{p("Katrin", active)}},
	{FirstName: "Dario", LastName: "Zaugg", Grade: 7, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1023", Parents: []Parent{bounced("Thomas"), p("Simone", active)}},
	{FirstName: "Ben", LastName: "Kaufmann", Grade: 8, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1024", Tags: []diet.Tag{{Allergen: diet.Milk}}, Parents: []Parent{p("Nicole", active), p("Peter", active)}},
	{FirstName: "Marco", LastName: "Bieri", Grade: 7, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1025", Parents: []Parent{p("Doris", active), p("Walter", active)}},
	{FirstName: "Laura", LastName: "Dubach", Grade: 8, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1026", Parents: []Parent{p("Gabriela", active)}},
	{FirstName: "Simon", LastName: "Eggenberger", Grade: 7, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1027", Parents: []Parent{p("Tamara", active), p("Christian", active)}},
	{FirstName: "Chloé", LastName: "Favre", Grade: 7, Class: "5./6. Klasse", Coach: "Ryser", ExternalID: "S-1028", Locale: i18n.FrCH,
		Parents: []Parent{{FirstName: "Hélène", Status: notInvited, Locale: i18n.FrCH, Manual: true}}},
	// The roster spells Nora's first name "Norah"; the office corrects it locally (UJ-17.S5). Her
	// account (the persona) is "Nora".
	{Persona: "UP-03", FirstName: "Norah", LastName: "Keller", Grade: 10, Class: "OS 7/8", Coach: "Meier", ExternalID: "S-1042", BirthDay: [2]int{14, 3},
		Parents: []Parent{{Persona: "UP-01", Billing: true}}},
	{FirstName: "Jonas", LastName: "Flury", Grade: 11, Class: "OS 8/9", Coach: "Meier", ExternalID: "S-1030", Status: active, Parents: []Parent{p("Cornelia", active), p("Roger", invited)}},
	{FirstName: "Luca", LastName: "Bianchi", Grade: 10, Class: "OS 7/8", Coach: "Meier", ExternalID: "S-1031", Status: invited, Parents: []Parent{p("Carla", invited)}},
	{FirstName: "Elin", LastName: "Bucher", Grade: 9, Class: "OS 7/8", Coach: "Meier", ExternalID: "S-1032", Status: active,
		// Stefan is signed in when his rights change (UJ-17.S8).
		Parents: []Parent{{FirstName: "Stefan", Status: active, Manual: true}, p("Regula", invited)}},
	{FirstName: "Finn", LastName: "Gerber", Grade: 10, Class: "OS 7/8", Coach: "Meier", ExternalID: "S-1033", Status: active, Parents: []Parent{p("Martin", active)}},
	{FirstName: "Lara", LastName: "Wenger", Grade: 9, Class: "OS 7/8", Coach: "Meier", ExternalID: "S-1034", Status: active, Parents: []Parent{p("Isabelle", active), p("Philipp", invited)}},
	{FirstName: "Mia", LastName: "Roth", Grade: 11, Class: "OS 8/9", Coach: "Meier", ExternalID: "S-1035", Status: active, Parents: []Parent{p("Sonja", active), p("Erich", active)}},
	{FirstName: "Tim", LastName: "Aebi", Grade: 9, Class: "OS 7/8", Coach: "Meier", ExternalID: "S-1036", Status: active, Parents: []Parent{p("Ursula", active), p("Bernhard", active)}},
	{FirstName: "Noah", LastName: "Stucki", Grade: 9, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1037", Status: active, Parents: []Parent{p("Erika", active), p("Hansruedi", active)}},
	{FirstName: "Yara", LastName: "Sommer", Grade: 10, Class: "OS 8/9", Coach: "Lang", ExternalID: "S-1038", Status: active, Parents: []Parent{p("Jasmin", active), p("Oliver", invited)}},
	{FirstName: "Ronja", LastName: "Zürcher", Grade: 9, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1039", Status: active, Parents: []Parent{p("Evelyne", active)}},
	{FirstName: "Selina", LastName: "Liechti", Grade: 10, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1040", Status: active, Parents: []Parent{p("Nadja", active), p("Kurt", invited)}},
	{FirstName: "Lena", LastName: "Flückiger", Grade: 9, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1041", Status: active, Parents: []Parent{p("Bettina", active)}},
	{FirstName: "David", LastName: "Gashi", Grade: 10, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1029", Status: active, Parents: []Parent{p("Arjeta", active), p("Driton", invited)}},
	{FirstName: "Élodie", LastName: "Rochat", Grade: 9, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1043", Status: active, Locale: i18n.FrCH,
		Parents: []Parent{{FirstName: "Valérie", Status: active, Locale: i18n.FrCH}, {FirstName: "Pascal", Status: invited, Locale: i18n.FrCH}}},
	{FirstName: "Joel", LastName: "Stalder", Grade: 10, Class: "OS 8/9", Coach: "Lang", ExternalID: "S-1044", Status: invited, Parents: []Parent{p("Ramona", invited)}},
	{FirstName: "Mira", LastName: "Wüthrich", Grade: 9, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1045", Status: active, Parents: []Parent{p("Susanne", active), p("Ueli", active)}},
	{FirstName: "Nico", LastName: "Zbinden", Grade: 9, Class: "OS 7/8", Coach: "Lang", ExternalID: "S-1046", Status: active, Parents: []Parent{p("Denise", active)}},
	{FirstName: "Sofia", LastName: "Berisha", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1047", Status: active, Parents: []Parent{p("Besim", invited), p("Arta", active)}},
	{FirstName: "Jana", LastName: "Hofmann", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1048", Status: active, Parents: []Parent{p("Monique", active)}},
	{FirstName: "Kevin", LastName: "Imhof", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1049", Status: invited, Parents: []Parent{p("Rita", active), p("Werner", invited)}},
	{FirstName: "Leonie", LastName: "Käser", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1050", Status: active, Parents: []Parent{p("Christine", active)}},
	{FirstName: "Matteo", LastName: "Lombardi", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1051", Status: active, Locale: i18n.ItCH,
		Parents: []Parent{{FirstName: "Giulia", Status: active, Locale: i18n.ItCH}, {FirstName: "Paolo", Status: active, Locale: i18n.ItCH}}},
	{FirstName: "Olivia", LastName: "Nyffeler", Grade: 10, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1052", Status: active, Parents: []Parent{p("Regina", active), p("Fritz", active)}},
	{FirstName: "Robin", LastName: "Portmann", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1053", Status: active, Parents: []Parent{p("Sibylle", active)}},
	{FirstName: "Sara", LastName: "Ramadani", Grade: 11, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1054", Status: active, Parents: []Parent{p("Fatime", active), bounced("Agim")}},
	{FirstName: "Valentin", LastName: "Sigrist", Grade: 10, Class: "OS 8/9", Coach: "Hunziker", ExternalID: "S-1055", Status: active, Parents: []Parent{p("Margrit", active)}},
}

// SchoolYear is the school year that holds the instant: 17 August to 3 July (exclusive) of the
// year in which it started.
func SchoolYear(now time.Time) (from, to time.Time, name string) {
	local := now.In(clock.Zurich)
	y := local.Year()
	if local.Month() < time.August || (local.Month() == time.August && local.Day() < 17) {
		y--
	}
	from = time.Date(y, time.August, 17, 0, 0, 0, 0, time.UTC)
	to = time.Date(y+1, time.July, 3, 0, 0, 0, 0, time.UTC)
	return from, to, fmt.Sprintf("%d/%02d", y, (y+1)%100)
}

// schoolDay is a day of the school year starting at from, at hour:minute in Zurich, never after now.
func schoolDay(from time.Time, days, hour, minute int, now time.Time) time.Time {
	t := time.Date(from.Year(), from.Month(), from.Day()+days, hour, minute, 0, 0, clock.Zurich)
	if t.After(now) {
		return now
	}
	return t
}

// BirthDate is a pupil's birth date in the school year starting at from: the age of the grade
// (Kindergarten at 4–6, OS 8 at 14), the day from the roster or from the pupil's position.
func (p Pupil) BirthDate(from time.Time, index int) time.Time {
	day, month := p.BirthDay[0], p.BirthDay[1]
	if day == 0 {
		day, month = 1+(index*7)%28, 1+(index*5)%12
	}
	return time.Date(from.Year()-4-p.Grade, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// ascii spells a name the way an address does: "Rüegg" → "rueegg", "Hélène" → "helene".
func ascii(s string) string {
	return strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "é", "e", "è", "e", "ë", "e", "à", "a", "ç", "c", " ", "").
		Replace(strings.ToLower(s))
}

// address is first.last@example.ch.
func address(first, last string) string { return ascii(first) + "." + ascii(last) + "@example.ch" }

// Email is the pupil's address: OS students have one, younger pupils none.
func (p Pupil) Email() string {
	if p.Grade < people.LoginGrade {
		return ""
	}
	if p.Persona != "" {
		// The roster knows the persona by her account's address.
		return personaEmail(p.Persona)
	}
	return address(p.FirstName, p.LastName)
}

func (g Parent) name(child Pupil) (string, string) {
	if g.LastName != "" {
		return g.FirstName, g.LastName
	}
	return g.FirstName, child.LastName
}

// Address is the guardian's address.
func (g Parent) Address(child Pupil) string {
	if g.Email != "" {
		return g.Email
	}
	first, last := g.name(child)
	return address(first, last)
}

// writeRoster writes the roster in the caller's transaction. accounts maps the persona IDs to their
// accounts, which exist already (Fill and Reset create them first).
// domain moves every address to the public demo's mail domain ("" keeps the seed addresses).
func writeRoster(ctx context.Context, db people.TxDB, now time.Time, accounts map[string]string, domain notify.MailDomain) error {
	from, to, name := SchoolYear(now)
	imported := func(id string) *people.External {
		return &people.External{Source: people.SourceRoster, ID: id}
	}

	teachers := map[string]string{}
	for _, t := range Teachers {
		if t.Persona != "" {
			id := accounts[t.Persona]
			if err := people.SetExternal(ctx, db, id, *imported(t.ExternalID)); err != nil {
				return err
			}
			teachers[t.LastName] = id
			continue
		}
		id, err := people.AddStaff(ctx, db, now, people.NewStaff{
			FirstName: t.FirstName, LastName: t.LastName, Email: onDomain(address(t.FirstName, t.LastName), domain), Locale: i18n.DeCH,
			Roles: authz.RoleTeacher, Status: active, External: imported(t.ExternalID),
		})
		if err != nil {
			return fmt.Errorf("teacher %s: %w", t.LastName, err)
		}
		teachers[t.LastName] = id
	}

	yearID, err := people.AddYear(ctx, db, name, from, to)
	if err != nil {
		return err
	}
	if err := writeCalendar(ctx, db, yearID, from, to); err != nil {
		return err
	}
	classes := map[string]string{}
	for _, c := range Classes {
		if classes[c.Name], err = people.AddClass(ctx, db, yearID, c.Name, teachers[c.ClassTeacher]); err != nil {
			return err
		}
	}
	teacherOf := map[string]string{}
	for _, c := range Classes {
		teacherOf[c.Name] = c.ClassTeacher
	}

	for i, pupil := range Pupils {
		locale := pupil.Locale
		if locale == "" {
			locale = i18n.DeCH
		}
		userID := accounts[pupil.Persona]
		if userID == "" && pupil.Status != "" {
			if userID, err = auth.AddUser(ctx, db, now, auth.NewUser{
				Email: onDomain(pupil.Email(), domain), FirstName: pupil.FirstName, LastName: pupil.LastName, Roles: authz.RoleStudentOS,
				Status: pupil.Status, Locale: locale,
			}); err != nil {
				return fmt.Errorf("pupil %s: %w", pupil.ExternalID, err)
			}
		}
		coach := ""
		if pupil.Coach != teacherOf[pupil.Class] {
			coach = teachers[pupil.Coach]
		}
		birth := pupil.BirthDate(from, i)
		studentID, err := people.AddStudent(ctx, db, now, people.NewStudent{
			FirstName: pupil.FirstName, LastName: pupil.LastName, BirthDate: &birth, Email: onDomain(pupil.Email(), domain), Locale: locale,
			UserID: userID, External: imported(pupil.ExternalID),
			Enrolment: people.Enrolment{From: from, To: to, Grade: pupil.Grade, ClassID: classes[pupil.Class], CoachUserID: coach},
		})
		if err != nil {
			return fmt.Errorf("pupil %s: %w", pupil.ExternalID, err)
		}
		for _, tag := range pupil.Tags {
			if err := diet.Set(ctx, db, now, studentID, tag); err != nil {
				return fmt.Errorf("pupil %s: %w", pupil.ExternalID, err)
			}
		}
		for _, g := range pupil.Parents {
			first, last := g.name(pupil)
			glocale := g.Locale
			if glocale == "" {
				glocale = i18n.DeCH
			}
			ng := people.NewGuardian{
				UserID: accounts[g.Persona], FirstName: first, LastName: last, Email: onDomain(g.Address(pupil), domain), Locale: glocale,
				Status: g.Status, Flags: people.DefaultFlags,
			}
			ng.Flags.Billing = g.Billing
			if g.Persona != "" {
				ng.Email = ""
			}
			// The links hold from the first day of the school year, as the day-1 roster left them, so the
			// journeys that play in the autumn (UJ-19) find the guardians.
			guardianID, _, _, err := people.LinkGuardian(ctx, db, now, from, studentID, ng)
			if err != nil {
				return fmt.Errorf("guardian of %s: %w", pupil.ExternalID, err)
			}
			if g.Bounced {
				var userID string
				if err := db.QueryRow(ctx, `SELECT user_id::text FROM guardians WHERE guardian_id = $1::uuid`, guardianID).Scan(&userID); err != nil {
					return fmt.Errorf("guardian of %s: %w", pupil.ExternalID, err)
				}
				if err := people.MarkUndeliverable(ctx, db, now, userID); err != nil {
					return err
				}
			}
		}
		if len(pupil.Tags) > 0 {
			// The tags stand for a consent of the family to the health data (DATA-MODEL §2): the parent the roster names first gave it.
			if _, err := db.Exec(ctx, `
				INSERT INTO consents (student_id, purpose, given_by, given_at)
				SELECT $1::uuid, $2, g.user_id, $3 FROM guardians g JOIN student_guardians sg USING (guardian_id)
				WHERE sg.student_id = $1::uuid AND g.user_id IS NOT NULL ORDER BY g.guardian_id LIMIT 1`, studentID, string(consent.Health), now); err != nil {
				return fmt.Errorf("the consent for %s: %w", pupil.ExternalID, err)
			}
		}
	}
	// The invitations that are open left on 15 September, sent by the school admin.
	return people.SeedInvitations(ctx, db, schoolDay(from, 29, 10, 30, now), accounts[Karin.Persona])
}

// personaEmail is a persona's seed address (the roster knows her by it, also when a tester's
// address is bound to her on a test instance).
func personaEmail(persona string) string {
	p, _ := ByPersona(persona)
	return p.Email
}

// Person is the teacher's account as a seeded person (the persona's own entry for Lukas), so a test
// signs in as a colleague without repeating her address (UJ-19.E1: Daniel Ryser).
func (t Teacher) Person() Person {
	if p, ok := ByPersona(t.Persona); ok {
		return p
	}
	return Person{Email: address(t.FirstName, t.LastName), FirstName: t.FirstName, LastName: t.LastName,
		Roles: authz.RoleTeacher, Status: active, Locale: i18n.DeCH}
}

// TeacherNamed returns the teacher of the roster with the last name; the zero Teacher for none.
func TeacherNamed(lastName string) Teacher {
	for _, t := range Teachers {
		if t.LastName == lastName {
			return t
		}
	}
	return Teacher{}
}

// PupilNamed returns the pupil of the roster with the first and last name; the zero Pupil for none.
func PupilNamed(first, last string) Pupil {
	for _, p := range Pupils {
		if p.FirstName == first && p.LastName == last {
			return p
		}
	}
	return Pupil{}
}
