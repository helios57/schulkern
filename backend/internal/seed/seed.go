// Package seed is the one source of the fixture data (AGENTS.md §6.8): the
// school Spiel-Schule and the personas of docs/user-profiles/PROFILES.md. It
// writes through the packages that own the tables, internal/testfx fills the
// fixture template with it, and the same values are exported to
// e2e/fixtures/seed.json (Export), so no test repeats a name or an address.
//
// Only invented people: the personas, with addresses under example.ch
// (AGENTS.md §0.8).
package seed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The school of every fixture.
const (
	SchoolName      = "Spiel-Schule"
	SchoolShortName = "Spiel-Schule"
)

// Person is a seeded persona.
type Person struct {
	Persona   string // the ID in PROFILES.md
	Email     string
	FirstName string
	LastName  string
	Roles     authz.Role
	Status    auth.Status
	Locale    i18n.Locale
}

// Name is the person's name as pages show it.
func (p Person) Name() string { return p.FirstName + " " + p.LastName }

// The personas of seed v1 (slice K2). Mirjam has an active account (UJ-01.S6);
// Nora is invited and accepts her invitation in a later slice (UJ-01.S7); Karin is the school
// admin who invited the others. Lukas is active from slice K5 on: in Phase 0 he signs in with a
// sign-in link and sets up his second factor (UJ-01.S3, S8); invitations arrive in slice 1A.6.
var (
	Mirjam = Person{Persona: "UP-01", Email: "mirjam@example.ch", FirstName: "Mirjam", LastName: "Keller", Roles: authz.RoleGuardian, Status: auth.StatusActive, Locale: i18n.DeCH}
	Nora   = Person{Persona: "UP-03", Email: "nora.keller@example.ch", FirstName: "Nora", LastName: "Keller", Roles: authz.RoleStudentOS, Status: auth.StatusInvited, Locale: i18n.DeCH}
	Lukas  = Person{Persona: "UP-04", Email: "lukas.meier@example.ch", FirstName: "Lukas", LastName: "Meier", Roles: authz.RoleTeacher, Status: auth.StatusActive, Locale: i18n.DeCH}
	Karin  = Person{Persona: "UP-09", Email: "karin.tobler@example.ch", FirstName: "Karin", LastName: "Tobler", Roles: authz.RoleSchoolAdmin, Status: auth.StatusActive, Locale: i18n.DeCH}
)

// The other roles' personas (slice K10): with them the demo instance has one profile per role
// (REQ-TECH-QA-012). They are active staff without a second factor yet; nothing else refers to
// them before Phase 1.
var (
	Elena   = Person{Persona: "UP-05", Email: "elena.rossi@example.ch", FirstName: "Elena", LastName: "Rossi", Roles: authz.RoleKitchenStaff, Status: auth.StatusActive, Locale: i18n.DeCH}
	Beat    = Person{Persona: "UP-06", Email: "beat.zimmermann@example.ch", FirstName: "Beat", LastName: "Zimmermann", Roles: authz.RoleBusDriver, Status: auth.StatusActive, Locale: i18n.DeCH}
	Claudia = Person{Persona: "UP-07", Email: "claudia.schmid@example.ch", FirstName: "Claudia", LastName: "Schmid", Roles: authz.RoleCareStaff, Status: auth.StatusActive, Locale: i18n.DeCH}
	Thomas  = Person{Persona: "UP-08", Email: "thomas.frei@example.ch", FirstName: "Thomas", LastName: "Frei", Roles: authz.RoleFinanceAdmin, Status: auth.StatusActive, Locale: i18n.DeCH}
	Marc    = Person{Persona: "UP-10", Email: "marc.buehler@example.ch", FirstName: "Marc", LastName: "Bühler", Roles: authz.RoleDPOAuditor, Status: auth.StatusActive, Locale: i18n.DeCH}
	Andrea  = Person{Persona: "UP-12", Email: "andrea.brunner@example.ch", FirstName: "Andrea", LastName: "Brunner", Roles: authz.RoleSecretary, Status: auth.StatusActive, Locale: i18n.DeCH}
)

