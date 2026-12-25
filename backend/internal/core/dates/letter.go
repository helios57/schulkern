package dates

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// MaxLetter is the longest text of the letter, in characters.
const MaxLetter = 4000

// letter reads the letter with the dates (REQ-CUST-COMM-024): the released dates of the year for the parents, for a family those of its children with their
// names, else those of a site and a level.
func letter(ctx context.Context, tx pgx.Tx, now time.Time, req *corev1.GetDateLetterRequest) (*corev1.GetDateLetterResponse, Year, error) {
	out := &corev1.GetDateLetterResponse{}
	today := command.Today(now)
	for field, id := range map[string]string{"student_id": req.GetStudentId(), "guardian_id": req.GetGuardianId(), "site_id": req.GetSiteId(), "level_id": req.GetLevelId()} {
		if id != "" && !command.IsUUID(id) {
			return nil, Year{}, command.Invalid(field)
		}
	}
	list, err := years(ctx, tx, authz.Office) // only the office comes here
	if err != nil {
		return nil, Year{}, err
	}
	y, err := yearOf(list, req.GetYearId(), today)
	if err != nil {
		return nil, y, err
	}
	for _, x := range list {
		out.Years = append(out.Years, yearProto(x, today))
	}
	if out.Sites, err = named(ctx, tx, sitesSQL); err != nil {
		return nil, y, err
	}
	if out.Levels, err = named(ctx, tx, levelsSQL); err != nil {
		return nil, y, err
	}
	school, err := settings.ReadSchool(ctx, tx)
	if err != nil {
		return nil, y, err
	}
	if out.School = school.Name; y.ID == "" {
		return out, y, nil
	}
	out.YearId = y.ID
	if err := tx.QueryRow(ctx, `
		SELECT coalesce(max(letter_text), ''), coalesce(max(letter_version), 0) FROM school_date_years WHERE academic_year_id = $1::uuid`, y.ID).Scan(&out.Text, &out.TextVersion); err != nil {
		return nil, y, err
	}
	all, err := read(ctx, tx, y.ID, "")
	if err != nil {
		return nil, y, err
	}
	all = slices.DeleteFunc(all, func(d Date) bool { return d.Draft || d.TeamOnly })
	if req.GetStudentId() == "" && req.GetGuardianId() == "" {
		at := []Place{{Site: strings.ToLower(req.GetSiteId()), Level: strings.ToLower(req.GetLevelId())}}
		for _, d := range all {
			if meet(d.Places, at) {
				out.Dates = append(out.Dates, dateProto(d))
			}
		}
		return out, y, nil
	}
	of, err := letters(ctx, tx, y, today)
	if err != nil {
		return nil, y, err
	}
	at := slices.IndexFunc(of, func(f *corev1.LetterFamily) bool {
		if req.GetGuardianId() != "" {
			return slices.ContainsFunc(f.GuardianIds, func(id string) bool { return strings.EqualFold(id, req.GetGuardianId()) })
		}
		return len(f.GuardianIds) == 0 && strings.EqualFold(f.Children[0].Id, req.GetStudentId())
	})
	if at < 0 {
		return nil, y, command.Missing("letter")
	}
	out.Children, out.Guardians = of[at].Children, of[at].Guardians
	var ids []string
	for _, c := range out.Children {
		ids = append(ids, c.Id)
	}
	first, err := firstNames(ctx, tx, ids)
	if err != nil {
		return nil, y, err
	}
	whose, err := pupils(ctx, tx, y.ID, all, ids)
	if err != nil {
		return nil, y, err
	}
	for i, d := range all {
		if len(whose[i]) == 0 {
			continue
		}
		x := dateProto(d)
		for _, id := range whose[i] {
			x.Children = append(x.Children, first[id])
		}
		slices.Sort(x.Children)
		out.Dates = append(out.Dates, x)
	}
	return out, y, nil
}

func firstNames(ctx context.Context, tx pgx.Tx, ids []string) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text, first_name FROM students WHERE student_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("dates: reading the names: %w", err)
	}
	out := map[string]string{}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil }); err != nil {
		return nil, fmt.Errorf("dates: reading the names: %w", err)
	}
	return out, nil
}

