package printouts

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The results of a survey for the school admin (slice 2H.1; REQ-CUST-ACAD-032; UJ-19.S16): the same sums and comments as the screen, in
// the order they are given, never a student or a time of an answer.

// surveySheet is the document being drawn: the page and the y below what is on it.
type surveySheet struct {
	c     Context
	pages []*pdf.Page
	y     float64
}

const (
	surveyWidth  = pdf.PageWidth - 2*marginX
	marginX      = 40.0
	surveyBottom = 48.0
)

// line writes one line; keep is the height that has to follow it on the same page.
func (s *surveySheet) line(bold bool, size, indent, keep float64, text string) {
	if s.y-size-keep < surveyBottom {
		s.pages = append(s.pages, pdf.NewPage())
		s.y = pdf.PageHeight - marginX
	}
	s.pages[len(s.pages)-1].TextIn(bold, size, marginX+indent, s.y-size, surveyWidth-indent, text)
	s.y -= size + 3.5
}

// wrapped writes a text over as many lines as it needs, each comment with a dash before its first line.
func (s *surveySheet) wrapped(size, indent float64, mark, text string) {
	for i, l := range pdf.Wrap(text, surveyWidth-indent-10, size, false, 0) {
		if i == 0 && mark != "" {
			l = mark + " " + l
		}
		in := indent
		if i > 0 && mark != "" {
			in += 8
		}
		s.line(false, size, in, 0, l)
	}
}

func (s *surveySheet) comments(list []string) {
	if len(list) == 0 {
		return
	}
	s.line(true, 8.5, 0, 12, s.c.t(i18n.SurveyComments, nil))
	for _, text := range list {
		s.wrapped(9, 0, "–", text)
	}
}

// Average writes hundredths with one decimal or two: "4,5", "4,0", "4,25" ("4.5" in English).
func (c Context) Average(hundredths int32) string {
	s := fmt.Sprintf("%d.%02d", hundredths/100, hundredths%100)
	s = strings.TrimSuffix(s, "0")
	if c.Locale == i18n.En {
		return s
	}
	return strings.Replace(s, ".", ",", 1)
}

// score is "10 Antworten · Durchschnitt 4,5" and "5: 6 · 4: 3 · 3: 1 · 2: 0 · 1: 0"; the second is empty without an answer.
func (c Context) score(x *epochsv1.SurveyScore) (sum, distribution string) {
	switch x.GetAnswers() {
	case 0:
		return c.t(i18n.SurveyNoAnswers, nil), ""
	case 1:
		sum = c.t(i18n.SurveyScoreOne, map[string]string{"average": c.Average(x.AverageHundredths)})
	default:
		sum = c.t(i18n.SurveyScore, map[string]string{"n": strconv.Itoa(int(x.Answers)), "average": c.Average(x.AverageHundredths)})
	}
	var parts []string
	for i := len(x.Distribution); i > 0; i-- {
		parts = append(parts, fmt.Sprintf("%d: %d", i, x.Distribution[i-1]))
	}
	return sum, strings.Join(parts, " · ")
}

// Text is a text of the school in the language of the reader, else the first language that has one.
func (c Context) Text(t *epochsv1.SurveyText) string {
	own := map[i18n.Locale]string{i18n.DeCH: t.GetDe(), i18n.FrCH: t.GetFr(), i18n.ItCH: t.GetIt(), i18n.En: t.GetEn()}
	for _, s := range []string{own[c.Locale], t.GetDe(), t.GetFr(), t.GetIt(), t.GetEn()} {
		if s != "" {
			return s
		}
	}
	return ""
}

// SurveyResults is the printout of the results the school admin reads. comments holds the comments by the ID of the offering or the coach, and
// those on the surroundings under "".
func SurveyResults(c Context, r *epochsv1.GetSurveyResultsResponse, comments map[string][]string, opens, closes time.Time) []byte {
	q := r.GetQuestions()
	coach := r.GetSurvey().GetKind() == epochsv1.SurveyKind_SURVEY_KIND_COACH
	low, high, key := q.GetScaleLow(), q.GetScaleHigh(), i18n.SurveyTitle
	if coach {
		low, high, key = q.GetAgreeLow(), q.GetAgreeHigh(), i18n.SurveyCoachTitle
	}
	lh := c.letterhead([]pdf.Fact{
		{Label: c.t(i18n.SurveyFactPeriod, nil), Value: Day(opens) + "–" + Day(closes)},
		{Label: c.t(i18n.SurveyFactAnswers, nil), Value: c.t(i18n.SurveyAsked, map[string]string{"n": strconv.Itoa(int(r.Answered)), "m": strconv.Itoa(int(r.Asked))})},
		{Label: c.t(i18n.SurveyFactScale, nil), Value: c.t(i18n.SurveyScaleLine, map[string]string{"low": c.Text(low), "high": c.Text(high)})},
	})
	s := &surveySheet{c: c, pages: []*pdf.Page{pdf.NewPage()}}
	title := c.t(key, map[string]string{"epoch": strconv.Itoa(int(r.GetSurvey().GetEpochNumber()))})
	s.y = s.pages[0].Header(title, c.School.Name+" · "+r.GetSurvey().GetYearName(), lh) - 4
	if text := c.Text(q.GetOffering()); text != "" && len(r.Offerings) > 0 {
		s.wrapped(10, 0, "", text)
		s.y -= 4
	}
	for _, o := range r.Offerings {
		s.line(true, 11, 0, 40, o.Title)
		sum, distribution := c.score(o.Score)
		s.line(false, 9, 0, 24, strings.Join(o.TeacherNames, ", "))
		s.line(false, 9, 0, 12, sum)
		if distribution != "" {
			s.line(false, 9, 0, 0, distribution)
		}
		s.comments(comments[o.OfferingId])
		s.y -= 8
	}
	for _, x := range r.Coaches {
		s.line(true, 11, 0, 60, x.CoachName)
		s.line(false, 9, 0, 40, c.t(i18n.SurveyAsked, map[string]string{"n": strconv.Itoa(int(x.Answered)), "m": strconv.Itoa(int(x.Asked))}))
		for i, score := range x.Scores {
			s.wrapped(9, 0, "", strconv.Itoa(i+1)+". "+c.Text(q.GetStatements()[i]))
			sum, distribution := c.score(score)
			if distribution != "" {
				sum += " (" + distribution + ")"
			}
			s.line(false, 9, 12, 0, sum)
		}
		s.comments(comments[x.CoachUserId])
		s.y -= 8
	}
	if len(comments[""]) > 0 {
		s.line(true, 11, 0, 30, c.t(i18n.SurveySurroundings, nil))
		s.wrapped(9, 0, "", c.Text(q.GetSurroundings()))
		for _, text := range comments[""] {
			s.wrapped(9, 0, "–", text)
		}
	}
	return compose(s.pages, lh)
}
