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

// *Noch offen*: what a person writes across the reports of the school year, and what is missing in those she answers for (slices 6B.4, 6B.7; board
// YearReportTodo; UJ-02.S84, S85, S87-S89). The fields are the ones of the reports; this is another way to them, by offering instead of by child.

// standing is what the reports of a school year look like now, with everything it takes to say what is still open and from whom.
type standing struct {
	year      year
	templates map[string]*template
	children  []*child
	school    string
	admins    []person
}

func (s base) standing(ctx context.Context, tx pgx.Tx, now time.Time, y year) (*standing, error) {
	w := &standing{year: y}
	var err error
	if w.children, err = loadChildren(ctx, tx, dayOf(now), y, nil); err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range w.children {
		if c.templateID != "" && !slices.Contains(ids, c.templateID) {
			ids = append(ids, c.templateID)
		}
	}
	if len(ids) == 0 {
		w.children = nil
		return w, nil
	}
	if w.templates, err = loadTemplates(ctx, tx, now, ids); err != nil {
		return nil, err
	}
	if err := s.attended(ctx, tx, now, y, w.templates, w.children); err != nil {
		return nil, err
	}
	w.children = slices.DeleteFunc(w.children, func(c *child) bool { return w.templates[c.templateID] == nil })
	if w.admins, err = schoolAdmins(ctx, tx, now); err != nil {
		return nil, err
	}
	school, err := settings.ReadSchool(ctx, tx)
	w.school = school.Name
	return w, err
}

// part is something in a report that somebody still has to do.
type part struct {
	field *field
	// who has to do it; stage is the stage it belongs to.
	who   []person
	stage int
	// feedback: one beside a running text that the coach neither put into it nor set aside.
	feedback bool
}

// parts are what a report still waits for, in its order. What only the coach does belongs to *Verfassen*, everything else to *Rückmeldungen*.
func (t *template) parts(c *child, chapters []*chapter, admins []person) []part {
	answers := c.answersFor(admins)
	stageOf := func(who []person) int {
		coach := slices.ContainsFunc(who, func(p person) bool { return slices.ContainsFunc(answers, func(a person) bool { return a.id == p.id }) })
		if len(who) == 0 || coach || !t.stages[stageFeedback].used {
			return stageWriting
		}
		return stageFeedback
	}
	var out []part
	for _, ch := range chapters {
		for _, f := range ch.fields {
			if f.waits() {
				out = append(out, part{field: f, who: f.responsible, stage: stageOf(f.responsible)})
			}
			if f.pending() {
				out = append(out, part{field: f, who: answers, stage: stageWriting, feedback: true})
			}
		}
	}
	return out
}

// key names a part among all reports of a school year: the description of an offering is written once for all its children.
func (x part) key(c *child) string {
	k := x.field.key
	switch {
	case x.feedback:
		return "feedback " + c.id + k.item
	case k.part == partGeneral:
		return "general " + k.item
	}
	return c.id + k.block + k.item + k.part
}

func isIn(id string, who []person) bool {
	return slices.ContainsFunc(who, func(p person) bool { return p.id == id })
}

// asked reports whether *Noch offen* lists a field among those of a person: one about modules, one that stands only in a report, or one for which the
// template names her or the class teacher. What she writes as the coach stands with her coachees.
func (f *field) asked(c *child, userID string) bool {
	switch {
	case !isIn(userID, f.responsible):
		return false
	case len(f.modules) > 0 || f.block.kind == kindExtra:
		return true
	case f.block.responsible == byPeople:
		return slices.ContainsFunc(f.block.people, func(p person) bool { return p.active && p.id == userID })
	}
	return f.block.responsible == byClassTeacher && c.classTeacher.id == userID
}

