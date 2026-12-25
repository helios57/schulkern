package weekplans_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
	"google.golang.org/grpc/status"
	"log/slog"
)

// what somebody may do with the plans of Leo, in words; "-" for nothing. The plans are the draft of the next week and the released one of this week.
func (s *site) may(name, student string) string {
	s.t.Helper()
	out, err := s.svc.GetWeekPlans(s.as(name), &weekplansv1.GetWeekPlansRequest{StudentId: student})
	if status.Code(err) == codes.PermissionDenied && status.Convert(err).Message() == "student" {
		return "-"
	}
	s.ok(err)
	words := []string{"read"}
	if slices.ContainsFunc(out.Plans, func(p *weekplansv1.WeekPlanSummary) bool { return !p.Released }) {
		words = append(words, "draft")
	}
	for word, may := range map[string]bool{"edit": out.CanEdit, "tick": out.CanTick, "add": out.CanAdd, "reflect": out.CanReflect, "hide": out.CanHide} {
		if may {
			words = append(words, word)
		}
	}
	if out.Plan != nil && out.Plan.Reflection != nil {
		words = append(words, "sees:"+out.Plan.Reflection.Challenges)
	}
	slices.Sort(words[1:])
	return strings.Join(words, " ")
}

// Who reads and does what: the table of PROFILES §3, with a look back that everybody sees and then one that is hidden.
//
// @UJ-16.E100
func TestRights_theTableOfTheProfiles(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	for _, student := range []string{s.leo, s.norah} {
		plan, err := s.write(lukas, student, "2027-01-11", "2027-01-15", true, area("Lesen", "Buch"))
		s.ok(err)
		_, err = s.write(lukas, student, "2027-01-18", "2027-01-22", false, area("Lesen", "GEHEIMER ENTWURF"))
		s.ok(err)
		_, err = s.svc.SaveWeekPlanReflection(lukas, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Challenges: "viel"})
		s.ok(err)
	}
	// Petra Lang stands in for Lukas; Daniel Ryser works at the level of Leo; Miriam Hofer works at another one; Ruth Ammann coaches others of Leo's class; Claudia
	// Schmid is care staff without an entry of where she works.
	s.deputy("Lukas Meier", "Petra Lang", "[2027-01-10,2027-01-13)")
	s.exec(`INSERT INTO staff_places (user_id, level_id) VALUES ($1::uuid, $2::uuid), ($3::uuid, $4::uuid)`, s.person("Simon Hunziker"), s.level("Primarschule"), s.person("Elena Rossi"), s.level("Primarschule"))
	all := "read draft edit hide reflect sees:viel tick"
	for _, x := range []struct{ who, leo, hidden, norah string }{
		{"Lukas Meier", all, all, all},
		{"Karin Tobler", all, all, all},
		{"Petra Lang", "read draft edit sees:viel tick", "read draft edit tick", "read draft edit sees:viel tick"},
		{"Simon Hunziker", "read sees:viel", "read", "read sees:viel"}, // coaches somebody at Norah's level
		{"Ruth Ammann", "read sees:viel", "read", "-"},
		{"Claudia Schmid", "-", "-", "-"},
		{"Andrea Brunner", "-", "-", "-"}, // the secretary
		{"Mirjam Keller", "read sees:viel", "read", "read sees:viel"},
		{"Norah Keller", "-", "-", "read add reflect sees:viel tick"},
		{"Jonas Flury", "-", "-", "-"},
		{"Elena Rossi", "-", "-", "-"}, // the kitchen, also with an entry of where she works
		{"Marc Bühler", "-", "-", "-"},
	} {
		same(t, x.who+" about Leo", s.may(x.who, s.leo), x.leo)
		same(t, x.who+" about Norah", s.may(x.who, s.norah), x.norah)
	}
	leosPlan := s.read(lukas, s.leo, "").Plan
	hide := func(ctx context.Context, hidden bool) error {
		_, err := s.svc.HideWeekPlanReflection(ctx, &weekplansv1.HideWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: leosPlan.Id, Hidden: hidden})
		return err
	}
	s.want("the deputy hides", hide(s.as("Petra Lang"), true), codes.PermissionDenied, "student")
	s.ok(hide(lukas, true))
	s.ok(hide(lukas, true)) // hidden already
	for _, x := range []struct{ who, hidden string }{{"Lukas Meier", all}, {"Karin Tobler", all}, {"Petra Lang", "read draft edit tick"}, {"Simon Hunziker", "read"}, {"Ruth Ammann", "read"}, {"Mirjam Keller", "read"}} {
		same(t, x.who+" about Leo, hidden", s.may(x.who, s.leo), x.hidden)
	}
	// Nothing says that there is one: the answer is the one of a plan nobody looked back on.
	mirjam := s.as("Mirjam Keller")
	hidden := s.read(mirjam, s.leo, leosPlan.Id)
	s.exec(`DELETE FROM week_plan_reflections WHERE plan_id = $1::uuid`, leosPlan.Id)
	if none := s.read(mirjam, s.leo, leosPlan.Id); !proto.Equal(hidden, none) {
		t.Errorf("hidden:\n%v\nnone:\n%v", hidden, none)
	}
	// The next day the deputy is only a member of the team at Norah's level.
	s.clock.Set(time.Date(2027, 1, 13, 8, 0, 0, 0, clock.Zurich))
	same(t, "the deputy after her days", s.may("Petra Lang", s.leo)+" / "+s.may("Petra Lang", s.norah), "read / read sees:viel") // she coaches somebody at the level of Leo too
}

