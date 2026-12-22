package kinds_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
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
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t     *testing.T
	pool  *pgxpool.Pool
	clock *clocktest.FakeClock
	svc   *plans.Service
	off   *offerings.Service
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2026, 10, 6, 10, 0, 0, 0, clock.Zurich))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, off := plans.NewService(pool, clk, log), offerings.NewService(pool, clk, log)
	off.Places = svc
	return &site{t: t, pool: pool, clock: clk, svc: svc, off: off}
}

func (s *site) id(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (s *site) as(userID string) context.Context {
	s.t.Helper()
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, userID).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s", Roles: authz.Role(roles)})
}

func key() string { return uuid.New().String() }

// offer creates and releases an offering of a module of the catalog as the school admin.
func (s *site) offer(module string, weekday, first, last, max int, release bool) string {
	s.t.Helper()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), TeacherId: teacher,
		ModuleId: s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		Fields:   &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: weekday == 0, Weekday: int32(weekday), FirstWindow: int32(first), LastWindow: int32(last), MaxParticipants: int32(max)}})
	if err != nil {
		s.t.Fatalf("offering %s: %v", module, err)
	}
	if release {
		if _, err := s.off.ReleaseOffering(admin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, OverrideReason: "test"}); err != nil {
			s.t.Fatalf("release %s: %v", module, err)
		}
	}
	return made.Offering.Id
}

