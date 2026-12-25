package schedules

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	schedulesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
)

// The limits of the school's rules (REQ-CUST-ACAD-003, REQ-CUST-GOV-040).
const (
	minHalfDays   = 1
	maxNoticeDays = 365
)

// rules are the school's rules for half-days. Each warns; none blocks (ADR-23).
type rules struct {
	minimum, notice int
	epochStart      bool
	// mandatory are the half-days of each level that has some, by the level's ID.
	mandatory map[string]halfdays.Mask
	version   int64
	// midday: the school's day has one.
	midday bool
}

// loadRules reads the rules; a decision holds them (lock), so a change of the settings waits until it is stored.
func loadRules(ctx context.Context, db Querier, lock bool) (rules, error) {
	r := rules{mandatory: map[string]halfdays.Mask{}}
	share := ""
	if lock {
		share = " FOR SHARE"
	}
	if err := db.QueryRow(ctx, `SELECT min_halfdays, notice_days, epoch_start_only, row_version FROM schedule_settings`+share).
		Scan(&r.minimum, &r.notice, &r.epochStart, &r.version); err != nil {
		return rules{}, err
	}
	parts, err := settings.ReadParts(ctx, db)
	if err != nil {
		return rules{}, err
	}
	r.midday = parts.HasMidday()
	rows, err := db.Query(ctx, `SELECT level_id::text, mandatory_mask::text FROM schedule_level_halfdays`)
	if err != nil {
		return rules{}, err
	}
	var id, mask string
	_, err = pgx.ForEachRow(rows, []any{&id, &mask}, func() error {
		m, err := halfdays.Parse(mask)
		r.mandatory[id] = m
		return err
	})
	return r, err
}

// proposal is a change of a student's half-days on the timetable of now.
type proposal struct {
	student string
	base    week
	wished  week
	from    time.Time
	// asked is the day the change was or is asked for: the notice period counts from it.
	asked time.Time
	// through: every week from the first day on becomes the wished one, also those decided for later and those of later enrolments (the form of the
	// families). keepMiddays: the wish says nothing about the middays, so each week keeps its own.
	through, keepMiddays bool
}

// weeks are the stretches of the timetable that the proposal touches.
func (p proposal) weeks(t timetable) []span {
	out := t.from(p.from)
	if p.through && len(out) > 0 {
		for _, e := range t.enrolments {
			if !e.from.Before(out[len(out)-1].to) {
				out = append(out, t.from(e.from)...)
			}
		}
	}
	return out
}

// over is what the proposal makes of a week.
func (p proposal) over(w week) week {
	switch {
	case !p.through:
		return delta(p.base, p.wished, w)
	case p.keepMiddays:
		return week{p.wished.mask, p.wished.mask.Keep(w.added)}
	}
	return p.wished
}