// A deputy for single coachees makes the plans of these and reads no others: not of the other coachees, not of the rest of their level (issue 519).
func TestRights_aDeputyForSingleCoachees(t *testing.T) {
	s := newSite(t)
	lukas, jonas := s.as("Lukas Meier"), s.student("Jonas Flury")
	for _, student := range []string{s.norah, jonas} {
		_, err := s.write(lukas, student, "2027-01-11", "2027-01-15", false, area("Lesen", "Buch"))
		s.ok(err)
	}
	s.deputy("Lukas Meier", "Miriam Hofer", "[2027-01-10,2027-01-13)")
	same(t, "for all of them", s.may("Miriam Hofer", s.norah)+" / "+s.may("Miriam Hofer", jonas), "read draft edit tick / read draft edit tick")
	s.exec(`UPDATE coach_deputies SET selected = true`)
	s.exec(`INSERT INTO coach_deputy_students (deputy_id, student_id) SELECT deputy_id, $1::uuid FROM coach_deputies`, s.norah)
	same(t, "for Norah alone", s.may("Miriam Hofer", s.norah)+" / "+s.may("Miriam Hofer", jonas), "read draft edit tick / -")
	s.clock.Set(time.Date(2027, 1, 13, 8, 0, 0, 0, clock.Zurich))
	same(t, "after her days", s.may("Miriam Hofer", s.norah)+" / "+s.may("Miriam Hofer", jonas), "- / -")
}

