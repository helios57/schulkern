package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// writeNextYear creates the school year after the one of now, in preparation (slice 11A.2a, UJ-07.S3), the way the school admin does: with its
// holidays and epochs, its classes copied and the proposal for every child, with a few choices by hand and a child who enters. Nothing in it is
// released, so the demo shows the preparation to the office alone, but its dates, which the team has early (writeEarlyDates). A child who changes the level gets another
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
	goes, repeats, open, coach := true, stay[1].FromGrade, "", accounts[Lukas.Persona]
	if _, err := schoolyear.SaveStudents(ctx, tx, now, office, y.ID, []schoolyear.Save{
		{StudentID: stay[0].StudentID, Choice: schoolyear.Choice{Goes: &goes}},
		{StudentID: stay[1].StudentID, Choice: schoolyear.Choice{Grade: &repeats}},
		{StudentID: stay[2].StudentID, Choice: schoolyear.Choice{ClassID: &open}},
		{StudentID: stay[3].StudentID, Choice: schoolyear.Choice{CoachID: &coach}},
	}); err != nil {
		return err
	}
	noa, err := people.AddStudent(ctx, tx, now, people.NewStudent{FirstName: "Noa", LastName: "Zimmerli", Locale: i18n.DeCH, CreatedBy: office.UserID, Waits: true})
	if err != nil {
		return err
	}
	_, err = schoolyear.Enter(ctx, tx, now, office, schoolyear.Entry{StudentID: noa, FirstDay: from, Grade: 1, Source: schoolyear.Office})
	return err
}
