package offerings_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The review findings of milestone 2D (security review, issue #105): a series holds the offerings of one time grid, and
// nobody who may not change the anchor takes the plan locks.

// otherGrid makes a time grid of the school without a site or level and returns its ID.
func (s *seriesSite) otherGrid() string {
	return s.id(`INSERT INTO time_grids (name, level_id) VALUES ('Mittelstufe', (SELECT level_id::text FROM school_levels ORDER BY grade_from LIMIT 1)::uuid) RETURNING time_grid_id::text`)
}

func TestOfferingSeries_membersOfAnotherGridAreRefused(t *testing.T) {
	s := newSeriesSite(t)
	e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
	grid := s.otherGrid()
	s.exec(`UPDATE module_offerings SET grid_id = $2::uuid WHERE offering_id = $1::uuid`, e3, grid)
	// The offering of another grid is refused as a member, whoever links it; nothing is written.
	for who, ctx := range map[string]context.Context{"teacher": s.lukas, "school admin": s.karin} {
		if _, err := s.link(ctx, e2, e3); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
			t.Errorf("%s links an offering of another grid: %v", who, err)
		}
		if _, err := s.link(ctx, e3, e2); code(err) != codes.InvalidArgument || message(err) != "series_invalid" {
			t.Errorf("%s anchors on another grid: %v", who, err)
		}
	}
	if s.series(e2) != "" || s.series(e3) != "" {
		t.Fatal("a refusal wrote a series")
	}
	// Control: offerings of one grid link, also on a grid that is not the default.
	s.exec(`UPDATE module_offerings SET grid_id = $2::uuid WHERE offering_id = $1::uuid`, e4, grid)
	if _, err := s.link(s.lukas, e3, e4); err != nil {
		t.Fatalf("two offerings of one grid: %v", err)
	}
	if s.series(e3) == "" || s.series(e3) != s.series(e4) {
		t.Error("the offerings of one grid are not linked")
	}
}

// A whole-year series enrols its students in an offering that joins it only where they see the offering's grid.
func TestOfferingSeries_joinEnrolsOnlyStudentsWhoSeeTheGrid(t *testing.T) {
	s := newSeriesSite(t)
	s.withPlaces()
	e2, e3, e4 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true), s.offer("Holzwerkstatt I", 4, 4, "", true)
	grid := s.otherGrid()
	s.exec(`UPDATE module_offerings SET grid_id = $2::uuid WHERE offering_id = ANY($1::uuid[])`, []string{e2, e3, e4}, grid)
	if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3}, WholeYear: true}); err != nil {
		t.Fatal(err)
	}
	// Two students of different grades; the school's rule shows the grid to the grade of the first only.
	rows, err := s.pool.Query(context.Background(), `
		SELECT DISTINCT ON (se.grade) st.student_id::text, se.grade FROM students st
		JOIN student_enrollments se ON se.student_id = st.student_id AND se.active_period @> '2027-01-11'::date ORDER BY se.grade, st.student_id`)
	if err != nil {
		t.Fatal(err)
	}
	type pupil struct {
		id    string
		grade int
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p pupil, err error) { err = r.Scan(&p.id, &p.grade); return })
	if err != nil || len(found) < 2 {
		t.Fatalf("two students of different grades: %v %v", found, err)
	}
	sees, blind := found[0], found[1]
	s.exec(`INSERT INTO grid_grade_rules (grid_id, grade) VALUES ($1::uuid, $2)`, grid, sees.grade)
	for _, st := range []pupil{sees, blind} {
		s.enrol(st.id, s.epoch[2], e2, "CONFIRMED")
		s.enrol(st.id, s.epoch[3], e3, "CONFIRMED")
	}
	if _, err := s.svc.SaveOfferingSeries(s.karin, &epochsv1.SaveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2, LinkedOfferingIds: []string{e3, e4}, WholeYear: true}); err != nil {
		t.Fatalf("the third epoch joins: %v", err)
	}
	in := func(st pupil) int {
		return s.count(`SELECT count(*) FROM enrolments en JOIN epoch_plans pl USING (plan_id) WHERE en.offering_id = $1::uuid AND pl.student_id = $2::uuid`, e4, st.id)
	}
	if in(sees) != 1 {
		t.Errorf("the student who sees the grid is not enrolled in the epoch that joined")
	}
	if in(blind) != 0 {
		t.Errorf("the student who does not see the grid was enrolled in it")
	}
}

// lockCounter counts the calls of LockPlans.
type lockCounter struct {
	offerings.Places
	locks int
}

func (c *lockCounter) LockPlans(ctx context.Context, tx pgx.Tx, offeringID string, onlyWaitlisted bool) error {
	c.locks++
	return c.Places.LockPlans(ctx, tx, offeringID, onlyWaitlisted)
}

func TestOfferingSeries_aForeignTeacherTakesNoPlanLocks(t *testing.T) {
	s := newSeriesSite(t)
	counter := &lockCounter{Places: plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))}
	s.svc.Places = counter
	e2, e3 := s.offer("Holzwerkstatt I", 2, 4, "", true), s.offer("Holzwerkstatt I", 3, 4, "", true)
	// Simon teaches no offering of the module: PERMISSION_DENIED, and no plan was locked for him.
	for name, run := range map[string]func() error{
		"link": func() error { _, err := s.link(s.simon, e2, e3); return err },
		"dissolve": func() error {
			_, err := s.svc.DissolveOfferingSeries(s.simon, &epochsv1.DissolveOfferingSeriesRequest{IdempotencyKey: key(), OfferingId: e2})
			return err
		},
	} {
		if err := run(); code(err) != codes.PermissionDenied {
			t.Errorf("%s by a foreign teacher: %v", name, err)
		}
	}
	if counter.locks != 0 || s.series(e2) != "" {
		t.Fatalf("a foreign teacher took %d plan locks", counter.locks)
	}
	// Control: the teacher of the offering takes them.
	if _, err := s.link(s.lukas, e2, e3); err != nil {
		t.Fatal(err)
	}
	if counter.locks != 1 {
		t.Errorf("the teacher took %d plan locks, want 1", counter.locks)
	}
}
