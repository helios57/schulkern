package offerings

// The week programme of an offering (*Wochenprogramm*, slice 2A.10; REQ-CUST-ACAD-030; UJ-14.S24,
// E16, E19, E20; DATA-MODEL §4): one entry per school week of the epoch (each calendar week that
// overlaps its date range) with five optional texts of at most 200 characters. It is saved in every
// state, also with enrolments, and tells nobody (the live event OfferingChanged only).

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// MaxWeekText is the longest text of a cell of the week programme.
const MaxWeekText = 200

// epochWeek is a school week of an epoch: its Monday and whether it overlaps the closing week.
type epochWeek struct {
	start   time.Time
	closing bool
}

// weeksOf lists the school weeks of an epoch by their Monday; empty for no such epoch.
func weeksOf(ctx context.Context, db querier, epochID string) ([]epochWeek, error) {
	rows, err := db.Query(ctx, `
		SELECT d::date, e.closing_week && daterange(d::date, d::date + 7)
		FROM epochs e,
		     generate_series(date_trunc('week', lower(e.active_period)::timestamp), (upper(e.active_period) - 1)::timestamp, interval '7 days') d
		WHERE e.epoch_id = $1::uuid ORDER BY d`, epochID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (epochWeek, error) {
		var w epochWeek
		return w, r.Scan(&w.start, &w.closing)
	})
}

