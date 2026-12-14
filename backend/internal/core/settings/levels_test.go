package settings_test

import (
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// UJ-17.E46: ranges never overlap, a name is needed and unique ignoring case.
func TestCleanLevels_refusals(t *testing.T) {
	good := []settings.Level{{Name: "Unterstufe", From: 3, To: 4}, {Name: "Mittelstufe", From: 5, To: 8}}
	if got, err := settings.CleanLevels(good); err != nil || len(got) != 2 {
		t.Fatalf("a good list: %v %v", got, err)
	}
	for want, list := range map[string][]settings.Level{
		"level_overlap:1:0:4": {{Name: "Unterstufe", From: 3, To: 4}, {Name: "Mittelstufe", From: 4, To: 8}},
		"level_overlap:0:1:4": {{Name: "Mittelstufe", From: 4, To: 8}, {Name: "Unterstufe", From: 3, To: 4}}, // the later in grade order is named first
		"level_name:1":        {{Name: "Unterstufe", From: 3, To: 4}, {Name: "  ", From: 5, To: 8}},
		"level_name:0":        {{Name: strings.Repeat("x", 41), From: 3, To: 4}},
		"level_duplicate:1":   {{Name: "Stufe", From: 3, To: 4}, {Name: " stufe ", From: 5, To: 8}},
		"level_range:0":       {{Name: "A", From: 5, To: 4}},
		"level_range:1":       {{Name: "A", From: 0, To: 4}, {Name: "B", From: 5, To: 13}},
	} {
		if _, err := settings.CleanLevels(list); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// UJ-17.E52, REQ-CUST-GOV-028: the effective label of every grade is unique across the whole list.
func TestCleanGradeLabels_uniqueness(t *testing.T) {
	label := func(g int, l string) settings.GradeLabel { return settings.GradeLabel{Grade: g, Label: l} }
	ok := [][]settings.GradeLabel{
		nil,
		{label(9, "7. Klasse"), label(10, "8. Klasse"), label(11, "9. Klasse")}, // shifted over the built-in ones
		{label(7, "6. Klasse"), label(8, "5. Klasse")},                          // a swap in one save
		{label(9, "OS 9"), label(11, "9. Klasse")},                              // OS 9 is free once 11 shows another label
		{label(1, "Kindergarten")},                                              // its own label equal to the built-in one of 2
	}
	// The last entry of ok is a clash: an own Kindergarten on 1 meets the built-in one of 2.
	for i, list := range ok[:4] {
		if _, err := settings.CleanGradeLabels(list); err != nil {
			t.Errorf("good list %d: %v", i, err)
		}
	}
	for want, list := range map[string][]settings.GradeLabel{
		"grade_label_empty:11":   {label(11, "  ")},
		"grade_label_long:3":     {label(3, strings.Repeat("x", 31))},
		"grade_label_taken:11:7": {label(11, "5. Klasse")},
		"grade_label_taken:11:9": {label(9, "os 9")}, // grade 11 still built-in OS 9, ignoring case
		"grade_label_taken:2:1":  ok[4],              // not exempt: grade 1 is no longer built-in
		"grade_label_grade":      {label(13, "x")},
	} {
		if _, err := settings.CleanGradeLabels(list); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := settings.CleanGradeLabels([]settings.GradeLabel{label(3, "a"), label(3, "b")}); err == nil {
		t.Error("a grade named twice is refused")
	}
}

func TestBuiltinNamesAndLevelNames(t *testing.T) {
	want := map[int]string{0: "Spielgruppe", 1: "Kindergarten", 2: "Kindergarten", 3: "1. Klasse", 8: "6. Klasse", 9: "OS 7", 11: "OS 9", 12: "10. Schuljahr"}
	for g, name := range want {
		if got := settings.BuiltinName(g); got != name {
			t.Errorf("grade %d: %q, want %q", g, got, name)
		}
	}
	levels := []settings.Level{{Name: "Unterstufe", From: 3, To: 4}, {Name: "Mittelstufe", From: 5, To: 8}}
	if got := strings.Join(settings.LevelNames(levels, []int32{2, 3, 4}), "|"); got != "|Unterstufe" {
		t.Errorf("a class without a level for grade 2: %q", got)
	}
	if got := strings.Join(settings.LevelNames(levels, []int32{4, 5, 6}), "|"); got != "Unterstufe|Mittelstufe" {
		t.Errorf("a mixed class counts into several levels: %q", got)
	}
}
