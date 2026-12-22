package exports

import (
	"image"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// listTable is the participant list as a table on A4 portrait: the school's mark in its theme colour, the offering, the
// epoch, the time, the room, the teachers, the participants, and the print time in the footer.
func listTable(l i18n.Locale, school settings.School, themeCSS string, logo image.Image, now time.Time, e catalog.Epoch, o *epochsv1.Offering, title string, list []participant) pdf.Table {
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
			Accent: printouts.Accent(themeCSS), Mark: printouts.Initials(school), Logo: logo,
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
