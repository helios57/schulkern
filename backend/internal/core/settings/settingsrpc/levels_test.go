package settingsrpc_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The tests of slice 1D.16 (UJ-17.S71, E46, S74, E52, S77; REQ-CUST-GOV-028): the school's levels and
// the own grade labels, saved whole by the school admin, audited, live, and nobody notified.

func levelsReq(levels []*corev1.Level, labels ...*corev1.GradeLabel) *corev1.SaveSchoolSettingsRequest {
	return &corev1.SaveSchoolSettingsRequest{IdempotencyKey: keys(), Section: &corev1.SaveSchoolSettingsRequest_Levels{
		Levels: &corev1.LevelList{Levels: levels, GradeLabels: labels}}}
}

func lv(name string, from, to int32) *corev1.Level {
	return &corev1.Level{Name: name, GradeFrom: from, GradeTo: to}
}

func summary(list []*corev1.Level) string {
	var parts []string
	for _, l := range list {
		parts = append(parts, l.GetName())
	}
	return strings.Join(parts, "|")
}

// The migration writes the four default levels and no grade label.
func TestLevels_defaults(t *testing.T) {
	s := newSite(t, "")
	got := s.get()
	if summary(got.GetLevels()) != "Spielgruppe|Kindergarten|Primarschule|Orientierungsschule" || len(got.GetGradeLabels()) != 0 {
		t.Fatalf("levels %v, labels %v", summary(got.GetLevels()), got.GetGradeLabels())
	}
	if l := got.GetLevels()[3]; l.GetGradeFrom() != 9 || l.GetGradeTo() != 12 {
		t.Fatalf("Orientierungsschule %v", l)
	}
}

// UJ-17.S71: split, rename, one audit row, live, nobody told; kept IDs for a renamed level.
func TestSaveLevels_splitAndRename(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	before := s.get().GetLevels()
	out, err := s.save(ctx, levelsReq([]*corev1.Level{
		{Id: before[0].GetId(), Name: before[0].GetName(), GradeFrom: 0, GradeTo: 0},
		{Id: before[1].GetId(), Name: "Kindergarten", GradeFrom: 1, GradeTo: 2},
		lv("Unterstufe", 3, 4), lv("Mittelstufe", 5, 8),
		{Id: before[3].GetId(), Name: "Oberstufe", GradeFrom: 9, GradeTo: 12},
	}))
	if err != nil {
		t.Fatal(err)
	}
	got := out.GetSettings().GetLevels()
	if summary(got) != "Spielgruppe|Kindergarten|Unterstufe|Mittelstufe|Oberstufe" || got[4].GetId() != before[3].GetId() {
		t.Fatalf("levels %v", summary(got))
	}
	if len(out.GetWithoutLevel()) != 0 {
		t.Fatalf("warning %v", out.GetWithoutLevel())
	}
	rows := s.listAudit()
	if len(rows) != 1 || rows[0][0] != "levels" {
		t.Fatalf("audit %v", rows)
	}
	s.noNotices(quiet)
	// The same list again changes nothing: no audit row.
	if _, err := s.save(ctx, levelsReq(got)); err != nil || len(s.listAudit()) != 1 {
		t.Fatalf("a save without a change: %v, %d rows", err, len(s.listAudit()))
	}
}

// UJ-17.E46: a level without Kindergarten is saved with the warning that counts the current students.
func TestSaveLevels_gradeWithoutLevelIsAWarning(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	before := s.get().GetLevels()
	lastRequest := s.fresh(levelsReq([]*corev1.Level{
		{Id: before[0].GetId(), Name: "Spielgruppe", GradeFrom: 0, GradeTo: 0},
		{Id: before[2].GetId(), Name: "Primarschule", GradeFrom: 3, GradeTo: 8},
		{Id: before[3].GetId(), Name: "Orientierungsschule", GradeFrom: 9, GradeTo: 12},
	}))
	out, err := s.svc.SaveSchoolSettings(ctx, lastRequest)
	if err != nil {
		t.Fatal(err)
	}
	want := s.count(`SELECT count(*) FROM student_enrollments WHERE active_period @> $1::date AND grade IN (1, 2)`, fixtureDay.Format("2006-01-02"))
	if want == 0 {
		t.Fatal("the seed has no student in the Kindergarten")
	}
	// The same key again is a replay: it answers the warning again, and writes nothing more.
	again, err := s.svc.SaveSchoolSettings(ctx, lastRequest)
	if err != nil || len(again.GetWithoutLevel()) != len(out.GetWithoutLevel()) || len(out.GetWithoutLevel()) == 0 {
		t.Fatalf("replay: %v, %v", again.GetWithoutLevel(), err)
	}
	var total int32
	for _, g := range out.GetWithoutLevel() {
		if g.GetGrade() != 1 && g.GetGrade() != 2 {
			t.Fatalf("grade %d without a level", g.GetGrade())
		}
		total += g.GetStudents()
	}
	if int(total) != want || summary(out.GetSettings().GetLevels()) != "Spielgruppe|Primarschule|Orientierungsschule" {
		t.Fatalf("%d of %d students, levels %v", total, want, summary(out.GetSettings().GetLevels()))
	}
}

