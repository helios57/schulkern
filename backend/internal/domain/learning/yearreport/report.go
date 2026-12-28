package yearreport

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The report of one child (YEAR-REPORT §4): what the template, the child's master data and what people saved make of it. It is computed the
// same way for one child and for the list of a school year.

// child is a student of a school year as her report sees her, on her reference day: today, or her last day in the year.
type child struct {
	id, first, last, sex string
	firstName            bool
	birth, entered       *time.Time
	grade                int
	classID, class       string
	siteID               string
	coach, classTeacher  person
	leftOn               *time.Time
	// templateID is the template of her report, natural the one of her level and site now.
	templateID, natural string
	report              *report
	// day is her reference day; closed: the school year is over or she left, so whoever answers for the report writes all of it.
	day    time.Time
	closed bool
	// They are teachers on the day.
	coachActive, ctActive bool
	// kept are the members of the staff who read about her only as a guardian does (people.KeptFrom): they write nothing in her report.
	kept map[string]bool
	// modules are what she attended this year; placed says in which block each of them stands.
	modules []people.AttendedModule
	placed  map[string][]people.AttendedModule
	// modulesOn: epochs is on; subjects are the subjects of the school in their order.
	modulesOn bool
	subjects  []*learningv1.YearReportOption
}

func (c *child) name() string { return c.first + " " + c.last }

func (c *child) facts(school, year string) facts {
	return facts{first: c.first, last: c.last, form: formOf(c.sex, c.firstName), school: school, year: year, birth: c.birth, entered: c.entered}
}

// report is what is stored of a report: nil while nobody saved a field.
type report struct {
	id, state     string
	version       int64
	changed, seen *time.Time
	// previous is the template it had before somebody chose another one.
	previous string
	// reader has it for the second reading, or read it on readAt.
	reader person
	readAt *time.Time
	// changedSince: her coach changed it after that.
	changedSince bool
	// withdraws: the open correction takes the earlier version back from the family once it is finished.
	withdraws bool
	// marks are the ticks at the feedback beside a running text, by module.
	marks map[string]mark
	// extras are the fields that stand only in this report.
	extras   []extra
	fields   map[fieldKey]stored1
	versions []version
}

// fieldKey names a field of a report: the block, the module of a field that a block has several of, and which part of it.
type fieldKey struct{ block, item, part string }

// stored1 is a saved field. A nil text is automatic: from the template or the chosen sentence.
type stored1 struct {
	sentence, by string
	text         *string
	// auto is what an opening sentence would have been when somebody edited it.
	auto    *string
	omitted bool
	at      time.Time
	version int64
}

