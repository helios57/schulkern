package modules_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The module catalog of slice 2A.2 against a clone of the fixtures (UJ-14.S1, S14, E1, E6, E21): a
// teacher creates and edits her own modules with a generated code, reads every module; the school
// admin edits every module; another teacher is refused.

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *modules.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	return &site{t: t, pool: pool, svc: modules.NewService(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// as is the context of a call by an account, with its roles.
func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

// only is the first account (by ID) that holds the role and no role of not.
func (s *site) only(role, not authz.Role) string {
	return s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 AND roles & $2 = 0 ORDER BY user_id LIMIT 1`, int32(role), int32(not))
}

func (s *site) subject(name string) string {
	return s.id(`SELECT subject_id::text FROM subjects WHERE name = $1`, name)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func key() string { return uuid.New().String() }

func code(err error) codes.Code { return status.Code(err) }

func message(err error) string { return status.Convert(err).Message() }

func TestModules(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	// The seed (seed v4): Lukas Meier wrote the wood workshops, Simon Hunziker the water module.
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	lukas := s.as(lukasID)
	simon := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`))
	karin := s.as(s.only(authz.RoleSchoolAdmin, 0))
	andrea := s.as(s.only(authz.RoleSecretary, authz.RoleSchoolAdmin))
	lukasName := s.id(`SELECT first_name || ' ' || last_name FROM users WHERE user_id = $1::uuid`, lukasID)
	seeded := len(must(s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{})).Modules)
	if seeded != 16 {
		t.Fatalf("%d modules, want the 16 of the seed", seeded)
	}
	technik, werken := s.subject("Technik"), s.subject("Werken")

	// The seed: 16 modules, five of them Lukas's.
	all, err := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{})
	if err != nil || len(all.Modules) != seeded {
		t.Fatalf("all: %d %v", len(all.GetModules()), err)
	}
	mine, err := s.svc.ListMyModules(lukas, &epochsv1.ListMyModulesRequest{})
	if err != nil || len(mine.Modules) != 5 {
		t.Fatalf("mine: %v %v", mine, err)
	}
	editable := 0
	for _, m := range all.Modules {
		if m.Editable {
			editable++
		}
	}
	if editable != 5 {
		t.Errorf("Lukas may edit %d modules, want his 5", editable)
	}
	// A second teacher of an offering has the module in her list (UJ-14.S12), without the right to edit it.
	simonID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Naturlehre: Wasser'`)
	holz := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	s.exec(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		SELECT $1::uuid, epoch_id, 'RELEASED', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z' FROM epochs ORDER BY epoch_id LIMIT 1`, holz)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id)
		SELECT offering_id, $2::uuid FROM module_offerings WHERE module_id = $1::uuid LIMIT 1`, holz, simonID)
	theirs := must(s.svc.ListMyModules(simon, &epochsv1.ListMyModulesRequest{})).Modules
	found := false
	for _, m := range theirs {
		if m.Id == holz {
			found = !m.Editable
		}
	}
	if !found {
		t.Errorf("the second teacher's list lacks the module or may edit it: %v", theirs)
	}
	s.exec(`DELETE FROM module_offerings WHERE module_id = $1::uuid`, holz)
	if got, _ := s.svc.ListMyModules(andrea, &epochsv1.ListMyModulesRequest{}); len(got.GetModules()) != 0 {
		t.Errorf("the secretary has own modules: %v", got)
	}

	// S1: the five required fields; the code is TEC-001.
	create := func(ctx context.Context, f *epochsv1.ModuleFields) (*epochsv1.Module, error) {
		out, err := s.svc.CreateModule(ctx, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: f})
		return out.GetModule(), err
	}
	velo := &epochsv1.ModuleFields{Title: " Werkstatt: Velo flicken ", SubjectId: technik, Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
		WorkloadTenths: 10, Description: "Platten flicken, Bremsen einstellen."}
	m, err := create(lukas, velo)
	if err != nil || m.Code != "TEC-001" || m.Title != "Werkstatt: Velo flicken" || m.SubjectName != "Technik" || !m.Editable ||
		m.OwnerName != lukasName || m.WorkloadTenths != 10 {
		t.Fatalf("velo: %v %v", m, err)
	}
	// The same key gives the same answer and no second module.
	k := key()
	first, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: k, Fields: velo})
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: k, Fields: velo})
	if err != nil || again.Module.Code != first.Module.Code || first.Module.Code != "TEC-002" {
		t.Fatalf("again: %v %v %v", first, again, err)
	}
	if _, err := s.svc.CreateModule(karin, &epochsv1.CreateModuleRequest{IdempotencyKey: k, Fields: velo}); code(err) != codes.InvalidArgument {
		t.Errorf("another person's key: %v", err)
	}

	// E21: without a subject, STUDY_TIME: MOD-001 and no workload; E6: STUDY_TIME takes no WS.
	lern, err := create(lukas, &epochsv1.ModuleFields{Title: "Lernatelier", Kind: epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME, Description: "Betreute Lernzeit."})
	if err != nil || lern.Code != "MOD-001" || lern.SubjectId != "" || lern.WorkloadTenths != 0 {
		t.Fatalf("lernatelier: %v %v", lern, err)
	}

	// E1 and the other refusals: nothing is saved.
	for _, c := range []struct {
		name string
		f    *epochsv1.ModuleFields
		want string
	}{
		{"no title", &epochsv1.ModuleFields{Title: " ", SubjectId: technik, Kind: 1, WorkloadTenths: 10, Description: "x"}, "title"},
		{"no description", &epochsv1.ModuleFields{Title: "x", SubjectId: technik, Kind: 1, WorkloadTenths: 10}, "description"},
		{"no kind", &epochsv1.ModuleFields{Title: "x", Kind: 0, WorkloadTenths: 10, Description: "x"}, "kind"},
		{"bad subject", &epochsv1.ModuleFields{Title: "x", SubjectId: "nope", Kind: 1, WorkloadTenths: 10, Description: "x"}, "subject"},
		{"unknown subject", &epochsv1.ModuleFields{Title: "x", SubjectId: key(), Kind: 1, WorkloadTenths: 10, Description: "x"}, "subject"},
		{"no workload", &epochsv1.ModuleFields{Title: "x", Kind: 1, Description: "x"}, "workload"},
		{"odd workload", &epochsv1.ModuleFields{Title: "x", Kind: 1, WorkloadTenths: 12, Description: "x"}, "workload"},
		{"study time with workload", &epochsv1.ModuleFields{Title: "x", Kind: 5, WorkloadTenths: 10, Description: "x"}, "workload"},
	} {
		if _, err := create(lukas, c.f); code(err) != codes.InvalidArgument || message(err) != c.want {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: "x", Fields: velo}); code(err) != codes.InvalidArgument {
		t.Errorf("bad key: %v", err)
	}
	if got, _ := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{}); len(got.Modules) != seeded+3 {
		t.Errorf("after the refusals: %d modules", len(got.Modules))
	}

	// Edit: the owner and the school admin; the code stays when the subject changes.
	update := func(ctx context.Context, id string, f *epochsv1.ModuleFields) (*epochsv1.Module, error) {
		out, err := s.svc.UpdateModule(ctx, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: f})
		return out.GetModule(), err
	}
	velo.SubjectId, velo.WorkloadTenths = werken, 15
	got, err := update(lukas, m.Id, velo)
	if err != nil || got.Code != "TEC-001" || got.SubjectName != "Werken" || got.WorkloadTenths != 15 {
		t.Fatalf("update: %v %v", got, err)
	}
	velo.Description = "Vom Schulleiter ergänzt."
	if got, err := update(karin, m.Id, velo); err != nil || got.Description != velo.Description || !got.Editable {
		t.Fatalf("admin update: %v %v", got, err)
	}
	// Another teacher is refused, and so are unknown and malformed modules and bad fields.
	if _, err := update(simon, m.Id, velo); code(err) != codes.PermissionDenied {
		t.Errorf("Simon: %v", err)
	}
	if _, err := update(lukas, key(), velo); code(err) != codes.NotFound {
		t.Errorf("unknown: %v", err)
	}
	if _, err := update(lukas, "x", velo); code(err) != codes.InvalidArgument {
		t.Errorf("malformed: %v", err)
	}
	if _, err := update(lukas, m.Id, &epochsv1.ModuleFields{Title: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("bad fields: %v", err)
	}
	velo.SubjectId = key()
	if _, err := update(lukas, m.Id, velo); code(err) != codes.InvalidArgument || message(err) != "subject" {
		t.Errorf("unknown subject: %v", err)
	}

	// GetModule: everyone who reads the catalog; Simon sees it without the edit right.
	if got, err := s.svc.GetModule(simon, &epochsv1.GetModuleRequest{ModuleId: m.Id}); err != nil || got.Module.Editable || got.Module.Code != "TEC-001" {
		t.Errorf("get: %v %v", got, err)
	}
	if _, err := s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: key()}); code(err) != codes.NotFound {
		t.Errorf("get unknown: %v", err)
	}
	if _, err := s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("get malformed: %v", err)
	}

	// Without a session nothing answers.
	if _, err := s.svc.ListMyModules(ctx, &epochsv1.ListMyModulesRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.ListAllModules(ctx, &epochsv1.ListAllModulesRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.GetModule(ctx, &epochsv1.GetModuleRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.CreateModule(ctx, &epochsv1.CreateModuleRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.UpdateModule(ctx, &epochsv1.UpdateModuleRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
}

// A database that fails is INTERNAL, without detail.
func TestModules_databaseDown(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	s.pool.Close()
	if _, err := s.svc.ListMyModules(lukas, &epochsv1.ListMyModulesRequest{}); code(err) != codes.Internal || message(err) != "internal" {
		t.Errorf("list: %v", err)
	}
	if _, err := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{}); code(err) != codes.Internal {
		t.Errorf("all: %v", err)
	}
	if _, err := s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: key()}); code(err) != codes.Internal {
		t.Errorf("get: %v", err)
	}
	f := &epochsv1.ModuleFields{Title: "x", Kind: 1, WorkloadTenths: 10, Description: "x"}
	if _, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: f}); code(err) != codes.Internal {
		t.Errorf("create: %v", err)
	}
	if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: key(), Fields: f}); code(err) != codes.Internal {
		t.Errorf("update: %v", err)
	}
}

// The texts of Mehr zum Modul (slice 2A.6, UJ-14.E10): optional, at most 15 learning goals of at most
// 200 characters; empty lines are dropped; a refusal changes nothing.
func TestModules_texts(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt II'`))
	id := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	fields := func(goals ...string) *epochsv1.ModuleFields {
		return &epochsv1.ModuleFields{Title: "Holzwerkstatt II", SubjectId: s.subject("Werken"), Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED,
			WorkloadTenths: 20, Description: "Ein Möbelstück aus Massivholz.", CompletionCriteria: " Anwesenheit, Werkstück ",
			LearningGoals: goals, AdditionalInfo: "Arbeitskleidung mitbringen"}
	}
	fifteen := make([]string, 15)
	for i := range fifteen {
		fifteen[i] = fmt.Sprintf("Ich kann Schritt %d.", i+1)
	}
	got, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: fields(append([]string{" ", ""}, fifteen...)...)})
	if err != nil || got.Module.CompletionCriteria != "Anwesenheit, Werkstück" || len(got.Module.LearningGoals) != 15 ||
		got.Module.LearningGoals[0] != "Ich kann Schritt 1." || got.Module.AdditionalInfo != "Arbeitskleidung mitbringen" {
		t.Fatalf("15 goals: %v %v", got, err)
	}
	long := strings.Repeat("a", modules.MaxGoal+1)
	for name, c := range map[string]struct {
		fields *epochsv1.ModuleFields
		msg    string
	}{
		"16 goals":      {fields(append(fifteen, "Ich kann noch mehr.")...), "learning_goals"},
		"a goal of 201": {fields("Ich kann messen.", long), "learning_goals"},
		"long criteria": {func() *epochsv1.ModuleFields {
			f := fields()
			f.CompletionCriteria = strings.Repeat("a", 2001)
			return f
		}(), "completion_criteria"},
		"long information": {func() *epochsv1.ModuleFields { f := fields(); f.AdditionalInfo = strings.Repeat("a", 2001); return f }(), "additional_info"},
	} {
		if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: c.fields}); code(err) != codes.InvalidArgument || message(err) != c.msg {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Nothing of the refused calls was saved; a new module takes the texts too.
	if m, err := s.svc.GetModule(lukas, &epochsv1.GetModuleRequest{ModuleId: id}); err != nil || len(m.Module.LearningGoals) != 15 {
		t.Errorf("after the refusals: %v %v", m, err)
	}
	created, err := s.svc.CreateModule(lukas, &epochsv1.CreateModuleRequest{IdempotencyKey: key(), Fields: fields("Ich kann sägen.")})
	if err != nil || len(created.Module.LearningGoals) != 1 || created.Module.CompletionCriteria != "Anwesenheit, Werkstück" {
		t.Errorf("a new module with texts: %v %v", created, err)
	}
}

