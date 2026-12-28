package yearreport

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// openBefore is how many days before the end of the school year the reports open when nothing knows the epochs.
const openBefore = 60

// opensOn is the first day writers see the reports of a new template: the first day of the year's last epoch, without epochs 60 days
// before the year ends.
func (s base) opensOn(ctx context.Context, db Querier, y year) (time.Time, error) {
	last := time.Time{}
	for day := y.first; ; {
		start, ok, err := s.Terms.NextEpochStart(ctx, db, day)
		if err != nil {
			return time.Time{}, err
		}
		if !ok || start.After(y.last) {
			break
		}
		last, day = start, start.AddDate(0, 0, 1)
	}
	if last.IsZero() {
		last = y.last.AddDate(0, 0, -openBefore)
	}
	if last.Before(y.first) {
		last = y.first
	}
	return last, nil
}

// isForeignKey reports whether a row that something else names was removed, or names one that is gone.
func isForeignKey(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23503"
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func options(rows pgx.Rows, err error) ([]*learningv1.YearReportOption, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*learningv1.YearReportOption, error) {
		var o learningv1.YearReportOption
		return &o, r.Scan(&o.Id, &o.Name)
	})
}

// ListYearReportTemplates lists the templates of the current school year and of earlier ones.
func (s *Templates) ListYearReportTemplates(ctx context.Context, _ *learningv1.ListYearReportTemplatesRequest) (*learningv1.ListYearReportTemplatesResponse, error) {
	out := &learningv1.ListYearReportTemplatesResponse{Starts: startOrder}
	err := s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		y, ok, err := yearOf(ctx, tx, "", today)
		if err != nil {
			return err
		}
		if ok {
			out.YearName = y.name
		}
		if out.Levels, err = options(tx.Query(ctx, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`)); err != nil {
			return err
		}
		if out.Sites, err = options(tx.Query(ctx, `SELECT site_id::text, name FROM sites ORDER BY name COLLATE "und-x-icu"`)); err != nil {
			return err
		}
		languages, err := settings.ReadLanguages(ctx, tx)
		if err != nil {
			return err
		}
		out.Languages = []string{string(languages.Default)}
		for _, l := range languages.Offered {
			if l != languages.Default {
				out.Languages = append(out.Languages, string(l))
			}
		}
		rows, err := tx.Query(ctx, `
			SELECT t.template_id::text, y.name, coalesce(l.name, ''), coalesce(si.name, ''), t.title, t.language,
			       (SELECT count(*) FROM year_report_sections s WHERE s.template_id = t.template_id AND s.archived_at IS NULL)::int, lower(y.period) < $1::date,
			       coalesce(t.level_id::text, ''), coalesce(t.site_id::text, '')
			FROM year_report_templates t JOIN academic_years y USING (academic_year_id)
			LEFT JOIN school_levels l ON l.level_id = t.level_id LEFT JOIN sites si ON si.site_id = t.site_id
			ORDER BY lower(y.period) DESC, l.grade_from NULLS LAST, si.name COLLATE "und-x-icu" NULLS LAST`, iso(y.first))
		if err != nil {
			return err
		}
		out.Templates, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*learningv1.YearReportTemplateRow, error) {
			var t learningv1.YearReportTemplateRow
			return &t, r.Scan(&t.TemplateId, &t.YearName, &t.LevelName, &t.SiteName, &t.Title, &t.Language, &t.Sections, &t.Past, &t.LevelId, &t.SiteId)
		})
		if err != nil || !ok {
			return err
		}
		children, err := loadChildren(ctx, tx, today, y, nil)
		if err != nil {
			return err
		}
		count := map[string]int32{}
		for _, c := range children {
			count[c.templateID]++
		}
		for _, t := range out.Templates {
			t.Students = count[t.TemplateId]
		}
		return nil
	})
	if err != nil {
		return nil, s.done("listing the templates", err)
	}
	return out, nil
}

func personProto(p person) *learningv1.YearReportPerson {
	return &learningv1.YearReportPerson{UserId: p.id, Name: p.name, Teacher: p.teacher, Care: p.care, Active: p.active, Coach: p.coach}
}

var (
	kindProto = map[string]learningv1.YearReportBlockKind{
		kindSentence:  learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_SENTENCE,
		kindStandard:  learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT,
		kindFree:      learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT,
		kindModules:   learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_MODULES,
		kindOfferings: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_OFFERINGS,
		kindRunning:   learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT,
		kindSelf:      learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_SELF_MODULES,
	}
	beginProto = map[string]learningv1.YearReportBegin{
		beginFirstName: learningv1.YearReportBegin_YEAR_REPORT_BEGIN_FIRST_NAME,
		beginPronoun:   learningv1.YearReportBegin_YEAR_REPORT_BEGIN_PRONOUN,
		beginNothing:   learningv1.YearReportBegin_YEAR_REPORT_BEGIN_NOTHING,
	}
	responsibleProto = map[string]learningv1.YearReportResponsible{
		byCoach:        learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_COACH,
		byClassTeacher: learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_CLASS_TEACHER,
		byPeople:       learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_PEOPLE,
		byTeachers:     learningv1.YearReportResponsible_YEAR_REPORT_RESPONSIBLE_TEACHERS,
	}
	modulesProto = map[string]learningv1.YearReportModules{
		ofSubject:    learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT,
		ofOtherLevel: learningv1.YearReportModules_YEAR_REPORT_MODULES_OTHER_LEVEL,
		ofEvery:      learningv1.YearReportModules_YEAR_REPORT_MODULES_EVERY_SUBJECT,
	}
	signerProto = map[string]learningv1.YearReportSigner{
		signsNobody:     learningv1.YearReportSigner_YEAR_REPORT_SIGNER_NOBODY,
		signsLeadership: learningv1.YearReportSigner_YEAR_REPORT_SIGNER_LEADERSHIP,
		signsCoach:      learningv1.YearReportSigner_YEAR_REPORT_SIGNER_COACH,
	}
)

// stored is the stored word of an enum of the wire; "" for an unknown one.
func stored[E comparable](words map[string]E, wire E) string {
	for w, e := range words {
		if e == wire {
			return w
		}
	}
	return ""
}

// example is the made-up child of the examples: a girl of the template's school year.
func example(t *template, school string) facts {
	birth := time.Date(t.yearFirst.Year()-10, time.May, 3, 0, 0, 0, 0, time.UTC)
	entered := time.Date(t.yearFirst.Year()-3, time.August, 15, 0, 0, 0, 0, time.UTC)
	return facts{first: "Mia", last: "Muster", form: formShe, school: school, year: t.yearName, birth: &birth, entered: &entered}
}

func filled(t *template, text string, f facts) string {
	spans, _ := fill(t.language, text, f)
	return plain(spans)
}

// others are the examples of a boy and of a child for whom the first name stands, so the school sees all three forms before a report does.
func others(t *template, text string, mia facts) []string {
	noah, name := mia, mia
	noah.first, noah.form, name.form = "Noah", formHe, formFirstName
	if a, c := filled(t, text, noah), filled(t, text, name); strings.ReplaceAll(a, noah.first, mia.first) != filled(t, text, mia) || c != filled(t, text, mia) {
		return []string{a, c}
	}
	return nil
}

func templateProto(t *template, school string, past bool, used map[string]int32, begun int32) *learningv1.YearReportTemplate {
	l, mia := languages[t.language], example(t, school)
	out := &learningv1.YearReportTemplate{TemplateId: t.id, AcademicYearId: t.year, YearName: t.yearName, LevelName: t.level, SiteName: t.site, Title: t.title,
		Language: string(t.language), Guide: t.guide, EnclosesOverview: t.encloses, EnclosesYear: t.encloses && t.whole, OpensOn: dateProto(t.opensOn), TeamTeachers: t.teamTeachers, TeamCare: t.teamCare,
		VisibleFrom: dateProtoOrNil(t.visibleFrom), Past: past, Reports: begun, ThreeForms: l.three, RowVersion: t.version, OrderVersion: t.order, UpdatedByName: t.by,
		Stages: stagesProto(t), RemindDays: int32(t.remindDays), CopiedFromYear: t.copiedFrom, YearLine: l.schoolYear + " " + t.yearName, ExampleTitle: t.title + " " + mia.first + " " + mia.last,
		Signer: signerProto[t.signer], SignLine: t.signLine, Dated: t.datedProto(), ReadyForms: l.ready}
	for s, n := range l.names {
		if out.OpeningPlaceholders = append(out.OpeningPlaceholders, "{"+n+"}"); slot(s) < slotModules {
			out.Placeholders = append(out.Placeholders, "{"+n+"}")
		}
	}
	for _, p := range t.team {
		out.Team = append(out.Team, personProto(p))
	}
	for _, x := range t.suggestions {
		out.Suggestions = append(out.Suggestions, suggestionProto(t, x, mia))
	}
	for _, s := range t.sections {
		sp := &learningv1.YearReportSection{SectionId: s.id, Title: s.title, RowVersion: s.version, UpdatedByName: s.by, Archived: s.archived}
		for _, b := range s.blocks {
			bp := &learningv1.YearReportBlock{BlockId: b.id, Kind: kindProto[b.kind], Name: b.name, Heading: b.heading, BeginsWith: beginProto[b.begins], Text: b.text,
				CheckText: b.checkText, MaxLength: int32(b.maxLength), Optional: b.optional, Responsible: responsibleProto[b.responsible], Archived: b.archived,
				ReportsWithText: used[b.id], RowVersion: b.version, UpdatedByName: b.by, ShowsFeedback: b.showsFeedback}
			if b.kind == kindStandard {
				bp.Example, bp.OtherExamples = filled(t, b.text, mia), others(t, b.text, mia)
			}
			if b.ofModules() {
				one, two := mia, mia
				one.modules, two.modules = exampleModules(t, 1), exampleModules(t, 2)
				bp.ModuleSettings = &learningv1.YearReportModuleSettings{Modules: modulesProto[b.modulesOf], SubjectId: b.subjectID, OpeningOne: b.openingOne, OpeningMany: b.openingMany}
				if b.kind == kindSelf {
					one = two
					one.listed = true
				}
				if bp.Example = filled(t, b.openingOne, one); b.kind == kindModules {
					bp.ExampleMany = filled(t, b.openingMany, two)
				}
			}
			for _, p := range b.people {
				bp.People = append(bp.People, personProto(p))
			}
			for _, x := range b.sentences {
				bp.Sentences = append(bp.Sentences, &learningv1.YearReportSentence{SentenceId: x.id, Text: x.text, Archived: x.archived, RowVersion: x.version, UpdatedByName: x.by,
					SuggestOtherLevel: x.otherLevel, SuggestFromGrade: grade(x.fromGrade),
					Example: filled(t, beginsWith(t.language, b.begins, x.text), mia), OtherExamples: others(t, beginsWith(t.language, b.begins, x.text), mia)})
			}
			sp.Blocks = append(sp.Blocks, bp)
		}
		out.Sections = append(out.Sections, sp)
	}
	return out
}

// GetYearReportTemplate reads one template.
func (s *Templates) GetYearReportTemplate(ctx context.Context, req *learningv1.GetYearReportTemplateRequest) (*learningv1.GetYearReportTemplateResponse, error) {
	if !isUUID(req.GetTemplateId()) {
		return nil, bad("template_id")
	}
	out := &learningv1.GetYearReportTemplateResponse{}
	err := s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		t, err := loadTemplate(ctx, tx, now, req.GetTemplateId())
		if err != nil {
			return err
		}
		if t == nil {
			return status.Error(codes.NotFound, "template")
		}
		past, err := isPast(ctx, tx, t, dayOf(now))
		if err != nil {
			return err
		}
		school, err := settings.ReadSchool(ctx, tx)
		if err != nil {
			return err
		}
		used, err := reportsWithText(ctx, tx, t.id)
		if err != nil {
			return err
		}
		var begun int32
		if err := tx.QueryRow(ctx, `SELECT (`+reportsOf+`) FROM year_report_templates t WHERE t.template_id = $1::uuid`, t.id).Scan(&begun); err != nil {
			return err
		}
		children, err := loadChildren(ctx, tx, dayOf(now), t.yearOfIt(), nil)
		if err != nil {
			return err
		}
		coaches := t.coaches(children)
		for i := range t.team {
			t.team[i].coach = coaches[t.team[i].id]
		}
		out.Template = templateProto(t, school.Name, past, used, begun)
		out.Template.Pairs = t.pairs(children)
		out.Template.ModulesOn = s.People.OfferingTexts() != nil
		out.Template.Subjects, err = options(tx.Query(ctx, `SELECT subject_id::text, name FROM subjects ORDER BY name COLLATE "und-x-icu"`))
		if err != nil {
			return err
		}
		out.Template.Sites, err = options(tx.Query(ctx, `SELECT site_id::text, name FROM sites ORDER BY name COLLATE "und-x-icu"`))
		return err
	})
	if err != nil {
		return nil, s.done("reading a template", err)
	}
	return out, nil
}

// coaches are the accounts that coach a child of the template now.
func (t *template) coaches(children []*child) map[string]bool {
	out := map[string]bool{}
	for _, c := range children {
		if c.templateID == t.id && c.leftOn == nil && c.coach.id != "" {
			out[c.coach.id] = true
		}
	}
	return out
}

// isPast reports whether the school year of a template is over: a later one has begun.
func isPast(ctx context.Context, db Querier, t *template, today time.Time) (bool, error) {
	y, ok, err := yearOf(ctx, db, "", today)
	return ok && t.yearFirst.Before(y.first), err
}

// reportsWithText counts for each block the reports that are not finished and hold a text or a chosen sentence of it.
func reportsWithText(ctx context.Context, db Querier, templateID string) (map[string]int32, error) {
	rows, err := db.Query(ctx, `
		SELECT f.block_id::text, count(DISTINCT f.report_id)::int
		FROM year_report_fields f JOIN year_reports r USING (report_id) JOIN year_report_blocks b ON b.block_id = f.block_id JOIN year_report_sections s USING (section_id)
		WHERE s.template_id = $1::uuid AND r.state <> 'FINISHED' AND (f.text <> '' OR f.sentence_id IS NOT NULL) GROUP BY 1`, templateID)
	if err != nil {
		return nil, err
	}
	out := map[string]int32{}
	var id string
	var n int32
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out[id] = n; return nil })
	return out, err
}

// CreateYearReportTemplate copies a starting template into the school's own.
func (s *Templates) CreateYearReportTemplate(ctx context.Context, req *learningv1.CreateYearReportTemplateRequest) (*learningv1.CreateYearReportTemplateResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	st, known := starts[req.GetStart()]
	switch {
	case req.GetCopyFrom() != "" && !isUUID(req.GetCopyFrom()):
		return nil, bad("copy_from")
	case !known && req.GetCopyFrom() == "":
		return nil, bad("start")
	case req.GetLevelId() != "" && !isUUID(req.GetLevelId()):
		return nil, bad("level_id")
	case req.GetSiteId() != "" && !isUUID(req.GetSiteId()):
		return nil, bad("site_id")
	}
	out := &learningv1.CreateYearReportTemplateResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CreateYearReportTemplate", out, func(tx pgx.Tx, now time.Time) error {
		offered, err := settings.ReadLanguages(ctx, tx)
		if err != nil {
			return err
		}
		lang := i18n.Locale(req.GetLanguage())
		if req.GetCopyFrom() == "" && !offered.Offers(lang) {
			return bad("language")
		}
		var level, site bool
		if err := tx.QueryRow(ctx, `
			SELECT $1 = '' OR EXISTS (SELECT 1 FROM school_levels WHERE level_id = NULLIF($1, '')::uuid),
			       $2 = '' OR EXISTS (SELECT 1 FROM sites WHERE site_id = NULLIF($2, '')::uuid)`, req.GetLevelId(), req.GetSiteId()).Scan(&level, &site); err != nil {
			return err
		}
		if !level {
			return bad("level_id")
		}
		if !site {
			return bad("site_id")
		}
		y, ok, err := yearOf(ctx, tx, "", dayOf(now))
		if err != nil {
			return err
		}
		if !ok {
			return status.Error(codes.FailedPrecondition, "no_year")
		}
		opens, err := s.opensOn(ctx, tx, y)
		if err != nil {
			return err
		}
		var id, title string
		remind, stages := 0, newStages()
		if req.GetCopyFrom() != "" {
			var t *template
			if id, t, err = s.copyOf(ctx, tx, now, p, y, req.GetLevelId(), req.GetSiteId(), req.GetCopyFrom()); err == nil {
				title, opens, remind, stages = t.title, t.opensOn, t.remindDays, t.stages
			}
		} else {
			id, err = s.insert(ctx, tx, now, p, y, req.GetLevelId(), req.GetSiteId(), lang, opens, st)
			title = st.title.in(lang)
		}
		if err != nil {
			return err
		}
		out.TemplateId = id
		// Of reports that are open already nobody is told by a template.
		if _, err := tx.Exec(ctx, `UPDATE year_report_templates SET opened_told_at = CASE WHEN opens_on < $2::date THEN $3::timestamptz END WHERE template_id = $1::uuid`, id, iso(dayOf(now)), now); err != nil {
			return err
		}
		if err := queueTimeline(ctx, tx, now, id, opens, remind, stages); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, id, "created", "", title)
	})
	if isUnique(err) {
		return nil, status.Error(codes.AlreadyExists, "template")
	}
	if err != nil {
		return nil, s.done("creating a template", err)
	}
	return out, nil
}

// insert writes a starting template as a template of the school.
func (s *Templates) insert(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, y year, level, site string, lang i18n.Locale, opens time.Time, st start) (string, error) {
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO year_report_templates (academic_year_id, level_id, site_id, title, language, guide, encloses_overview, opens_on, created_by, created_at, updated_by, updated_at)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8::date, $9::uuid, $10, $9::uuid, $10) RETURNING template_id::text`,
		y.id, level, site, st.title.in(lang), string(lang), st.guide.in(lang), st.encloses, iso(opens), p.UserID, now).Scan(&id); err != nil {
		return "", err
	}
	for i, sec := range st.sections {
		var section string
		if err := tx.QueryRow(ctx, `
			INSERT INTO year_report_sections (template_id, position, title, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4::uuid, $5) RETURNING section_id::text`,
			id, i+1, sec.title.in(lang), p.UserID, now).Scan(&section); err != nil {
			return "", err
		}
		for j, b := range sec.blocks {
			block, err := insertBlock(ctx, tx, now, p, section, j+1, blockRow{kind: b.kind, name: b.name.in(lang), heading: b.heading.in(lang), begins: b.begins, text: b.text.in(lang),
				maxLength: b.maxLength, optional: b.optional, responsible: b.responsible, modulesOf: b.modulesOf, openingOne: b.openingOne.in(lang), openingMany: b.openingMany.in(lang), showsFeedback: b.showsFeedback})
			if err != nil {
				return "", err
			}
			for k, x := range b.sentences {
				if err := insertSentence(ctx, tx, now, p, block, k+1, x.in(lang)); err != nil {
					return "", err
				}
			}
		}
	}
	return id, nil
}

// blockRow is what a block stores besides its place.
type blockRow struct {
	kind, name, heading, begins, text, responsible string
	maxLength                                      int
	optional                                       bool
	modulesOf, subjectID, openingOne, openingMany  string
	showsFeedback                                  bool
}

// errTwice: a second block that would take the same modules.
var errTwice = status.Error(codes.FailedPrecondition, "twice")

// twice reports whether another block of the template takes the same modules: two for a subject, or two that take all offerings.
func (t *template) twice(id string, next blockRow) bool {
	offerings := func(kind string, feedback bool) bool {
		return kind == kindOfferings || (kind == kindRunning && feedback)
	}
	for _, s := range t.live() {
		for _, b := range s.blocks {
			if b.archived || b.id == id {
				continue
			}
			if (offerings(next.kind, next.showsFeedback) && offerings(b.kind, b.showsFeedback)) || (next.kind == kindSelf && b.kind == kindSelf) || (next.kind == kindModules && b.kind == kindModules && next.modulesOf == b.modulesOf && next.subjectID == b.subjectID) {
				return true
			}
		}
	}
	return false
}

// row is what a block stores.
func (b *block) row() blockRow {
	return blockRow{kind: b.kind, name: b.name, heading: b.heading, begins: b.begins, text: b.text, responsible: b.responsible, maxLength: b.maxLength, optional: b.optional,
		modulesOf: b.modulesOf, subjectID: b.subjectID, openingOne: b.openingOne, openingMany: b.openingMany, showsFeedback: b.showsFeedback}
}

func insertBlock(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, section string, position int, b blockRow) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO year_report_blocks (section_id, position, kind, name, heading, begins_with, text, max_length, optional, responsible, updated_by, updated_at,
		       modules_of, subject_id, opening_one, opening_many, shows_feedback)
		VALUES ($1::uuid, $2, $3, $4, $5, NULLIF($6, ''), CASE WHEN $3 = 'STANDARD_TEXT' THEN $7::text END, NULLIF($8, 0), $9, NULLIF($10, ''), $11::uuid, $12,
		       NULLIF($13, ''), NULLIF($14, '')::uuid, CASE WHEN $3 IN ('MODULES', 'OFFERINGS', 'SELF_MODULES') THEN $15::text END, CASE WHEN $3 IN ('MODULES', 'OFFERINGS', 'SELF_MODULES') THEN $16::text END, $17)
		RETURNING block_id::text`, section, position, b.kind, b.name, b.heading, b.begins, b.text, b.maxLength, b.optional, b.responsible, p.UserID, now,
		b.modulesOf, b.subjectID, b.openingOne, b.openingMany, b.showsFeedback).Scan(&id)
	return id, err
}

func insertSentence(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, block string, position int, text string) error {
	_, err := tx.Exec(ctx, `INSERT INTO year_report_sentences (block_id, position, text, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4::uuid, $5)`,
		block, position, text, p.UserID, now)
	return err
}

// edit locks a template for a change: the change of one part never waits for a report, only for another change of the template.
// where selects it by one of its parts.
func (s *Templates) edit(ctx context.Context, tx pgx.Tx, now time.Time, where, id, what string) (*template, error) {
	if !isUUID(id) {
		return nil, bad(what + "_id")
	}
	var template string
	err := tx.QueryRow(ctx, `SELECT t.template_id::text FROM year_report_templates t WHERE `+where+` FOR UPDATE OF t`, id).Scan(&template)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, what)
	}
	if err != nil {
		return nil, err
	}
	t, err := loadTemplate(ctx, tx, now, template)
	if err != nil {
		return nil, err
	}
	past, err := isPast(ctx, tx, t, dayOf(now))
	if err != nil {
		return nil, err
	}
	if past {
		return nil, status.Error(codes.FailedPrecondition, "past_year")
	}
	// The part was looked for before the lock was there: somebody may have taken it out while this change waited.
	if where == bySection && !slices.ContainsFunc(t.live(), func(x *section) bool { return x.id == id }) {
		return nil, status.Error(codes.NotFound, what)
	}
	return t, nil
}

const (
	byTemplate   = `t.template_id = $1::uuid`
	bySection    = `t.template_id = (SELECT template_id FROM year_report_sections WHERE section_id = $1::uuid AND archived_at IS NULL)`
	byAnySection = `t.template_id = (SELECT template_id FROM year_report_sections WHERE section_id = $1::uuid)`
	byBlock      = `t.template_id = (SELECT s.template_id FROM year_report_blocks b JOIN year_report_sections s USING (section_id) WHERE b.block_id = $1::uuid)`
	bySentence   = `t.template_id = (SELECT s.template_id FROM year_report_sentences x JOIN year_report_blocks b USING (block_id) JOIN year_report_sections s USING (section_id)
		WHERE x.sentence_id = $1::uuid)`
	bySuggestion = `t.template_id = (SELECT template_id FROM year_report_suggestions WHERE suggestion_id = $1::uuid)`
)

// changed writes the audit row of a change of a template (a section of the settings, field "year_report:<part>:<level · site>") and its live event. The texts of a template are the school's, never a child's.
// former are people the change takes out: their open pages learn of it too.
func (s *Templates) changed(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, templateID, part, before, after string, former ...person) error {
	t, err := loadTemplate(ctx, tx, now, templateID)
	if err != nil {
		return err
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: templateID, Field: "year_report:" + part + ":" + t.scope(), Before: clip(before), After: clip(after)}); err != nil {
		return err
	}
	scopes, err := readers(ctx, tx, templateID)
	if err != nil {
		return err
	}
	for _, x := range former {
		scopes = append(scopes, events.UserScope(x.id))
	}
	slices.Sort(scopes)
	scopes = slices.Compact(scopes)
	payload, err := proto.Marshal(&learningv1.YearReportTemplateChanged{TemplateId: templateID})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventTemplate, EntityID: templateID, RowVersion: now.UnixMilli(), Payload: payload})
}

// clip keeps the audit trail readable: the beginning of a long text says which one it was.
func clip(s string) string {
	const most = 200
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "…"
	}
	return s
}

// SaveYearReportTemplate saves the title, the guide, the enclosure, who signs or from when families read.
func (s *Templates) SaveYearReportTemplate(ctx context.Context, req *learningv1.SaveYearReportTemplateRequest) (*learningv1.SaveYearReportTemplateResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	title, guide, line := strings.TrimSpace(req.GetTitle()), strings.TrimSpace(req.GetGuide()), strings.TrimSpace(req.GetSignLine())
	signer := stored(signerProto, req.GetSigner())
	switch {
	case req.Title != nil && (title == "" || tooLong(title, maxTitle)):
		return nil, bad("title")
	case req.Guide != nil && tooLong(guide, maxGuide):
		return nil, bad("guide")
	case req.Signer != nil && signer == "":
		return nil, bad("signer")
	case req.SignLine != nil && (tooLong(line, maxSignLine) || strings.ContainsAny(line, "\r\n")):
		return nil, bad("sign_line")
	}
	out := &learningv1.SaveYearReportTemplateResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportTemplate", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byTemplate, req.GetTemplateId(), "template")
		if err != nil {
			return err
		}
		if t.version != req.GetRowVersion() {
			return errStale
		}
		today, moved := dayOf(now), false
		type change struct{ part, before, after string }
		var changes []change
		if req.Title != nil && title != t.title {
			changes, t.title = append(changes, change{"title", t.title, title}), title
		}
		if req.Guide != nil && guide != t.guide {
			changes, t.guide = append(changes, change{"guide", t.guide, guide}), guide
		}
		enclosed := t.enclosure()
		if req.EnclosesOverview != nil {
			t.encloses = req.GetEnclosesOverview()
		}
		if req.EnclosesYear != nil {
			t.whole = req.GetEnclosesYear()
		}
		t.whole = t.whole && t.encloses
		if now := t.enclosure(); now != enclosed {
			changes = append(changes, change{"enclosure", enclosed, now})
		}
		if req.Signer != nil && signer != t.signer {
			changes, t.signer = append(changes, change{"signer", t.signer, signer}), signer
		}
		if req.SignLine != nil && line != t.signLine {
			changes, t.signLine = append(changes, change{"sign_line", t.signLine, line}), line
		}
		if d := req.GetVisibleFrom(); d != nil {
			day, ok := dayFrom(d.GetDay())
			if !ok {
				return bad("visible_from")
			}
			if words := dayWords(day); words != dayWords(t.visibleFrom) {
				changes, t.visibleFrom, moved = append(changes, change{"visible_from", dayWords(t.visibleFrom), words}), day, true
			}
		}
		out.RowVersion, out.SavedAt = t.version, stamp(now)
		if len(changes) == 0 {
			return nil
		}
		// Told is told: a day that has come, or none, tells the families of the finished reports now, so it asks first. What day it is the
		// server knows, not the page.
		if moved && !req.GetTellFamilies() && (t.visibleFrom == nil || !t.visibleFrom.After(today)) {
			reports, families, err := waiting(ctx, tx, today, t.id)
			if err != nil {
				return err
			}
			if reports > 0 {
				return status.Error(codes.FailedPrecondition, "tells:"+strconv.Itoa(reports)+":"+strconv.Itoa(families))
			}
		}
		out.RowVersion++
		if _, err := tx.Exec(ctx, `UPDATE year_report_templates SET title = $2, guide = $3, encloses_overview = $4, encloses_year = $10, visible_from = $7::date, signed_by = $8, sign_line = $9, updated_by = $5::uuid, updated_at = $6, row_version = row_version + 1
			WHERE template_id = $1::uuid`, t.id, t.title, t.guide, t.encloses, p.UserID, now, dateOrNil(t.visibleFrom), t.signer, t.signLine, t.whole); err != nil {
			return err
		}
		if moved {
			if err := followDay(ctx, tx, now, p.UserID, t, today); err != nil {
				return err
			}
		}
		for _, c := range changes {
			if err := s.changed(ctx, tx, now, p, t.id, c.part, c.before, c.after); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.done("saving a template", err)
	}
	return out, nil
}

// reportsOf counts the reports a template t cannot go for: those that follow it, and those that hold a text or a note of it from before they got another one.
const reportsOf = `SELECT count(*) FROM year_reports r WHERE r.template_id = t.template_id OR EXISTS (
	SELECT 1 FROM year_report_sections se LEFT JOIN year_report_blocks b USING (section_id) LEFT JOIN year_report_fields f ON f.block_id = b.block_id AND f.report_id = r.report_id
	LEFT JOIN year_report_extras x ON x.section_id = se.section_id AND x.report_id = r.report_id
	LEFT JOIN year_report_notes n ON n.section_id = se.section_id AND n.report_id = r.report_id
	WHERE se.template_id = t.template_id AND (f.field_id IS NOT NULL OR x.extra_id IS NOT NULL OR n.note_id IS NOT NULL))`

// DeleteYearReportTemplate deletes a template that no report uses, so a level or a site it names can go too.
func (s *Templates) DeleteYearReportTemplate(ctx context.Context, req *learningv1.DeleteYearReportTemplateRequest) (*learningv1.DeleteYearReportTemplateResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetTemplateId()) {
		return nil, bad("template_id")
	}
	out := &learningv1.DeleteYearReportTemplateResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "DeleteYearReportTemplate", out, func(tx pgx.Tx, now time.Time) error {
		// The lock keeps a first save from beginning a report with it meanwhile.
		var reports int
		err := tx.QueryRow(ctx, `SELECT (`+reportsOf+`) FROM year_report_templates t WHERE t.template_id = $1::uuid FOR UPDATE OF t`,
			req.GetTemplateId()).Scan(&reports)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "template")
		}
		if err != nil {
			return err
		}
		if reports > 0 {
			return status.Error(codes.FailedPrecondition, "reports:"+strconv.Itoa(reports))
		}
		t, err := loadTemplate(ctx, tx, now, req.GetTemplateId())
		if err != nil {
			return err
		}
		if err := s.changed(ctx, tx, now, p, t.id, "deleted", t.title, ""); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM year_report_templates WHERE template_id = $1::uuid`, t.id)
		return err
	})
	if isForeignKey(err) {
		return nil, errStale // a report was begun with it in this moment
	}
	if err != nil {
		return nil, s.done("deleting a template", err)
	}
	return out, nil
}