// ListOpenFields lists what the caller writes in the reports of a school year, and for whoever answers for whole reports what is missing in them.
func (s *Reports) ListOpenFields(ctx context.Context, req *learningv1.ListOpenFieldsRequest) (*learningv1.ListOpenFieldsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetAcademicYearId() != "" && !isUUID(req.GetAcademicYearId()) {
		return nil, bad("academic_year_id")
	}
	out := &learningv1.ListOpenFieldsResponse{}
	err = s.read(ctx, func(tx pgx.Tx, now time.Time) error {
		today := dayOf(now)
		y, ok, err := yearOf(ctx, tx, req.GetAcademicYearId(), today)
		if err != nil || !ok {
			return err
		}
		out.AcademicYearId, out.YearName = y.id, y.name
		who, err := callerOf(ctx, tx, p, today)
		if err != nil {
			return err
		}
		w, err := s.standing(ctx, tx, now, y)
		if err != nil {
			return err
		}
		reminded, err := remindedOn(ctx, tx, y.id, today)
		if err != nil {
			return err
		}
		groups := map[string]*learningv1.YearReportFieldGroup{}
		waiting := map[string]bool{}
		var due *time.Time
		opened := false
		for _, c := range w.children {
			t := w.templates[c.templateID]
			if c.leftOn != nil || c.report.finished() {
				continue
			}
			chapters := render(t, c, w.school, w.admins)
			parts := t.parts(c, chapters, w.admins)
			mine := slices.ContainsFunc(parts, func(x part) bool { return isIn(p.UserID, x.who) })
			answers := who.answers(c, w.admins)
			if today.Before(t.opensOn) {
				if (mine || answers) && (out.OpensOn == nil || iso(t.opensOn) < iso(sawDay(out.OpensOn, today))) {
					out.OpensOn = dateProto(t.opensOn)
				}
				continue
			}
			opened = opened || answers
			for _, x := range parts {
				// A deputy writes for the coach, as her coachees below say.
				writes := isIn(p.UserID, x.who) || (answers && slices.ContainsFunc(x.who, func(o person) bool { return who.actsFor(o.id, c.id) }))
				if !writes || (x.field.key.part == partOpening && !answers) {
					continue
				}
				waiting[x.key(c)] = true
				if d := t.stages[x.stage].due; d != nil && (due == nil || d.Before(*due)) {
					due = d
				}
			}
			if answers {
				out.Coachees = append(out.Coachees, who.coachee(w, t, c, chapters, parts, reminded))
			}
			if c.closed || c.report.correcting() {
				continue
			}
			v := &view{year: y, template: t, child: c, school: w.school}
			lead := ""
			for _, ch := range chapters {
				for _, f := range ch.fields {
					if f.key.part == partOpening {
						lead = plain(f.spans)
					}
					if !f.asked(c, p.UserID) {
						continue
					}
					opened = true
					id, module := f.key.block+f.key.item, ""
					if f.block.perModule() {
						id, module = f.key.item, f.key.item
					}
					g := groups[id]
					if g == nil {
						g = &learningv1.YearReportFieldGroup{Title: f.name(), ModuleId: module, Guide: t.guide, Language: string(t.language)}
						groups[id], out.Groups = g, append(out.Groups, g)
					}
					if d := t.stages[t.stageFor(f, c, w.admins)].due; d != nil {
						g.Due = dateProto(*d)
					}
					switch f.key.part {
					case partGeneral:
						if g.General == nil {
							g.General = generalProto(f.modules[0].General)
						}
					case partText, partPersonal:
						x := &learningv1.YearReportFieldChild{StudentId: c.id, Name: c.name(), ClassName: c.class, Field: v.fieldProto(f, w.school, p.UserID)}
						if len(f.modules) > 0 {
							x.Lead = lead
						}
						g.Children = append(g.Children, x)
					}
				}
			}
		}
		if opened {
			out.OpensOn = nil
		}
		out.Open, out.Due = int32(len(waiting)), dateProtoOrNil(due)
		slices.SortStableFunc(out.Groups, func(a, b *learningv1.YearReportFieldGroup) int { return strings.Compare(a.Title, b.Title) })
		if req.GetAcademicYearId() == "" {
			out.Earlier, err = s.unfinished(ctx, tx, now, y, who)
		}
		return err
	})
	if err != nil {
		return nil, s.done("listing the open fields", err)
	}
	return out, nil
}

