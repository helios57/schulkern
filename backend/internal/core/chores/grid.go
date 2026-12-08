package chores

import (
	"strconv"
	"strings"
	"time"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// grid renders the weekly grid of a class (UJ-19.S3): the students in rows, the weeks first to last
// in columns, each cell the student's chores of that week, each with its check on the line below
// (erledigt, nicht erledigt, offen). Archived chores keep their place in the weeks they had.
func grid(locale, school, className string, first, last time.Time, students []*corev1.ChoreStudent) ([]byte, error) {
	l := i18n.Parse(locale)
	var weeks []time.Time
	for w := first; !w.After(last); w = w.AddDate(0, 0, 7) {
		weeks = append(weeks, w)
	}
	columns := []pdf.Column{{Header: i18n.T(l, i18n.ChoreGridStudent, nil), Weight: 1.2}}
	for _, w := range weeks {
		columns = append(columns, pdf.Column{Header: upperFirst(i18n.T(l, i18n.ChoreWeek, map[string]string{"week": strconv.Itoa(Week(w))})), Weight: 1})
	}
	rows := make([][]string, 0, len(students))
	for _, st := range students {
		row := []string{st.LastName + " " + st.FirstName}
		for _, w := range weeks {
			var lines []string
			for _, a := range st.Assignments {
				from, to := local(a.FirstWeek), local(a.LastWeek)
				if w.Before(from) || w.After(to) {
					continue
				}
				state := i18n.T(l, i18n.ChoreOpen, nil)
				for _, c := range a.Checks {
					if local(c.WeekStart).Equal(w) {
						state = i18n.T(l, i18n.ChoreNotDone, nil)
						if c.Done {
							state = i18n.T(l, i18n.ChoreDone, nil)
						}
					}
				}
				lines = append(lines, a.ChoreName, state)
			}
			row = append(row, strings.Join(lines, "\n"))
		}
		rows = append(rows, row)
	}
	weeksText := i18n.T(l, i18n.ChoreWeek, map[string]string{"week": strconv.Itoa(Week(first))})
	if len(weeks) > 1 {
		weeksText = i18n.T(l, i18n.ChoreWeeks, map[string]string{"first": strconv.Itoa(Week(first)), "last": strconv.Itoa(Week(last))})
	}
	return pdf.Table{
		Title: i18n.T(l, i18n.ChoreGridTitle, map[string]string{"class": className}),
		Subtitle: i18n.T(l, i18n.ChoreGridSubtitle, map[string]string{"school": school, "weeks": weeksText,
			"from": first.Format("02.01.2006"), "to": last.AddDate(0, 0, 4).Format("02.01.2006")}),
		Columns: columns,
		Rows:    rows,
	}.Render()
}

// local is a calendar day of the wire as a time at midnight UTC.
func local(d interface {
	GetYear() int32
	GetMonth() int32
	GetDay() int32
}) time.Time {
	return time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
}

// upperFirst capitalises the first letter of a column header ("semaine 39" → "Semaine 39").
func upperFirst(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}
