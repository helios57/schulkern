package chores

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The papers of a list to hang up (REQ-CUST-OPS-044): the week, a day or the chores, with the first names and the first letters of the last names, and with
// empty columns for notes. An own child whom the reader does not see is on none, and the paper says so. Nothing that is counted, nobody who skipped a chore and no proposal is on any of them.

// sheet is what every paper shows of a list.
type sheet struct {
	l                 i18n.Locale
	school, title     string
	children, columns []string // the IDs of the children by first name; the headers behind the first column
	names             map[string]string
	chores            []chore
	// in are who has a chore in a column, with what stands behind the name.
	in    func(column int, chore string) []entry
	notes int
	// leftOut: an own child of whoever prints it is not on it.
	leftOut bool
}

type entry struct{ student, state string }

func (s sheet) t(key i18n.Key, params map[string]string) string { return i18n.T(s.l, key, params) }

// render lays the children (byChore: the chores) in rows; onlyBusy leaves out the rows without anything.
func (s sheet) render(when string, byChore, onlyBusy bool) ([]byte, error) {
	first := i18n.ChoreGridStudent
	if byChore {
		first = i18n.ChoreSheetChore
	}
	columns := []pdf.Column{{Header: s.t(first, nil), Weight: 1.2}}
	for _, h := range s.columns {
		columns = append(columns, pdf.Column{Header: h, Weight: 1})
	}
	for range s.notes {
		columns = append(columns, pdf.Column{Header: s.t(i18n.ChoreSheetNotes, nil), Weight: 1})
	}
	var rows [][]string
	add := func(name string, cells [][]string) {
		row, busy := []string{name}, false
		for _, lines := range cells {
			row = append(row, strings.Join(lines, "\n"))
			busy = busy || len(lines) > 0
		}
		if busy || !onlyBusy {
			rows = append(rows, append(row, make([]string, s.notes)...))
		}
	}
	if byChore {
		for _, c := range s.chores {
			cells := make([][]string, len(s.columns))
			for i := range s.columns {
				for _, e := range s.in(i, c.id) {
					cells[i] = append(cells[i], s.names[e.student])
				}
			}
			if !c.archived || slices.ContainsFunc(cells, func(x []string) bool { return len(x) > 0 }) {
				add(c.name, cells)
			}
		}
	} else {
		for _, id := range s.children {
			cells := make([][]string, len(s.columns))
			for i := range s.columns {
				for _, c := range s.chores {
					for _, e := range s.in(i, c.id) {
						if e.student == id {
							if cells[i] = append(cells[i], c.name); e.state != "" {
								cells[i] = append(cells[i], e.state)
							}
						}
					}
				}
			}
			add(s.names[id], cells)
		}
	}
	head := pdf.Letterhead{}
	if s.leftOut {
		head.Facts = []pdf.Fact{{Label: s.t(i18n.ChoreSheetLeftOut, nil), Value: s.t(i18n.ChoreSheetLeftOutWhy, nil)}}
	}
	return pdf.Table{Letterhead: head, Title: s.t(i18n.ChoreGridTitle, map[string]string{"class": s.title}),
		Subtitle: s.t(i18n.ChoreSheetSubtitle, map[string]string{"school": s.school, "when": when}), Columns: columns, Rows: rows}.Render()
}

