package childlists

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The answers that every field may have beside its own.
const (
	answerOpen       = "open"       // the family is asked and has not answered
	answerEmpty      = "empty"      // the school has nothing
	answerUnreadable = "unreadable" // the value does not open
	answerNoRight    = "no_right"   // never offered to filter by
	answerFilled     = "filled"     // a text, people or numbers
)

const (
	stateValue      = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_VALUE
	stateEmpty      = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_EMPTY
	stateOpen       = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_OPEN
	stateUnreadable = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_UNREADABLE
	stateNoRight    = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_NO_RIGHT
)

var answerOf = map[corev1.ChildListCellState]string{stateEmpty: answerEmpty, stateOpen: answerOpen, stateUnreadable: answerUnreadable, stateNoRight: answerNoRight}

// cell is what a field says about a child: a state, and with a value the answers it stands for, which the filter, the groups and the numbers all go by.
type cell struct {
	state   corev1.ChildListCellState
	value   *corev1.ChildValue
	answers []string
	// units are the answers to an own field, whose value is that of the first; nil for a field of the directory.
	units []unit
}

// unit is the answer of a child or of one of her families; name only where there is more than one.
type unit struct {
	id, name string
	cell
}

// column is a column of the definition with what the reader may know of it.
type column struct {
	*corev1.ChildListColumn
	field   childdata.Field
	state   corev1.ChildListColumnState
	partly  bool
	cells   map[string]cell
	answers []answer // what there is to choose, in its order
	own     *ownField
}

func (c *column) perFamily() bool { return c.own != nil && c.own.perFamily }

type answer struct{ id, name string }

func (c *column) shown() bool {
	return c.state == corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_SHOWN
}

// group are the children who have an answer in common.
type group struct {
	name     string
	children []people.ListedStudent
}

// table is a list as it is worked out for a reader.
type table struct {
	def   *corev1.ChildListDefinition
	words childdata.Words
	// class is what the filter, the order and the groups go by; the class itself stands beside the name. columns are the others.
	class       *column
	columns     []*column
	of          int // the children of the site and level
	total       []people.ListedStudent
	groups      []group
	overlapping bool
	// familiesOverlap: a family stands in several groups.
	familiesOverlap bool
	noRight         bool
	initials        bool
	// sees are the children whose values of a column the table tells: those it lists, and with a filter on the column also those it leaves out.
	sees map[string][]string
}

// look says how a list is looked at.
type look struct {
	site, level string // "" for all
	// opening is the opening of the page, for the log (saw); "" for what is looked at once, like a print.
	opening string
	// paper leaves out what stands on no paper; search are the children that the page found.
	paper  bool
	search lists.Search
}