// UJ-17.S70, UJ-17.E45, UJ-14.S27, UJ-15.S39, REQ-CUST-ACAD-039, ADR-27: the kinds (*Arten*) of a time grid. The
// school admin keeps them (a label unique in the grid, the kind fixed once saved, a colour 1-12 or none); the
// label of an offering's Art replaces its kind's built-in label and its colour the subject's; one that an offering
// names is not removable; a change is audited, live and tells nobody.
func TestKinds_aGridKeepsItsArten(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	guided, tasks, study := epochsv1.ModuleKind_MODULE_KIND_GUIDED, epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS, epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME
	save := func(grid string, types ...*epochsv1.OfferingType) (*epochsv1.SaveOfferingTypesResponse, error) {
		return svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: grid, Types: types})
	}
	labels := func(list []*epochsv1.OfferingType) []string {
		var out []string
		for _, t := range list {
			out = append(out, t.Label)
		}
		return out
	}
	audits := func() string {
		return s.id(`SELECT count(*)::text FROM admin_audit_log WHERE field = 'offering_type'`)
	}

	// A grid starts without a row: no label of a school is built in.
	if got, err := svc.ListOfferingTypes(admin, &epochsv1.ListOfferingTypesRequest{GridId: def}); err != nil || len(got.Types) != 0 {
		t.Fatalf("a new grid: %v %v", got, err)
	}
	// UJ-17.S70: Input (blue), Werkstatt (green), both of the kind Treffpunkt, and Input mit Auftrag (orange).
	saved, err := save(def,
		&epochsv1.OfferingType{Label: "Input", Kind: guided, Colour: 3},
		&epochsv1.OfferingType{Label: "Werkstatt", Kind: guided, Colour: 5},
		&epochsv1.OfferingType{Label: " Input mit Auftrag ", Kind: tasks, Colour: 7})
	if err != nil || !slices.Equal(labels(saved.Types), []string{"Input", "Werkstatt", "Input mit Auftrag"}) || saved.Types[2].Colour != 7 || saved.Types[2].Kind != tasks {
		t.Fatalf("saved: %v %v", saved, err)
	}
	if audits() != "3" {
		t.Errorf("one audit row per added Art: %s", audits())
	}
	input, werkstatt := saved.Types[0], saved.Types[1]
	// The same label may stand in another grid.
	if got, err := save(other, &epochsv1.OfferingType{Label: "Input", Kind: guided}); err != nil || got.Types[0].Colour != 0 {
		t.Fatalf("the same label in another grid: %v %v", got, err)
	}
	// The retry of a key answers the same and writes nothing more.
	retry := &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: other, Types: []*epochsv1.OfferingType{{Label: "Blockzeit", Kind: study, Colour: 5}}}
	one, err1 := svc.SaveOfferingTypes(admin, retry)
	two, err2 := svc.SaveOfferingTypes(admin, retry)
	if err1 != nil || err2 != nil || len(one.Types) != 2 || len(two.Types) != 2 {
		t.Fatalf("a retry: %v %v", err1, err2)
	}

	// UJ-17.E45: refusals, nothing is saved.
	for name, c := range map[string]struct {
		grid  string
		types []*epochsv1.OfferingType
		want  string
	}{
		"a taken label":     {def, []*epochsv1.OfferingType{{Label: "input", Kind: guided}}, "label_taken:input"},
		"twice in one save": {def, []*epochsv1.OfferingType{{Label: "Neu", Kind: guided}, {Label: "NEU", Kind: tasks}}, "label_taken:NEU"},
		"a taken rename":    {def, []*epochsv1.OfferingType{{Id: input.Id, Label: "Werkstatt", Kind: guided}}, "label_taken:Werkstatt"},
		"a label too long":  {def, []*epochsv1.OfferingType{{Label: strings.Repeat("x", 31), Kind: guided}}, "label"},
		"a colour of 13":    {def, []*epochsv1.OfferingType{{Label: "Neu", Kind: guided, Colour: 13}}, "colour"},
		"no kind":           {def, []*epochsv1.OfferingType{{Label: "Neu"}}, "kind"},
		"another kind":      {def, []*epochsv1.OfferingType{{Id: input.Id, Label: "Input", Kind: tasks}}, "kind"},
		"another grid's id": {other, []*epochsv1.OfferingType{{Id: input.Id, Label: "Zwei", Kind: guided}}, "type"},
		"an unknown grid":   {"00000000-0000-4000-8000-000000000009", []*epochsv1.OfferingType{{Label: "Neu", Kind: guided}}, "grid"},
		"a bad grid":        {"x", nil, "grid"},
	} {
		if _, err := save(c.grid, c.types...); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != c.want {
			t.Errorf("%s: %v (want %s)", name, err, c.want)
		}
	}
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: "x", GridId: def}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad key: %v", err)
	}
	if got, _ := svc.ListOfferingTypes(admin, &epochsv1.ListOfferingTypesRequest{GridId: def}); len(got.Types) != 3 {
		t.Errorf("a refusal saved something: %v", got)
	}

	// A rename and a swap of two labels in one save; the colour can be taken away.
	swapped, err := save(def, &epochsv1.OfferingType{Id: input.Id, Label: "Werkstatt", Kind: guided, Colour: 3}, &epochsv1.OfferingType{Id: werkstatt.Id, Label: "Input", Kind: guided})
	if err != nil || swapped.Types[0].Label != "Werkstatt" || swapped.Types[1].Label != "Input" || swapped.Types[1].Colour != 0 {
		t.Fatalf("a swap: %v %v", swapped, err)
	}

	// An offering names Werkstatt (now the first Art): UJ-14.S27.
	admin2 := admin
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	made, err := s.off.CreateOffering(admin2, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 3, FirstWindow: 1, LastWindow: 1, TypeId: input.Id}})
	if err != nil || made.Offering.TypeLabel != "Werkstatt" || made.Offering.TypeColour != 3 || made.Offering.Fields.TypeId != input.Id || made.Offering.TypeId != input.Id {
		t.Fatalf("an offering of an Art: %v %v", made, err)
	}
	for name, typ := range map[string]string{"an Art of another grid": s.id(`SELECT type_id::text FROM offering_types WHERE grid_id = $1::uuid LIMIT 1`, other), "an Art of another kind": swapped.Types[2].Id, "not an id": "x"} {
		if _, err := s.off.CreateOffering(admin2, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
			Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 3, FirstWindow: 1, LastWindow: 1, TypeId: typ}}); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "type" {
			t.Errorf("%s: %v", name, err)
		}
	}
	notices := s.id(`SELECT count(*)::text FROM notifications`)
	// A used Art is not removable: INVALID_ARGUMENT type_in_use:<label>:<n>; the list shows the count to the school admin only.
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: input.Id}); status.Code(err) != codes.InvalidArgument ||
		status.Convert(err).Message() != "type_in_use:Werkstatt:1" {
		t.Errorf("a used Art: %v", err)
	}
	if got, _ := svc.ListOfferingTypes(admin, &epochsv1.ListOfferingTypesRequest{GridId: def}); got.Types[0].Uses != 1 {
		t.Errorf("uses: %v", got)
	}
	if got, err := svc.ListOfferingTypes(nora, &epochsv1.ListOfferingTypesRequest{}); err != nil || len(got.Types) != 5 || got.Types[0].Uses != 0 {
		t.Errorf("everyone reads, without the counts: %v %v", got, err)
	}
	if _, err := s.off.UpdateOffering(admin2, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id,
		Fields: &epochsv1.OfferingFields{EpochId: epoch, Weekday: 3, FirstWindow: 1, LastWindow: 1}}); err != nil {
		t.Fatal(err)
	}
	// Without a chosen Art it shows the first of its kind (UJ-15.S39), and the used one is free again.
	if got, err := s.off.GetOffering(admin2, &epochsv1.GetOfferingRequest{OfferingId: made.Offering.Id}); err != nil || got.Offering.Fields.TypeId != "" ||
		got.Offering.TypeLabel != "Werkstatt" || got.Offering.TypeColour != 3 {
		t.Errorf("the first Art of its kind: %v %v", got, err)
	}
	// The one that no offering names goes at once; a kind without an own Art shows its built-in label again.
	gone, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: swapped.Types[2].Id})
	if err != nil || len(gone.Types) != 2 {
		t.Fatalf("an unused Art: %v %v", gone, err)
	}
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: swapped.Types[2].Id}); status.Code(err) != codes.NotFound {
		t.Errorf("removed twice: %v", err)
	}
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad id: %v", err)
	}
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: "x", Id: input.Id}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad key: %v", err)
	}

	// Nobody was told; a live event per change, scope school.
	if got := s.id(`SELECT count(*)::text FROM notifications`); got != notices {
		t.Errorf("notices: %s -> %s", notices, got)
	}
	if got := s.id(`SELECT count(*)::text FROM domain_events WHERE type = $1 AND scopes = ARRAY['school']`, kinds.EventType); got != "5" {
		t.Errorf("live events: %s", got)
	}
	if audits() != "8" {
		t.Errorf("audit rows (3 added, 1 added elsewhere, 1 more, 2 renamed, 1 removed): %s", audits())
	}
	_ = ctx
}

