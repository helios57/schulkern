package yearreport

import (
	"image"
	"strconv"
	"strings"
	"time"

	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The year report on paper (board YearReportPdf; REQ-CUST-ACAD-075, REQ-TECH-SYS-009): A4 portrait, the same header for every template, no title
// alone at the foot of a page.

// The words of a page besides the texts of the report, in its language.
var (
	wordDraft    = texts{"Entwurf", "Brouillon", "Bozza", "Draft"}
	wordDraftOf  = texts{"Entwurf vom {date}", "Brouillon du {date}", "Bozza del {date}", "Draft of {date}"}
	wordOf       = texts{"Fertig am {date}", "Terminé le {date}", "Concluso il {date}", "Finished on {date}"}
	wordReplaces = texts{"Version {n} vom {date}, ersetzt Version {m} vom {old}", "Version {n} du {date}, remplace la version {m} du {old}",
		"Versione {n} del {date}, sostituisce la versione {m} del {old}", "Version {n} of {date}, replaces version {m} of {old}"}
	wordCoach = texts{"Coach: {name}", "Coach : {name}", "Coach: {name}", "Coach: {name}"}
	wordPage  = texts{"Seite {n} von {m}", "Page {n} sur {m}", "Pagina {n} di {m}", "Page {n} of {m}"}
)

func day(t time.Time) string { return dayOf(t).Format("02.01.2006") }

func put(s string, pairs ...string) string { return strings.NewReplacer(pairs...).Replace(s) }

// footer is the line at the foot of a finished report; the number of a version stands there only when the family read another one before.
// The numbers are those of the family.
func footer(c *learningv1.StoredYearReport, v version, all []version) string {
	l := localeOf(c)
	out := put(wordOf.in(l), "{date}", day(v.finished))
	if old, ok := earlierRead(all, v.number); ok {
		out = put(wordReplaces.in(l), "{n}", strconv.Itoa(forFamily(all, old.number)+1), "{date}", day(v.finished), "{m}", strconv.Itoa(forFamily(all, old.number)), "{old}", day(old.finished))
	}
	if c.GetCoachName() != "" {
		out += " · " + put(wordCoach.in(l), "{name}", c.GetCoachName())
	}
	return out
}

// The sizes of a page in points.
const (
	bodySize    = 10.5
	bodyLead    = 15.0
	headSize    = 12.5
	subheadSize = 10.5
	foot        = 56.0 // the lowest line of a text
	textWidth   = pdf.PageWidth - 2*pdf.Margin
)

// sheet lays the lines of a report on pages.
type sheet struct {
	content   *learningv1.StoredYearReport
	logo      image.Image
	signature *pdf.Picture
	draft     bool
	pages     []*pdf.Page
	y         float64
}

func (s *sheet) page() *pdf.Page { return s.pages[len(s.pages)-1] }

// begin starts a page: the first one with the letterhead, the title and the school year, a later one with a line that names both.
func (s *sheet) begin() {
	c := s.content
	p := pdf.NewPage()
	if s.draft {
		p.Stamp(wordDraft.in(localeOf(c)))
	}
	year := yearLine(c)
	if len(s.pages) == 0 {
		a := c.GetAccent()
		lh := pdf.Letterhead{Mark: c.GetMark(), Logo: s.logo, Accent: pdf.RGB{R: float64(a>>16&255) / 255, G: float64(a>>8&255) / 255, B: float64(a&255) / 255}}
		s.y = p.Header(c.GetSchoolName(), "", lh)
		p.Line(pdf.Margin, s.y, pdf.PageWidth-pdf.Margin, s.y, 1)
		s.y -= 34
		for _, line := range pdf.Wrap(c.GetTitle(), textWidth, 18, true, 0) {
			p.Text(true, 18, pdf.Margin, s.y, line)
			s.y -= 22
		}
		p.Text(false, 11, pdf.Margin, s.y+4, year)
		s.y -= 22
	} else {
		s.y = pdf.PageHeight - pdf.Margin - 9
		p.TextIn(false, 9, pdf.Margin, s.y, 160, c.GetSchoolName())
		p.TextRight(false, 9, pdf.PageWidth-pdf.Margin, s.y, textWidth-170, c.GetTitle()+" · "+year)
		p.Line(pdf.Margin, s.y-6, pdf.PageWidth-pdf.Margin, s.y-6, 0.5)
		s.y -= 28
	}
	s.pages = append(s.pages, p)
}

// room begins a new page unless so many points are left.
func (s *sheet) room(points float64) {
	if s.y-points < foot {
		s.begin()
	}
}

func (s *sheet) write() {
	s.begin()
	for _, sec := range readText(s.content) {
		title := pdf.Wrap(sec.GetTitle(), textWidth, headSize, true, 0)
		if sec.GetTitle() == "" {
			title = nil
		}
		for i, p := range sec.GetParagraphs() {
			var head []string
			if p.GetHeading() != "" {
				head = pdf.Wrap(p.GetHeading(), textWidth, subheadSize, true, 0)
			}
			lines := pdf.Wrap(p.GetText(), textWidth, bodySize, false, 0)
			// The titles stand with the first two lines of their text, and the first line of a paragraph never stands alone at the foot.
			first := min(len(lines), 2)
			if len(lines) == 3 {
				first = 3 // two lines here and one on the next page would leave that one alone
			}
			need := float64(first+len(head)) * bodyLead
			if i == 0 {
				need += float64(len(title))*17 + 8
			}
			s.room(need)
			if i == 0 {
				s.y -= 8
				for _, line := range title {
					s.page().Text(true, headSize, pdf.Margin, s.y, line)
					s.y -= 17
				}
			}
			for _, line := range head {
				s.page().Text(true, subheadSize, pdf.Margin, s.y, line)
				s.y -= bodyLead
			}
			for j, line := range lines {
				if j > 0 && j == len(lines)-2 {
					s.room(2 * bodyLead) // the last line does not stand alone at the head of a page
				}
				s.room(bodyLead)
				s.page().Text(false, bodySize, pdf.Margin, s.y, line)
				s.y -= bodyLead
			}
			s.y -= 6
		}
	}
	s.end(s.content.GetEnd(), s.signature)
	s.overview(s.content.GetOverview())
}

// about is what the PDF says about itself: its title and the language of its texts.
func about(c *learningv1.StoredYearReport) pdf.About {
	return pdf.About{Title: c.GetTitle() + " " + c.GetYearName(), Language: c.GetLanguage()}
}

// yearLine is "Schuljahr 2026/27" in the language of the report.
func yearLine(c *learningv1.StoredYearReport) string {
	return languages[localeOf(c)].schoolYear + " " + c.GetYearName()
}

// drawPages draws a report with its footer; draft puts *Entwurf* across every page.
func drawPages(c *learningv1.StoredYearReport, logo image.Image, signature *pdf.Picture, draft bool, foot string) []*pdf.Page {
	s := &sheet{content: c, logo: logo, signature: signature, draft: draft}
	s.write()
	for i, p := range s.pages {
		p.Line(pdf.Margin, 36, pdf.PageWidth-pdf.Margin, 36, 0.5)
		p.Footer(pdf.Letterhead{Footer: foot, PageOf: wordPage.in(localeOf(c))}, i+1, len(s.pages))
	}
	return s.pages
}

// fileName is the name of the PDF: "jahresbericht-julia-widmer-2026-27.pdf" in the words of the report.
func fileName(title, yearName string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(pdf.Plain(title + " " + yearName)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
			b.WriteString("-")
		}
	}
	return strings.Trim(b.String(), "-") + ".pdf"
}
