package plans

// What coaching appointments mean for the time windows and grids of the school settings (REQ-CUST-ACAD-054; ADR-24): an
// appointment in a window of a grid is a use of that window and grid like an offering, so the window cannot be removed, renumbered,
// moved to another weekday or made a fixed block and the grid cannot be removed (the settings refuse with a way forward); a change
// of the window's time moves the appointment with it, and the students concerned are told, her guardians where the grid says so.

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
)

// CoachingUsage reports the appointments as uses of the grids and of their windows.
type CoachingUsage struct{}

// running names the appointments that still take place: their next day in their rhythm on or after the day $1 is not after their last
// day (the end of the school year when none is stored).
const running = `coalesce(a.last_day, (SELECT upper(y.period) - 1 FROM released_years y WHERE y.period @> a.first_day), a.first_day)
	>= a.first_day + (greatest(0, ceil(($1::date - a.first_day)::numeric / CASE a.repeat WHEN 'BIWEEKLY' THEN 14 ELSE 7 END))
	                  * CASE a.repeat WHEN 'BIWEEKLY' THEN 14 ELSE 7 END)::integer`

// notHersAlone leaves out the appointments that hold only the children $2.
const notHersAlone = `(NOT EXISTS (SELECT 1 FROM coaching_appointment_students k WHERE k.appointment_id = a.appointment_id AND k.student_id = ANY($2::uuid[]))
	OR EXISTS (SELECT 1 FROM coaching_appointment_students k WHERE k.appointment_id = a.appointment_id AND k.student_id <> ALL($2::uuid[])))`

// ListUses counts the appointments of each grid (integrity: every one) and, for those that lie in a window and still take place, of
// each window: an ended one does not hold its window, it keeps the time as its own when the window goes (migration 0220). What is about a child kept from the caller of a command
// is not counted (offerings.Usage).
func (CoachingUsage) ListUses(ctx context.Context, db settings.Querier, now time.Time) (settings.Uses, error) {
	out := settings.Uses{Rooms: map[string]int{}, Subjects: map[string]int{}, Windows: map[string]int{}, Grids: map[string]int{}, WindowOpen: map[string]int{}, WindowEnrolments: map[string]int{}}
	rows, err := db.Query(ctx, `
		SELECT 'grid', a.grid_id::text, count(*)::integer FROM coaching_appointments a WHERE `+notHersAlone+` GROUP BY a.grid_id
		UNION ALL
		SELECT 'window', a.window_id::text, count(*)::integer FROM coaching_appointments a WHERE a.window_id IS NOT NULL AND `+running+` AND `+notHersAlone+` GROUP BY a.window_id
		UNION ALL
		SELECT 'students', a.window_id::text, count(DISTINCT s.student_id)::integer FROM coaching_appointments a
		JOIN coaching_appointment_students s ON s.appointment_id = a.appointment_id WHERE a.window_id IS NOT NULL AND s.student_id <> ALL($2::uuid[]) AND `+running+` GROUP BY a.window_id`,
		catalog.Day(now).Format(time.DateOnly), append([]string{}, people.KeptBack(ctx)...))
	if err != nil {
		return settings.Uses{}, fmt.Errorf("plans: counting the coaching appointments of the settings: %w", err)
	}
	var kind, id string
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&kind, &id, &n}, func() error {
		switch kind {
		case "grid":
			out.Grids[id] += n
		case "window":
			out.Windows[id] += n
			out.WindowOpen[id] += n
		default:
			out.WindowEnrolments[id] += n
		}
		return nil
	}); err != nil {
		return settings.Uses{}, fmt.Errorf("plans: counting the coaching appointments of the settings: %w", err)
	}
	return out, nil
}

// CoachingEffects are the part of the coaching appointments in the effects of a window whose time changes (WindowEffects).
type CoachingEffects struct{}

// takesAppointments adds the window of a weekday ($2), a position ($3) and a grid ($4, empty for the default grid) to running.
const takesAppointments = running + ` AND a.weekday = $2 AND a.window_id = (SELECT w.time_window_id FROM time_windows w
	WHERE w.weekday = $2 AND w.position = $3 AND w.grid_id = coalesce(nullif($4, '')::uuid, default_time_grid_id()))`