// UJ-15.S39, REQ-CUST-ACAD-039: the Art of an offering, in the planner's grid, the search and the info, wins over the
// kind's built-in label and its colour over the subject's; an offering of a grid without an Art shows nothing of it;
// the search lists the Arten of the student's grid; a self module shows the first Art of the kind SELF.
func TestKinds_studentsSeeThem(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	holz := s.offer("Holzwerkstatt III", 2, 4, 4, 0, true)
	math := s.offer("Mathematik: Prozentrechnen", 3, 1, 1, 0, true)
	find := func(list []*epochsv1.Offering, id string) *epochsv1.Offering {
		for _, o := range list {
			if o.Id == id {
				return o
			}
		}
		t.Fatalf("offering %s not listed", id)
		return nil
	}
	grid, err := s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	if err != nil || find(grid.Offerings, holz).TypeLabel != "" || find(grid.Offerings, holz).TypeColour != 0 {
		t.Fatalf("without an Art: %v %v", grid, err)
	}
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def, Types: []*epochsv1.OfferingType{
		{Label: "Input", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, Colour: 3},
		{Label: "Input mit Auftrag", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS},
		{Label: "Eigenes", Kind: epochsv1.ModuleKind_MODULE_KIND_SELF, Colour: 9},
	}}); err != nil {
		t.Fatal(err)
	}
	grid, err = s.svc.GetWeekGrid(nora, &epochsv1.GetWeekGridRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if o := find(grid.Offerings, holz); o.TypeLabel != "Input" || o.TypeColour != 3 || o.TypeId == "" || o.Fields.TypeId != "" {
		t.Errorf("the first Art of the kind: %v", o)
	}
	if o := find(grid.Offerings, math); o.TypeLabel != "Input mit Auftrag" || o.TypeColour != 0 || o.SubjectName == "" {
		t.Errorf("an Art without a colour leaves the subject's: %v", o)
	}
	info, err := s.svc.GetOfferingInfo(nora, &epochsv1.GetOfferingInfoRequest{OfferingId: holz})
	if err != nil || info.Offering.TypeLabel != "Input" {
		t.Errorf("the info: %v %v", info, err)
	}
	found, err := s.svc.SearchOfferings(nora, &epochsv1.SearchOfferingsRequest{Query: "Holzwerkstatt"})
	if err != nil || len(found.Hits) == 0 || found.Hits[0].Offering.TypeLabel != "Input" || len(found.Types) != 3 || found.Types[0].Label != "Input" || found.Types[0].Uses != 0 {
		t.Errorf("the search lists the Arten of her grid: %v %v", found, err)
	}
	// The teacher's week and the offerings of the teacher.
	lukas := s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt III'`))
	week, err := plans.NewTeacherService(s.svc).GetTeacherWeek(lukas, &epochsv1.GetTeacherWeekRequest{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)})
	if err != nil || find(week.Offerings, holz).TypeLabel != "Input" {
		t.Errorf("the teacher's week: %v %v", week, err)
	}
	mine, err := s.off.ListMyOfferings(lukas, &epochsv1.ListMyOfferingsRequest{})
	if err != nil || find(mine.Offerings, holz).TypeLabel != "Input" || find(mine.Offerings, holz).TypeColour != 3 {
		t.Errorf("my offerings: %v %v", mine, err)
	}
	// A self module shows the first Art of the kind SELF.
	plan, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	_ = plan
	var selfID string
	if err := s.pool.QueryRow(context.Background(), `
		INSERT INTO self_modules (student_id, epoch_id, title, goals, commitments, workload_ws, state, submitted_at, created_at, updated_at)
		SELECT s.student_id, (SELECT epoch_id FROM epochs WHERE number = 2), 'Mein Modul', 'Ziele', 'Zusagen', 1.0, 'PROPOSED', $1, $1, $1
		FROM students s WHERE s.user_id IS NOT NULL ORDER BY s.user_id LIMIT 1 RETURNING self_module_id::text`, s.clock.Now()).Scan(&selfID); err != nil {
		t.Fatal(err)
	}
	after, err := s.svc.GetPlan(nora, &epochsv1.GetPlanRequest{})
	if err != nil || len(after.Plan.SelfModules) != 1 || after.Plan.SelfModules[0].TypeLabel != "Eigenes" || after.Plan.SelfModules[0].TypeColour != 9 {
		t.Errorf("a self module: %v %v", after, err)
	}
}