// judge computes what a proposal does: the pieces of the timetable under it and the preview with every rule it does not
// follow. problem is set when no enrolment holds the first day; there are no pieces then.
func (s *Service) judge(ctx context.Context, db Querier, set rules, t timetable, p proposal) ([]piece, *schedulesv1.SchedulePreview, error) {
	out := &schedulesv1.SchedulePreview{ScheduleVersion: t.version}
	e, ok := t.enrolment(p.from)
	if !ok {
		out.Problem = schedulesv1.ScheduleProblem_SCHEDULE_PROBLEM_NOT_ENROLLED
		if n := len(t.enrolments); n > 0 {
			e = t.enrolments[n-1]
		} else {
			return nil, out, nil
		}
	}
	out.EnrolledFrom, out.EnrolledThrough = dateProto(e.from), dateProto(e.to.AddDate(0, 0, -1))
	if !ok {
		return nil, out, nil
	}
	var pieces []piece
	low := -1
	var missing halfdays.Mask
	levelName := ""
	for _, sp := range p.weeks(t) {
		pc := piece{span: sp, after: p.over(sp.week)}
		if len(set.mandatory) > 0 {
			level, err := people.ReadStudentLevel(ctx, db, sp.from, p.student)
			if err != nil {
				return nil, nil, err
			}
			if level != nil {
				pc.mandatory = set.mandatory[level.LevelID]
				if gone := pc.mandatory &^ pc.after.mask; gone != 0 && missing == 0 {
					missing, levelName = gone, level.Name
				}
			}
		}
		if n := pc.after.mask.Len(); n < set.minimum && low < 0 {
			low = n
		}
		pieces = append(pieces, pc)
	}
	first := firstChange(pieces, set.midday)
	out.Before, out.After, out.ChangesFrom = first.mask.String(), first.after.mask.String(), dateProto(first.from)
	out.BeforeMiddays, out.AfterMiddays = first.added.String(), first.after.added.String()
	if low >= 0 {
		out.Warnings = append(out.Warnings, &schedulesv1.ScheduleWarning{Rule: schedulesv1.ScheduleRule_SCHEDULE_RULE_BELOW_MINIMUM,
			HalfDays: int32(low), Minimum: int32(set.minimum)})
	}
	if missing != 0 {
		out.Warnings = append(out.Warnings, &schedulesv1.ScheduleWarning{Rule: schedulesv1.ScheduleRule_SCHEDULE_RULE_MANDATORY_MISSING,
			Missing: missing.String(), LevelName: levelName})
	}
	// The day the notice period ends is in time: with 28 days, a request of the 1st holds from the 29th.
	if first := p.asked.AddDate(0, 0, set.notice); set.notice > 0 && p.from.Before(first) {
		out.Warnings = append(out.Warnings, &schedulesv1.ScheduleWarning{Rule: schedulesv1.ScheduleRule_SCHEDULE_RULE_NOTICE,
			NoticeDays: int32(set.notice), Earliest: dateProto(first)})
	}
	if set.epochStart {
		start, known, err := s.hooks.NextEpochStart(ctx, db, p.from)
		if err != nil {
			return nil, nil, err
		}
		if known && !start.Equal(p.from) {
			out.Warnings = append(out.Warnings, &schedulesv1.ScheduleWarning{Rule: schedulesv1.ScheduleRule_SCHEDULE_RULE_NOT_EPOCH_START, Earliest: dateProto(start)})
		}
	}
	return pieces, out, nil
}

// firstChange is the first piece whose week changes: another request may have brought the weeks before it already. Without any it is the first one.
// A midday that nobody sees changes nothing.
func firstChange(pieces []piece, midday bool) piece {
	for _, pc := range pieces {
		if pc.mask != pc.after.mask || (midday && pc.week != pc.after) {
			return pc
		}
	}
	return pieces[0]
}

// changeOf is the change of the pieces as the other features read it.
func changeOf(student string, pieces []piece) halfdays.Change {
	c := halfdays.Change{StudentID: student}
	for _, p := range pieces {
		c.Weeks = append(c.Weeks, halfdays.Week{From: p.from, To: p.to, Before: p.mask, After: p.after.mask,
			BeforeMiddays: p.mask.Middays(p.added), AfterMiddays: p.after.mask.Middays(p.after.added)})
	}
	return c
}

// effects adds what the other features say about the change to a preview, in the language of the reader.
func (s *Service) effects(ctx context.Context, db Querier, now time.Time, userID, student string, pieces []piece, out *schedulesv1.SchedulePreview) error {
	if len(pieces) == 0 {
		return nil
	}
	l, err := localeOf(ctx, db, userID)
	if err != nil {
		return err
	}
	c := changeOf(student, pieces)
	c.Locale, c.Reader = l, userID
	lines, err := s.hooks.HalfDayEffects(ctx, db, now, c)
	if err != nil {
		return err
	}
	for _, e := range lines {
		out.Effects = append(out.Effects, &schedulesv1.ScheduleEffect{Kind: e.Kind, Title: e.Title, Text: e.Text})
	}
	return nil
}
