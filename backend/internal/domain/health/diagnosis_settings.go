package health

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// MaxRetentionYears is the longest time a school sets.
const MaxRetentionYears = 50

// readRetention reads how many years the diagnoses stay after a child left (0: nothing is deleted), and the version; lock holds the row until the commit.
func readRetention(ctx context.Context, tx pgx.Tx, lock bool) (years int32, version int64, err error) {
	sql := `SELECT coalesce(retention_years, 0), row_version FROM diagnosis_settings`
	if lock {
		sql += ` FOR UPDATE`
	}
	err = tx.QueryRow(ctx, sql).Scan(&years, &version)
	return years, version, err
}

// GetDiagnosisSettings reads the settings. See the contract in diagnoses.proto.
func (s *Diagnoses) GetDiagnosisSettings(ctx context.Context, _ *healthv1.GetDiagnosisSettingsRequest) (*healthv1.GetDiagnosisSettingsResponse, error) {
	out := &healthv1.GetDiagnosisSettingsResponse{}
	if err := s.access(ctx, func(tx pgx.Tx) (err error) {
		out.RetentionYears, out.RowVersion, err = readRetention(ctx, tx, false)
		return err
	}); err != nil {
		return nil, s.done("reading the settings of the diagnoses", err)
	}
	return out, nil
}

// SaveDiagnosisSettings changes them. See the contract in diagnoses.proto.
func (s *Diagnoses) SaveDiagnosisSettings(ctx context.Context, req *healthv1.SaveDiagnosisSettingsRequest) (*healthv1.SaveDiagnosisSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetRetentionYears() < 0 || req.GetRetentionYears() > MaxRetentionYears {
		return nil, invalid("retention_years")
	}
	out := &healthv1.SaveDiagnosisSettingsResponse{}
	return out, s.done("saving the settings of the diagnoses", s.command(ctx, p, req.GetIdempotencyKey(), "SaveDiagnosisSettings", out, noRights, func(tx pgx.Tx, now time.Time) error {
		was, version, err := readRetention(ctx, tx, true)
		if err != nil {
			return err
		}
		if version != req.GetRowVersion() {
			return status.Error(codes.Aborted, "stale")
		}
		if out.SavedAt = timestamppb.New(now); was == req.GetRetentionYears() {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE diagnosis_settings SET retention_years = NULLIF($1::int, 0), row_version = row_version + 1`, req.GetRetentionYears()); err != nil {
			return err
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.DiagnosisSettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "diagnosis_retention_years", Before: strconv.Itoa(int(was)), After: strconv.Itoa(int(req.GetRetentionYears()))})
	}))
}

// DiagnosisRetention deletes the text, the documents and the consent of the children who left longer ago than the school keeps them; without a time
// set nothing is deleted. It runs every night with Retention, whether the feature is on or off. One child is one transaction, so a run that is
// interrupted goes on the next night.
func DiagnosisRetention(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	fail := func(err error) error { return fmt.Errorf("health: retention of the diagnoses: %w", err) }
	var years int
	if err := pool.QueryRow(ctx, `SELECT coalesce(retention_years, 0) FROM diagnosis_settings`).Scan(&years); err != nil {
		return fail(err)
	}
	if years == 0 {
		return nil
	}
	// Only who has left for certain (attending.At): between two school years nothing runs out.
	_, left, err := attending.At(ctx, pool, duty.DayOf(now))
	if err != nil {
		return fail(err)
	}
	var due []string
	for id, last := range left {
		if !last.Last.AddDate(years, 0, 1).After(duty.DayOf(now)) {
			due = append(due, id)
		}
	}
	rows, err := pool.Query(ctx, `
		SELECT s.student_id::text FROM students s WHERE s.student_id = ANY($1::uuid[])
		  AND (EXISTS (SELECT 1 FROM student_diagnoses d WHERE d.student_id = s.student_id) OR EXISTS (SELECT 1 FROM student_documents f WHERE f.student_id = s.student_id AND f.shelf = $2)
		       OR EXISTS (SELECT 1 FROM consents k WHERE k.student_id = s.student_id AND k.purpose = $3))
		ORDER BY s.student_id`, due, string(ShelfDiagnoses), string(consent.DiagnosisTeam))
	if err != nil {
		return fail(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fail(err)
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
				return err
			}
			if err := forgetDiagnoses(ctx, tx, now, id); err != nil {
				return err
			}
			_, err := accesslog.Append(ctx, tx, accesslog.Entry{At: now, Role: "SYSTEM", Action: accesslog.Delete, Student: id, Fields: []string{FieldDiagnosis, fieldDocuments}, Purpose: purposeRetention})
			return err
		}); err != nil {
			return fail(err)
		}
	}
	return nil
}

// forgetDiagnoses deletes what the school knows about the diagnoses of a child.
func forgetDiagnoses(ctx context.Context, tx pgx.Tx, now time.Time, studentID string) error {
	if err := documents.Children.Clear(ctx, tx, now, ShelfDiagnoses, studentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM student_diagnoses WHERE student_id = $1::uuid`, studentID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM consents WHERE student_id = $1::uuid AND purpose = $2`, studentID, string(consent.DiagnosisTeam))
	return err
}

// SetDiagnosis writes the text about a child, for the fixtures and the demo (internal/seed). It is no access through the app and writes no entry.
func SetDiagnosis(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, now time.Time, studentID, userID, text string, handedIn bool) error {
	_, err := (&Service{keys: keys}).writeDiagnosis(ctx, tx, now, studentID, userID, text, handedIn)
	return err
}