// REQ-CUST-ACAD-039: the edges of the calls: no session, bad IDs, a key of someone else or of another call, a list that is
// too long, and the reads that skip what is no offering.
func TestKinds_theEdges(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	nora := s.as(s.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL ORDER BY user_id LIMIT 1`))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED

	if _, err := svc.ListOfferingTypes(ctx, &epochsv1.ListOfferingTypesRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("list without a session: %v", err)
	}
	if _, err := svc.SaveOfferingTypes(ctx, &epochsv1.SaveOfferingTypesRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("save without a session: %v", err)
	}
	if _, err := svc.DeleteOfferingType(ctx, &epochsv1.DeleteOfferingTypeRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("delete without a session: %v", err)
	}
	if _, err := svc.ListOfferingTypes(nora, &epochsv1.ListOfferingTypesRequest{GridId: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad grid: %v", err)
	}
	var many []*epochsv1.OfferingType
	for range kinds.MaxTypes + 1 {
		many = append(many, &epochsv1.OfferingType{Label: key()[:20], Kind: guided})
	}
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def, Types: many}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("too many: %v", err)
	}
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def,
		Types: []*epochsv1.OfferingType{{Id: "x", Label: "Neu", Kind: guided}}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad type id: %v", err)
	}
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def,
		Types: []*epochsv1.OfferingType{{Id: "00000000-0000-4000-8000-000000000009", Label: "Neu", Kind: guided}}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("an unknown type id: %v", err)
	}
	// A key belongs to its person and its call.
	k := key()
	made, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: k, GridId: def, Types: []*epochsv1.OfferingType{{Label: "Input", Kind: guided}}})
	if err != nil || len(made.Types) != 1 {
		t.Fatal(made, err)
	}
	if _, err := svc.SaveOfferingTypes(nora, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: k, GridId: def}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("someone else's key: %v", err)
	}
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: k, Id: made.Types[0].Id}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("another call's key: %v", err)
	}
	// A save that changes nothing writes no audit row and no event.
	before := s.id(`SELECT count(*)::text FROM domain_events WHERE type = $1`, kinds.EventType)
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def, Types: made.Types}); err != nil {
		t.Fatal(err)
	}
	if got := s.id(`SELECT count(*)::text FROM domain_events WHERE type = $1`, kinds.EventType); got != before {
		t.Errorf("an unchanged save wrote an event: %s -> %s", before, got)
	}
	// Fill skips what is no offering (a self module, nothing); Check takes none, rejects what is no ID.
	self := &epochsv1.Offering{Id: "self:" + key()}
	if err := kinds.Fill(ctx, s.pool, nil, self); err != nil || self.TypeLabel != "" {
		t.Errorf("fill: %v %v", self, err)
	}
	if err := kinds.Fill(ctx, s.pool); err != nil {
		t.Error(err)
	}
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	if err := kinds.Check(ctx, s.pool, "", def, module, "GUIDED"); err != nil {
		t.Errorf("no Art: %v", err)
	}
	for _, bad := range []string{"x", "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz", "00000000_0000-4000-8000-000000000009"} {
		if err := kinds.Check(ctx, s.pool, bad, def, module, "GUIDED"); status.Code(err) != codes.InvalidArgument {
			t.Errorf("Check(%q): %v", bad, err)
		}
	}
	if err := kinds.Check(ctx, s.pool, made.Types[0].Id, def, module, "GUIDED"); err != nil {
		t.Errorf("an Art of its grid and kind: %v", err)
	}
	// A database that fails is an internal error for the caller, never its message.
	s.pool.Close()
	if _, err := svc.ListOfferingTypes(admin, &epochsv1.ListOfferingTypesRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("list: %v", err)
	}
	if _, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def}); status.Code(err) != codes.Internal {
		t.Errorf("save: %v", err)
	}
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: made.Types[0].Id}); status.Code(err) != codes.Internal {
		t.Errorf("delete: %v", err)
	}
	if _, err := kinds.List(ctx, s.pool, "", false); err == nil {
		t.Error("List on a closed pool")
	}
	if err := kinds.Fill(ctx, s.pool, &epochsv1.Offering{Id: def}); err == nil {
		t.Error("Fill on a closed pool")
	}
	if err := kinds.Check(ctx, s.pool, made.Types[0].Id, def, module, "GUIDED"); err == nil {
		t.Error("Check on a closed pool")
	}
}

// REQ-CUST-ACAD-039: an Art belongs to a kind. A module whose kind changes leaves its offerings without a chosen Art, so
// the Art they named is unused and can be removed; a stale choice of another kind is never reported as chosen.
func TestKinds_aChangedKindClearsTheChoice(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mods := modules.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	saved, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def,
		Types: []*epochsv1.OfferingType{{Label: "Werkstatt", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED, Colour: 5}, {Label: "Input", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED}}})
	if err != nil {
		t.Fatal(err)
	}
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: epoch, Weekday: 3, FirstWindow: 1, LastWindow: 1, TypeId: saved.Types[1].Id}})
	if err != nil || made.Offering.Fields.TypeId == "" {
		t.Fatal(made, err)
	}
	got, err := mods.GetModule(admin, &epochsv1.GetModuleRequest{ModuleId: module})
	if err != nil {
		t.Fatal(err)
	}
	f := &epochsv1.ModuleFields{Title: got.Module.Title, SubjectId: got.Module.SubjectId, Kind: epochsv1.ModuleKind_MODULE_KIND_TASKS,
		WorkloadTenths: got.Module.WorkloadTenths, Description: got.Module.Description}
	if _, err := mods.UpdateModule(admin, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: module, Fields: f}); err != nil {
		t.Fatal(err)
	}
	if n := s.id(`SELECT count(*)::text FROM module_offerings WHERE module_id = $1::uuid AND type_id IS NOT NULL`, module); n != "0" {
		t.Errorf("offerings still naming an Art: %s", n)
	}
	list, _ := svc.ListOfferingTypes(admin, &epochsv1.ListOfferingTypesRequest{GridId: def})
	if list.Types[1].Uses != 0 {
		t.Errorf("uses: %v", list.Types)
	}
	if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: saved.Types[1].Id}); err != nil {
		t.Errorf("the old Art is deletable: %v", err)
	}
	// A stale choice (written around the service) is not reported as chosen.
	if _, err := s.pool.Exec(ctx, `ALTER TABLE module_offerings DROP CONSTRAINT module_offerings_type_fkey`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE module_offerings SET type_id = $2::uuid WHERE offering_id = $1::uuid`, made.Offering.Id, saved.Types[0].Id); err != nil {
		t.Fatal(err)
	}
	o := &epochsv1.Offering{Id: made.Offering.Id, Fields: &epochsv1.OfferingFields{}}
	if err := kinds.Fill(ctx, s.pool, o); err != nil || o.Fields.TypeId != "" || o.TypeLabel != "" {
		t.Errorf("a stale Art: %v %v", o, err)
	}
}