// workOut works out a list for its reader and keeps in the log which sensitive values that opened, so the transaction must commit, whatever the caller then answers.
func (s *Service) workOut(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, d *corev1.ChildListDefinition, l look) (*table, error) {
	seen, err := lists.Reader{Now: now, Duty: s.duty}.Enrolled(ctx, tx, lists.Viewer{UserID: p.UserID, Roles: p.Roles}, authz.ActionChildLists)
	if err != nil {
		return nil, err
	}
	hers, err := lists.ReadLook(ctx, tx, now, p.UserID)
	if err != nil {
		return nil, err
	}
	own, err := people.OwnChildren(ctx, tx, command.Today(now), p.UserID)
	if err != nil {
		return nil, err
	}
	var children []people.ListedStudent
	for _, c := range seen.List {
		if (l.site == "" || c.SiteID == l.site) && (l.level == "" || c.LevelID == l.level) {
			children = append(children, c)
		}
	}
	fields, err := s.data.Fields(ctx, tx)
	if err != nil {
		return nil, err
	}
	t := &table{def: d, words: childdata.Words{Locale: hers.Locale}, of: len(children), initials: initials(p), sees: map[string][]string{}}
	mine, err := owned(ctx, tx, p, d)
	if err != nil {
		return nil, err
	}
	home, err := homeOf(ctx, tx, p.UserID)
	if err != nil {
		return nil, err
	}
	knows, asks := map[string]map[string]bool{}, map[string][]childdata.Field{} // by list
	for _, c := range d.Columns {
		x := &column{ChildListColumn: c, state: corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_SHOWN}
		if c.Key != "" {
			i := slices.IndexFunc(fields, func(f childdata.Field) bool { return f.Key == c.Key && !f.Personal })
			if k := slices.IndexFunc(mine, func(f ownField) bool { return f.Key == c.Key }); k >= 0 {
				x.own, x.field = &mine[k], mine[k].Field
				if known := knows[x.own.list.id]; known == nil {
					if known, x.own.asks, err = x.own.list.known(ctx, tx, now, p, fields, children, own); err != nil {
						return nil, err
					}
					if err := askFor(ctx, tx, now, p, x.own.asks, known); err != nil {
						return nil, err
					}
					knows[x.own.list.id], asks[x.own.list.id] = known, x.own.asks
				}
				x.own.asks = asks[x.own.list.id]
				if err := s.fillOwn(ctx, tx, now, t, x, children, own, knows[x.own.list.id], home); err != nil {
					return nil, err
				}
				x.answers = t.offers(x, children)
			} else if i < 0 {
				x.state = corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_GONE
			} else {
				x.field = fields[i]
				if err := s.fill(ctx, tx, now, p, x, children, own, l.paper); err != nil {
					return nil, err
				}
				x.answers = t.offers(x, children)
			}
		}
		if c.Key == childdata.KeyClass {
			t.class = x
		} else {
			t.columns = append(t.columns, x)
		}
	}
	if t.class == nil {
		i := slices.IndexFunc(fields, func(f childdata.Field) bool { return f.Key == childdata.KeyClass })
		t.class = &column{ChildListColumn: &corev1.ChildListColumn{Key: childdata.KeyClass}, field: fields[i], state: corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_SHOWN}
		if err := s.fill(ctx, tx, now, p, t.class, children, own, l.paper); err != nil {
			return nil, err
		}
		t.class.answers = t.offers(t.class, children)
	}
	t.narrow(children)
	t.order()
	t.split()
	if l.search.On() {
		t.found(l.search)
	}
	return t, s.saw(ctx, tx, now, p, t, l.opening)
}

// readable are those of the children of whom p reads the field, in their order. Of her own child, and of one she is kept from, she reads what the class list shows and
// nothing else.
func readable(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, f childdata.Field, children []people.ListedStudent, own map[string]bool) ([]string, error) {
	var others, ids []string
	for _, c := range children {
		if !own[c.ID] {
			others = append(others, c.ID)
		}
	}
	may, err := f.ReadableOf(ctx, tx, now, p, others)
	for _, c := range children {
		if own[c.ID] && f.Open || may[c.ID] {
			ids = append(ids, c.ID)
		}
	}
	return ids, err
}

// fill reads the field of the children of whom p reads it. A field of the health tier asks for the second factor before anything of it is read.
func (s *Service) fill(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x *column, children []people.ListedStudent, own map[string]bool, paper bool) error {
	f := x.field
	ids, err := readable(ctx, tx, now, p, f, children, own)
	if err != nil {
		return err
	}
	if paper && f.OnPaper != nil && len(ids) > 0 {
		on, err := f.OnPaper(ctx, tx, p, ids)
		if err != nil {
			return err
		}
		ids = slices.DeleteFunc(ids, func(id string) bool { return !on[id] })
	}
	x.partly = len(ids) < len(children)
	if len(ids) == 0 && len(children) > 0 {
		x.state, x.partly = corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_NO_RIGHT, false
	}
	x.cells = map[string]cell{}
	if len(ids) == 0 {
		return nil
	}
	if f.Health() {
		if err := stepUp(ctx, tx, now, p); err != nil {
			return err
		}
	}
	got, err := f.ValuesOf(ctx, tx, now, ids)
	if err != nil {
		return err
	}
	var asked map[string]bool
	if f.Asked != nil {
		if asked, err = f.Asked(ctx, tx, now, ids); err != nil {
			return err
		}
	}
	for _, id := range ids {
		c := cell{state: stateEmpty}
		switch g := got[id]; {
		case g.Unreadable:
			c.state = stateUnreadable
		case !childdata.Empty(g.Value):
			c = cell{state: stateValue, value: g.Value, answers: answers(f.Kind, g.Value)}
		case asked[id]:
			c.state = stateOpen
		}
		if c.state != stateValue {
			c.answers = []string{answerOf[c.state]}
		}
		x.cells[id] = c
	}
	return nil
}

