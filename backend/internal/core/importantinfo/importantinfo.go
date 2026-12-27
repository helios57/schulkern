// Package importantinfo is what is important to know about a child (*Wichtige Infos*, REQ-CUST-GOV-070; ADR-24): one free text per child, entered
// once. It lies in core, so every list that needs it reads this one place without importing the feature health, whose pages keep it. The text is the
// health tier: sealed with internal/crypto, opened only for the answer to somebody who may read it, and whoever opens it appends the entries of
// the access log with Record in the same transaction. Whether it may stand on a list that is hung up is a consent of the guardians
// (consent.EmergencyList).
package importantinfo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/alerts"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// The names of the fields: the AAD of the sealed value (student_id ":" name) and what an entry of the access log says.
const (
	Field       = "important_info"
	ReportField = "important_info_report"
)

// MaxText is the longest text, in characters: a few lines of a list on the wall.
const MaxText = 500

// ErrStale is a change of a text or a report that is another one than the caller saw.
var ErrStale = errors.New("importantinfo: changed meanwhile")

// ErrUnreadable is a change of a text that does not open now: it would be lost, although its key may come back.
var ErrUnreadable = errors.New("importantinfo: the text does not open")

// Text is a sealed text after opening it.
type Text struct {
	Value string
	// Stored: there is a text, also when it does not open.
	Stored bool
	// Failure says why it did not open: crypto.ErrOpen, crypto.ErrKeyUnavailable or crypto.ErrGivenUp.
	Failure error
}

// Unreadable: there is a text that does not open now and that nobody gave up, so nothing may take its place.
func (t Text) Unreadable() bool { return t.Failure != nil && !errors.Is(t.Failure, crypto.ErrGivenUp) }

func open(keys *crypto.Keys, sealed []byte, studentID, field string) Text {
	if sealed == nil {
		return Text{}
	}
	plain, err := keys.Open(sealed, crypto.AAD(studentID, field))
	return Text{Value: string(plain), Stored: true, Failure: err}
}

func seal(keys *crypto.Keys, studentID, field, text string) ([]byte, error) {
	if text == "" {
		return nil, nil
	}
	return keys.Seal([]byte(text), crypto.AAD(studentID, field))
}

// Info is what holds about a child.
type Info struct {
	Text
	// Version is 0 while nobody has written any.
	Version int64
	// OnList: the guardians agree that the text stands on a list that is hung up.
	OnList bool
	At     time.Time
	By     string
}

// OfEach returns the information of the children, by ID; one without any is not in it.
func OfEach(ctx context.Context, db people.Querier, keys *crypto.Keys, studentIDs []string) (map[string]Info, error) {
	rows, err := db.Query(ctx, `
		SELECT i.student_id::text, i.text_sealed, i.row_version, i.updated_at, coalesce(u.first_name || ' ' || u.last_name, ''),
		       EXISTS (SELECT 1 FROM consents k WHERE k.student_id = i.student_id AND k.purpose = $2 AND k.revoked_at IS NULL)
		FROM student_important_infos i LEFT JOIN users u ON u.user_id = i.updated_by WHERE i.student_id = ANY($1::uuid[])`, studentIDs, string(consent.EmergencyList))
	if err != nil {
		return nil, fmt.Errorf("importantinfo: reading: %w", err)
	}
	out := map[string]Info{}
	var id string
	var sealed []byte
	var x Info
	if _, err := pgx.ForEachRow(rows, []any{&id, &sealed, &x.Version, &x.At, &x.By, &x.OnList}, func() error {
		x.Text = open(keys, sealed, id, Field)
		out[id] = x
		return nil
	}); err != nil {
		return nil, fmt.Errorf("importantinfo: reading: %w", err)
	}
	return out, nil
}

// Of is OfEach for one child.
func Of(ctx context.Context, db people.Querier, keys *crypto.Keys, studentID string) (Info, error) {
	all, err := OfEach(ctx, db, keys, []string{studentID})
	for _, x := range all { // at most one, by the ID as the database spells it
		return x, err
	}
	return Info{}, err
}

// StaffReads is the role in which a member of the staff reads and writes the text of a child, "" for none: the office, and the coach, and her deputy during
// her days (head of the partner school, 2026-12-25; PROFILES §3). Between two school years the coach of the child's last day counts. Whoever is a guardian of
// the child, or is kept from her by a restriction, is nothing more than that, whatever she is at the school (people.OwnChildren).
func StaffReads(ctx context.Context, db people.Querier, now time.Time, userID string, as authz.Role, studentID string) (authz.Role, error) {
	all, err := StaffReadsEach(ctx, db, now, userID, as, studentID)
	return all[studentID], err
}

