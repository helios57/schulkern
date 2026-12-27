package childlists

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// PrintChildList sends the list on paper. See the contract in child_lists.proto.
func (s *Service) PrintChildList(req *corev1.PrintChildListRequest, stream grpc.ServerStreamingServer[corev1.PrintChildListResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	search, err := lists.ReadSearch(req.GetSearch())
	if err != nil {
		return err
	}
	var name string
	var data []byte
	if err := s.logged(ctx, "printing a list of children", func(tx pgx.Tx, now time.Time) error {
		d, err := s.asked(ctx, tx, p, req.GetList())
		if err != nil {
			return err
		}
		t, err := s.workOut(ctx, tx, now, p, d, req.GetList().GetSiteId(), req.GetList().GetLevelId(), true)
		if err != nil {
			return err
		}
		x := &sheet{table: t, search: search}
		if search.On() {
			x.found(search)
		}
		if len(t.total) == 0 {
			return command.Refused("empty")
		}
		if x.where, err = placeNames(ctx, tx, req.GetList().GetSiteId(), req.GetList().GetLevelId()); err != nil {
			return err
		}
		if x.look, err = lists.ReadLook(ctx, tx, now, p.UserID); err != nil {
			return err
		}
		title := lists.FileWord(d.Title)
		if title == "" {
			title = t.say(i18n.ChildListFile)
		}
		name, data = title+"-"+x.look.Now.Format(time.DateOnly)+".pdf", x.render()
		return s.saw(ctx, tx, now, p, t, "")
	}); err != nil {
		return err
	}
	return lists.Pieces(data, func(b []byte) error {
		err := stream.Send(&corev1.PrintChildListResponse{File: &corev1.ListFile{FileName: name, Data: b}})
		name = ""
		return err
	})
}

// placeNames are the names of the site and the level, "" for all of them.
func placeNames(ctx context.Context, tx pgx.Tx, site, level string) (out [2]string, err error) {
	sites, err := people.Sites(ctx, tx)
	if err != nil {
		return out, err
	}
	for _, x := range sites {
		if x.ID == site {
			out[0] = x.Name
		}
	}
	levels, err := settings.ReadLevels(ctx, tx)
	for _, x := range levels {
		if x.ID == level {
			out[1] = x.Name
		}
	}
	return out, err
}

// sheet is the list on paper.
type sheet struct {
	*table
	look   lists.Look
	search lists.Search
	// where are the names of the site and the level.
	where [2]string

	head          pdf.Letterhead
	columns       []*column // those that are shown
	widths        []float64 // of the name, the class and the columns
	size, lead    float64
	width, height float64
	pages         []*pdf.Page
	page          *pdf.Page
	y             float64
}

// found leaves the children that the page found. The numbers are those of the whole list, so a searched list has none.
func (x *sheet) found(search lists.Search) {
	id := func(c people.ListedStudent) string { return c.ID }
	x.total = lists.Found(search, x.total, id)
	for i, g := range x.groups {
		x.groups[i].children = lists.Found(search, g.children, id)
	}
	x.groups = slices.DeleteFunc(x.groups, func(g group) bool { return len(g.children) == 0 })
	for key, ids := range x.sees {
		x.sees[key] = slices.DeleteFunc(ids, func(id string) bool { return !search.Has(id) })
	}
	x.def.Shows = corev1.ChildListShows_CHILD_LIST_SHOWS_CHILDREN
}

const (
	sheetPad  = 3.0
	sheetFoot = 44.0
)

var grey = pdf.RGB{R: .9, G: .9, B: .9}

// weight is how wide a column wants to be beside the others.
func weight(c *column) float64 {
	switch c.field.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CONTACTS:
		return 3
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES:
		return 1.6
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER, corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO, corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY:
		return .8
	}
	return 1
}

