package printouts_test

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

var update = flag.Bool("update", false, "write the golden files")

// The four layouts of slice 2E.5 (REQ-CUST-ACAD-023; UJ-16.S26, S29, UJ-15.S34, E23): the golden files pin the bytes, and the
// tests read the text the pages set, as a reader of the PDF would.

var setTj = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)

var winAnsi = map[byte]string{0x80: "€", 0x85: "…", 0x91: "‘", 0x92: "’", 0x93: "“", 0x94: "”", 0x95: "•", 0x96: "–", 0x97: "—"}

// lines are the lines of text a PDF of the in-house writer sets, decoded from WinAnsi.
func lines(doc []byte) []string { return linesIn(pdftest.Plain(doc)) }

// linesIn are the lines of a page, or a part of one, that is not compressed.
func linesIn(page []byte) []string {
	var out []string
	for _, m := range setTj.FindAllSubmatch(page, -1) {
		var b strings.Builder
		raw := bytes.ReplaceAll(bytes.ReplaceAll(bytes.ReplaceAll(m[1], []byte(`\(`), []byte("(")), []byte(`\)`), []byte(")")), []byte(`\\`), []byte(`\`))
		for _, c := range raw {
			if s, ok := winAnsi[c]; ok {
				b.WriteString(s)
			} else {
				b.WriteRune(rune(c))
			}
		}
		out = append(out, b.String())
	}
	return out
}

func pageCount(doc []byte) int { return bytes.Count(doc, []byte("/Type /Page ")) }

func count(all []string, want string) int {
	n := 0
	for _, l := range all {
		if l == want {
			n++
		}
	}
	return n
}

func has(t *testing.T, all []string, want ...string) {
	t.Helper()
	for _, w := range want {
		if count(all, w) == 0 {
			t.Errorf("the PDF lacks the line %q", w)
		}
	}
}

// golden compares the document, its pages not compressed, with its golden file.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	got = pdftest.Plain(got)
	path := filepath.Join("testdata", name+".golden.pdf")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/domain/epochs/printouts -update to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the PDF differs from %s (run go test -update after checking it)", path)
	}
	if !bytes.HasPrefix(got, []byte("%PDF-1.4")) || !bytes.Contains(got, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Fatal("not an A4 portrait PDF")
	}
}

func noCut(t *testing.T, all []string) {
	t.Helper()
	for _, l := range all {
		if strings.Contains(l, "…") {
			t.Errorf("a line is cut: %q", l)
		}
		if strings.Contains(l, "print.") || strings.Contains(l, "exports.") {
			t.Errorf("a text key is printed: %q", l)
		}
	}
}

func zone(y, m, d, h int) time.Time { return time.Date(y, time.Month(m), d, h, 0, 0, 0, clock.Zurich) }

func newContext(locale i18n.Locale) printouts.Context {
	return printouts.Context{Locale: locale, School: settings.School{Name: "Spiel-Schule", ShortName: "Spiel Schule"},
		ThemeCSS: "--sk-h: 250; --sk-c: 0.12;", Now: zone(2026, 10, 26, 8)}
}

// epoch2 is Epoch 2 of the fixtures: 26.10.–18.12.2026, eight school weeks.
func epoch2() (catalog.Epoch, []time.Time) {
	e := catalog.Epoch{Number: 2}
	e.First, e.Last = time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	var weeks []time.Time
	for d := e.First; !d.After(e.Last); d = d.AddDate(0, 0, 7) {
		weeks = append(weeks, d)
	}
	return e, weeks
}

func holz() *epochsv1.Offering {
	return &epochsv1.Offering{Id: "o1", ModuleTitle: "Holzwerkstatt II", ModuleCode: "WER-002", StartsAt: "13:30", EndsAt: "15:45", RoomName: "Werkraum",
		TeacherNames: []string{"Lukas Meier"}, Fields: &epochsv1.OfferingFields{Weekday: 2, FirstWindow: 4, LastWindow: 5, MaxParticipants: 12}}
}

// The students of the control sheet of UJ-16.S26: eleven, the last name long.
var students = []string{"Elin Bucher", "Finn Gerber", "Jonas Flury", "Lara Wenger", "Leo Keller", "Luca Bianchi", "Mael Wyss", "Mia Roth", "Nora Keller",
	"Tim Aebi", "Zoë Müller-Ägerter"}

// UJ-16.S26
func TestControlSheet(t *testing.T) {
	e, weeks := epoch2()
	got, err := printouts.ControlSheet(newContext(i18n.DeCH), e, holz(), students, weeks)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "control", got)
	all := lines(got)
	noCut(t, all)
	if pageCount(got) != 2 {
		t.Fatalf("%d pages, want 2", pageCount(got))
	}
	// The head, the dates of the eight weeks and the four labels of each, the names on both pages.
	has(t, all, "Kontrollblatt Holzwerkstatt II", "Angebot", "Holzwerkstatt II", "Gruppe", "–", "Epoche 2 (26.10.2026 – 18.12.2026)", "Di 13:30–15:45", "Werkraum", "Lukas Meier",
		"26.–30.10.", "2.–6.11.", "9.–13.11.", "16.–20.11.", "23.–27.11.", "30.11.–4.12.", "7.–11.12.", "14.–18.12.", "Gedruckt am 26.10.2026 um 08:00", "Seite 1 von 2", "Seite 2 von 2")
	for _, label := range []string{"Anwesend", "Rechtzeitig", "Aufträge erledigt", "Einsatz"} {
		if n := count(all, label); n != 8 {
			t.Errorf("%q is set %d times, want once per week (8)", label, n)
		}
	}
	for _, name := range students {
		if n := count(all, name); n != 2 {
			t.Errorf("%q is set %d times, want on both pages", name, n)
		}
	}
	// Four boxes per student and week: 11 × 4 on each page.
	if n := bytes.Count(pdftest.Plain(got), []byte(" re S\n")); n < 2*11*16 {
		t.Errorf("%d boxes", n)
	}
	// Page 1 holds the first four weeks, page 2 the others.
	first := bytes.Index(got, []byte("(23.\x9627.11.)"))
	if mark := bytes.Index(got, []byte("(16.\x9620.11.)")); first < mark {
		t.Error("the weeks are in the wrong order")
	}
}

func TestControlSheet_manyStudentsEnglishAndNoWeeks(t *testing.T) {
	e, weeks := epoch2()
	var many []string
	for i := 0; i < 70; i++ {
		many = append(many, fmt.Sprintf("Student %02d", i))
	}
	o := holz()
	o.Fields.GroupLabel, o.Fields.NoFixedTime, o.RoomName = "G1", true, ""
	got, err := printouts.ControlSheet(newContext(i18n.En), e, o, many, weeks[:5])
	if err != nil {
		t.Fatal(err)
	}
	all := lines(got)
	noCut(t, all)
	// 70 names do not fit one page: both week groups continue on further pages, the title on each.
	if pageCount(got) < 4 {
		t.Fatalf("%d pages", pageCount(got))
	}
	has(t, all, "Control sheet Holzwerkstatt II · G1", "G1", "No fixed time", "No room", "Present", "On time", "Tasks done", "Effort", "Student 69")
	for i := 0; i < 70; i++ {
		if n := count(all, fmt.Sprintf("Student %02d", i)); n != 2 {
			t.Fatalf("Student %02d is set %d times, once per group of weeks", i, n)
		}
	}
	// Without participants or weeks the sheet is still one page.
	for _, w := range [][]time.Time{nil, weeks} {
		var names []string
		if w == nil {
			names = students
		}
		doc, err := printouts.ControlSheet(newContext(i18n.FrCH), e, holz(), names, w)
		if err != nil || pageCount(doc) < 1 {
			t.Fatalf("%v %d", err, pageCount(doc))
		}
	}
}

func TestWeekDates(t *testing.T) {
	for in, want := range map[time.Time]string{
		time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC): "26.–30.10.",
		time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC): "30.11.–4.12.",
		time.Date(2027, 3, 29, 0, 0, 0, 0, time.UTC):  "29.03.–2.04.",
		time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC):   "4.–8.01.",
	} {
		if got := printouts.WeekDates(in); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
}

// grid is the time grid of UJ-15: five windows on Mon–Fri, the fixed block Coaching on Wed and Fri 11:00–11:45.
func grid() []*epochsv1.GridWindow {
	var w []*epochsv1.GridWindow
	times := [][2]string{{"08:15", "09:45"}, {"10:00", "11:00"}, {"11:00", "11:45"}, {"13:30", "14:30"}, {"14:30", "15:45"}}
	for day := int32(1); day <= 5; day++ {
		for i, tm := range times {
			x := &epochsv1.GridWindow{Weekday: day, Position: int32(i + 1), Number: int32(i + 1), Row: int32(i + 1), StartsAt: tm[0], EndsAt: tm[1]}
			if i == 2 {
				if day == 3 || day == 5 {
					x.Fixed, x.Label = true, "Coaching"
				} else {
					continue
				}
			}
			w = append(w, x)
		}
	}
	return w
}

func enrol(id string, st epochsv1.EnrolmentStatus, trial bool) *epochsv1.Enrolment {
	return &epochsv1.Enrolment{Id: "e-" + id, OfferingId: id, Status: st, Trial: trial}
}

// nora is the plan of UJ-15.S31 on a smaller scale.
func nora() *epochsv1.GetCoacheePlanResponse {
	holzw := holz()
	holzw.WorkloadTenths, holzw.SubjectName, holzw.SubjectColour, holzw.ModuleKind = 20, "Werken", 2, epochsv1.ModuleKind_MODULE_KIND_GUIDED
	holzw.Fields.GroupLabel = ""
	mathe := &epochsv1.Offering{Id: "o2", ModuleTitle: "Mathematik: Prozentrechnen", StartsAt: "08:15", EndsAt: "09:45", RoomName: "Zimmer 12", WorkloadTenths: 20,
		TeacherNames: []string{"Lukas Meier"}, SubjectName: "Mathematik", SubjectColour: 7, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS,
		Fields: &epochsv1.OfferingFields{Weekday: 1, FirstWindow: 1, LastWindow: 1}}
	hand := &epochsv1.Offering{Id: "o3", ModuleTitle: "Handarbeit", StartsAt: "10:00", EndsAt: "11:00", WorkloadTenths: 15, TeacherNames: []string{"Ruth Ammann", "Miriam Hofer"},
		ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, TypeLabel: "Werkstatt", TypeColour: 5, Fields: &epochsv1.OfferingFields{Weekday: 4, FirstWindow: 2, LastWindow: 2}}
	lauf := &epochsv1.Offering{Id: "o4", ModuleTitle: "Lauftreff", StartsAt: "16:00", EndsAt: "16:45", WorkloadTenths: 10, RoomName: "Turnhalle", ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 4, OwnStart: "16:00", OwnEnd: "16:45"}}
	over := &epochsv1.Offering{Id: "o5", ModuleTitle: "Gartenzeit", StartsAt: "14:00", EndsAt: "15:00", WorkloadTenths: 10, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 4, OwnStart: "14:00", OwnEnd: "15:00"}}
	free := &epochsv1.Offering{Id: "o6", ModuleTitle: "Lesenacht", WorkloadTenths: 5, TeacherNames: []string{"Simon Hunziker"}, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_TASKS,
		Fields: &epochsv1.OfferingFields{NoFixedTime: true}}
	wait := &epochsv1.Offering{Id: "o7", ModuleTitle: "Theater", StartsAt: "13:30", EndsAt: "14:30", WorkloadTenths: 20, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 5, FirstWindow: 4, LastWindow: 4}}
	req := &epochsv1.Offering{Id: "o8", ModuleTitle: "Töpfern", StartsAt: "13:30", EndsAt: "14:30", WorkloadTenths: 20, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 1, FirstWindow: 4, LastWindow: 4}}
	trial := &epochsv1.Offering{Id: "o9", ModuleTitle: "Kochen", StartsAt: "14:30", EndsAt: "15:45", WorkloadTenths: 20, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 3, FirstWindow: 5, LastWindow: 5}}
	study := &epochsv1.Offering{Id: "o10", ModuleTitle: "Lernzeit", StartsAt: "08:15", EndsAt: "09:45", ModuleKind: epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME,
		Fields: &epochsv1.OfferingFields{Weekday: 3, FirstWindow: 1, LastWindow: 1}}
	return &epochsv1.GetCoacheePlanResponse{Name: "Nora Keller", ClassName: "OS 8", CoachName: "Lukas Meier",
		Grid: &epochsv1.GetWeekGridResponse{Windows: grid(), ExtraWindows: []*epochsv1.GridWindow{{Weekday: 4, Row: 6, StartsAt: "16:00", EndsAt: "16:45"}},
			Offerings: []*epochsv1.Offering{holzw, mathe, hand, lauf, over, free, wait, req, trial, study}},
		Plan: &epochsv1.Plan{TargetMinTenths: 220, TargetMaxTenths: 240, TotalTenths: 205, ModuleCount: 11, Enrolments: []*epochsv1.Enrolment{
			enrol("o1", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false), enrol("o2", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false),
			enrol("o3", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, false), enrol("o4", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false),
			enrol("o5", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false), enrol("o6", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false),
			enrol("o7", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_WAITLISTED, false), enrol("o8", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_REQUESTED, false),
			enrol("o9", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, true), enrol("o10", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false),
			enrol("gone", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false)},
			SelfModules: []*epochsv1.SelfModule{
				{State: epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED, Fields: &epochsv1.SelfModuleFields{Title: "Solar-Wetterstation", WorkloadTenths: 15}},
				{State: epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED, Fields: &epochsv1.SelfModuleFields{Title: "Schreibtisch", WorkloadTenths: 10, Weekday: 5, Window: 5}, StartsAt: "14:30", EndsAt: "15:45"},
				{State: epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED, Fields: &epochsv1.SelfModuleFields{Title: "Noch nicht entschieden", WorkloadTenths: 10}},
			}},
	}
}

// REQ-CUST-ACAD-007: a kind of the contract without its name in a PDF fails here, so a new Modulform never prints as another one.
func TestKindName(t *testing.T) {
	for _, l := range []i18n.Locale{i18n.DeCH, i18n.FrCH, i18n.ItCH, i18n.En} {
		seen := map[string]epochsv1.ModuleKind{}
		for n := range epochsv1.ModuleKind_name {
			k := epochsv1.ModuleKind(n)
			name := newContext(l).KindName(k)
			if k == epochsv1.ModuleKind_MODULE_KIND_UNSPECIFIED {
				if name != "" {
					t.Errorf("%v: no kind is called %q", l, name)
				}
				continue
			}
			if other, ok := seen[name]; name == "" || strings.HasPrefix(name, "print.") || ok {
				t.Errorf("%v: %v is called %q like %v", l, k, name, other)
			}
			seen[name] = k
		}
	}
}

// UJ-15.S56, REQ-CUST-ACAD-007: a module of the Modulform *Angebot* without an own Art prints as *Angebot* and without weekly hours.
func TestWeekPlan_angebot(t *testing.T) {
	e, _ := epoch2()
	v := nora()
	v.Grid.Offerings[0].ModuleKind, v.Grid.Offerings[0].WorkloadTenths = epochsv1.ModuleKind_MODULE_KIND_OFFER, 0
	got, err := printouts.WeekPlan(newContext(i18n.DeCH), e, v)
	if err != nil {
		t.Fatal(err)
	}
	all := lines(got)
	// Its block: the title, the time, then the Modulform alone.
	at := slices.Index(all, "Holzwerkstatt II")
	if at < 0 || at+2 >= len(all) || all[at+2] != "Angebot" {
		t.Errorf("the Angebot prints as another kind or with hours:\n%s", strings.Join(all, "\n"))
	}
}

// UJ-16.S29 UJ-15.S31
func TestWeekPlan(t *testing.T) {
	e, _ := epoch2()
	got, err := printouts.WeekPlan(newContext(i18n.DeCH), e, nora())
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "weekplan", got)
	all := lines(got)
	noCut(t, all)
	if pageCount(got) != 1 {
		t.Fatalf("%d pages", pageCount(got))
	}
	has(t, all, "Epochenplan Nora Keller", "Schüler/in", "Nora Keller", "OS 8", "Lukas Meier", "Epoche 2 (26.10.2026 – 18.12.2026)",
		// 11 modules (the server counts them, ModuleCount): the proposed self module is none of them
		"11 Module · 20,5 WS · Ziel 22–24",
		"Mo", "Di", "Mi", "Do", "Fr", "W1", "W5", "08:15–09:45", "11:00–11:45", "Coaching", "Holzwerkstatt II", "Treffpunkt · 2 WS", "Werkraum · Lukas Meier",
		"Handarbeit", "Werkstatt · 1,5 WS", "wartet auf Entscheid", "Platz angefragt", "Warteliste", "Lernzeit", "Ohne feste Zeit", "Schreibtisch")
	text := strings.Join(all, "\n")
	// A title or a line that is wider than its cell continues on the next line of the cell.
	flat := strings.Join(all, " ")
	for _, wrapped := range []string{"Mathematik: Prozentrechnen", "Treffpunkt mit Aufträgen · 2 WS", "Schnuppern · wartet auf Entscheid"} {
		if !strings.Contains(flat, wrapped) {
			t.Errorf("the plan lacks %q", wrapped)
		}
	}
	for _, bullet := range []string{"• Lesenacht · Selbstauftrag · 0,5 WS · Simon Hunziker", "• Solar-Wetterstation · Selbstmodul · 1,5 WS"} {
		if !strings.Contains(text, bullet) {
			t.Errorf("the modules without a fixed time lack %q", bullet)
		}
	}
	if strings.Contains(text, "Noch nicht entschieden") || strings.Contains(text, "gone") {
		t.Error("a self module that is not approved, or an enrolment without an offering, is printed")
	}
	// The colours: Werken (2) and Mathematik (7) of the palette, the Art colour (5) for Handarbeit; no goal box.
	for _, c := range []int32{2, 7, 5} {
		tint, _ := printouts.Tint(c)
		if want := fmt.Sprintf("%.3f %.3f %.3f rg", tint.R, tint.G, tint.B); !bytes.Contains(pdftest.Plain(got), []byte(want)) {
			t.Errorf("colour %d is not drawn", c)
		}
	}
	if strings.Contains(text, "Ziel:") || strings.Contains(strings.ToLower(text), "mein ziel") {
		t.Error("the week plan prints a goal")
	}
}

func TestWeekPlan_otherLanguagesAndSmallPlans(t *testing.T) {
	e, _ := epoch2()
	for locale, want := range map[i18n.Locale]string{
		i18n.FrCH: "11 modules · 20,5 HS · objectif 22–24", i18n.ItCH: "11 moduli · 20,5 OS · obiettivo 22–24", i18n.En: "11 modules · 20.5 WS · target 22–24"} {
		got, err := printouts.WeekPlan(newContext(locale), e, nora())
		if err != nil {
			t.Fatal(err)
		}
		all := lines(got)
		noCut(t, all)
		has(t, all, want)
	}
	// A student without a plan and an own target of one value: the grid is empty.
	empty := &epochsv1.GetCoacheePlanResponse{Name: "Luca Bianchi", Grid: &epochsv1.GetWeekGridResponse{Windows: grid()},
		Plan: &epochsv1.Plan{TargetMinTenths: 200, TargetMaxTenths: 200}}
	got, err := printouts.WeekPlan(newContext(i18n.DeCH), e, empty)
	if err != nil {
		t.Fatal(err)
	}
	has(t, lines(got), "0 Module · 0 WS · Ziel 20")
	// A grid without windows has no rows.
	if _, err := printouts.WeekPlan(newContext(i18n.DeCH), e, &epochsv1.GetCoacheePlanResponse{Plan: &epochsv1.Plan{}}); err != nil {
		t.Fatal(err)
	}
}

// Two modules at the same time stand side by side, and a block that needs more room makes its rows taller.
func TestWeekPlan_overlapAndLongTexts(t *testing.T) {
	e, _ := epoch2()
	v := nora()
	long := &epochsv1.Offering{Id: "x1", ModuleTitle: "Ein sehr langer Titel eines Moduls über die Geschichte der Seefahrt und des Handels", StartsAt: "10:00", EndsAt: "11:00",
		RoomName: "Zimmer 1 im Anbau", TeacherNames: []string{"Simon Hunziker", "Petra Lang", "Ruth Ammann"}, WorkloadTenths: 10, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 5, FirstWindow: 1, LastWindow: 1}}
	short := &epochsv1.Offering{Id: "x2", ModuleTitle: "Kurz", StartsAt: "10:30", EndsAt: "10:50", ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		Fields: &epochsv1.OfferingFields{Weekday: 4, OwnStart: "10:30", OwnEnd: "10:50"}}
	v.Grid.Offerings = append(v.Grid.Offerings, long, short)
	v.Plan.Enrolments = append(v.Plan.Enrolments, enrol("x1", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false), enrol("x2", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false))
	got, err := printouts.WeekPlan(newContext(i18n.DeCH), e, v)
	if err != nil {
		t.Fatal(err)
	}
	all := lines(got)
	flat := strings.Join(all, " ")
	for _, want := range []string{"Handarbeit", "10:30–10:50", "Kurz", "Ein sehr langer Titel eines Moduls über die Geschichte der Seefahrt und des Handels", "Zimmer 1 im Anbau · Simon Hunziker · Petra Lang · Ruth Ammann"} {
		if !strings.Contains(strings.ReplaceAll(flat, "  ", " "), want) {
			t.Errorf("the plan lacks %q", want)
		}
	}
	if pageCount(got) != 1 {
		t.Fatalf("%d pages", pageCount(got))
	}
}

// UJ-16.S29
func TestWeekOverview(t *testing.T) {
	e, _ := epoch2()
	var coachees []*epochsv1.Coachee
	var views []*epochsv1.GetCoacheePlanResponse
	for i, n := range []string{"Elin Bucher", "Finn Gerber", "Jonas Flury", "Lara Wenger", "Leo Keller", "Luca Bianchi", "Mael Wyss", "Mia Roth", "Nora Keller", "Tim Aebi"} {
		c := &epochsv1.Coachee{StudentId: fmt.Sprint(i), Name: n, ClassName: "OS 8", HasPlan: true, State: epochsv1.PlanState_PLAN_STATE_CONFIRMED,
			TotalTenths: 230, TargetMinTenths: 220, TargetMaxTenths: 240}
		v := nora()
		v.Name = n
		switch n {
		case "Nora Keller":
			c.State, c.TotalTenths, c.OpenDecisions = epochsv1.PlanState_PLAN_STATE_SUBMITTED, 205, 1
		case "Luca Bianchi":
			c.HasPlan, c.TotalTenths = false, 0
		case "Jonas Flury":
			c.State, c.TotalTenths, c.TargetMinTenths, c.TargetMaxTenths = epochsv1.PlanState_PLAN_STATE_DRAFT, 145, 160, 180
		}
		coachees, views = append(coachees, c), append(views, v)
	}
	got, err := printouts.WeekOverview(newContext(i18n.DeCH), e, "Lukas Meier", coachees, views)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "overview", got)
	all := lines(got)
	noCut(t, all)
	if pageCount(got) != 11 {
		t.Fatalf("%d pages, want the summary and ten plans", pageCount(got))
	}
	has(t, all, "Wochenübersicht Lukas Meier", "Coachees", "10", "Name", "Klasse", "Stand",
		"Eingereicht · 20,5 WS · Ziel 22–24 · 1 offen", "Bestätigt · 23 WS · Ziel 22–24", "Entwurf · 14,5 WS · Ziel 16–18", "Kein Plan · 0 WS · Ziel 22–24",
		"Seite 1 von 11", "Seite 11 von 11")
	for _, c := range coachees {
		if n := count(all, "Epochenplan "+c.Name); n != 1 {
			t.Errorf("the plan of %s is on %d pages", c.Name, n)
		}
	}
	// No coachees: only the summary page.
	doc, err := printouts.WeekOverview(newContext(i18n.En), e, "Lukas Meier", nil, nil)
	if err != nil || pageCount(doc) != 1 {
		t.Fatalf("%v %d", err, pageCount(doc))
	}
	// Another language reads its own states.
	doc, _ = printouts.WeekOverview(newContext(i18n.En), e, "Lukas Meier", coachees[:3], views[:3])
	has(t, lines(doc), "Confirmed · 23 WS · target 22–24", "Draft · 14.5 WS · target 16–18")
}

func offer(id, title, subject string, colour int32, weekday int32, start, end string) *epochsv1.Offering {
	return &epochsv1.Offering{Id: id, ModuleId: "m-" + id, ModuleTitle: title, SubjectName: subject, SubjectColour: colour, StartsAt: start, EndsAt: end, WorkloadTenths: 20,
		ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, Fields: &epochsv1.OfferingFields{Weekday: weekday, FirstWindow: 1, LastWindow: 1}}
}

// UJ-15.S34 UJ-15.E23
func TestCatalogue(t *testing.T) {
	e, _ := epoch2()
	kochen := offer("1", "Kochen", "Hauswirtschaft", 4, 2, "13:30", "15:45")
	kochen.Fields.MaxParticipants, kochen.Enrolled, kochen.RoomName = 8, 5, "Küche"
	kochen.TeacherNames = []string{"Ruth Ammann"}
	holz3 := offer("2", "Holzwerkstatt III", "Werken", 2, 4, "13:45", "15:15")
	holz3.Fields.OwnStart, holz3.Fields.OwnEnd, holz3.Fields.MaxParticipants, holz3.Requested = "13:45", "15:15", 6, 2
	lauf := offer("3", "Lauftreff", "Sport", 0, 4, "16:00", "16:45")
	lauf.Fields.OwnStart, lauf.Fields.OwnEnd = "16:00", "16:45"
	lesen := offer("4", "Lesenacht", "", 0, 0, "", "")
	lesen.Fields.NoFixedTime, lesen.WorkloadTenths = true, 0
	garten := offer("5", "Ärzte ohne Grenzen", "Hauswirtschaft", 4, 3, "08:15", "09:45")
	garten.TypeLabel, garten.Fields.GroupLabel = "Werkstatt", "G2"
	zeit := offer("6", "Zeichnen", "Werken", 2, 5, "10:00", "11:00")
	list := []*epochsv1.Offering{lesen, lauf, kochen, holz3, garten, zeit}
	long := strings.Repeat("Wir bauen, sägen, schleifen und ölen ein Möbelstück aus Massivholz und lernen dabei die Werkzeuge kennen. ", 60)
	texts := map[string]printouts.Texts{
		"m-1": {Description: "Kochen für alle: Menüs planen, einkaufen, zubereiten.", Goals: []string{"Ich kann ein Menü planen.", "Ich kann sicher schneiden."}},
		"m-2": {Description: long, Goals: []string{"Ich kann eine Holzverbindung herstellen."}},
		"m-5": {Description: "Äpfel, Öl und Übung."},
	}
	got, err := printouts.Catalogue(newContext(i18n.DeCH), e, list, texts)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "catalogue", got)
	all := lines(got)
	noCut(t, all)
	has(t, all, "Modulkatalog", "Spiel-Schule", "Epoche", "Epoche 2 · 26.10.–18.12.2026",
		"Kochen: 3 von 8 frei", "Holzwerkstatt III: 4 von 6 frei", "Hauswirtschaft", "Werken", "Sport", "Ohne Fach",
		"Treffpunkt · 2 WS · Di 13:30–15:45 · Küche · Ruth Ammann", "Treffpunkt · 2 WS · Do 13:45–15:15 · eigene Zeit", "Treffpunkt · 2 WS · Do 16:00–16:45 · eigene Zeit",
		"Treffpunkt · Ohne feste Zeit", "Werkstatt · 2 WS · Mi 08:15–09:45", "Äpfel, Öl und Übung.", "Lernziele: Ich kann ein Menü planen.; Ich kann sicher schneiden.",
		"Ärzte ohne Grenzen · G2")
	// Grouped by subject, sorted by title within it, the offerings without a subject last.
	order := func(want ...string) {
		t.Helper()
		at := -1
		for _, w := range want {
			i := indexOf(all, w)
			if i < 0 || i < at {
				t.Fatalf("%q is out of order (%d after %d)", w, i, at)
			}
			at = i
		}
	}
	order("Hauswirtschaft", "Ärzte ohne Grenzen · G2", "Kochen: 3 von 8 frei", "Sport", "Lauftreff", "Werken", "Holzwerkstatt III: 4 von 6 frei", "Zeichnen", "Ohne Fach", "Lesenacht")
	// The long description is complete and the catalogue goes on to a second page.
	if pageCount(got) < 2 {
		t.Errorf("%d pages", pageCount(got))
	}
	joined := strings.Join(all, " ")
	if !strings.Contains(joined, strings.TrimSpace(long)) {
		t.Error("the description is not complete")
	}
	// A student's own personal offering is just another entry; an empty list has the header only.
	doc, err := printouts.Catalogue(newContext(i18n.En), e, nil, nil)
	if err != nil || pageCount(doc) != 1 {
		t.Fatalf("%v %d", err, pageCount(doc))
	}
	has(t, lines(doc), "Module catalogue", "Epoch 2 · 26.10.–18.12.2026")
}

func indexOf(all []string, want string) int {
	for i, l := range all {
		if l == want {
			return i
		}
	}
	return -1
}

func TestTintAndAccent(t *testing.T) {
	// The frame of another grid follows the accent hue of the theme.
	if d, a := printouts.OtherGrid(""), printouts.OtherGrid("--sk-ah: 70;"); d != a || a == printouts.OtherGrid("--sk-ah:200;") {
		t.Errorf("the frame does not follow the theme: %v %v", d, a)
	}
	if _, ok := printouts.Tint(0); ok {
		t.Error("no colour is neutral")
	}
	if _, ok := printouts.Tint(13); ok {
		t.Error("a colour past the palette is neutral")
	}
	seen := map[[3]int]bool{}
	for c := int32(1); c <= 12; c++ {
		tint, ok := printouts.Tint(c)
		if !ok || tint.R < 0.5 || tint.G < 0.5 || tint.B < 0.5 {
			t.Errorf("colour %d: %v %v", c, tint, ok)
		}
		seen[[3]int{int(tint.R * 255), int(tint.G * 255), int(tint.B * 255)}] = true
	}
	if len(seen) != 12 {
		t.Errorf("%d different colours of 12", len(seen))
	}
	if a, d := printouts.Accent("--sk-h: 30; --sk-c: 0.15"), printouts.Accent(""); a == d {
		t.Error("the theme does not change the accent")
	}
	if printouts.Initials(settings.School{ShortName: "spiel schule extra"}) != "SS" || printouts.Initials(settings.School{}) != "" {
		t.Error("initials")
	}
}