// UJ-14.S2 UJ-14.S20: a change of a module's texts or rules writes the live event of each of its
// released offerings (the offering page of a student shows them), and none for a draft.
func TestModules_liveEvent(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt II'`))
	id := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	for _, status := range []string{"RELEASED", "DRAFT"} {
		if _, err := s.pool.Exec(context.Background(), `
			INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, CASE WHEN $3 = 'DRAFT' THEN NULL ELSE now() END, now(), now())`, id, epoch, status); err != nil {
			t.Fatal(err)
		}
	}
	events := func() string {
		return s.id(`SELECT count(*)::text FROM domain_events WHERE type = 'schulkern.epochs.v1.OfferingChanged'`)
	}
	before := events()
	if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: &epochsv1.ModuleFields{
		Title: "Holzwerkstatt II", SubjectId: s.subject("Werken"), Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 30, Description: "Neu."}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SetModuleRules(lukas, &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: id,
		Rules: []*epochsv1.ModuleRule{{Kind: epochsv1.RuleKind_RULE_KIND_AGREEMENT}}}); err != nil {
		t.Fatal(err)
	}
	if after := events(); s.id(`SELECT ($1::int + 2)::text`, before) != after {
		t.Fatalf("events %s -> %s, want two more (one released offering, two changes)", before, after)
	}
}

