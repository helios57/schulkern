package pdf_test

import (
	"bytes"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// A picture goes into the document once, every page that shows it names it, and the letters outside Windows-1252 keep their faces.
func TestPicture_onceForAllPages(t *testing.T) {
	a, b := &pdf.Picture{JPEG: []byte("JPEG-A"), Width: 4, Height: 2}, &pdf.Picture{JPEG: []byte("JPEG-B"), Width: 1, Height: 1}
	one, two, none := pdf.NewPage(), pdf.NewPage(), pdf.NewPage()
	one.Picture(a, 10, 20, 40, 20)
	one.Picture(a, 10, 60, 40, 20)
	two.Text(false, 10, 40, 700, "Đorđe")
	two.Picture(b, 0, 0, 5, 5)
	two.Picture(a, 0, 0, 5, 5)
	none.Text(false, 10, 40, 700, "x")
	plain := pdftest.Plain(pdf.ComposeAbout([]*pdf.Page{one, two, none}, pdf.About{Title: "T", Language: "de-CH"}))
	for text, n := range map[string]int{"JPEG-A": 1, "JPEG-B": 1, "/Filter /DCTDecode": 2, "/P1 Do": 3, "/P2 Do": 1,
		"/XObject << /P1 13 0 R >>": 1, "/XObject << /P1 14 0 R /P2 13 0 R >>": 1, "13 0 obj\n<< /Type /XObject /Subtype /Image /Width 4": 1, "11 0 obj\n<< /Type /Font": 1} {
		if got := bytes.Count(plain, []byte(text)); got != n {
			t.Errorf("%q stands there %d times, want %d", text, got, n)
		}
	}
}