// Whoever may not know of a draft gets the answer of a plan that is not there, and nobody does more than she may.
func TestRights_commands(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	draft, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", false, area("Lesen", "Buch"))
	s.ok(err)
	task, areaID := s.read(lukas, s.norah, "").Plan.Areas[0].Tasks[0].Id, s.read(lukas, s.norah, "").Plan.Areas[0].Id
	tick := func(ctx context.Context) error {
		_, err := s.svc.TickWeekPlanTask(ctx, &weekplansv1.TickWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: task, Done: true})
		return err
	}
	own := func(ctx context.Context, taskID string) error {
		_, err := s.svc.SaveOwnWeekPlanTask(ctx, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: draft.PlanId, TaskId: taskID, AreaId: areaID, Text: "x"})
		return err
	}
	remove := func(ctx context.Context) error {
		_, err := s.svc.RemoveOwnWeekPlanTask(ctx, &weekplansv1.RemoveOwnWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: task})
		return err
	}
	reflect := func(ctx context.Context, version int64, text string) error {
		_, err := s.svc.SaveWeekPlanReflection(ctx, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: draft.PlanId, RowVersion: version, Insights: text})
		return err
	}
	norah, mirjam := s.as("Norah Keller"), s.as("Mirjam Keller")
	s.want("she ticks in a draft", tick(norah), codes.NotFound, "plan")
	s.want("she adds to a draft", own(norah, ""), codes.NotFound, "plan")
	s.want("she looks back on a draft", reflect(norah, 0, "x"), codes.NotFound, "plan")
	s.want("the coach looks back on a draft", reflect(lukas, 0, "x"), codes.FailedPrecondition, "draft")
	_, err = s.svc.GetWeekPlans(norah, &weekplansv1.GetWeekPlansRequest{PlanId: draft.PlanId})
	s.want("she opens a draft", err, codes.NotFound, "plan")
	if out := s.read(norah, "", ""); out.Plan != nil || len(out.Plans) != 0 {
		t.Errorf("she learns of a draft: %v", out)
	}
	_, err = s.svc.ReleaseWeekPlan(lukas, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: draft.PlanId, RowVersion: draft.RowVersion})
	s.ok(err)
	s.want("a guardian ticks", tick(mirjam), codes.PermissionDenied, "student")
	s.want("a guardian adds", own(mirjam, ""), codes.PermissionDenied, "student")
	s.want("the coach writes a task of the child", own(lukas, ""), codes.PermissionDenied, "student")
	s.want("she changes a task of the coach", own(norah, task), codes.PermissionDenied, "student")
	s.want("she removes a task of the coach", remove(norah), codes.PermissionDenied, "student")
	s.want("she changes one that is gone", own(norah, key()), codes.NotFound, "task")
	s.want("a guardian looks back", reflect(mirjam, 0, "x"), codes.PermissionDenied, "student")
	_, err = s.write(norah, s.norah, "2027-01-18", "2027-01-22", true, area("Lesen"))
	s.want("she makes a plan", err, codes.PermissionDenied, "student")
	_, err = s.svc.GetWeekPlanStart(mirjam, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.norah})
	s.want("a guardian opens the form", err, codes.PermissionDenied, "student")
	_, err = s.svc.GetWeekPlanStart(mirjam, &weekplansv1.GetWeekPlanStartRequest{StudentId: s.mael})
	s.want("the form of another child", err, codes.PermissionDenied, "student")
	s.ok(tick(norah))
	s.ok(reflect(norah, 0, "Gut"))
	s.want("a look back somebody else changed", reflect(lukas, 0, "Besser"), codes.Aborted, "stale")
	s.ok(reflect(lukas, 1, "Gut, sagt sie."))
	for range 40 {
		s.ok(own(norah, ""))
	}
	s.want("the forty-first task", own(norah, ""), codes.FailedPrecondition, "full")

	// While the level is off everything is read and nothing changes.
	levels, err := s.admin.ListWeekPlanLevels(s.as("Karin Tobler"), nil)
	s.ok(err)
	at := slices.IndexFunc(levels.Levels, func(l *weekplansv1.WeekPlanLevel) bool { return l.Name == "Orientierungsschule" })
	_, err = s.admin.SaveWeekPlanLevel(s.as("Karin Tobler"), &weekplansv1.SaveWeekPlanLevelRequest{IdempotencyKey: key(), LevelId: levels.Levels[at].LevelId, Areas: levels.Levels[at].Areas, RowVersion: levels.Levels[at].RowVersion})
	s.ok(err)
	s.want("a tick", tick(norah), codes.FailedPrecondition, "level_off")
	_, err = s.write(lukas, s.norah, "2027-01-18", "2027-01-22", true, area("Lesen"))
	s.want("a new plan", err, codes.FailedPrecondition, "level_off")
	if out := s.read(norah, "", ""); out.Plan == nil || out.CanTick || out.CanAdd || out.CanReflect {
		t.Errorf("a level that is off: %v", out)
	}
	if strings.Contains(rows(s.list(lukas, "", nil)), "Norah") {
		t.Error("a child of a level that is off is in the overview")
	}
}

