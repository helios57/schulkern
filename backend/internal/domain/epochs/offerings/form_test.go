package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

const (
	guided = epochsv1.ModuleKind_MODULE_KIND_GUIDED
	tasks  = epochsv1.ModuleKind_MODULE_KIND_TASKS
	study  = epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME
	course = epochsv1.ModuleKind_MODULE_KIND_OFFER
)

// formSite is an offering of Töpfern (guided, 1 WS) in Epoch 2 with the plans of the feature behind the service.
type formSite struct {
	*site
	module, teacher, epoch string
	admin                  context.Context
}

func newFormSite(t *testing.T) formSite {
	s := newSite(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	s.svc.Places = plans.NewService(s.pool, s.clk, quiet)
	return formSite{site: s, module: s.id(`SELECT module_id::text FROM modules WHERE title = 'Töpfern'`),
		teacher: s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`),
		epoch:   s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), admin: s.as(s.only(authz.RoleSchoolAdmin, 0))}
}

func (s formSite) create(f *epochsv1.OfferingFields) (*epochsv1.Offering, error) {
	f.EpochId = s.epoch
	if !f.NoFixedTime && f.Weekday == 0 {
		f.Weekday, f.FirstWindow, f.LastWindow = 2, 4, 4
	}
	got, err := s.svc.CreateOffering(s.as(s.teacher), &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: s.module, Fields: f})
	return got.GetOffering(), err
}

func (s formSite) change(o *epochsv1.Offering, mod func(*epochsv1.OfferingFields), req *epochsv1.UpdateOfferingRequest) (*epochsv1.UpdateOfferingResponse, error) {
	f := proto.Clone(o.Fields).(*epochsv1.OfferingFields)
	mod(f)
	req.IdempotencyKey, req.OfferingId, req.Fields = key(), o.Id, f
	return s.svc.UpdateOffering(s.as(s.teacher), req)
}

func to(k epochsv1.ModuleKind) func(*epochsv1.OfferingFields) {
	return func(f *epochsv1.OfferingFields) { f.Kind, f.WorkloadTenths = k, 0 }
}

// UJ-02.S112, E106; REQ-CUST-ACAD-088: an offering has a Modulform of its own, and the rules follow it: the hours, the fixed time, the Arten.
func TestForm_theRulesFollowTheOffering(t *testing.T) {
	s := newFormSite(t)
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	art := func(kind, label string) string {
		return s.id(`INSERT INTO offering_types (grid_id, label, kind, position) VALUES ($1::uuid, $2, $3, (SELECT count(*) + 1 FROM offering_types)) RETURNING type_id::text`, def, label, kind)
	}
	art("GUIDED", "Input")
	first, second := art("TASKS", "Auftrag"), art("TASKS", "Werkstatt")

	o, err := s.create(&epochsv1.OfferingFields{Kind: tasks})
	if err != nil || o.ModuleKind != tasks || o.Fields.Kind != tasks || o.WorkloadTenths != 10 || o.TypeLabel != "Auftrag" || o.KeepsPast {
		t.Fatalf("Aufträge with the hours of the module: %v %v", o, err)
	}
	got, err := s.change(o, func(f *epochsv1.OfferingFields) { f.TypeId, f.WorkloadTenths = second, 15 }, &epochsv1.UpdateOfferingRequest{})
	if err != nil || got.Offering.TypeLabel != "Werkstatt" || got.Offering.WorkloadTenths != 15 {
		t.Fatalf("an Art of the new form: %v %v", got, err)
	}
	o = got.Offering
	if got, err = s.change(o, func(f *epochsv1.OfferingFields) { to(study)(f); f.TypeId = "" }, &epochsv1.UpdateOfferingRequest{}); err != nil || got.Offering.ModuleKind != study || got.Offering.WorkloadTenths != 0 {
		t.Fatalf("a study time counts none: %v %v", got, err)
	}
	// The module's own form is no form of its own.
	if got, err = s.change(o, func(f *epochsv1.OfferingFields) { to(guided)(f); f.TypeId = "" }, &epochsv1.UpdateOfferingRequest{}); err != nil || got.Offering.Fields.Kind != 0 || got.Offering.ModuleKind != guided || got.Offering.WorkloadTenths != 10 {
		t.Fatalf("back to the template: %v %v", got, err)
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid AND kind IS NULL AND NOT kind_chosen`, o.Id) != 1 {
		t.Error("the template left a form behind")
	}

	for name, c := range map[string]struct {
		fields *epochsv1.OfferingFields
		want   string
	}{
		"an unknown form":          {&epochsv1.OfferingFields{Kind: 99}, "kind"},
		"an Angebot without time":  {&epochsv1.OfferingFields{Kind: course, NoFixedTime: true}, "offer_needs_time"},
		"hours of a study time":    {&epochsv1.OfferingFields{Kind: study, WorkloadTenths: 10}, "workload"},
		"an Art of the other form": {&epochsv1.OfferingFields{TypeId: first}, "type"},
	} {
		if _, err := s.create(c.fields); code(err) != codes.InvalidArgument || message(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A module without hours has none to lend.
	s.exec(`UPDATE modules SET kind = 'STUDY_TIME', workload_ws = NULL WHERE module_id = $1::uuid`, s.module)
	if _, err := s.create(&epochsv1.OfferingFields{Kind: tasks}); code(err) != codes.InvalidArgument || message(err) != "workload" {
		t.Errorf("no hours anywhere: %v", err)
	}
	if o, err := s.create(&epochsv1.OfferingFields{Kind: tasks, WorkloadTenths: 20}); err != nil || o.WorkloadTenths != 20 {
		t.Errorf("hours of its own: %v %v", o, err)
	}
}

// UJ-02.S113; REQ-CUST-ACAD-088: another form of a released offering says before the save how many plans lose hours and who falls below
// her target; it needs a reason then, and tells the families, coaches and teachers old and new.
func TestForm_withEnrolments(t *testing.T) {
	s := newFormSite(t)
	o, err := s.create(&epochsv1.OfferingFields{})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, o.Id)
	students := s.students(5)
	for i, state := range []string{"CONFIRMED", "CONFIRMED", "REQUESTED", "REQUESTED"} {
		s.enrol(students[i], s.epoch, o.Id, state)
	}
	s.exec(`UPDATE enrolments SET status = 'PENDING', warnings = '{CLASH}' WHERE plan_id = (SELECT plan_id FROM epoch_plans WHERE student_id = $1::uuid)`, students[3])
	// The first has exactly her target, the second is below it before and after, the third has an individual target of 0,5 WS.
	s.exec(`UPDATE epoch_plans SET target_min_ws = 1, target_max_ws = 2 WHERE student_id = $1::uuid`, students[0])
	s.exec(`UPDATE epoch_plans SET target_min_ws = 0.5, target_max_ws = 1, target_individual = true WHERE student_id = $1::uuid`, students[2])
	// The fifth is below her target already and keeps 16,5 WS now: another form leaves her below the least of her level.
	other, err := s.create(&epochsv1.OfferingFields{Weekday: 1, FirstWindow: 1, LastWindow: 1, WorkloadTenths: 155})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, other.Id)
	s.enrol(students[4], s.epoch, o.Id, "CONFIRMED")
	s.enrol(students[4], s.epoch, other.Id, "CONFIRMED")
	name := func(i int) string {
		return s.id(`SELECT first_name || ' ' || last_name FROM students WHERE student_id = $1::uuid`, students[i])
	}

	// The same hours in another form: nobody loses any, no reason is needed, and everyone is told.
	preview, err := s.change(o, func(f *epochsv1.OfferingFields) { f.Kind = tasks }, &epochsv1.UpdateOfferingRequest{Preview: true})
	if e := preview.GetEffect(); err != nil || !e.Notifies || e.HoursBefore != e.HoursAfter || e.HoursStudents != 0 || len(preview.Warnings) != 0 {
		t.Fatalf("the preview of Aufträge: %v %v", preview, err)
	}
	// Fewer hours: four plans count them, two fall below their target and one below the least; PENDING counts none.
	half := func(f *epochsv1.OfferingFields) { to(study)(f) }
	preview, err = s.change(o, half, &epochsv1.UpdateOfferingRequest{Preview: true})
	if err != nil || preview.Offering.ModuleKind != guided {
		t.Fatal(preview, err)
	}
	e := preview.Effect
	if e.HoursBefore != 10 || e.HoursAfter != 0 || e.HoursStudents != 4 || len(e.Short) != 3 || len(preview.Warnings) != 1 || preview.Warnings[0] != offerings.WarningWorkloadLow {
		t.Fatalf("the preview of a study time: %v %v", e, preview.Warnings)
	}
	for _, short := range e.Short {
		want := map[string][2]int32{name(0): {0, 10}, name(2): {0, 5}, name(4): {155, 160}}[short.Name]
		if want != [2]int32{short.TotalTenths, short.TargetTenths} {
			t.Errorf("below the target: %v, want %v", short, want)
		}
	}
	// The hours of a module that does not count are in no total: nobody loses any (issue 434).
	s.exec(`UPDATE modules SET excluded_from_evaluation = true WHERE module_id = $1::uuid`, s.module)
	if p, err := s.change(o, half, &epochsv1.UpdateOfferingRequest{Preview: true}); err != nil || p.Effect.HoursStudents != 0 || len(p.Effect.Short) != 0 || len(p.Warnings) != 0 {
		t.Fatalf("a module that does not count: %v %v", p, err)
	}
	s.exec(`UPDATE modules SET excluded_from_evaluation = false WHERE module_id = $1::uuid`, s.module)
	held, err := s.change(o, half, &epochsv1.UpdateOfferingRequest{})
	if err != nil || len(held.Warnings) != 1 || held.Offering.ModuleKind != guided || s.count(`SELECT count(*) FROM notifications WHERE kind = $1`, offerings.KindOfferingChanged) != 0 {
		t.Fatalf("held back without a reason: %v %v", held, err)
	}
	// A write that fails in the middle leaves everything as it was.
	for _, table := range []string{"notifications", "admin_audit_log", "domain_events"} {
		undo := s.plant(table, "INSERT", "")
		if _, err := s.change(o, half, &epochsv1.UpdateOfferingRequest{OverrideReason: "x"}); code(err) != codes.Internal {
			t.Errorf("with %s failing: %v", table, err)
		}
		undo()
	}
	saved, err := s.change(o, half, &epochsv1.UpdateOfferingRequest{OverrideReason: "Atelier nur als Lernzeit offen"})
	if err != nil || len(saved.Warnings) != 0 || saved.Offering.ModuleKind != study {
		t.Fatalf("saved with a reason: %v %v", saved, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'OFFERING_CHANGED' AND override AND reason = 'Atelier nur als Lernzeit offen'
		AND before_value = 'kind=GUIDED; hours=1.0' AND after_value = 'kind=STUDY_TIME; hours='`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	for _, u := range s.circles(o.Id, students) {
		params, n := s.params(offerings.KindOfferingChanged, u)
		if u != s.teacher && (n != 1 || params.After != "kind\x1fGUIDED\x1fSTUDY_TIME\nhours\x1f10\x1f0") {
			t.Errorf("the circle: %d notices, %q", n, params.After)
		}
	}
	// The words of the notice in every language.
	render := offerings.Renderers()[offerings.KindOfferingChanged].Render
	view := notify.View{Params: notify.Params{Before: "Töpfern", After: "kind\x1fGUIDED\x1fTASKS\nhours\x1f15\x1f20"}}
	for l, want := range map[i18n.Locale][]string{
		i18n.DeCH: {"Modulform «Treffpunkt» → «Selbstauftrag»", "Wochenstunden 1,5 → 2"},
		i18n.FrCH: {"« Rencontre » → « Tâches autonomes »", "1,5 → 2"},
		i18n.ItCH: {"forma del modulo", "1,5 → 2"},
		i18n.En:   {"module form", "weekly hours 1.5 → 2"},
	} {
		for _, w := range want {
			if text := render(l, view).What; !strings.Contains(text, w) {
				t.Errorf("%v: %q lacks %q", l, text, w)
			}
		}
	}
}

// Issue #517, REQ-CUST-ACAD-039: a notice names the Modulform Blockzeit as the school calls it on that day.
func TestForm_theNoticeSaysTheSchoolsOwnName(t *testing.T) {
	s := newFormSite(t)
	o, err := s.create(&epochsv1.OfferingFields{Kind: study, Weekday: 1, FirstWindow: 1, LastWindow: 1})
	if err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE module_offerings SET status = 'RELEASED', released_at = '2026-10-01T10:00:00Z' WHERE offering_id = $1::uuid`, o.Id)
	s.exec(`INSERT INTO epoch_timetable_settings (study_time_name) VALUES ('Atelierzeit')`)
	s.enrol(s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`), s.epoch, o.Id, "CONFIRMED")
	if _, err := s.change(o, func(f *epochsv1.OfferingFields) { f.Kind, f.WorkloadTenths = guided, 10 }, &epochsv1.UpdateOfferingRequest{}); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE kind = $1 LIMIT 1`, offerings.KindOfferingChanged).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	params, err := notify.ParseParams(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []i18n.Locale{i18n.DeCH, i18n.En} {
		if text := offerings.Renderers()[offerings.KindOfferingChanged].Render(l, notify.View{Params: params}).What; !strings.Contains(text, "Atelierzeit") {
			t.Errorf("%v: %q", l, text)
		}
	}
}

// REQ-CUST-ACAD-088: a changed module leaves an offering with a form of its own alone; a copy beside it keeps the form, one into another
// epoch takes the module's again; an epoch that has ended keeps what was held (E107).
func TestForm_theModuleIsOnlyTheTemplate(t *testing.T) {
	s := newFormSite(t)
	own, err := s.create(&epochsv1.OfferingFields{Kind: tasks, NoFixedTime: true, WorkloadTenths: 20})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.create(&epochsv1.OfferingFields{Weekday: 1, FirstWindow: 1, LastWindow: 1})
	if err != nil {
		t.Fatal(err)
	}
	mods := modules.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := mods.UpdateModule(s.admin, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: s.module,
		Fields: &epochsv1.ModuleFields{Title: "Töpfern", Description: "Ton.", Kind: course}}); err != nil {
		t.Fatalf("the offering without a time is no Angebot: %v", err)
	}
	read := func(id string) *epochsv1.Offering {
		got, err := s.svc.GetOffering(s.admin, &epochsv1.GetOfferingRequest{OfferingId: id})
		if err != nil {
			t.Fatal(err)
		}
		return got.Offering
	}
	if o := read(own.Id); o.ModuleKind != tasks || o.WorkloadTenths != 20 {
		t.Errorf("its own form: %v", o)
	}
	if o := read(plain.Id); o.ModuleKind != course || o.WorkloadTenths != 0 {
		t.Errorf("the template: %v", o)
	}

	copyTo := func(epoch int) (*epochsv1.CopyOfferingResponse, error) {
		return s.svc.CopyOffering(s.admin, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: own.Id,
			EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, epoch)})
	}
	if got, err := copyTo(2); err != nil || got.Offering.Fields.Kind != tasks || got.Offering.WorkloadTenths != 20 {
		t.Errorf("a further group beside it: %v %v", got, err)
	}
	if _, err := copyTo(3); code(err) != codes.InvalidArgument || message(err) != "offer_needs_time" {
		t.Errorf("in the next epoch it is the module's Angebot again: %v", err)
	}

	s.clk.Set(time.Date(2027, 1, 11, 8, 0, 0, 0, clock.Zurich))
	if _, err := s.change(&epochsv1.Offering{Id: key(), Fields: own.Fields}, to(study), &epochsv1.UpdateOfferingRequest{}); code(err) != codes.NotFound {
		t.Errorf("an offering that is not there: %v", err)
	}
	if _, err := s.change(read(own.Id), to(study), &epochsv1.UpdateOfferingRequest{}); code(err) != codes.FailedPrecondition || message(err) != "kind_fixed" {
		t.Errorf("another form after the epoch: %v", err)
	}
	if got, err := s.change(read(own.Id), func(f *epochsv1.OfferingFields) { f.Topic = "Schalen" }, &epochsv1.UpdateOfferingRequest{}); err != nil || got.Offering.ModuleKind != tasks {
		t.Errorf("the other fields still change: %v %v", got, err)
	}
}