// An Art removed while an offering is written with it: one of the two wins, none ends as INTERNAL, and no offering
// is left naming a removed Art.
func TestKinds_removalAndWriteRace(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	teacher := s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module)
	epoch := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	for i := range 12 {
		saved, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def,
			Types: []*epochsv1.OfferingType{{Label: fmt.Sprintf("Art %d", i), Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED}}})
		if err != nil {
			t.Fatal(err)
		}
		id := saved.Types[len(saved.Types)-1].Id
		var wg sync.WaitGroup
		var createErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, createErr = s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module, TeacherId: teacher,
				Fields: &epochsv1.OfferingFields{EpochId: epoch, NoFixedTime: true, TypeId: id}})
		}()
		go func() {
			defer wg.Done()
			_, deleteErr = svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: id})
		}()
		wg.Wait()
		for _, err := range []error{createErr, deleteErr} {
			if err != nil && status.Code(err) != codes.InvalidArgument {
				t.Fatalf("round %d: %v", i, err)
			}
		}
		if createErr == nil && deleteErr == nil {
			t.Fatalf("round %d: both won", i)
		}
		if n := s.id(`SELECT count(*)::text FROM module_offerings WHERE type_id = $1::uuid`, id); (n != "0") != (deleteErr != nil) {
			t.Fatalf("round %d: %s offerings name the Art, delete error %v", i, n, deleteErr)
		}
	}
}

