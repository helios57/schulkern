package plans

// The offerings of another level for several students at once (slice 2D.18; REQ-CUST-ACAD-044; UJ-16.S34, E28, UJ-17.S80;
// ADR-23, ADR-27; PROFILES §3, *Changes and who is informed*): the coach for her own coachees, the secretary and the school
// admin for any student unlock one grid for the current school year in one transaction. Each student is handled as
// SetGridUnlock does, but one the grid does not fit is skipped with a reason and named in the result. Everyone concerned is
// told in the same transaction: each family one notice per child, each coach who did not act one notice for the run.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// KindGridUnlocks tells a coach once per run which of her students got the offerings of another level (subject the coach,
// related the grid; Params.Before the names, After the grid's name, Subject the school year).
const KindGridUnlocks = "epochs.grid_unlocks"

// The reasons a student is skipped (GridUnlockResult.skipped).
const (
	SkipOwnGrid        = "own_grid"
	SkipOtherSite      = "other_site"
	SkipAlreadyVisible = "already_visible"
)

// skipSQL is the reason a grid g cannot be unlocked for the student $1 in the school year $2 on the day $3 of the epoch $4 (empty: it can).
const skipSQL = `CASE
	WHEN g.time_grid_id = student_grid_in_epoch($1::uuid, $4::uuid, $3::date) THEN '` + SkipOwnGrid + `'
	WHEN student_site_id($1::uuid, $3::date) IS NULL
	     OR (g.site_id IS NOT NULL AND g.site_id <> student_site_id($1::uuid, $3::date)) THEN '` + SkipOtherSite + `'
	WHEN student_grid_by_rule($1::uuid, g.time_grid_id, $3::date)
	     OR EXISTS (SELECT 1 FROM student_grid_unlocks u WHERE u.student_id = $1::uuid AND u.grid_id = g.time_grid_id AND u.academic_year_id = $2::uuid)
	     THEN '` + SkipAlreadyVisible + `'
	ELSE '' END`

