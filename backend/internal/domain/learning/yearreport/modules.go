package yearreport

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The fields that come from the modules a child attended (YEAR-REPORT §3; slice 6B.4; REQ-CUST-ACAD-072; UJ-02.S84-S86, E81). epochs gives the
// modules and the texts through core; while it is off these blocks rest: they are in no report and open for nobody.

// The parts of a field.
const (
	partText     = "TEXT"
	partOpening  = "OPENING"
	partGeneral  = "GENERAL"
	partPersonal = "PERSONAL"
)

// ofModules reports whether the fields of the block come from modules, also from self modules: without epochs it rests.
func (b *block) ofModules() bool {
	return b.kind == kindModules || b.kind == kindOfferings || b.kind == kindSelf
}

// perModule reports whether the block has fields for each module: all offerings, also as the feedback beside a running text.
func (b *block) perModule() bool {
	return b.kind == kindOfferings || (b.kind == kindRunning && b.showsFeedback)
}

// typed reports whether somebody writes the text of the block from the start.
func (b *block) typed() bool {
	return b.kind == kindFree || b.kind == kindRunning || b.kind == kindFrozen || b.kind == kindExtra
}

// readsModules reports whether something in the template needs the modules of a child.
func (t *template) readsModules() bool {
	for _, s := range t.live() {
		for _, b := range s.blocks {
			if b.archived {
				continue
			}
			if b.ofModules() || b.perModule() || slices.ContainsFunc(b.sentences, func(x sentence) bool { return !x.archived && (x.otherLevel || x.fromGrade != nil) }) {
				return true
			}
		}
	}
	return false
}

// place says which modules stand in which block: each in the first one it fits, a block for its subject before one for modules of another
// level, and both before the one for every subject. A module that does not count stands only among all offerings, and there only with a text.
func (t *template) place(modules []people.AttendedModule) map[string][]people.AttendedModule {
	out := map[string][]people.AttendedModule{}
	fits := []func(b *block, m people.AttendedModule) bool{
		func(_ *block, m people.AttendedModule) bool { return m.Self },
		func(b *block, m people.AttendedModule) bool {
			return b.kind == kindModules && b.modulesOf == ofSubject && b.subjectID == m.SubjectID && m.Counts
		},
		func(b *block, m people.AttendedModule) bool {
			return b.kind == kindModules && b.modulesOf == ofOtherLevel && m.OtherLevel && m.Counts
		},
		func(b *block, m people.AttendedModule) bool {
			return b.kind == kindModules && b.modulesOf == ofEvery && m.Counts
		},
		func(b *block, m people.AttendedModule) bool {
			return b.perModule() && (m.Counts || m.Personal.Text != nil || m.Personal.Draft != "" || m.General.Text != nil || m.General.Draft != "")
		},
	}
next:
	for _, m := range modules {
		for _, fit := range fits {
			for _, s := range t.live() {
				for _, b := range s.blocks {
					if !b.archived && m.Self == (b.kind == kindSelf) && fit(b, m) {
						out[b.id] = append(out[b.id], m)
						continue next
					}
				}
			}
		}
	}
	return out
}

// teachers are the people who teach the modules, each once, those with an active account.
func teachers(modules ...people.AttendedModule) []person {
	var out []person
	for _, m := range modules {
		for _, w := range m.Teachers {
			if w.Active && !slices.ContainsFunc(out, func(p person) bool { return p.id == w.ID }) {
				out = append(out, person{id: w.ID, name: w.Name, active: true})
			}
		}
	}
	return out
}

