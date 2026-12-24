package catalog_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// defaultGrid is the ID of the default grid.
func (s *site) defaultGrid() string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT time_grid_id::text FROM time_grids WHERE is_default`).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// window returns the ID of a window of the default grid by weekday and kind (the first by position).
func (s *site) window(grid string, weekday int, kind string) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(),
		`SELECT time_window_id::text FROM time_windows WHERE grid_id = $1::uuid AND weekday = $2 AND kind = $3 ORDER BY position DESC LIMIT 1`,
		grid, weekday, kind).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *site) coaching(grid string) *epochsv1.CoachingSettings {
	s.t.Helper()
	out, err := s.svc.ListCoachingSettings(s.admin, &epochsv1.ListCoachingSettingsRequest{GridId: grid})
	if err != nil {
		s.t.Fatal(err)
	}
	return out.Settings[0]
}

func (s *site) saveCoaching(c *epochsv1.CoachingSettings) (*epochsv1.SaveCoachingSettingsResponse, error) {
	return s.svc.SaveCoachingSettings(s.admin, &epochsv1.SaveCoachingSettingsRequest{IdempotencyKey: key(), Settings: c})
}

// UJ-17.S90 UJ-17.E74 (Go side): a grid without a row is off with the guardians told; a save stores the switch, the marked
// windows, the maximum and the choice of the guardians, with one audit row and one live event per change and no notice;
// an unchanged save writes nothing; the limits and the fixed block are refused and save nothing.
func TestCoachingSettings(t *testing.T) {
	s := newSite(t)
	grid := s.defaultGrid()
	tue, thu, fixed := s.window(grid, 2, "MODULE"), s.window(grid, 4, "MODULE"), s.window(grid, 3, "FIXED")
	audit := `SELECT count(*) FROM admin_audit_log WHERE field = $1 AND related_id = $2::uuid`
	events := `SELECT count(*) FROM domain_events WHERE type = $1`

	first := s.coaching(grid)
	if first.Enabled || len(first.WindowIds) != 0 || first.MaxPerWeek != 0 || !first.NotifyGuardians {
		t.Fatalf("a grid without a row: %v", first)
	}
	all, err := s.svc.ListCoachingSettings(s.admin, &epochsv1.ListCoachingSettingsRequest{})
	if err != nil || len(all.Settings) < 1 || all.Settings[0].GridId != grid {
		t.Fatalf("every grid, the default first: %v %v", all, err)
	}

	got, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true, WindowIds: []string{thu, tue, thu}, MaxPerWeek: 2, NotifyGuardians: true})
	if err != nil || !got.Settings.Enabled || got.Settings.MaxPerWeek != 2 || len(got.Settings.WindowIds) != 2 || got.Settings.WindowIds[0] != tue {
		t.Fatalf("save: %v %v", got, err)
	}
	if now := s.coaching(grid); now.MaxPerWeek != 2 || !now.Enabled || len(now.WindowIds) != 2 || now.WindowIds[1] != thu {
		t.Fatalf("stored: %v", now)
	}
	if s.count(audit, catalog.CoachingAuditField, grid) != 1 || s.count(events, catalog.CoachingEventType) != 1 || s.count(`SELECT count(*) FROM notifications`) != 0 {
		t.Fatal("one audit row and one event per change, and nobody is told")
	}
	// The same settings again write nothing.
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true, WindowIds: []string{tue, thu}, MaxPerWeek: 2, NotifyGuardians: true}); err != nil ||
		s.count(audit, catalog.CoachingAuditField, grid) != 1 || s.count(events, catalog.CoachingEventType) != 1 {
		t.Fatalf("an unchanged save: %v", err)
	}
	// Off keeps the marks and the maximum; the guardians are no longer told.
	off, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: false, WindowIds: []string{tue, thu}, MaxPerWeek: 2, NotifyGuardians: false})
	if err != nil || off.Settings.Enabled || len(s.coaching(grid).WindowIds) != 2 || s.coaching(grid).NotifyGuardians || s.count(audit, catalog.CoachingAuditField, grid) != 2 {
		t.Fatalf("off: %v %v", off, err)
	}
	// No window and no maximum: everything is free.
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true, NotifyGuardians: true}); err != nil ||
		len(s.coaching(grid).WindowIds) != 0 || s.coaching(grid).MaxPerWeek != 0 || s.count(`SELECT count(*) FROM coaching_windows`) != 0 {
		t.Fatalf("no marks: %v", err)
	}

	// The limits and the fixed block save nothing.
	before := s.count(audit, catalog.CoachingAuditField, grid)
	refused := map[string]*epochsv1.CoachingSettings{
		"max_per_week":         {GridId: grid, Enabled: true, MaxPerWeek: 11},
		"window":               {GridId: grid, WindowIds: []string{"x"}},
		"coaching_fixed_block": {GridId: grid, WindowIds: []string{tue, fixed}},
		"grid":                 {GridId: "x"},
	}
	for code, c := range refused {
		if _, err := s.saveCoaching(c); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != code {
			t.Errorf("%s: %v", code, err)
		}
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, MaxPerWeek: -1}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a negative maximum: %v", err)
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, WindowIds: []string{"00000000-0000-4000-8000-000000000001"}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a window of no grid: %v", err)
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: "00000000-0000-4000-8000-000000000001"}); status.Code(err) != codes.NotFound {
		t.Errorf("an unknown grid: %v", err)
	}
	if _, err := s.svc.SaveCoachingSettings(s.admin, &epochsv1.SaveCoachingSettingsRequest{IdempotencyKey: "x", Settings: &epochsv1.CoachingSettings{GridId: grid}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a key that is no UUID: %v", err)
	}
	if s.count(audit, catalog.CoachingAuditField, grid) != before {
		t.Fatal("a refused save writes no audit row")
	}

	// A window of another grid is no window of this one.
	var other string
	if err := s.pool.QueryRow(context.Background(), `INSERT INTO time_grids (name, is_default, level_id) VALUES ('Zweites', false, $1::uuid) RETURNING time_grid_id::text`, s.level("Primarschule")).Scan(&other); err != nil {
		t.Fatal(err)
	}
	var foreign string
	if err := s.pool.QueryRow(context.Background(),
		`INSERT INTO time_windows (weekday, position, starts_at, ends_at, kind, grid_id) VALUES (1, 1, '08:00', '09:00', 'MODULE', $1::uuid) RETURNING time_window_id::text`, other).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, WindowIds: []string{foreign}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a window of another grid: %v", err)
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: other, Enabled: true, WindowIds: []string{foreign}}); err != nil || s.coaching(grid).Enabled != true {
		t.Fatalf("the other grid: %v", err)
	}
	// Removing the window removes its mark; a window turned into a fixed block is no longer listed.
	if _, err := s.pool.Exec(context.Background(), `UPDATE time_windows SET kind = 'FIXED', label = 'Block' WHERE time_window_id = $1::uuid`, foreign); err != nil {
		t.Fatal(err)
	}
	if got := s.coaching(other); len(got.WindowIds) != 0 {
		t.Fatalf("a fixed block is not marked: %v", got)
	}
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM time_windows WHERE time_window_id = $1::uuid`, foreign); err != nil || s.count(`SELECT count(*) FROM coaching_windows WHERE window_id = $1::uuid`, foreign) != 0 {
		t.Fatalf("the mark goes with the window: %v", err)
	}

	// A repeated key answers the first answer without a second audit row; a key of another call is refused.
	k := key()
	req := &epochsv1.SaveCoachingSettingsRequest{IdempotencyKey: k, Settings: &epochsv1.CoachingSettings{GridId: grid, Enabled: true, MaxPerWeek: 3, NotifyGuardians: true}}
	if _, err := s.svc.SaveCoachingSettings(s.admin, req); err != nil {
		t.Fatal(err)
	}
	n := s.count(audit, catalog.CoachingAuditField, grid)
	if again, err := s.svc.SaveCoachingSettings(s.admin, req); err != nil || again.Settings.MaxPerWeek != 3 || s.count(audit, catalog.CoachingAuditField, grid) != n {
		t.Fatalf("a repeat: %v %v", again, err)
	}
	if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: k}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a key of another call: %v", err)
	}

	// Reading: a grid that is no UUID, an unknown grid, no session.
	if _, err := s.svc.ListCoachingSettings(s.admin, &epochsv1.ListCoachingSettingsRequest{GridId: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("list, no UUID: %v", err)
	}
	if _, err := s.svc.ListCoachingSettings(s.admin, &epochsv1.ListCoachingSettingsRequest{GridId: "00000000-0000-4000-8000-000000000001"}); status.Code(err) != codes.NotFound {
		t.Errorf("list, unknown grid: %v", err)
	}
	if _, err := s.svc.ListCoachingSettings(context.Background(), &epochsv1.ListCoachingSettingsRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("list, no session: %v", err)
	}
	if _, err := s.svc.SaveCoachingSettings(context.Background(), &epochsv1.SaveCoachingSettingsRequest{IdempotencyKey: key()}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("save, no session: %v", err)
	}
	// Every role reads (the matrix decides who may call); the service itself only needs a session.
	teacher := session.WithPrincipal(context.Background(), session.Principal{UserID: "00000000-0000-4000-8000-000000000002", SessionID: "t", Roles: authz.RoleTeacher})
	if got, err := s.svc.ListCoachingSettings(teacher, &epochsv1.ListCoachingSettingsRequest{GridId: grid}); err != nil || !got.Settings[0].Enabled {
		t.Errorf("a teacher reads: %v %v", got, err)
	}
}

