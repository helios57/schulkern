package reports

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Overview is the table of a student's yearly evaluation as the year report encloses it (REQ-CUST-ACAD-078; UJ-02.S98): the epochs that have begun with
// the modules that count, whatever her level shows besides. nil when no epoch of the year has completion sheets for her.
func Overview(ctx context.Context, db catalog.DB, now time.Time, lang i18n.Locale, student, year string) (*people.YearOverview, error) {
	epochs, err := catalog.List(ctx, db, year)
	if err != nil || len(epochs) == 0 {
		return nil, err
	}
	f, err := load(ctx, db, now, epochs, []string{student})
	if err != nil {
		return nil, err
	}
	y := f.yearOf(student, epochs)
	if !y.reported {
		return nil, nil
	}
	for i, e := range epochs {
		for _, m := range f.counted(slot{student, e.ID}) {
			y.epochs[i].Modules = append(y.epochs[i].Modules, m.proto())
		}
	}
	return printouts.Context{Locale: lang}.Overview(y.epochs, y.figures, yearComplete(now, epochs)), nil
}
