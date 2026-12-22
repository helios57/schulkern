package catalog_test

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// twoAdmins are the seeded school admin and a second one.
func (s *site) twoAdmins() [2]context.Context {
	id := s.uuid(`UPDATE users SET roles = roles | $1 WHERE user_id = (SELECT user_id FROM users WHERE roles & $1 = 0 AND roles <> 0 ORDER BY user_id LIMIT 1) RETURNING user_id::text`,
		int32(authz.RoleSchoolAdmin))
	return [2]context.Context{s.admin, session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: "s2", Roles: authz.RoleSchoolAdmin})}
}

// UJ-17.E117 (Go), issue 364: two admins change the coaching settings of one grid; the second is refused until she has loaded
// the new state.
func TestSaveCoachingSettings_twoAdmins(t *testing.T) {
	s := newSite(t)
	admins, grid := s.twoAdmins(), s.defaultGrid()
	opened := s.coaching(grid)
	attempt := func(i int, opened *epochsv1.CoachingSettings) error {
		want := proto.Clone(opened).(*epochsv1.CoachingSettings)
		want.Enabled, want.MaxPerWeek = true, int32(i+2)
		_, err := s.svc.SaveCoachingSettings(admins[i], &epochsv1.SaveCoachingSettingsRequest{IdempotencyKey: key(), Settings: want, Opened: opened})
		return err
	}
	won := testfx.OneSaves(t, [2]func() error{func() error { return attempt(0, opened) }, func() error { return attempt(1, opened) }})
	if err := attempt(1-won, opened); !testfx.Stale(err) {
		t.Fatalf("saved again without the new state: %v", err)
	}
	if err := attempt(won, opened); err != nil {
		t.Fatalf("her own save again after a lost answer: %v", err)
	}
	if got := s.coaching(grid).MaxPerWeek; got != int32(won+2) {
		t.Fatalf("the maximum is %d, want %d", got, won+2)
	}
	if err := attempt(1-won, s.coaching(grid)); err != nil {
		t.Fatalf("with the new state: %v", err)
	}
}

// UJ-17.E118 (Go), issue 364: two admins change the workload bands of one level; another level is no collision, and own bands
// that equal the defaults are another state than none.
func TestSaveLevelWorkloadBands_twoAdmins(t *testing.T) {
	s := newSite(t)
	admins, level, other := s.twoAdmins(), s.level("Primarschule"), s.level("Kindergarten")
	opened, openedOther := s.bands(level), s.bands(other)
	lists := [2][]*epochsv1.LevelBand{bandList(150, 180), bandList(200, 220)}
	attempt := func(i int, level string, opened *epochsv1.LevelBands, bands []*epochsv1.LevelBand) error {
		_, err := s.svc.SaveLevelWorkloadBands(admins[i], &epochsv1.SaveLevelWorkloadBandsRequest{IdempotencyKey: key(), LevelId: level, Bands: bands, Opened: opened})
		return err
	}
	won := testfx.OneSaves(t, [2]func() error{
		func() error { return attempt(0, level, opened, lists[0]) }, func() error { return attempt(1, level, opened, lists[1]) },
	})
	if err := attempt(1-won, level, opened, lists[1-won]); !testfx.Stale(err) {
		t.Fatalf("saved again without the new state: %v", err)
	}
	if err := attempt(won, level, opened, lists[won]); err != nil {
		t.Fatalf("her own save again after a lost answer: %v", err)
	}
	if got := s.bands(level); got.Bands[0].FromTenths != lists[won][0].FromTenths {
		t.Fatalf("the bands are %v", got)
	}
	if err := attempt(1-won, level, s.bands(level), lists[1-won]); err != nil {
		t.Fatalf("with the new state: %v", err)
	}
	if err := attempt(0, other, openedOther, openedOther.Bands); err != nil {
		t.Fatalf("another level: %v", err)
	}
	if err := attempt(1, other, openedOther, lists[1]); !testfx.Stale(err) {
		t.Fatalf("the defaults became her own bands: %v", err)
	}
}