// SaveYearReportSection adds or renames a section.
func (s *Templates) SaveYearReportSection(ctx context.Context, req *learningv1.SaveYearReportSectionRequest) (*learningv1.SaveYearReportSectionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.GetTitle())
	if tooLong(title, maxSectionTitle) {
		return nil, bad("title")
	}
	out := &learningv1.SaveYearReportSectionResponse{SectionId: req.GetSectionId()}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportSection", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byTemplate, req.GetTemplateId(), "template")
		if err != nil {
			return err
		}
		out.SavedAt = stamp(now)
		if req.GetSectionId() == "" {
			out.RowVersion = 1
			if err := tx.QueryRow(ctx, `
				INSERT INTO year_report_sections (template_id, position, title, updated_by, updated_at)
				VALUES ($1::uuid, (SELECT coalesce(max(position), 0) + 1 FROM year_report_sections WHERE template_id = $1::uuid), $2, $3::uuid, $4) RETURNING section_id::text`,
				t.id, title, p.UserID, now).Scan(&out.SectionId); err != nil {
				return err
			}
			return s.changed(ctx, tx, now, p, t.id, "section", "", title)
		}
		i := slices.IndexFunc(t.sections, func(x *section) bool { return x.id == req.GetSectionId() && !x.archived })
		if i < 0 {
			return status.Error(codes.NotFound, "section")
		}
		sec := t.sections[i]
		out.RowVersion = sec.version
		switch {
		case sec.version != req.GetRowVersion():
			return errStale
		case sec.title == title:
			return nil
		}
		out.RowVersion++
		if _, err := tx.Exec(ctx, `UPDATE year_report_sections SET title = $2, updated_by = $3::uuid, updated_at = $4, row_version = row_version + 1 WHERE section_id = $1::uuid`,
			sec.id, title, p.UserID, now); err != nil {
			return err
		}
		return s.changed(ctx, tx, now, p, t.id, "section", sec.title, title)
	})
	if err != nil {
		return nil, s.done("saving a section", err)
	}
	return out, nil
}