// ExportChoreGrid returns a list as a PDF.
func (s *Service) ExportChoreGrid(ctx context.Context, req *corev1.ExportChoreGridRequest) (*corev1.ExportChoreGridResponse, error) {
	who, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if n := req.GetNoteColumns(); n < 0 || n > MaxNotes {
		return nil, command.Invalid("note_columns")
	}
	paper := req.GetPaper()
	if paper == corev1.ChorePaper_CHORE_PAPER_UNSPECIFIED {
		paper = corev1.ChorePaper_CHORE_PAPER_WEEK
	}
	out := &corev1.ExportChoreGridResponse{}
	return out, s.run.Read(ctx, "printing a list", func(tx pgx.Tx, now time.Time) error {
		g, err := s.open(ctx, tx, now, who, asked{req.GetClassId(), req.GetSiteId(), req.GetLevelId()}, false)
		if err != nil {
			return err
		}
		var locale, site string
		x := sheet{title: g.name(), notes: int(req.GetNoteColumns()), leftOut: g.leftOut()}
		if err := tx.QueryRow(ctx, `
			SELECT u.preferred_locale, coalesce((SELECT name FROM school_settings LIMIT 1), ''), coalesce((SELECT name FROM sites WHERE site_id = NULLIF($2, '')::uuid), '')
			FROM users u WHERE u.user_id = $1::uuid`, who.UserID, g.site).Scan(&locale, &x.school, &site); err != nil {
			return err
		}
		if x.l = i18n.Parse(locale); site != "" {
			x.title += ", " + site
		}
		if g.rules.Period == weeks {
			out.Pdf, out.FileName, err = s.paperOfWeeks(ctx, tx, g, x, paper, req)
			return err
		}
		day, ok := command.Day(req.GetDay())
		if !ok || day.Before(g.from) || !day.Before(g.to) {
			return command.Invalid("day")
		}
		p, err := s.readPlan(ctx, tx, now, g, day, "")
		if err != nil {
			return err
		}
		out.Pdf, out.FileName, err = p.paper(x, paper)
		return err
	})
}

// byFirstName are the children the reader sees, by first name.
func (p *plan) byFirstName() []string {
	var out []string
	for _, c := range p.byFirst() {
		if !p.hidden(c.ID) {
			out = append(out, c.ID)
		}
	}
	return out
}

// paper prints a list by the epoch or by the day.
func (p *plan) paper(x sheet, paper corev1.ChorePaper) ([]byte, string, error) {
	x.names, x.children, x.chores = p.names, p.byFirstName(), p.all
	days := weekOf(p.day)
	if paper == corev1.ChorePaper_CHORE_PAPER_DAY {
		days = []time.Time{p.day}
	}
	var duties []*corev1.ChoreDay
	for _, d := range days {
		duties = append(duties, p.duties(d, nil))
		x.columns = append(x.columns, x.t(i18n.WeekdayShort(int(d.Weekday())), nil)+" "+d.Format("02.01."))
	}
	x.in = func(column int, chore string) (out []entry) {
		for _, d := range duties[column].Duties {
			for _, who := range d.Doers {
				if d.ChoreId == chore && !who.Away && !who.Proposed {
					out = append(out, entry{student: who.StudentId})
				}
			}
		}
		return out
	}
	when := days[0].Format("02.01.2006")
	if len(days) > 1 {
		when += " – " + days[len(days)-1].Format("02.01.2006")
	}
	file := "chores-" + command.ISO(days[0]) + ".pdf"
	t := epochOn(p.terms, p.day)
	if p.rules.Period == epoch && t != nil {
		when = x.t(i18n.ReportEpoch, map[string]string{"n": strconv.Itoa(t.Number)}) + " · " + when
		if paper == corev1.ChorePaper_CHORE_PAPER_CHORES {
			// Who has a chore in the epoch is the same on every day.
			when = x.t(i18n.ReportEpoch, map[string]string{"n": strconv.Itoa(t.Number)}) + " · " + t.First.Format("02.01.2006") + " – " + t.Last.Format("02.01.2006")
			x.columns = []string{x.t(i18n.ReportEpoch, map[string]string{"n": strconv.Itoa(t.Number)})}
			x.in = func(_ int, chore string) (out []entry) {
				for _, id := range x.children {
					if p.holds[t.ID][id].chore == chore {
						out = append(out, entry{student: id})
					}
				}
				return out
			}
		}
	}
	doc, err := x.render(when, paper == corev1.ChorePaper_CHORE_PAPER_CHORES, paper == corev1.ChorePaper_CHORE_PAPER_DAY)
	return doc, file, err
}

