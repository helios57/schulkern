package yearreport

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

var (
	errDenied  = status.Error(codes.PermissionDenied, "year_report")
	errNotOpen = status.Error(codes.FailedPrecondition, "not_open")
)

// view is a report as a caller may see it.
type view struct {
	year     year
	template *template
	child    *child
	rights   rights
	// tick: the caller sees and sets how the texts speak of the child.
	tick bool
	// final: the report is finished, there is no draft; readsFinished: she reads finished reports of this template.
	final, readsFinished bool
	chapters             []*chapter
	// school is the name of the school, for the texts of the fields that are listed.
	school string
	// admins answer for a report without a coach.
	admins []person
	// overview is the enclosure as it stands, once somebody asked for it (enclose).
	overview *learningv1.YearReportOverview
	// end is how the report ends, for whoever finishes it (ends).
	end ending
	// caller is the account that asks.
	caller string
}

// open loads the report of a child for a caller and decides what she may see of it. A child without a template, or one that is unknown,
// looks like one the caller has no part in.
func (s *Reports) open(ctx context.Context, db pgx.Tx, p session.Principal, now time.Time, studentID, yearID string) (*view, error) {
	if !isUUID(studentID) {
		return nil, bad("student_id")
	}
	if yearID != "" && !isUUID(yearID) {
		return nil, bad("academic_year_id")
	}
	today := dayOf(now)
	y, ok, err := yearOf(ctx, db, yearID, today)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errDenied
	}
	children, err := loadChildren(ctx, db, today, y, []string{studentID})
	if err != nil {
		return nil, err
	}
	if len(children) == 0 || children[0].templateID == "" {
		return nil, errDenied
	}
	v := &view{year: y, child: children[0], caller: p.UserID}
	if v.template, err = loadTemplate(ctx, db, now, v.child.templateID); err != nil {
		return nil, err
	}
	if v.template == nil {
		return nil, errStale // deleted since the child was read, a moment ago
	}
	if err := s.attended(ctx, db, now, y, map[string]*template{v.template.id: v.template}, children); err != nil {
		return nil, err
	}
	who, err := callerOf(ctx, db, p, today)
	if err != nil {
		return nil, err
	}
	v.rights = who.rightsOn(v.template, v.child)
	v.final = v.child.report.finished()
	v.readsFinished = who.readsFinished(v.template) && !v.child.kept[who.id]
	switch {
	case who.opens(v.template, v.child, v.rights):
	case v.rights.early:
		return nil, errNotOpen
	default:
		return nil, errDenied
	}
	if v.final {
		return v, nil
	}
	if v.tick = who.admin; !v.tick && v.rights.coach {
		if v.tick, err = who.isCoachToday(ctx, db, studentID); err != nil {
			return nil, err
		}
	}
	school, err := settings.ReadSchool(ctx, db)
	if err != nil {
		return nil, err
	}
	admins, err := schoolAdmins(ctx, db, now)
	if err != nil {
		return nil, err
	}
	v.admins, v.chapters = admins, render(v.template, v.child, school.Name, admins)
	return v, nil
}

var stateProto = map[state]learningv1.YearReportFieldState{
	automatic: learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_AUTOMATIC,
	open:      learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OPEN,
	written:   learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_WRITTEN,
	omitted:   learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OMITTED,
	empty:     learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_EMPTY,
	draft:     learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_DRAFT,
}

var partProto = map[string]learningv1.YearReportFieldPart{
	partText:     learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_UNSPECIFIED,
	partOpening:  learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_OPENING,
	partGeneral:  learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_GENERAL,
	partPersonal: learningv1.YearReportFieldPart_YEAR_REPORT_FIELD_PART_PERSONAL,
}

// keyFrom is the key a request names.
func keyFrom(k *learningv1.YearReportFieldKey) fieldKey {
	return fieldKey{block: k.GetBlockId(), item: k.GetItemId(), part: stored(partProto, k.GetPart())}
}

func (k fieldKey) proto() *learningv1.YearReportFieldKey {
	return &learningv1.YearReportFieldKey{BlockId: k.block, ItemId: k.item, Part: partProto[k.part]}
}

