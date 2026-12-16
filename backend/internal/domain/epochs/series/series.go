// Package series holds what an offering shows of its series (*Reihe*, slice 2D.22; REQ-CUST-ACAD-046; UJ-14.S28, UJ-15.S41;
// ADR-27, DATA-MODEL §4, offering_series): the offerings of one module in several epochs of one school year, at most one per
// epoch, linked so a student enrols in them in one action. A series changes no rule of an offering: each enrolment of it is
// made under the rules of its own epoch.
package series

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// AuditField is the field of the audit row of a series (action SETTINGS_CHANGED, subject the school, related the series): the
// epochs it holds before and after as "2–5" (the first and the last number), empty for none, with a "*" after them for a
// whole-year series (Describe).
const AuditField = "offering_series"

// Querier is what the reads need from the database: a pool or a transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Span is the text of the epochs of a series, "2–5" (first and last number); empty for none.
func Span(numbers []int32) string {
	if len(numbers) == 0 {
		return ""
	}
	lo, hi := numbers[0], numbers[0]
	for _, n := range numbers {
		lo, hi = min(lo, n), max(hi, n)
	}
	return fmt.Sprintf("%d–%d", lo, hi)
}

// Describe is Span with a trailing "*" for a whole-year series (*Nur für alle Epochen*, slice 2D.23): the text of the audit row.
func Describe(numbers []int32, whole bool) string {
	if whole && len(numbers) > 0 {
		return Span(numbers) + "*"
	}
	return Span(numbers)
}

// Viewer is who reads the series. With a student, a member shows only when she sees its offering (student_sees_offering on
// Today, "2026-08-20", the same rule as EnrolSeries); without one (staff, or a view that checks the grid itself) every
// released member that is not personal shows.
type Viewer struct {
	Student, Today string
	// Count asks for the number of students enrolled in a whole-year series, for the offerings the reader may edit (slice 2D.24).
	Count bool
}

// Fill sets the series of each offering that belongs to one (the offerings' series field): the epochs and offerings of the
// series that the viewer sees, which are its released offerings she may see and the offering itself. One read for all the
// offerings.
func Fill(ctx context.Context, db Querier, v Viewer, offerings ...*epochsv1.Offering) error {
	ids := make([]string, 0, len(offerings))
	byID := make(map[string][]*epochsv1.Offering, len(offerings))
	for _, o := range offerings {
		if o == nil || len(o.GetId()) != 36 { // a self module "self:…" is no offering
			continue
		}
		if _, ok := byID[o.Id]; !ok {
			ids = append(ids, o.Id)
		}
		byID[o.Id] = append(byID[o.Id], o)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := db.Query(ctx, `
		SELECT o.offering_id::text, s.series_id::text, s.whole_year,
		       array_agg(e.number::integer ORDER BY e.number), array_agg(m.offering_id::text ORDER BY e.number)
		FROM module_offerings o
		JOIN offering_series s ON s.series_id = o.series_id
		JOIN module_offerings m ON m.series_id = o.series_id AND (m.offering_id = o.offering_id
		     OR (m.status = 'RELEASED' AND m.personal_for_student_id IS NULL
		         AND ($2::text = '' OR student_sees_offering($2::text::uuid, m.offering_id, NULLIF($3::text, '')::date))))
		JOIN epochs e ON e.epoch_id = m.epoch_id
		WHERE o.offering_id = ANY($1::uuid[])
		GROUP BY o.offering_id, s.series_id, s.whole_year`, ids, v.Student, v.Today)
	if err != nil {
		return err
	}
	type found struct {
		offering, series string
		whole            bool
		epochs           []int32
		offerings        []string
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (f found, err error) {
		err = r.Scan(&f.offering, &f.series, &f.whole, &f.epochs, &f.offerings)
		return f, err
	})
	if err != nil {
		return err
	}
	// The number of students enrolled in a whole-year series is read for the people who edit it only (the hint of the form,
	// slice 2D.24): the families never get it.
	enrolled := map[string]int32{}
	if v.Count {
		var whole []string
		for _, f := range got {
			if !f.whole || slices.Contains(whole, f.series) {
				continue
			}
			for _, o := range byID[f.offering] {
				if o.Editable {
					whole = append(whole, f.series)
					break
				}
			}
		}
		if len(whole) > 0 {
			rows, err := db.Query(ctx, `
				SELECT o.series_id::text, count(DISTINCT pl.student_id)::integer
				FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id JOIN module_offerings o ON o.offering_id = en.offering_id
				WHERE o.series_id = ANY($1::uuid[]) AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
				AND coalesce((SELECT en2.status FROM enrolments en2 JOIN epoch_plans pl2 ON pl2.plan_id = en2.plan_id
					JOIN module_offerings o2 ON o2.offering_id = en2.offering_id JOIN epochs e2 ON e2.epoch_id = o2.epoch_id
					WHERE o2.series_id = o.series_id AND pl2.student_id = pl.student_id ORDER BY e2.number DESC LIMIT 1), '') NOT IN ('CANCELLED', 'REJECTED')
				GROUP BY o.series_id`, whole)
			if err != nil {
				return err
			}
			counted, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c struct {
				id string
				n  int32
			}, err error) {
				err = r.Scan(&c.id, &c.n)
				return c, err
			})
			if err != nil {
				return err
			}
			for _, c := range counted {
				enrolled[c.id] = c.n
			}
		}
	}
	for _, f := range got {
		for _, o := range byID[f.offering] {
			o.Series = &epochsv1.OfferingSeries{
				Id: f.series, FirstEpoch: f.epochs[0], LastEpoch: f.epochs[len(f.epochs)-1], WholeYear: f.whole,
				Epochs: f.epochs, OfferingIds: f.offerings,
			}
			if o.Editable {
				o.Series.EnrolledStudents = enrolled[f.series]
			}
		}
	}
	return nil
}
