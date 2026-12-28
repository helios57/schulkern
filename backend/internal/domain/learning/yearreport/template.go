package yearreport

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The model of a template (YEAR-REPORT §1, §2; DATA-MODEL *Year Report*). It is read as a whole: a template has some twenty parts.

// The kinds of blocks as they are stored.
const (
	kindSentence  = "SENTENCE"
	kindStandard  = "STANDARD_TEXT"
	kindFree      = "FREE_TEXT"
	kindModules   = "MODULES"
	kindOfferings = "OFFERINGS"
	kindRunning   = "RUNNING_TEXT"
	kindSelf      = "SELF_MODULES"
)

// Which modules a MODULES block takes.
const (
	ofSubject    = "SUBJECT"
	ofOtherLevel = "OTHER_LEVEL"
	ofEvery      = "EVERY_SUBJECT"
)

// How a sentence of a list begins.
const (
	beginFirstName = "FIRST_NAME"
	beginPronoun   = "PRONOUN"
	beginNothing   = "NOTHING"
)

// Who is responsible for a block; "" for nobody.
const (
	byCoach        = "COACH"
	byClassTeacher = "CLASS_TEACHER"
	byPeople       = "PEOPLE"
	byTeachers     = "TEACHERS"
)

// Who signs the reports of a template.
const (
	signsNobody     = "NOBODY"
	signsLeadership = "LEADERSHIP"
	signsCoach      = "COACH"
)

// The limits of the parts (DATA-MODEL *Year Report*).
const (
	maxSignLine     = 120
	maxTitle        = 60
	maxGuide        = 4000
	maxSectionTitle = 120
	maxBlockName    = 80
	maxHeading      = 120
	maxText         = 4000
	minLength       = 100
	defaultLength   = 1500
	maxRunning      = 12000
	defaultRunning  = 6000
	maxSentence     = 600
	maxSentences    = 60
)

// Querier reads in a transaction or the pool.
type Querier = people.Querier

// person is an account that writes in reports.
type person struct {
	id, name      string
	teacher, care bool
	// active: the account is active and still has one of the two roles; coach: she coaches a child of the template.
	active, coach bool
}

type sentence struct {
	id, text string
	by       string
	archived bool
	version  int64
	// The sentence is suggested to a child who attended a module of another level, or one whose grade rule begins at the grade or later.
	otherLevel bool
	fromGrade  *int
}

type block struct {
	id, section, kind, name, heading string
	begins, text, responsible, by    string
	checkText, optional, archived    bool
	// runsOn: a field of a correction that follows the one before it in the same paragraph.
	runsOn    bool
	maxLength int
	version   int64
	people    []person
	sentences []sentence
	// MODULES: which modules, and the subject of SUBJECT; MODULES and OFFERINGS: the opening sentence for one module and for several.
	modulesOf, subjectID, subject string
	openingOne, openingMany       string
	// showsFeedback: a running text with the feedback of the offerings beside it.
	showsFeedback bool
	// extra: in a correction, a field that stands only in this report.
	extra bool
	// grouped: in a correction, a part of a module: those of one module are one paragraph.
	grouped bool
}

// sentence is one of the list, also an archived one.
func (b *block) sentence(id string) (sentence, bool) {
	for _, s := range b.sentences {
		if s.id == id {
			return s, true
		}
	}
	return sentence{}, false
}

// limit is the most characters a text of the block may have in a report.
func (b *block) limit() int {
	if b.maxLength > 0 {
		return b.maxLength
	}
	return maxText
}

type section struct {
	id, title, by string
	version       int64
	archived      bool
	blocks        []*block
}

type template struct {
	id, year, yearName, levelID, level, siteID, site string
	title, guide, by                                 string
	language                                         i18n.Locale
	teamTeachers, teamCare, encloses                 bool
	// whole: with the overview goes the whole yearly evaluation.
	whole                        bool
	opensOn, yearFirst, yearLast time.Time
	version, order               int64
	// visibleFrom is the first day families read the finished reports; nil: at once.
	visibleFrom *time.Time
	sections    []*section
	team        []person
	// suggestions are the text suggestions of a running text.
	suggestions []suggestion
	// stages are the four stages in their order; remindDays before the end of one its people are reminded.
	stages     [4]stage
	remindDays int
	// signer is who signs, signLine the school's own line above the signature.
	signer, signLine string
	// dated is the date of the reports, nil for none; datedMonth: only its month and year.
	dated      *time.Time
	datedMonth bool
	// copiedFrom is the school year of the template it was copied from.
	copiedFrom string
	// readers read the reports of a coach as the second, by the ID of the coach.
	readers map[string]person
}

// scope is the name of a template as the audit trail and the pages show it: "Mittelstufe · Lernwil".
func (t *template) scope() string {
	switch {
	case t.level != "" && t.site != "":
		return t.level + " · " + t.site
	case t.level != "":
		return t.level
	}
	return t.site
}

// live are the sections that are not archived.
func (t *template) live() []*section {
	return slices.DeleteFunc(slices.Clone(t.sections), func(s *section) bool { return s.archived })
}

