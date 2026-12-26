package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
)

// demoDate is an invented date of the public demo (issue #447): the weekday on or after the day of the school year, its kind and where it holds (site and
// level by name, both of the demo).
type demoDate struct {
	kind, title string
	month       time.Month
	day         int
	weekday     time.Weekday
	days        int // how many days it lasts, 0 for one
	start, end  string
	place, note string
	where       [][2]string
	team, draft bool
	there       []string // the personas of the team who are there
}

// demoDates are one date of each kind that matters, for both sites, for one of them, for the team alone, and a draft.
var demoDates = []demoDate{
	{kind: "Schulanfang", title: "Schulanfang", month: time.August, day: 17, weekday: time.Monday, start: "08:15", end: "11:45", note: "Die neuen Kinder werden auf dem Pausenplatz begrüsst."},
	{kind: "Elternabend", title: "Elternabend Medienkonsum", month: time.October, day: 28, weekday: time.Thursday, start: "19:00", end: "21:00", place: "Aula Lernwil", where: [][2]string{{"Lernwil", "Oberstufe"}}, there: []string{Lukas.Persona, Karin.Persona}},
	{kind: "Elterngespräche", title: "Elterngespräche", month: time.November, day: 9, weekday: time.Tuesday, start: "13:30", end: "18:00", where: [][2]string{{"Spielhausen", "Mittelstufe"}}},
	{kind: "Elterngespräche", title: "Elterngespräche", month: time.November, day: 9, weekday: time.Thursday, start: "13:30", end: "18:00", where: [][2]string{{"Spielhausen", "Mittelstufe"}}},
	{kind: "Weiterbildung für Eltern", title: "Lernen lernen", month: time.January, day: 18, weekday: time.Wednesday, start: "19:30", end: "21:00", place: "Mehrzweckraum Spielhausen", note: "Vortrag mit Fragerunde.", there: []string{Andrea.Persona}},
	{kind: "Spezialdatum", title: "Teamtag", month: time.February, day: 1, weekday: time.Saturday, start: "09:00", end: "16:00", place: "Lehrerzimmer Lernwil", team: true, there: []string{Lukas.Persona, Andrea.Persona, Karin.Persona}},
	{kind: "Aufführung", title: "Theater der Basisstufe", month: time.March, day: 15, weekday: time.Friday, start: "18:00", place: "Turnhalle Spielhausen", where: [][2]string{{"Spielhausen", "Basisstufe"}, {"Spielhausen", "Mittelstufe"}}},
	{kind: "Landschulwoche/Lager", title: "Landschulwoche", month: time.May, day: 24, weekday: time.Monday, days: 5, where: [][2]string{{"Lernwil", "Mittelstufe"}, {"Lernwil", "Oberstufe"}}},
	{kind: "Elterngespräche", title: "Standortgespräche", month: time.June, day: 7, weekday: time.Tuesday, start: "13:30", end: "18:00", draft: true},
	{kind: "Abschlussfest", title: "Abschlussfest", month: time.June, day: 22, weekday: time.Friday, start: "17:00", end: "22:00", place: "Schulwiese Lernwil", note: "Alle Familien beider Standorte sind eingeladen."},
}

// demoNextDates are dates of the school year in preparation, which the team has early (issue #525), one of them a draft.
var demoNextDates = []demoDate{
	{kind: "Schulanfang", title: "Schulanfang", month: time.August, day: 17, weekday: time.Monday, start: "08:15", end: "11:45", there: []string{Karin.Persona}},
	{kind: "Elternabend", title: demoMoved, month: time.September, day: 14, weekday: time.Tuesday, start: "19:00", end: "21:00", place: "Aula Lernwil", there: []string{Lukas.Persona}},
	{kind: "Elterngespräche", title: "Elterngespräche", month: time.November, day: 9, weekday: time.Tuesday, start: "13:30", end: "18:00"},
	{kind: "Spezialdatum", title: "Teamtag", month: time.February, day: 1, weekday: time.Saturday, start: "09:00", end: "16:00", place: "Lehrerzimmer Lernwil", team: true},
	{kind: "Abschlussfest", title: "Abschlussfest", month: time.June, day: 22, weekday: time.Friday, start: "17:00", end: "22:00", place: "Schulwiese Lernwil", draft: true},
}

// demoMoved is the date of the next school year that moved after the team had it: the notice about it waits for the school admin.
const demoMoved = "Elternabend zum Schulanfang"