// Impact counts the students of the appointments in each changed window (the unit of the banner is the enrolment; the offerings
// are counted by their own effects), without a child kept from the caller (REQ-CUST-SAFE-012).
func (CoachingEffects) Impact(ctx context.Context, db settings.Querier, changes []settings.WindowChange, now time.Time) ([]settings.WindowImpact, error) {
	out := make([]settings.WindowImpact, len(changes))
	for i, c := range changes {
		out[i].WindowChange = c
		if err := db.QueryRow(ctx, `
			SELECT count(DISTINCT s.student_id)::integer FROM coaching_appointments a
			JOIN coaching_appointment_students s ON s.appointment_id = a.appointment_id AND s.student_id <> ALL($5::uuid[]) WHERE `+takesAppointments,
			catalog.Day(now).Format(time.DateOnly), c.Weekday, c.Position, c.GridID, append([]string{}, people.KeptBack(ctx)...)).Scan(&out[i].Enrolments); err != nil {
			return nil, fmt.Errorf("plans: counting the students of a window's appointments: %w", err)
		}
	}
	return out, nil
}

// concerned adds to lines each student of an appointment in a changed window and the coach of the appointment, and the guardians with academic view where the grid's
// *Eltern benachrichtigen* is on, with the windows that concern her.
func (CoachingEffects) concerned(ctx context.Context, tx settings.Querier, changes []settings.WindowChange, lines map[string]map[int]bool, now time.Time) error {
	for i, c := range changes {
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT s.student_id::text, a.coach_user_id::text, coalesce((SELECT g.notify_guardians FROM coaching_grid_settings g WHERE g.grid_id = a.grid_id), true)
			FROM coaching_appointments a JOIN coaching_appointment_students s ON s.appointment_id = a.appointment_id WHERE `+takesAppointments,
			catalog.Day(now).Format(time.DateOnly), c.Weekday, c.Position, c.GridID)
		if err != nil {
			return err
		}
		type told struct {
			student   string
			coach     string
			guardians bool
		}
		students, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (t told, err error) {
			err = r.Scan(&t.student, &t.coach, &t.guardians)
			return
		})
		if err != nil {
			return err
		}
		for _, st := range students {
			// The coach of the appointment is told like the students; no guardian rule applies to her.
			if lines[st.coach] == nil {
				lines[st.coach] = map[int]bool{}
			}
			lines[st.coach][i] = true
			users, err := recipients(ctx, tx, now, st.student, st.guardians)
			if err != nil {
				return err
			}
			for _, u := range users {
				if lines[u] == nil {
					lines[u] = map[int]bool{}
				}
				lines[u][i] = true
			}
		}
	}
	return nil
}

// WindowEffects are the effects of the whole feature, registered as one: the offerings and self modules (offerings.Effects) and the
// coaching appointments, so a person whom both concern gets one notice (PROFILES §3).
type WindowEffects struct{ CoachingEffects }

// Impact sums what takes each changed window.
func (e WindowEffects) Impact(ctx context.Context, db settings.Querier, changes []settings.WindowChange, now time.Time) ([]settings.WindowImpact, error) {
	out, err := offerings.Effects{}.Impact(ctx, db, changes, now)
	if err != nil {
		return nil, err
	}
	more, err := e.CoachingEffects.Impact(ctx, db, changes, now)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Enrolments += more[i].Enrolments
	}
	return out, nil
}

// Changed tells everyone concerned, each person once, and settles what the school decided about usual offerings on the days of a special day.
func (e WindowEffects) Changed(ctx context.Context, tx settings.Querier, changes []settings.WindowChange, actor, _ string, now time.Time) error {
	lines, err := offerings.Concerned(ctx, tx, changes, now)
	if err != nil {
		return err
	}
	if err := e.concerned(ctx, tx, changes, lines, now); err != nil {
		return err
	}
	if err := offerings.TellWindows(ctx, tx, changes, lines, actor, now); err != nil {
		return err
	}
	return covers.SettleNow(ctx, tx, now, actor)
}