// The offering touch raises the row version of the released offerings only, and a failure of it rolls the
// whole edit back (UJ-14.S2, UJ-14.S20 are asserted in the journeys; here the row versions and the errors).
func TestModules_touchOfferings(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt II'`))
	id := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	offering := func(status string) string {
		return s.id(`
			INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, CASE WHEN $3 = 'DRAFT' THEN NULL ELSE '2026-10-06T10:00:00Z'::timestamptz END,
			        '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z') RETURNING offering_id::text`, id, epoch, status)
	}
	released, draft := offering("RELEASED"), offering("DRAFT")
	version := func(offeringID string) string {
		return s.id(`SELECT row_version::text FROM module_offerings WHERE offering_id = $1::uuid`, offeringID)
	}
	eventsOf := func(offeringID string) string {
		return s.id(`SELECT count(*)::text FROM domain_events WHERE type = 'schulkern.epochs.v1.OfferingChanged' AND entity_id = $1::uuid`, offeringID)
	}
	fields := &epochsv1.ModuleFields{Title: "Holzwerkstatt II", SubjectId: s.subject("Werken"),
		Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, WorkloadTenths: 30, Description: "Neu."}
	check := func(step string, wantReleased, wantEvents string) {
		t.Helper()
		if v, e := version(released), eventsOf(released); v != wantReleased || e != wantEvents {
			t.Errorf("%s: released offering at version %s with %s events, want %s and %s", step, v, e, wantReleased, wantEvents)
		}
		if v, e := version(draft), eventsOf(draft); v != "1" || e != "0" {
			t.Errorf("%s: draft offering at version %s with %s events, want 1 and 0", step, v, e)
		}
	}
	check("before", "1", "0")
	if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: fields}); err != nil {
		t.Fatal(err)
	}
	check("after the update", "2", "1")
	if _, err := s.svc.SetModuleRules(lukas, &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: id,
		Rules: []*epochsv1.ModuleRule{{Kind: epochsv1.RuleKind_RULE_KIND_AGREEMENT}}}); err != nil {
		t.Fatal(err)
	}
	check("after the rules", "3", "2")

	// A personal offering is told to its circle only, never to the school.
	student := s.id(`SELECT student_id::text FROM students ORDER BY student_id LIMIT 1`)
	personal := s.id(`
		INSERT INTO module_offerings (module_id, epoch_id, status, released_at, personal_for_student_id, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'RELEASED', '2026-10-06T10:00:00Z', $3::uuid, '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z')
		RETURNING offering_id::text`, id, epoch, student)
	fields.Description = "Neu."
	if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: fields}); err != nil {
		t.Fatal(err)
	}
	var scopes []string
	if err := s.pool.QueryRow(ctx, `SELECT scopes FROM domain_events WHERE type = 'schulkern.epochs.v1.OfferingChanged' AND entity_id = $1::uuid`, personal).Scan(&scopes); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(scopes, "school") || !slices.Contains(scopes, "office") || len(scopes) < 2 {
		t.Errorf("scopes of a personal offering after a module edit: %v", scopes)
	}

	// An offering that cannot be touched refuses the edit and leaves the module as it was.
	if _, err := s.pool.Exec(ctx, `
		CREATE FUNCTION refuse_touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no touch'; END $$;
		CREATE TRIGGER refuse_touch BEFORE UPDATE ON module_offerings FOR EACH ROW EXECUTE FUNCTION refuse_touch()`); err != nil {
		t.Fatal(err)
	}
	fields.Description = "Nochmals neu."
	if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: fields}); code(err) != codes.Internal {
		t.Errorf("update with an untouchable offering: %v", err)
	}
	if _, err := s.svc.SetModuleRules(lukas, &epochsv1.SetModuleRulesRequest{IdempotencyKey: key(), ModuleId: id}); code(err) != codes.Internal {
		t.Errorf("rules with an untouchable offering: %v", err)
	}
	if got := s.id(`SELECT description FROM modules WHERE module_id = $1::uuid`, id); got != "Neu." {
		t.Errorf("description after the refused update: %q", got)
	}

	// An event that cannot be written refuses the edit too.
	if _, err := s.pool.Exec(ctx, `
		DROP TRIGGER refuse_touch ON module_offerings;
		CREATE TRIGGER refuse_touch BEFORE INSERT ON domain_events FOR EACH ROW EXECUTE FUNCTION refuse_touch()`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.UpdateModule(lukas, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: id, Fields: fields}); code(err) != codes.Internal {
		t.Errorf("update with an event that cannot be written: %v", err)
	}
	check("after the refusals", "4", "3")
}