// StaffReadsEach is StaffReads for several children at once, by child; one she does not read is missing.
func StaffReadsEach(ctx context.Context, db people.Querier, now time.Time, userID string, as authz.Role, students ...string) (map[string]authz.Role, error) {
	out := map[string]authz.Role{}
	if len(students) == 0 || as&(authz.Office|authz.RoleTeacher) == 0 {
		return out, nil
	}
	today := duty.DayOf(now)
	own, err := people.OwnChildren(ctx, db, today, userID)
	if err != nil {
		return nil, err
	}
	if office := as & authz.Office; office != 0 {
		role := authz.RoleSecretary
		if office.Has(authz.RoleSchoolAdmin) {
			role = authz.RoleSchoolAdmin
		}
		rows, err := db.Query(ctx, `SELECT student_id::text FROM students WHERE student_id = ANY($1::uuid[])`, students)
		if err != nil {
			return nil, err
		}
		there, err := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, id := range there {
			if !own[id] {
				out[id] = role
			}
		}
		return out, err
	}
	here, _, err := attending.At(ctx, db, today, students...)
	if err != nil {
		return nil, err
	}
	on := map[time.Time][]string{}
	for id, day := range here {
		if !own[id] {
			on[day] = append(on[day], id)
		}
	}
	for day, ids := range on {
		rel, err := people.CoachRelationsAt(ctx, db, day, today, userID, ids...)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if rel.Coachees[id] {
				out[id] = authz.RoleTeacher
			}
		}
	}
	return out, nil
}

// Record appends to the access log what was read of the texts, by child: one entry of e for each that opened, and one for each that did not, with the
// alarm for the operator (none for a value she gave up herself). Call it last, like accesslog.Append.
func Record(ctx context.Context, tx pgx.Tx, log *slog.Logger, e accesslog.Entry, field string, read map[string]Text) error {
	for _, id := range slices.Sorted(maps.Keys(read)) {
		t := read[id]
		if !t.Stored {
			continue
		}
		e.Student, e.Fields = id, []string{field}
		entry := e
		if t.Failure != nil {
			entry.Action = accesslog.Failed
		}
		no, err := accesslog.Append(ctx, tx, entry)
		if err != nil {
			return err
		}
		if t.Failure == nil || errors.Is(t.Failure, crypto.ErrGivenUp) {
			continue
		}
		kind := alerts.AADFailure
		if errors.Is(t.Failure, crypto.ErrKeyUnavailable) {
			kind = alerts.KeyUnavailable
		}
		log.Error("importantinfo: a stored value does not open", "class", string(kind), "entry", no)
		if err := alerts.Raise(ctx, tx, e.At, alerts.Alarm{Kind: kind, Entry: no}); err != nil {
			return err
		}
	}
	return nil
}

// Save writes the text of a child ("" removes it) over the version the caller saw and returns the new one; the same text again changes nothing and
// returns false. The caller holds the student's row (people.LockStudents).
func Save(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, studentID, userID string, version int64, text string) (int64, bool, error) {
	was, err := Of(ctx, tx, keys, studentID)
	if err != nil {
		return 0, false, err
	}
	if was.Version != version {
		return 0, false, ErrStale
	}
	if was.Unreadable() {
		return 0, false, ErrUnreadable
	}
	if was.Failure == nil && was.Value == text {
		return version, false, nil
	}
	sealed, err := seal(keys, studentID, Field, text)
	if err != nil {
		return 0, false, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO student_important_infos (student_id, text_sealed, updated_by, updated_at) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4)
		ON CONFLICT (student_id) DO UPDATE SET text_sealed = EXCLUDED.text_sealed, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at,
			row_version = student_important_infos.row_version + 1 RETURNING row_version`, studentID, sealed, userID, now).Scan(&version)
	if err != nil {
		return 0, false, fmt.Errorf("importantinfo: writing: %w", err)
	}
	return version, true, nil
}

// Report is how a guardian says that the text should read.
type Report struct {
	Text
	// Version is 0 for no report.
	Version int64
	At      time.Time
	// ByID is the account of By.
	By, ByID string
}

// ReportOf returns the open report of a child.
func ReportOf(ctx context.Context, db people.Querier, keys *crypto.Keys, studentID string) (Report, error) {
	var r Report
	var sealed []byte
	err := db.QueryRow(ctx, `
		SELECT r.text_sealed, r.row_version, r.reported_at, coalesce(u.first_name || ' ' || u.last_name, ''), coalesce(u.user_id::text, '')
		FROM student_important_info_reports r LEFT JOIN users u ON u.user_id = r.reported_by WHERE r.student_id = $1::uuid`, studentID).
		Scan(&sealed, &r.Version, &r.At, &r.By, &r.ByID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, nil
	}
	if err != nil {
		return Report{}, fmt.Errorf("importantinfo: reading a report: %w", err)
	}
	r.Text = open(keys, sealed, studentID, ReportField)
	return r, nil
}

// SaveReport writes the report of a guardian in the place of an open one. The caller holds the student's row.
func SaveReport(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, studentID, userID, text string) error {
	sealed, err := seal(keys, studentID, ReportField, text)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO student_important_info_reports (student_id, text_sealed, reported_by, reported_at) VALUES ($1::uuid, $2, $3::uuid, $4)
		ON CONFLICT (student_id) DO UPDATE SET text_sealed = EXCLUDED.text_sealed, reported_by = EXCLUDED.reported_by, reported_at = EXCLUDED.reported_at,
			row_version = DEFAULT`, studentID, sealed, userID, now); err != nil {
		return fmt.Errorf("importantinfo: writing a report: %w", err)
	}
	return nil
}

// DropReport deletes the open report of a child and says whether there was one.
func DropReport(ctx context.Context, tx pgx.Tx, studentID string) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM student_important_info_reports WHERE student_id = $1::uuid`, studentID)
	if err != nil {
		return false, fmt.Errorf("importantinfo: deleting a report: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