// lay decides the widths and the size of the letters: many columns get smaller ones.
func (x *sheet) lay() {
	for _, c := range x.table.columns {
		if c.shown() {
			x.columns = append(x.columns, c)
		}
	}
	room := len(x.columns)
	if x.def.Landscape {
		room = room * 2 / 3
	}
	x.size = 9.5
	if room > 4 {
		x.size = 8
	}
	if room > 8 {
		x.size = 6.5
	}
	x.lead = x.size + 2.5
	all := x.width - 2*pdf.Margin
	x.widths = []float64{min(150, all*.25), min(60, all*.1)}
	rest, total := all-x.widths[0]-x.widths[1], 0.0
	for _, c := range x.columns {
		total += weight(c)
	}
	if total == 0 {
		x.widths[0], total = x.widths[0]+rest, 1
	}
	for _, c := range x.columns {
		x.widths = append(x.widths, rest*weight(c)/total)
	}
}

func (x *sheet) render() []byte {
	x.head = x.look.Letterhead()
	x.turn()
	if x.names() {
		x.children()
	}
	if x.counts() {
		x.evaluation()
	}
	for i, p := range x.pages {
		if slices.ContainsFunc(x.columns, func(c *column) bool { return c.Key != "" && sensitive(c.field) }) {
			p.TextIn(true, 8, pdf.Margin, 34, x.width-2*pdf.Margin, x.say(i18n.ChildListSensitive))
		}
		p.Footer(x.head, i+1, len(x.pages))
	}
	return pdf.Compose(x.pages)
}

// turn begins a page; the first one has the title and says what the list is narrowed to and what is missing from it.
func (x *sheet) turn() {
	if x.page = pdf.NewPage(); x.def.Landscape {
		x.page = pdf.NewLandscape()
	}
	x.pages = append(x.pages, x.page)
	x.width, x.height = x.page.Size()
	x.y = x.height - pdf.Margin
	if len(x.pages) > 1 {
		return
	}
	x.lay()
	title := x.def.Title
	if title == "" {
		title = x.say(i18n.ChildListTitle)
	}
	where := x.where
	for i, all := range []i18n.Key{i18n.ListAllSites, i18n.ListAllLevels} {
		if where[i] == "" {
			where[i] = x.say(all)
		}
	}
	x.y = x.page.Header(title, strings.Join([]string{x.look.School.Name, where[0], where[1], x.look.Now.Format("02.01.2006")}, " · "), x.head)
	x.text(false, 0, x.search.Line(x.words.Locale))
	x.text(false, 0, x.def.Note)
	var left []string
	for _, c := range append([]*column{x.class}, x.table.columns...) {
		if len(c.Filter) > 0 && c.shown() {
			var names []string
			for _, a := range c.answers {
				if slices.Contains(c.Filter, a.id) {
					names = append(names, a.name)
				}
			}
			x.text(false, 0, i18n.T(x.words.Locale, i18n.ChildListFilter, map[string]string{"what": x.heading(c) + ": " + strings.Join(names, ", ")}))
		}
		if c.state == corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_NO_RIGHT {
			left = append(left, x.heading(c))
		}
	}
	if len(left) > 0 {
		x.text(false, 0, i18n.T(x.words.Locale, i18n.ChildListLeftOut, map[string]string{"what": strings.Join(left, ", ")}))
	}
}

// need begins a new page when the height does not fit; again says what stands on top of it.
func (x *sheet) need(height float64, again func()) {
	if x.y-height >= sheetFoot {
		return
	}
	x.turn()
	if again != nil {
		again()
	}
}

// text writes a text over the whole width; nothing for "".
func (x *sheet) text(bold bool, indent float64, s string) {
	if s == "" {
		return
	}
	width := x.width - 2*pdf.Margin - indent
	for _, line := range pdf.Wrap(s, width, x.size, bold, 0) {
		x.need(x.lead, nil)
		x.y -= x.lead
		x.page.TextIn(bold, x.size, pdf.Margin+indent, x.y+2, width, line)
	}
}

