package plans_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The overview of the week plans and all of them in one file (wish #457; REQ-CUST-ACAD-091; UJ-16.S81 to S84, E81, E82) against a clone of the
// fixtures: Lukas Meier coaches eight students of the Orientierungsschule and Leo and Mael of the Primarschule, Simon Hunziker only of the former.

// sent collects the pieces of a stream.
type sent[T any] struct {
	grpc.ServerStream
	ctx  context.Context
	list []*T
	err  error
}

func (s *sent[T]) Context() context.Context { return s.ctx }
func (s *sent[T]) Send(m *T) error          { s.list = append(s.list, m); return s.err }

// presenceOf are the half-days of some students, the same all year.
type presenceOf map[string]halfdays.Mask

func (p presenceOf) Attended(_ context.Context, _ halfdays.Querier, students []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	out := map[string][]halfdays.Period{}
	for _, id := range students {
		if m, ok := p[id]; ok {
			out[id] = []halfdays.Period{{From: from, To: to, Attends: m}}
		}
	}
	return out, nil
}

type overviewSite struct {
	*site
	svc                             *plans.PlanOverviewService
	lukas, petra, office, admin     context.Context
	lukasID, petraID, nora, leo     string
	epoch, primar, upper, noraClass string
}

func newOverview(t *testing.T) overviewSite {
	t.Helper()
	s := newSite(t)
	o := overviewSite{site: s, svc: plans.NewPlanOverviewService(s.svc), lukasID: s.user("lukas.meier@example.ch"), petraID: s.user("petra.lang@example.ch"),
		nora: s.studentNamed("Norah Keller"), leo: s.studentNamed("Leo Keller"), epoch: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`),
		primar: s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Primarschule'`), upper: s.id(`SELECT level_id::text FROM school_levels WHERE name = 'Orientierungsschule'`)}
	o.noraClass = s.id(`SELECT class_id::text FROM classes WHERE name = 'OS 7/8'`)
	o.lukas, o.petra, o.office, o.admin = s.as(o.lukasID), s.as(o.petraID), s.staff(authz.RoleSecretary), s.staff(authz.RoleSchoolAdmin)
	return o
}

func (o overviewSite) read(ctx context.Context, epoch string, c *epochsv1.PlanOverviewChoice) (*epochsv1.PlanOverviewHead, []*epochsv1.PlanOverviewChild, error) {
	stream := &sent[epochsv1.GetPlanOverviewResponse]{ctx: ctx}
	if err := o.svc.GetPlanOverview(&epochsv1.GetPlanOverviewRequest{EpochId: epoch, Choice: c}, stream); err != nil {
		return nil, nil, err
	}
	var children []*epochsv1.PlanOverviewChild
	for _, m := range stream.list {
		children = append(children, m.Children...)
	}
	return stream.list[0].Head, children, nil
}

func (o overviewSite) must(ctx context.Context, epoch string, c *epochsv1.PlanOverviewChoice) (*epochsv1.PlanOverviewHead, []*epochsv1.PlanOverviewChild) {
	o.t.Helper()
	head, children, err := o.read(ctx, epoch, c)
	if err != nil {
		o.t.Fatal(err)
	}
	return head, children
}

func (o overviewSite) export(ctx context.Context, epoch string, ids ...string) (*epochsv1.ExportFile, error) {
	stream := &sent[epochsv1.ExportWeekPlansResponse]{ctx: ctx}
	if err := o.svc.ExportWeekPlans(&epochsv1.ExportWeekPlansRequest{EpochId: epoch, StudentIds: ids}, stream); err != nil {
		return nil, err
	}
	out := &epochsv1.ExportFile{}
	for _, m := range stream.list {
		if len(m.File.Data) > 240<<10 {
			o.t.Errorf("a piece of %d bytes", len(m.File.Data))
		}
		out.FileName, out.ContentType, out.Rows = m.File.FileName, m.File.ContentType, m.File.Rows
		out.Data = append(out.Data, m.File.Data...)
	}
	return out, nil
}

func (o overviewSite) on(level string, enabled bool) error {
	_, err := o.svc.SavePlanOverviewLevel(o.admin, &epochsv1.SavePlanOverviewLevelRequest{IdempotencyKey: key(), LevelId: level, Enabled: enabled})
	return err
}

func namesOf(children []*epochsv1.PlanOverviewChild) string {
	var out []string
	for _, c := range children {
		out = append(out, c.Name)
	}
	return strings.Join(out, ", ")
}

func optionsOf(list []*epochsv1.PlanOverviewOption) string {
	var out []string
	for _, x := range list {
		out = append(out, x.Name)
	}
	return strings.Join(out, ", ")
}

