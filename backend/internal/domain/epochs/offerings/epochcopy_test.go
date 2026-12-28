package offerings_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The offerings' side of a copy with its enrolments (issue #559; REQ-CUST-ACAD-104, -105): copied once, released with the children or held back,
// changed without a word to the families, and taken back. Who comes along and why not is the business of package plans.

// yearSite is a site with the epochs of the year, two teachers and the school admin.
type yearSite struct {
	*site
	lukas, simon, karin context.Context
	epoch               map[int]string
}

func newYearSite(t *testing.T) *yearSite {
	s := newSite(t)
	owner := func(module string) context.Context {
		return s.as(s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module))
	}
	r := &yearSite{site: s, lukas: owner("Holzwerkstatt I"), simon: owner("Naturlehre: Wasser"), karin: s.as(s.only(authz.RoleSchoolAdmin, 0)), epoch: map[int]string{}}
	for n := 1; n <= 5; n++ {
		r.epoch[n] = s.id(`SELECT epoch_id::text FROM epochs WHERE number = $1`, n)
	}
	return r
}

// offer makes an offering of a module in an epoch as the school admin, for the lead teacher of the module; released when it is.
func (s *yearSite) offer(module string, epoch, weekday int, group string, release bool) string {
	s.t.Helper()
	made, err := s.svc.CreateOffering(s.karin, &epochsv1.CreateOfferingRequest{IdempotencyKey: key(),
		ModuleId:  s.id(`SELECT module_id::text FROM modules WHERE title = $1`, module),
		TeacherId: s.id(`SELECT owner_user_id::text FROM modules WHERE title = $1`, module),
		Fields:    &epochsv1.OfferingFields{EpochId: s.epoch[epoch], Weekday: int32(weekday), FirstWindow: 4, LastWindow: 4, GroupLabel: group}})
	if err != nil {
		s.t.Fatalf("offering %s in epoch %d: %v", module, epoch, err)
	}
	if release {
		if _, err := s.svc.ReleaseOffering(s.karin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: made.Offering.Id}); err != nil {
			s.t.Fatalf("release: %v", err)
		}
	}
	return made.Offering.Id
}

