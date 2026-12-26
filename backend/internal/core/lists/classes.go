package lists

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The class list (REQ-CUST-GOV-052, slice 9B.6; UJ-17.S125 to S127, E127): the children of a school year by level and class with the coach of the
// day the list is of. It holds names and coaches only, no contact data.

// Year is a school year of the school; Day is the day its list is of: today in the running one, the last day of a former one, the first of a
// coming one.
type Year struct {
	ID, Name string
	Day      time.Time
	// Running is the year that holds today, in the summer the one that ended last.
	Running bool
	// Prepared is the year in preparation, whose list is the proposal with what stands by hand.
	Prepared bool `db:"-"`
}

// Years returns the school years the viewer may see, the newest first: the one answer for every list with a choice of the year. Every year the
// school has entered counts, for whoever may read one of the lists at all (the coach list is open to all of them). The year in preparation is one of them for
// whoever has the part of it that the list is (REQ-CUST-GOV-062, -079).
func (r Reader) Years(ctx context.Context, db people.Querier, v Viewer, part yearparts.Part) ([]Year, error) {
	if !authz.Allow(authz.Subject{UserID: v.UserID, Roles: v.Roles}, authz.ActionCoachList) {
		return nil, nil
	}
	now, err := yearDay(ctx, db, r.today())
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT y.academic_year_id::text, y.name,
		       -- Within the days that have enrolments: a year may begin before the first or end after the last of them.
		       least(greatest(CASE WHEN y.period @> $1::date THEN $1::date WHEN lower(y.period) > $1::date THEN lower(y.period) ELSE upper(y.period) - 1 END, e.first), e.last),
		       y.period @> $1::date
		FROM released_years y CROSS JOIN LATERAL (
			SELECT min(lower(e.active_period)) AS first, max(upper(e.active_period)) - 1 AS last
			FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.academic_year_id = y.academic_year_id) e
		ORDER BY lower(y.period) DESC`, now.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("lists: reading the school years: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Year])
	if err != nil {
		return nil, fmt.Errorf("lists: reading the school years: %w", err)
	}
	y, ok, err := schoolyear.InPreparation(ctx, db)
	if err != nil || !ok {
		return out, err
	}
	if has, err := r.has(ctx, db, v, part, y.ID); err != nil || !has {
		return out, err
	}
	return slices.Insert(out, 0, Year{ID: y.ID, Name: y.Name, Day: y.First, Prepared: true}), nil
}

// yearDay is the day by which the running year is chosen and shown: today, or in the summer the last day of the school year that ended last. A year whose
// enrolments end before its last day is asked for the last day that has some. Who is at the school is another question (people.WhoIsHere).
func yearDay(ctx context.Context, db people.Querier, today time.Time) (day time.Time, err error) {
	if err := db.QueryRow(ctx, `
		SELECT least(d.day, (SELECT max(upper(e.active_period)) - 1 FROM student_enrollments e JOIN classes c USING (class_id) JOIN released_years y USING (academic_year_id)
		                     WHERE y.period @> d.day))
		FROM (SELECT CASE WHEN EXISTS (SELECT 1 FROM released_years y WHERE y.period @> $1::date) THEN $1::date
		             ELSE coalesce((SELECT max(upper(y.period)) - 1 FROM released_years y WHERE upper(y.period) <= $1::date), $1::date) END AS day) d`, today.Format(time.DateOnly)).Scan(&day); err != nil {
		return time.Time{}, fmt.Errorf("lists: reading the school year: %w", err)
	}
	return day, nil
}

// yearOf picks the year with the ID; without one the running year, and before the first school year the one that comes first.
func yearOf(years []Year, id string) (Year, error) {
	if id != "" && !isUUID(id) {
		return Year{}, invalid("year_id")
	}
	at := slices.IndexFunc(years, func(y Year) bool { return y.ID == id || (id == "" && y.Running) })
	switch {
	case at >= 0:
		return years[at], nil
	case id == "" && len(years) > 0:
		return years[len(years)-1], nil
	case id == "":
		return Year{}, nil
	}
	return Year{}, status.Error(codes.NotFound, "year")
}

// Classes is the class list of the year: the levels from the youngest, the classes by name with numbers in their order, the children by last name.
func (r Reader) Classes(ctx context.Context, db people.Querier, v Viewer, y Year) (Seen, error) {
	if y.ID == "" {
		return Seen{}, nil
	}
	seen, err := r.ofYear(ctx, db, y, v, authz.ActionContactLists)
	if err != nil {
		return Seen{}, err
	}
	_, levels, err := places(ctx, db, seen.List)
	if err != nil {
		return Seen{}, err
	}
	place := map[string]int{"": len(levels)}
	for i, l := range levels {
		place[l.ID] = i
	}
	open := func(s people.ListedStudent) int { // a child without a class, as only a year in preparation has one, comes last in her level
		if s.ClassID == "" {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(seen.List, func(a, b people.ListedStudent) int {
		return cmp.Or(cmp.Compare(place[a.LevelID], place[b.LevelID]), cmp.Compare(open(a), open(b)), people.Naturally(a.ClassName, b.ClassName))
	})
	return seen, nil
}

// GetClassList reads the class list. See the contract in lists.proto.
func (s *Service) GetClassList(req *corev1.GetClassListRequest, stream grpc.ServerStreamingServer[corev1.GetClassListResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionContactLists)
	if err != nil {
		return err
	}
	var list []people.ListedStudent
	first := &corev1.GetClassListResponse{}
	if err := s.read(ctx, func(tx pgx.Tx, r Reader) error {
		years, err := r.Years(ctx, tx, viewer(p), yearparts.Classes)
		if err != nil {
			return err
		}
		y, err := yearOf(years, req.GetYearId())
		if err != nil {
			return err
		}
		for _, x := range years {
			first.Years = append(first.Years, &corev1.ListPlace{Id: x.ID, Name: x.Name})
			if x.Prepared {
				first.PreparedYearId = x.ID
			}
		}
		first.YearId = y.ID
		if first.CoachesHidden, err = r.hides(ctx, tx, viewer(p), y, yearparts.Coaches); err != nil {
			return err
		}
		seen, err := r.Classes(ctx, tx, viewer(p), y)
		if err != nil {
			return err
		}
		list = seen.List
		first.Head, err = r.head(ctx, tx, p.UserID, ListClasses, seen)
		return err
	}); err != nil {
		return s.done("the class list", err)
	}
	piece := first
	for {
		n := min(childrenPerPiece, len(list))
		for _, c := range list[:n] {
			piece.Children = append(piece.Children, &corev1.ClassListChild{StudentId: c.ID, FirstName: c.FirstName, LastName: c.LastName, ClassName: c.ClassName,
				SiteId: c.SiteID, LevelId: c.LevelID, CoachName: c.CoachName})
		}
		if err := stream.Send(piece); err != nil {
			return err
		}
		if list = list[n:]; len(list) == 0 {
			return nil
		}
		piece = &corev1.GetClassListResponse{}
	}
}

// ExportClassListPdf sends the class list as a PDF. See the contract in lists.proto.
func (s *Service) ExportClassListPdf(req *corev1.ExportClassListPdfRequest, stream grpc.ServerStreamingServer[corev1.ExportClassListPdfResponse]) error {
	ctx := stream.Context()
	p, err := caller(ctx, authz.ActionContactLists)
	if err != nil {
		return err
	}
	if err := checkIDs(req.GetStudentIds()); err != nil {
		return err
	}
	search, err := ReadSearch(req.GetSearch())
	if err != nil {
		return err
	}
	var name string
	data, err := s.export(ctx, p, audit.ClassListPrinted, "class_list_pdf", func(tx pgx.Tx, r Reader, look Look) ([]byte, Export, error) {
		what := Export{Coach: req.GetWithCoach(), search: search}
		var err error
		if what.Site, err = place(ctx, tx, "site", req.GetSiteId(), false); err != nil {
			return nil, what, err
		}
		if what.Level, err = place(ctx, tx, "level", req.GetLevelId(), false); err != nil {
			return nil, what, err
		}
		years, err := r.Years(ctx, tx, viewer(p), yearparts.Classes)
		if err != nil {
			return nil, what, err
		}
		y, err := yearOf(years, req.GetYearId())
		if err != nil {
			return nil, what, err
		}
		what.Year, what.prepared = y.Name, y.Prepared
		hidden, err := r.hides(ctx, tx, viewer(p), y, yearparts.Coaches)
		if err != nil {
			return nil, what, err
		}
		what.Coach = what.Coach && !hidden
		seen, err := r.Classes(ctx, tx, viewer(p), y)
		if err != nil {
			return nil, what, err
		}
		all := seen.List
		var list []people.ListedStudent
		list, what.Of = picked(all, func(c people.ListedStudent) people.ListedStudent { return c }, req.GetSiteId(), req.GetLevelId(), req.GetStudentIds())
		what.Children = len(list)
		sites, levels, err := places(ctx, tx, all)
		if err != nil {
			return nil, what, err
		}
		what.bySite, what.byLevel = len(sites) > 1, len(levels) > 1
		whole := grouped(all, all)
		names := map[string]string{}
		if len(sites) > 1 && req.GetSiteId() == "" {
			for _, x := range sites {
				names[x.ID] = x.Name
			}
		}
		for _, l := range levels {
			names[l.ID] = l.Name
		}
		name = look.classesName(y)
		return look.classes(grouped(all, list), names, slices.ContainsFunc(whole, func(g group) bool { return g.class != whole[0].class }), what), what, nil
	})
	if err != nil {
		return s.done("exporting the class list", err)
	}
	return Pieces(data, func(b []byte) error {
		return stream.Send(&corev1.ExportClassListPdfResponse{File: &corev1.ListFile{FileName: name, Data: b}})
	})
}

// group is a class within a level.
type group struct {
	levelID, siteID, class string
	children               []people.ListedStudent
}

// grouped puts the children of the page into the classes in the order of the whole list, each class in the order of the page.
func grouped(all, page []people.ListedStudent) []group {
	var out []group
	at := map[[2]string]int{}
	for _, c := range all {
		where := [2]string{c.LevelID, c.ClassID}
		if _, ok := at[where]; !ok {
			at[where] = len(out)
			out = append(out, group{levelID: c.LevelID, siteID: c.SiteID, class: c.ClassName})
		}
	}
	for _, c := range page {
		g := &out[at[[2]string{c.LevelID, c.ClassID}]]
		g.children = append(g.children, c)
	}
	return slices.DeleteFunc(out, func(g group) bool { return len(g.children) == 0 })
}

func (l Look) classesName(y Year) string {
	return l.t(i18n.ListClassesFile, nil) + "-" + inFile(y.Name) + ".pdf"
}

// inFile is the name of a school year as a file name has it: "2026-27".
func inFile(year string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ' ' {
			return '-'
		}
		return r
	}, year)
}

func (l Look) children(n int) string { return l.count(Export{Children: n, Of: n}) }

const classSize = 9.5

// titled starts the first page: the title over as many lines as it needs, so neither a long name of the school nor the school year is ever cut, then the
// line below it.
func (l Look) titled(page *pdf.Page, title, line string, lh pdf.Letterhead) float64 {
	const size, lead, x = 14.0, 17.0, pdf.Margin + 38
	width := pdf.PageWidth - pdf.Margin - x
	lines := pdf.Wrap(title, width, size, true, 0)
	if len(lines) == 1 {
		return page.Header(title, line, lh)
	}
	page.Header(lines[0], "", lh)
	y := pdf.PageHeight - pdf.Margin - size
	for _, t := range lines[1:] {
		y -= lead
		page.TextIn(true, size, x, y, width, t)
	}
	page.TextIn(false, 9, x, y-15, width, line)
	return y - 15 - 21
}

// classes renders the class list: the levels, the classes with their numbers, and the total. names are the levels and, while the list is of several
// sites, the sites; a school with one level or one class sees no heading for it.
func (l Look) classes(groups []group, names map[string]string, byClass bool, what Export) []byte {
	const lead, bottom = 13.0, pdf.Margin
	lh := l.Letterhead()
	// One column for the name, as wide as the longest of them needs, and the coach right beside it.
	columns, widths := []i18n.Key{i18n.ListColName}, []float64{listWidth}
	if what.Coach {
		longest := 140.0
		for _, g := range groups {
			for _, c := range g.children {
				longest = max(longest, pdf.Measure(c.LastName+" "+c.FirstName, classSize, false))
			}
		}
		widths[0] = min(longest+24, listWidth*.6)
		columns, widths = append(columns, i18n.ListColCoach), append(widths, listWidth-widths[0])
	}
	var pages []*pdf.Page
	var page *pdf.Page
	y := 0.0
	// need starts a new page when the next lines do not fit, so a heading never stands alone at the foot.
	need := func(lines int) {
		if page != nil && y-float64(lines)*lead >= bottom {
			return
		}
		page = pdf.NewPage()
		pages = append(pages, page)
		y = pdf.PageHeight - pdf.Margin
		if len(pages) == 1 {
			line := []string{l.asOf(what), l.narrowed(what), l.count(what), what.search.Line(l.Locale)}
			y = l.titled(page, l.t(i18n.ListClassesTitle, map[string]string{"school": l.School.Name, "year": what.Year}),
				strings.Join(slices.DeleteFunc(line, func(s string) bool { return s == "" }), " · "), lh)
		}
	}
	write := func(bold bool, size float64, x, width float64, text string) {
		page.TextIn(bold, size, x, y-lead+3, width, text)
	}
	need(1)
	inLevel := 0
	for i, g := range groups {
		head := g.class
		if head == "" {
			head = l.t(i18n.ListNoClass, nil)
		}
		if site := names[g.siteID]; site != "" {
			head += " · " + site
		}
		level := names[g.levelID]
		if level == "" {
			level = l.t(i18n.ListNoLevel, nil)
		}
		if what.byLevel && (i == 0 || groups[i-1].levelID != g.levelID) {
			need(5)
			y -= 4
			write(true, 12, pdf.Margin, listWidth, level)
			y -= lead + 3
			inLevel = 0
		}
		need(3) // with the class, the heads of the columns and a child, which fit after a level
		// A class that goes on over the page has its name and the heads of the columns there again.
		class := func() {
			if byClass {
				page.Fill(pdf.RGB{R: .92, G: .92, B: .92}, pdf.Margin, y-lead, listWidth, lead)
				write(true, classSize, pdf.Margin+3, listWidth-90, head)
				page.TextRight(false, classSize, pdf.Margin+listWidth-3, y-lead+3, 86, l.children(len(g.children)))
				y -= lead
			}
			x := pdf.Margin + 3
			for j, c := range columns {
				write(true, 8, x, widths[j]-6, l.t(c, nil))
				x += widths[j]
			}
			y -= lead
		}
		class()
		for _, c := range g.children {
			before := len(pages)
			if need(1); len(pages) > before {
				class()
			}
			x := pdf.Margin + 3
			for j, text := range []string{c.LastName + " " + c.FirstName, c.CoachName}[:len(columns)] {
				write(false, classSize, x, widths[j]-6, text)
				x += widths[j]
			}
			y -= lead
		}
		inLevel += len(g.children)
		if what.byLevel && (i == len(groups)-1 || groups[i+1].levelID != g.levelID) {
			need(1)
			write(true, classSize, pdf.Margin+3, listWidth, level+": "+l.children(inLevel))
			y -= lead
		}
		y -= 5
	}
	need(1)
	page.Line(pdf.Margin, y-1, pdf.Margin+listWidth, y-1, .8)
	y -= 2
	write(true, classSize+1, pdf.Margin+3, listWidth, l.t(i18n.ListTotal, map[string]string{"n": l.children(what.Children)}))
	for i, p := range pages {
		p.Footer(lh, i+1, len(pages))
	}
	return pdf.Compose(pages)
}