func stepUp(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal) error {
	err := auth.StepUp(ctx, tx, p.SessionID, now)
	if errors.Is(err, auth.ErrStepUpRequired) {
		return command.Refused(auth.StepUpRequired)
	}
	return err
}

// at is the cell of a child; one she does not read says so and nothing else.
func (c *column) at(id string) cell {
	if x, ok := c.cells[id]; ok {
		return x
	}
	return cell{state: stateNoRight, answers: []string{answerNoRight}}
}

// answers are what a value stands for.
func answers(kind corev1.ChildFieldKind, v *corev1.ChildValue) (out []string) {
	switch kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO:
		if v.GetYesNo() {
			return []string{"yes"}
		}
		return []string{"no"}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER:
		return []string{"=" + v.GetText()}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY:
		return []string{"month:" + strconv.Itoa(int(v.GetDay().GetMonth()))}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES:
		for _, c := range v.GetCodes().GetCodes() {
			out = append(out, "="+c)
		}
		return out
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK:
		for i := range 10 {
			if childdata.Half(v.GetWeek(), i) {
				out = append(out, "half:"+strconv.Itoa(i))
			}
		}
		if len(out) == 0 {
			return []string{answerFilled} // a week without a half-day
		}
		return out
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH:
		for _, d := range v.GetLunch().GetWeekdays() {
			out = append(out, "day:"+strconv.Itoa(int(d)))
		}
		return append(out, "menu:"+v.GetLunch().GetMenu())
	}
	return []string{answerFilled}
}

// offers are the answers of a column to choose from, in their order: every option of a choice, but of what the school says about a child, like the coach, those that
// the children have; and then what every field may have. An answer that the filter names stays there, also when nobody has it now.
func (t *table) offers(c *column, children []people.ListedStudent) []answer {
	have := map[string]bool{}
	for _, x := range children {
		for _, a := range c.at(x.ID).answers {
			have[a] = true
		}
	}
	for _, a := range c.Filter {
		have[a] = true
	}
	f, w := c.field, t.words
	var out []answer
	add := func(id, name string, always bool) {
		if always || have[id] {
			out = append(out, answer{id, name})
		}
	}
	// rest are the answers that no list names, by their value.
	rest := func(name func(string) string, less func(a, b answer) int) {
		var more []answer
		for id := range have {
			if v, ok := strings.CutPrefix(id, "="); ok && !slices.ContainsFunc(out, func(a answer) bool { return a.id == id }) {
				more = append(more, answer{id, name(v)})
			}
		}
		slices.SortFunc(more, less)
		out = append(out, more...)
	}
	byName := func(a, b answer) int { return cmp.Or(people.Naturally(a.name, b.name), cmp.Compare(a.id, b.id)) }
	switch f.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO:
		add("yes", t.say(i18n.FormPaper("yes")), true)
		add("no", t.say(i18n.FormPaper("no")), true)
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE:
		for _, o := range f.Options {
			add("="+o.GetId(), w.Option(o), !f.Listed || f.Block != childdata.BlockSchool)
		}
		rest(func(v string) string { return v }, byName)
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER:
		rest(func(v string) string { return v }, func(a, b answer) int { return cmp.Compare(numberOf(a.name), numberOf(b.name)) })
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES:
		rest(func(v string) string { return i18n.FormCode(w.Locale, v) }, byName)
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY:
		for m := 1; m <= 12; m++ {
			add("month:"+strconv.Itoa(m), t.say(i18n.MealMonth(m)), true)
		}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK:
		for d := range 5 {
			add("half:"+strconv.Itoa(d), w.Day(d+1)+" "+t.say(i18n.FormPaper("week.am")), true)
			add("half:"+strconv.Itoa(d+5), w.Day(d+1)+" "+t.say(i18n.FormPaper("week.pm")), true)
		}
		add(answerFilled, t.say(i18n.ChildListNever), false)
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH:
		for d := 1; d <= 5; d++ {
			add("day:"+strconv.Itoa(d), w.Day(d), true)
		}
		for _, m := range []string{"STANDARD", "VEGETARIAN", "VEGAN"} {
			add("menu:"+m, w.Menu(m), true)
		}
	default:
		add(answerFilled, t.say(i18n.ChildListFilled), true)
	}
	add(answerOpen, t.say(i18n.ChildListOpen), f.Asked != nil)
	add(answerEmpty, t.say(i18n.ChildListEmpty), f.Asked == nil && f.Key != childdata.KeyClass)
	add(answerUnreadable, t.say(i18n.ChildListUnreadable), false)
	return out
}