// A member of the staff reads about her own child as its guardian alone, and whoever a restriction names nothing; a child who left keeps her plans for the
// family and the school admin.
func TestRights_ownChildrenRestrictionsAndLeaving(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	for _, student := range []string{s.leo, s.mael} {
		_, err := s.write(lukas, student, "2027-01-11", "2027-01-15", true, area("Lesen", "Buch"))
		s.ok(err)
	}
	s.link("Lukas Meier", s.leo)
	same(t, "the coach about his own child", s.may("Lukas Meier", s.leo), "read")
	if strings.Contains(rows(s.list(s.as("Lukas Meier"), "", nil)), "Leo") {
		t.Error("his own child is among his coachees")
	}
	same(t, "his page as a guardian", s.read(s.as("Lukas Meier"), "", "").StudentId, s.leo)
	s.exec(`INSERT INTO pickup_restrictions (student_id, user_id, person_name, reference, valid_period, recorded_at)
		VALUES ($1::uuid, $2::uuid, 'x', 'KESB 2027-1', '[2027-06-01,)', '2027-01-01')`, s.leo, s.person("Lukas Meier"))
	same(t, "a restriction that begins later", s.may("Lukas Meier", s.leo), "-")
	s.exec(`UPDATE student_guardians SET info_only = true WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, s.leo, s.person("Mirjam Keller"))
	same(t, "a guardian who is only informed", s.may("Mirjam Keller", s.leo), "-")

	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-11') WHERE student_id = $1::uuid`, s.mael)
	s.clock.Set(time.Date(2027, 1, 14, 8, 0, 0, 0, clock.Zurich))
	same(t, "the coach of a child who left", s.may("Lukas Meier", s.mael), "-")
	same(t, "the school admin", s.may("Karin Tobler", s.mael), "read sees:")
	sandra := s.text(`SELECT u.first_name || ' ' || u.last_name FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u USING (user_id) WHERE sg.student_id = $1::uuid AND sg.custody LIMIT 1`, s.mael)
	same(t, "her mother", s.may(sandra, s.mael), "read")
	_, err := s.write(s.as("Karin Tobler"), s.mael, "2027-01-18", "2027-01-22", true, area("Lesen"))
	s.want("a plan for a child who left", err, codes.PermissionDenied, "student")
}

// The look back is sealed, and no word of a plan stands in an event, a stored answer or the log.
//
// @UJ-16.E101
func TestReflection_sealedAndNowhereElse(t *testing.T) {
	s := newSite(t)
	lukas, norah := s.as("Lukas Meier"), s.as("Norah Keller")
	plan, err := s.write(lukas, s.norah, "2027-01-11", "2027-01-15", false, area("Lesen", "Geheimaufgabe"))
	s.ok(err)
	scopes := func() string {
		return s.text(`SELECT coalesce((SELECT string_agg(coalesce(u.first_name, x), ', ' ORDER BY coalesce(u.first_name, x))
			FROM (SELECT DISTINCT unnest(scopes) x FROM (SELECT scopes FROM domain_events ORDER BY event_id DESC LIMIT 1) e) y LEFT JOIN users u ON 'user:' || u.user_id = y.x), '')`)
	}
	same(t, "who hears of a draft", scopes(), "Karin, Lukas")
	_, err = s.svc.ReleaseWeekPlan(lukas, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: plan.PlanId, RowVersion: plan.RowVersion})
	s.ok(err)
	for _, want := range []string{"Mirjam", "Nora", "teachers", "care"} {
		if !strings.Contains(scopes(), want) {
			t.Errorf("%s does not hear of a released plan: %s", want, scopes())
		}
	}
	_, err = s.svc.HideWeekPlanReflection(lukas, &weekplansv1.HideWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Hidden: true})
	s.ok(err)
	_, err = s.svc.SaveWeekPlanReflection(norah, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, Challenges: "Geheimsatz"})
	s.ok(err)
	same(t, "who hears of a hidden look back", scopes(), "Karin, Lukas, Nora")
	for _, table := range []string{"week_plan_reflections", "domain_events", "processed_commands", "background_jobs", "admin_audit_log"} {
		for _, word := range []string{"Geheimsatz", "Geheimaufgabe"} {
			if s.text(`SELECT count(*)::text FROM `+table+` t WHERE position($1 IN t::text) > 0 OR position(encode(convert_to($1, 'UTF8'), 'hex') IN t::text) > 0`, word) != "0" {
				t.Errorf("%s holds %s", table, word)
			}
		}
	}
	// A value that does not open is neither empty nor written over.
	other, err := crypto.ParseKeys(crypto.NewKeySpec())
	s.ok(err)
	lost := weekplans.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(s.log, nil)), other, nil, s.blobs)
	out, err := lost.GetWeekPlans(norah, &weekplansv1.GetWeekPlansRequest{})
	s.ok(err)
	if r := out.Plan.Reflection; !r.Unreadable || r.Challenges != "" || r.RowVersion != 1 {
		t.Errorf("a look back that does not open: %v", r)
	}
	_, err = lost.SaveWeekPlanReflection(norah, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: plan.PlanId, RowVersion: 1, Challenges: "neu"})
	s.want("writing over it", err, codes.FailedPrecondition, "unreadable")
	if strings.Contains(s.log.String(), "Geheim") {
		t.Error("the log holds a word of a plan")
	}
}