// checkPeople refuses anyone who is neither a teacher nor care staff; somebody who left meanwhile and is named already may stay.
func checkPeople(ctx context.Context, tx pgx.Tx, ids []string, have []person) ([]person, error) {
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if slices.ContainsFunc(ids, func(id string) bool { return !isUUID(id) }) {
		return nil, bad("people")
	}
	rows, err := tx.Query(ctx, `SELECT `+personColumns+` FROM users u WHERE u.user_id = ANY($1::uuid[]) ORDER BY u.last_name, u.first_name, u.user_id`, ids)
	if err != nil {
		return nil, err
	}
	var out []person
	var p person
	var roles int32
	var active bool
	if _, err := pgx.ForEachRow(rows, []any{&p.id, &p.name, &roles, &active}, func() error {
		p.from(roles, active)
		if !p.active && !slices.ContainsFunc(have, func(x person) bool { return x.id == p.id }) {
			return bad("people")
		}
		out = append(out, p)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(out) != len(ids) {
		return nil, bad("people")
	}
	return out, nil
}

// samePeople compares two lists by who is on them: two people may have the same name.
func samePeople(a, b []person) bool {
	ids := func(ps []person) []string {
		out := make([]string, len(ps))
		for i, p := range ps {
			out[i] = p.id
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(ids(a), ids(b))
}

func names(ps []person) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.name
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// SaveYearReportBlock adds a block or changes one; what is absent stays.
func (s *Templates) SaveYearReportBlock(ctx context.Context, req *learningv1.SaveYearReportBlockRequest) (*learningv1.SaveYearReportBlockResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.SaveYearReportBlockResponse{BlockId: req.GetBlockId()}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportBlock", out, func(tx pgx.Tx, now time.Time) error {
		out.SavedAt = stamp(now)
		if req.GetBlockId() == "" {
			return s.addBlock(ctx, tx, now, p, req, out)
		}
		t, err := s.edit(ctx, tx, now, byBlock, req.GetBlockId(), "block")
		if err != nil {
			return err
		}
		b, _ := t.block(req.GetBlockId())
		if b == nil || b.archived {
			return status.Error(codes.NotFound, "block")
		}
		out.RowVersion = b.version
		if b.version != req.GetRowVersion() {
			return errStale
		}
		before, next := b.row(), b.row()
		if err := next.apply(t.language, req); err != nil {
			return err
		}
		if (next.kind != before.kind || next.modulesOf != before.modulesOf || next.subjectID != before.subjectID || next.showsFeedback != before.showsFeedback) && t.twice(b.id, next) {
			return errTwice
		}
		if next.modulesOf != before.modulesOf || next.subjectID != before.subjectID {
			// The texts are those of the modules it takes now: with other ones they would stand under another subject, before other teachers.
			used, err := reportsWithText(ctx, tx, t.id)
			if err != nil {
				return err
			}
			if n := used[b.id]; n > 0 {
				return status.Error(codes.FailedPrecondition, "has_text:"+strconv.Itoa(int(n)))
			}
		}
		confirms := b.checkText && req.Text != nil
		team, err := s.savePeople(ctx, tx, req.GetPeople(), b)
		if err != nil {
			return err
		}
		if next == before && !confirms && team == nil {
			return nil
		}
		out.RowVersion++
		if _, err := tx.Exec(ctx, `
			UPDATE year_report_blocks SET name = $2, heading = $3, begins_with = NULLIF($4, ''), text = CASE WHEN kind = 'STANDARD_TEXT' THEN $5::text END, check_text = check_text AND NOT $6,
			       max_length = NULLIF($7, 0), optional = $8, responsible = NULLIF($9, ''), updated_by = $10::uuid, updated_at = $11, row_version = row_version + 1,
			       modules_of = NULLIF($12, ''), subject_id = NULLIF($13, '')::uuid, opening_one = CASE WHEN kind IN ('MODULES', 'OFFERINGS', 'SELF_MODULES') THEN $14::text END,
			       opening_many = CASE WHEN kind IN ('MODULES', 'OFFERINGS', 'SELF_MODULES') THEN $15::text END, shows_feedback = $16
			WHERE block_id = $1::uuid`, b.id, next.name, next.heading, next.begins, next.text, confirms, next.maxLength, next.optional, next.responsible, p.UserID, now,
			next.modulesOf, next.subjectID, next.openingOne, next.openingMany, next.showsFeedback); err != nil {
			return err
		}
		was, is := before.words(), next.words()
		if team != nil {
			was, is = was+" · "+names(b.people), is+" · "+names(*team)
		}
		return s.changed(ctx, tx, now, p, t.id, "block", was, is, b.people...)
	})
	if err != nil {
		return nil, s.done("saving a block", err)
	}
	return out, nil
}

// words is a block as the audit trail shows it.
func (b blockRow) words() string {
	parts := []string{b.name}
	for _, x := range []string{b.heading, b.begins, b.text, b.responsible, b.modulesOf, b.openingOne, b.openingMany} {
		if x != "" {
			parts = append(parts, x)
		}
	}
	if b.maxLength > 0 {
		parts = append(parts, strconv.Itoa(b.maxLength))
	}
	if b.optional {
		parts = append(parts, "OPTIONAL")
	}
	if b.showsFeedback {
		parts = append(parts, "FEEDBACK")
	}
	return strings.Join(parts, " · ")
}

// apply takes over what a request sets and checks it for the kind of the block.
func (b *blockRow) apply(lang i18n.Locale, req *learningv1.SaveYearReportBlockRequest) error {
	if req.Name != nil {
		if b.name = strings.TrimSpace(req.GetName()); b.name == "" || tooLong(b.name, maxBlockName) {
			return bad("name")
		}
	}
	if req.Heading != nil {
		if b.heading = strings.TrimSpace(req.GetHeading()); tooLong(b.heading, maxHeading) {
			return bad("heading")
		}
	}
	if req.BeginsWith != nil {
		if b.begins = stored(beginProto, req.GetBeginsWith()); b.begins == "" || b.kind != kindSentence {
			return bad("begins_with")
		}
	}
	if req.Text != nil {
		if b.kind != kindStandard {
			return bad("kind")
		}
		b.text = strings.TrimSpace(req.GetText())
		if err := checkText(lang, b.text, maxText, true); err != nil {
			return err
		}
	}
	if req.MaxLength != nil {
		most := map[string]int{kindFree: maxText, kindSelf: maxText, kindRunning: maxRunning}[b.kind]
		if b.maxLength = int(req.GetMaxLength()); b.maxLength < minLength || b.maxLength > most {
			return bad("max_length")
		}
	}
	if req.MayBeEmpty != nil {
		if b.optional = req.GetMayBeEmpty(); b.optional && b.kind != kindFree {
			return bad("kind")
		}
	}
	if req.ShowsFeedback != nil {
		if b.showsFeedback = req.GetShowsFeedback(); b.showsFeedback && b.kind != kindRunning {
			return bad("kind")
		}
	}
	if req.Responsible != nil {
		if b.responsible = stored(responsibleProto, req.GetResponsible()); b.responsible == "" || b.kind == kindStandard || b.responsible == byTeachers || b.kind == kindModules || b.kind == kindOfferings {
			return bad("responsible")
		}
	}
	if x := req.GetModuleSettings(); x != nil {
		if b.kind != kindModules && b.kind != kindOfferings && b.kind != kindSelf {
			return bad("kind")
		}
		b.openingOne, b.openingMany = strings.TrimSpace(x.GetOpeningOne()), strings.TrimSpace(x.GetOpeningMany())
		if b.kind != kindModules {
			b.openingMany = b.openingOne
		} else {
			b.modulesOf, b.subjectID = stored(modulesProto, x.GetModules()), ""
			if b.modulesOf == ofSubject {
				b.subjectID = x.GetSubjectId()
			}
		}
		for _, text := range []string{b.openingOne, b.openingMany} {
			if err := checkOpening(lang, text); err != nil {
				return err
			}
		}
	}
	if (b.kind == kindModules && b.modulesOf == "") || (b.modulesOf == ofSubject && !isUUID(b.subjectID)) {
		return bad("modules")
	}
	return nil
}

// savePeople replaces the named people of a block; nil when the request leaves them.
func (s *Templates) savePeople(ctx context.Context, tx pgx.Tx, list *learningv1.YearReportPeopleList, b *block) (*[]person, error) {
	if list == nil {
		return nil, nil
	}
	next, err := checkPeople(ctx, tx, list.GetUserIds(), b.people)
	if err != nil {
		return nil, err
	}
	if samePeople(next, b.people) {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM year_report_people WHERE block_id = $1::uuid`, b.id); err != nil {
		return nil, err
	}
	for _, x := range next {
		if _, err := tx.Exec(ctx, `INSERT INTO year_report_people (block_id, user_id) VALUES ($1::uuid, $2::uuid)`, b.id, x.id); err != nil {
			return nil, err
		}
	}
	return &next, nil
}

func (s *Templates) addBlock(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, req *learningv1.SaveYearReportBlockRequest, out *learningv1.SaveYearReportBlockResponse) error {
	t, err := s.edit(ctx, tx, now, bySection, req.GetSectionId(), "section")
	if err != nil {
		return err
	}
	row := blockRow{kind: stored(kindProto, req.GetKind())}
	switch row.kind {
	case kindSentence:
		row.begins, row.responsible = beginFirstName, byCoach
	case kindStandard:
	case kindFree:
		row.responsible, row.maxLength = byCoach, defaultLength
	case kindRunning:
		row.responsible, row.maxLength = byCoach, defaultRunning
		row.showsFeedback = s.People.OfferingTexts() != nil && !t.twice("", blockRow{kind: kindOfferings})
	case kindSelf:
		if s.People.OfferingTexts() == nil {
			return status.Error(codes.FailedPrecondition, "no_modules")
		}
		row.responsible, row.maxLength, row.openingOne = byCoach, defaultLength, textSelf.in(t.language)
		row.openingMany = row.openingOne
	case kindModules, kindOfferings:
		if s.People.OfferingTexts() == nil {
			return status.Error(codes.FailedPrecondition, "no_modules")
		}
		row.responsible = byTeachers
		if row.openingOne, row.openingMany = textModule.in(t.language), textModules.in(t.language); row.kind == kindOfferings {
			row.openingOne = textOffering.in(t.language)
			row.openingMany = row.openingOne
		}
	default:
		return bad("kind")
	}
	if err := row.apply(t.language, req); err != nil {
		return err
	}
	if row.name == "" {
		return bad("name")
	}
	if t.twice("", row) {
		return errTwice
	}
	var position int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position), 0) + 1 FROM year_report_blocks WHERE section_id = $1::uuid`, req.GetSectionId()).Scan(&position); err != nil {
		return err
	}
	if out.BlockId, err = insertBlock(ctx, tx, now, p, req.GetSectionId(), position, row); err != nil {
		return err
	}
	out.RowVersion = 1
	words := row.words()
	people, err := s.savePeople(ctx, tx, req.GetPeople(), &block{id: out.BlockId})
	if err != nil {
		return err
	}
	if people != nil {
		words += " · " + names(*people)
	}
	return s.changed(ctx, tx, now, p, t.id, "block", "", words)
}

// GetYearReportPeople reads who can write and whom the template proposes for its team.
func (s *Templates) GetYearReportPeople(ctx context.Context, req *learningv1.GetYearReportPeopleRequest) (*learningv1.GetYearReportPeopleResponse, error) {
	if !isUUID(req.GetTemplateId()) {
		return nil, bad("template_id")
	}
	out := &learningv1.GetYearReportPeopleResponse{}
	err := s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		t, err := loadTemplate(ctx, tx, now, req.GetTemplateId())
		if err != nil {
			return err
		}
		if t == nil {
			return status.Error(codes.NotFound, "template")
		}
		rows, err := tx.Query(ctx, `SELECT `+personColumns+` FROM users u WHERE u.status = 'ACTIVE' AND u.roles & $1 <> 0
			ORDER BY u.last_name COLLATE "und-x-icu", u.first_name COLLATE "und-x-icu", u.user_id`, int32(authz.RoleTeacher|authz.RoleCareStaff))
		if err != nil {
			return err
		}
		teachers := map[string]bool{}
		var p person
		var roles int32
		var active bool
		if _, err := pgx.ForEachRow(rows, []any{&p.id, &p.name, &roles, &active}, func() error {
			p.from(roles, active)
			teachers[p.id] = p.teacher
			out.People = append(out.People, personProto(p))
			return nil
		}); err != nil {
			return err
		}
		children, err := loadChildren(ctx, tx, dayOf(now), year{id: t.year, name: t.yearName, first: t.yearFirst, last: t.yearLast}, nil)
		if err != nil {
			return err
		}
		proposed, coaches := map[string]bool{}, t.coaches(children)
		for _, c := range children {
			if c.templateID != t.id || c.leftOn != nil {
				continue
			}
			for _, id := range []string{c.coach.id, c.classTeacher.id} {
				proposed[id] = teachers[id]
			}
		}
		for _, x := range out.People {
			x.Coach = coaches[x.UserId]
			if proposed[x.UserId] {
				out.ProposedUserIds = append(out.ProposedUserIds, x.UserId)
			}
		}
		return nil
	})
	if err != nil {
		return nil, s.done("reading the people", err)
	}
	return out, nil
}