// stageFor is the stage a field belongs to, also once it is written.
func (t *template) stageFor(f *field, c *child, admins []person) int {
	if t.stages[stageFeedback].used && !slices.ContainsFunc(c.answersFor(admins), func(p person) bool { return isIn(p.id, f.responsible) }) {
		return stageFeedback
	}
	return stageWriting
}

// answers reports whether the caller answers for the report of a child: as her coach or the coach's deputy, or as a school admin without a coach;
// never about her own child.
func (c caller) answers(k *child, admins []person) bool {
	return !k.kept[c.id] && slices.ContainsFunc(k.answersFor(admins), func(p person) bool { return p.id == c.id || c.actsFor(p.id, k.id) })
}

// coachee is the line of a child for whoever answers for her report.
func (c caller) coachee(w *standing, t *template, k *child, chapters []*chapter, parts []part, reminded map[string]bool) *learningv1.YearReportCoachee {
	done, total := progress(chapters, false)
	out := &learningv1.YearReportCoachee{StudentId: k.id, Name: k.name(), ClassName: k.class, Done: int32(done), Total: int32(total), AcademicYearId: w.year.id, YearName: w.year.name}
	for _, x := range parts {
		m := &learningv1.YearReportMissingPart{Key: x.field.key.proto(), Name: x.field.name(), Feedback: x.feedback, Reminded: reminded[reminderOf(k, x.field.key).id()]}
		for _, p := range x.who {
			m.Responsible, m.Mine = append(m.Responsible, p.name), m.Mine || p.id == c.id || c.actsFor(p.id, k.id)
		}
		if d := t.stages[x.stage].due; d != nil {
			m.Due, m.Overdue = dateProto(*d), c.today.After(*d)
		}
		out.Missing, out.Overdue = append(out.Missing, m), out.Overdue || m.Overdue
	}
	return out
}

// unfinished are the reports of the school year before that the caller answers for and that nobody finished.
func (s *Reports) unfinished(ctx context.Context, tx pgx.Tx, now time.Time, y year, who caller) ([]*learningv1.YearReportCoachee, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT academic_year_id::text FROM released_years WHERE upper(period) <= $1::date ORDER BY period DESC LIMIT 1`, iso(y.first)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	before, _, err := yearOf(ctx, tx, id, dayOf(now))
	if err != nil {
		return nil, err
	}
	w, err := s.standing(ctx, tx, now, before)
	if err != nil {
		return nil, err
	}
	var out []*learningv1.YearReportCoachee
	for _, c := range w.children {
		if c.leftOn != nil || c.report.finished() || !who.answers(c, w.admins) {
			continue
		}
		t := w.templates[c.templateID]
		chapters := render(t, c, w.school, w.admins)
		out = append(out, who.coachee(w, t, c, chapters, t.parts(c, chapters, w.admins), nil))
	}
	return out, nil
}

// Writes reports whether a person has *Berichte* in her menu (people.YearReportFields): every teacher, and care staff whom a template of the school
// year names, for a field or in its team.
func (f YearReportFields) Writes(ctx context.Context, db Querier, now time.Time, userID string, teacher bool) (bool, error) {
	if teacher {
		return true, nil
	}
	y, ok, err := yearOf(ctx, db, "", dayOf(now))
	if err != nil || !ok {
		return false, err
	}
	var named bool
	err = db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM year_report_team m JOIN year_report_templates t USING (template_id) WHERE m.user_id = $1::uuid AND t.team_care AND t.academic_year_id = $2::uuid)
		    OR EXISTS (SELECT 1 FROM year_report_people p JOIN year_report_blocks b USING (block_id) JOIN year_report_sections s USING (section_id) JOIN year_report_templates t USING (template_id)
		               WHERE p.user_id = $1::uuid AND b.responsible = 'PEOPLE' AND b.archived_at IS NULL AND s.archived_at IS NULL AND t.academic_year_id = $2::uuid)`, userID, y.id).Scan(&named)
	return named, err
}