func TestLevels(t *testing.T) {
	s := newSite(t)
	karin, level := s.as("Karin Tobler"), s.level("Kindergarten")
	save := func(id string, enabled bool, version int64, areas ...string) error {
		_, err := s.admin.SaveWeekPlanLevel(karin, &weekplansv1.SaveWeekPlanLevelRequest{IdempotencyKey: key(), LevelId: id, Enabled: enabled, Areas: areas, RowVersion: version})
		return err
	}
	s.want("no level", save("x", false, 0), codes.InvalidArgument, "level_id")
	s.want("a level that is not there", save(key(), false, 0), codes.NotFound, "level")
	s.want("on without an area", save(level, true, 0), codes.InvalidArgument, "areas")
	s.want("an area twice", save(level, false, 0, "Lesen", "lesen"), codes.InvalidArgument, "areas")
	s.ok(save(level, false, 0, "Basteln"))
	s.want("somebody else saved", save(level, true, 0, "Basteln"), codes.Aborted, "stale")
	s.ok(save(level, false, 1, "Basteln")) // nothing changes
	s.ok(save(level, true, 1, "Basteln", " Singen "))
	same(t, "the trail", s.text(`SELECT string_agg(coalesce(before_value, '') || ' → ' || after_value, E'\n' ORDER BY entry_id) FROM admin_audit_log WHERE field = $1 AND after_value LIKE 'Kinder%'`, weekplans.AuditField),
		"Kindergarten: false ·  → Kindergarten: false · Basteln\nKindergarten: false · Basteln → Kindergarten: true · Basteln, Singen")
}