// attended reads the modules of the children whose template needs them; none while epochs is off.
func (s base) attended(ctx context.Context, db Querier, now time.Time, y year, templates map[string]*template, children []*child) error {
	texts := s.People.OfferingTexts()
	if texts == nil {
		return nil
	}
	subjects, err := options(db.Query(ctx, `SELECT subject_id::text, name FROM subjects ORDER BY name COLLATE "und-x-icu"`))
	if err != nil {
		return err
	}
	for _, c := range children {
		c.modulesOn, c.subjects = true, subjects
	}
	var ids []string
	for _, c := range children {
		if t := templates[c.templateID]; t != nil && t.readsModules() && !c.report.finished() && !c.report.correcting() {
			ids = append(ids, c.id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	all, err := texts.OfYear(ctx, db, now, y.id, ids)
	if err != nil {
		return err
	}
	for _, c := range children {
		if c.modules = all[c.id]; len(c.modules) > 0 {
			c.placed = templates[c.templateID].place(c.modules)
		}
	}
	return nil
}

// wordOtherModules is the name of the field for the modules without a subject.
var wordOtherModules = texts{"Weitere Module", "Autres modules", "Altri moduli", "Other modules"}

// moduleFields are the fields of a block for the modules of a child: the opening sentence and one text for the modules of a subject, or of each
// subject she had; for the offerings the sentence, the description and the personal sentences of each.
func moduleFields(t *template, b *block, c *child, admins []person) []*field {
	modules := c.placed[b.id]
	make1 := func(item, part string, of ...people.AttendedModule) *field {
		f := &field{key: fieldKey{b.id, item, part}, block: b, modules: of}
		f.aside = b.kind == kindRunning
		if f.responsible = slices.DeleteFunc(teachers(of...), func(p person) bool { return c.kept[p.id] }); len(f.responsible) == 0 || c.closed {
			f.responsible = responsible(b, c, admins)
		}
		return f
	}
	switch {
	case b.kind == kindSelf && !c.modulesOn:
		return nil // the block rests
	case b.kind == kindSelf && len(modules) == 0:
		return []*field{make1("", partText)}
	case b.kind == kindSelf:
		return []*field{make1("", partOpening, modules...), make1("", partText)}
	case b.kind == kindModules && b.modulesOf == ofEvery:
		return everySubject(t, b, c, make1)
	case b.kind == kindModules && len(modules) == 0:
		if c.report.wrote(fieldKey{b.id, "", partText}) {
			f := make1("", partText)
			f.noModule = true
			return []*field{f}
		}
		return nil
	case b.kind == kindModules:
		return []*field{make1("", partOpening, modules...), make1("", partText, modules...)}
	}
	var out []*field
	for _, m := range modules {
		out = append(out, make1(m.ID, partOpening, m), make1(m.ID, partGeneral, m), make1(m.ID, partPersonal, m))
	}
	return out
}

// wrote reports whether the report holds a text for the field. She may have left the last module of a subject after its text was written: the
// words stay, without an opening sentence.
func (r *report) wrote(k fieldKey) bool {
	return r != nil && r.fields[k].text != nil && *r.fields[k].text != ""
}

// everySubject makes one field for each subject the child had modules in, in the order of the school's subjects, and one for the modules
// without a subject.
func everySubject(t *template, b *block, c *child, make1 func(item, part string, of ...people.AttendedModule) *field) []*field {
	var out []*field
	add := func(subject, name string) {
		var of []people.AttendedModule
		for _, m := range c.placed[b.id] {
			if m.SubjectID == subject {
				of = append(of, m)
			}
		}
		text := make1(subject, partText, of...)
		if text.title = name; len(of) > 0 {
			opening := make1(subject, partOpening, of...)
			opening.title = name
			out = append(out, opening, text)
		} else if c.report.wrote(text.key) {
			text.noModule = true
			out = append(out, text)
		}
	}
	for _, x := range c.subjects {
		add(x.GetId(), x.GetName())
	}
	add("", wordOtherModules.in(t.language))
	return out
}

// draftOf puts the texts of the modules one after the other: the year summary of each, else what was written in the epochs.
func draftOf(modules []people.AttendedModule) string {
	var parts []string
	for _, m := range modules {
		text := m.Personal.Draft
		if m.Personal.Text != nil {
			text = *m.Personal.Text
		}
		if text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " ")
}

// limit is the most characters of the field: a part of a module never has more than any other text of a report.
func (f *field) limit() int {
	if f.key.item != "" || f.key.part != partText {
		return maxText
	}
	return f.block.limit()
}

// summary reports whether the field is the year summary of the module, which lives in epochs and not in the report.
func (f *field) summary() bool {
	return f.key.part == partPersonal && len(f.modules) > 0 && f.modules[0].Summary
}

// optional reports whether the field may stay empty.
func (f *field) optional() bool { return f.block.optional || f.block.kind == kindSelf }

// name is what the pages call a field: the module of an offering, the subject of a field for each, else its block.
func (f *field) name() string {
	if f.title != "" {
		return f.title
	}
	if f.key.item != "" && len(f.modules) > 0 {
		return f.modules[0].Title
	}
	return f.block.name
}

// sameText reports whether two texts are the same, nil being none.
func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// exampleModules are the modules of the made-up child of the examples.
func exampleModules(t *template, n int) []people.AttendedModule {
	return []people.AttendedModule{{Title: textExampleOne.in(t.language), Epochs: []int{1, 2}}, {Title: textExampleTwo.in(t.language), Epochs: []int{3}}}[:n]
}

// grade is an optional grade on the wire.
func grade(g *int) *int32 {
	if g == nil {
		return nil
	}
	n := int32(*g)
	return &n
}

// computeModules fills a field that comes from modules.
func (f *field) computeModules(lang i18n.Locale, fs facts) {
	own := ""
	if f.saved.text != nil {
		own = *f.saved.text
	}
	say := func(text string, s state) {
		if text == "" {
			s = open
		}
		if f.state = s; text != "" {
			f.spans = []span{{text: text}}
		}
	}
	var m people.AttendedModule
	if len(f.modules) > 0 {
		m = f.modules[0]
	}
	switch {
	case f.key.part == partOpening:
		f.computeOpening(lang, fs)
	case f.block.kind == kindSelf:
		if say(own, written); own == "" {
			f.state = empty
		}
	case own != "" && !f.summary():
		say(own, written)
		f.adapted = f.key.part != partText
	case f.key.part == partText:
		say(draftOf(f.modules), draft)
	case f.key.part == partGeneral && m.General.Text != nil:
		say(*m.General.Text, automatic)
	case f.key.part == partGeneral:
		say(m.General.Draft, automatic)
	case !m.Summary:
		// The comments of the completion sheets: the family knows them, so nobody has to look at them again.
		if say(m.Personal.Draft, automatic); f.state == open {
			f.state = empty
		}
	default:
		f.saved.version += m.Personal.Version
		if m.Personal.Text != nil {
			say(*m.Personal.Text, written)
			f.saved.by, f.saved.at = m.Personal.By, m.Personal.At
		} else {
			say(m.Personal.Draft, draft)
		}
	}
}

// computeOpening is the opening sentence of today's enrolments; an edited one stays, with today's beside it once that is another one.
func (f *field) computeOpening(lang i18n.Locale, fs facts) {
	text := f.block.openingOne
	if len(f.modules) > 1 {
		text = f.block.openingMany
	}
	if f.block.kind == kindRunning {
		text = textOffering.in(lang) // beside a running text it only names the offering
	}
	fs.modules, fs.listed = f.modules, f.block.kind == kindSelf
	auto, miss := fill(lang, text, fs)
	f.auto = plain(auto)
	switch {
	case f.saved.text != nil:
		// A suggestion that was taken as it stands is not an edited text.
		f.adapted = f.block.kind != kindSelf || *f.saved.text != f.auto
		if f.state = written; *f.saved.text == "" {
			f.state = empty
		} else {
			f.spans = []span{{text: *f.saved.text}}
		}
		if f.saved.auto != nil && *f.saved.auto != f.auto && f.auto != *f.saved.text && !miss.any() {
			f.fresh = f.auto
		}
	case f.block.kind == kindSelf:
		// Only suggested: the coach takes it, changes it or leaves it out.
		if f.state = empty; !miss.any() {
			f.fresh = f.auto
		}
	case miss.any():
		f.state, f.missing = open, miss
	case text == "":
		f.state = empty
	default:
		f.state, f.spans = automatic, auto
	}
}

// suggest finds the first sentence of a list that the modules of the child call for, and the module that does.
func (b *block) suggest(modules []people.AttendedModule) (sentence, string, bool) {
	for _, x := range b.sentences {
		if x.archived {
			continue
		}
		for _, m := range modules {
			if (x.otherLevel && m.OtherLevel) || (x.fromGrade != nil && m.FromGrade != nil && *m.FromGrade >= *x.fromGrade) {
				return x, m.Title, true
			}
		}
	}
	return sentence{}, "", false
}

// YearReportFields says which year summaries are written in the year report (people.YearReportFields).
type YearReportFields struct{ Reports *Reports }

// TakesOver are the modules of each student whose year summary has its place in her report: those that stand among the offerings of her
// template. The summary of a module that stands in the text of a subject is only the draft of that text, and stays where it was.
func (f YearReportFields) TakesOver(ctx context.Context, db Querier, now time.Time, yearID string, students []string) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	y, ok, err := yearOf(ctx, db, yearID, dayOf(now))
	if err != nil || !ok {
		return out, err
	}
	children, err := loadChildren(ctx, db, dayOf(now), y, students)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range children {
		if c.templateID != "" && !slices.Contains(ids, c.templateID) {
			ids = append(ids, c.templateID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	templates, err := loadTemplates(ctx, db, now, ids)
	if err != nil {
		return nil, err
	}
	// Also of a finished report: its summary is closed with it.
	modules, err := f.Reports.People.OfferingTexts().OfYear(ctx, db, now, y.id, students)
	if err != nil {
		return nil, err
	}
	for _, c := range children {
		t := templates[c.templateID]
		if t == nil {
			continue
		}
		for block, list := range t.place(modules[c.id]) {
			if b, _ := t.block(block); !b.perModule() {
				continue
			}
			if out[c.id] == nil {
				out[c.id] = map[string]bool{}
			}
			for _, m := range list {
				out[c.id][m.ID] = true
			}
		}
	}
	return out, nil
}