// DATA-MODEL §4: a change of grid clears the Art of the old grid instead of refusing the save.
func TestKinds_aChangedGridClearsTheChoice(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	saved, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def,
		Types: []*epochsv1.OfferingType{{Label: "Input", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED}}})
	if err != nil {
		t.Fatal(err)
	}
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	fields := &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: true, TypeId: saved.Types[0].Id}
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module), Fields: fields})
	if err != nil || made.Offering.Fields.TypeId == "" {
		t.Fatal(made, err)
	}
	fields.GridId = other
	moved, err := s.off.UpdateOffering(admin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id, Fields: fields})
	if err != nil || moved.Offering.Fields.GridId != other || moved.Offering.Fields.TypeId != "" {
		t.Fatalf("the grid changed: %v %v", moved, err)
	}
}

// A stored Art may have no label: it stands for the built-in label of its kind in each reader's language, so it is never
// stored as text. Such an Art projects as an empty label, takes no part in the uniqueness of labels and exists once per
// grid and kind.
func TestKinds_anArtWithoutALabel(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	guided, tasks := epochsv1.ModuleKind_MODULE_KIND_GUIDED, epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS
	save := func(types ...*epochsv1.OfferingType) (*epochsv1.SaveOfferingTypesResponse, error) {
		return svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def, Types: types})
	}
	// Two label-less Arten of different kinds and a named one: no label_taken among the empty labels.
	saved, err := save(&epochsv1.OfferingType{Kind: guided}, &epochsv1.OfferingType{Kind: tasks, Colour: 3}, &epochsv1.OfferingType{Label: "Werkstatt", Kind: guided, Colour: 5})
	if err != nil || len(saved.Types) != 3 || saved.Types[0].Label != "" || saved.Types[1].Label != "" || saved.Types[2].Label != "Werkstatt" {
		t.Fatalf("saved: %v %v", saved, err)
	}
	if n := s.id(`SELECT count(*)::text FROM offering_types WHERE label IS NULL`); n != "2" {
		t.Errorf("stored without a label: %s", n)
	}
	// A second one of the same kind is label_taken.
	if _, err := save(&epochsv1.OfferingType{Kind: guided}); status.Convert(err).Message() != "label_taken:" {
		t.Errorf("a second label-less Art of one kind: %v", err)
	}
	// It projects as an empty label with its id (the built-in label is the reader's).
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	o := &epochsv1.Offering{Id: made.Offering.Id, Fields: &epochsv1.OfferingFields{}}
	if err := kinds.Fill(ctx, s.pool, o); err != nil || o.TypeId != saved.Types[0].Id || o.TypeLabel != "" || o.TypeColour != 0 {
		t.Errorf("projection: %v %v", o, err)
	}
	// Renaming it gives it a stored label; it then takes part in the uniqueness.
	named, err := save(&epochsv1.OfferingType{Id: saved.Types[0].Id, Label: "Input", Kind: guided})
	if err != nil || named.Types[0].Label != "Input" {
		t.Fatalf("renamed: %v %v", named, err)
	}
	if _, err := save(&epochsv1.OfferingType{Label: "input", Kind: tasks}); status.Convert(err).Message() != "label_taken:input" {
		t.Errorf("a taken label: %v", err)
	}
}

// A new Art goes after the last position, also after removals left gaps: it never becomes the first Art of a kind that
// offerings without a choice show.
func TestKinds_newArtenGoLast(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	guided, tasks := epochsv1.ModuleKind_MODULE_KIND_GUIDED, epochsv1.ModuleKind_MODULE_KIND_GUIDED_TASKS
	save := func(types ...*epochsv1.OfferingType) *epochsv1.SaveOfferingTypesResponse {
		got, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def, Types: types})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := save(&epochsv1.OfferingType{Label: "Eins", Kind: tasks}, &epochsv1.OfferingType{Label: "Zwei", Kind: guided}, &epochsv1.OfferingType{Label: "Drei", Kind: guided})
	for _, id := range []string{first.Types[0].Id, first.Types[1].Id} {
		if _, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: id}); err != nil {
			t.Fatal(err)
		}
	}
	// Positions 0 and 1 are free now; "Drei" (position 2) is the first Art of its kind.
	save(&epochsv1.OfferingType{Label: "Vier", Kind: guided}, &epochsv1.OfferingType{Label: "Fuenf", Kind: tasks})
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	made, err := s.off.CreateOffering(admin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(), ModuleId: module,
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE module_id = $1::uuid`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: s.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`), NoFixedTime: true}})
	if err != nil {
		t.Fatal(err)
	}
	o := &epochsv1.Offering{Id: made.Offering.Id, Fields: &epochsv1.OfferingFields{}}
	if err := kinds.Fill(ctx, s.pool, o); err != nil || o.TypeLabel != "Drei" {
		t.Errorf("the first Art of its kind: %v %v", o, err)
	}
}

