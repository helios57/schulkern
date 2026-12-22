package pdf_test

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"io"
	"regexp"
	"strconv"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf"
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
	// Twice as wide as high: 30 by 15 points.
	if !bytes.Contains(doc, []byte("q 30 0 0 15 ")) || !bytes.Contains(doc, []byte("/L1 Do Q")) {
		t.Error("the logo is not drawn with its proportions")
	}
	if bytes.Contains(doc, pdf.Literal("SP")) {
		t.Error("the initials are drawn next to the logo")
	}
	streams := regexp.MustCompile(`(?s)/Width 4 /Height 2 /ColorSpace /(\w+) .*?/Length (\d+) >>\nstream\n`).FindAllSubmatchIndex(doc, -1)
	want := map[string][]byte{"DeviceRGB": {200, 10, 20}, "DeviceGray": {128}}
	for _, m := range streams {
		space := string(doc[m[2]:m[3]])
		n, _ := strconv.Atoi(string(doc[m[4]:m[5]]))
		r, err := zlib.NewReader(bytes.NewReader(doc[m[1] : m[1]+n]))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil || !bytes.HasPrefix(data, want[space]) {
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
	if doc := pdf.Compose([]*pdf.Page{page, pdf.NewPage()}); !bytes.Contains(doc, []byte("q 15 0 0 30 ")) || bytes.Count(doc, []byte("/XObject << /L1 9 0 R >>")) != 2 {
		t.Error("the composed document does not hold the logo")
	}
}
