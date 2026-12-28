package plans

// Who is free in each time window (wish #440; REQ-CUST-ACAD-089; UJ-02.S114, S115, E107): the students of a time grid who hold nothing
// at the time of a window and are at the school in that half-day by their usual half-days (wish #514; UJ-02.S119). The count and the names of the timetable are the same answer, so they never differ.

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// taken is something at a time of a student's week. With a hint she does not hold the time: she only waits for the offering or was
// rejected in it.
type taken struct {
	weekday    int32
	start, end string
	hint       *epochsv1.FreeHint
	// quiet: neither held nor named (a personal offering she does not have).
	quiet bool
}

// takenBy reads what stands in the epoch at a time of the week of each student, by its real times (REQ-CUST-ACAD-064): every active
// enrolment, also a trial and one in study time, the self modules in any state and the coaching appointments that repeat. This is the one
// definition of "not free".
func takenBy(ctx context.Context, db querier, e catalog.Epoch, students []string) (map[string][]taken, error) {
	rows, err := db.Query(ctx, `
		SELECT pl.student_id::text, o.weekday, to_char(coalesce(o.starts_at, fw.starts_at), 'HH24:MI'), to_char(coalesce(o.ends_at, lw.ends_at), 'HH24:MI'),
		       en.status, CASE WHEN o.personal_for_student_id IS NULL THEN m.title || coalesce(' · ' || o.group_label, '') ELSE '' END
		FROM epoch_plans pl JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status <> 'CANCELLED'
		JOIN module_offerings o ON o.offering_id = en.offering_id AND o.status = 'RELEASED' JOIN modules m ON m.module_id = o.module_id
		LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		WHERE pl.epoch_id = $1::uuid AND pl.student_id = ANY($2::uuid[]) AND o.weekday IS NOT NULL AND coalesce(o.starts_at, fw.starts_at) IS NOT NULL
		UNION ALL
		SELECT sm.student_id::text, sm.weekday, to_char(w.starts_at, 'HH24:MI'), to_char(w.ends_at, 'HH24:MI'), '', ''
		FROM self_modules sm JOIN time_windows w ON w.weekday = sm.weekday AND w.grid_id = sm.grid_id AND w.position = sm.window_position
		WHERE sm.epoch_id = $1::uuid AND sm.student_id = ANY($2::uuid[])
		ORDER BY 1, 2, 3, 6`, e.ID, students)
	if err != nil {
		return nil, err
	}
	out := map[string][]taken{}
	var student, state, title string
	var t taken
	if _, err := pgx.ForEachRow(rows, []any{&student, &t.weekday, &t.start, &t.end, &state, &title}, func() error {
		x := t
		if state == Waitlisted || state == Rejected {
			x.hint, x.quiet = &epochsv1.FreeHint{Title: title, Rejected: state == Rejected}, title == ""
		}
		out[student] = append(out[student], x)
		return nil
	}); err != nil {
		return nil, err
	}
	cards, err := coachingCards(ctx, db, e, students)
	if err != nil {
		return nil, err
	}
	for id, list := range cards {
		for _, a := range list {
			if a.GetRepeat() != repeatEnum[repeatOnce] {
				out[id] = append(out[id], taken{weekday: a.GetWeekday(), start: a.GetStartsAt(), end: a.GetEndsAt()})
			}
		}
	}
	return out, nil
}

// freeIn tells whether a student with these things in her week is free in the window, and what she waits for or was rejected in then.
func freeIn(w *epochsv1.GridWindow, week []taken) (hints []*epochsv1.FreeHint, free bool) {
	for _, t := range week {
		switch {
		case t.weekday != w.Weekday || !timesOverlap(t.start, t.end, w.StartsAt, w.EndsAt) || t.quiet:
		case t.hint == nil:
			return nil, false
		default:
			hints = append(hints, t.hint)
		}
	}
	return hints, true
}

