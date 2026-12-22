package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
)

// What a text about a child needs from her master data (slice 6B.2; REQ-CUST-GOV-046; UJ-02.S83, E95): the tick *Im Bericht Vorname statt
// sie/er* and the day she came to the school. Only the office and the child's coach learn of the tick; the audit row says only that
// it changed. Nothing is derived: an empty day is unknown, whatever her enrolments say.

// The fields as the audit trail, the roster and its report name them.
const (
	FieldReportFirstName = "report_first_name"
	FieldEnteredOn       = "entered_on"
)

// firstEntry is the earliest day a child of the school can have come (the CHECK of students.entered_on).
var firstEntry = time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC)

// ReportFacts are the two fields; EnteredOn is a day as YYYY-MM-DD, "" for unknown.
type ReportFacts struct {
	FirstName bool
	// Decided: somebody ticked or unticked FirstName; until then the roster may fill it.
	Decided   bool
	EnteredOn string
}

// ReportFactsChange is what somebody changes of them; nil leaves a field as it is, so two people who change different fields at once do
// not undo each other.
type ReportFactsChange struct {
	FirstName *bool
	EnteredOn *string // "" clears the day
}

// CheckEntry checks the day a child came to the school ("" is unknown): not after today and not before 1950.
func CheckEntry(day string, today time.Time) error {
	if day == "" {
		return nil
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil || d.Before(firstEntry) || d.Format(time.DateOnly) > today.Format(time.DateOnly) {
		return invalid(FieldEnteredOn)
	}
	return nil
}

func storedReportFacts(ctx context.Context, db rowReader, id string, lock bool) (ReportFacts, error) {
	var f ReportFacts
	update := ""
	if lock {
		update = " FOR NO KEY UPDATE"
	}
	err := db.QueryRow(ctx, `SELECT coalesce(report_first_name, false), report_first_name IS NOT NULL, coalesce(entered_on::text, '') FROM students WHERE student_id = $1::uuid`+update, id).
		Scan(&f.FirstName, &f.Decided, &f.EnteredOn)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReportFacts{}, ErrNotFound
	}
	if err != nil {
		return ReportFacts{}, fmt.Errorf("people: reading the facts for reports: %w", err)
	}
	return f, nil
}

func writeReportFacts(ctx context.Context, db DB, id string, f ReportFacts) error {
	if _, err := db.Exec(ctx, `UPDATE students SET report_first_name = CASE WHEN $4 THEN $2::boolean END, entered_on = NULLIF($3, '')::date WHERE student_id = $1::uuid`,
		id, f.FirstName, f.EnteredOn, f.Decided); err != nil {
		return fmt.Errorf("people: storing the facts for reports: %w", err)
	}
	return nil
}

// SetReportFacts stores the fields that are named, one audit row for each that changed; it reports whether anything did.
func SetReportFacts(ctx context.Context, db DB, now, today time.Time, actor Actor, id string, change ReportFactsChange) (bool, error) {
	if change.EnteredOn != nil {
		if err := CheckEntry(*change.EnteredOn, today); err != nil {
			return false, err
		}
	}
	if !isUUID(id) {
		return false, ErrNotFound
	}
	cur, err := storedReportFacts(ctx, db, id, true)
	if err != nil {
		return false, err
	}
	next := cur
	if change.FirstName != nil {
		next.FirstName, next.Decided = *change.FirstName, true
	}
	if change.EnteredOn != nil {
		next.EnteredOn = *change.EnteredOn
	}
	if cur == next {
		return false, nil
	}
	if err := writeReportFacts(ctx, db, id, next); err != nil {
		return false, err
	}
	entry := audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonUpdated, SubjectKind: audit.KindStudent, SubjectID: id}
	if cur.FirstName != next.FirstName {
		entry.Field, entry.After = FieldReportFirstName, AHVChanged
		if err := audit.Append(ctx, db, now, entry); err != nil {
			return false, err
		}
	}
	if cur.EnteredOn != next.EnteredOn {
		entry.Field, entry.Before, entry.After = FieldEnteredOn, cur.EnteredOn, next.EnteredOn
		if err := audit.Append(ctx, db, now, entry); err != nil {
			return false, err
		}
	}
	return cur.FirstName != next.FirstName || cur.EnteredOn != next.EnteredOn, nil
}