// GetDateLetter reads the letter for the page.
func (s *Service) GetDateLetter(ctx context.Context, req *corev1.GetDateLetterRequest) (*corev1.GetDateLetterResponse, error) {
	var out *corev1.GetDateLetterResponse
	err := s.run.Read(ctx, "reading the letter", func(tx pgx.Tx, now time.Time) (err error) {
		out, _, err = letter(ctx, tx, now, req)
		return err
	})
	return out, err
}

// ExportDateLetterPdf sends the letter as a PDF, in the language of whoever prints it.
func (s *Service) ExportDateLetterPdf(req *corev1.ExportDateLetterPdfRequest, stream grpc.ServerStreamingServer[corev1.ExportDateLetterPdfResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	var name string
	var data []byte
	if err := s.run.Read(ctx, "printing the letter", func(tx pgx.Tx, now time.Time) error {
		out, y, err := letter(ctx, tx, now, req.GetLetter())
		if err != nil {
			return err
		}
		look, err := lists.ReadLook(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		name = i18n.T(look.Locale, i18n.DateLetterFile, nil) + "-" + strings.ReplaceAll(y.Name, "/", "-") + ".pdf"
		data = letterPages(look, y, out, req.GetLetter())
		return nil
	}); err != nil {
		return err
	}
	return lists.Pieces(data, func(b []byte) error {
		return stream.Send(&corev1.ExportDateLetterPdfResponse{File: &corev1.ListFile{FileName: name, Data: b}})
	})
}

// letterFor says whom the letter is for: the children of the family with their classes, or the site and the level.
func letterFor(t func(i18n.Key, map[string]string) string, l *corev1.GetDateLetterResponse, req *corev1.GetDateLetterRequest) string {
	if len(l.Children) > 0 {
		var names []string
		for _, c := range l.Children {
			names = append(names, c.Name+" ("+c.ClassName+")")
		}
		return t(i18n.DateLetterFamily, map[string]string{"names": strings.Join(names, ", ")})
	}
	var out []string
	for _, x := range []struct {
		list []*corev1.NamedPlace
		id   string
	}{{l.Sites, req.GetSiteId()}, {l.Levels, req.GetLevelId()}} {
		if i := slices.IndexFunc(x.list, func(n *corev1.NamedPlace) bool { return strings.EqualFold(n.Id, x.id) }); i >= 0 {
			out = append(out, x.list[i].Name)
		}
	}
	return strings.Join(out, " · ")
}

// The geometry of the letter in points.
const (
	letterSize = 10.0
	letterLead = 13.5
	letterDays = 150.0 // the column of the days
	letterFull = pdf.PageWidth - 2*pdf.Margin
)

// letterPages draws the letter on A4: the head of the school, whom it is for, the text and one block for each date, never torn over two pages.
func letterPages(look lists.Look, y Year, l *corev1.GetDateLetterResponse, req *corev1.GetDateLetterRequest) []byte {
	t := func(k i18n.Key, params map[string]string) string { return i18n.T(look.Locale, k, params) }
	lh := look.Letterhead()
	page := pdf.NewPage()
	pages := []*pdf.Page{page}
	at := page.Header(t(i18n.DateLetterTitle, map[string]string{"year": y.Name}), l.School, lh)
	need := func(height float64) {
		if at-height < pdf.Margin {
			page = pdf.NewPage()
			pages, at = append(pages, page), pdf.PageHeight-pdf.Margin
		}
	}
	write := func(bold bool, x, width float64, lines []string, top float64) {
		for i, s := range lines {
			page.TextIn(bold, letterSize, x, top-float64(i+1)*letterLead+3, width, s)
		}
	}
	paragraph := func(bold bool, text string) {
		for line := range strings.SplitSeq(text, "\n") {
			for _, s := range pdf.Wrap(line, letterFull, letterSize, bold, 0) {
				need(letterLead)
				write(bold, pdf.Margin, letterFull, []string{s}, at)
				at -= letterLead
			}
			if strings.TrimSpace(line) == "" {
				at -= letterLead / 2
			}
		}
	}
	if len(l.Guardians) > 0 {
		paragraph(false, strings.Join(l.Guardians, ", "))
	}
	if who := letterFor(t, l, req); who != "" {
		paragraph(true, who)
		at -= letterLead / 2
	}
	if l.Text != "" {
		paragraph(false, l.Text)
		at -= letterLead / 2
	}
	if len(l.Dates) == 0 {
		paragraph(false, t(i18n.DateLetterNone, nil))
	}
	const x, width = pdf.Margin + letterDays, letterFull - letterDays
	for _, d := range l.Dates {
		first, _ := command.Day(d.FirstDay)
		last, _ := command.Day(d.LastDay)
		days := pdf.Wrap(letterDaysText(t, first, last), letterDays-10, letterSize, true, 0)
		title := pdf.Wrap(d.Title, width, letterSize, true, 0)
		var more []string
		clock := d.StartsAt
		if d.EndsAt != "" {
			clock += "–" + d.EndsAt
		} else if clock != "" {
			clock = t(i18n.DateLetterFrom, map[string]string{"time": clock})
		}
		moved := ""
		if from, ok := command.Day(d.MovedFrom); ok {
			to, _ := command.Day(d.MovedFromLast)
			moved = t(i18n.DateLetterMoved, map[string]string{"days": shortDays(from, to)})
		}
		whose := ""
		if len(l.Children) > 0 {
			whose = t(i18n.DateLetterFor, map[string]string{"names": strings.Join(d.Children, ", ")})
		}
		when := strings.Join(slices.DeleteFunc([]string{clock, d.Place, moved}, func(s string) bool { return s == "" }), " · ")
		for _, text := range append([]string{when}, append(strings.Split(d.Note, "\n"), whose)...) {
			if strings.TrimSpace(text) != "" {
				more = append(more, pdf.Wrap(text, width, letterSize, false, 0)...)
			}
		}
		height := float64(max(len(days), len(title)+len(more)))*letterLead + 6
		need(height)
		page.Line(pdf.Margin, at, pdf.Margin+letterFull, at, .4)
		write(true, pdf.Margin, letterDays-10, days, at-1)
		write(true, x, width, title, at-1)
		write(false, x, width, more, at-1-float64(len(title))*letterLead)
		at -= height
	}
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}

// letterDaysText is "Do, 04.03.2027" or "Mo, 24.05. – Fr, 28.05.2027".
func letterDaysText(t func(i18n.Key, map[string]string) string, first, last time.Time) string {
	text := func(d time.Time, layout string) string {
		return t(i18n.DateDay(d.Weekday()), nil) + ", " + d.Format(layout)
	}
	switch {
	case first.Equal(last):
		return text(first, "02.01.2006")
	case first.Year() == last.Year():
		return text(first, "02.01.") + " – " + text(last, "02.01.2006")
	}
	return text(first, "02.01.2006") + " – " + text(last, "02.01.2006")
}

// shortDays is "12.03." or "24.05.–28.05.".
func shortDays(first, last time.Time) string {
	if first.Equal(last) {
		return first.Format("02.01.")
	}
	return first.Format("02.01.") + "–" + last.Format("02.01.")
}

// SaveDateLetterText saves what stands above the dates, once for a school year.
func (s *Service) SaveDateLetterText(ctx context.Context, req *corev1.SaveDateLetterTextRequest) (*corev1.SaveDateLetterTextResponse, error) {
	text, err := command.Text("text", strings.ReplaceAll(req.GetText(), "\r\n", "\n"), MaxLetter)
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveDateLetterTextResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SaveDateLetterText", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		y, err := openYear(ctx, tx, req.GetYearId(), command.Today(now))
		if err != nil {
			return err
		}
		var version int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(letter_version), 0) FROM school_date_years WHERE academic_year_id = $1::uuid`, y.ID).Scan(&version); err != nil {
			return err
		}
		if version != req.GetTextVersion() {
			return command.Stale()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO school_date_years (academic_year_id, letter_text, letter_version) VALUES ($1::uuid, $2, 1)
			ON CONFLICT (academic_year_id) DO UPDATE SET letter_text = $2, letter_version = school_date_years.letter_version + 1`, y.ID, text); err != nil {
			return err
		}
		if err := audited(ctx, tx, now, p, "letter", "", y.Name); err != nil {
			return err
		}
		return changed(ctx, tx, now, events.ScopeOffice)
	})
}