// withPlaces wires the enrolments of the feature, as the installation does.
func (s *yearSite) withPlaces() {
	s.svc.Places = plans.NewService(s.pool, s.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// copySite has one offering of Epoch 2 with two children, on levels that copy enrolments.
type copySite struct {
	*yearSite
	source   string
	children []string
}

func newCopySite(t *testing.T) *copySite {
	c := &copySite{yearSite: newYearSite(t)}
	c.withPlaces()
	c.exec(`INSERT INTO level_enrolment_rules (level_id, student, guardians, copy_enrolments, updated_at) SELECT level_id, true, true, true, '2026-10-06' FROM school_levels
		ON CONFLICT (level_id) DO UPDATE SET copy_enrolments = true`)
	c.source, c.children = c.offer("Holzwerkstatt I", 2, 4, "", true), c.students(2)
	for _, st := range c.children {
		c.enrol(st, c.epoch[2], c.source, "CONFIRMED")
	}
	return c
}

func (c *copySite) copyEpoch(ctx context.Context) (*epochsv1.CopyEpochOfferingsResponse, error) {
	return c.svc.CopyEpochOfferings(ctx, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: c.epoch[2], TargetEpochId: c.epoch[3], WithEnrolments: true})
}

func (c *copySite) release(offering, reason string) (*epochsv1.ReleaseOfferingResponse, error) {
	return c.svc.ReleaseOffering(c.karin, &epochsv1.ReleaseOfferingRequest{IdempotencyKey: key(), OfferingId: offering, OverrideReason: reason})
}

func (c *copySite) admin() session.Principal {
	p, _ := session.PrincipalFrom(c.karin)
	return p
}

// failTx fails its nth statement (counted from 1).
type failTx struct {
	pgx.Tx
	n, at int
}

func (f *failTx) hit() bool { f.n++; return f.n == f.at }

func (f *failTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if f.hit() {
		return failRow{}
	}
	return f.Tx.QueryRow(ctx, sql, args...)
}

func (f *failTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if f.hit() {
		return nil, errors.New("the database failed")
	}
	return f.Tx.Query(ctx, sql, args...)
}

func (f *failTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if f.hit() {
		return pgconn.CommandTag{}, errors.New("the database failed")
	}
	return f.Tx.Exec(ctx, sql, args...)
}

// remove takes the copy of an epoch back in a transaction of its own, whose nth statement fails (0: none).
func (c *copySite) remove(epoch string, at int, may func(string) error) (out offerings.Undone, statements int, err error) {
	c.t.Helper()
	tx, err := c.pool.Begin(context.Background())
	if err != nil {
		c.t.Fatal(err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck // after a commit there is nothing to roll back
	f := &failTx{Tx: tx, at: at}
	seen := offerings.SeenCopy{ID: c.id(`SELECT coalesce((SELECT copy_id::text FROM epoch_copies WHERE epoch_id = $1::uuid), '')`, epoch)}
	if err := tx.QueryRow(context.Background(), `SELECT count(*)::integer FROM epoch_copy_offerings x JOIN module_offerings o USING (offering_id)
		WHERE x.epoch_id = $1::uuid AND o.row_version <> x.row_version`, epoch).Scan(&seen.Edited); err != nil {
		c.t.Fatal(err)
	}
	if out, err = c.svc.RemoveCopy(c.karin, f, c.clk.Now(), c.admin(), epoch, seen, may); err == nil {
		err = tx.Commit(context.Background())
	}
	return out, f.n, err
}

func TestEpochCopy_withEnrolments(t *testing.T) {
	c := newCopySite(t)
	got, err := c.copyEpoch(c.karin)
	if err != nil || got.Taken+got.NotTaken != 2 || got.Taken == 0 {
		t.Fatalf("the copy: %v %v", got, err)
	}
	if _, err := c.copyEpoch(c.karin); code(err) != codes.FailedPrecondition || message(err) != "copied" {
		t.Errorf("a second copy: %v", err)
	}
	draft := c.id(`SELECT offering_id::text FROM epoch_copy_offerings`)

	// The release needs an agreement for each child: held without a reason, with its names, and nothing is written.
	c.exec(`INSERT INTO module_rules (module_id, kind) VALUES ($1::uuid, 'AGREEMENT')`, c.id(`SELECT module_id::text FROM modules WHERE title = 'Holzwerkstatt I'`))
	held, err := c.release(draft, "")
	if err != nil || !slices.Contains(held.Warnings, offerings.WarningTakenAlong) || len(held.TakenAlong) != int(got.Taken) || held.Enrolled != 0 ||
		held.Offering.Status != epochsv1.OfferingStatus_OFFERING_STATUS_DRAFT || c.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid`, draft) != 0 {
		t.Fatalf("held: %v %v", held, err)
	}
	unplant := c.plant("taken_along", "UPDATE", "")
	if _, err := c.release(draft, "besprochen"); code(err) != codes.Internal {
		t.Errorf("the release while the children cannot be written: %v", err)
	}
	unplant()
	done, err := c.release(draft, "besprochen")
	if err != nil || done.Enrolled != got.Taken || done.NotTaken != 0 || c.count(`SELECT count(*) FROM enrolments WHERE offering_id = $1::uuid AND quiet`, draft) != int(got.Taken) {
		t.Fatalf("released: %v %v", done, err)
	}

	// The time of the offering changes: the coaches hear it, the families do not know the enrolment yet.
	c.exec(`DELETE FROM notifications`)
	if _, err := c.svc.UpdateOffering(c.karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: draft, OverrideReason: "besprochen",
		Fields: &epochsv1.OfferingFields{EpochId: c.epoch[3], Weekday: 5, FirstWindow: 1, LastWindow: 1}}); err != nil {
		t.Fatal(err)
	}
	families := `SELECT count(*) FROM notifications n JOIN users u ON u.user_id = n.user_id WHERE u.roles & $1 = 0`
	if n := c.count(families, int32(authz.StaffRoles)); n != 0 {
		t.Errorf("%d families hear of an enrolment they do not see", n)
	}
	if n := c.count(`SELECT count(*) FROM notifications`); n == 0 {
		t.Error("no coach hears of the change")
	}

	// So does a change of the grid at that time.
	c.exec(`DELETE FROM notifications`)
	change := settings.WindowChange{GridID: c.id(`SELECT grid_id::text FROM module_offerings WHERE offering_id = $1::uuid`, draft), Weekday: 5, Position: 1}
	tx, err := c.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck // nothing is kept
	concerned, err := offerings.Concerned(context.Background(), tx, []settings.WindowChange{change}, c.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range c.children {
		if coach := c.id(`SELECT coalesce(en.coach_user_id, k.class_teacher_user_id)::text FROM student_enrollments en LEFT JOIN classes k USING (class_id) WHERE en.student_id = $1::uuid`, st); !concerned[coach][0] {
			t.Error("a coach does not hear of the changed grid")
		}
	}
	for user := range concerned {
		if c.count(`SELECT count(*) FROM users WHERE user_id = $1::uuid AND roles & $2 = 0`, user, int32(authz.StaffRoles)) != 0 {
			t.Error("a family hears of the changed grid of an enrolment it does not see")
		}
	}

	// After a release the copy stays.
	if _, _, err := c.remove(c.epoch[3], 0, func(string) error { return nil }); code(err) != codes.FailedPrecondition || message(err) != "released" {
		t.Errorf("taken back after a release: %v", err)
	}
	// Cancelled as well: the coaches alone.
	c.exec(`DELETE FROM notifications`)
	if _, err := c.svc.CancelOffering(c.karin, &epochsv1.CancelOfferingRequest{IdempotencyKey: key(), OfferingId: draft, OverrideReason: "besprochen"}); err != nil {
		t.Fatal(err)
	}
	if n := c.count(families, int32(authz.StaffRoles)); n != 0 {
		t.Errorf("%d families hear of a cancel of what they do not see", n)
	}
}

// The way back removes the copied drafts and their lists; whatever fails on the way, nothing is removed.
func TestRemoveCopy(t *testing.T) {
	c := newCopySite(t)
	if _, err := c.copyEpoch(c.karin); err != nil {
		t.Fatal(err)
	}
	draft := c.id(`SELECT offering_id::text FROM epoch_copy_offerings`)
	if _, err := c.svc.UpdateOffering(c.karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: draft,
		Fields: &epochsv1.OfferingFields{EpochId: c.epoch[3], Weekday: 5, FirstWindow: 1, LastWindow: 1}}); err != nil {
		t.Fatal(err)
	}
	may := func(string) error { return nil }
	refused := errors.New("not hers")
	if _, _, err := c.remove(c.epoch[3], 0, func(by string) error {
		if by != c.admin().UserID {
			t.Errorf("copied by %q", by)
		}
		return refused
	}); !errors.Is(err, refused) {
		t.Errorf("somebody who may not: %v", err)
	}
	if _, _, err := c.remove(c.epoch[4], 0, may); code(err) != codes.NotFound || message(err) != "copy" {
		t.Errorf("an epoch without a copy: %v", err)
	}
	for at := 1; ; at++ {
		out, statements, err := c.remove(c.epoch[3], at, may)
		if at > statements {
			if err != nil || out.Removed != 1 || out.Edited != 1 || out.Source != 2 || len(out.Teachers) != 1 {
				t.Fatalf("taken back: %+v %v", out, err)
			}
			break
		}
		if err == nil {
			t.Fatalf("statement %d of %d failed unnoticed", at, statements)
		}
		if n := c.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid`, draft); n != 1 {
			t.Fatalf("statement %d failed and the draft is gone", at)
		}
	}
	if n := c.count(`SELECT (SELECT count(*) FROM taken_along) + (SELECT count(*) FROM epoch_copies) + (SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid)`, draft); n != 0 {
		t.Errorf("%d rows are left", n)
	}
	if _, err := c.copyEpoch(c.karin); err != nil {
		t.Errorf("a copy after the way back: %v", err)
	}
}

// A copied draft that somebody moved to another epoch still belongs to the copy: it counts as edited, and the way back takes it and its list with it.
func TestRemoveCopy_movedDraft(t *testing.T) {
	c := newCopySite(t)
	if _, err := c.copyEpoch(c.karin); err != nil {
		t.Fatal(err)
	}
	draft := c.id(`SELECT offering_id::text FROM epoch_copy_offerings`)
	listed := c.count(`SELECT count(*) FROM taken_along WHERE offering_id = $1::uuid`, draft)
	if _, err := c.svc.UpdateOffering(c.karin, &epochsv1.UpdateOfferingRequest{IdempotencyKey: key(), OfferingId: draft,
		Fields: &epochsv1.OfferingFields{EpochId: c.epoch[4], Weekday: 2, FirstWindow: 4, LastWindow: 4}}); err != nil {
		t.Fatal(err)
	}
	if n := c.count(`SELECT count(*) FROM taken_along ta JOIN module_offerings o USING (offering_id) WHERE o.epoch_id = $1::uuid`, c.epoch[4]); n != listed || n == 0 {
		t.Errorf("%d of %d children moved with the draft", n, listed)
	}
	out, _, err := c.remove(c.epoch[3], 0, func(string) error { return nil })
	if err != nil || out.Removed != 1 || out.Edited != 1 {
		t.Fatalf("taken back: %+v %v", out, err)
	}
	if n := c.count(`SELECT (SELECT count(*) FROM taken_along) + (SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid)`, draft); n != 0 {
		t.Errorf("%d rows are left", n)
	}
	if n := c.count(`SELECT count(*) FROM module_offerings WHERE offering_id = $1::uuid`, c.source); n != 1 {
		t.Error("the offering it came from is gone")
	}
}

// One offering is taken over with its children by its teacher, and an epoch by whoever is named; nobody copies into a year in preparation but the
// school admin.
func TestCopy_whoMay(t *testing.T) {
	c := newCopySite(t)
	copyOne := func(with bool) (*epochsv1.CopyOfferingResponse, error) {
		return c.svc.CopyOffering(c.lukas, &epochsv1.CopyOfferingRequest{IdempotencyKey: key(), OfferingId: c.source, EpochId: c.epoch[3], WithEnrolments: with})
	}
	unplant := c.plant("taken_along", "INSERT", "")
	if _, err := copyOne(true); code(err) != codes.Internal {
		t.Errorf("the children cannot be written: %v", err)
	}
	if _, err := c.copyEpoch(c.karin); code(err) != codes.Internal {
		t.Errorf("the epoch, the children cannot be written: %v", err)
	}
	unplant()
	one, err := copyOne(true)
	if err != nil || one.Taken == 0 || one.Offering.TakenAlong != one.Taken || !one.Offering.CopiesEnrolments {
		t.Fatalf("one offering: %v %v", one, err)
	}
	// It is not the one copy of the epoch.
	if n := c.count(`SELECT count(*) FROM epoch_copies`); n != 0 {
		t.Errorf("%d copies of an epoch", n)
	}
	if _, err := c.copyEpoch(c.simon); code(err) != codes.PermissionDenied || message(err) != "preparer" {
		t.Errorf("a teacher copies an epoch: %v", err)
	}
	p, _ := session.PrincipalFrom(c.simon)
	c.exec(`INSERT INTO epoch_preparers (user_id, named_at) VALUES ($1::uuid, $2)`, p.UserID, c.clk.Now())
	next := c.id(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-08-01)') RETURNING academic_year_id::text`)
	far := c.id(`INSERT INTO epochs (academic_year_id, number, active_period, enrolment_window, closing_week, draw_seed) VALUES ($1::uuid, 1, '[2027-08-16,2027-10-02)',
		tstzrange('2027-06-14T00:00+02', '2027-06-25T12:00+02'), '[2027-09-27,2027-10-02)', 1) RETURNING epoch_id::text`, next)
	if _, err := c.svc.CopyEpochOfferings(c.simon, &epochsv1.CopyEpochOfferingsRequest{IdempotencyKey: key(), SourceEpochId: c.epoch[2], TargetEpochId: far}); err == nil {
		t.Error("the named person copies into a year in preparation")
	}
	if got, err := c.copyEpoch(c.simon); err != nil || got.Taken+got.NotTaken != 2 {
		t.Errorf("the named person copies: %v %v", got, err)
	}
	mine, err := c.svc.ListEpochOfferings(c.simon, &epochsv1.ListEpochOfferingsRequest{})
	if err != nil || !mine.PreparesEpochs {
		t.Errorf("her page does not know that she prepares the epochs: %v", err)
	}
}