// line draws a row of the table with its cells broken into lines, framed, so that an empty column can be written in.
func (x *sheet) line(cells [][]string, bold bool, again func()) {
	lines := 1
	for _, c := range cells {
		lines = max(lines, len(c))
	}
	// A cell longer than a page goes on on the next one.
	fits := int((x.height - pdf.Margin - sheetFoot - 6*x.lead) / x.lead)
	for lines > 0 {
		n := min(lines, fits)
		height := float64(n)*x.lead + sheetPad
		x.need(height, again)
		if bold {
			x.page.Fill(grey, pdf.Margin, x.y-height, x.width-2*pdf.Margin, height)
		}
		left := pdf.Margin
		for i, w := range x.widths {
			for k := range min(n, len(cells[i])) {
				x.page.TextIn(bold || i == 0, x.size, left+2, x.y-float64(k+1)*x.lead+1, w-4, cells[i][k])
			}
			cells[i] = cells[i][min(n, len(cells[i])):]
			x.page.Box(left, x.y-height, w, height, .3)
			left += w
		}
		x.y -= height
		lines -= n
	}
}

func (x *sheet) wrapped(bold bool, texts ...string) [][]string {
	out := make([][]string, len(texts))
	for i, t := range texts {
		if t != "" {
			out[i] = pdf.Wrap(t, x.widths[i]-4, x.size, bold || i == 0, 0)
		}
	}
	return out
}

func (x *sheet) headings() {
	texts := []string{x.say(i18n.ChildListName), x.say(i18n.ChildListClass)}
	for _, c := range x.columns {
		texts = append(texts, x.heading(c))
	}
	x.line(x.wrapped(true, texts...), true, nil)
}

var saysOf = map[corev1.ChildListCellState]i18n.Key{stateOpen: i18n.ChildListOpen, stateUnreadable: i18n.ChildListUnreadable, stateNoRight: i18n.ChildListNoRight}

func (x *sheet) children() {
	for _, g := range x.groups {
		if g.name != "" {
			x.need(6*x.lead, nil) // a heading keeps its first child
			x.y -= sheetPad
			x.text(true, 0, g.name+" ("+strconv.Itoa(len(g.children))+")")
			x.y -= sheetPad
		} else {
			x.y -= 2 * sheetPad
		}
		x.headings()
		for _, c := range g.children {
			texts := []string{strings.TrimSpace(x.lastName(c) + " " + c.FirstName), c.ClassName}
			for _, col := range x.columns {
				text := ""
				if col.Key != "" {
					text = x.tell(col, col.at(c.ID))
				}
				texts = append(texts, text)
			}
			x.line(x.wrapped(false, texts...), false, x.headings)
		}
	}
}

// evaluation writes the numbers, group by group and for all.
func (x *sheet) evaluation() {
	x.need(6*x.lead, nil)
	x.y -= x.lead
	x.text(true, 0, x.say(i18n.ChildListNumbers))
	if x.overlapping {
		x.text(false, 0, x.say(i18n.ChildListOverlap))
	}
	if x.familiesOverlap {
		x.text(false, 0, x.say(i18n.ChildListFamiliesOverlap))
	}
	write := func(name string, children []people.ListedStudent) {
		x.need(4*x.lead, nil)
		x.y -= sheetPad
		x.text(true, 0, name+": "+strconv.Itoa(len(children)))
		for _, n := range x.numbers(children) {
			var parts []string
			for _, c := range n.Counts {
				parts = append(parts, c.Name+": "+strconv.Itoa(int(c.Children)))
			}
			if n.Sum != "" {
				parts = append(parts, x.say(i18n.ChildListSum)+": "+n.Sum)
			}
			heading := x.heading(x.table.columns[n.Column])
			if x.table.columns[n.Column].perFamily() {
				heading += " (" + i18n.T(x.words.Locale, i18n.ChildListFamilies, map[string]string{"n": strconv.Itoa(int(n.Families))}) + ")"
			}
			x.text(false, 10, heading+" – "+strings.Join(parts, ", "))
		}
	}
	for _, g := range x.groups {
		if g.name != "" {
			write(g.name, g.children)
		}
	}
	write(x.say(i18n.ChildListTotal), x.total)
}
