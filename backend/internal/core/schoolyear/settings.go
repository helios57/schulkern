package schoolyear

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
)

// What happens to a coach of her own when a child changes the level (Settings.CoachRule).
const (
	CoachStays = "KEEP"
	CoachOpen  = "OPEN"
)

// The limits of the settings.
const (
	MaxGrade       = 12
	MaxWaitMinutes = 24 * 60
)

// Settings are those of the preparation (REQ-CUST-GOV-063). They hold for the proposal at once, because it is computed at every read, and change nothing that
// stands by hand.
type Settings struct {
	LastGrade   int
	CoachRule   string
	CheckWeeks  bool
	WaitMinutes int
}

const readSettings = `SELECT last_grade::integer, coach_on_level_change, check_weeks, release_wait_minutes FROM school_settings`

// ReadSettings are the settings as they hold.
func ReadSettings(ctx context.Context, db Querier) (s Settings, err error) {
	return settingsOf(db.QueryRow(ctx, readSettings))
}

func settingsOf(row pgx.Row) (s Settings, err error) {
	if err := row.Scan(&s.LastGrade, &s.CoachRule, &s.CheckWeeks, &s.WaitMinutes); err != nil {
		return s, fmt.Errorf("schoolyear: reading the settings: %w", err)
	}
	return s, nil
}

// SaveSettings saves them with one audit row for each that changes; opened is what the form was opened with, ErrStale when another one holds since.
func SaveSettings(ctx context.Context, tx pgx.Tx, now time.Time, actor Actor, opened, s Settings) error {
	switch {
	case s.LastGrade < 0 || s.LastGrade > MaxGrade:
		return ErrInvalid{"last_grade"}
	case s.CoachRule != CoachStays && s.CoachRule != CoachOpen:
		return ErrInvalid{"coach_on_level_change"}
	case s.WaitMinutes < 0 || s.WaitMinutes > MaxWaitMinutes:
		return ErrInvalid{"release_wait_minutes"}
	}
	was, err := settingsOf(tx.QueryRow(ctx, readSettings+` FOR UPDATE`))
	if err != nil {
		return err
	}
	if was != opened {
		return ErrStale
	}
	if _, err := tx.Exec(ctx, `UPDATE school_settings SET last_grade = $1, coach_on_level_change = $2, check_weeks = $3, release_wait_minutes = $4`,
		s.LastGrade, s.CoachRule, s.CheckWeeks, s.WaitMinutes); err != nil {
		return fmt.Errorf("schoolyear: saving the settings: %w", err)
	}
	for _, x := range []struct{ field, before, after string }{
		{"year_last_grade", strconv.Itoa(was.LastGrade), strconv.Itoa(s.LastGrade)},
		{"year_coach_rule", was.CoachRule, s.CoachRule},
		{"year_check_weeks", strconv.FormatBool(was.CheckWeeks), strconv.FormatBool(s.CheckWeeks)},
		{"year_release_wait", strconv.Itoa(was.WaitMinutes), strconv.Itoa(s.WaitMinutes)},
	} {
		if x.before == x.after {
			continue
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: x.field, Before: x.before, After: x.after}); err != nil {
			return err
		}
	}
	return nil
}

// FinishingWith says for each last grade from 0 to MaxGrade how many of the children would finish the school. Whoever goes or stays by hand does so whatever
// the last grade is.
func FinishingWith(children []Child) [MaxGrade + 1]int {
	var out [MaxGrade + 1]int
	for _, c := range children {
		if c.FromClassID == "" || c.ByHand&HandGoes != 0 {
			continue
		}
		for last := 0; last <= min(c.FromGrade, MaxGrade); last++ {
			out[last]++
		}
	}
	return out
}

// PreparedYearOf is the name of the year in preparation when the person leads a class of it or has a child in it, by hand or from the current year; "" for
// neither. An exit hands over nothing of that year (UJ-07.E36).
func PreparedYearOf(ctx context.Context, db Querier, userID string) (string, error) {
	y, ok, err := InPreparation(ctx, db)
	if err != nil || !ok {
		return "", err
	}
	var named bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM classes WHERE academic_year_id = $1::uuid AND archived_at IS NULL AND class_teacher_user_id = $2::uuid)
		    OR EXISTS (SELECT 1 FROM year_student_choices WHERE academic_year_id = $1::uuid AND coach_user_id = $2::uuid)
		    OR EXISTS (SELECT 1 FROM year_enrolments($1::uuid, year_base_day($1::uuid)) WHERE own_coach = $2::uuid)`, y.ID, userID).Scan(&named); err != nil {
		return "", fmt.Errorf("schoolyear: reading who is named in the preparation: %w", err)
	}
	if !named {
		return "", nil
	}
	return y.Name, nil
}