func (v *view) fieldProto(f *field, school, callerID string) *learningv1.YearReportField {
	out := &learningv1.YearReportField{Key: f.key.proto(), Kind: kindProto[f.block.kind], Name: f.name(), Heading: f.block.heading, State: stateProto[f.state],
		Adapted: f.adapted, Optional: f.optional(), NoModule: f.noModule, MaxLength: int32(f.limit()), SentenceId: f.saved.sentence, UpdatedByName: f.saved.by, RowVersion: f.saved.version}
	if f.block.kind == kindFrozen {
		// A text of a correction stands for itself: it is no list to choose from, and nobody has to write it.
		out.Kind, out.Optional = learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT, false
	}
	if f.block.kind == kindExtra {
		out.Kind, out.Extra = learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_FREE_TEXT, true
		if len(f.block.people) > 0 {
			out.ResponsibleUserId = f.block.people[0].id
		}
	}
	for _, s := range f.spans {
		out.Spans = append(out.Spans, &learningv1.YearReportSpan{Text: s.text, Filled: s.filled})
	}
	if f.missing.birth {
		out.Missing = append(out.Missing, learningv1.YearReportFact_YEAR_REPORT_FACT_BIRTH_DATE)
	}
	if f.missing.entered {
		out.Missing = append(out.Missing, learningv1.YearReportFact_YEAR_REPORT_FACT_ENTERED_ON)
	}
	if f.fresh != "" {
		out.Suggestion = &learningv1.YearReportSuggestion{Text: f.fresh}
	}
	if f.block.kind != kindStandard && (f.key.part != partOpening || f.state == open) {
		for _, p := range f.responsible {
			out.Responsible = append(out.Responsible, p.name)
			out.Mine = out.Mine || p.id == callerID
		}
	}
	if f.saved.version > 0 {
		out.UpdatedAt = timestamppb.New(f.saved.at)
	}
	if f.block.kind == kindSentence {
		fs := v.child.facts(school, v.year.name)
		for _, x := range f.block.sentences {
			if x.archived {
				continue
			}
			// A sentence that waits for a fact is shown with the gap: choosing it leaves the field open until the fact is there.
			spans, _ := fill(v.template.language, beginsWith(v.template.language, f.block.begins, x.text), fs)
			out.Choices = append(out.Choices, &learningv1.YearReportChoice{SentenceId: x.id, Text: plain(spans)})
			if x.id == f.suggested.id {
				out.Suggestion = &learningv1.YearReportSuggestion{Text: plain(spans), SentenceId: x.id, Because: f.because}
			}
		}
	}
	if f.block.kind == kindRunning && !f.aside {
		out.Offered = v.template.offered(v.child, v.child.facts(school, v.year.name))
	}
	return out
}

// fieldsProto are the fields of a chapter that the caller reads. The feedback beside a running text belongs to the text for whoever writes it;
// its teachers get their parts as fields.
func (v *view) fieldsProto(ch *chapter, school, callerID string) []*learningv1.YearReportField {
	var out []*learningv1.YearReportField
	var text *learningv1.YearReportField
	for _, f := range ch.fields {
		switch {
		case !v.rights.reads(f):
		case f.aside && text != nil && text.Key.BlockId == f.key.block:
			var last *learningv1.YearReportFeedback
			if n := len(text.Feedback); n > 0 && text.Feedback[n-1].ModuleId == f.key.item {
				last = text.Feedback[n-1]
			}
			if x := feedbackOf(last, f); last == nil {
				text.Feedback = append(text.Feedback, x)
			}
		default:
			if out = append(out, v.fieldProto(f, school, callerID)); f.block.kind == kindRunning && !f.aside {
				text = out[len(out)-1]
			}
		}
	}
	return out
}

// form is what is left to check after the last change of the child's name or form, for whoever answers for the report, and the tick for the
// coach the child has today: a former coach checks her texts too, but does not learn how today's texts speak of the child.
func (v *view) form() *learningv1.YearReportForm {
	out := &learningv1.YearReportForm{}
	if v.tick {
		out.FirstName = &v.child.firstName
	}
	r := v.child.report
	if r == nil || r.changed == nil || (r.seen != nil && !r.seen.Before(*r.changed)) {
		return out
	}
	for _, ch := range v.chapters {
		for _, f := range ch.fields {
			if f.saved.text == nil || *f.saved.text == "" || f.saved.omitted || f.saved.at.After(*r.changed) {
				continue
			}
			if out.ToCheck++; out.First == nil {
				out.First = f.key.proto()
			}
		}
	}
	return out
}