// SaveYearReportTeam saves the people who may write in every report of the template.
func (s *Templates) SaveYearReportTeam(ctx context.Context, req *learningv1.SaveYearReportTeamRequest) (*learningv1.SaveYearReportTeamResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.SaveYearReportTeamResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportTeam", out, func(tx pgx.Tx, now time.Time) error {
		t, err := s.edit(ctx, tx, now, byTemplate, req.GetTemplateId(), "template")
		if err != nil {
			return err
		}
		if t.version != req.GetRowVersion() {
			return errStale
		}
		next, err := checkPeople(ctx, tx, req.GetUserIds(), t.team)
		if err != nil {
			return err
		}
		was, is := teamWords(t.teamTeachers, t.teamCare, t.team), teamWords(req.GetTeachers(), req.GetCare(), next)
		out.RowVersion, out.SavedAt = t.version, stamp(now)
		if t.teamTeachers == req.GetTeachers() && t.teamCare == req.GetCare() && samePeople(next, t.team) {
			return nil
		}
		out.RowVersion++
		if _, err := tx.Exec(ctx, `UPDATE year_report_templates SET team_teachers = $2, team_care = $3, updated_by = $4::uuid, updated_at = $5, row_version = row_version + 1
			WHERE template_id = $1::uuid`, t.id, req.GetTeachers(), req.GetCare(), p.UserID, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM year_report_team WHERE template_id = $1::uuid`, t.id); err != nil {
			return err
		}
		for _, x := range next {
			if _, err := tx.Exec(ctx, `INSERT INTO year_report_team (template_id, user_id) VALUES ($1::uuid, $2::uuid)`, t.id, x.id); err != nil {
				return err
			}
		}
		return s.changed(ctx, tx, now, p, t.id, "team", was, is, t.team...)
	})
	if err != nil {
		return nil, s.done("saving the team", err)
	}
	return out, nil
}

func teamWords(teachers, care bool, team []person) string {
	var groups []string
	if teachers {
		groups = append(groups, "TEACHER")
	}
	if care {
		groups = append(groups, "CARE_STAFF")
	}
	return strings.Join(groups, "+") + " · " + names(team)
}
