package seed

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// writeNextYear creates the school year after the one of now, in preparation (slice 11A.2a, UJ-07.S3), the way the school admin does: with its
// holidays and epochs, its classes copied and the proposal for every child, with a few choices by hand and a child who enters. Nothing in it is
// released, so the demo shows the preparation to the office alone, but its dates (writeEarlyDates) and its coaches (writeEarlyCoaches), which the team has
// early; the classes are left for the visitor to give. A child who changes the level gets another
// coach here, as at the partner school.
func writeNextYear(ctx context.Context, tx pgx.Tx, now time.Time, accounts map[string]string) error {
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET coach_on_level_change = 'OPEN'`); err != nil {
		return err
	}
	from, to, _ := SchoolYear(now.In(clock.Zurich).AddDate(1, 0, 0))
	c := settings.Calendar{First: from, Last: to.AddDate(0, 0, -1)}
	for _, h := range Holidays(from, to) {
		c.Holidays = append(c.Holidays, settings.Holiday{Name: h.Name, First: h.First, Last: h.Last})
	}
	if err := settings.SaveCalendar(ctx, tx, catalog.Day(now), c); err != nil {
		return err
	}
	y, ok, err := schoolyear.InPreparation(ctx, tx)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no school year is in preparation")
	}
	for _, e := range Epochs(from, to) {
		if _, err := catalog.Insert(ctx, tx, y.ID, e.Dates, e.DrawSeed, catalog.Override{}); err != nil {
			return fmt.Errorf("epoch %d: %w", e.Number, err)
		}
	}
	if err := writeEarlyDates(ctx, tx, now, from, y.ID, accounts); err != nil {
		return fmt.Errorf("the early dates: %w", err)
	}
	office := schoolyear.Actor{UserID: accounts[Andrea.Persona], Roles: Andrea.Roles}
	children, err := schoolyear.Students(ctx, tx, y.ID, "")
	if err != nil {
		return err
	}
	var stay []schoolyear.Student // those who stay and are nobody a visitor signs in as or as whose parent
	for _, c := range children {
		if c.State == schoolyear.Stays && c.ClassID != "" && c.LastName != Mirjam.LastName {
			stay = append(stay, c)
		}
	}
	if len(stay) < 4 {
		return fmt.Errorf("only %d children stay", len(stay))
	}
	goes, repeats, open := true, stay[1].FromGrade, ""
	if _, err := schoolyear.SaveStudents(ctx, tx, now, office, y.ID, []schoolyear.Save{
		{StudentID: stay[0].StudentID, Choice: schoolyear.Choice{Goes: &goes}},
		{StudentID: stay[1].StudentID, Choice: schoolyear.Choice{Grade: &repeats}},
		{StudentID: stay[2].StudentID, Choice: schoolyear.Choice{ClassID: &open}},
	}); err != nil {
		return err
	}
	noa, err := people.AddStudent(ctx, tx, now, people.NewStudent{FirstName: "Noa", LastName: "Zimmerli", Locale: i18n.DeCH, CreatedBy: office.UserID, Waits: true})
	if err != nil {
		return err
	}
	if _, err = schoolyear.Enter(ctx, tx, now, office, schoolyear.Entry{StudentID: noa, FirstDay: from, Grade: 1, Source: schoolyear.Office}); err != nil {
		return err
	}
	if err := writeEarlyCoaches(ctx, tx, now, office, y.ID, stay[3:], accounts); err != nil {
		return fmt.Errorf("the early coaches: %w", err)
	}
	return nil
}

// writeEarlyCoaches gives the assignment to the coaches to the team (issue #525): a coach wrote back about a child, and another child came to Lukas Meier
// afterwards, so the notice about it waits for the school admin. Lukas has not confirmed yet.
func writeEarlyCoaches(ctx context.Context, tx pgx.Tx, now time.Time, office schoolyear.Actor, year string, stay []schoolyear.Student, accounts map[string]string) error {
	if err := yearparts.Release(ctx, tx, now, year, yearparts.Coaches, lists.EarlyCoaches(), command.Today(now).AddDate(0, 0, 14)); err != nil {
		return err
	}
	lukas := accounts[Lukas.Persona]
	others := slices.DeleteFunc(slices.Clone(stay), func(s schoolyear.Student) bool { return s.CoachID == "" || s.CoachID == lukas })
	if len(others) < 2 {
		return fmt.Errorf("only %d children have another coach", len(others))
	}
	about := others[1]
	if _, err := tx.Exec(ctx, `
		INSERT INTO year_part_feedback (academic_year_id, part, user_id, entry_id, student_id, about, text, written_at) VALUES ($1::uuid, 'COACHES', $2::uuid, $3::uuid, $3::uuid, $4, $5, $6)`,
		year, about.CoachID, about.StudentID, about.FirstName+" "+string([]rune(about.LastName)[:1])+".", "Das passt gut, ich kenne die Familie schon.", now.Add(-time.Hour)); err != nil {
		return err
	}
	_, err := schoolyear.SaveStudents(ctx, tx, now, office, year, []schoolyear.Save{{StudentID: others[0].StudentID, Choice: schoolyear.Choice{CoachID: &lukas}}})
	return err
}