func (t *table) say(key i18n.Key) string { return i18n.T(t.words.Locale, key, nil) }

func numberOf(text string) float64 {
	n, _ := strconv.ParseFloat(text, 64) // the directory stores what this reads
	return n
}

func (t *table) all() []*column { return append([]*column{t.class}, t.columns...) }

func (t *table) by(key string) *column {
	for _, c := range t.all() {
		if c.Key == key {
			return c
		}
	}
	return nil
}

// passes says whether a child stays: with one of the answers in every column that is narrowed. Of a child whose value she does not read she learns nothing, not
// even that it is another one, so such a child never stays, whatever the value is.
func (c *column) passes(id string) bool {
	if len(c.Filter) == 0 {
		return true
	}
	x := c.at(id)
	return c.shown() && x.state != stateNoRight && slices.ContainsFunc(x.answers, func(a string) bool { return slices.Contains(c.Filter, a) })
}

func (t *table) narrow(children []people.ListedStudent) {
	for _, c := range children {
		out := map[*column]bool{}
		for _, x := range t.all() {
			if !x.passes(c.ID) {
				out[x] = true
			}
		}
		if len(out) == 0 {
			t.total = append(t.total, c)
		}
		for _, x := range t.columns {
			if x.Key != "" && (len(out) == 0 || len(out) == 1 && out[x]) {
				t.sees[x.Key] = append(t.sees[x.Key], c.ID)
			}
		}
	}
	for _, x := range t.all() {
		hidden := x.state == corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_NO_RIGHT
		t.noRight = t.noRight || hidden && (len(x.Filter) > 0 || t.def.SortKey == x.Key || t.def.GroupKey == x.Key)
	}
}

// place is where a child stands in the order of a column; without a value it is last, whether the value is missing or not hers to read.
type place struct {
	has    bool
	number float64
	text   string
}

func (t *table) placeOf(c *column, id string) place {
	x := c.at(id)
	if x.state != stateValue {
		return place{}
	}
	out := place{has: true}
	switch c.field.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER:
		out.number = numberOf(x.value.GetText())
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY:
		d := x.value.GetDay()
		out.number = float64(d.GetMonth()*100 + d.GetDay())
		if c.Key != "core.birth_date" { // a birthday comes every year
			out.number += float64(d.GetYear()) * 1e4
		}
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO, corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH:
		out.number = float64(slices.IndexFunc(c.answers, func(a answer) bool { return a.id == x.answers[0] }))
	default:
		out.text = strings.ToLower(strings.Join(t.words.Lines(c.field, x.value), " "))
	}
	return out
}

