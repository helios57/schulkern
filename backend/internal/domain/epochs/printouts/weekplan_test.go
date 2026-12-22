package printouts_test

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The week plan as a reader sees it: the place of each line and the colour under it, not only the text.

var setAt = regexp.MustCompile(`BT /(F[12]) ([0-9.]+) Tf ([0-9.]+) ([0-9.]+) Td (\((?:\.|[^\)])*\)) Tj ET`)

// placedText is one line of text with its baseline.
type placedText struct {
	x, y, size, width float64
	text              string
}

func number(t *testing.T, s string) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// texts lists the lines of a one-page document with their places.
func texts(t *testing.T, doc []byte) []placedText {
	t.Helper()
	var out []placedText
	for _, m := range setAt.FindAllSubmatch(doc, -1) {
		s := lines(append(append([]byte{}, m[5]...), []byte(" Tj")...))[0]
		size := number(t, string(m[2]))
		out = append(out, placedText{x: number(t, string(m[3])), y: number(t, string(m[4])), size: size, width: pdf.Width(s, size), text: s})
	}
	return out
}

// noOverlap fails for two lines that stand on each other.
func noOverlap(t *testing.T, all []placedText) {
	t.Helper()
	for i, a := range all {
		for _, b := range all[i+1:] {
			if dy := a.y - b.y; dy < 0.8*min(a.size, b.size) && -dy < 0.8*min(a.size, b.size) && a.x < b.x+b.width && b.x < a.x+a.width {
				t.Errorf("%q (%.1f, %.1f) stands on %q (%.1f, %.1f)", a.text, a.x, a.y, b.text, b.x, b.y)
			}
		}
	}
}

// lineOf is the first line with the text at the size.
func lineOf(t *testing.T, all []placedText, size float64, text string) placedText {
	t.Helper()
	for _, l := range all {
		if l.text == text && l.size == size {
			return l
		}
	}
	t.Fatalf("the PDF lacks the line %q", text)
	return placedText{}
}

// fillOf is the operator that paints a colour of the palette.
func fillOf(t *testing.T, colour int32) []byte {
	t.Helper()
	c, ok := printouts.Tint(colour)
	if !ok {
		t.Fatalf("no colour %d", colour)
	}
	return []byte(fmt.Sprintf("%.3f %.3f %.3f rg", c.R, c.G, c.B))
}