// roleMailboxes are the personas' role addresses on the public demo (owner, 2026-12-08): one per
// persona, named after its role, on SCHULKERN_DEMO_MAIL_DOMAIN.
var roleMailboxes = map[string]string{
	Mirjam.Persona: "eltern", Nora.Persona: "schueler", Lukas.Persona: "lehrperson", Elena.Persona: "kueche",
	Beat.Persona: "bus", Claudia.Persona: "betreuung", Thomas.Persona: "finanzen", Karin.Persona: "schulleitung",
	Marc.Persona: "datenschutz", Andrea.Persona: "sekretariat",
}

// DemoEmail is the persona's address on a demo with the mail domain: its role address there; the
// seed address without a domain.
func (p Person) DemoEmail(domain notify.MailDomain) string {
	if domain == "" {
		return p.Email
	}
	return roleMailboxes[p.Persona] + "@" + string(domain)
}

// onDomain moves a seed address to the demo's mail domain ("" keeps it).
func onDomain(address string, domain notify.MailDomain) string {
	if domain == "" || address == "" {
		return address
	}
	local, _, _ := strings.Cut(address, "@")
	return local + "@" + string(domain)
}

// People lists every seeded person, in the order of their persona IDs.
func People() []Person {
	return []Person{Mirjam, Nora, Lukas, Elena, Beat, Claudia, Thomas, Karin, Marc, Andrea}
}

// DemoPeople lists the profiles of the demo start page, one per role, in the order the page shows
// them (REQ-TECH-QA-012): the school, then the families, then the other staff.
func DemoPeople() []Person {
	return []Person{Karin, Lukas, Mirjam, Nora, Andrea, Elena, Beat, Claudia, Thomas, Marc}
}

// ByPersona returns the seeded person with a persona ID ("UP-09").
func ByPersona(id string) (Person, bool) {
	for _, p := range People() {
		if p.Persona == id {
			return p, true
		}
	}
	return Person{}, false
}

// UnknownEmail is an address no seeded account has; tests of the anti-enumeration use it.
const UnknownEmail = "niemand@example.ch"

// Fill writes the seed into a migrated database. now is the instant the fixtures begin at.
func Fill(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := settings.SetSchool(ctx, tx, now, settings.School{Name: SchoolName, ShortName: SchoolShortName}); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	accounts := map[string]string{}
	for _, p := range People() {
		id, err := auth.AddUser(ctx, tx, now, auth.NewUser{
			Email: p.Email, FirstName: p.FirstName, LastName: p.LastName, Roles: p.Roles, Status: p.Status, Locale: p.Locale,
		})
		if err != nil {
			return fmt.Errorf("seed: %s: %w", p.Persona, err)
		}
		accounts[p.Persona] = id
	}
	if err := writeRoster(ctx, tx, now, accounts, ""); err != nil {
		return fmt.Errorf("seed: roster: %w", err)
	}
	if err := writeLists(ctx, tx); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	if err := writeEpochs(ctx, tx, now); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	if err := writeModules(ctx, tx, now); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return nil
}

type exportedPerson struct {
	Persona   string `json:"persona"`
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Locale    string `json:"locale"`
	// DemoMailbox is the local part of the persona's role address on the public demo (roleMailboxes).
	DemoMailbox string `json:"demoMailbox"`
}

func exported(p Person) exportedPerson {
	return exportedPerson{Persona: p.Persona, Email: p.Email, FirstName: p.FirstName, LastName: p.LastName, Name: p.Name(), Status: string(p.Status), Locale: string(p.Locale),
		DemoMailbox: roleMailboxes[p.Persona]}
}