// order sorts the children, who come by last name, so that is the order among equals.
func (t *table) order() {
	turn := 1
	if t.def.Descending {
		turn = -1
	}
	if t.def.SortKey == "" || t.def.SortKey == byFirstName {
		slices.SortStableFunc(t.total, func(a, b people.ListedStudent) int {
			if t.def.SortKey == "" {
				return turn * people.Naturally(strings.ToLower(a.LastName), strings.ToLower(b.LastName))
			}
			return turn * people.Naturally(strings.ToLower(a.FirstName), strings.ToLower(b.FirstName))
		})
		return
	}
	c := t.by(t.def.SortKey)
	if c == nil || !c.shown() {
		return
	}
	places := map[string]place{}
	for _, x := range t.total {
		places[x.ID] = t.placeOf(c, x.ID)
	}
	slices.SortStableFunc(t.total, func(a, b people.ListedStudent) int {
		x, y := places[a.ID], places[b.ID]
		if x.has != y.has {
			if x.has {
				return -1
			}
			return 1
		}
		return turn * cmp.Or(cmp.Compare(x.number, y.number), people.Naturally(x.text, y.text))
	})
}

// split makes the groups, in the order of the answers.
func (t *table) split() {
	c := t.by(t.def.GroupKey)
	if t.def.GroupKey == "" || c == nil || !c.shown() {
		t.groups = []group{{children: t.total}}
		return
	}
	of := map[string][]people.ListedStudent{}
	for _, x := range t.total {
		answers := c.at(x.ID).answers
		for _, a := range answers {
			of[a] = append(of[a], x)
		}
		t.overlapping = t.overlapping || len(answers) > 1
	}
	for _, a := range append(slices.Clone(c.answers), answer{answerEmpty, t.say(i18n.ChildListEmpty)}, answer{answerNoRight, t.say(i18n.ChildListNoRight)}) {
		if len(of[a.id]) > 0 {
			t.groups = append(t.groups, group{a.name, of[a.id]})
			delete(of, a.id)
		}
	}
	for _, c := range t.columns {
		if !c.perFamily() {
			continue
		}
		in := map[string]int{}
		for i, g := range t.groups {
			for _, x := range g.children {
				for _, u := range c.at(x.ID).units {
					if before, ok := in[u.id]; ok && before != i {
						t.familiesOverlap = true
					}
					in[u.id] = i
				}
			}
		}
	}
}

// numbers count the answers of the children, column by column. Without an answer, without a value and without the right each count for themselves.
func (t *table) numbers(children []people.ListedStudent) (out []*corev1.ChildListNumbers) {
	for i, c := range t.columns {
		if c.Key == "" || !c.shown() {
			continue
		}
		n := &corev1.ChildListNumbers{Column: int32(i)}
		of, sum, any := map[string]int32{}, 0.0, false
		// A family with several children answered once and counts once.
		var cells []cell
		families := map[string]bool{}
		for _, x := range children {
			got := c.at(x.ID)
			if !c.perFamily() || len(got.units) == 0 { // not hers to read, or nobody who can be asked
				cells = append(cells, got)
				continue
			}
			for _, u := range got.units {
				if !families[u.id] {
					families[u.id], cells = true, append(cells, u.cell)
				}
			}
		}
		n.Families = int32(len(families))
		for _, got := range cells {
			for _, a := range got.answers {
				of[a]++
			}
			if got.state == stateValue && c.field.Kind == corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER {
				sum, any = sum+numberOf(got.value.GetText()), true
			}
		}
		if any {
			n.Sum = strconv.FormatFloat(rounded(sum), 'f', -1, 64)
		}
		for _, a := range append(slices.Clone(c.answers), answer{answerEmpty, t.say(i18n.ChildListEmpty)}, answer{answerNoRight, t.say(i18n.ChildListNoRight)}) {
			if of[a.id] > 0 {
				n.Counts = append(n.Counts, &corev1.ChildListCount{Name: a.name, Children: of[a.id]})
				delete(of, a.id)
			}
		}
		out = append(out, n)
	}
	return out
}