// UJ-15.S31 UJ-16.S29: every module carries the colour the planner shows, the Art's also without a label of its own, and its text
// begins one line under the time of the window; nothing stands on anything else.
func TestWeekPlan_coloursAndTimes(t *testing.T) {
	e, _ := epoch2()
	v := nora()
	// Two overlapping modules in one window: two lanes, each under the time.
	v.Grid.Offerings = append(v.Grid.Offerings, &epochsv1.Offering{Id: "o11", ModuleTitle: "Chor", StartsAt: "14:30", EndsAt: "15:45",
		ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, Fields: &epochsv1.OfferingFields{Weekday: 2, FirstWindow: 5, LastWindow: 5}})
	v.Plan.Enrolments = append(v.Plan.Enrolments, enrol("o11", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_PENDING, false))
	render := func() []byte {
		t.Helper()
		got, err := printouts.WeekPlan(newContext(i18n.DeCH), e, v)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := render()
	all := texts(t, got)
	noOverlap(t, all)
	// Monday's window is the first one: its time is set at 6 points, the text of the module at 7.
	time, title := lineOf(t, all, 6, "08:15–09:45"), lineOf(t, all, 7, "Mathematik:")
	if title.x != time.x || time.y-title.y < 8 {
		t.Errorf("the title (%.1f, %.1f) does not stand a line under the time (%.1f, %.1f)", title.x, title.y, time.x, time.y)
	}
	// The time is set after the colour, so it is not painted over.
	small := []byte(fmt.Sprintf("BT /F1 6 Tf %s %s Td %s", strconv.FormatFloat(time.x, 'f', -1, 64), strconv.FormatFloat(time.y, 'f', -1, 64), pdf.Literal("08:15–09:45")))
	if paint, set := bytes.Index(got, fillOf(t, 7)), bytes.Index(got, small); paint < 0 || set < paint {
		t.Error("the colour covers the time of the window")
	}

	// An Art without a label of its own still gives its colour, over the subject's; a self module takes its Art's.
	if bytes.Contains(got, fillOf(t, 9)) || bytes.Contains(got, fillOf(t, 4)) {
		t.Fatal("the colours of the test are taken")
	}
	v.Grid.Offerings[1].TypeColour = 9
	v.Plan.SelfModules[1].TypeColour, v.Plan.SelfModules[1].TypeLabel = 4, "Werkbank"
	got = render()
	if !bytes.Contains(got, fillOf(t, 9)) || bytes.Contains(got, fillOf(t, 7)) {
		t.Error("the colour of an Art without a label does not replace the subject's")
	}
	if !bytes.Contains(got, fillOf(t, 4)) || !strings.Contains(strings.Join(lines(got), "\n"), "Werkbank · 1 WS") {
		t.Error("the self module lacks its Art's colour or label")
	}
}

// UJ-15.S61: what overlaps no window of her grid stands in a line of its own at its real time, between the windows and after them;
// an extra window for an offering she only sees is not printed.
func TestWeekPlan_extraWindows(t *testing.T) {
	e, _ := epoch2()
	v := nora()
	v.StudentId = "s1"
	own := func(id, title string, weekday int32, start, end string) *epochsv1.Offering {
		return &epochsv1.Offering{Id: id, ModuleTitle: title, StartsAt: start, EndsAt: end, ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
			Fields: &epochsv1.OfferingFields{Weekday: weekday, OwnStart: start, OwnEnd: end}}
	}
	lunch := own("x1", "Mittagstisch", 2, "12:15", "13:30")
	lunch.OtherGrid, lunch.GridName, lunch.TypeColour = true, "Mittelstufe Lernwil", 4
	v.Grid.Offerings = append(v.Grid.Offerings, lunch, own("x2", "Schach", 1, "12:00", "13:00"))
	v.Plan.Enrolments = append(v.Plan.Enrolments, enrol("x1", epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false))
	v.Plan.SelfModules = append(v.Plan.SelfModules, &epochsv1.SelfModule{State: epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED, StartsAt: "12:30", EndsAt: "13:15",
		Fields: &epochsv1.SelfModuleFields{Title: "Kurzfilm", WorkloadTenths: 10, Weekday: 5, Window: 9}})
	// The lines W1, W2, W3, the extra one, W4, W5 and the extra one of the evening.
	for _, w := range v.Grid.Windows {
		if w.Position > 3 {
			w.Row++
		}
	}
	v.Grid.ExtraWindows = []*epochsv1.GridWindow{{Weekday: 1, Row: 4, StartsAt: "12:00", EndsAt: "13:00"}, {Weekday: 2, Row: 4, StartsAt: "12:15", EndsAt: "13:30"},
		{Weekday: 4, Row: 7, StartsAt: "16:00", EndsAt: "16:45"}, {Weekday: 5, Row: 4, StartsAt: "12:30", EndsAt: "13:15"}, {Weekday: 1, Row: 7, StartsAt: "16:00", EndsAt: "16:30"}}
	c := newContext(i18n.DeCH)
	coach := &epochsv1.CoachingAppointment{CoachName: "Lukas Meier", Weekday: 1, StartsAt: "16:00", EndsAt: "16:30", Repeat: epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY}
	beside := &epochsv1.CoachingAppointment{CoachName: "Lukas Meier", Weekday: 3, StartsAt: "11:15", EndsAt: "11:30", Repeat: epochsv1.CoachingRepeat_COACHING_REPEAT_WEEKLY}
	c.Coaching = map[string][]*epochsv1.CoachingAppointment{"s1": {coach, beside}}
	got, err := printouts.WeekPlan(c, e, v)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "weekplan-extra", got)
	all := texts(t, got)
	noOverlap(t, all)
	y := func(size float64, text string) float64 { t.Helper(); return lineOf(t, all, size, text).y }
	if !(y(7, "W3") > y(6, "12:15–13:30") && y(6, "12:15–13:30") > y(7, "Mittagstisch") && y(7, "Mittagstisch") > y(7, "W4") && y(7, "W5") > y(6, "16:00–16:45")) {
		t.Error("the extra windows do not stand between the windows of the grid by their time")
	}
	if y(6, "12:30–13:15") != y(6, "12:15–13:30") || y(6, "16:00–16:30") != y(6, "16:00–16:45") {
		t.Error("the extra windows of two weekdays between the same windows do not share a line")
	}
	text := strings.Join(lines(got), "\n")
	for _, no := range []string{"12:00–13:00", "Schach", "W6", "W7", "• Lauftreff", "• Mittagstisch", "• Kurzfilm", "• Coaching"} {
		if strings.Contains(text, no) {
			t.Errorf("the plan shows %q", no)
		}
	}
	// UJ-15.S62: the offering of another grid keeps its colour and carries the frame and the name of its grid; no other module does.
	c4 := printouts.OtherGrid(c.ThemeCSS)
	frame := []byte(fmt.Sprintf("%.3f %.3f %.3f RG 1.5 w", c4.R, c4.G, c4.B))
	if bytes.Count(got, frame) != 1 || !bytes.Contains(got, fillOf(t, 4)) || strings.Count(text, "Mittelstufe Lernwil") != 1 {
		t.Errorf("%d frames", bytes.Count(got, frame))
	}
	if !strings.Contains(text, "11:15–11:30") {
		t.Error("the appointment beside the fixed block is missing")
	}
}

