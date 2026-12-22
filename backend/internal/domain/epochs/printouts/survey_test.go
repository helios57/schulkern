package printouts

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The printout of the results of a survey (slice 2H.1; UJ-19.S16): in the language of the reader, a text of the school without that
// language in the first one it has, long comments over several lines and pages, nothing cut.
func TestSurveyResults(t *testing.T) {
	literal := func(s string) []byte { return bytes.Trim(pdf.Literal(s), "()") }
	c := Context{Locale: i18n.En, School: settings.School{Name: "Spiel-Schule", ShortName: "Spiel-Schule"}, Now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	r := &epochsv1.GetSurveyResultsResponse{
		Survey: &epochsv1.SurveyResultsEntry{EpochNumber: 2, YearName: "2026/27"}, Asked: 52, Answered: 44,
		Questions: &epochsv1.SurveyQuestions{Offering: &epochsv1.SurveyText{De: "Wie war es?"}, ScaleLow: &epochsv1.SurveyText{De: "gar nicht", En: "not at all"}, ScaleHigh: &epochsv1.SurveyText{De: "sehr", En: "very"}},
		Offerings: []*epochsv1.OfferingResult{
			{Title: "Chor", TeacherNames: []string{"Miriam Hofer"}, Score: &epochsv1.SurveyScore{Distribution: make([]int32, 5)}},
			{Title: "Töpfern", TeacherNames: []string{"Ruth Ammann", "Lukas Meier"}, Score: &epochsv1.SurveyScore{Answers: 1, AverageHundredths: 400, Distribution: []int32{0, 0, 0, 1, 0}}},
		},
	}
	r.Offerings[1].OfferingId = "t"
	comments := map[string][]string{"": {"Kalt"}}
	for i := range 40 {
		comments["t"] = append(comments["t"], fmt.Sprintf("Anfang%d %s Ende%d", i, strings.Repeat("Ton und Glasur ", 30), i))
	}
	out := pdftest.Plain(SurveyResults(c, r, comments, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)))
	for _, text := range []string{"Survey on the offerings · Epoch 2", "14.12.2026–18.12.2026", "44 of 52 have answered", "1 = not at all · 5 = very", "Wie war es?", "0 answers",
		"1 answer · average 4.0", "5: 0 · 4: 1 · 3: 0 · 2: 0 · 1: 0", "Ruth Ammann, Lukas Meier", "Anfang0 ", "Ende39", "Surroundings", "– Kalt", "Page 3 of "} {
		if !bytes.Contains(out, literal(text)) {
			t.Errorf("the printout lacks %q", text)
		}
	}
	if bytes.Contains(out, literal("…")) {
		t.Error("a comment is cut")
	}
	for hundredths, want := range map[int32]string{450: "4,5", 400: "4,0", 425: "4,25", 433: "4,33"} {
		if got := (Context{Locale: i18n.DeCH}).Average(hundredths); got != want {
			t.Errorf("%d: %s, want %s", hundredths, got, want)
		}
	}
	if got := c.Text(&epochsv1.SurveyText{}); got != "" {
		t.Errorf("a text in no language: %q", got)
	}
}