// describes reports whether a person may write the description of a module: who teaches it, the school admin, and whoever *Noch offen* asks for it
// because no teacher of it is left.
func (s *Reports) describes(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, y year, moduleID string) (bool, error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, nil
	}
	taught, err := s.People.OfferingTexts().TaughtIn(ctx, tx, now, y.id, p.UserID)
	if err != nil || taught[moduleID] {
		return err == nil, err
	}
	w, err := s.standing(ctx, tx, now, y)
	if err != nil {
		return false, err
	}
	for _, c := range w.children {
		t := w.templates[c.templateID]
		if c.closed || dayOf(now).Before(t.opensOn) || !slices.ContainsFunc(c.placedModules(), func(m people.AttendedModule) bool { return m.ID == moduleID }) {
			continue
		}
		for _, ch := range render(t, c, w.school, w.admins) {
			for _, f := range ch.fields {
				if f.key.part == partGeneral && f.key.item == moduleID && isIn(p.UserID, f.responsible) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

// placedModules are the modules that stand in the child's report.
func (c *child) placedModules() []people.AttendedModule {
	var out []people.AttendedModule
	for _, list := range c.placed {
		out = append(out, list...)
	}
	return out
}

func generalProto(g people.YearText) *learningv1.YearReportGeneral {
	out := &learningv1.YearReportGeneral{Text: g.Draft, Draft: g.Text == nil, UpdatedByName: g.By, RowVersion: g.Version}
	if g.Text != nil {
		out.Text = *g.Text
	}
	if g.Version > 0 {
		out.UpdatedAt = timestamppb.New(g.At)
	}
	return out
}

// SaveGeneralDescription saves the description of an offering for every report of the school year.
func (s *Reports) SaveGeneralDescription(ctx context.Context, req *learningv1.SaveGeneralDescriptionRequest) (*learningv1.SaveGeneralDescriptionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	for name, id := range map[string]string{"module_id": req.GetModuleId(), "academic_year_id": req.GetAcademicYearId()} {
		if !isUUID(id) {
			return nil, bad(name)
		}
	}
	text := strings.TrimSpace(req.GetText())
	if n := utf8.RuneCountInString(text); n > maxText {
		return nil, bad("too_long:" + strconv.Itoa(n) + ":" + strconv.Itoa(maxText))
	}
	out := &learningv1.SaveGeneralDescriptionResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveGeneralDescription", out, func(tx pgx.Tx, now time.Time) error {
		texts := s.People.OfferingTexts()
		if texts == nil {
			return status.Error(codes.FailedPrecondition, "no_modules")
		}
		today := dayOf(now)
		y, ok, err := yearOf(ctx, tx, req.GetAcademicYearId(), today)
		if err != nil {
			return err
		}
		if ok {
			if may, err := s.describes(ctx, tx, now, p, y, req.GetModuleId()); err != nil {
				return err
			} else if !may {
				return status.Error(codes.PermissionDenied, "offering")
			}
		}
		if !ok || today.After(y.last) {
			return status.Error(codes.FailedPrecondition, "year_over")
		}
		out.SavedAt = stamp(now)
		if out.RowVersion, err = texts.SaveGeneral(ctx, tx, now, p.UserID, req.GetModuleId(), y.id, text, req.GetRowVersion()); errors.Is(err, people.ErrTextStale) {
			return errStale
		} else if err != nil {
			return err
		}
		return s.generalChanged(ctx, tx, now, y, req.GetModuleId())
	})
	if err != nil {
		return nil, s.done("saving a description", err)
	}
	return out, nil
}

// generalChanged tells the open reports in which the description of a module stands.
func (s *Reports) generalChanged(ctx context.Context, tx pgx.Tx, now time.Time, y year, moduleID string) error {
	children, err := loadChildren(ctx, tx, dayOf(now), y, nil)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(children))
	for _, c := range children {
		ids = append(ids, c.templateID)
	}
	slices.Sort(ids)
	templates, err := loadTemplates(ctx, tx, now, slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return id == "" }))
	if err != nil {
		return err
	}
	if err := s.attended(ctx, tx, now, y, templates, children); err != nil {
		return err
	}
	for _, c := range children {
		for block, modules := range c.placed {
			b, _ := templates[c.templateID].block(block)
			if !b.perModule() || !slices.ContainsFunc(modules, func(m people.AttendedModule) bool { return m.ID == moduleID }) {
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