// UJ-15.S31, UJ-16.S29: a week that does not fit one page continues on the next: no row is split, nothing stands on the footer, and what
// has no fixed time follows the grid.
func TestWeekPlan_twoPages(t *testing.T) {
	e, _ := epoch2()
	v := nora()
	add := func(id string, weekday, first, last int32) {
		o := &epochsv1.Offering{Id: id, ModuleTitle: "Ein sehr langer Titel eines Moduls über die Geschichte der Seefahrt und des Handels", StartsAt: "08:15", EndsAt: "09:45",
			RoomName: "Zimmer 1 im Anbau hinter dem Schulhaus", TeacherNames: []string{"Simon Hunziker", "Petra Lang", "Ruth Ammann"}, WorkloadTenths: 10,
			ModuleKind: epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS, Fields: &epochsv1.OfferingFields{Weekday: weekday, FirstWindow: first, LastWindow: last}}
		if weekday == 0 {
			o.ModuleTitle, o.StartsAt, o.EndsAt, o.Fields.NoFixedTime = "Lesen "+id, "", "", true
		}
		v.Grid.Offerings = append(v.Grid.Offerings, o)
		v.Plan.Enrolments = append(v.Plan.Enrolments, enrol(id, epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED, false))
	}
	// Three lanes of long texts on Friday, the last one over two windows.
	for i, w := range []int32{1, 1, 1, 2, 2, 2, 4, 4} {
		add(fmt.Sprintf("long%d", i), 5, w, w)
	}
	add("double", 5, 4, 5)
	// Four extra windows of the evening: the grid itself goes over the page.
	for i, w := range []*epochsv1.GridWindow{{StartsAt: "17:00", EndsAt: "17:30"}, {StartsAt: "17:30", EndsAt: "18:00"}, {StartsAt: "18:00", EndsAt: "18:30"}, {StartsAt: "18:30", EndsAt: "19:00"}} {
		w.Weekday, w.Row = 5, int32(7+i)
		v.Grid.ExtraWindows = append(v.Grid.ExtraWindows, w)
		add(fmt.Sprintf("late%d", i), 5, 0, 0)
		o := v.Grid.Offerings[len(v.Grid.Offerings)-1]
		o.StartsAt, o.EndsAt, o.Fields.OwnStart, o.Fields.OwnEnd = w.StartsAt, w.EndsAt, w.StartsAt, w.EndsAt
	}
	for i := range 12 {
		add(fmt.Sprintf("free%d", i), 0, 0, 0)
	}
	got, err := printouts.WeekPlan(newContext(i18n.DeCH), e, v)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "weekplan-pages", got)
	pages := regexp.MustCompile(`(?s)stream\n(.*?)endstream`).FindAllSubmatch(got, -1)
	if len(pages) != 2 || pageCount(got) != 2 {
		t.Fatalf("%d pages, want 2", pageCount(got))
	}
	for i, page := range pages {
		all := texts(t, page[1])
		noOverlap(t, all)
		for _, l := range all {
			if l.y < 46 && l.y != 24 {
				t.Errorf("page %d: %q stands on the footer (%.1f)", i+1, l.text, l.y)
			}
		}
		lineOf(t, all, 8, fmt.Sprintf("Seite %d von 2", i+1))
		lineOf(t, all, 8, "Mo")
	}
	if last := texts(t, pages[1][1]); lineOf(t, last, 6, "18:30–19:00").y < lineOf(t, last, 9, "Ohne feste Zeit").y {
		t.Error("the list does not follow the last row")
	}
	if n := count(lines(got), "Ohne feste Zeit"); n != 1 {
		t.Errorf("the heading of the list stands %d times", n)
	}
	for i := range 12 {
		if !strings.Contains(strings.Join(lines(got), "\n"), fmt.Sprintf("Lesen free%d ", i)) {
			t.Errorf("free%d is missing", i)
		}
	}
}