// GetYearReport reads the report of one child as the caller may see it.
func (s *Reports) GetYearReport(ctx context.Context, req *learningv1.GetYearReportRequest) (*learningv1.GetYearReportResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.GetYearReportResponse{}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
		if err != nil {
			return err
		}
		if v.rights.none() && !v.rights.reader && !v.final && !v.readsFinished {
			return errDenied
		}
		school, err := settings.ReadSchool(ctx, tx)
		if err != nil {
			return err
		}
		c, t := v.child, v.template
		r := &learningv1.YearReport{StudentId: c.id, FirstName: c.first, LastName: c.last, Grade: int32(c.grade), ClassName: c.class, AcademicYearId: v.year.id,
			YearName: v.year.name, Title: t.title, Language: string(t.language), Guide: t.guide, Whole: v.rights.whole}
		for _, ch := range v.chapters {
			cp := &learningv1.YearReportChapter{SectionId: ch.id, Title: ch.title, Fields: v.fieldsProto(ch, school.Name, p.UserID)}
			if len(cp.Fields) > 0 {
				r.Sections = append(r.Sections, cp)
			}
		}
		if v.rights.whole {
			done, total := progress(v.chapters, false)
			r.Done, r.Total, r.CoachName, r.LevelName, r.SiteName = int32(done), int32(total), c.coach.name, t.level, t.site
			if err := s.enclose(ctx, tx, now, v); err != nil {
				return err
			}
			r.Overview = v.overview
			if !v.final && !c.report.correcting() {
				if r.Teachers, err = loadTeachers(ctx, tx, now); err != nil {
					return err
				}
			}
		}
		if v.rights.whole && len(v.child.report.versionsOf()) == 0 {
			i, due := t.stageOf(c, t.parts(c, v.chapters, v.admins))
			r.Stage = &learningv1.YearReportTimelineStage{Stage: stageProto(i), Name: t.stages[i].name, Used: true, DueOn: dateProtoOrNil(due)}
		}
		if r.Reading, err = v.readingProto(ctx, tx); err != nil {
			return err
		}
		if v.rights.coach && len(v.child.report.versionsOf()) == 0 {
			if r.OtherTemplate, err = otherTemplate(ctx, tx, v); err != nil {
				return err
			}
		}
		if v.rights.whole && len(v.child.report.versionsOf()) == 0 {
			if r.Outside, err = outside(ctx, tx, now, v, school.Name); err != nil {
				return err
			}
		}
		if v.rights.coach && !v.final {
			if r.Form = v.form(); v.child.report.correcting() {
				r.Form.FirstName = nil // it changes no text of a correction any more, so it is not offered
			}
		}
		if last, ok := c.report.last(); ok {
			r.Version, r.Correcting = versionProto(last, c.report.versions, true), c.report.correcting()
			r.FamilyReads = int32(familyReads(c.report.versions, dayOf(now)))
			if v.rights.coach {
				r.WithdrawsEarlier, r.Withdrawn = c.report.withdraws, withdrawnProto(c.report.versions, p.Roles.Has(authz.RoleSchoolAdmin))
			}
			r.Title, r.Language = last.content.GetTemplateTitle(), last.content.GetLanguage()
			if v.rights.whole || v.final || v.rights.none() {
				r.Overview = last.content.GetOverview()
			}
			// Who may not write in the correction reads the finished version, also while the correction is open.
			if v.final || v.rights.none() {
				r.Text, r.Guide = readText(last.content), ""
				r.TextTitle, r.YearLine = last.content.GetTitle(), yearLine(last.content)
				if r.End, err = s.endProto(ctx, tx, c.report.id, last); err != nil {
					return err
				}
			}
		}
		r.CanFinish = v.rights.coach
		out.Report = r
		return nil
	})
	if err != nil {
		return nil, s.done("reading a report", err)
	}
	return out, nil
}

