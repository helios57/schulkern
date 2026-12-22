package evaluation

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// How the modules of a level's students are evaluated (slice 2F.12; REQ-CUST-ACAD-051): a level without a row has completion sheets.
const (
	ModeSheet    = "COMPLETION_SHEET"
	ModeFeedback = "FEEDBACK"
	// ModeYearReport is the feedback plus the year summary that the *Jahresbericht* prints (REQ-CUST-ACAD-052).
	ModeYearReport = "FEEDBACK_YEAR_REPORT"
)

// Modes is the evaluation of students in an epoch by their ID; a student who is missing has completion sheets.
type Modes map[string]string

// Of is the evaluation of a student.
func (m Modes) Of(student string) string {
	if mode, ok := m[student]; ok {
		return mode
	}
	return ModeSheet
}

// Feedback tells whether the student gets an offering feedback instead of a completion sheet.
func (m Modes) Feedback(student string) bool { return m.Of(student) != ModeSheet }

// levelModes reads the evaluation of every level that has one of its own.
func levelModes(ctx context.Context, db catalog.DB) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT level_id::text, mode FROM level_evaluations`)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var level, mode string
	_, err = pgx.ForEachRow(rows, []any{&level, &mode}, func() error {
		out[level] = mode
		return nil
	})
	return out, err
}

// ModesIn reads the evaluation of students in an epoch: that of the level each has in the epoch, on today while the epoch runs, else on
// its nearest day (people.ReadStudentLevel, the one reading of a student's level: set by hand, else her grade's). The setting is read
// when it is used, so a change holds for every epoch at once.
func ModesIn(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch, students ...string) (Modes, error) {
	return modesOn(ctx, db, within(catalog.Day(now), e.First, e.Last), catalog.Day(now), students...)
}

// within is the day nearest to `day` from first to last.
func within(day, first, last time.Time) time.Time {
	switch {
	case day.Before(first):
		return first
	case day.After(last):
		return last
	}
	return day
}

// modesOn reads the evaluation of students on a day; one who is not enrolled that day has that of her level of today.
func modesOn(ctx context.Context, db catalog.DB, day, today time.Time, students ...string) (Modes, error) {
	levels, err := levelModes(ctx, db)
	if err != nil || len(levels) == 0 {
		return nil, err // every level has completion sheets
	}
	out := Modes{}
	for _, s := range students {
		if _, ok := out[s]; ok {
			continue
		}
		level, err := people.ReadStudentLevel(ctx, db, day, s)
		if err == nil && level == nil && !day.Equal(today) {
			level, err = people.ReadStudentLevel(ctx, db, today, s)
		}
		if err != nil {
			return nil, err
		}
		out[s] = ModeSheet
		if level != nil && levels[level.LevelID] != "" {
			out[s] = levels[level.LevelID]
		}
	}
	return out, nil
}