// programme is the week programme of an offering as of today (a Zurich calendar day, UTC midnight).
func programme(ctx context.Context, db querier, offeringID, epochID string, today time.Time) ([]*epochsv1.ProgrammeWeek, error) {
	weeks, err := weeksOf(ctx, db, epochID)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT to_char(week_start, 'YYYY-MM-DD'), topic, input, tasks, hand_in, time_needed
		FROM offering_weeks WHERE offering_id = $1::uuid`, offeringID)
	if err != nil {
		return nil, err
	}
	type stored struct {
		start string
		texts *epochsv1.WeekTexts
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (stored, error) {
		s := stored{texts: &epochsv1.WeekTexts{}}
		t := s.texts
		return s, r.Scan(&s.start, &t.Topic, &t.Input, &t.Tasks, &t.HandIn, &t.TimeNeeded)
	})
	if err != nil {
		return nil, err
	}
	texts := map[string]*epochsv1.WeekTexts{}
	for _, s := range all {
		texts[s.start] = s.texts
	}
	out := make([]*epochsv1.ProgrammeWeek, 0, len(weeks))
	for i, w := range weeks {
		key := w.start.Format(time.DateOnly)
		t := texts[key]
		if t == nil {
			t = &epochsv1.WeekTexts{}
		}
		out = append(out, &epochsv1.ProgrammeWeek{
			WeekStart: key, WeekEnd: w.start.AddDate(0, 0, 4).Format(time.DateOnly), Position: int32(i + 1), Closing: w.closing,
			Current: !today.Before(w.start) && today.Before(w.start.AddDate(0, 0, 7)), Texts: t,
		})
	}
	return out, nil
}

// Programme is the week programme of an offering as of a Zurich calendar day, for the offering page of
// a student (slice 2B.3): every school week of the epoch with its texts, empty ones too.
func Programme(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, offeringID, epochID string, today time.Time) ([]*epochsv1.ProgrammeWeek, error) {
	return programme(ctx, db, offeringID, epochID, today)
}

// GetWeekProgramme returns the week programme of an offering the caller may see.
func (s *Service) GetWeekProgramme(ctx context.Context, req *epochsv1.GetWeekProgrammeRequest) (*epochsv1.GetWeekProgrammeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	r, err := one(ctx, s.pool, p, s.clock.Now(), req.GetOfferingId())
	if err == nil {
		_, err = s.seesGrid(ctx, p, r)
	}
	if err != nil {
		return nil, s.done("reading an offering", err)
	}
	weeks, err := programme(ctx, s.pool, r.offering.Id, r.offering.Fields.EpochId, catalog.Day(s.clock.Now()))
	if err != nil {
		return nil, s.done("reading the week programme", err)
	}
	return &epochsv1.GetWeekProgrammeResponse{Weeks: weeks}, nil
}

// cells names the texts of a week by their field names, in the order of the form.
func cells(t *epochsv1.WeekTexts) [5]struct{ name, text string } {
	return [5]struct{ name, text string }{
		{"topic", t.GetTopic()}, {"input", t.GetInput()}, {"tasks", t.GetTasks()}, {"hand_in", t.GetHandIn()}, {"time_needed", t.GetTimeNeeded()},
	}
}

// SaveWeekProgramme replaces the week programme of an offering.
func (s *Service) SaveWeekProgramme(ctx context.Context, req *epochsv1.SaveWeekProgrammeRequest) (*epochsv1.SaveWeekProgrammeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SaveWeekProgrammeResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveWeekProgramme", out, func(tx pgx.Tx, now time.Time) error {
		r, err := lockFor(ctx, tx, p, now, req.GetOfferingId())
		if err != nil {
			return err
		}
		weeks, err := weeksOf(ctx, tx, r.offering.Fields.EpochId)
		if err != nil {
			return err
		}
		position := map[string]int{}
		for i, w := range weeks {
			position[w.start.Format(time.DateOnly)] = i + 1
		}
		seen := map[string]bool{}
		type row struct {
			start string
			t     [5]string
		}
		var keep []row
		for _, w := range req.GetWeeks() {
			pos, ok := position[w.GetWeekStart()]
			if !ok || seen[w.GetWeekStart()] {
				return status.Error(codes.InvalidArgument, "week")
			}
			seen[w.GetWeekStart()] = true
			var rw row
			rw.start = w.GetWeekStart()
			empty := true
			for i, c := range cells(w.GetTexts()) {
				text := strings.TrimSpace(c.text)
				if utf8.RuneCountInString(text) > MaxWeekText {
					return status.Error(codes.InvalidArgument, "week:"+strconv.Itoa(pos)+":"+c.name)
				}
				rw.t[i] = text
				empty = empty && text == ""
			}
			if !empty {
				keep = append(keep, rw)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM offering_weeks WHERE offering_id = $1::uuid`, r.offering.Id); err != nil {
			return err
		}
		for _, k := range keep {
			if _, err := tx.Exec(ctx, `
				INSERT INTO offering_weeks (offering_id, week_start, topic, input, tasks, hand_in, time_needed)
				VALUES ($1::uuid, $2::date, $3, $4, $5, $6, $7)`, r.offering.Id, k.start, k.t[0], k.t[1], k.t[2], k.t[3], k.t[4]); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE module_offerings SET updated_at = $2, row_version = row_version + 1 WHERE offering_id = $1::uuid`,
			r.offering.Id, now); err != nil {
			return err
		}
		if r, err = one(ctx, tx, p, now, r.offering.Id); err != nil {
			return err
		}
		if out.Weeks, err = programme(ctx, tx, r.offering.Id, r.offering.Fields.EpochId, catalog.Day(now)); err != nil {
			return err
		}
		return changed(ctx, tx, now, p.UserID, r.offering)
	})
	if err != nil {
		return nil, s.done("saving the week programme", err)
	}
	return out, nil
}

// copyWeeks copies the week programme of an offering by position into the copy in another epoch; the
// weeks beyond the target epoch's weeks are returned, not copied (UJ-14.E16). It returns the number
// of weeks of the target epoch.
func copyWeeks(ctx context.Context, tx pgx.Tx, offeringID, epochID, copyID string) ([]*epochsv1.DroppedWeek, int, error) {
	var sourceEpoch string
	if err := tx.QueryRow(ctx, `SELECT epoch_id::text FROM module_offerings WHERE offering_id = $1::uuid`, offeringID).Scan(&sourceEpoch); err != nil {
		return nil, 0, err
	}
	source, err := weeksOf(ctx, tx, sourceEpoch)
	if err != nil {
		return nil, 0, err
	}
	target, err := weeksOf(ctx, tx, epochID)
	if err != nil {
		return nil, 0, err
	}
	stored, err := programme(ctx, tx, offeringID, sourceEpoch, time.Time{})
	if err != nil {
		return nil, 0, err
	}
	var dropped []*epochsv1.DroppedWeek
	for i, w := range stored {
		t := w.Texts
		if t.Topic == "" && t.Input == "" && t.Tasks == "" && t.HandIn == "" && t.TimeNeeded == "" {
			continue
		}
		if i >= len(target) || i >= len(source) {
			dropped = append(dropped, &epochsv1.DroppedWeek{Position: w.Position, Topic: t.Topic})
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO offering_weeks (offering_id, week_start, topic, input, tasks, hand_in, time_needed)
			VALUES ($1::uuid, $2::date, $3, $4, $5, $6, $7)`, copyID, target[i].start, t.Topic, t.Input, t.Tasks, t.HandIn, t.TimeNeeded); err != nil {
			return nil, 0, err
		}
	}
	return dropped, len(target), nil
}

// SchoolWeeks lists the Mondays of the school weeks of an epoch (slice 2E.5: the columns of the control sheet).
func SchoolWeeks(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, epochID string) ([]time.Time, error) {
	weeks, err := weeksOf(ctx, db, epochID)
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, len(weeks))
	for i, w := range weeks {
		out[i] = w.start
	}
	return out, nil
}