// ListStudentYearReports lists the finished reports of a child for the staff who read them.
func (s *Reports) ListStudentYearReports(ctx context.Context, req *learningv1.ListStudentYearReportsRequest) (*learningv1.ListStudentYearReportsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, bad("student_id")
	}
	out := &learningv1.ListStudentYearReportsResponse{}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		who, err := callerOf(ctx, tx, p, dayOf(now))
		if err != nil {
			return err
		}
		kept, err := people.KeptFrom(ctx, tx, dayOf(now), []string{req.GetStudentId()})
		if err != nil {
			return err
		}
		if (!who.office && !who.teacher) || kept[req.GetStudentId()][p.UserID] {
			return errDenied
		}
		rows, err := tx.Query(ctx, `
			SELECT r.report_id::text, r.academic_year_id::text, y.name FROM year_reports r JOIN academic_years y USING (academic_year_id)
			WHERE r.student_id = $1::uuid AND EXISTS (SELECT 1 FROM year_report_versions v WHERE v.report_id = r.report_id) ORDER BY y.period DESC`, req.GetStudentId())
		if err != nil {
			return err
		}
		var ids []string
		var id string
		var x learningv1.StudentYearReport
		if _, err := pgx.ForEachRow(rows, []any{&id, &x.AcademicYearId, &x.YearName}, func() error {
			ids = append(ids, id)
			out.Reports = append(out.Reports, &learningv1.StudentYearReport{AcademicYearId: x.AcademicYearId, YearName: x.YearName})
			return nil
		}); err != nil {
			return err
		}
		versions, err := loadVersions(ctx, tx, ids)
		for i, id := range ids {
			last := versions[id][len(versions[id])-1]
			out.Reports[i].Title, out.Reports[i].FinishedOn = last.content.GetTemplateTitle(), dateProto(dayOf(last.finished))
		}
		return err
	})
	if err != nil {
		return nil, s.done("listing the reports of a child", err)
	}
	return out, nil
}

// find is the field of a key.
func (v *view) find(k fieldKey) *field {
	for _, ch := range v.chapters {
		for _, f := range ch.fields {
			if f.key == k {
				return f
			}
		}
	}
	return nil
}

// change is what a save does with a field.
type change struct {
	sentence   string
	text, auto *string
	omitted    bool
}

// changeOf reads what a request wants of a field; what it does not name stays as it is.
func changeOf(req *learningv1.SaveYearReportFieldRequest, f *field) (change, error) {
	next := change{sentence: f.saved.sentence, text: f.saved.text, auto: f.saved.auto, omitted: f.saved.omitted}
	switch x := req.GetChange().(type) {
	case *learningv1.SaveYearReportFieldRequest_SentenceId:
		s, ok := f.block.sentence(x.SentenceId)
		if !ok || s.archived || f.block.kind != kindSentence {
			return next, bad("sentence")
		}
		next = change{sentence: s.id}
	case *learningv1.SaveYearReportFieldRequest_Text:
		text := strings.TrimSpace(x.Text)
		if n := utf8.RuneCountInString(text); n > f.limit() {
			return next, bad("too_long:" + strconv.Itoa(n) + ":" + strconv.Itoa(f.limit()))
		}
		next.text, next.omitted = &text, false
		if f.key.part == partOpening {
			next.auto = &f.auto
		}
	case *learningv1.SaveYearReportFieldRequest_Reset_:
		next.text, next.auto = nil, nil
	case *learningv1.SaveYearReportFieldRequest_Omit:
		next.omitted = x.Omit
	default:
		return next, bad("change")
	}
	return next, nil
}

