package reports

import (
	"context"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Overview is the table of a student's yearly evaluation as the year report encloses it (REQ-CUST-ACAD-078; UJ-02.S98): the epochs that have begun with
// the modules that count, whatever her level shows besides, and the explanation of the school; whole: with its figures, epochs and sums by subject. nil when no epoch of the year has completion sheets for her.
func Overview(ctx context.Context, db catalog.DB, now time.Time, lang i18n.Locale, student, year string, whole bool) (*people.YearOverview, error) {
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
	r := &epochsv1.YearReport{Epochs: y.epochs, Figures: y.figures, Complete: yearComplete(now, epochs), Subjects: bySubject(y.all)}
	if r.Explanation, err = catalog.Explanation(ctx, db, lang); err != nil {
		return nil, err
	}
	if whole {
		of, _, err := catalog.YearByID(ctx, db, year)
		if err != nil {
			return nil, err
		}
		r.YearFirst, r.YearLast = catalog.DateProto(of.First), catalog.DateProto(of.Last)
	}
	return printouts.Context{Locale: lang}.Overview(r, whole), nil
}