// loadChildren reads the students of a school year with the template of each: that of her begun report, else the most specific one of
// her level and the site of her class. ids limits them; nil reads all.
func loadChildren(ctx context.Context, db Querier, today time.Time, y year, ids []string) ([]*child, error) {
	if ids == nil {
		ids = []string{}
	}
	rows, err := db.Query(ctx, `
		WITH en AS (
		    SELECT DISTINCT ON (se.student_id) se.student_id, se.grade, se.class_id, coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)) AS site_id,
		           c.name AS class_name, coalesce(se.coach_user_id, c.class_teacher_user_id) AS coach, c.class_teacher_user_id AS class_teacher,
		           least(greatest($2::date, lower(se.active_period)), upper(se.active_period) - 1) AS day,
		           CASE WHEN upper(se.active_period) <= $2::date AND upper(se.active_period) <= $3::date THEN upper(se.active_period) - 1 END AS left_on
		    FROM student_enrollments se JOIN classes c USING (class_id)
		    WHERE c.academic_year_id = $1::uuid AND lower(se.active_period) <= greatest($2::date, $5::date)
		      AND (cardinality($4::uuid[]) = 0 OR se.student_id = ANY($4::uuid[]))
		    ORDER BY se.student_id, lower(se.active_period) DESC)
		SELECT s.student_id::text, s.first_name, s.last_name, coalesce(s.sex, ''), coalesce(s.report_first_name, false), s.birth_date, s.entered_on, en.grade, en.class_id::text, en.class_name,
		       coalesce(en.site_id::text, ''), coalesce(en.coach::text, ''), coalesce(co.first_name || ' ' || co.last_name, ''), coalesce(co.status = 'ACTIVE' AND roles_at(co.user_id, co.roles, $2::date::timestamp AT TIME ZONE 'Europe/Zurich') & $6 <> 0, false),
		       coalesce(en.class_teacher::text, ''), coalesce(ct.first_name || ' ' || ct.last_name, ''), coalesce(ct.status = 'ACTIVE' AND roles_at(ct.user_id, ct.roles, $2::date::timestamp AT TIME ZONE 'Europe/Zurich') & $6 <> 0, false), en.left_on,
		       coalesce(r.template_id, t.template_id)::text, r.report_id::text, r.state, r.row_version, r.facts_changed_at, r.facts_seen_at,
		       coalesce(t.template_id::text, ''), coalesce(r.previous_template_id::text, ''), en.day,
		       coalesce(r.reader_user_id::text, ''), coalesce(rd.first_name || ' ' || rd.last_name, ''), r.read_at, coalesce(r.changed_since_read, false), coalesce(r.withdraws_earlier, false)
		FROM en JOIN students s USING (student_id)
		LEFT JOIN users co ON co.user_id = en.coach LEFT JOIN users ct ON ct.user_id = en.class_teacher
		LEFT JOIN year_reports r ON r.student_id = en.student_id AND r.academic_year_id = $1::uuid LEFT JOIN users rd ON rd.user_id = r.reader_user_id
		LEFT JOIN LATERAL (
		    SELECT x.template_id FROM year_report_templates x, (SELECT student_level_id(en.student_id, en.day, en.day) AS level_id) lv
		    WHERE x.academic_year_id = $1::uuid AND (x.level_id IS NULL OR x.level_id = lv.level_id) AND (x.site_id IS NULL OR x.site_id = en.site_id)
		    ORDER BY (x.level_id IS NOT NULL) DESC, (x.site_id IS NOT NULL) DESC LIMIT 1) t ON true
		ORDER BY en.class_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id`,
		y.id, iso(today), iso(y.last), ids, iso(y.first), int32(authz.RoleTeacher))
	if err != nil {
		return nil, err
	}
	var out []*child
	begun := map[string]*report{}
	for rows.Next() {
		c := &child{}
		var templateID, reportID, state *string
		var version *int64
		var changed, seen *time.Time
		var previous string
		var reader person
		var readAt *time.Time
		var changedSince, withdraws bool
		if err := rows.Scan(&c.id, &c.first, &c.last, &c.sex, &c.firstName, &c.birth, &c.entered, &c.grade, &c.classID, &c.class, &c.siteID, &c.coach.id, &c.coach.name,
			&c.coachActive, &c.classTeacher.id, &c.classTeacher.name, &c.ctActive, &c.leftOn, &templateID, &reportID, &state, &version, &changed, &seen, &c.natural, &previous, &c.day, &reader.id, &reader.name, &readAt, &changedSince, &withdraws); err != nil {
			rows.Close()
			return nil, err
		}
		c.closed = today.After(y.last) || c.leftOn != nil
		if templateID != nil {
			c.templateID = *templateID
		}
		if reportID != nil {
			c.report = &report{id: *reportID, state: *state, version: *version, changed: changed, seen: seen, previous: previous, reader: reader, readAt: readAt, changedSince: changedSince, withdraws: withdraws, fields: map[fieldKey]stored1{}}
			begun[*reportID] = c.report
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	students := make([]string, len(out))
	for i, c := range out {
		students[i] = c.id
	}
	kept, err := people.KeptFrom(ctx, db, today, students)
	if err != nil {
		return nil, err
	}
	for _, c := range out {
		c.kept = kept[c.id]
	}
	if len(begun) == 0 {
		return out, nil
	}
	reports := make([]string, 0, len(begun))
	for id := range begun {
		reports = append(reports, id)
	}
	rows, err = db.Query(ctx, `
		SELECT f.report_id::text, coalesce(f.block_id, f.extra_id)::text, coalesce(f.item_id::text, ''), f.part, coalesce(f.sentence_id::text, ''), f.text, f.auto_text, f.omitted, coalesce(u.first_name || ' ' || u.last_name, ''), f.updated_at, f.row_version
		FROM year_report_fields f LEFT JOIN users u ON u.user_id = f.updated_by WHERE f.report_id = ANY($1::uuid[])`, reports)
	if err != nil {
		return nil, err
	}
	var in string
	var k fieldKey
	var f stored1
	if _, err = pgx.ForEachRow(rows, []any{&in, &k.block, &k.item, &k.part, &f.sentence, &f.text, &f.auto, &f.omitted, &f.by, &f.at, &f.version}, func() error {
		begun[in].fields[k] = f
		return nil
	}); err != nil {
		return nil, err
	}
	marks, err := loadMarks(ctx, db, reports)
	if err != nil {
		return nil, err
	}
	for id, m := range marks {
		begun[id].marks = m
	}
	extras, err := loadExtras(ctx, db, today, reports)
	if err != nil {
		return nil, err
	}
	for id, x := range extras {
		begun[id].extras = x
	}
	versions, err := loadVersions(ctx, db, reports)
	for id, v := range versions {
		begun[id].versions = v
	}
	return out, err
}

// state is the state of a field.
type state int

const (
	automatic state = iota + 1
	open
	written
	omitted
	empty
	// draft: Schulkern put it together from what was written in the epochs, and nobody confirmed it.
	draft
)

// field is one field of a report as it stands.
type field struct {
	key         fieldKey
	block       *block
	saved       stored1
	state       state
	spans       []span
	adapted     bool
	missing     missing
	responsible []person
	// modules are those the field speaks of.
	modules []people.AttendedModule
	// auto is the opening sentence of today's enrolments, fresh the same when an edited one is older; suggested is the sentence of a list
	// that the modules call for, because of the module named.
	auto, fresh, because string
	suggested            sentence
	// title is the subject of a field for each; noModule: her last module of it is gone.
	title    string
	noModule bool
	// aside: the field stands beside a running text and is not printed; mark is what the coach did with it.
	aside bool
	mark  mark
}

// waits reports whether somebody still has to do something about the field.
func (f *field) waits() bool { return f.state == open || f.state == draft }

// counts reports whether the field is one of the parts a report has: an optional one is not, nor a text the school has not written.
func (f *field) counts() bool {
	return !f.optional() && f.state != empty && (f.key.part != partOpening || f.state == open)
}

type chapter struct {
	id, title string
	fields    []*field
}

// render computes a report: every field of the template that is not archived, in the order of the report; for a correction those of the
// version it corrects.
func render(t *template, c *child, school string, admins []person) []*chapter {
	if last, ok := c.report.last(); ok {
		return frozenChapters(c, last.content, admins)
	}
	fs := c.facts(school, t.yearName)
	var out []*chapter
	live := t.live()
	for i, s := range live {
		ch := &chapter{id: s.id, title: s.title}
		for _, b := range append(slices.Clone(s.blocks), c.report.extrasOf(t, s.id, i == len(live)-1)...) {
			if b.archived {
				continue
			}
			fields := []*field{{key: fieldKey{b.id, "", partText}, block: b, responsible: responsible(b, c, admins)}}
			switch {
			case b.ofModules():
				fields = moduleFields(t, b, c, admins)
			case b.perModule():
				fields = append(fields, moduleFields(t, b, c, admins)...)
			}
			for _, f := range fields {
				if c.report != nil {
					f.saved = c.report.fields[f.key]
					if f.aside {
						f.mark = c.report.marks[f.key.item]
					}
				}
				f.compute(t, fs)
				if b.kind == kindSentence && f.state == open && f.saved.sentence == "" {
					f.suggested, f.because, _ = b.suggest(c.modules)
				}
				ch.fields = append(ch.fields, f)
			}
		}
		out = append(out, ch)
	}
	return out
}

// responsible are the people who have to write a field. Without an active account among them it is the coach, without a coach the school
// admin. A standard text is the coach's while a fact is missing.
func responsible(b *block, c *child, admins []person) []person {
	if c.closed {
		return c.answersFor(admins)
	}
	switch b.responsible {
	case byPeople:
		var out []person
		for _, p := range b.people {
			if p.active && !c.kept[p.id] {
				out = append(out, p)
			}
		}
		if len(out) > 0 {
			return out
		}
	case byClassTeacher:
		if c.ctActive && !c.kept[c.classTeacher.id] {
			return []person{c.classTeacher}
		}
	}
	return c.answersFor(admins)
}

// answersFor is who answers for the whole report: the coach, without one who may write in it the school admin.
func (c *child) answersFor(admins []person) []person {
	if c.coach.id != "" && c.coachActive && !c.kept[c.coach.id] {
		return []person{c.coach}
	}
	return slices.DeleteFunc(slices.Clone(admins), func(p person) bool { return c.kept[p.id] })
}

func (f *field) compute(t *template, fs facts) {
	b := f.block
	if len(f.modules) > 0 || b.ofModules() {
		f.computeModules(t.language, fs)
		if f.saved.omitted {
			f.state, f.spans, f.missing = omitted, nil, missing{}
		}
		return
	}
	auto := ""
	switch b.kind {
	case kindStandard:
		if !b.checkText {
			auto = b.text
		}
	case kindSentence:
		if x, ok := b.sentence(f.saved.sentence); ok {
			auto = beginsWith(t.language, b.begins, x.text)
		}
	}
	switch {
	case f.saved.text != nil:
		if *f.saved.text != "" {
			f.spans = []span{{text: *f.saved.text}}
			f.state, f.adapted = written, !b.typed()
		} else if b.kind == kindStandard || b.optional {
			f.state, f.adapted = empty, b.kind == kindStandard
		} else {
			f.state = open
		}
	case auto != "":
		f.spans, f.missing = fill(t.language, auto, fs)
		switch {
		case f.missing.any():
			f.state, f.spans = open, nil
		case b.kind == kindSentence:
			f.state = written
		default:
			f.state = automatic
		}
	case b.kind == kindStandard || b.optional:
		f.state = empty
	default:
		f.state = open
	}
	if f.saved.omitted {
		f.state, f.spans, f.missing = omitted, nil, missing{}
	}
}

// progress counts the parts that are written or left out, and all of them. Of the feedback beside a running text whoever answers for the report
// ticks one part per offering; own: its teachers have written it.
func progress(chapters []*chapter, own bool) (done, total int) {
	for _, ch := range chapters {
		for _, f := range ch.fields {
			if f.aside && !own {
				if f.key.part == partPersonal {
					total++
					if !f.pending() {
						done++
					}
				}
				continue
			}
			if !f.counts() {
				continue
			}
			total++
			if !f.waits() {
				done++
			}
		}
	}
	return done, total
}

// caller is who asks for a report.
type caller struct {
	id    string
	admin bool
	// office: the secretary or the school admin; teacher: she reads every finished report.
	office, teacher bool
	today           time.Time
	// deputy are the coaches she stands in for today.
	deputy people.StandIns
}

func callerOf(ctx context.Context, db Querier, p session.Principal, today time.Time) (caller, error) {
	c := caller{id: p.UserID, admin: p.Roles.Has(authz.RoleSchoolAdmin), office: p.Roles&authz.Office != 0, teacher: p.Roles.Has(authz.RoleTeacher), today: today}
	if !p.Roles.Has(authz.RoleTeacher) {
		return c, nil
	}
	var err error
	c.deputy, err = people.StandsInFor(ctx, db, today, p.UserID)
	return c, err
}

// actsFor reports whether she acts as the coach of a child: the coach herself, or whoever stands in for her at this child.
func (c caller) actsFor(coach, child string) bool {
	return coach != "" && c.teacher && (coach == c.id || c.deputy.Covers(coach, child))
}

// rights are what a caller may do with a report.
type rights struct {
	// whole: every field; coach: she acts as the child's coach, or is the school admin.
	whole, coach bool
	// own are the blocks she is responsible for, or in one of them the modules she teaches (with item).
	own map[fieldKey]bool
	// early: she could, but the reports are not open yet.
	early bool
	// reader: she closed the second reading and writes nothing; what was hers there she still sees.
	reader bool
}

// isCoachToday reports whether the caller is the child's coach now, or her deputy: whoever was it in the year of an older report, or until she
// left, no longer learns how today's texts speak of her. In the summer it is the coach of the year that ended.
func (c caller) isCoachToday(ctx context.Context, db Querier, studentID string) (bool, error) {
	var coach string
	err := db.QueryRow(ctx, `
		SELECT coalesce(coalesce(se.coach_user_id, c.class_teacher_user_id)::text, '')
		FROM student_enrollments se JOIN classes c USING (class_id) JOIN academic_years y USING (academic_year_id)
		WHERE se.student_id = $1::uuid AND lower(se.active_period) <= $2::date
		  AND (upper(se.active_period) > $2::date OR (upper(se.active_period) >= upper(y.period)
		       AND NOT EXISTS (SELECT 1 FROM released_years n WHERE lower(n.period) <= $2::date AND lower(n.period) > lower(y.period))))
		ORDER BY lower(se.active_period) DESC LIMIT 1`, studentID, iso(c.today)).Scan(&coach)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return c.actsFor(coach, studentID), err
}

// readsFinished reports whether she reads the finished reports of a template: the office, every teacher, and care staff in its team.
func (c caller) readsFinished(t *template) bool {
	return c.office || c.teacher || (t.teamCare && t.inTeam(c.id))
}

// opens reports whether she opens the report of a child, as its draft or as what is finished of it. The page, its files and the list ask it.
func (c caller) opens(t *template, k *child, r rights) bool {
	if k.kept[c.id] {
		return false
	}
	if k.report != nil && len(k.report.versions) > 0 && c.readsFinished(t) {
		return true
	}
	return !k.report.finished() && (!r.none() || r.reader)
}

func (r rights) none() bool { return !r.whole && len(r.own) == 0 }

func (r rights) reads(f *field) bool {
	return r.whole || r.own[fieldKey{block: f.key.block}] || r.own[fieldKey{block: f.key.block, item: f.key.item}] ||
		(f.key.item == "" && r.own[fieldKey{block: f.key.block, part: partText}])
}

// rightsOn decides who reads and writes a draft (PROFILES §3, *Year report, a draft*). Writers see the reports from the day the template opens
// them. After the school year, and for a child who
// left, only the coach of her last day and the school admin write on.
func (c caller) rightsOn(t *template, k *child) rights {
	if k.kept[c.id] {
		return rights{} // about her own child she reads what she reads as a guardian
	}
	coach := c.actsFor(k.coach.id, k.id)
	if c.admin {
		return rights{whole: true, coach: true}
	}
	r := rights{whole: coach, coach: coach, own: map[fieldKey]bool{}}
	if !c.today.After(t.yearLast) && k.leftOn == nil {
		r.whole = r.whole || t.inTeam(c.id)
		for _, s := range t.live() {
			for _, b := range s.blocks {
				named := b.responsible == byPeople && slices.ContainsFunc(b.people, func(p person) bool { return p.active && p.id == c.id })
				if !b.archived && (named || (b.responsible == byClassTeacher && k.ctActive && k.classTeacher.id == c.id)) {
					r.own[fieldKey{block: b.id}] = true
				}
				for _, m := range k.placed[b.id] {
					if b.archived || !slices.ContainsFunc(m.Teachers, func(w people.TextWriter) bool { return w.Active && w.ID == c.id }) {
						continue
					}
					switch {
					case b.perModule():
						r.own[fieldKey{block: b.id, item: m.ID}] = true
					case b.modulesOf == ofEvery && m.SubjectID != "":
						r.own[fieldKey{block: b.id, item: m.SubjectID}] = true
					case b.modulesOf == ofEvery:
						// The modules without a subject, not the whole block.
						r.own[fieldKey{block: b.id, part: partText}] = true
					default:
						r.own[fieldKey{block: b.id}] = true
					}
				}
			}
		}
	}
	if k.report != nil && !c.today.After(t.yearLast) && k.leftOn == nil {
		for _, x := range k.report.extras {
			if x.block.responsible == byPeople && x.block.people[0].active && x.block.people[0].id == c.id {
				r.own[fieldKey{block: x.id}] = true
			}
		}
	}
	// Whoever has the report for the second reading reads and corrects all of it, also outside the team.
	r.whole = r.whole || (c.teacher && k.report.with(c.id))
	r.reader = c.teacher && k.report.readBy(c.id)
	// A correction belongs to whoever answers for the whole report: the others read the version meanwhile.
	if k.report.correcting() {
		r.own = nil
	}
	if c.today.Before(t.opensOn) && !r.none() {
		return rights{early: true}
	}
	return r
}

// schoolAdmins are the active school admins: whoever writes what has no responsible person.
func schoolAdmins(ctx context.Context, db Querier, now time.Time) ([]person, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY last_name, first_name`,
		int32(authz.RoleSchoolAdmin), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (person, error) {
		p := person{active: true}
		return p, r.Scan(&p.id, &p.name)
	})
}
