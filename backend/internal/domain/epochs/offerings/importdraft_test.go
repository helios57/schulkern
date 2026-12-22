package offerings_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The draft a catalog import makes (slice 2E.4): checked like the form, two teachers, the file's ID, one event, one notice per teacher.
func TestOfferings_importDraft(t *testing.T) {
	s := newSite(t)
	karinID := s.only(authz.RoleSchoolAdmin, 0)
	p := session.Principal{UserID: karinID, SessionID: "s", Roles: authz.RoleSchoolAdmin}
	lukasID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	ruthID := s.id(`SELECT owner_user_id::text FROM modules WHERE title = 'Töpfern'`)
	module := s.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`)
	epoch3 := s.id(`SELECT epoch_id::text FROM epochs WHERE number = 3`)
	events := s.count(`SELECT count(*) FROM domain_events`)

	err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		id, err := offerings.ImportDraft(context.Background(), tx, s.clk.Now(), p, module, lukasID, ruthID, "catalog-csv", "O-1",
			&epochsv1.OfferingFields{EpochId: epoch3, Weekday: 1, FirstWindow: 1, LastWindow: 2, Topic: "Planeten"})
		if err != nil {
			return err
		}
		if id == "" {
			t.Error("no ID")
		}
		// An invalid field aborts with the form's error.
		_, err = offerings.ImportDraft(context.Background(), tx, s.clk.Now(), p, module, lukasID, "", "catalog-csv", "O-2",
			&epochsv1.OfferingFields{EpochId: epoch3, Weekday: 9, FirstWindow: 1, LastWindow: 1})
		if code(err) != codes.InvalidArgument {
			t.Errorf("bad weekday: %v", err)
		}
		return offerings.ImportedNotices(context.Background(), tx, p, s.clk.Now(), epoch3, map[string]int{lukasID: 3, ruthID: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT count(*) FROM module_offerings WHERE external_source = 'catalog-csv' AND external_id = 'O-1' AND status = 'DRAFT' AND row_version = 1`) != 1 ||
		s.count(`SELECT count(*) FROM module_offering_teachers t JOIN module_offerings o USING (offering_id) WHERE o.external_id = 'O-1' AND NOT t.lead AND t.user_id::text = $1`, ruthID) != 1 {
		t.Error("the draft or its teachers")
	}
	if s.count(`SELECT count(*) FROM domain_events`) <= events {
		t.Error("no event")
	}
	if p, n := s.params(offerings.KindOfferingsImported, lukasID); n != 1 || p.After != "3" {
		t.Errorf("notice: %d %+v", n, p)
	}
	// The same teacher twice is one teacher.
	err = pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := offerings.ImportDraft(context.Background(), tx, s.clk.Now(), p, module, lukasID, lukasID, "catalog-csv", "O-4", &epochsv1.OfferingFields{EpochId: epoch3, NoFixedTime: true})
		return err
	})
	if err != nil || s.count(`SELECT count(*) FROM module_offering_teachers t JOIN module_offerings o USING (offering_id) WHERE o.external_id = 'O-4'`) != 1 {
		t.Errorf("one teacher: %v", err)
	}
	// A write that fails aborts the import.
	for _, f := range [][3]string{{"module_offerings", "INSERT", ""}, {"module_offering_teachers", "INSERT", "NOT NEW.lead"}, {"module_offerings", "UPDATE", ""}} {
		undo := s.plant(f[0], f[1], f[2])
		err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			_, err := offerings.ImportDraft(context.Background(), tx, s.clk.Now(), p, module, lukasID, ruthID, "catalog-csv", "O-5", &epochsv1.OfferingFields{EpochId: epoch3, NoFixedTime: true})
			return err
		})
		undo()
		if err == nil || s.count(`SELECT count(*) FROM module_offerings WHERE external_id = 'O-5'`) != 0 {
			t.Errorf("%v failing: %v", f, err)
		}
	}
	// An archived module takes no draft.
	if _, err := s.pool.Exec(context.Background(), `UPDATE modules SET archived_at = $1 WHERE module_id = $2::uuid`, s.clk.Now(), module); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := offerings.ImportDraft(context.Background(), tx, s.clk.Now(), p, module, lukasID, "", "catalog-csv", "O-3", &epochsv1.OfferingFields{EpochId: epoch3, NoFixedTime: true})
		return err
	})
	if code(err) != codes.FailedPrecondition {
		t.Errorf("archived: %v", err)
	}
}
