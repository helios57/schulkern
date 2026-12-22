package printouts_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// crest is a shaded logo of 1024 pixels with a detailed middle, close to the 200 KB a school may upload.
func crest(t *testing.T) []byte {
	t.Helper()
	const side = 1024
	var best []byte
	for middle := 100; ; middle += 20 {
		dice := rand.New(rand.NewPCG(1, 2))
		img := image.NewNRGBA(image.Rect(0, 0, side, side))
		for y := range side {
			for x := range side {
				d := math.Hypot(float64(x-side/2), float64(y-side/2)) / (side / 2)
				if d >= 1 {
					continue
				}
				v := uint8(40 + 160*(1-d))
				if max(x-side/2, side/2-x, y-side/2, side/2-y) < middle/2 {
					v = uint8(dice.IntN(256))
				}
				img.SetNRGBA(x, y, color.NRGBA{R: v, G: v / 2, B: 255 - v, A: 255})
			}
		}
		var file bytes.Buffer
		if err := png.Encode(&file, img); err != nil {
			t.Fatal(err)
		}
		if file.Len() > 200<<10 {
			return best
		}
		best = file.Bytes()
	}
}

// A logo the studio accepts never makes a printout too large to answer (240 KB): the week overview of a coach with 20 students is
// the largest one.
func TestLogo_theLargestPrintoutStaysAnswerable(t *testing.T) {
	file, err := settings.CleanLogo(crest(t))
	if err != nil || len(file) < 100<<10 {
		t.Fatalf("a logo of %d KB: %v", len(file)>>10, err)
	}
	logo, err := png.Decode(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	e, _ := epoch2()
	var coachees []*epochsv1.Coachee
	var views []*epochsv1.GetCoacheePlanResponse
	for i := range 20 {
		v := nora()
		v.Name = fmt.Sprintf("Kind %d", i+1)
		coachees = append(coachees, &epochsv1.Coachee{StudentId: fmt.Sprint(i), Name: v.Name, ClassName: "OS 8", HasPlan: true})
		views = append(views, v)
	}
	c := newContext(i18n.DeCH)
	c.Logo = logo
	doc, err := printouts.WeekOverview(c, e, "Lukas Meier", coachees, views)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(doc, []byte("/L1 Do Q")) || pageCount(doc) != 21 {
		t.Errorf("%d pages, or no logo", pageCount(doc))
	}
	if len(doc) > 240<<10 {
		t.Errorf("the overview has %d KB", len(doc)>>10)
	}
}
