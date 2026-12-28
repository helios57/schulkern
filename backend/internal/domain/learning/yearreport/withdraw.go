package yearreport

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// An earlier version that a correction takes back from the family (YEAR-REPORT §6; REQ-CUST-ACAD-075; UJ-02.S129, E114). It is chosen while the correction is
// open and happens with its finish. From then on version.readable says no, whatever the family asks for; the school leadership reads the version.

var errNothingToWithdraw = status.Error(codes.FailedPrecondition, "nothing_to_withdraw")

// SetYearReportWithdrawal chooses whether the open correction takes the earlier version back.
func (s *Reports) SetYearReportWithdrawal(ctx context.Context, req *learningv1.SetYearReportWithdrawalRequest) (*learningv1.SetYearReportWithdrawalResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &learningv1.SetYearReportWithdrawalResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetYearReportWithdrawal", out, func(db pgx.Tx, now time.Time) error {
		open := func() (*view, error) {
			v, err := s.open(ctx, db, p, now, req.GetStudentId(), req.GetAcademicYearId())
			switch {
			case err != nil:
				return nil, err
			case !v.rights.coach:
				return nil, errDenied
			case !v.child.report.correcting():
				return nil, status.Error(codes.FailedPrecondition, "not_correcting")
			case req.GetWithdrawsEarlier() && familyReads(v.child.report.versions, dayOf(now)) == 0:
				return nil, errNothingToWithdraw
			}
			return v, nil
		}
		v, err := open()
		if err != nil {
			return err
		}
		reportID, err := lockReport(ctx, db, now, v.child.id, v.year.id, v.template.id)
		if err != nil {
			return err
		}
		if v, err = open(); err != nil || v.child.report.withdraws == req.GetWithdrawsEarlier() {
			return err
		}
		if _, err := db.Exec(ctx, `UPDATE year_reports SET withdraws_earlier = $2 WHERE report_id = $1::uuid`, reportID, req.GetWithdrawsEarlier()); err != nil {
			return err
		}
		return s.touched(ctx, db, now, reportID, v)
	})
	if err != nil {
		return nil, s.done("choosing a withdrawal", err)
	}
	return out, nil
}

// withdraw takes every version before the one just finished back that the family could read, and tells its open pages.
func withdraw(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, v *view, reportID string, finished int) error {
	rows, err := tx.Query(ctx, `
		UPDATE year_report_versions SET withdrawn_at = $2, withdrawn_by = $3::uuid
		WHERE report_id = $1::uuid AND version < $4 AND visible_from IS NOT NULL AND withdrawn_at IS NULL RETURNING version`, reportID, now, p.UserID, finished)
	if err != nil {
		return err
	}
	numbers, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return err
	}
	slices.Sort(numbers)
	for _, n := range numbers {
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.YearReportWithdrawn, SubjectKind: audit.KindStudent,
			SubjectID: v.child.id, RelatedID: v.year.id, Field: "year_report", After: versionWords(v.year.name, n)}); err != nil {
			return err
		}
	}
	// Whoever reads it for information only is told nothing, but her open page lets go of it like every other.
	rows, err = tx.Query(ctx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view OR sg.info_only) AND g.user_id IS NOT NULL
		UNION SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL ORDER BY 1`, v.child.id, iso(dayOf(now)))
	if err != nil {
		return err
	}
	scopes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var id string
		err := row.Scan(&id)
		return events.UserScope(id), err
	})
	if err != nil || len(scopes) == 0 {
		return err
	}
	payload, err := proto.Marshal(&learningv1.YearReportChanged{StudentId: v.child.id, AcademicYearId: v.year.id})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventReport, EntityID: v.child.id, RowVersion: v.child.report.version, Payload: payload})
}

// withdrawnProto are the versions that were taken back, the last one first; only the school leadership opens them.
func withdrawnProto(all []version, admin bool) []*learningv1.YearReportVersion {
	var out []*learningv1.YearReportVersion
	for _, x := range slices.Backward(all) {
		if x.withdrawn == nil {
			continue
		}
		o := versionProto(x, all, true)
		o.WithdrawnAt, o.WithdrawnByName, o.Opens = stamp(*x.withdrawn), x.withdrawnBy, admin
		out = append(out, o)
	}
	return out
}