// ListFreeStudents names who is free in each window of a grid. See the contract in timetable.proto.
func (t *TimetableService) ListFreeStudents(ctx context.Context, req *epochsv1.ListFreeStudentsRequest) (*epochsv1.ListFreeStudentsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if p.Roles&(authz.RoleTeacher|authz.Office) == 0 {
		return nil, status.Error(codes.PermissionDenied, "participants")
	}
	if !isUUID(req.GetGridId()) {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	out, err := t.s.freeStudents(ctx, p, req.GetEpochId(), req.GetGridId())
	if err != nil {
		return nil, t.s.done("finding who is free", err)
	}
	return out, nil
}

func (s *Service) freeStudents(ctx context.Context, p session.Principal, epochID, grid string) (*epochsv1.ListFreeStudentsResponse, error) {
	now := s.clock.Now()
	e, err := epochByID(ctx, s.pool, now, epochID)
	if err != nil {
		return nil, err
	}
	windows, err := windowsOfGrid(ctx, s.pool, grid)
	if err != nil {
		return nil, err
	}
	if len(windows) == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid)`, grid).Scan(&exists); err != nil {
			return nil, err
		} else if !exists {
			return nil, status.Error(codes.NotFound, "grid")
		}
	}
	listed, err := s.studentsOfGrid(ctx, p, now, e, grid)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ListFreeStudentsResponse{}
	ids := make([]string, len(listed))
	for i, st := range listed {
		ids[i] = st.ID
		out.Students = append(out.Students, &epochsv1.FreeStudent{Name: st.FirstName + " " + st.LastName, ClassName: st.ClassName,
			CoachName: st.CoachName, CoachUserId: st.CoachID, SiteId: st.SiteID, LevelId: st.LevelID})
	}
	if err := freePlaces(ctx, s.pool, out); err != nil {
		return nil, err
	}
	weeks, err := takenBy(ctx, s.pool, e, ids)
	if err != nil {
		return nil, err
	}
	// The same day as in the overview of the week plans, so both say the same of a child.
	there, err := s.weeksAt(ctx, epochDay(e, now), ids)
	if err != nil {
		return nil, err
	}
	parts, err := settings.ReadParts(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	for _, w := range windows {
		if w.Fixed {
			continue
		}
		fw := &epochsv1.FreeWindow{Weekday: w.Weekday, Position: w.Position}
		for i, id := range ids {
			if there(id).Away(int(w.Weekday), w.StartsAt, w.EndsAt, parts.Noon, parts.From, parts.Until) {
				continue
			}
			if hints, free := freeIn(w, weeks[id]); free {
				fw.Free = append(fw.Free, &epochsv1.FreeEntry{Student: int32(i), Hints: hints})
			}
		}
		out.Windows = append(out.Windows, fw)
	}
	return out, nil
}

// freePlaces names the sites and the levels the students have.
func freePlaces(ctx context.Context, db catalog.DB, out *epochsv1.ListFreeStudentsResponse) error {
	has := map[string]bool{}
	for _, st := range out.Students {
		has[st.SiteId], has[st.LevelId] = true, true
	}
	sites, err := people.Sites(ctx, db)
	if err != nil {
		return err
	}
	for _, s := range sites {
		if has[s.ID] {
			out.Sites = append(out.Sites, &epochsv1.FreePlace{Id: s.ID, Name: s.Name})
		}
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return err
	}
	for _, l := range levels {
		if has[l.ID] {
			out.Levels = append(out.Levels, &epochsv1.FreePlace{Id: l.ID, Name: l.Name})
		}
	}
	return nil
}

// studentsOfGrid are the students who use the grid in the epoch, by last name, without the children a member of the staff reads nothing of:
// whom a pickup restriction keeps from her, and her own whose plan she as a guardian does not read (people.OwnChildren).
func (s *Service) studentsOfGrid(ctx context.Context, p session.Principal, now time.Time, e catalog.Epoch, grid string) ([]people.ListedStudent, error) {
	listed, err := people.EnrolledStudents(ctx, s.pool, epochDay(e, now))
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(listed))
	for i, st := range listed {
		ids[i] = st.ID
	}
	today := catalog.Day(now)
	inGrid, err := stringsOf(ctx, s.pool, `SELECT s::text FROM unnest($1::uuid[]) s WHERE student_grid_in_epoch(s, $2::uuid, $3::date) = $4::uuid`,
		ids, e.ID, today.Format(time.DateOnly), grid)
	if err != nil {
		return nil, err
	}
	keeps, err := s.keptFrom(ctx, p, today)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, id := range inGrid {
		seen[id] = !keeps(id)
	}
	return slices.DeleteFunc(listed, func(st people.ListedStudent) bool { return !seen[st.ID] }), nil
}

// keptFrom tells of which children a member of the staff finds nothing in a list of plans: whom a pickup restriction keeps from her, and her own
// whose plan she as a guardian does not read (people.OwnChildren).
func (s *Service) keptFrom(ctx context.Context, p session.Principal, today time.Time) (func(id string) bool, error) {
	own, err := people.OwnChildren(ctx, s.pool, today, p.UserID)
	if err != nil {
		return nil, err
	}
	banned, err := people.RestrictedFor(ctx, s.pool, people.Days{From: today}, p.UserID)
	if err != nil {
		return nil, err
	}
	rel, err := people.GuardianRelations(ctx, s.pool, today, p.UserID)
	return func(id string) bool { return banned[id] || own[id] && !rel.ActsFor(id) }, err
}

// stringsOf runs a query that returns one text per row.
func stringsOf(ctx context.Context, db querier, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