// Who has the week plans in her menu.
func TestMenu(t *testing.T) {
	s := newSite(t)
	shows := func(name string) bool {
		var roles int32
		s.ok(s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, s.person(name)).Scan(&roles))
		out, err := weekplans.Menu{}.Shows(context.Background(), s.pool, s.clock.Now(), s.person(name), authz.Role(roles))
		s.ok(err)
		return out
	}
	for name, want := range map[string]bool{"Karin Tobler": true, "Lukas Meier": true, "Norah Keller": true, "Mirjam Keller": true, "Claudia Schmid": false, "Andrea Brunner": false, "Thomas Frei": false} {
		if shows(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	s.exec(`INSERT INTO staff_places (user_id, level_id) VALUES ($1::uuid, $2::uuid)`, s.person("Claudia Schmid"), s.level("Primarschule"))
	if !shows("Claudia Schmid") {
		t.Error("the care staff of the level has no entry")
	}
	_, err := s.write(s.as("Lukas Meier"), s.norah, "2027-01-11", "2027-01-15", true, area("Lesen"))
	s.ok(err)
	s.exec(`UPDATE week_plan_levels SET enabled = false`)
	for name, want := range map[string]bool{"Karin Tobler": true, "Lukas Meier": false, "Norah Keller": true} {
		if shows(name) != want {
			t.Errorf("with every level off, %s: %v", name, !want)
		}
	}
}

// Without a database every call says no more than that it failed.
func TestCalls_aLostDatabase(t *testing.T) {
	s := newSite(t)
	lukas := s.as("Lukas Meier")
	s.pool.Close()
	calls := map[string]func(ctx context.Context) error{
		"list": func(ctx context.Context) error { _, err := s.svc.ListWeekPlans(ctx, nil); return err },
		"read": func(ctx context.Context) error { _, err := s.svc.GetWeekPlans(ctx, nil); return err },
		"start": func(ctx context.Context) error {
			_, err := s.svc.GetWeekPlanStart(ctx, &weekplansv1.GetWeekPlanStartRequest{StudentId: key()})
			return err
		},
		"choice": func(ctx context.Context) error {
			_, err := s.svc.SaveWeekPlanChoice(ctx, &weekplansv1.SaveWeekPlanChoiceRequest{IdempotencyKey: key()})
			return err
		},
		"save": func(ctx context.Context) error {
			_, err := s.write(ctx, s.leo, "2027-01-11", "2027-01-15", true, area("Lesen"))
			return err
		},
		"release": func(ctx context.Context) error {
			_, err := s.svc.ReleaseWeekPlan(ctx, &weekplansv1.ReleaseWeekPlanRequest{IdempotencyKey: key(), PlanId: key()})
			return err
		},
		"delete": func(ctx context.Context) error {
			_, err := s.svc.DeleteWeekPlan(ctx, &weekplansv1.DeleteWeekPlanRequest{IdempotencyKey: key(), PlanId: key()})
			return err
		},
		"add": func(ctx context.Context) error {
			_, err := s.svc.AddTaskToWeekPlans(ctx, &weekplansv1.AddTaskToWeekPlansRequest{IdempotencyKey: key(), PlanIds: []string{key()}, Area: "x", Task: &weekplansv1.NewWeekPlanTask{Text: "x"}})
			return err
		},
		"tick": func(ctx context.Context) error {
			_, err := s.svc.TickWeekPlanTask(ctx, &weekplansv1.TickWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: key()})
			return err
		},
		"own": func(ctx context.Context) error {
			_, err := s.svc.SaveOwnWeekPlanTask(ctx, &weekplansv1.SaveOwnWeekPlanTaskRequest{IdempotencyKey: key(), PlanId: key(), AreaId: key(), Text: "x"})
			return err
		},
		"remove": func(ctx context.Context) error {
			_, err := s.svc.RemoveOwnWeekPlanTask(ctx, &weekplansv1.RemoveOwnWeekPlanTaskRequest{IdempotencyKey: key(), TaskId: key()})
			return err
		},
		"reflect": func(ctx context.Context) error {
			_, err := s.svc.SaveWeekPlanReflection(ctx, &weekplansv1.SaveWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: key()})
			return err
		},
		"hide": func(ctx context.Context) error {
			_, err := s.svc.HideWeekPlanReflection(ctx, &weekplansv1.HideWeekPlanReflectionRequest{IdempotencyKey: key(), PlanId: key()})
			return err
		},
		"levels": func(ctx context.Context) error { _, err := s.admin.ListWeekPlanLevels(ctx, nil); return err },
		"level": func(ctx context.Context) error {
			_, err := s.admin.SaveWeekPlanLevel(ctx, &weekplansv1.SaveWeekPlanLevelRequest{IdempotencyKey: key(), LevelId: key()})
			return err
		},
	}
	for name, call := range calls {
		s.want(name, call(lukas), codes.Internal, "internal")
		if name != "levels" {
			s.want(name+" without a session", call(context.Background()), codes.Unauthenticated, "no session")
		}
	}
}