// lockReport locks the report of a child and year, and begins it with the first save: two first saves at once make one report.
//
// The one lock order of the year reports is the template, then its reports: a change of a template (Templates.edit) holds the template and then touches
// reports, so whoever writes in a report takes the template first too. It keeps the template from changing until the report is written (which modules a
// block takes, the day of the families); two people writing in reports never wait for each other here. templates are that of the report and, for a
// change of it, the other one. A report that got another template meanwhile, or a template that is gone, is stale.
func lockReport(ctx context.Context, tx pgx.Tx, now time.Time, studentID, yearID, templateID string, others ...string) (id string, err error) {
	templates := append([]string{templateID}, others...)
	tag, err := tx.Exec(ctx, `SELECT 1 FROM year_report_templates WHERE template_id = ANY($1::uuid[]) ORDER BY template_id FOR SHARE`, templates)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != int64(len(templates)) {
		return "", errStale
	}
	if _, err := tx.Exec(ctx, `INSERT INTO year_reports (student_id, academic_year_id, template_id, created_at) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)
		ON CONFLICT (student_id, academic_year_id) DO NOTHING`, studentID, yearID, templateID, now); err != nil {
		return "", err
	}
	var follows string
	if err := tx.QueryRow(ctx, `SELECT report_id::text, template_id::text FROM year_reports WHERE student_id = $1::uuid AND academic_year_id = $2::uuid FOR UPDATE`, studentID, yearID).Scan(&id, &follows); err != nil {
		return "", err
	}
	if follows != templateID {
		return "", errStale
	}
	return id, nil
}

// SaveYearReportField saves one field with the version it was opened with.
func (s *Reports) SaveYearReportField(ctx context.Context, req *learningv1.SaveYearReportFieldRequest) (*learningv1.SaveYearReportFieldResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.SaveYearReportFieldResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveYearReportField", out, func(tx pgx.Tx, now time.Time) error {
		// What may be saved is decided once without a lock, so a refused save makes no report, and once more under it.
		v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
		if err != nil {
			return err
		}
		k := keyFrom(req.GetKey())
		if v.rights.none() {
			return errDenied
		}
		if v.final {
			return errFinished
		}
		if f := v.find(k); f == nil {
			// None of the report, or its template went while it was read.
			var there bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM year_report_templates WHERE template_id = $1::uuid)`, v.template.id).Scan(&there); err != nil {
				return err
			}
			if !there {
				return errStale
			}
			return bad("field")
		} else if !v.rights.reads(f) {
			return errDenied
		}
		reportID, err := lockReport(ctx, tx, now, v.child.id, v.year.id, v.template.id)
		if isForeignKey(err) {
			return errStale // the template was deleted a moment ago
		}
		if err != nil {
			return err
		}
		if v, err = s.open(ctx, tx, p, now, v.child.id, v.year.id); err != nil {
			return err
		}
		if v.final {
			return errFinished
		}
		f := v.find(k)
		if f == nil {
			return bad("field")
		}
		if !v.rights.reads(f) {
			return errDenied
		}
		if f.saved.version != req.GetRowVersion() {
			return errStale
		}
		next, err := changeOf(req, f)
		if err != nil {
			return err
		}
		out.RowVersion, out.SavedAt = f.saved.version+1, stamp(now)
		if f.summary() && !sameText(next.text, f.saved.text) {
			// The personal sentences are the year summary: written there, so there is one text wherever it is read.
			text := ""
			if next.text != nil {
				text = *next.text
			}
			m := f.modules[0]
			saved, err := s.People.OfferingTexts().SavePersonal(ctx, tx, now, p.UserID, v.child.id, m.ID, v.year.id, text, m.Personal.Version)
			if errors.Is(err, people.ErrTextStale) {
				return errStale
			}
			// Its version is the one of the summary and of the row in the report together; a text that is the same keeps it.
			out.RowVersion = f.saved.version + saved - m.Personal.Version
			if err != nil || next.omitted == f.saved.omitted {
				return errors.Join(err, s.touched(ctx, tx, now, reportID, v))
			}
			next.text = nil
			out.RowVersion++
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO year_report_fields (report_id, block_id, sentence_id, text, omitted, written_by, updated_by, updated_at, item_id, part, auto_text, extra_id)
			VALUES ($1::uuid, CASE WHEN NOT $11 THEN $2::uuid END, NULLIF($3, '')::uuid, $4, $5, $6::uuid, $6::uuid, $7, NULLIF($8, '')::uuid, $9, $10, CASE WHEN $11 THEN $2::uuid END)
			ON CONFLICT ON CONSTRAINT year_report_fields_once DO UPDATE SET sentence_id = EXCLUDED.sentence_id, text = EXCLUDED.text, auto_text = EXCLUDED.auto_text, omitted = EXCLUDED.omitted,
			       updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at, row_version = year_report_fields.row_version + 1`,
			reportID, k.block, next.sentence, next.text, next.omitted, p.UserID, now, k.item, k.part, next.auto, f.block.kind == kindExtra || f.block.extra); err != nil {
			return err
		}
		return s.touched(ctx, tx, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("saving a field", err)
	}
	return out, nil
}