// drawn is a week as text, a line for each day: "Mo – Theater | frei …", "/" for the noon.
func drawnWeek(w *epochsv1.PlanOverviewWeek) string {
	entry := func(e *epochsv1.PlanOverviewEntry) string {
		out := e.Title
		if e.StartsAt != "" {
			out += " " + e.StartsAt + "–" + e.EndsAt
		}
		if e.GridName != "" {
			out += " [" + e.GridName + "]"
		}
		if e.Trial {
			out += " (Trial)"
		}
		if e.Status != epochsv1.EnrolmentStatus_ENROLMENT_STATUS_CONFIRMED && e.Status != 0 {
			out += " (" + strings.TrimPrefix(e.Status.String(), "ENROLMENT_STATUS_") + ")"
		}
		return out
	}
	var out []string
	for _, d := range w.Days {
		var cells []string
		for i, c := range d.Cells {
			var in []string
			switch {
			case !c.Window:
				in = append(in, "·")
			case c.Absent:
				in = append(in, "weg")
			case c.Free:
				in = append(in, "frei")
			case c.FixedLabel != "":
				in = append(in, "<"+c.FixedLabel+">")
			}
			for _, e := range c.Entries {
				in = append(in, entry(e))
			}
			if i == int(w.Morning) {
				cells = append(cells, "/")
			}
			cells = append(cells, strings.Join(in, " + "))
		}
		out = append(out, fmt.Sprintf("%d %s", d.Weekday, strings.Join(cells, " | ")))
	}
	for _, e := range w.Unplaced {
		out = append(out, "ohne "+entry(e))
	}
	return strings.Join(out, "\n")
}

// UJ-16.S81: each coachee has her week as her printed plan places it, on her own grid.
func TestPlanOverview_week(t *testing.T) {
	t.Parallel()
	o := newOverview(t)
	if err := o.on(o.upper, true); err != nil {
		t.Fatal(err)
	}
	// Without a feature that keeps half-days everybody is there every half-day; Nora is not on Thursday afternoon.
	hooks := &halfdays.Hooks{}
	o.site.svc.UseHalfDays(hooks)
	math := o.offer("Mathematik: Prozentrechnen", 1, 4, 5, 0, true)
	geo := o.offer("Geometrie: Dreiecke", 1, 1, 1, 0, true)
	loose := o.offer("Zeichnen", 0, 0, 0, 0, true)
	lunch := o.offerOwn("Theater", 2, "12:15", "13:15")
	late := o.offerOwn("Holzwerkstatt III", 2, "14:00", "15:00")
	pots := o.offer("Töpfern", 4, 1, 1, 6, true)
	other := o.id(`INSERT INTO time_grids (name, level_id) VALUES ('Atelier', $1::uuid) RETURNING time_grid_id::text`, o.primar)
	elsewhere, _ := o.offerOn("Geografie: Alpen", 4, "09:50", "10:40", "", other, "test")
	for _, x := range []string{math, geo, loose, lunch, late, pots} {
		if _, err := o.site.svc.Enrol(o.admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: o.nora, OfferingId: x}); err != nil {
			t.Fatal(err)
		}
	}
	plan := `(SELECT plan_id FROM epoch_plans WHERE student_id = $1::uuid)`
	o.exec(`INSERT INTO enrolments (plan_id, offering_id, status, trial, warnings, created_at, updated_at) SELECT `+plan+`, $2::uuid, 'CONFIRMED', true, '{}', $3, $3`, o.nora, elsewhere, o.clock.Now())
	o.exec(`UPDATE enrolments SET status = 'WAITLISTED' WHERE offering_id = $1::uuid`, pots)
	hooks.SetPresence(presenceOf{o.nora: halfdays.All &^ (halfdays.HalfDay{Weekday: 4, Afternoon: true}).Mask()})

	head, children := o.must(o.lukas, o.epoch, &epochsv1.PlanOverviewChoice{CoachUserId: o.lukasID, ClassId: o.noraClass})
	if head.Epoch.Number != 2 || len(head.Epochs) != 5 || head.OwnCoachId != o.lukasID {
		t.Errorf("head: %v", head)
	}
	at := slices.IndexFunc(children, func(c *epochsv1.PlanOverviewChild) bool { return c.StudentId == o.nora })
	c := children[at]
	if c.Name != "Norah K." || c.CoachName != "Lukas Meier" || c.ClassName != "OS 7/8" {
		t.Errorf("her block: %v", c)
	}
	want := `1 Geometrie: Dreiecke | frei | frei | / | · | Mathematik: Prozentrechnen | Mathematik: Prozentrechnen
2 frei | frei | frei | / | Theater 12:15–13:15 | Holzwerkstatt III 14:00–15:00 | Holzwerkstatt III 14:00–15:00
3 frei | frei | <Coaching> | / | · | · | ·
4 frei + Töpfern (WAITLISTED) | Geografie: Alpen 09:50–10:40 [Atelier] (Trial) | frei | / | · | weg | weg
5 frei | frei | <Coaching> | / | · | · | ·
ohne Zeichnen`
	if got := drawnWeek(c.Week); got != want {
		t.Errorf("her week:\n%s\nwant\n%s", got, want)
	}
	var columns []string
	for _, x := range c.Week.Columns {
		columns = append(columns, fmt.Sprintf("%d %s–%s", x.Position, x.StartsAt, x.EndsAt))
	}
	if got := strings.Join(columns, ", "); got != "1 08:30–09:30, 2 09:45–10:45, 3 11:00–12:00, 0 12:15–13:15, 4 13:30–14:30, 5 14:45–15:45" {
		t.Errorf("columns: %s", got)
	}
	// Wednesday begins later than the column says.
	if w := c.Week.Days[2].Cells[0]; w.StartsAt != "08:45" || w.EndsAt != "09:45" {
		t.Errorf("Wednesday: %v", w)
	}
	// Whoever holds nothing has a week of free windows without an extra line; the plans of the others are not mixed up with hers.
	if other := children[(at+1)%len(children)]; !strings.HasPrefix(drawnWeek(other.Week), "1 frei | frei | frei | / | frei | frei\n") {
		t.Errorf("another week:\n%s", drawnWeek(other.Week))
	}

	// The file prints for each child what her own week plan prints: the lines of the two are the same.
	var ids []string
	for _, x := range children {
		ids = append(ids, x.StudentId)
	}
	all, err := o.export(o.lukas, o.epoch, ids...)
	if err != nil || all.FileName != "epochenplaene-epoche-2.pdf" || all.ContentType != "application/pdf" || int(all.Rows) != len(ids) {
		t.Fatalf("the file: %v %v", all, err)
	}
	single := ""
	for _, id := range ids {
		one, err := o.site.svc.GetWeekPlanPdf(o.lukas, &epochsv1.GetWeekPlanPdfRequest{StudentId: id, EpochId: o.epoch})
		if err != nil {
			t.Fatal(err)
		}
		single += printed(one.File.Data)
	}
	if got := printed(all.Data); got != single {
		t.Errorf("the file differs from the single plans:\n%s\nwant\n%s", got, single)
	}
	if n := bytes.Count(all.Data, []byte("/Type /Page ")); n != len(ids) {
		t.Errorf("%d pages for %d children", n, len(ids))
	}
}