// UJ-17.E46: overlap, empty and duplicate names are refused and nothing is saved; an unknown ID too.
func TestSaveLevels_refusals(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	first := s.get().GetLevels()[0].GetId()
	for want, list := range map[string][]*corev1.Level{
		"level_overlap:1:0:4": {lv("Unterstufe", 3, 4), lv("Mittelstufe", 4, 8)},
		"level_name:0":        {lv("", 3, 4)},
		"level_duplicate:1":   {lv("Stufe", 3, 4), lv("stufe", 5, 8)},
		"level_unknown:0":     {{Id: "00000000-0000-4000-8000-00000000abcd", Name: "X", GradeFrom: 0, GradeTo: 1}},
		"level_unknown:1":     {{Id: first, Name: "A", GradeFrom: 0, GradeTo: 0}, {Id: first, Name: "B", GradeFrom: 1, GradeTo: 1}}, // one level twice
	} {
		_, err := s.save(ctx, levelsReq(list))
		if want == "level_unknown:0" || want == "level_unknown:1" {
			if code(err) != codes.InvalidArgument {
				t.Fatalf("%s: %v", want, err)
			}
			continue
		}
		if code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Fatalf("%s: %v", want, err)
		}
	}
	if s.audits() != 0 || summary(s.get().GetLevels()) != "Spielgruppe|Kindergarten|Primarschule|Orientierungsschule" {
		t.Fatalf("a refused save changed something: %d audit rows", s.audits())
	}
}

// UJ-17.S74, S77, E52: own labels, saved whole; a swap and Standard in one save; the rules refuse.
func TestSaveGradeLabels_rulesAndSwap(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	levels := s.get().GetLevels()
	save := func(labels ...*corev1.GradeLabel) (*corev1.SaveSchoolSettingsResponse, error) {
		return s.save(ctx, levelsReq(levels, labels...))
	}
	gl := func(g int32, l string) *corev1.GradeLabel { return &corev1.GradeLabel{Grade: g, Label: l} }
	out, err := save(gl(9, "7. Klasse"), gl(10, "8. Klasse"), gl(11, "9. Klasse"))
	if err != nil || len(out.GetSettings().GetGradeLabels()) != 3 {
		t.Fatalf("S74: %v", err)
	}
	if rows := s.listAudit(); len(rows) != 1 || rows[0][0] != "grade_labels" {
		t.Fatalf("one audit row for the labels: %v", rows)
	}
	s.noNotices(quiet)
	for want, labels := range map[string][]*corev1.GradeLabel{
		"grade_label_empty:11":   {gl(9, "7. Klasse"), gl(10, "8. Klasse"), gl(11, "")},
		"grade_label_taken:11:7": {gl(9, "7. Klasse"), gl(10, "8. Klasse"), gl(11, "5. Klasse")},
	} {
		if _, err := save(labels...); code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Fatalf("%s: %v", want, err)
		}
	}
	// OS 9 for grade 9 is saved while grade 11 shows 9. Klasse; Standard on grade 11 alone is then refused.
	if _, err := save(gl(9, "OS 9"), gl(10, "8. Klasse"), gl(11, "9. Klasse")); err != nil {
		t.Fatal(err)
	}
	if _, err := save(gl(9, "OS 9"), gl(10, "8. Klasse")); code(err) != codes.InvalidArgument || status.Convert(err).Message() != "grade_label_taken:11:9" {
		t.Fatalf("Standard on 11: %v", err)
	}
	// Standard on both in one save is saved.
	out, err = save(gl(10, "8. Klasse"))
	if err != nil || len(out.GetSettings().GetGradeLabels()) != 1 {
		t.Fatalf("Standard on both: %v", err)
	}
	// A shift and a swap in one save.
	if _, err := save(gl(7, "6. Klasse"), gl(8, "5. Klasse")); err != nil {
		t.Fatalf("swap: %v", err)
	}
}
