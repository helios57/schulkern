package catalog_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

func (s *site) level(name string) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), `SELECT level_id::text FROM school_levels WHERE name = $1`, name).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func bandList(v ...int32) []*epochsv1.LevelBand {
	var out []*epochsv1.LevelBand
	for i := 0; i+1 < len(v); i += 2 {
		out = append(out, &epochsv1.LevelBand{FromTenths: v[i], ToTenths: v[i+1]})
	}
	return out
}

func (s *site) bands(level string) *epochsv1.LevelBands {
	s.t.Helper()
	out, err := s.svc.ListLevelWorkloadBands(s.admin, &epochsv1.ListLevelWorkloadBandsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, l := range out.Levels {
		if l.LevelId == level {
			return l
		}
	}
	s.t.Fatalf("the level %s is not listed", level)
	return nil
}

// UJ-17.S83 UJ-17.E64 (Go side): every level lists the defaults 16-18, 22-24 and 28 WS; a save replaces the whole list of one level, with one audit row and one live event per change, and tells nobody;
// an empty list returns the level to the defaults; an invalid list saves nothing.
func TestLevelWorkloadBands(t *testing.T) {
	s := newSite(t)
	mittel, ober := s.level("Primarschule"), s.level("Orientierungsschule")
	defaults := []int32{160, 180, 220, 240, 280, 280}
	flat := func(l *epochsv1.LevelBands) []int32 {
		var v []int32
		for _, b := range l.Bands {
			v = append(v, b.FromTenths, b.ToTenths)
		}
		return v
	}
	same := func(a, b []int32) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	if l := s.bands(mittel); !same(flat(l), defaults) || l.Own {
		t.Fatalf("a level without bands of its own lists the defaults: %v", l)
	}
	save := func(level string, v ...int32) (*epochsv1.SaveLevelWorkloadBandsResponse, error) {
		return s.svc.SaveLevelWorkloadBands(s.admin, &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: key(), LevelId: level, Bands: bandList(v...)})
	}
	got, err := save(mittel, 160, 180, 200, 220)
	if err != nil || !same(flat(got.Level), []int32{160, 180, 200, 220}) || !got.Level.Own || got.SavedAt == nil {
		t.Fatalf("save: %v %v", got, err)
	}
	if !same(flat(s.bands(mittel)), []int32{160, 180, 200, 220}) || !same(flat(s.bands(ober)), defaults) {
		t.Fatal("only the level saved changes")
	}
	audit := `SELECT count(*) FROM admin_audit_log WHERE field = $1 AND related_id = $2::uuid`
	events := `SELECT count(*) FROM domain_events WHERE type = $1`
	if s.count(audit, catalog.LevelBandsAuditField, mittel) != 1 || s.count(events, catalog.LevelBandsEventType) != 1 {
		t.Fatal("one audit row and one event per change")
	}
	if s.count(`SELECT count(*) FROM notifications`) != 0 {
		t.Fatal("nobody is told of bands")
	}
	// The same list again changes nothing and writes no second row.
	if _, err := save(mittel, 160, 180, 200, 220); err != nil || s.count(audit, catalog.LevelBandsAuditField, mittel) != 1 || s.count(events, catalog.LevelBandsEventType) != 1 {
		t.Fatalf("an unchanged list: %v", err)
	}

	// An invalid list saves nothing: from not above 0, above its to, over 99.9 WS, more than three, to below from.
	for name, v := range map[string][]int32{
		"from 0": {0, 180}, "from above to": {240, 220}, "to over 99.9": {160, 1000}, "four": {10, 20, 30, 40, 50, 60, 70, 80}, "negative": {-10, 20},
	} {
		if _, err := save(ober, v...); status.Code(err) != codes.InvalidArgument || err.Error() != "rpc error: code = InvalidArgument desc = band" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !same(flat(s.bands(ober)), defaults) || s.count(audit, catalog.LevelBandsAuditField, ober) != 0 {
		t.Fatal("a refused list leaves the level and the trail untouched")
	}
	if _, err := save("x", 160, 180); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a level that is no UUID: %v", err)
	}
	if _, err := save("00000000-0000-4000-8000-000000000001", 160, 180); status.Code(err) != codes.NotFound {
		t.Errorf("an unknown level: %v", err)
	}
	if _, err := s.svc.SaveLevelWorkloadBands(s.admin, &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: "x", LevelId: mittel}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a key that is no UUID: %v", err)
	}

	// An empty list returns the level to the defaults: one audit row, and the level is no longer its own.
	empty, err := save(mittel)
	if err != nil || !same(flat(empty.Level), defaults) || empty.Level.Own {
		t.Fatalf("empty: %v %v", empty, err)
	}
	if l := s.bands(mittel); !same(flat(l), defaults) || l.Own || s.count(audit, catalog.LevelBandsAuditField, mittel) != 2 {
		t.Fatalf("the defaults again: %v", l)
	}
	if _, err := save(mittel); err != nil || s.count(audit, catalog.LevelBandsAuditField, mittel) != 2 {
		t.Fatalf("an empty list for a level on the defaults changes nothing: %v", err)
	}

	// A repeated key answers the first answer and a key of another call is refused.
	k := key()
	req := &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: k, LevelId: ober, Bands: bandList(100, 120)}
	if _, err := s.svc.SaveLevelWorkloadBands(s.admin, req); err != nil {
		t.Fatal(err)
	}
	if again, err := s.svc.SaveLevelWorkloadBands(s.admin, req); err != nil || !same(flat(again.Level), []int32{100, 120}) || s.count(audit, catalog.LevelBandsAuditField, ober) != 1 {
		t.Fatalf("a repeat: %v %v", again, err)
	}
	if _, err := s.svc.SetYearPlanningDate(s.admin, &epochsv1.SetYearPlanningDateRequest{IdempotencyKey: k}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a key of another call: %v", err)
	}
	// Removing a level removes its bands; one created later has none and reads the defaults.
	kg := s.level("Kindergarten")
	if _, err := save(kg, 100, 120); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DELETE FROM school_levels WHERE name = 'Kindergarten'`, `INSERT INTO school_levels (name, grade_from, grade_to) VALUES ('Kindergarten', 1, 2)`} {
		if _, err := s.pool.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	if l := s.bands(s.level("Kindergarten")); !same(flat(l), defaults) || l.Own || s.count(`SELECT count(*) FROM level_workload_bands WHERE level_id = $1::uuid`, kg) != 0 {
		t.Fatalf("a level without rows: %v", l)
	}
}

// A table that cannot be read or written makes the calls INTERNAL; a call without a session is UNAUTHENTICATED.
func TestLevelWorkloadBands_failures(t *testing.T) {
	s := newSite(t)
	level := s.level("Primarschule")
	if _, err := s.svc.SaveLevelWorkloadBands(context.Background(), &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: key(), LevelId: level}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if _, err := s.svc.SaveLevelWorkloadBands(s.admin, &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: key(), LevelId: level, Bands: bandList(100, 120)}); err != nil {
		t.Fatal(err)
	}
	all, err := catalog.AllLevelBands(context.Background(), s.pool)
	if err != nil || len(all[level]) != 1 || all[level][0].From != 100 {
		t.Fatalf("all: %v %v", all, err)
	}
	if b, own, err := catalog.LevelBands(context.Background(), s.pool, ""); err != nil || own || len(b) != 3 {
		t.Fatalf("no level: %v %v %v", b, own, err)
	}
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE level_workload_bands RENAME TO gone_bands`); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.AllLevelBands(context.Background(), s.pool); err == nil {
		t.Error("AllLevelBands without its table")
	}
	if _, err := s.svc.ListLevelWorkloadBands(s.admin, &epochsv1.ListLevelWorkloadBandsRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("list without the table: %v", err)
	}
	if _, err := s.svc.SaveLevelWorkloadBands(s.admin, &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: key(), LevelId: level, Bands: bandList(100, 120)}); status.Code(err) != codes.Internal {
		t.Errorf("save without the table: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE gone_bands RENAME TO level_workload_bands; ALTER TABLE school_levels RENAME TO gone_levels`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.ListLevelWorkloadBands(s.admin, &epochsv1.ListLevelWorkloadBandsRequest{}); status.Code(err) != codes.Internal {
		t.Errorf("list without the levels: %v", err)
	}
}