// UJ-16.S82, S83: the first time the own coachees, then what was chosen last; a part that fits nobody is all.
func TestPlanOverview_choice(t *testing.T) {
	t.Parallel()
	o := newOverview(t)
	const own = "Tim A., Luca B., Elin B., Jonas F., Finn G., Leo K., Norah K., Mia R., Lara W., Mael W."
	head, children := o.must(o.lukas, "", nil)
	if got := namesOf(children); got != own || head.Choice.CoachUserId != o.lukasID || head.Choice.ClassId != "" {
		t.Errorf("first: %s, %v", got, head.Choice)
	}
	if head.Epoch.Number != 1 {
		t.Errorf("the epoch that runs on 6 October is the first, not %d", head.Epoch.Number)
	}
	if got := optionsOf(head.Levels) + "; " + optionsOf(head.Classes); got != "Primarschule, Orientierungsschule; 3./4. Klasse, OS 7/8, OS 8/9" {
		t.Errorf("options: %s", got)
	}
	if got := optionsOf(head.Coaches); !strings.HasPrefix(got, "Daniel Ryser, Lukas Meier, ") || !strings.Contains(got, "Petra Lang, Ruth Ammann, Simon Hunziker") {
		t.Errorf("coaches: %s", got)
	}
	keep := func(ctx context.Context, c *epochsv1.PlanOverviewChoice) error {
		_, err := o.svc.SavePlanOverviewChoice(ctx, &epochsv1.SavePlanOverviewChoiceRequest{IdempotencyKey: key(), Choice: c})
		return err
	}
	if err := keep(o.lukas, &epochsv1.PlanOverviewChoice{LevelId: o.upper, CoachUserId: o.petraID, ClassId: o.noraClass}); err != nil {
		t.Fatal(err)
	}
	head, children = o.must(o.lukas, "", nil)
	if head.Choice.LevelId != o.upper || head.Choice.CoachUserId != o.petraID || head.Choice.ClassId != o.noraClass || len(children) == 0 {
		t.Errorf("kept: %v", head.Choice)
	}
	for _, c := range children {
		if c.CoachName != "Petra Lang" || c.ClassName != "OS 7/8" {
			t.Errorf("not of the choice: %v", c)
		}
	}
	// Another person has her own; the office coaches nobody and starts with everybody.
	if head, _ = o.must(o.petra, "", nil); head.Choice.CoachUserId != o.petraID {
		t.Errorf("Petra's: %v", head.Choice)
	}
	head, children = o.must(o.office, "", nil)
	if all := o.count(`SELECT count(*)::integer FROM student_enrollments WHERE active_period @> '2026-10-06'::date`); len(children) != all || int(head.Readable) != all || head.OwnCoachId != "" {
		t.Errorf("the office: %d of %d, %v", len(children), all, head.Choice)
	}
	// Simon has nobody of the Primarschule: with that level the coach, and then the class, count as all.
	head, children = o.must(o.office, "", &epochsv1.PlanOverviewChoice{LevelId: o.primar, CoachUserId: o.user("simon.hunziker@example.ch"), ClassId: o.noraClass})
	if head.Choice.CoachUserId != "" || head.Choice.ClassId != "" || head.Choice.LevelId != o.primar || len(children) == 0 || strings.Contains(optionsOf(head.Coaches), "Simon") {
		t.Errorf("no fit: %v", head.Choice)
	}
	// All of everything is a choice too, and a removed class counts as all.
	if err := keep(o.lukas, &epochsv1.PlanOverviewChoice{}); err != nil {
		t.Fatal(err)
	}
	if head, _ = o.must(o.lukas, "", nil); head.Choice.CoachUserId != "" {
		t.Errorf("all: %v", head.Choice)
	}
	for name, c := range map[string]struct {
		choice *epochsv1.PlanOverviewChoice
		want   codes.Code
	}{
		"no UUID": {&epochsv1.PlanOverviewChoice{SiteId: "x"}, codes.InvalidArgument}, "gone": {&epochsv1.PlanOverviewChoice{ClassId: key()}, codes.NotFound},
	} {
		if err := keep(o.lukas, c.choice); code(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := o.read(o.lukas, "", &epochsv1.PlanOverviewChoice{LevelId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a bad choice: %v", err)
	}
	if _, _, err := o.read(o.lukas, key(), nil); code(err) != codes.NotFound {
		t.Errorf("no such epoch: %v", err)
	}
	// In the summer between two epochs the last epoch still has the children of the last school day.
	o.clock.Set(time.Date(2027, 7, 10, 10, 0, 0, 0, clock.Zurich))
	if _, children = o.must(o.lukas, o.epoch, &epochsv1.PlanOverviewChoice{CoachUserId: o.lukasID}); namesOf(children) != own {
		t.Errorf("in the summer: %s", namesOf(children))
	}
}

// UJ-16.S84: the setting of a level decides who has a week; the file exists everywhere.
func TestPlanOverview_levels(t *testing.T) {
	t.Parallel()
	o := newOverview(t)
	weeks := func() string {
		_, children := o.must(o.lukas, o.epoch, nil)
		return namesOf(slices.DeleteFunc(children, func(c *epochsv1.PlanOverviewChild) bool { return c.Week == nil }))
	}
	if got := weeks(); got != "" {
		t.Errorf("without a setting: %s", got)
	}
	if err := o.on(o.primar, true); err != nil {
		t.Fatal(err)
	}
	head, _ := o.must(o.lukas, o.epoch, nil)
	if got := weeks(); got != "Leo K., Mael W." || !slices.Equal(head.WithoutOverview, []string{"Orientierungsschule"}) {
		t.Errorf("on: %s, without %v", got, head.WithoutOverview)
	}
	if err := o.on(o.primar, true); err != nil {
		t.Fatal(err)
	}
	if err := o.on(o.primar, false); err != nil {
		t.Fatal(err)
	}
	if got := weeks(); got != "" {
		t.Errorf("off: %s", got)
	}
	// One row for each change, none for a repeat.
	if n := o.count(`SELECT count(*)::integer FROM admin_audit_log WHERE action = $1 AND field = $2`, string(audit.SettingsChanged), plans.PlanOverviewAuditField); n != 2 {
		t.Errorf("%d audit rows", n)
	}
	list, err := o.svc.ListPlanOverviewLevels(o.admin, &epochsv1.ListPlanOverviewLevelsRequest{})
	if err != nil || len(list.Levels) < 2 || slices.ContainsFunc(list.Levels, func(l *epochsv1.PlanOverviewLevel) bool { return l.Enabled || l.Name == "" }) {
		t.Errorf("the setting: %v %v", list, err)
	}
	if f, err := o.export(o.lukas, o.epoch, o.leo, o.nora, o.leo); err != nil || f.Rows != 2 {
		t.Errorf("the file without the overview: %v %v", f.GetRows(), err)
	}
	if err := o.on("x", true); code(err) != codes.InvalidArgument {
		t.Errorf("no UUID: %v", err)
	}
	if err := o.on(key(), true); code(err) != codes.NotFound {
		t.Errorf("no level: %v", err)
	}
}

// UJ-16.E81 (Go), UJ-16.E82: a teacher finds the children of the sites and levels where she coaches somebody; a child kept from her is not there.
//
// @UJ-16.E82
func TestPlanOverview_rights(t *testing.T) {
	t.Parallel()
	o := newOverview(t)
	all := &epochsv1.PlanOverviewChoice{}
	simon := o.as(o.user("simon.hunziker@example.ch"))
	_, children := o.must(simon, "", all)
	if got := namesOf(children); strings.Contains(got, "Leo K.") || !strings.Contains(got, "Norah K.") || !strings.Contains(got, "Noah S.") {
		t.Errorf("Simon reads %s", got)
	}
	if f, err := o.export(simon, "", o.leo, o.nora); err != nil || f.Rows != 1 || strings.Contains(printed(f.Data), "Leo") {
		t.Errorf("Simon prints %v %v", f.GetRows(), err)
	}
	if _, err := o.export(simon, "", o.leo); code(err) != codes.PermissionDenied {
		t.Errorf("Simon prints Leo: %v", err)
	}
	// Two sites: the same level elsewhere is not his.
	here := o.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	there := o.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	o.exec(`UPDATE classes SET site_id = $1::uuid`, here)
	o.exec(`UPDATE classes SET site_id = $1::uuid WHERE class_id = $2::uuid`, there, o.noraClass)
	head, children := o.must(simon, "", all)
	if optionsOf(head.Sites) != "Lernwil" || len(children) == 0 || slices.ContainsFunc(children, func(c *epochsv1.PlanOverviewChild) bool { return c.ClassName != "OS 8/9" }) {
		t.Errorf("Simon at the other site: %v, %s", head.Sites, namesOf(children))
	}
	head, _ = o.must(o.lukas, "", &epochsv1.PlanOverviewChoice{SiteId: there, LevelId: o.primar})
	if optionsOf(head.Sites) != "Lernwil, Spielhausen" || head.Choice.SiteId != there || optionsOf(head.Levels) != "Orientierungsschule" || head.Choice.LevelId != "" {
		t.Errorf("Lukas at the second site: %v", head)
	}
	// A teacher who coaches nobody has none, and as the deputy of a coach she has the coach's.
	idle := o.idleTeacher()
	if head, children = o.must(o.as(idle), "", nil); len(children) != 0 || head.Readable != 0 || head.OwnCoachId != "" {
		t.Errorf("without a coachee: %s", namesOf(children))
	}
	o.exec(`INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at) VALUES ($1::uuid, $2::uuid, '[2026-10-01,2026-10-31)', $3)`, o.petraID, idle, o.clock.Now())
	if head, children = o.must(o.as(idle), "", nil); len(children) == 0 || head.OwnCoachId != "" {
		t.Errorf("a deputy: %s", namesOf(children))
	}

	// Nora is kept from Petra by a decision; Lukas becomes the father of Leo without a right to the plan, then with one.
	o.exec(`INSERT INTO pickup_restrictions (student_id, person_name, user_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, first_name || ' ' || last_name, user_id, 'KESB 2026-1', '[2026-09-01,)', '2026-09-01' FROM users WHERE user_id = $2::uuid`, o.nora, o.petraID)
	if _, children = o.must(o.petra, "", all); strings.Contains(namesOf(children), "Norah K.") {
		t.Error("a child kept from her")
	}
	if _, err := o.export(o.petra, "", o.nora); code(err) != codes.PermissionDenied {
		t.Errorf("the file of a child kept from her: %v", err)
	}
	guardian := o.id(`INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($1::uuid, '2026-01-01', '2026-01-01') RETURNING guardian_id::text`, o.lukasID)
	o.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		VALUES ($1::uuid, $2::uuid, false, false, false, false, false, true, '[2026-01-01,)')`, o.leo, guardian)
	if _, children = o.must(o.lukas, "", nil); strings.Contains(namesOf(children), "Leo K.") {
		t.Error("her own child, for information only")
	}
	o.exec(`UPDATE student_guardians SET info_only = false, academic_view = true WHERE guardian_id = $1::uuid`, guardian)
	if _, children = o.must(o.lukas, "", nil); !strings.Contains(namesOf(children), "Leo K.") {
		t.Error("her own child whose plan she reads")
	}

	many := make([]string, 1001)
	for i := range many {
		many[i] = o.nora
	}
	for name, ids := range map[string][]string{"nobody": nil, "no UUID": {"x"}, "too many": many} {
		if _, err := o.export(o.lukas, "", ids...); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := o.export(o.lukas, key(), o.leo); code(err) != codes.NotFound {
		t.Errorf("no such epoch: %v", err)
	}
	for name, err := range map[string]error{
		"read":   third(o.read(context.Background(), "", nil)),
		"export": second(o.export(context.Background(), "", o.leo)),
		"keep":   second(o.svc.SavePlanOverviewChoice(context.Background(), &epochsv1.SavePlanOverviewChoiceRequest{})),
		"level":  second(o.svc.SavePlanOverviewLevel(context.Background(), &epochsv1.SavePlanOverviewLevelRequest{})),
	} {
		if code(err) != codes.Unauthenticated {
			t.Errorf("no session, %s: %v", name, err)
		}
	}
}

func third[A, B any](_ A, _ B, err error) error { return err }

// The number of queries does not grow with the children, and a gone table is INTERNAL, never half an answer.
func TestPlanOverview_queriesAndFailures(t *testing.T) {
	t.Parallel()
	o := newOverview(t)
	for _, l := range []string{o.primar, o.upper} {
		if err := o.on(l, true); err != nil {
			t.Fatal(err)
		}
	}
	counted := func(c *epochsv1.PlanOverviewChoice) (queries, children int) {
		counter := &countingConn{Conn: o.pool}
		svc := plans.NewPlanOverviewService(plans.NewServiceOn(counter, o.clock, slog.New(slog.NewTextHandler(io.Discard, nil))))
		stream := &sent[epochsv1.GetPlanOverviewResponse]{ctx: o.office}
		if err := svc.GetPlanOverview(&epochsv1.GetPlanOverviewRequest{EpochId: o.epoch, Choice: c}, stream); err != nil {
			t.Fatal(err)
		}
		for _, m := range stream.list {
			children += len(m.Children)
		}
		return counter.n, children
	}
	few, some := counted(&epochsv1.PlanOverviewChoice{CoachUserId: o.lukasID, ClassId: o.noraClass})
	many, all := counted(&epochsv1.PlanOverviewChoice{})
	if some == 0 || all < 3*some || many > few+1 {
		t.Errorf("%d queries for %d children, %d for %d", few, some, many, all)
	}
	for table, both := range map[string]bool{"academic_years": true, "epochs": true, "student_enrollments": true, "pickup_restrictions": true, "student_guardians": true, "coach_deputies": true,
		"epoch_plans": true, "enrolments": true, "self_modules": true, "module_offerings": true, "time_grids": true, "time_windows": true, "coaching_appointments": true,
		"sites": true, "plan_overview_choices": false, "plan_overview_levels": false, "level_workload_bands": false, "theme_settings": false, "school_settings": false} {
		if o.count(`SELECT count(*)::integer FROM pg_class WHERE relname = $1 AND relkind = 'r'`, table) == 0 {
			continue
		}
		o.exec(`ALTER TABLE ` + table + ` RENAME TO gone_` + table)
		_, _, read := o.read(o.lukas, o.epoch, nil)
		_, file := o.export(o.lukas, o.epoch, o.leo)
		if code(read) != codes.Internal && code(file) != codes.Internal || both && code(read) != codes.Internal {
			t.Errorf("without %s: %v, %v", table, read, file)
		}
		o.exec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table)
	}
	broken := &sent[epochsv1.GetPlanOverviewResponse]{ctx: o.lukas, err: context.Canceled}
	if err := o.svc.GetPlanOverview(&epochsv1.GetPlanOverviewRequest{}, broken); err == nil || len(broken.list) != 1 {
		t.Errorf("a broken stream: %v", err)
	}
	cut := &sent[epochsv1.ExportWeekPlansResponse]{ctx: o.lukas, err: context.Canceled}
	if err := o.svc.ExportWeekPlans(&epochsv1.ExportWeekPlansRequest{StudentIds: []string{o.leo}}, cut); err == nil {
		t.Error("a broken stream of the file")
	}
	for _, f := range [][2]string{{"plan_overview_levels", "INSERT OR UPDATE"}, {"admin_audit_log", "INSERT"}, {"domain_events", "INSERT"}} {
		undo := o.plant(f[0], f[1])
		if err := o.on(o.primar, false); code(err) != codes.Internal {
			t.Errorf("%s of %s: %v", f[1], f[0], err)
		}
		undo()
	}
	if o.count(`SELECT count(*)::integer FROM plan_overview_levels WHERE enabled`) != 2 {
		t.Error("a failed save left a trace")
	}
	undo := o.plant("plan_overview_choices", "INSERT")
	if _, err := o.svc.SavePlanOverviewChoice(o.lukas, &epochsv1.SavePlanOverviewChoiceRequest{IdempotencyKey: key(), Choice: &epochsv1.PlanOverviewChoice{}}); code(err) != codes.Internal {
		t.Errorf("a choice that is not kept: %v", err)
	}
	undo()
	o.pool.Close()
	if _, err := o.svc.ListPlanOverviewLevels(o.admin, &epochsv1.ListPlanOverviewLevelsRequest{}); code(err) != codes.Internal {
		t.Errorf("without a database: %v", err)
	}
}

// countingConn counts the queries that go through it.
type countingConn struct {
	plans.Conn
	n int
}

func (c *countingConn) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n++
	return c.Conn.Query(ctx, sql, args...)
}

func (c *countingConn) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n++
	return c.Conn.QueryRow(ctx, sql, args...)
}

// REQ-CUST-ACAD-089: a window is free in the overview exactly when the list of who is free names the child, whatever stands in it.
func TestPlanOverview_free(t *testing.T) {
	t.Parallel()
	o := newOverview(t)
	if err := o.on(o.upper, true); err != nil {
		t.Fatal(err)
	}
	grid := o.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	timetable := plans.NewTimetableService(o.site.svc)
	// week is Norah's Tuesday, after every window of every child was compared with the list.
	week := func(name string) (string, *epochsv1.PlanOverviewWeek) {
		t.Helper()
		all := &epochsv1.PlanOverviewChoice{LevelId: o.upper}
		_, children := o.must(o.office, o.epoch, all)
		list, err := timetable.ListFreeStudents(o.office, &epochsv1.ListFreeStudentsRequest{EpochId: o.epoch, GridId: grid})
		if err != nil {
			t.Fatal(err)
		}
		free := map[string]bool{}
		for _, w := range list.Windows {
			for _, f := range w.Free {
				st := list.Students[f.Student]
				free[fmt.Sprint(st.ClassName, st.Name[:strings.Index(st.Name, " ")+2], w.Weekday, w.Position)] = true
			}
		}
		var nora *epochsv1.PlanOverviewWeek
		for _, c := range children {
			if c.StudentId == o.nora {
				nora = c.Week
			}
			for _, d := range c.Week.Days {
				for i, cell := range d.Cells {
					if p := c.Week.Columns[i].Position; cell.Window && p > 0 && cell.FixedLabel == "" {
						if want := free[fmt.Sprint(c.ClassName, c.Name[:strings.Index(c.Name, " ")+2], d.Weekday, p)]; cell.Free != want {
							t.Errorf("%s: %s, weekday %d, window %d: free %v, the list says %v", name, c.Name, d.Weekday, p, cell.Free, want)
						}
					} else if cell.Free {
						t.Errorf("%s: %s, weekday %d: free in no window of the grid", name, c.Name, d.Weekday)
					}
				}
			}
		}
		return strings.Split(drawnWeek(nora), "\n")[1], nora
	}
	entry := func(w *epochsv1.PlanOverviewWeek) *epochsv1.PlanOverviewEntry { return w.Days[1].Cells[3].Entries[0] }

	o.exec(`INSERT INTO self_modules (student_id, epoch_id, title, workload_ws, weekday, window_position, grid_id, submitted_at, created_at, updated_at)
		SELECT $1::uuid, $2::uuid, 'Herbarium', 1, 2, 4, $3::uuid, $4, $4, $4`, o.nora, o.epoch, grid, o.clock.Now())
	for state, want := range map[string]epochsv1.SelfModuleState{"PROPOSED": epochsv1.SelfModuleState_SELF_MODULE_STATE_PROPOSED,
		"REVISION_REQUESTED": epochsv1.SelfModuleState_SELF_MODULE_STATE_REVISION_REQUESTED, "APPROVED": epochsv1.SelfModuleState_SELF_MODULE_STATE_UNSPECIFIED} {
		o.exec(`UPDATE self_modules SET state = $1, decided_by = $2::uuid, decided_at = $3, decision_comment = 'Bitte kürzer'`, state, o.lukasID, o.clock.Now())
		if got, w := week(state); got != "2 frei | frei | frei | / | Herbarium | frei" || entry(w).SelfState != want {
			t.Errorf("a self module in %s: %s %v", state, got, w.Days[1].Cells[3].Entries)
		}
	}
	// The paper has no self module that waits.
	o.exec(`UPDATE self_modules SET state = 'PROPOSED', decided_by = NULL, decided_at = NULL, decision_comment = NULL`)
	if f, err := o.export(o.lukas, o.epoch, o.nora); err != nil || strings.Contains(printed(f.Data), "Herbarium") {
		t.Errorf("a proposal on paper: %v", err)
	}
	o.exec(`DELETE FROM self_modules`)

	o.exec(`INSERT INTO coaching_grid_settings (grid_id, enabled, updated_at) VALUES ($1::uuid, true, $2) ON CONFLICT (grid_id) DO UPDATE SET enabled = true`, grid, o.clock.Now())
	appointment := o.id(`INSERT INTO coaching_appointments (coach_user_id, grid_id, weekday, window_id, repeat, first_day, last_day, updated_at, row_version)
		SELECT $2::uuid, grid_id, 2, time_window_id, 'ONCE', '2026-10-27', '2026-10-27', $3, 1 FROM time_windows WHERE grid_id = $1::uuid AND weekday = 2 AND position = 4
		RETURNING appointment_id::text`, grid, o.lukasID, o.clock.Now())
	o.exec(`INSERT INTO coaching_appointment_students (appointment_id, student_id) VALUES ($1::uuid, $2::uuid)`, appointment, o.nora)
	if got, w := week("a single appointment"); got != "2 frei | frei | frei | / | frei + Coaching | frei" || entry(w).OnceOn.GetDay() != 27 {
		t.Errorf("a single appointment: %s", got)
	}
	o.exec(`UPDATE coaching_appointments SET repeat = 'WEEKLY', last_day = NULL`)
	if got, w := week("a weekly appointment"); got != "2 frei | frei | frei | / | Coaching | frei" || entry(w).OnceOn != nil {
		t.Errorf("a weekly appointment: %s", got)
	}

	// An offering of another grid without a fixed time says whose it is.
	other := o.id(`INSERT INTO time_grids (name, level_id) VALUES ('Atelier', $1::uuid) RETURNING time_grid_id::text`, o.primar)
	loose := o.offer("Zeichnen", 0, 0, 0, 0, true)
	if _, err := o.site.svc.Enrol(o.admin, &epochsv1.EnrolRequest{IdempotencyKey: key(), StudentId: o.nora, OfferingId: loose}); err != nil {
		t.Fatal(err)
	}
	o.exec(`UPDATE module_offerings SET grid_id = $1::uuid WHERE offering_id = $2::uuid`, other, loose)
	if _, w := week("without a fixed time"); len(w.Unplaced) != 1 || w.Unplaced[0].GridName != "Atelier" || w.Unplaced[0].OfferingId != loose {
		t.Errorf("without a fixed time: %v", w.Unplaced)
	}

	// Only the children a live event named.
	some := func(ids ...string) ([]*epochsv1.PlanOverviewChild, error) {
		stream := &sent[epochsv1.GetPlanOverviewResponse]{ctx: o.lukas}
		err := o.svc.GetPlanOverview(&epochsv1.GetPlanOverviewRequest{EpochId: o.epoch, StudentIds: ids}, stream)
		if err != nil {
			return nil, err
		}
		return stream.list[0].Children, nil
	}
	if got, err := some(o.nora, o.studentNamed("Noah Stucki")); err != nil || namesOf(got) != "Norah K." || got[0].Week == nil {
		t.Errorf("one of his coachees and one of another coach: %s %v", namesOf(got), err)
	}
	if _, err := some("x"); code(err) != codes.InvalidArgument {
		t.Errorf("no UUID: %v", err)
	}
}

// offerOn creates an offering with its own time in a room of a time grid (empty: the default grid), releases it with the reason (none:
// the release may be held back by a warning) and returns its ID and the release response.
func (s *site) offerOn(module string, weekday int, start, end, room, grid, reason string) (string, *epochsv1.ReleaseOfferingResponse) {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields: &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`),
			Weekday: int32(weekday), OwnStart: start, OwnEnd: end, RoomId: room, GridId: grid}})
	if err != nil {
		s.t.Fatalf("own time %s: %v", module, err)
	}
	rel, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: reason})
	if err != nil {
		s.t.Fatalf("release %s: %v", module, err)
	}
	return made.Offering.Id, rel
}