// FillReportFacts writes what a source holds into what is empty (the school's values win, also a tick somebody took away) and returns the filled fields; with
// write false it only says which it would fill (the dry run).
func FillReportFacts(ctx context.Context, db DB, id string, from ReportFacts, write bool) ([]string, error) {
	cur, err := storedReportFacts(ctx, db, id, write)
	if err != nil {
		return nil, err
	}
	var filled []string
	if from.FirstName && !cur.Decided {
		cur.FirstName, cur.Decided, filled = true, true, append(filled, FieldReportFirstName)
	}
	if from.EnteredOn != "" && cur.EnteredOn == "" {
		cur.EnteredOn, filled = from.EnteredOn, append(filled, FieldEnteredOn)
	}
	if !write || len(filled) == 0 {
		return filled, nil
	}
	return filled, writeReportFacts(ctx, db, id, cur)
}

// SetFirstNameForm sets the tick alone, as the child's coach does in the report: the office's pages and the open reports follow live,
// nobody is told.
func SetFirstNameForm(ctx context.Context, tx pgx.Tx, now, today time.Time, hooks *Hooks, actor Actor, id string, on bool) error {
	before, err := ReportTexts(ctx, tx, id)
	if err != nil {
		return err
	}
	changed, err := SetReportFacts(ctx, tx, now, today, actor, id, ReportFactsChange{FirstName: &on})
	if err != nil || !changed {
		return err
	}
	if err := touchStudent(ctx, tx, now, id); err != nil {
		return err
	}
	if err := changedPerson(ctx, tx, now, id); err != nil {
		return err
	}
	return hooks.ReportTextsChanged(ctx, tx, now, before)
}

// ReportText is what the texts about a child say of her: Form her name and how a text speaks of her, Days her birth and her first day.
type ReportText struct{ Form, Days string }

// ReportTexts reads it for the students given, for all when none is given.
func ReportTexts(ctx context.Context, db Querier, ids ...string) (map[string]ReportText, error) {
	if ids == nil {
		ids = []string{}
	}
	rows, err := db.Query(ctx, `
		SELECT student_id::text, concat_ws('|', first_name, last_name, coalesce(sex, ''), coalesce(report_first_name, false)),
		       concat_ws('|', coalesce(birth_date::text, ''), coalesce(entered_on::text, ''))
		FROM students WHERE cardinality($1::text[]) = 0 OR student_id::text = ANY($1::text[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("people: reading what reports say of the students: %w", err)
	}
	out := map[string]ReportText{}
	var id string
	var t ReportText
	if _, err := pgx.ForEachRow(rows, []any{&id, &t.Form, &t.Days}, func() error { out[id] = t; return nil }); err != nil {
		return nil, fmt.Errorf("people: reading what reports say of the students: %w", err)
	}
	return out, nil
}

// ReportFollower is a feature that writes texts about the students. It is told in the transaction of the change: form are the
// students whose name or form is another one, days those of whom only the day of birth or of entry is.
type ReportFollower func(ctx context.Context, tx pgx.Tx, now time.Time, form, days []string) error

// AddReportFollower registers a feature's ReportFollower.
func (h *Hooks) AddReportFollower(f ReportFollower) { h.reports = append(h.reports, f) }

// ReportTextsChanged tells the followers which of the students of before (ReportTexts, read before the writes of the transaction)
// changed. A student that is new since then has no text yet.
func (h *Hooks) ReportTextsChanged(ctx context.Context, tx pgx.Tx, now time.Time, before map[string]ReportText) error {
	if h == nil || len(h.reports) == 0 || len(before) == 0 {
		return nil
	}
	ids := make([]string, 0, len(before))
	for id := range before {
		ids = append(ids, id)
	}
	after, err := ReportTexts(ctx, tx, ids...)
	if err != nil {
		return err
	}
	var form, days []string
	for id, was := range before {
		switch is, ok := after[id]; {
		case !ok || is == was:
		case is.Form != was.Form:
			form = append(form, id)
		default:
			days = append(days, id)
		}
	}
	if len(form)+len(days) == 0 {
		return nil
	}
	slices.SortFunc(form, strings.Compare)
	slices.SortFunc(days, strings.Compare)
	for _, f := range h.reports {
		if err := f(ctx, tx, now, form, days); err != nil {
			return err
		}
	}
	return nil
}
