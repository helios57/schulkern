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
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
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

// noise is a logo of 200 KB that no compression makes smaller: in a document it takes all the room a logo may have.
func noise(t *testing.T) []byte {
	t.Helper()
	dice := rand.New(rand.NewPCG(3, 4))
	img := image.NewNRGBA(image.Rect(0, 0, 260, 260))
	for i := range img.Pix {
		img.Pix[i] = uint8(dice.IntN(256))
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// A logo the studio accepts never makes a printout too large to answer (240 KB). The week overview is the largest one, here of a
// coach with 40 students, twice a class; without compressed pages it would have about 270 KB before the logo.
func TestLogo_theLargestPrintoutStaysAnswerable(t *testing.T) {
	e, _ := epoch2()
	var coachees []*epochsv1.Coachee
	var views []*epochsv1.GetCoacheePlanResponse
	for i := range 40 {
		v := nora()
		v.Name = fmt.Sprintf("Kind %d", i+1)
		coachees = append(coachees, &epochsv1.Coachee{StudentId: fmt.Sprint(i), Name: v.Name, ClassName: "OS 8", HasPlan: true})
		views = append(views, v)
	}
	for name, uploaded := range map[string][]byte{"a detailed crest": crest(t), "a logo at the cap": noise(t)} {
		file, err := settings.CleanLogo(uploaded)
		if err != nil || len(file) < 100<<10 {
			t.Fatalf("%s: %d KB, %v", name, len(file)>>10, err)
		}
		c := newContext(i18n.DeCH)
		if c.Logo, err = png.Decode(bytes.NewReader(file)); err != nil {
			t.Fatal(err)
		}
		doc, err := printouts.WeekOverview(c, e, "Lukas Meier", coachees, views)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(pdftest.Plain(doc), []byte("/L1 Do Q")) || pageCount(doc) != 42 {
			t.Errorf("%s: %d pages, or no logo", name, pageCount(doc))
		}
		if len(doc) > 240<<10 {
			t.Errorf("%s: the overview has %d KB", name, len(doc)>>10)
		}
		t.Logf("%s: %d KB, %d KB with plain pages", name, len(doc)>>10, len(pdftest.Plain(doc))>>10)
	}
}
