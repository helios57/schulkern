package texts_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/texts"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// plain writes a formatted text as one line per block: "• " for a point, <> around what is bold.
func plain(t *commonv1.FormattedText) string {
	out := t.GetTitle()
	for _, b := range t.GetBlocks() {
		out += "|"
		if b.Bullet {
			out += "• "
		}
		for _, r := range b.Runs {
			if r.Bold {
				out += "<" + r.Text + ">"
			} else {
				out += r.Text
			}
		}
	}
	return out
}

func TestFormat(t *testing.T) {
	values := map[string]string{"Schule": "**Spiel-Schule**", "Prozent": "60"}
	for body, want := range map[string]string{
		"Eins.\n\nZwei.":                       "T|Eins.|Zwei.",
		"Vor **fett** nach.":                   "T|Vor <fett> nach.",
		"- eins\n- **zwei**\nEnde":             "T|• eins|• <zwei>|Ende",
		"An der {Schule}: {Prozent} %, {Neu}.": "T|An der **Spiel-Schule**: 60 %, {Neu}.",
		"2 ** 3 und **offen":                   "T|2 ** 3 und **offen",
		"<b>x</b>":                             "T|<b>x</b>",
	} {
		if got := plain(texts.Format(" T ", body, values)); got != want {
			t.Errorf("%q: %q, want %q", body, got, want)
		}
	}
	if texts.Format("Titel", " \n\n", nil) != nil {
		t.Error("a text without a word has a box")
	}
	if texts.Box(nil) != nil {
		t.Error("nothing has a box")
	}
}

func TestUsed(t *testing.T) {
	words := []string{"Schule", "Prozent"}
	got, err := texts.Used(words, "{Schule} {Prozent}", "{Schule}")
	if err != nil || strings.Join(got, ",") != "Schule,Prozent" {
		t.Errorf("%v %v", got, err)
	}
	if _, err = texts.Used(words, "{schule}"); status.Convert(err).Message() != "placeholder:schule" {
		t.Error(err)
	}
}

// The box stays on one page when it fits on one, and a text longer than a page goes on with a frame of its own.
func TestBox(t *testing.T) {
	draw := func(body string, y float64) (pages []*pdf.Page, end float64) {
		b := texts.Box(texts.Format("Erklärungen", body, nil))
		pages = []*pdf.Page{pdf.NewPage()}
		end = b.Draw(pages[0], pdf.Margin, y, 400, 50, func() (*pdf.Page, float64) {
			pages = append(pages, pdf.NewPage())
			return pages[len(pages)-1], 800
		})
		return pages, end
	}
	short := "Ein **wichtiger** Satz, der über mehr als eine Zeile geht, weil er lang genug ist, damit die Breite des Kastens nicht reicht.\n- ein Punkt\n- noch einer"
	pages, end := draw(short, 700)
	if len(pages) != 1 || end >= 700-40 || end < 600 {
		t.Errorf("%d pages, ends at %.0f", len(pages), end)
	}
	if text := string(pdftest.Plain(pdf.Compose(pages))); !strings.Contains(text, "(wichtiger") || !strings.Contains(text, "(Erkl") {
		t.Error("a word is missing")
	}
	if pages, _ = draw(short, 80); len(pages) != 2 {
		t.Errorf("without room it takes %d pages", len(pages))
	}
	if pages, _ = draw(strings.Repeat("Zeile\n", 200), 700); len(pages) < 4 {
		t.Errorf("a long text takes %d pages", len(pages))
	}
	if pages, _ = draw(strings.Repeat("x", 600), 700); len(pages) != 1 {
		t.Errorf("a long word takes %d pages", len(pages))
	}
}
