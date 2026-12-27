package pdf_test

import (
	"bytes"
	"image"
	"image/color"
	"regexp"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// Several letters become one document: every page in its order, and what they share stands in it once.
func TestMerge(t *testing.T) {
	logo := image.NewRGBA(image.Rect(0, 0, 40, 20))
	logo.Set(3, 3, color.Black)
	letter := func(names ...string) []byte {
		var pages []*pdf.Page
		for _, name := range names {
			p := pdf.NewPage()
			p.Header(name, "", pdf.Letterhead{Mark: "S", Logo: logo})
			p.Text(false, 11, 60, 200, "Žofia und "+name)
			pages = append(pages, p)
		}
		return pdf.ComposeAbout(pages, pdf.About{Title: names[0], Language: "de-CH"})
	}
	files := [][]byte{letter("Leo"), letter("Norah", "Norah, Seite 2"), letter("Mael")}
	got, err := pdf.Merge(files, pdf.About{Title: "Bestätigungen", Language: "de-CH"})
	if err != nil {
		t.Fatal(err)
	}
	plain := pdftest.Plain(got) // it panics for an offset or a length that is wrong
	at := 0
	for _, want := range []string{"Žofia und Leo", "Žofia und Norah", "Žofia und Norah, Seite 2", "Žofia und Mael"} {
		i := bytes.Index(plain[at:], pdf.Literal(want))
		if i < 0 {
			t.Fatalf("%q does not follow", want)
		}
		at += i + 1
	}
	if !bytes.Contains(plain, []byte("/Count 4")) || bytes.Count(plain, []byte("/Type /Page ")) != 4 {
		t.Error("there are not four pages")
	}
	for _, once := range []string{"/Subtype /Image", "/BaseFont /Helvetica ", "/Type /Catalog", "/Title "} {
		one := bytes.Count(pdftest.Plain(files[0]), []byte(once))
		if n := bytes.Count(plain, []byte(once)); n != one || n == 0 {
			t.Errorf("%s stands in it %d times, in one letter %d times", once, n, one)
		}
	}
	// Every reference names an object that is there.
	objects := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^(\d+) 0 obj$`).FindAllStringSubmatch(string(plain), -1) {
		objects[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`\b(\d+) 0 R\b`).FindAllStringSubmatch(string(plain), -1) {
		if !objects[m[1]] {
			t.Errorf("object %s is not there", m[1])
		}
	}
}

func TestMerge_refusesWhatIsNoDocument(t *testing.T) {
	good := string(pdf.Compose([]*pdf.Page{pdf.NewPage()}))
	for what, file := range map[string]string{
		"nothing":           "",
		"no table":          "%PDF-1.4\nstartxref\nx\n%%EOF",
		"a table outside":   "%PDF-1.4\nstartxref\n999\n%%EOF",
		"an empty table":    "xref\nstartxref\n0\n%%EOF",
		"a wrong offset":    regexp.MustCompile(`\d{10} 00000 n `).ReplaceAllString(good, "0000000003 00000 n "),
		"an offset outside": regexp.MustCompile(`\d{10} 00000 n `).ReplaceAllString(good, "9999999999 00000 n "),
		"no number":         regexp.MustCompile(`\d{10} 00000 n `).ReplaceAllString(good, "00000000xx 00000 n "),
		"bytes that moved":  strings.Replace(good, "/Kids [", "/Kids [99 0 R ", 1),
	} {
		if _, err := pdf.Merge([][]byte{[]byte(file)}, pdf.About{}); err == nil {
			t.Errorf("%s was merged", what)
		}
	}
	// A reference to an object that is not there, with the same length.
	if m := regexp.MustCompile(`/Contents (\d) 0 R`).FindStringSubmatchIndex(good); m != nil {
		broken := good[:m[2]] + "0" + good[m[3]:]
		if _, err := pdf.Merge([][]byte{[]byte(broken)}, pdf.About{}); err == nil {
			t.Error("a page without its content was merged")
		}
	}
	if _, err := pdf.Merge(nil, pdf.About{}); err == nil {
		t.Error("no document was merged")
	}
}