// paperOfWeeks prints a list by the school weeks: the grid with its checks (UJ-19.S3), who has a chore in the first week on a weekday, or the chores with who has
// them. A week of holidays is on none; a chore that was removed keeps its place in the weeks it had.
func (s *Service) paperOfWeeks(ctx context.Context, tx pgx.Tx, g group, x sheet, paper corev1.ChorePaper, req *corev1.ExportChoreGridRequest) ([]byte, string, error) {
	first, ok1 := week(req.GetFirstWeek())
	last, ok2 := week(req.GetLastWeek())
	if day, ok := command.Day(req.GetDay()); paper == corev1.ChorePaper_CHORE_PAPER_DAY {
		if !ok {
			return nil, "", command.Invalid("day")
		}
		first, last, ok1, ok2 = Monday(day), Monday(day), true, true
	}
	if !ok1 || !ok2 || last.Before(first) || last.Sub(first) >= MaxWeeks*7*24*time.Hour {
		return nil, "", command.Invalid("weeks")
	}
	open, err := schoolWeeks(ctx, tx, first, last.AddDate(0, 0, 4))
	if err != nil {
		return nil, "", err
	}
	if len(open) == 0 {
		return nil, "", command.Refused("holiday_weeks")
	}
	students, err := byWeeks(ctx, tx, g, open)
	if err != nil {
		return nil, "", err
	}
	if x.chores, err = readChores(ctx, tx, g); err != nil {
		return nil, "", err
	}
	x.names = shortNames(g.members)
	p := &plan{group: g}
	x.children = p.byFirstName()
	of := map[string]*corev1.ChoreStudent{}
	for _, st := range students {
		of[st.StudentId] = st
	}
	for _, w := range open {
		x.columns = append(x.columns, upperFirst(x.t(i18n.ChoreWeek, map[string]string{"week": strconv.Itoa(Week(w))})))
	}
	x.in = func(column int, chore string) (out []entry) {
		w := open[column]
		for _, id := range x.children {
			for _, a := range of[id].Assignments {
				if a.ChoreId != chore || w.Before(local(a.FirstWeek)) || w.After(local(a.LastWeek)) {
					continue
				}
				e := entry{student: id}
				if g.rules.Checking == weekly && paper == corev1.ChorePaper_CHORE_PAPER_WEEK {
					e.state = x.t(i18n.ChoreOpen, nil)
					for _, c := range a.Checks {
						if local(c.WeekStart).Equal(w) {
							if e.state = x.t(i18n.ChoreNotDone, nil); c.Done {
								e.state = x.t(i18n.ChoreDone, nil)
							}
						}
					}
				}
				out = append(out, e)
			}
		}
		return out
	}
	when := x.t(i18n.ChoreWeek, map[string]string{"week": strconv.Itoa(Week(first))})
	if last.After(first) {
		when = x.t(i18n.ChoreWeeks, map[string]string{"first": strconv.Itoa(Week(first)), "last": strconv.Itoa(Week(last))})
	}
	when += " (" + first.Format("02.01.2006") + " – " + last.AddDate(0, 0, 4).Format("02.01.2006") + ")"
	if paper == corev1.ChorePaper_CHORE_PAPER_DAY {
		day, _ := command.Day(req.GetDay())
		when = x.t(i18n.WeekdayShort(int(day.Weekday())), nil) + " " + day.Format("02.01.2006")
		x.chores = slices.DeleteFunc(x.chores, func(c chore) bool { return !c.on(day) })
	}
	doc, err := x.render(when, paper == corev1.ChorePaper_CHORE_PAPER_CHORES, paper == corev1.ChorePaper_CHORE_PAPER_DAY)
	return doc, fmt.Sprintf("chores-%d-w%02d-%02d.pdf", first.Year(), Week(first), Week(last)), err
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