// UJ-14.S34, REQ-CUST-ACAD-039: a module names its Art by the label, so it follows a renamed Art, unless another grid keeps the
// old label; a label taken away leaves the module with the built-in one of the kind.
func TestKinds_theModulesFollowARenamedArt(t *testing.T) {
	s := newSite(t)
	admin := s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED
	save := func(grid, id, label string) string {
		t.Helper()
		out, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: grid,
			Types: []*epochsv1.OfferingType{{Id: id, Label: label, Kind: guided}}})
		if err != nil {
			t.Fatal(err)
		}
		return out.Types[0].Id
	}
	a, b := save(def, "", "Werkstatt"), save(other, "", "Werkstatt")
	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET type_label = 'Werkstatt' WHERE title = 'Holzwerkstatt I'`); err != nil {
		t.Fatal(err)
	}
	art := func() string {
		return s.id(`SELECT coalesce(type_label, '-') FROM modules WHERE title = 'Holzwerkstatt I'`)
	}
	if save(def, a, "Atelier"); art() != "Werkstatt" {
		t.Errorf("another grid keeps the label: %s", art())
	}
	if save(other, b, "Atelier 2"); art() != "Atelier 2" {
		t.Errorf("the last one renamed: %s", art())
	}
	builtin := func() string {
		return s.id(`SELECT type_builtin::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	}
	if save(other, b, ""); art() != "-" || builtin() != "true" {
		t.Errorf("the built-in label: %s %s", art(), builtin())
	}
	if save(other, b, "Werkraum"); art() != "Werkraum" || builtin() != "false" {
		t.Errorf("a label for the built-in one: %s %s", art(), builtin())
	}
}

// takeover is a site with an offering of Holzwerkstatt III in epoch 2 that takes its Art over from the module.
func takeover(t *testing.T) (s *site, admin context.Context, svc *kinds.Service, def, module, offering string) {
	s = newSite(t)
	admin = s.as(s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)))
	svc = kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	def = s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	module = s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt III'`)
	return s, admin, svc, def, module, s.offer("Holzwerkstatt III", 3, 1, 1, 0, false)
}

// UJ-17.E45, REQ-CUST-ACAD-039: an offering that takes an Art over from its module uses it: the list counts it and the Art stays.
// A cancelled one and one that names another Art count nothing.
func TestKinds_aTakenOverArtIsInUse(t *testing.T) {
	s, admin, svc, def, module, offering := takeover(t)
	ctx := context.Background()
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED
	saved, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def,
		Types: []*epochsv1.OfferingType{{Label: "Input", Kind: guided}, {Label: "Werkstatt", Kind: guided}, {Kind: guided}}})
	if err != nil {
		t.Fatal(err)
	}
	set := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	uses := func() string {
		t.Helper()
		list, err := svc.ListOfferingTypes(admin, &epochsv1.ListOfferingTypesRequest{GridId: def})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(list.Types[0].Uses, list.Types[1].Uses, list.Types[2].Uses)
	}
	if got := uses(); got != "0 0 0" {
		t.Errorf("no Art at the module: %s", got)
	}
	set(`UPDATE modules SET type_label = 'werkstatt' WHERE module_id = $1::uuid`, module)
	if got := uses(); got != "0 1 0" {
		t.Errorf("taken over by the label: %s", got)
	}
	remove := func(i int) error {
		_, err := svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: saved.Types[i].Id})
		return err
	}
	if err := remove(1); status.Convert(err).Message() != "type_in_use:Werkstatt:1" {
		t.Errorf("removing a taken-over Art: %v", err)
	}
	set(`UPDATE modules SET type_label = NULL, type_builtin = true WHERE module_id = $1::uuid`, module)
	if got := uses(); got != "0 0 1" {
		t.Errorf("the built-in Art: %s", got)
	}
	set(`UPDATE module_offerings SET type_id = $2::uuid WHERE offering_id = $1::uuid`, offering, saved.Types[0].Id)
	if got := uses(); got != "1 0 0" {
		t.Errorf("its own Art: %s", got)
	}
	set(`UPDATE module_offerings SET type_id = NULL, status = 'CANCELLED', released_at = '2026-10-06T10:00:00Z' WHERE offering_id = $1::uuid`, offering)
	if got := uses(); got != "0 0 0" {
		t.Errorf("a cancelled offering: %s", got)
	}
	if err := remove(2); err != nil {
		t.Errorf("a free Art: %v", err)
	}
}