// UnlockGridForStudents shows the offerings of one grid to several students for the current school year. See the contract in
// plans.proto.
func (s *Service) UnlockGridForStudents(ctx context.Context, req *epochsv1.UnlockGridForStudentsRequest) (*epochsv1.UnlockGridForStudentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, id := range req.GetStudentIds() {
		if !isUUID(id) {
			return nil, status.Error(codes.InvalidArgument, "student_ids")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > MaxRun {
		return nil, status.Error(codes.InvalidArgument, "student_ids")
	}
	grid := req.GetGridId()
	if (grid == "" && !req.GetPreview()) || (grid != "" && !isUUID(grid)) {
		return nil, status.Error(codes.InvalidArgument, "grid_id")
	}
	out := &epochsv1.UnlockGridForStudentsResponse{}
	var family []string
	err = s.command(ctx, p, req.GetIdempotencyKey(), "UnlockGridForStudents", out, func(tx pgx.Tx, now time.Time) error {
		var err error
		family, err = s.unlockRun(ctx, tx, p, now, req, ids, out)
		return err
	})
	if err != nil && !errors.Is(err, errPreview) {
		return nil, s.done("unlocking a grid for several students", err)
	}
	if s.factsChanged != nil && len(family) > 0 {
		s.factsChanged(context.WithoutCancel(ctx), family)
	}
	return out, nil
}

// unlockRun is the transaction of UnlockGridForStudents: the check of every student first (one student that is not the
// caller's to unlock refuses the whole call), then the reasons, the writes and the notices. It returns the accounts whose
// live streams follow the new grids.
func (s *Service) unlockRun(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *epochsv1.UnlockGridForStudentsRequest,
	ids []string, out *epochsv1.UnlockGridForStudentsResponse) ([]string, error) {
	// The enrolments are locked in student order, so two runs never wait for each other in a cycle.
	order := slices.Clone(ids)
	slices.Sort(order)
	for _, id := range order {
		ok, err := s.unlockers(ctx, tx, now, p, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, status.Error(codes.PermissionDenied, "student")
		}
	}
	e, err := epochByID(ctx, tx, now, req.GetEpochId())
	if err != nil {
		return nil, err
	}
	current, err := inCurrentYear(ctx, tx, now, e)
	if err != nil {
		return nil, err
	}
	if !current {
		return nil, status.Error(codes.FailedPrecondition, "year_over")
	}
	if err := tx.QueryRow(ctx, `SELECT name FROM academic_years WHERE academic_year_id = $1::uuid`, e.YearID).Scan(&out.YearName); err != nil {
		return nil, err
	}
	day := epochDay(e, now).Format(time.DateOnly)
	gridID, gridName := req.GetGridId(), ""
	if gridID != "" {
		var def bool
		err := tx.QueryRow(ctx, `SELECT name, is_default FROM time_grids WHERE time_grid_id = $1::uuid`, gridID).Scan(&gridName, &def)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "grid")
		}
		if err != nil {
			return nil, err
		}
		if def {
			return nil, status.Error(codes.FailedPrecondition, "grid_not_unlockable")
		}
	}
	if gridID == "" {
		return nil, s.choices(ctx, tx, e, day, ids, out)
	}
	for _, id := range ids {
		r := &epochsv1.GridUnlockResult{StudentId: id}
		if err := tx.QueryRow(ctx, `
			SELECT st.first_name || ' ' || st.last_name,
			       coalesce((SELECT c.name FROM student_enrollments se JOIN classes c ON c.class_id = se.class_id
			                 WHERE se.student_id = st.student_id AND se.active_period && daterange($2::date, NULL)
			                 ORDER BY lower(se.active_period) LIMIT 1), '')
			FROM students st WHERE st.student_id = $1::uuid`, id, catalog.Day(now).Format(time.DateOnly)).Scan(&r.Name, &r.ClassName); err != nil {
			return nil, err
		}
		if err := tx.QueryRow(ctx, `SELECT `+skipSQL+` FROM time_grids g WHERE g.time_grid_id = $5::uuid`, id, e.YearID, day, e.ID, gridID).Scan(&r.Skipped); err != nil {
			return nil, err
		}
		out.Results = append(out.Results, r)
	}
	if !req.GetPreview() {
		for _, r := range out.Results {
			if r.Skipped != "" {
				continue
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO student_grid_unlocks (student_id, grid_id, academic_year_id, unlocked_by, unlocked_at)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5) ON CONFLICT DO NOTHING`, r.StudentId, gridID, e.YearID, p.UserID, now)
			if err != nil {
				return nil, err
			}
			if tag.RowsAffected() == 0 {
				// Unlocked by someone else a moment ago: she sees the grid already.
				r.Skipped = SkipAlreadyVisible
				continue
			}
		}
	}
	var unlocked []*epochsv1.GridUnlockResult
	for _, r := range out.Results {
		if r.Skipped == "" {
			unlocked = append(unlocked, r)
		}
	}
	out.Unlocked = int32(len(unlocked))
	if req.GetPreview() {
		return nil, errPreview
	}
	return s.tellUnlocks(ctx, tx, p, now, gridID, gridName, out.YearName, unlocked)
}

// choices lists the grids at least one of the students may get, by name, for a preview without a grid.
func (s *Service) choices(ctx context.Context, tx pgx.Tx, e catalog.Epoch, day string, ids []string, out *epochsv1.UnlockGridForStudentsResponse) error {
	seen := map[string]bool{}
	var list []*epochsv1.GridOption
	for _, id := range ids {
		rows, err := tx.Query(ctx, `SELECT g.time_grid_id::text, g.name FROM time_grids g WHERE NOT g.is_default AND `+skipSQL+` = '' ORDER BY g.name COLLATE "und-x-icu", g.time_grid_id`, id, e.YearID, day, e.ID)
		if err != nil {
			return err
		}
		options, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.GridOption, error) {
			var g epochsv1.GridOption
			return &g, r.Scan(&g.Id, &g.Name)
		})
		if err != nil {
			return err
		}
		for _, g := range options {
			if !seen[g.Id] {
				seen[g.Id] = true
				list = append(list, g)
			}
		}
	}
	slices.SortStableFunc(list, func(a, b *epochsv1.GridOption) int { return strings.Compare(a.Name, b.Name) })
	out.Choices = list
	return errPreview
}

// tellUnlocks writes the audit rows, the notices and the live events of a run: one audit row and one notice per student for
// her family (herself, her guardians), one notice for the run to each coach who did not act, naming her students.
func (s *Service) tellUnlocks(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, gridID, grid, year string,
	unlocked []*epochsv1.GridUnlockResult) ([]string, error) {
	b := notify.NewBatch(p.UserID, now)
	var family []string
	coaches := map[string][]string{}
	var coachOrder []string
	for _, r := range unlocked {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.StudentGridUnlocked,
			SubjectKind: audit.KindStudent, SubjectID: r.StudentId, RelatedID: gridID, Field: "grid", After: grid + " · " + year}); err != nil {
			return nil, err
		}
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), r.StudentId)
		if err != nil {
			return nil, err
		}
		// The coach's deputy is not told of an unlock (slice 2D.19): PROFILES §3 names the deputy only in the rows that say so
		// (the decisions, the requests and the deputy's own appointment); the row of an unlock names the family and the coach.
		// When the deputy unlocks, the coach is told as when another person acts (the batch leaves out only the actor).
		coach, err := coachOf(ctx, tx, r.StudentId, now)
		if err != nil {
			return nil, err
		}
		mine := slices.DeleteFunc(slices.Clone(circle), func(u string) bool { return u == coach })
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindGridUnlock, SubjectKind: notify.SubjectStudent, SubjectID: r.StudentId, RelatedID: gridID,
			Params: notify.Params{Before: outcomeUnlocked, After: grid, Subject: year}}, mine...); err != nil {
			return nil, err
		}
		family = append(family, mine...)
		if coach != "" {
			if _, ok := coaches[coach]; !ok {
				coachOrder = append(coachOrder, coach)
			}
			coaches[coach] = append(coaches[coach], r.Name)
		}
		scopes := []string{events.ScopeOffice}
		for _, u := range circle {
			scopes = append(scopes, events.UserScope(u))
		}
		if err := planChanged(ctx, tx, now, scopes, r.StudentId); err != nil {
			return nil, err
		}
	}
	for _, coach := range coachOrder {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindGridUnlocks, SubjectKind: notify.SubjectAccount, SubjectID: coach, RelatedID: gridID,
			Params: notify.Params{Before: strings.Join(coaches[coach], ", "), After: grid, Subject: year}}, coach); err != nil {
			return nil, err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return nil, err
	}
	slices.Sort(family)
	return slices.Compact(family), nil
}