// touched counts the change of a report and tells the open pages.
// What the coach, or whoever acts for her, does after the second reading closes it for good (changed_since_read); it is decided in the statement that counts the
// change, on the state the report has then.
func (s *Reports) touched(ctx context.Context, tx pgx.Tx, now time.Time, reportID string, v *view) error {
	var version int64
	if err := tx.QueryRow(ctx, `UPDATE year_reports SET content_version = content_version + 1, row_version = row_version + 1,
		changed_since_read = changed_since_read OR (state = 'READ' AND $2 AND reader_user_id IS DISTINCT FROM $3::uuid) WHERE report_id = $1::uuid RETURNING row_version`,
		reportID, v.rights.coach, v.caller).Scan(&version); err != nil {
		return err
	}
	return reportChanged(ctx, tx, now, v.template.id, v.child.id, v.year.id, version)
}

// SetFirstNameForm sets the tick *Im Bericht Vorname statt sie/er*: the child's coach (and deputy) and the office.
func (s *Reports) SetFirstNameForm(ctx context.Context, req *learningv1.SetFirstNameFormRequest) (*learningv1.SetFirstNameFormResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, bad("student_id")
	}
	out := &learningv1.SetFirstNameFormResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetFirstNameForm", out, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		who, err := callerOf(ctx, tx, p, today)
		if err != nil {
			return err
		}
		if !who.office {
			if coach, err := who.isCoachToday(ctx, tx, req.GetStudentId()); err != nil {
				return err
			} else if !coach {
				return status.Error(codes.PermissionDenied, "tick")
			}
		}
		err = people.SetFirstNameForm(ctx, tx, now, today, s.People, people.Actor{UserID: p.UserID, Roles: p.Roles}, req.GetStudentId(), req.GetFirstName())
		if errors.Is(err, people.ErrNotFound) {
			return status.Error(codes.NotFound, "student")
		}
		return err
	})
	if err != nil {
		return nil, s.done("setting the form of a child", err)
	}
	return out, nil
}