// A table that cannot be read or written makes the calls INTERNAL.
func TestCoachingSettings_failures(t *testing.T) {
	s := newSite(t)
	grid := s.defaultGrid()
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE coaching_windows RENAME TO gone_coaching_windows`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ListCoachingSettings(s.admin, &epochsv1.ListCoachingSettingsRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("list without the marks: %v", err)
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true}); status.Code(err) != codes.Internal {
		t.Errorf("save without the marks: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE gone_coaching_windows RENAME TO coaching_windows; ALTER TABLE coaching_own_windows RENAME TO gone_own`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true}); status.Code(err) != codes.Internal {
		t.Errorf("save without the own windows: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE gone_own RENAME TO coaching_own_windows; ALTER TABLE coaching_grid_settings RENAME TO gone_coaching`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ListCoachingSettings(s.admin, &epochsv1.ListCoachingSettingsRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("list without the settings: %v", err)
	}
}

// A write that fails inside the save is INTERNAL and saves nothing: each step of the save in turn.
func TestCoachingSettings_failingWrites(t *testing.T) {
	s := newSite(t)
	grid := s.defaultGrid()
	tue := s.window(grid, 2, "MODULE")
	exec := func(sql string) {
		t.Helper()
		if _, err := s.pool.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`CREATE FUNCTION boom() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'boom'; END $$`)
	next := &epochsv1.CoachingSettings{GridId: grid, Enabled: true, WindowIds: []string{tue}, MaxPerWeek: 2, NotifyGuardians: true,
		OwnWindows: []*epochsv1.OwnCoachingWindow{{Weekday: 2, StartsAt: "12:15", EndsAt: "12:45"}}}
	for _, c := range []struct{ table, when string }{
		{"coaching_grid_settings", "INSERT"},
		{"coaching_windows", "INSERT"},
		{"coaching_own_windows", "INSERT"},
		{"admin_audit_log", "INSERT"},
		{"domain_events", "INSERT"},
		{"processed_commands", "INSERT"},
	} {
		exec(`CREATE TRIGGER boom BEFORE ` + c.when + ` ON ` + c.table + ` FOR EACH ROW EXECUTE FUNCTION boom()`)
		if _, err := s.saveCoaching(next); status.Code(err) != codes.Internal {
			t.Errorf("a failing write to %s: %v", c.table, err)
		}
		exec(`DROP TRIGGER boom ON ` + c.table)
	}
	if got := s.coaching(grid); got.Enabled || len(got.WindowIds) != 0 {
		t.Fatalf("a failed save stores nothing: %v", got)
	}
	// The marks of a stored save are replaced inside the save: a failing delete is INTERNAL too.
	if _, err := s.saveCoaching(next); err != nil {
		t.Fatal(err)
	}
	exec(`CREATE TRIGGER boom BEFORE DELETE ON coaching_windows FOR EACH ROW EXECUTE FUNCTION boom()`)
	if _, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true, MaxPerWeek: 3, NotifyGuardians: true}); status.Code(err) != codes.Internal {
		t.Errorf("a failing delete: %v", err)
	}
	exec(`DROP TRIGGER boom ON coaching_windows`)
	// The tables the save reads: the idempotency record, the windows.
	exec(`ALTER TABLE processed_commands RENAME TO gone_commands`)
	if _, err := s.saveCoaching(next); status.Code(err) != codes.Internal {
		t.Errorf("without the record of commands: %v", err)
	}
	exec(`ALTER TABLE gone_commands RENAME TO processed_commands; ALTER TABLE time_windows RENAME TO gone_windows`)
	if _, err := s.saveCoaching(next); status.Code(err) != codes.Internal {
		t.Errorf("without the windows: %v", err)
	}
}