// writeEarlyDates gives the dates of the school year in preparation to the team: Andrea Huber has confirmed them, Lukas Meier wrote back, one date moved.
func writeEarlyDates(ctx context.Context, tx pgx.Tx, now, from time.Time, year string, accounts map[string]string) error {
	if err := insertDemoDates(ctx, tx, from, year, demoNextDates); err != nil {
		return err
	}
	if err := yearparts.Release(ctx, tx, now, year, yearparts.Dates, (&dates.Service{}).EarlyPart(), command.Today(now).AddDate(0, 0, 14)); err != nil {
		return err
	}
	for _, x := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO year_part_confirmations (academic_year_id, part, user_id, round) VALUES ($1::uuid, 'DATES', $2::uuid, 1)`, []any{year, accounts[Andrea.Persona]}},
		{`INSERT INTO year_part_feedback (academic_year_id, part, user_id, entry_id, about, text, written_at)
			SELECT $1::uuid, 'DATES', $2::uuid, date_id, title || ', ' || to_char(first_day, 'DD.MM.YYYY'), $3, $4 FROM school_dates WHERE academic_year_id = $1::uuid AND title = 'Teamtag'`,
			[]any{year, accounts[Lukas.Persona], "An diesem Samstag bin ich an einer Weiterbildung.", now.Add(-time.Hour)}},
		{`UPDATE school_dates SET first_day = first_day + 7, last_day = last_day + 7, row_version = row_version + 1 WHERE academic_year_id = $1::uuid AND title = $2`, []any{year, demoMoved}},
	} {
		if _, err := tx.Exec(ctx, x.sql, x.args...); err != nil {
			return err
		}
	}
	return nil
}

// demoWorks is where Lukas Meier works: he sees the dates for the team of these places.
var demoWorks = [][2]string{{"Spielhausen", "Mittelstufe"}, {"Lernwil", "Oberstufe"}}

// demoWithoutLetter is the child whose family has not received the letter with the dates yet.
const demoWithoutLetter = "Lauber"

// demoLetter is what stands above the dates in the letter.
const demoLetter = "Liebe Eltern\n\nHier sind die Termine des Schuljahres für eure Kinder. Bitte tragt sie in euren Kalender ein. Wenn sich etwas ändert, bekommt ihr eine Mitteilung.\n\nHerzliche Grüsse\nKarin Tobler, Schulleitung"

// resetDates takes back what a visitor made of the dates; the dates themselves went with the school years.
func resetDates(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `DELETE FROM staff_places`); err != nil {
		return err
	}
	return dates.ResetKinds(ctx, tx)
}

// writeDemoDates writes the invented dates of the school year of now.
func writeDemoDates(ctx context.Context, tx pgx.Tx, now time.Time) error {
	from, _, name := SchoolYear(now)
	var year string
	if err := tx.QueryRow(ctx, `SELECT academic_year_id::text FROM academic_years WHERE name = $1`, name).Scan(&year); err != nil {
		return err
	}
	if err := insertDemoDates(ctx, tx, from, year, demoDates); err != nil {
		return err
	}
	for _, p := range demoWorks {
		if _, err := tx.Exec(ctx, `
			INSERT INTO staff_places (user_id, site_id, level_id) SELECT d.user_id, (SELECT site_id FROM sites WHERE name = $2), (SELECT level_id FROM school_levels WHERE name = $3)
			FROM demo_personas d WHERE d.persona = $1`, Lukas.Persona, p[0], p[1]); err != nil {
			return err
		}
	}
	day := from.AddDate(0, 0, 4)
	if today := command.Today(now); today.Before(day) {
		day = today
	}
	if _, err := tx.Exec(ctx, `INSERT INTO school_date_years (academic_year_id, letter_text, letter_version) VALUES ($1::uuid, $2, 1)`, year, demoLetter); err != nil {
		return err
	}
	// The closing party moved by a week.
	if _, err := tx.Exec(ctx, `UPDATE school_dates SET moved_from = first_day - 7, moved_from_last = last_day - 7 WHERE academic_year_id = $1::uuid AND title = 'Abschlussfest'`, year); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO date_letter_receipts (academic_year_id, student_id, guardian_id, received_on)
		SELECT DISTINCT $1::uuid, e.student_id, sg.guardian_id, $2::date FROM student_enrollments e JOIN classes c USING (class_id) JOIN students s USING (student_id)
		LEFT JOIN student_guardians sg ON sg.student_id = s.student_id AND NOT sg.info_only AND (sg.custody OR sg.academic_view)
		WHERE c.academic_year_id = $1::uuid AND s.last_name <> $3`, year, command.ISO(day), demoWithoutLetter)
	return err
}

// insertDemoDates writes dates of the school year that begins on from.
func insertDemoDates(ctx context.Context, tx pgx.Tx, from time.Time, year string, list []demoDate) error {
	place := func(p [2]string) (out dates.Place, err error) {
		err = tx.QueryRow(ctx, `SELECT (SELECT site_id::text FROM sites WHERE name = $1), (SELECT level_id::text FROM school_levels WHERE name = $2)`, p[0], p[1]).Scan(&out.Site, &out.Level)
		return out, err
	}
	for _, x := range list {
		y := from.Year()
		if x.month < time.August {
			y++
		}
		first := time.Date(y, x.month, x.day, 0, 0, 0, 0, time.UTC)
		first = first.AddDate(0, 0, (int(x.weekday)-int(first.Weekday())+7)%7)
		d := dates.Date{YearID: year, Title: x.title, First: first, Last: first.AddDate(0, 0, max(x.days-1, 0)), Start: x.start, End: x.end, Place: x.place, Note: x.note, TeamOnly: x.team, Draft: x.draft}
		if err := tx.QueryRow(ctx, `SELECT kind_id::text FROM date_kinds WHERE name = $1`, x.kind).Scan(&d.KindID); err != nil {
			return fmt.Errorf("kind %s: %w", x.kind, err)
		}
		for _, p := range x.where {
			at, err := place(p)
			if err != nil {
				return fmt.Errorf("place %v: %w", p, err)
			}
			d.Places = append(d.Places, at)
		}
		if err := dates.Insert(ctx, tx, &d); err != nil {
			return fmt.Errorf("%s: %w", x.title, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO school_date_team (date_id, user_id, told) SELECT $1::uuid, user_id, true FROM demo_personas WHERE persona = ANY($2::text[])`, d.ID, append([]string{}, x.there...)); err != nil {
			return err
		}
	}
	return nil
}
