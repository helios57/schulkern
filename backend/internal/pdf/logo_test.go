package pdf_test

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"io"
	"math/rand/v2"
	"regexp"
	"strconv"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The school's logo stands in the place of its initials, with its proportions and its transparency (slice 5A.1).
func TestLetterhead_theLogoReplacesTheInitials(t *testing.T) {
	logo := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	logo.Set(0, 0, color.NRGBA{R: 200, G: 10, B: 20, A: 128})
	table := pdf.Table{Title: "Liste", Columns: []pdf.Column{{Header: "Name", Weight: 1}}, Rows: [][]string{{"Nora"}},
		Letterhead: pdf.Letterhead{Mark: "SP", Logo: logo}}
	doc, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	doc = pdftest.Plain(doc)
	// Twice as wide as high: 30 by 15 points.
	if !bytes.Contains(doc, []byte("q 30 0 0 15 ")) || !bytes.Contains(doc, []byte("/L1 Do Q")) {
		t.Error("the logo is not drawn with its proportions")
	}
	if bytes.Contains(doc, pdf.Literal("SP")) {
		t.Error("the initials are drawn next to the logo")
	}
	streams := regexp.MustCompile(`(?s)/Width 4 /Height 2 /ColorSpace /(\w+) .*?/Length (\d+) >>\nstream\n`).FindAllSubmatchIndex(doc, -1)
	// The first byte of a line names its filter.
	want := map[string][]byte{"DeviceRGB": {200, 10, 20}, "DeviceGray": {128}}
	for _, m := range streams {
		space := string(doc[m[2]:m[3]])
		n, _ := strconv.Atoi(string(doc[m[4]:m[5]]))
		r, err := zlib.NewReader(bytes.NewReader(doc[m[1] : m[1]+n]))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil || len(data) == 0 || !bytes.HasPrefix(data[1:], want[space]) {
			t.Errorf("%s: %v, %v", space, data, err)
		}
		delete(want, space)
	}
	if len(want) != 0 {
		t.Errorf("missing pictures: %v", want)
	}
	// Pages composed into one document name the same logo; a high one fits too.
	high := image.NewNRGBA(image.Rect(0, 0, 2, 4))
	page := pdf.NewPage()
	page.Header("Plan", "", pdf.Letterhead{Mark: "SP", Logo: high})
	if doc := pdftest.Plain(pdf.Compose([]*pdf.Page{page, pdf.NewPage()})); !bytes.Contains(doc, []byte("q 15 0 0 30 ")) || bytes.Count(doc, []byte("/XObject << /L1 9 0 R >>")) != 2 {
		t.Error("the composed document does not hold the logo")
	}
}

// However detailed the logo is, it takes a small part of the 240 KB one answer holds. Noise is the worst case.
func TestLogo_neverFillsADocument(t *testing.T) {
	table := pdf.Table{Title: "Liste", Columns: []pdf.Column{{Header: "Name", Weight: 1}}, Rows: [][]string{{"Nora"}}, Letterhead: pdf.Letterhead{Mark: "SP"}}
	plain, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	dice := rand.New(rand.NewPCG(3, 4))
	noise := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	for i := range noise.Pix {
		noise.Pix[i] = uint8(dice.IntN(256))
	}
	table.Letterhead.Logo = noise
	doc, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	if grown := len(doc) - len(plain); grown > 65<<10 {
		t.Errorf("the logo adds %d KB", grown>>10)
	}
	// It is still a picture for a printer: at least 100 pixels on 30 points.
	if m := regexp.MustCompile(`/Width (\d+) /Height \d+ /ColorSpace /DeviceRGB`).FindSubmatch(doc); m == nil || len(m[1]) < 3 {
		t.Errorf("its width in the document: %q", m)
	}
}

// A new pixel is the mean of the opaque ones it covers: a transparent edge does not darken the colour next to it.
func TestLogo_aTransparentEdgeKeepsTheColour(t *testing.T) {
	logo := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := range 512 {
		for x := 0; x < 512; x += 2 {
			logo.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	table := pdf.Table{Title: "Liste", Columns: []pdf.Column{{Header: "Name", Weight: 1}}, Letterhead: pdf.Letterhead{Mark: "SP", Logo: logo}}
	doc, err := table.Render()
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)/Width 256 /Height 256 /ColorSpace /DeviceRGB .*?/Length (\d+) >>\nstream\n`).FindSubmatchIndex(doc)
	if m == nil {
		t.Fatal("no picture of 256 pixels")
	}
	n, _ := strconv.Atoi(string(doc[m[2]:m[3]]))
	r, err := zlib.NewReader(bytes.NewReader(doc[m[1] : m[1]+n]))
	if err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 4)
	if _, err := io.ReadFull(r, line); err != nil || !bytes.Equal(line[1:], []byte{200, 100, 50}) {
		t.Errorf("the first pixel: %v, %v", line[1:], err)
	}
}