// UJ-14.S11: the participants links of Alle Module carry the weekday and the start time of a window offering, of an offering
// with an own time, and none for an offering without a fixed time.
func TestListAllModules_offeringLinksCarryWeekdayAndStart(t *testing.T) {
	s := newSite(t)
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt II'`))
	id := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt II'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	add := func(cols, vals string) string {
		return s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, `+cols+`, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, 'RELEASED', '2026-10-06T10:00:00Z', `+vals+`, '2026-10-06T10:00:00Z', '2026-10-06T10:00:00Z')
			RETURNING offering_id::text`, id, epoch)
	}
	window := add(`weekday, first_window, last_window, group_label`, `4, 4, 5, 'G1'`)
	own := add(`weekday, starts_at, ends_at, group_label`, `2, '10:15', '11:00', 'G2'`)
	none := add(`group_label`, `'G3'`)
	wantWindow := s.id(`SELECT to_char(w.starts_at, 'HH24:MI') FROM module_offerings o JOIN time_windows w
		ON w.grid_id = o.grid_id AND w.weekday = o.weekday AND w.position = o.first_window WHERE o.offering_id = $1::uuid`, window)
	got, err := s.svc.ListAllModules(lukas, &epochsv1.ListAllModulesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]*epochsv1.OfferingLink{}
	for _, l := range got.Offerings {
		links[l.OfferingId] = l
	}
	if l := links[window]; l == nil || l.Weekday != 4 || l.StartsAt != wantWindow || wantWindow == "" {
		t.Errorf("a window offering: %v, want Thursday at %q", l, wantWindow)
	}
	if l := links[own]; l == nil || l.Weekday != 2 || l.StartsAt != "10:15" {
		t.Errorf("an own time: %v", l)
	}
	if l := links[none]; l == nil || l.Weekday != 0 || l.StartsAt != "" {
		t.Errorf("no fixed time: %v", l)
	}
}

// UJ-14.S42, S43 (#488): *Meine Module* has what she wrote, whenever it was offered, and what she teaches in the school year of today; not
// a colleague's module she taught in another year, nor one whose offering was cancelled.
func TestListMyModules_whatSheTeachesThisYear(t *testing.T) {
	s := newSite(t)
	simonID := s.id(`SELECT user_id::text FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker'`)
	simon := s.as(simonID)
	mine := func() []string {
		t.Helper()
		return titles(must(s.svc.ListMyModules(simon, &epochsv1.ListMyModulesRequest{})).Modules)
	}
	before := mine()
	if slices.Contains(before, "Theater") {
		t.Fatalf("the seed: Simon teaches no Theater: %v", before)
	}
	year := s.id(`INSERT INTO academic_years (name, period) VALUES ('2025/26', '[2025-08-18,2026-07-04)') RETURNING academic_year_id::text`)
	old := s.id(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed)
		VALUES ($1::uuid, 1, '[2025-08-18,2025-10-11)', '[2025-08-01T10:00:00Z,2025-08-10T10:00:00Z)', '[2025-10-06,2025-10-11)', 1) RETURNING epoch_id::text`, year)
	offering := s.id(`INSERT INTO module_offerings (module_id, epoch_id, status, released_at, created_at, updated_at)
		SELECT module_id, $1::uuid, 'RELEASED', '2025-08-01T10:00:00Z', '2025-08-01T10:00:00Z', '2025-08-01T10:00:00Z' FROM modules WHERE title = 'Theater'
		RETURNING offering_id::text`, old)
	s.exec(`INSERT INTO module_offering_teachers (offering_id, user_id) VALUES ($1::uuid, $2::uuid)`, offering, simonID)
	if got := mine(); !slices.Equal(got, before) {
		t.Errorf("a module of last year is listed: %v", got)
	}
	s.exec(`UPDATE module_offerings SET epoch_id = (SELECT epoch_id FROM epochs WHERE number = 1 AND epoch_id <> $2::uuid) WHERE offering_id = $1::uuid`, offering, old)
	if got := mine(); !slices.Contains(got, "Theater") {
		t.Errorf("a module of an epoch of this year that is over is missing: %v", got)
	}
	s.exec(`UPDATE module_offerings SET status = 'CANCELLED' WHERE offering_id = $1::uuid`, offering)
	if got := mine(); slices.Contains(got, "Theater") {
		t.Errorf("a cancelled offering is listed: %v", got)
	}
	// What she wrote stays, whatever became of its offerings.
	s.exec(`UPDATE modules SET owner_user_id = $1::uuid WHERE title = 'Theater'`, simonID)
	if got := mine(); !slices.Contains(got, "Theater") {
		t.Errorf("her own module is missing: %v", got)
	}
}
