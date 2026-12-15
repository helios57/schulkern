package exports

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// listTable is the participant list as a table on A4 portrait: the school's mark in its theme colour, the offering, the
// epoch, the time, the room, the teachers, the participants, and the print time in the footer.
func listTable(l i18n.Locale, school settings.School, themeCSS string, now time.Time, e catalog.Epoch, o *epochsv1.Offering, title string, list []participant) pdf.Table {
	day := func(d time.Time) string { return d.Format("02.01.2006") }
	when := i18n.T(l, i18n.ExportNoTime, nil)
	if wd := o.GetFields().GetWeekday(); wd >= 1 && wd <= 5 && !o.GetFields().GetNoFixedTime() {
		when = i18n.T(l, i18n.Key("exports.day."+strconv.Itoa(int(wd))), nil) + " " + o.GetStartsAt() + "–" + o.GetEndsAt()
	}
	room := o.GetRoomName()
	if room == "" {
		room = i18n.T(l, i18n.ExportNoRoom, nil)
	}
	n := strconv.Itoa(len(list))
	count := i18n.T(l, i18n.ExportParticipants, map[string]string{"n": n})
	if max := o.GetFields().GetMaxParticipants(); max > 0 {
		count = i18n.T(l, i18n.ExportParticipantsMax, map[string]string{"n": n, "max": strconv.Itoa(int(max))})
	}
	rows := make([][]string, len(list))
	for i, x := range list {
		state := i18n.T(l, i18n.ExportStateConfirm, nil)
		if x.trial {
			state = i18n.T(l, i18n.ExportStateTrial, nil)
		}
		rows[i] = []string{x.name, x.class, x.coach, state}
	}
	z := now.In(clock.Zurich)
	return pdf.Table{
		Title:    i18n.T(l, i18n.ExportListTitle, map[string]string{"title": title}),
		Subtitle: i18n.T(l, i18n.ExportListSubtitle, map[string]string{"school": school.Name, "module": o.GetModuleCode()}),
		Columns: []pdf.Column{
			{Header: i18n.T(l, i18n.ExportColName, nil), Weight: 3}, {Header: i18n.T(l, i18n.ExportColClass, nil), Weight: 1.2},
			{Header: i18n.T(l, i18n.ExportColCoach, nil), Weight: 3}, {Header: i18n.T(l, i18n.ExportColState, nil), Weight: 1.6},
		},
		Rows: rows,
		Letterhead: pdf.Letterhead{
			Accent: accent(themeCSS), Mark: initials(school),
			Facts: []pdf.Fact{
				{Label: i18n.T(l, i18n.ExportFactEpoch, nil), Value: i18n.T(l, i18n.ExportEpoch, map[string]string{"n": strconv.Itoa(e.Number), "first": day(e.First), "last": day(e.Last)})},
				{Label: i18n.T(l, i18n.ExportFactTime, nil), Value: when},
				{Label: i18n.T(l, i18n.ExportFactRoom, nil), Value: room},
				{Label: i18n.T(l, i18n.ExportFactTeacher, nil), Value: strings.Join(o.GetTeacherNames(), ", ")},
				{Label: i18n.T(l, i18n.ExportFactParticipants, nil), Value: count},
			},
			Footer: i18n.T(l, i18n.ExportPrinted, map[string]string{"date": z.Format("02.01.2006"), "time": z.Format("15:04")}),
			PageOf: i18n.T(l, i18n.ExportPage, map[string]string{"n": "{n}", "m": "{m}"}),
		},
	}
}

// initials are the first letters of the first two words of the school's short name: the mark until the school has a logo.
func initials(s settings.School) string {
	var out []rune
	for _, w := range strings.Fields(s.ShortName) {
		if r := []rune(w); len(out) < 2 {
			out = append(out, r[0])
		}
	}
	return strings.ToUpper(string(out))
}

var (
	hueRe    = regexp.MustCompile(`--sk-h:\s*([0-9.]+)`)
	chromaRe = regexp.MustCompile(`--sk-c:\s*([0-9.]+)`)
)

// accent is the theme's primary colour (OKLCH lightness .5, the theme's chroma and hue) as sRGB.
func accent(css string) pdf.RGB {
	h, c := 220.0, 0.11
	if m := hueRe.FindStringSubmatch(css); m != nil {
		h, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := chromaRe.FindStringSubmatch(css); m != nil {
		c, _ = strconv.ParseFloat(m[1], 64)
	}
	return oklch(0.5, c, h)
}

// oklch converts an OKLCH colour (hue in degrees) to sRGB, each channel clamped to 0–1.
func oklch(lightness, chroma, hue float64) pdf.RGB {
	a, b := chroma*math.Cos(hue*math.Pi/180), chroma*math.Sin(hue*math.Pi/180)
	l := math.Pow(lightness+0.3963377774*a+0.2158037573*b, 3)
	m := math.Pow(lightness-0.1055613458*a-0.0638541728*b, 3)
	s := math.Pow(lightness-0.0894841775*a-1.2914855480*b, 3)
	gamma := func(x float64) float64 {
		x = max(0, min(1, x))
		if x <= 0.0031308 {
			return 12.92 * x
		}
		return 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	return pdf.RGB{
		R: gamma(4.0767416621*l - 3.3077115913*m + 0.2309699292*s),
		G: gamma(-1.2684380046*l + 2.6097574011*m - 0.3413193965*s),
		B: gamma(-0.0041960863*l - 0.7034186147*m + 1.7076147010*s),
	}
}