// block finds a block of the template, also an archived one.
func (t *template) block(id string) (*block, *section) {
	for _, s := range t.sections {
		for _, b := range s.blocks {
			if b.id == id {
				return b, s
			}
		}
	}
	return nil, nil
}

// inTeam reports whether a person writes in every report of the template: her row counts while the switch of a role she has is on.
func (t *template) inTeam(userID string) bool {
	for _, p := range t.team {
		if p.id == userID {
			return p.active && ((t.teamTeachers && p.teacher) || (t.teamCare && p.care))
		}
	}
	return false
}

// personColumns are the columns of a person from users u, for a choice of people; personNow has the roles she has at the instant $2, for whoever
// writes.
const (
	personColumns = `u.user_id::text, u.first_name || ' ' || u.last_name, u.roles, u.status = 'ACTIVE'`
	personNow     = `u.user_id::text, u.first_name || ' ' || u.last_name, roles_at(u.user_id, u.roles, $2::timestamptz), u.status = 'ACTIVE'`
)

func (p *person) from(roles int32, active bool) {
	r := authz.Role(roles)
	p.teacher, p.care = r.Has(authz.RoleTeacher), r.Has(authz.RoleCareStaff)
	p.active = active && (p.teacher || p.care)
}

// loadTemplates reads templates by ID, every part in its order, the archived ones last, also the sections.
func loadTemplates(ctx context.Context, db Querier, now time.Time, ids []string) (map[string]*template, error) {
	out := map[string]*template{}
	rows, err := db.Query(ctx, `
		SELECT t.template_id::text, t.academic_year_id::text, y.name, lower(y.period), upper(y.period) - 1, coalesce(t.level_id::text, ''), coalesce(l.name, ''),
		       coalesce(t.site_id::text, ''), coalesce(si.name, ''), t.title, t.language, t.guide, t.team_teachers, t.team_care, t.encloses_overview, t.encloses_year,
		       t.opens_on, t.visible_from, t.row_version, t.order_version, coalesce(u.first_name || ' ' || u.last_name, ''), t.remind_days, t.signed_by, t.sign_line, t.dated_on, t.dated_month,
		       coalesce((SELECT cy.name FROM year_report_templates ct JOIN academic_years cy USING (academic_year_id) WHERE ct.template_id = t.copied_from), '')
		FROM year_report_templates t JOIN academic_years y USING (academic_year_id) LEFT JOIN users u ON u.user_id = t.updated_by
		LEFT JOIN school_levels l ON l.level_id = t.level_id LEFT JOIN sites si ON si.site_id = t.site_id
		WHERE t.template_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		t := &template{stages: newStages()}
		if err := rows.Scan(&t.id, &t.year, &t.yearName, &t.yearFirst, &t.yearLast, &t.levelID, &t.level, &t.siteID, &t.site, &t.title, &t.language, &t.guide,
			&t.teamTeachers, &t.teamCare, &t.encloses, &t.whole, &t.opensOn, &t.visibleFrom, &t.version, &t.order, &t.by, &t.remindDays, &t.signer, &t.signLine, &t.dated, &t.datedMonth, &t.copiedFrom); err != nil {
			rows.Close()
			return nil, err
		}
		out[t.id] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := loadSuggestions(ctx, db, out, ids); err != nil {
		return nil, err
	}
	if err := loadStages(ctx, db, out, ids); err != nil {
		return nil, err
	}
	if err := loadReaders(ctx, db, now, out, ids); err != nil {
		return nil, err
	}
	sections, blocks := map[string]*section{}, map[string]*block{}
	rows, err = db.Query(ctx, `
		SELECT s.template_id::text, s.section_id::text, s.title, s.row_version, s.archived_at IS NOT NULL, coalesce(u.first_name || ' ' || u.last_name, '')
		FROM year_report_sections s LEFT JOIN users u ON u.user_id = s.updated_by
		WHERE s.template_id = ANY($1::uuid[]) ORDER BY s.archived_at IS NOT NULL, s.position, s.section_id`, ids)
	if err != nil {
		return nil, err
	}
	var in string
	var s section
	if _, err := pgx.ForEachRow(rows, []any{&in, &s.id, &s.title, &s.version, &s.archived, &s.by}, func() error {
		x := s
		sections[x.id], out[in].sections = &x, append(out[in].sections, &x)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT b.block_id::text, b.section_id::text, b.kind, b.name, b.heading, coalesce(b.begins_with, ''), coalesce(b.text, ''), b.check_text,
		       coalesce(b.max_length, 0), b.optional, coalesce(b.responsible, ''), b.archived_at IS NOT NULL, b.row_version,
		       coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(b.modules_of, ''), coalesce(b.subject_id::text, ''), coalesce(su.name, ''),
		       coalesce(b.opening_one, ''), coalesce(b.opening_many, ''), b.shows_feedback
		FROM year_report_blocks b JOIN year_report_sections s USING (section_id) LEFT JOIN users u ON u.user_id = b.updated_by
		LEFT JOIN subjects su ON su.subject_id = b.subject_id
		WHERE s.template_id = ANY($1::uuid[]) AND b.kind = ANY($2::text[])
		ORDER BY b.archived_at IS NOT NULL, b.position, b.block_id`, ids, kinds)
	if err != nil {
		return nil, err
	}
	var b block
	if _, err := pgx.ForEachRow(rows, []any{&b.id, &b.section, &b.kind, &b.name, &b.heading, &b.begins, &b.text, &b.checkText, &b.maxLength, &b.optional,
		&b.responsible, &b.archived, &b.version, &b.by, &b.modulesOf, &b.subjectID, &b.subject, &b.openingOne, &b.openingMany, &b.showsFeedback}, func() error {
		x := b
		blocks[x.id], sections[x.section].blocks = &x, append(sections[x.section].blocks, &x)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT se.block_id::text, se.sentence_id::text, se.text, se.archived_at IS NOT NULL, se.row_version, coalesce(u.first_name || ' ' || u.last_name, ''),
		       se.suggest_other_level, se.suggest_from_grade
		FROM year_report_sentences se JOIN year_report_blocks b USING (block_id) JOIN year_report_sections s USING (section_id)
		LEFT JOIN users u ON u.user_id = se.updated_by
		WHERE s.template_id = ANY($1::uuid[]) ORDER BY se.archived_at IS NOT NULL, se.position, se.sentence_id`, ids)
	if err != nil {
		return nil, err
	}
	var se sentence
	if _, err := pgx.ForEachRow(rows, []any{&in, &se.id, &se.text, &se.archived, &se.version, &se.by, &se.otherLevel, &se.fromGrade}, func() error {
		if b := blocks[in]; b != nil {
			b.sentences = append(b.sentences, se)
		}
		se.fromGrade = nil // the next row gets a number of its own
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT 'b', b.block_id::text, `+personNow+`
		FROM year_report_people p JOIN year_report_blocks b USING (block_id) JOIN year_report_sections s USING (section_id) JOIN users u ON u.user_id = p.user_id
		WHERE s.template_id = ANY($1::uuid[])
		UNION ALL
		SELECT 't', m.template_id::text, `+personNow+` FROM year_report_team m JOIN users u ON u.user_id = m.user_id WHERE m.template_id = ANY($1::uuid[])
		ORDER BY 1, 2, 4, 3`, ids, now)
	if err != nil {
		return nil, err
	}
	var where string
	var p person
	var roles int32
	var active bool
	_, err = pgx.ForEachRow(rows, []any{&where, &in, &p.id, &p.name, &roles, &active}, func() error {
		p.from(roles, active)
		if where == "t" {
			out[in].team = append(out[in].team, p)
		} else if b := blocks[in]; b != nil {
			b.people = append(b.people, p)
		}
		return nil
	})
	return out, err
}

// kinds are the kinds of blocks this build knows.
var kinds = []string{kindSentence, kindStandard, kindFree, kindModules, kindOfferings, kindRunning, kindSelf}

// loadTemplate reads one template; nil when there is none.
func loadTemplate(ctx context.Context, db Querier, now time.Time, id string) (*template, error) {
	all, err := loadTemplates(ctx, db, now, []string{id})
	return all[id], err
}

// year is a school year.
type year struct {
	id, name    string
	first, last time.Time
}

// HasTemplates reports whether a school year has a template of the year report, a report, or something that was printed or reminded of: then it is not
// removed with a click (schoolyear.Keeps).
func HasTemplates(ctx context.Context, db schoolyear.Querier, yearID string) (has bool, err error) {
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM year_report_templates WHERE academic_year_id = $1::uuid UNION ALL SELECT 1 FROM year_reports WHERE academic_year_id = $1::uuid
		UNION ALL SELECT 1 FROM year_report_prints WHERE academic_year_id = $1::uuid UNION ALL SELECT 1 FROM year_report_reminders WHERE academic_year_id = $1::uuid)`, yearID).Scan(&has); err != nil {
		return false, fmt.Errorf("year reports: looking for the templates of a year: %w", err)
	}
	return has, nil
}

// yearOf reads a school year by ID, or with "" the one of the day: the current one, else the last one that ended (the summer). A year in preparation
// is there for the office alone, by its ID (REQ-CUST-GOV-062).
func yearOf(ctx context.Context, db Querier, id string, today time.Time) (year, bool, error) {
	var y year
	p, asked := session.PrincipalFrom(ctx)
	err := db.QueryRow(ctx, `
		SELECT academic_year_id::text, name, lower(period), upper(period) - 1 FROM academic_years
		WHERE CASE WHEN $1 = '' THEN lower(period) <= $2::date ELSE academic_year_id = NULLIF($1, '')::uuid END AND (year_released(academic_year_id) OR $1 <> '' AND $3)
		ORDER BY period DESC LIMIT 1`, id, iso(today), !asked || p.Roles&authz.Office != 0).
		Scan(&y.id, &y.name, &y.first, &y.last)
	if errors.Is(err, pgx.ErrNoRows) {
		return y, false, nil
	}
	return y, err == nil, err
}