// rounded takes away what adding decimal numbers leaves behind.
func rounded(n float64) float64 {
	out, _ := strconv.ParseFloat(strconv.FormatFloat(n, 'f', 6, 64), 64)
	return out
}

func (t *table) counts() bool {
	return t.def.Shows != corev1.ChildListShows_CHILD_LIST_SHOWS_CHILDREN
}

func (t *table) names() bool {
	return t.def.Shows != corev1.ChildListShows_CHILD_LIST_SHOWS_NUMBERS
}

// head is the table without its rows.
func (t *table) head() *corev1.ChildListTable {
	out := &corev1.ChildListTable{Definition: t.def, Overlapping: t.overlapping, WithoutRight: t.noRight, FamiliesOverlap: t.familiesOverlap}
	offered := func(c *column) (list []*corev1.ChildListAnswer) {
		if !c.shown() {
			return nil
		}
		for _, a := range c.answers {
			list = append(list, &corev1.ChildListAnswer{Id: a.id, Name: a.name})
		}
		return list
	}
	out.Classes = offered(t.class)
	for _, c := range t.columns {
		x := &corev1.ChildListTableColumn{Key: c.Key, Heading: t.heading(c), State: c.state, Partly: c.partly, Answers: offered(c), PerFamily: c.perFamily()}
		x.Sensitive = c.field.Key != "" && sensitive(c.field)
		out.Columns = append(out.Columns, x)
	}
	made := func(g group) *corev1.ChildListGroup {
		x := &corev1.ChildListGroup{Name: g.name, Children: int32(len(g.children))}
		if t.counts() {
			x.Numbers = t.numbers(g.children)
		}
		return x
	}
	for _, g := range t.groups {
		out.Groups = append(out.Groups, made(g))
	}
	out.Total = made(group{children: t.total})
	return out
}

func (t *table) heading(c *column) string {
	if c.Key == "" {
		return c.Heading
	}
	if c.field.Key == "" {
		return ""
	}
	return t.words.Heading(c.field)
}

// tell is what a cell says in words, line by line; of several families each with its names.
func (t *table) tell(c *column, at cell) string {
	if len(at.units) < 2 {
		if at.state != stateValue {
			return t.missing(at.state)
		}
		return strings.Join(t.words.Lines(c.field, at.value), "\n")
	}
	var lines []string
	for _, u := range at.units {
		text := t.missing(u.state)
		if u.state == stateValue {
			text = strings.Join(t.words.Lines(c.field, u.value), " ")
		}
		if u.state == stateEmpty {
			text = t.say(i18n.ChildListEmpty)
		}
		if u.name != "" {
			text = u.name + ": " + text
		}
		lines = append(lines, text)
	}
	return strings.Join(lines, "\n")
}

// missing says why there is no value; nothing for one that the school does not have.
func (t *table) missing(state corev1.ChildListCellState) string {
	if key, ok := saysOf[state]; ok {
		return t.say(key)
	}
	return ""
}

// initials: the care staff reads no last names of all children (people.ShortNames).
func initials(p session.Principal) bool { return p.Roles&(authz.Office|authz.RoleTeacher) == 0 }

// lastName is the name as somebody reads it on a list, with initials as a letter.
func lastName(c people.ListedStudent, initials bool) string {
	if initials {
		for _, r := range c.LastName {
			return string(r) + "."
		}
	}
	return c.LastName
}

// rows are the children group by group; none when the list shows the numbers alone.
func (t *table) rows() (out []*corev1.ChildListRow) {
	if !t.names() {
		return nil
	}
	for i, g := range t.groups {
		for _, x := range g.children {
			r := &corev1.ChildListRow{StudentId: x.ID, FirstName: x.FirstName, LastName: lastName(x, t.initials), ClassName: x.ClassName, Group: int32(i)}
			for _, c := range t.columns {
				got := &corev1.ChildListCell{State: stateEmpty}
				if c.Key != "" && c.shown() {
					at := c.at(x.ID)
					got.State = at.state
					if at.state == stateValue {
						got.Text = t.tell(c, at)
					}
					for _, u := range at.units {
						got.Units = append(got.Units, &corev1.ChildListUnit{Id: u.id, Name: u.name, Value: u.value, State: u.state})
					}
				}
				r.Cells = append(r.Cells, got)
			}
			out = append(out, r)
		}
	}
	return out
}