// Export returns the seed's values as the JSON file e2e/fixtures/seed.json
// (two spaces, a final newline: the form Prettier keeps). A Go test fails when
// the committed file differs; `go run ./tools/seedexport` writes it.
func Export() []byte {
	type school struct {
		Name      string `json:"name"`
		ShortName string `json:"shortName"`
	}
	// The school year of the fixture instant with its holidays (seed v3, slice 1B.1), days as YYYY-MM-DD.
	type holiday struct {
		Name     string `json:"name"`
		FirstDay string `json:"firstDay"`
		LastDay  string `json:"lastDay"`
	}
	type calendar struct {
		FirstDay string    `json:"firstDay"`
		LastDay  string    `json:"lastDay"`
		Holidays []holiday `json:"holidays"`
	}
	type people struct {
		Mirjam  exportedPerson `json:"mirjam"`
		Nora    exportedPerson `json:"nora"`
		Lukas   exportedPerson `json:"lukas"`
		Elena   exportedPerson `json:"elena"`
		Beat    exportedPerson `json:"beat"`
		Claudia exportedPerson `json:"claudia"`
		Thomas  exportedPerson `json:"thomas"`
		Karin   exportedPerson `json:"karin"`
		Marc    exportedPerson `json:"marc"`
		Andrea  exportedPerson `json:"andrea"`
	}
	from, to, _ := SchoolYear(FixtureStart())
	cal := calendar{FirstDay: from.Format(time.DateOnly), LastDay: to.AddDate(0, 0, -1).Format(time.DateOnly), Holidays: []holiday{}}
	for _, h := range Holidays(from, to) {
		cal.Holidays = append(cal.Holidays, holiday{Name: h.Name, FirstDay: h.First.Format(time.DateOnly), LastDay: h.Last.Format(time.DateOnly)})
	}
	// The lists of the settings (seed v3, slice 1B.2).
	type window struct {
		Weekday int    `json:"weekday"`
		Start   string `json:"start"`
		End     string `json:"end"`
		Label   string `json:"label"`
	}
	type subject struct {
		Name   string `json:"name"`
		Prefix string `json:"prefix"`
	}
	type band struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	type lists struct {
		Rooms       []string  `json:"rooms"`
		Subjects    []subject `json:"subjects"`
		TimeWindows []window  `json:"timeWindows"`
		// The workload bands in tenths of a WS (the default of a new school, slice 2A.1).
		WorkloadBands []band `json:"workloadBands"`
	}
	ls := lists{Rooms: Rooms}
	for _, b := range settings.DefaultBands {
		ls.WorkloadBands = append(ls.WorkloadBands, band{b.From, b.To})
	}
	for _, s := range Subjects {
		ls.Subjects = append(ls.Subjects, subject{s.Name, s.Prefix})
	}
	for _, w := range Windows() {
		ls.TimeWindows = append(ls.TimeWindows, window{w.Weekday, w.Start, w.End, w.Label})
	}
	// The epochs of the school year (seed v4, slice 2A.1), days as YYYY-MM-DD.
	type epoch struct {
		Number       int    `json:"number"`
		FirstDay     string `json:"firstDay"`
		LastDay      string `json:"lastDay"`
		EnrolFirst   string `json:"enrolmentFirstDay"`
		EnrolLast    string `json:"enrolmentLastDay"`
		ClosesAt     string `json:"enrolmentClosesAt"`
		ClosingFirst string `json:"closingFirstDay"`
		ClosingLast  string `json:"closingLastDay"`
	}
	eps := []epoch{}
	for _, e := range Epochs(from, to) {
		d := func(t time.Time) string { return t.Format(time.DateOnly) }
		eps = append(eps, epoch{e.Number, d(e.First), d(e.Last), d(e.EnrolFirst), d(e.EnrolLast), e.ClosesAt, d(e.ClosingFirst), d(e.ClosingLast)})
	}
	// The grids the journeys of slice 2D.10 add (grids.go).
	type gridLevel struct {
		Name string `json:"name"`
		From int    `json:"from"`
		To   int    `json:"to"`
	}
	type gridWindow struct {
		Start string `json:"start"`
		End   string `json:"end"`
	}
	type gridDef struct {
		Name    string       `json:"name"`
		Site    string       `json:"site"`
		Level   string       `json:"level"`
		Windows []gridWindow `json:"windows"`
	}
	// A list of names is objects, so the committed file is the form Prettier keeps (it joins short arrays of strings).
	type named struct {
		Name string `json:"name"`
	}
	type demoGrid struct {
		Name      string       `json:"name"`
		Site      string       `json:"site"`
		Level     string       `json:"level"`
		Monday    []gridWindow `json:"monday"`
		Wednesday []gridWindow `json:"wednesday"`
	}
	type demoType struct {
		Kind   string `json:"kind"`
		Colour int    `json:"colour"`
	}
	type demoCoaching struct {
		Coach   string  `json:"coach"`
		Grid    string  `json:"grid"`
		Pupils  []named `json:"pupils"`
		Weekday int     `json:"weekday"`
		Start   string  `json:"start"`
		End     string  `json:"end"`
		Note    string  `json:"note"`
	}
	type gridsExport struct {
		DefaultName       string      `json:"defaultName"`
		Sites             []named     `json:"sites"`
		SecondSiteClasses []named     `json:"secondSiteClasses"`
		SecondSiteRooms   []named     `json:"secondSiteRooms"`
		Levels            []gridLevel `json:"levels"`
		NarrowMittelstufe gridLevel   `json:"narrowMittelstufe"`
		Grids             []gridDef   `json:"grids"`
		Oberstufe         gridDef     `json:"oberstufe"`
		ClashGrid         string      `json:"clashGrid"`
		TravelMinutes     int         `json:"travelMinutes"`
		// What the public demo school has from the start (demo_towns.go, wish #166): its levels and the four grids of the Basisstufe and
		// the Mittelstufe, with their windows on a Monday (six) and on a Wednesday (the first four).
		DemoLevels []gridLevel `json:"demoLevels"`
		DemoGrids  []demoGrid  `json:"demoGrids"`
		// The grid of the OS classes, the Arten of every grid and the coaching appointments (demo_settings.go, wish #217).
		DemoUpper     demoGrid       `json:"demoUpper"`
		DemoAlsoGrade int            `json:"demoAlsoGrade"`
		DemoTypes     []demoType     `json:"demoTypes"`
		DemoCoaching  []demoCoaching `json:"demoCoaching"`
		// The colour of every subject (demo_settings.go).
		DemoSubjectColours []DemoSubjectColour `json:"demoSubjectColours"`
	}
	names := func(list []string) []named {
		out := make([]named, 0, len(list))
		for _, n := range list {
			out = append(out, named{n})
		}
		return out
	}
	gx := gridsExport{DefaultName: DefaultGridName, Sites: names(GridSites), SecondSiteClasses: names(SecondSiteClasses), SecondSiteRooms: names(SecondSiteRooms), ClashGrid: ClashGrid, TravelMinutes: TravelMinutes,
		NarrowMittelstufe: gridLevel{NarrowMittelstufe.Name, NarrowMittelstufe.From, NarrowMittelstufe.To}}
	for _, l := range GridLevels {
		gx.Levels = append(gx.Levels, gridLevel{l.Name, l.From, l.To})
	}
	convert := func(g GridDef) gridDef {
		d := gridDef{Name: g.Name, Site: g.Site, Level: g.Level}
		for _, w := range g.Windows {
			d.Windows = append(d.Windows, gridWindow{w.Start, w.End})
		}
		return d
	}
	for _, g := range Grids {
		gx.Grids = append(gx.Grids, convert(g))
	}
	gx.Oberstufe = convert(OberstufeGrid)
	for _, l := range DemoLevels {
		gx.DemoLevels = append(gx.DemoLevels, gridLevel{l.Name, l.From, l.To})
	}
	demo := func(g GridDef, day func(int) []GridWindow) demoGrid {
		d := demoGrid{Name: g.Name, Site: g.Site, Level: g.Level}
		for _, w := range day(1) {
			d.Monday = append(d.Monday, gridWindow{w.Start, w.End})
		}
		for _, w := range day(3) {
			d.Wednesday = append(d.Wednesday, gridWindow{w.Start, w.End})
		}
		return d
	}
	for _, g := range BlockGrids {
		gx.DemoGrids = append(gx.DemoGrids, demo(g, func(day int) []GridWindow { return BlockWindows(g.Site, day) }))
	}
	gx.DemoUpper, gx.DemoAlsoGrade = demo(UpperGrid, UpperWindows), UpperAlsoGrade
	for _, t := range DemoTypes {
		gx.DemoTypes = append(gx.DemoTypes, demoType{t.Kind.String(), t.Colour})
	}
	gx.DemoSubjectColours = DemoSubjectColours
	for _, a := range DemoAppointments {
		at := a.at()
		x := demoCoaching{Coach: a.Coach, Grid: a.Grid, Weekday: a.Day, Start: at.start, End: at.end, Note: a.Note}
		for _, p := range a.Pupils {
			x.Pupils = append(x.Pupils, named{p})
		}
		gx.DemoCoaching = append(gx.DemoCoaching, x)
	}
	// The half-day timetables (slice 5B.1), by the child's name in the roster.
	type halfDays struct {
		Name string `json:"name"`
		Week string `json:"week"`
	}
	var hd []halfDays
	for _, h := range HalfDays {
		hd = append(hd, halfDays{h.First + " " + h.Last, h.Week})
	}
	// The health data of UJ-06 (slice 6A.1): invented texts, so no test repeats one.
	type healthData struct {
		MirjamPhone string `json:"mirjamPhone"`
		Hint        string `json:"hint"`
		Note        string `json:"note"`
		NoraNote    string `json:"noraNote"`
		RuthName    string `json:"ruthName"`
		RuthIs      string `json:"ruthIs"`
		RuthPhone   string `json:"ruthPhone"`
		RuthE164    string `json:"ruthE164"`
		Operator    string `json:"operator"`
	}
	// The services and logins of UJ-17.S130 to S136 (feature logins).
	type loginOf struct {
		User    string `json:"user"`
		Covered string `json:"covered"`
		Plain   string `json:"plain,omitempty"`
	}
	type loginsData struct {
		Account        string  `json:"account"`
		AccountAddress string  `json:"accountAddress"`
		Typing         string  `json:"typing"`
		UpperLevel     string  `json:"upperLevel"`
		UserField      string  `json:"userField"`
		CoveredField   string  `json:"coveredField"`
		PlainField     string  `json:"plainField"`
		Nora           loginOf `json:"nora"`
		Jonas          loginOf `json:"jonas"`
		Leo            loginOf `json:"leo"`
		NoraTyping     loginOf `json:"noraTyping"`
	}
	lg := Logins
	out, err := json.MarshalIndent(struct {
		School       school           `json:"school"`
		Calendar     calendar         `json:"calendar"`
		Lists        lists            `json:"lists"`
		Epochs       []epoch          `json:"epochs"`
		People       people           `json:"people"`
		UnknownEmail string           `json:"unknownEmail"`
		Roster       exportedRoster   `json:"roster"`
		Modules      []exportedModule `json:"modules"`
		Grids        gridsExport      `json:"grids"`
		HalfDays     []halfDays       `json:"halfDays"`
		Health       healthData       `json:"health"`
		Logins       loginsData       `json:"logins"`
	}{
		Roster:   exportRoster(),
		School:   school{Name: SchoolName, ShortName: SchoolShortName},
		Calendar: cal,
		Lists:    ls,
		Epochs:   eps,
		People: people{Mirjam: exported(Mirjam), Nora: exported(Nora), Lukas: exported(Lukas), Elena: exported(Elena), Beat: exported(Beat),
			Claudia: exported(Claudia), Thomas: exported(Thomas), Karin: exported(Karin), Marc: exported(Marc), Andrea: exported(Andrea)},
		UnknownEmail: UnknownEmail,
		Modules:      exportModules(),
		Grids:        gx,
		HalfDays:     hd,
		Health:       healthData(Health),
		Logins: loginsData{lg.Account, lg.AccountAddress, lg.Typing, lg.UpperLevel, lg.UserField, lg.CoveredField, lg.PlainField,
			loginOf(lg.Nora), loginOf(lg.Jonas), loginOf(lg.Leo), loginOf(lg.NoraTyping)},
	}, "", "  ")
	if err != nil {
		panic("seed: " + err.Error()) // plain structs of strings always marshal
	}
	return append(out, '\n')
}

// Hash identifies the seed's data; it is part of the fixture template's name
// (internal/testfx), so a changed seed builds a new template. Roles and the
// guardians' right billing and the allergen tags are not in the export, so they are hashed on top.
func Hash() string {
	h := sha256.New()
	h.Write(Export())
	for _, p := range People() {
		fmt.Fprintf(h, "%s=%d;", p.Persona, p.Roles)
	}
	for _, p := range Pupils {
		fmt.Fprintf(h, "%s%v;", p.ExternalID, p.Tags)
		for _, g := range p.Parents {
			if g.Billing {
				fmt.Fprintf(h, "%s:%s%s pays;", p.ExternalID, g.Persona, g.FirstName)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