// REQ-CUST-ACAD-039: an Art removed while a module takes it for its offerings: one of the two wins, and no offering silently shows
// another Art than its module names.
func TestKinds_removalAndModuleRace(t *testing.T) {
	s, admin, svc, def, module, _ := takeover(t)
	mods := modules.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED
	for i := range 12 {
		label := fmt.Sprintf("Art %d", i)
		saved, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: def, Types: []*epochsv1.OfferingType{{Label: label, Kind: guided}}})
		if err != nil {
			t.Fatal(err)
		}
		id := saved.Types[len(saved.Types)-1].Id
		var wg sync.WaitGroup
		var nameErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, nameErr = mods.UpdateModule(admin, &epochsv1.UpdateModuleRequest{IdempotencyKey: key(), ModuleId: module,
				Fields: &epochsv1.ModuleFields{Title: "Holzwerkstatt III", Kind: guided, WorkloadTenths: 20, Description: "Holz.", TypeLabel: label}})
		}()
		go func() {
			defer wg.Done()
			_, deleteErr = svc.DeleteOfferingType(admin, &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: id})
		}()
		wg.Wait()
		for _, err := range []error{nameErr, deleteErr} {
			if err != nil && status.Code(err) != codes.InvalidArgument {
				t.Fatalf("round %d: %v", i, err)
			}
		}
		if (nameErr == nil) == (deleteErr == nil) {
			t.Fatalf("round %d: the module %v, the removal %v", i, nameErr, deleteErr)
		}
	}
}

// REQ-CUST-ACAD-039: a renamed Art keeps its offerings: where the module follows, they take over the new label; where another grid
// keeps the old one, they name the Art themselves. Chains and swaps of labels in one save go right.
func TestKinds_aRenameKeepsTheLink(t *testing.T) {
	s, admin, svc, def, _, offering := takeover(t)
	ctx := context.Background()
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED
	other := s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
	save := func(grid string, types ...*epochsv1.OfferingType) []*epochsv1.OfferingType {
		t.Helper()
		out, err := svc.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: grid, Types: types})
		if err != nil {
			t.Fatal(err)
		}
		return out.Types
	}
	types := save(def, &epochsv1.OfferingType{Label: "Input", Kind: guided}, &epochsv1.OfferingType{Label: "Werkstatt", Kind: guided}, &epochsv1.OfferingType{Label: "Atelier", Kind: guided})
	arten := map[string]string{"Holzwerkstatt I": "Werkstatt", "Holzwerkstatt II": "Atelier", "Holzwerkstatt III": "Werkstatt"}
	for title, label := range arten {
		if _, err := s.pool.Exec(ctx, `UPDATE modules SET type_label = $2, kind = 'GUIDED' WHERE title = $1`, title, label); err != nil {
			t.Fatal(err)
		}
	}
	of := func(title string) string { return s.id(`SELECT type_label FROM modules WHERE title = $1`, title) }
	rename := func(second, third string) {
		t.Helper()
		types[1].Label, types[2].Label = second, third
		types = save(def, types...)
	}
	shows := func() string {
		t.Helper()
		o := &epochsv1.Offering{Id: offering, Fields: &epochsv1.OfferingFields{}}
		if err := kinds.Fill(ctx, s.pool, o); err != nil {
			t.Fatal(err)
		}
		return o.TypeLabel
	}
	rename("Atelier", "Raum") // a chain: Werkstatt becomes Atelier, Atelier becomes Raum
	if of("Holzwerkstatt I") != "Atelier" || of("Holzwerkstatt II") != "Raum" || shows() != "Atelier" {
		t.Errorf("a chain: %s, %s, the offering %s", of("Holzwerkstatt I"), of("Holzwerkstatt II"), shows())
	}
	rename("Raum", "Atelier") // a swap
	if of("Holzwerkstatt I") != "Raum" || of("Holzwerkstatt II") != "Atelier" || shows() != "Raum" {
		t.Errorf("a swap: %s, %s, the offering %s", of("Holzwerkstatt I"), of("Holzwerkstatt II"), shows())
	}
	rename("RAUM", "Atelier") // only upper and lower case
	if of("Holzwerkstatt I") != "RAUM" || shows() != "RAUM" {
		t.Errorf("upper case: %s, the offering %s", of("Holzwerkstatt I"), shows())
	}
	rename("Raum", "Atelier")
	save(other, &epochsv1.OfferingType{Label: "Raum", Kind: guided})
	rename("raum", "Atelier") // Mittelstufe writes it as before: the module stays, and the offering still takes the Art over
	if of("Holzwerkstatt III") != "Raum" || shows() != "raum" || s.id(`SELECT coalesce(type_id::text, '') FROM module_offerings WHERE offering_id = $1::uuid`, offering) != "" {
		t.Errorf("lower case beside another grid: %s, the offering %s", of("Holzwerkstatt III"), shows())
	}
	rename("Studio", "Atelier") // Mittelstufe keeps Raum: the module stays, its offering here names the Art itself
	if of("Holzwerkstatt III") != "Raum" || shows() != "Studio" {
		t.Errorf("another grid keeps the label: %s, the offering %s", of("Holzwerkstatt III"), shows())
	}
}
