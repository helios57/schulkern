package plans

// The time grid of a student (slice 2D.10; REQ-CUST-ACAD-038, -042, -008; ADR-27, DATA-MODEL §4 *Placement on
// a grid*): every view of one student draws her grid, she sees the released offerings of her grid, her own
// enrolments and her personal offerings, and an offering of another grid is placed by its real times.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// sees is the SQL condition that the student ($student, a uuid expression) sees the offering o on the
// day $today, for the offerings of the epoch $epoch: its grid, her enrolment or her own personal offering. The function
// student_seen_offerings answers it for all of them at once; for one offering ask student_sees_offering, which says the same.
func sees(student, epoch, today string) string {
	return `o.offering_id IN (SELECT x FROM student_seen_offerings(` + student + `, ARRAY[` + epoch + `], ` + today + `) x)`
}

// studentGrid is the grid a student uses in an epoch: the one of her class's site on the day of the epoch nearest to
// today (the school year of a past epoch follows her enrolment of that year) and of the level the epoch began with
// (student_grid_in_epoch, issue #361).
func studentGrid(ctx context.Context, db catalog.DB, student string, e catalog.Epoch, now time.Time) (id, name string, err error) {
	err = db.QueryRow(ctx, `
		SELECT g.time_grid_id::text, g.name FROM time_grids g WHERE g.time_grid_id = student_grid_in_epoch($1::uuid, $2::uuid, $3::date)`,
		student, e.ID, catalog.Day(now).Format(time.DateOnly)).Scan(&id, &name)
	return id, name, err
}

// placeByGrid turns the offerings that are not on the drawn grid into the form of an own time: their real
// times stand for the windows, so every view places them in each window of their weekday that they overlap
// (touching ends do not) and prints the real times (the one placement rule).
func placeByGrid(list []*epochsv1.Offering, gridID string) {
	for _, o := range list {
		f := o.GetFields()
		if f == nil || f.GridId == gridID || f.Weekday == 0 || f.OwnStart != "" {
			continue
		}
		f.OwnStart, f.OwnEnd = o.StartsAt, o.EndsAt
		f.FirstWindow, f.LastWindow = 0, 0
	}
}

// markOtherGrid marks the offerings of a student's view that are not of her grid (REQ-CUST-ACAD-065), also those without a fixed time.
func markOtherGrid(list []*epochsv1.Offering, gridID string) {
	for _, o := range list {
		o.OtherGrid = o.GetFields().GetGridId() != gridID
	}
}

// windowsOfGrid lists the windows of one grid by weekday and position.
func windowsOfGrid(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, gridID string) ([]*epochsv1.GridWindow, error) {
	rows, err := db.Query(ctx, `
		SELECT weekday, position, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI'), kind = 'FIXED', coalesce(label, ''), window_number(grid_id, weekday, position)
		FROM time_windows WHERE grid_id = $1::uuid ORDER BY weekday, position`, gridID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.GridWindow, error) {
		var w epochsv1.GridWindow
		return &w, r.Scan(&w.Weekday, &w.Position, &w.StartsAt, &w.EndsAt, &w.Fixed, &w.Label, &w.Number)
	})
}

// drawStudentGrid fills a week grid with the student's grid: its windows, the offerings she sees, those of other grids placed by their
// real times, and the extra windows for what overlaps no window (offerings, her approved self modules and the appointments given).
func drawStudentGrid(ctx context.Context, db catalog.DB, now time.Time, out *epochsv1.GetWeekGridResponse, student string, e catalog.Epoch, coaching []*epochsv1.CoachingAppointment) error {
	var err error
	if out.GridId, out.GridName, err = studentGrid(ctx, db, student, e, now); err != nil {
		return err
	}
	if out.Windows, err = windowsOfGrid(ctx, db, out.GridId); err != nil {
		return err
	}
	if out.Offerings, err = releasedOfferings(ctx, db, e.ID, student, catalog.Day(now)); err != nil {
		return err
	}
	markOtherGrid(out.Offerings, out.GridId)
	placeByGrid(out.Offerings, out.GridId)
	selfs, err := selfModulesOf(ctx, db, e.ID, student)
	if err != nil {
		return err
	}
	out.ExtraWindows = extraWindows(out.Windows, timesOf(out.Offerings, selfs, coaching))
	return nil
}

// gridsFor lists the grids and picks the one to draw for a list of offerings: wanted when it exists, else the
// grid most of the offerings use, a tie going to the default grid, else the first by name.
func gridsFor(ctx context.Context, db catalog.DB, wanted string, list []*epochsv1.Offering) ([]*epochsv1.GridOption, string, error) {
	rows, err := db.Query(ctx, `SELECT time_grid_id::text, name, is_default FROM time_grids ORDER BY is_default DESC, name COLLATE "und-x-icu", time_grid_id`)
	if err != nil {
		return nil, "", err
	}
	type grid struct {
		id, name string
		def      bool
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (grid, error) {
		var g grid
		return g, r.Scan(&g.id, &g.name, &g.def)
	})
	if err != nil {
		return nil, "", err
	}
	used := map[string]int{}
	for _, o := range list {
		used[o.GetFields().GetGridId()]++
	}
	var out []*epochsv1.GridOption
	best, most, found := "", -1, false
	for _, g := range all {
		out = append(out, &epochsv1.GridOption{Id: g.id, Name: g.name})
		found = found || g.id == wanted
		if used[g.id] > most { // the default grid comes first, so a tie keeps it
			best, most = g.id, used[g.id]
		}
	}
	if found {
		best = wanted
	}
	return out, best, nil
}
