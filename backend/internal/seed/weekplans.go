package seed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
)

// weekPlanLevel is the level of the demo that works with week plans, with its template; the others have one that is not switched on.
const weekPlanLevel = "Mittelstufe"

var weekPlanAreas = []string{"Lesen", "Schreiben", "Rechnen", "Franz/Sonstiges"}

// WriteDemoWeekPlans gives a demo that Reset has just restored the week plans of the Mittelstufe (feature weekplans, issue #518): every child has a released
// one of the last week, partly done, with a look back. This week every third child has a released one, every third a draft, and the plan of the others is
// missing, so everything can be tried. The reset takes away what the visitors made; without keys there is no look back.
func WriteDemoWeekPlans(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearWeekPlans(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`)
		if err != nil {
			return err
		}
		levels, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Name string }])
		if err != nil {
			return err
		}
		for _, l := range levels {
			if _, err := weekplans.SetLevel(ctx, tx, l.ID, l.Name == weekPlanLevel, weekPlanAreas); err != nil {
				return err
			}
		}
		today := command.Today(now)
		monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
		if rows, err = tx.Query(ctx, `
			SELECT s.student_id::text, coalesce(coalesce(e.coach_user_id, c.class_teacher_user_id)::text, '')
			FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $1::date JOIN classes c ON c.class_id = e.class_id
			JOIN school_levels l ON l.level_id = student_level_id(s.student_id, $1::date, $1::date)
			WHERE l.name = $2 ORDER BY 2, s.last_name, s.first_name, s.student_id`, command.ISO(today), weekPlanLevel); err != nil {
			return err
		}
		children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Coach string }])
		if err != nil {
			return err
		}
		for i, c := range children {
			before := weekplans.Fixture{StudentID: c.ID, CoachID: c.Coach, First: monday.AddDate(0, 0, -7), Last: monday.AddDate(0, 0, -3), Hidden: i%5 == 1,
				Areas: demoWeek(true), Insights: "Ich lerne besser, wenn ich früh anfange.", Progress: "Das Lesen geht viel schneller als im Herbst.", Challenges: "Gut, aber etwas viel aufs Mal."}
			if err := weekplans.Write(ctx, tx, keys, now, before); err != nil {
				return err
			}
			if i%3 == 2 {
				continue
			}
			if err := weekplans.Write(ctx, tx, keys, now, weekplans.Fixture{StudentID: c.ID, CoachID: c.Coach, First: monday, Last: monday.AddDate(0, 0, 4), Draft: i%3 == 1, Areas: demoWeek(false)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// demoWeek are the invented tasks of a week; past is the last one, where most of it is done.
func demoWeek(past bool) []weekplans.FixtureArea {
	page := "56"
	if past {
		page = "31"
	}
	return []weekplans.FixtureArea{
		{Name: weekPlanAreas[0], Tasks: []weekplans.FixtureTask{{Text: "Buch weiterlesen ab Seite " + page, Material: "Dein Buch aus der Bibliothek", Done: past}}},
		{Name: weekPlanAreas[1], Tasks: []weekplans.FixtureTask{{Text: "Geschichte fertig schreiben", Important: true, Goal: "Ich gliedere eine Geschichte in Anfang, Mitte und Schluss.",
			Steps: []string{"Schluss schreiben", "Laut vorlesen", "Fehler verbessern"}, DoneSteps: 1, Done: past}}},
		{Name: weekPlanAreas[2], Tasks: []weekplans.FixtureTask{{Text: "Einmaleins 6er-Reihe", Link: "https://lernen.example.ch/einmaleins"}, {Text: "Arbeitsblatt Brüche", Done: past}}},
		{Name: weekPlanAreas[3], Tasks: []weekplans.FixtureTask{{Text: "Zehn neue Wörter lernen", Done: past}, {Text: "Referat über Pandas vorbereiten", Own: true}}},
	}
}

// clearWeekPlans empties what the visitors of a demo made: the plans, the levels and what they narrowed the overview to.
func clearWeekPlans(ctx context.Context, tx pgx.Tx) error {
	for _, table := range []string{"week_plan_tasks", "week_plans", "week_plan_levels", "week_plan_choices"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
			return err
		}
	}
	return nil
}
