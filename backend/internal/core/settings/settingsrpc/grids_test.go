package settingsrpc_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func (s *site) version() int64 {
	return int64(s.count(`SELECT coalesce((SELECT version FROM school_settings), 0)`))
}

// UJ-17.S69, E44, E50, REQ-CUST-ACAD-038: the school admin keeps grids per site and level and their windows;
// one audit row per grid; nobody is told; the families' streams are revised after a change; the refusals of
// the story are the codes of the contract.
func TestTimeGrids_createRefuseAndRemove(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	var revised int
	s.svc.OnGridsChanged(func(context.Context) { revised++ })
	quiet := s.quiet()

	if _, err := s.save(ctx, sites([]*corev1.Site{{Name: "Spielhausen"}, {Name: "Lernwil"}}, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(ctx, levelsReq([]*corev1.Level{lv("Mittelstufe", 5, 8)})); err != nil {
		t.Fatal(err)
	}
	if revised != 2 {
		t.Fatalf("sites and levels revise the streams: %d", revised)
	}
	got := s.get()
	site, level := got.GetSites()[1].GetId(), got.GetLevels()[0].GetId() // Spielhausen sorts after Lernwil
	if got.GetSites()[1].GetName() != "Spielhausen" || len(got.GetTimeGrids()) != 1 || !got.GetTimeGrids()[0].GetIsDefault() {
		t.Fatalf("sites %v, grids %v", got.GetSites(), got.GetTimeGrids())
	}

	out, err := s.svc.SaveTimeGrid(ctx, &corev1.SaveTimeGridRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), Name: "Mittelstufe Spielhausen", SiteId: site, LevelId: level})
	if err != nil || out.GetGridId() == "" || len(out.GetSettings().GetTimeGrids()) != 2 {
		t.Fatalf("a new grid: %v %v", out, err)
	}
	grid := out.GetGridId()
	// Its windows, saved per grid; a request without a grid is the default grid.
	win := func(day int32, a, b string) *corev1.TimeWindow {
		return &corev1.TimeWindow{Weekday: day, StartsAt: a, EndsAt: b, Kind: corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE}
	}
	saved, err := s.svc.SaveTimeWindows(ctx, &corev1.SaveTimeWindowsRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), GridId: grid,
		TimeWindows: []*corev1.TimeWindow{win(1, "08:15", "09:45"), win(1, "10:15", "11:45")}})
	if err != nil {
		t.Fatal(err)
	}
	own := 0
	for _, w := range saved.GetSettings().GetTimeWindows() {
		if w.GetGridId() == grid {
			own++
		}
	}
	if own != 2 || len(saved.GetSettings().GetTimeWindows()) != len(seed.Windows())+2 {
		t.Fatalf("own windows %d of %d", own, len(saved.GetSettings().GetTimeWindows()))
	}
	rows := s.listAudit()
	if last := rows[len(rows)-1]; last[0] != "time_windows:Mittelstufe Spielhausen" {
		t.Fatalf("the audit row of another grid names it: %v", last)
	}

	// E44: the same site and level again, the default grid, a missing scope.
	for want, req := range map[string]*corev1.SaveTimeGridRequest{
		"grid_overlap:Mittelstufe Spielhausen": {Name: "Spielhausen Blockzeit", SiteId: site, LevelId: level},
		"grid_scope":                           {Name: "Nirgends"},
	} {
		req.IdempotencyKey, req.ExpectedVersion = keys(), s.version()
		if _, err := s.svc.SaveTimeGrid(ctx, req); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != want {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := s.svc.SaveTimeGrid(ctx, &corev1.SaveTimeGridRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), Name: "X", SiteId: "nope"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad ID: %v", err)
	}
	if _, err := s.svc.DeleteTimeGrid(ctx, &corev1.DeleteTimeGridRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), GridId: got.GetTimeGrids()[0].GetId()}); status.Convert(err).Message() != "grid_default" {
		t.Errorf("the default grid: %v", err)
	}
	if _, err := s.svc.DeleteTimeGrid(ctx, &corev1.DeleteTimeGridRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), GridId: "nope"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a bad grid ID: %v", err)
	}
	if _, err := s.svc.SaveTimeWindows(ctx, &corev1.SaveTimeWindowsRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), GridId: "nope"}); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "grid_id" {
		t.Errorf("SaveTimeWindows with a bad grid ID: %v", err)
	}
	// E50: a level that a grid names stays.
	if _, err := s.save(ctx, levelsReq(nil)); status.Convert(err).Message() != "level_in_use:Mittelstufe:1:0" {
		t.Errorf("level in use: %v", err)
	}
	before := s.count(`SELECT count(*) FROM time_windows WHERE grid_id = $1::uuid`, grid)
	if _, err := s.svc.DeleteTimeGrid(ctx, &corev1.DeleteTimeGridRequest{IdempotencyKey: keys(), ExpectedVersion: s.version(), GridId: grid}); err != nil || before != 2 {
		t.Fatalf("removing an unused grid: %v (%d windows)", err, before)
	}
	if got := s.get(); len(got.GetTimeGrids()) != 1 || len(got.GetTimeWindows()) != len(seed.Windows()) {
		t.Errorf("after the removal: %v", got.GetTimeGrids())
	}
	s.noNotices(quiet)
	if revised != 4 {
		t.Errorf("revised %d times", revised)
	}
}

// Two saves of a grid for the same site and level at once are serialised by the lock of the settings row: one is saved, the
// other is stale (ABORTED) or, with the fresh version, grid_overlap; never grid_duplicate and never INTERNAL.
func TestTimeGrids_twoSavesForTheSameScopeAtOnce(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	if _, err := s.save(ctx, sites([]*corev1.Site{{Name: "Spielhausen"}}, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save(ctx, levelsReq([]*corev1.Level{lv("Mittelstufe", 5, 8)})); err != nil {
		t.Fatal(err)
	}
	got := s.get()
	site, level := got.GetSites()[0].GetId(), got.GetLevels()[0].GetId()
	version := s.version()
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, name := range []string{"Mittelstufe A", "Mittelstufe B"} {
		wg.Go(func() {
			_, errs[i] = s.svc.SaveTimeGrid(ctx, &corev1.SaveTimeGridRequest{IdempotencyKey: keys(), ExpectedVersion: version, Name: name, SiteId: site, LevelId: level})
		})
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		switch {
		case err == nil:
			saved++
		case status.Code(err) == codes.Internal || strings.Contains(err.Error(), "grid_duplicate"):
			t.Errorf("the loser: %v", err)
		}
	}
	if saved != 1 {
		t.Fatalf("%d saves went through: %v", saved, errs)
	}
}