// SeeYearReportFacts clicks the note about a changed name or form away.
func (s *Reports) SeeYearReportFacts(ctx context.Context, req *learningv1.SeeYearReportFactsRequest) (*learningv1.SeeYearReportFactsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.SeeYearReportFactsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SeeYearReportFacts", out, func(tx pgx.Tx, now time.Time) error {
		v, err := s.open(ctx, tx, p, now, req.GetStudentId(), req.GetAcademicYearId())
		if err != nil {
			return err
		}
		if !v.rights.coach {
			return errDenied
		}
		if v.final {
			return errFinished
		}
		if v.child.report == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE year_reports SET facts_seen_at = $2 WHERE report_id = $1::uuid`, v.child.report.id, now); err != nil {
			return err
		}
		return reportChanged(ctx, tx, now, v.template.id, v.child.id, v.year.id, v.child.report.version)
	})
	if err != nil {
		return nil, s.done("clicking a note away", err)
	}
	return out, nil
}

// FactsChanged follows a change of the students' master data (people.ReportFollower): after another name or form the coach of a begun
// report is asked to check what was written by hand, in a finished one once it is corrected, and every open page of these children loads again.
func FactsChanged(ctx context.Context, tx pgx.Tx, now time.Time, form, days []string) error {
	if _, err := tx.Exec(ctx, `UPDATE year_reports SET facts_changed_at = $2, row_version = row_version + CASE state WHEN 'FINISHED' THEN 0 ELSE 1 END
		WHERE student_id = ANY($1::uuid[])`, form, now); err != nil {
		return err
	}
	ids := slices.Concat(form, days)
	if len(ids) == 0 {
		return nil
	}
	// The current year, and every earlier one with a report of theirs that is not finished yet.
	rows, err := tx.Query(ctx, `
		SELECT academic_year_id::text FROM (SELECT academic_year_id FROM released_years WHERE lower(period) <= $2::date ORDER BY period DESC LIMIT 1) now
		UNION SELECT academic_year_id::text FROM year_reports WHERE student_id = ANY($1::uuid[]) AND state <> 'FINISHED'`, ids, iso(dayOf(now)))
	if err != nil {
		return err
	}
	years, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range years {
		y, ok, err := yearOf(ctx, tx, id, dayOf(now))
		if err != nil || !ok {
			return err
		}
		children, err := loadChildren(ctx, tx, dayOf(now), y, ids)
		if err != nil {
			return err
		}
		for _, c := range children {
			if c.templateID == "" {
				continue
			}
			version := now.UnixMilli()
			if c.report != nil {
				version = c.report.version
			}
			if err := reportChanged(ctx, tx, now, c.templateID, c.id, y.id, version); err != nil {
				return err
			}
		}
	}
	return nil
}

// ListYearReports lists the reports of a school year: all of them for the office, for a teacher and care staff those they may open as a
// whole.
func (s *Reports) ListYearReports(ctx context.Context, req *learningv1.ListYearReportsRequest) (*learningv1.ListYearReportsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetAcademicYearId() != "" && !isUUID(req.GetAcademicYearId()) {
		return nil, bad("academic_year_id")
	}
	out := &learningv1.ListYearReportsResponse{NoTemplate: true}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		y, ok, err := yearOf(ctx, tx, req.GetAcademicYearId(), today)
		if err != nil || !ok {
			return err
		}
		out.AcademicYearId, out.YearName = y.id, y.name
		who, err := callerOf(ctx, tx, p.InView(req.GetView()), today)
		if err != nil {
			return err
		}
		// Also while the new school year has no template: the reports of the earlier ones stay findable.
		rows, err := tx.Query(ctx, `SELECT y.academic_year_id::text, y.name FROM released_years y WHERE EXISTS (SELECT 1 FROM year_reports r WHERE r.academic_year_id = y.academic_year_id)
			OR EXISTS (SELECT 1 FROM year_report_templates t WHERE t.academic_year_id = y.academic_year_id) ORDER BY y.period DESC`)
		if err != nil {
			return err
		}
		if out.Years, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*learningv1.YearReportOption, error) {
			var o learningv1.YearReportOption
			return &o, r.Scan(&o.Id, &o.Name)
		}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `
			SELECT t.template_id::text FROM year_report_templates t LEFT JOIN school_levels l ON l.level_id = t.level_id LEFT JOIN sites s ON s.site_id = t.site_id
			WHERE t.academic_year_id = $1::uuid ORDER BY l.grade_from NULLS LAST, s.name COLLATE "und-x-icu" NULLS LAST`, y.id)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(ids) == 0 {
			return err
		}
		out.NoTemplate = false
		templates, err := loadTemplates(ctx, tx, now, ids)
		if err != nil {
			return err
		}
		children, err := loadChildren(ctx, tx, today, y, nil)
		if err != nil {
			return err
		}
		if err := s.attended(ctx, tx, now, y, templates, children); err != nil {
			return err
		}
		school, err := settings.ReadSchool(ctx, tx)
		if err != nil {
			return err
		}
		siteNames := map[string]string{}
		rows, err = tx.Query(ctx, `SELECT site_id::text, name FROM sites`)
		if err != nil {
			return err
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { siteNames[id] = name; return nil }); err != nil {
			return err
		}
		admins, err := schoolAdmins(ctx, tx, now)
		if err != nil {
			return err
		}
		scopes, sites, classes := map[string]*learningv1.YearReportScope{}, map[string]string{}, map[string]string{}
		for _, c := range children {
			t := templates[c.templateID]
			if t == nil || c.kept[who.id] {
				continue
			}
			r := who.rightsOn(t, c)
			opens := who.opens(t, c, r)
			if !who.office && !opens && !r.early {
				continue
			}
			if scopes[t.id] == nil {
				sc := &learningv1.YearReportScope{TemplateId: t.id, LevelName: t.level, SiteName: t.site, Title: t.title, Stages: stagesProto(t)}
				if today.Before(t.opensOn) {
					sc.OpensOn = dateProto(t.opensOn)
				}
				scopes[t.id] = sc
			}
			chapters := render(t, c, school.Name, admins)
			// Whoever has only fields of her own counts these; the others see how far the whole report is.
			mine := chapters
			if !who.office && !r.whole {
				mine = nil
				for _, ch := range chapters {
					mine = append(mine, &chapter{fields: slices.DeleteFunc(slices.Clone(ch.fields), func(f *field) bool { return !r.reads(f) })})
				}
			}
			done, total := progress(mine, !who.office && !r.whole)
			row := &learningv1.YearReportRow{StudentId: c.id, Name: c.name(), Grade: int32(c.grade), ClassName: c.class, ClassId: c.classID, SiteId: c.siteID, TemplateId: t.id,
				Done: int32(done), Total: int32(total), CanOpen: opens}
			if who.office || r.whole || c.report.finished() {
				row.CoachName = c.coach.name
			}
			if today.Before(t.opensOn) {
				row.OpensOn = dateProto(t.opensOn)
			}
			if r.early {
				row.Done, row.Total = 0, 0
			}
			if last, ok := c.report.last(); ok {
				row.Finished, row.Exception, row.Correcting = c.report.finished(), last.exception, c.report.correcting()
				row.Done, row.Total, row.OpensOn = 0, 0, nil
			}
			if c.leftOn != nil {
				row.LeftOn = dateProto(*c.leftOn)
			}
			if r.reader && !r.whole {
				// She is done: the row brings her back to it, without what is missing where.
				row.CoachName, row.ReaderName, row.Stage = c.coach.name, c.report.reader.name, stageProto(stageWriting)
			}
			if c.leftOn == nil && (who.office || r.whole || c.report.finished()) {
				who.stageOn(row, t, c, chapters, admins)
			}
			out.Reports = append(out.Reports, row)
			classes[c.classID] = c.class
			if c.siteID != "" {
				sites[c.siteID] = siteNames[c.siteID]
			}
			if m := waitsFor(chapters); !c.report.finished() && who.office && c.leftOn == nil && (c.sex == "" || m.entered) {
				out.Missing = append(out.Missing, &learningv1.YearReportMissingFact{StudentId: c.id, Name: c.name(), Sex: c.sex == "", EnteredOn: m.entered})
			}
		}
		for _, id := range ids {
			if scopes[id] != nil {
				out.Templates = append(out.Templates, scopes[id])
			}
		}
		out.Sites, out.Classes = choices(sites), choices(classes)
		if who.office {
			out.Print, err = lastPrint(ctx, tx, now, p.UserID, y.id)
		}
		return err
	})
	if err != nil {
		return nil, s.done("listing the reports", err)
	}
	return out, nil
}

// stageOn says in which stage the report of a row is and what is missing in it; the secretary reads only the stage.
func (c caller) stageOn(row *learningv1.YearReportRow, t *template, k *child, chapters []*chapter, admins []person) {
	parts := t.parts(k, chapters, admins)
	i, due := t.stageOf(k, parts)
	row.Stage, row.Overdue = stageProto(i), due != nil && c.today.After(*due)
	if c.office && !c.admin {
		return
	}
	if row.NoCoach = c.admin && !k.coachActive; k.report.finished() {
		return
	}
	if k.report != nil && k.report.state != stateDraft {
		row.ReaderName = k.report.reader.name
	} else if p, ok := t.readerFor(k); ok && t.stages[stageReading].used {
		row.ReaderName = p.name
	}
	for _, x := range parts {
		words := x.field.name()
		if len(x.who) > 0 && !slices.ContainsFunc(x.who, func(p person) bool { return p.id == k.coach.id }) {
			words += " (" + names(x.who) + ")"
		}
		if !slices.Contains(row.Missing, words) {
			row.Missing = append(row.Missing, words)
		}
	}
}

// waitsFor are the facts any field of a report waits for.
func waitsFor(chapters []*chapter) (m missing) {
	for _, ch := range chapters {
		for _, f := range ch.fields {
			m.birth, m.entered = m.birth || f.missing.birth, m.entered || f.missing.entered
		}
	}
	return m
}

func choices(byID map[string]string) []*learningv1.YearReportOption {
	var out []*learningv1.YearReportOption
	for id, name := range byID {
		out = append(out, &learningv1.YearReportOption{Id: id, Name: name})
	}
	slices.SortFunc(out, func(a, b *learningv1.YearReportOption) int { return strings.Compare(a.Name+a.Id, b.Name+b.Id) })
	return out
}