// The purposes of an entry of the access log about a list.
const (
	purposeSeen    = "CHILD_LIST"
	purposePrinted = "CHILD_LIST_PRINT"
)

// saw keeps in the log which sensitive values the table told: of the health tier each child in the access log, of what only the office reads one entry of the trail with
// the fields and how many children. An opening of the page is kept once, a print ("" for the opening) every time. workOut calls it last.
func (s *Service) saw(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, t *table, opening string) error {
	var all []told
	for _, c := range t.columns {
		if c.Key == "" || !c.shown() {
			continue
		}
		opened, answered := map[string]bool{}, map[string]bool{}
		for _, id := range t.sees[c.Key] {
			x := c.at(id)
			if x.state == stateValue || x.state == stateUnreadable {
				opened[id] = x.state == stateValue
			}
			if slices.ContainsFunc(x.units, func(u unit) bool { return u.state != stateOpen && u.state != stateNoRight }) {
				answered[id] = true
			}
		}
		if sensitive(c.field) {
			all = append(all, told{c.field, opened})
		}
		if c.own != nil {
			// An answer tells that the child was asked, and so that she passed the fields that chose whom to ask.
			for _, f := range c.own.asks {
				all = append(all, told{f, answered})
			}
		}
	}
	return s.record(ctx, tx, now, p, all, opening)
}

// told is what somebody learns of a sensitive field: of which children, false for a value that does not open.
type told struct {
	field childdata.Field
	of    map[string]bool
}

// record keeps in the log of each field what was told of it, in one entry however many columns tell it.
func (s *Service) record(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, all []told, opening string) error {
	var list []told
	for _, x := range all {
		i := slices.IndexFunc(list, func(y told) bool { return y.field.Key == x.field.Key })
		if i < 0 {
			list = append(list, told{x.field, maps.Clone(x.of)})
			continue
		}
		for id, ok := range x.of {
			if _, there := list[i].of[id]; !there {
				list[i].of[id] = ok
			}
		}
	}
	var office []string
	var seen []told
	names := childdata.Words{Locale: i18n.DeCH} // the trail has one language
	children := map[string]bool{}
	for _, x := range list {
		if opening != "" && len(x.of) > 0 {
			fresh, err := s.first(ctx, tx, now, p, x.field.Key, opening, x.of)
			if err != nil {
				return err
			}
			x.of = fresh
		}
		if len(x.of) == 0 {
			continue
		}
		if x.field.Seen != nil {
			seen = append(seen, x)
			continue
		}
		office = append(office, names.Heading(x.field))
		for id := range x.of {
			children[id] = true
		}
	}
	purpose, field := purposeSeen, "child_list_seen"
	if opening == "" {
		purpose, field = purposePrinted, "child_list_printed"
	}
	if len(office) > 0 {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ChildListSeen, SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: field,
			After: strconv.Itoa(len(children)) + "|" + strings.Join(office, ", ")}); err != nil {
			return err
		}
	}
	for _, x := range seen {
		if err := x.field.Seen(ctx, tx, now, p, purpose, x.of); err != nil {
			return err
		}
	}
	return nil
}

// first are the children whose value this opening shows for the first time.
func (s *Service) first(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, field, opening string, opened map[string]bool) (map[string]bool, error) {
	ids := make([]string, 0, len(opened))
	for id := range opened {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	rows, err := tx.Query(ctx, `
		INSERT INTO child_list_openings (opening_id, user_id, field_key, student_id, opened_at) SELECT $1::uuid, $2::uuid, $3, s, $5 FROM unnest($4::uuid[]) s
		ON CONFLICT DO NOTHING RETURNING student_id::text`, opening, p.UserID, field, ids, now)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var id string
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = opened[id]; return nil })
	return out, err
}