// UJ-17.S150: the windows a grid has only for coaching and the colour of its cards are saved with the other settings, by weekday and
// start, and a wrong one saves nothing.
func TestCoachingSettings_ownWindowsAndColour(t *testing.T) {
	s := newSite(t)
	grid := s.defaultGrid()
	own := func(day int32, from, to string) *epochsv1.OwnCoachingWindow {
		return &epochsv1.OwnCoachingWindow{Weekday: day, StartsAt: from, EndsAt: to}
	}
	save := func(colour int32, windows ...*epochsv1.OwnCoachingWindow) error {
		_, err := s.saveCoaching(&epochsv1.CoachingSettings{GridId: grid, Enabled: true, NotifyGuardians: true, Colour: colour, OwnWindows: windows})
		return err
	}
	if err := save(5, own(4, "12:15", "12:45"), own(2, "12:15", "12:45"), own(2, "07:45", "08:15")); err != nil {
		t.Fatal(err)
	}
	stored := func() string {
		c := s.coaching(grid)
		out := fmt.Sprint(c.Colour)
		for _, w := range c.OwnWindows {
			out += fmt.Sprintf(" %d/%s-%s", w.Weekday, w.StartsAt, w.EndsAt)
		}
		return out
	}
	const want = "5 2/07:45-08:15 2/12:15-12:45 4/12:15-12:45"
	if got := stored(); got != want {
		t.Fatalf("stored: %s", got)
	}
	audit := func() int {
		return s.count(`SELECT count(*) FROM admin_audit_log WHERE field = $1 AND related_id = $2::uuid`, catalog.CoachingAuditField, grid)
	}
	n := audit()
	if err := save(5, own(2, "07:45", "08:15"), own(2, "12:15", "12:45"), own(4, "12:15", "12:45")); err != nil || audit() != n {
		t.Fatalf("the same in another order writes nothing: %v", err)
	}
	many := make([]*epochsv1.OwnCoachingWindow, catalog.MaxOwnCoachingWindows+1)
	for i := range many {
		many[i] = own(1, fmt.Sprintf("12:%02d", i), "13:00")
	}
	for name, err := range map[string]error{
		"colour 13":           save(13),
		"colour -1":           save(-1),
		"own_windows weekend": save(0, own(6, "12:15", "12:45")),
		"own_windows no time": save(0, own(2, "12.15", "12:45")),
		"own_windows no end":  save(0, own(2, "12:15", "25:00")),
		"own_windows turned":  save(0, own(2, "12:45", "12:15")),
		"own_windows twice":   save(0, own(2, "12:15", "12:45"), own(2, "12:15", "12:45")),
		"own_windows many":    save(0, many...),
	} {
		if status.Code(err) != codes.InvalidArgument || !strings.HasPrefix(name, status.Convert(err).Message()) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := stored(); got != want || audit() != n {
		t.Fatalf("a refused save changed something: %s", got)
	}
	if err := save(0); err != nil || stored() != "0" || audit() != n+1 {
		t.Fatalf("taken away: %v %s", err, stored())
	}
}

// What cannot be read is an error, never an empty answer: a caller whose request ended meanwhile takes nothing for "none".
func TestReads_ofAnEndedRequest(t *testing.T) {
	s := newSite(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	epoch := "00000000-0000-4000-8000-000000000001"
	for name, read := range map[string]func() error{
		"AllLevelBands": func() error { _, err := catalog.AllLevelBands(ctx, s.pool); return err },
		"CoachingOf":    func() error { _, err := catalog.CoachingOf(ctx, s.pool, ""); return err },
		"Get":           func() error { _, err := catalog.Get(ctx, s.pool, epoch); return err },
		"YearOf":        func() error { _, _, err := catalog.YearOf(ctx, s.pool, day); return err },
	} {
		if err := read(); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
