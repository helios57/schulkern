// Package printouts draws the epoch printouts as A4 portrait PDFs on internal/pdf (slice 2E.5; REQ-CUST-ACAD-023,
// REQ-TECH-SYS-009; UJ-16.S26, S29, UJ-15.S34, E23): the control sheet of an offering, the week plan of a student, the week
// overview of a coach and the module catalogue of an epoch. The package only draws what it is given: the services decide who
// may print what and fetch the data, so a printout never shows more than the screen it comes from.
package printouts

import (
	"context"
	"image"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// NoCompletion is the state of a module that takes no completion, in Common.Completions.
const NoCompletion = "NONE"

// Context is what every printout needs: the language of the reader, the school and its theme, and the print time.
type Context struct {
	// PrintsTarget has the students of a statistic; false: her target is not printed (UJ-16.S91).
	PrintsTarget map[string]bool
	Locale       i18n.Locale
	// StudyTime is the school's own name of the Modulform Blockzeit (StudyTimeName), "" for the built-in one.
	StudyTime string
	School    settings.School
	ThemeCSS  string
	// Logo is the school's logo in the letterhead, nil for none (slice 5A.1).
	Logo image.Image
	Now  time.Time
	// Completions holds the completion of the confirmed enrolments a week plan prints, by enrolment ID: COMPLETED, NOT_COMPLETED or ""
	// for one still open (slice 2F.1, UJ-15.S31). Nil while the plan does not show completions (before the closing week).
	// NoCompletion stands for a module that has none (study time, a student on a feedback level, slice 2F.12): it prints no state.
	Completions map[string]string
	// Coaching holds the coaching appointments a week plan prints, by student (slice 2F.9d; REQ-CUST-ACAD-054): a card without WS.
	Coaching map[string][]*epochsv1.CoachingAppointment
	// Texts holds what the students wrote into their plans, by enrolment ID, for the week that begins on Week (issue #426;
	// REQ-CUST-ACAD-086). An enrolment with a text field is in it also without a text.
	Texts map[string]string
	Week  time.Time
	// Student is whose view the timetable of all offerings is, with her enrolments marked; empty for the view of the staff.
	Student string
	// Search names what the list on the page was searched for, "Suche: «hofer»"; empty for the whole list (lists.Search.Line).
	Search string
}

// searched is the search as the end of a line.
func (c Context) searched() string {
	if c.Search == "" {
		return ""
	}
	return " · " + c.Search
}

func (c Context) t(key i18n.Key, params map[string]string) string {
	return i18n.T(c.Locale, key, params)
}

// letterhead is the school's mark in its theme colour, the facts and the footer.
func (c Context) letterhead(facts []pdf.Fact) pdf.Letterhead {
	z := c.Now.In(clock.Zurich)
	return pdf.Letterhead{
		Accent: Accent(c.ThemeCSS), Mark: Initials(c.School), Logo: c.Logo, Facts: facts,
		Footer: c.t(i18n.ExportPrinted, map[string]string{"date": z.Format("02.01.2006"), "time": z.Format("15:04")}),
		PageOf: c.t(i18n.ExportPage, map[string]string{"n": "{n}", "m": "{m}"}),
	}
}

// compose puts the pages into one document and writes the footer of the letterhead on each.
func compose(pages []*pdf.Page, lh pdf.Letterhead) []byte {
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}

// Day is a date as "02.01.2006".
func Day(d time.Time) string { return d.Format("02.01.2006") }

// Weekday is the short name of a weekday 1 (Monday) to 5 (Friday).
func (c Context) weekday(n int) string {
	return c.t(i18n.Key("exports.day."+strconv.Itoa(n)), nil)
}

// tenths writes tenths of a WS as "19", "19,5" ("19.5" in English).
func (c Context) tenths(v int32) string {
	s := strconv.FormatFloat(float64(v)/10, 'f', -1, 64)
	if c.Locale == i18n.En {
		return s
	}
	return strings.Replace(s, ".", ",", 1)
}

// target is the target band as "22–24", or one value when both ends are the same.
func (c Context) target(lo, hi int32) string {
	if lo == hi {
		return c.tenths(lo)
	}
	return c.tenths(lo) + "–" + c.tenths(hi)
}

// Initials are the first letters of the first two words of the school's short name: the mark until the school has a logo.
func Initials(s settings.School) string {
	return settings.Initials(s)
}

var (
	accentRe = regexp.MustCompile(`--sk-ah:\s*([0-9.]+)`)
)

// Accent is the theme's primary colour (OKLCH lightness .5, the theme's chroma and hue) as sRGB.
func Accent(css string) pdf.RGB {
	r, g, b := settings.PrimaryRGB(css)
	return pdf.RGB{R: r, G: g, B: b}
}

// OtherGrid is the colour of the frame around an offering of another time grid (REQ-CUST-ACAD-065): the dark accent colour of the
// theme (--sk-accent-text: OKLCH lightness .4, chroma .09, the theme's accent hue) as sRGB.
func OtherGrid(css string) pdf.RGB {
	h := 70.0
	if m := accentRe.FindStringSubmatch(css); m != nil {
		h, _ = strconv.ParseFloat(m[1], 64)
	}
	return oklch(0.4, 0.09, h)
}

// subjectHues are the hues of the 12 colours of the palette (--sk-subject-1 … -12 of design/project/sk.css: lightness .92,
// chroma .07; the twelfth is oklch(.84 .06 70)).
var subjectHues = [...]float64{25, 55, 95, 125, 155, 190, 225, 255, 295, 325, 350, 70}

// Tint is the light colour of a subject or an Art (1–12); ok is false for no colour, which stays neutral.
func Tint(colour int32) (c pdf.RGB, ok bool) {
	if colour < 1 || int(colour) > len(subjectHues) {
		return pdf.RGB{}, false
	}
	if colour == 12 {
		return oklch(0.84, 0.06, subjectHues[11]), true
	}
	return oklch(0.92, 0.07, subjectHues[colour-1]), true
}

// oklch converts an OKLCH colour (hue in degrees) to sRGB, each channel clamped to 0–1.
func oklch(lightness, chroma, hue float64) pdf.RGB {
	r, g, b := settings.OKLCH(lightness, chroma, hue)
	return pdf.RGB{R: r, G: g, B: b}
}

// Loader is what LoadContext needs from a pool.
type Loader interface {
	settings.DB
}

// LoadContext reads the language of the reader (users.preferred_locale), the school and its theme.
func LoadContext(ctx context.Context, db Loader, userID string, now time.Time) (Context, error) {
	var tag string
	if err := db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, userID).Scan(&tag); err != nil {
		return Context{}, err
	}
	school, err := settings.ReadSchool(ctx, db)
	if err != nil {
		return Context{}, err
	}
	css, err := settings.ThemeCSS(ctx, db)
	if err != nil {
		return Context{}, err
	}
	logo, err := settings.LogoImage(ctx, db)
	if err != nil {
		return Context{}, err
	}
	own, err := StudyTimeName(ctx, db)
	if err != nil {
		return Context{}, err
	}
	return Context{Locale: i18n.Parse(tag), StudyTime: own, School: school, ThemeCSS: css, Logo: logo, Now: now}, nil
}

// StudyTimeName reads the school's own name of the Modulform Blockzeit, the same in every language, "" for the built-in one (issue #517;
// REQ-CUST-ACAD-039).
func StudyTimeName(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) (string, error) {
	var own string
	err := db.QueryRow(ctx, `SELECT coalesce((SELECT study_time_name FROM epoch_timetable_settings), '')`).Scan(&own)
	return own, err
}
