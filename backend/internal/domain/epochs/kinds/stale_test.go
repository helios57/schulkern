package kinds_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E117 (Go), issue 364: two admins rename the same Art. The second is refused, also when she saves again, until she has
// loaded the new state; another Art, and a call that names no opened state, are no collision.
func TestSaveOfferingTypes_twoAdmins(t *testing.T) {
	s := newSite(t)
	admin := s.id(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin))
	second := s.id(`UPDATE users SET roles = roles | $1 WHERE user_id = (SELECT user_id FROM users WHERE roles & $1 = 0 AND roles <> 0 ORDER BY user_id LIMIT 1) RETURNING user_id::text`,
		int32(authz.RoleSchoolAdmin))
	svc := kinds.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	grid := s.id(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	guided := epochsv1.ModuleKind_MODULE_KIND_GUIDED
	save := func(ctx context.Context, opened []*epochsv1.OfferingType, types ...*epochsv1.OfferingType) ([]*epochsv1.OfferingType, error) {
		got, err := svc.SaveOfferingTypes(ctx, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: grid, Types: types, Opened: opened})
		return got.GetTypes(), err
	}
	list, err := save(s.as(admin), nil, &epochsv1.OfferingType{Label: "Input", Kind: guided}, &epochsv1.OfferingType{Label: "Werkstatt", Kind: guided})
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	renamed := func(o *epochsv1.OfferingType, label string) *epochsv1.OfferingType {
		c := proto.Clone(o).(*epochsv1.OfferingType)
		c.Label = label
		return c
	}
	who, labels := [2]context.Context{s.as(admin), s.as(second)}, [2]string{"Impuls", "Auftakt"}
	attempt := func(i int, opened *epochsv1.OfferingType) error {
		_, err := save(who[i], []*epochsv1.OfferingType{opened}, renamed(list[0], labels[i]))
		return err
	}
	won := testfx.OneSaves(t, [2]func() error{func() error { return attempt(0, list[0]) }, func() error { return attempt(1, list[0]) }})
	if err := attempt(1-won, list[0]); !testfx.Stale(err) {
		t.Fatalf("saved again without the new state: %v", err)
	}
	if got := s.id(`SELECT label FROM offering_types WHERE type_id = $1::uuid`, list[0].Id); got != labels[won] {
		t.Fatalf("the Art is %q, want %q", got, labels[won])
	}
	// Saved again after a lost answer: the Art is as she wants it already.
	if err := attempt(won, list[0]); err != nil {
		t.Fatalf("her own save again: %v", err)
	}
	// The other Art was not touched: no collision. Then with the new state.
	if _, err := save(who[1-won], list[1:], renamed(list[1], "Atelier")); err != nil {
		t.Fatalf("another Art: %v", err)
	}
	if err := attempt(1-won, renamed(list[0], labels[won])); err != nil {
		t.Fatalf("with the new state: %v", err)
	}
	// An Art that is gone.
	if _, err := svc.DeleteOfferingType(s.as(admin), &epochsv1.DeleteOfferingTypeRequest{IdempotencyKey: key(), Id: list[0].Id}); err != nil {
		t.Fatal(err)
	}
	if err := attempt(0, renamed(list[0], labels[1-won])); !testfx.Stale(err) {
		t.Fatalf("an Art that is gone: %v", err)
	}
}
