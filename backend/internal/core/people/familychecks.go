package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What finance looks at after a change in a family (slice 9B.2; board AddressChange, *Familienänderungen*; UJ-10.S3): the contract of a
// guardian who pays and whose rights changed. The bill stays as it is until finance changes the contract.

// EventFamilyChanges is the type of the live event of a change to these entries (payload FamilyChangesChanged, scopes office and finance).
var EventFamilyChanges = string((&corev1.FamilyChangesChanged{}).ProtoReflect().Descriptor().FullName())

// checkedDays is how many days a contract that was checked stays in the list.
const checkedDays = 30

func familyChangesChanged(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	payload, err := proto.Marshal(&corev1.FamilyChangesChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeFinance}, Type: EventFamilyChanges, EntityID: id,
		RowVersion: 1, Payload: payload})
}

// openFamilyCheck gives finance the contract to check; one that is open already takes the new day.
func openFamilyCheck(ctx context.Context, tx pgx.Tx, now time.Time, c RightsChange) error {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO family_checks (student_id, guardian_id, changed_on, created_at) VALUES ($1::uuid, $2::uuid, $3::date, $4)
		ON CONFLICT (student_id, guardian_id) WHERE done_at IS NULL DO UPDATE SET changed_on = excluded.changed_on
		RETURNING check_id::text`, c.StudentID, c.GuardianID, dateArg(c.Since()), now).Scan(&id)
	if err != nil {
		return fmt.Errorf("people: writing a family check: %w", err)
	}
	return familyChangesChanged(ctx, tx, now, id)
}

// FamilyChanges implements FamilyChangeService.
type FamilyChanges struct {
	corev1.UnimplementedFamilyChangeServiceServer
	people *Service
}

// FamilyChanges returns the FamilyChangeService of the same installation.
func (s *Service) FamilyChanges() *FamilyChanges { return &FamilyChanges{people: s} }

// ListFamilyChanges lists the contracts to check and those checked of late.
func (x *FamilyChanges) ListFamilyChanges(ctx context.Context, _ *corev1.ListFamilyChangesRequest) (*corev1.ListFamilyChangesResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	now := x.people.clock.Now()
	rows, err := x.people.pool.Query(ctx, `
		SELECT f.check_id::text, f.student_id::text, s.first_name || ' ' || s.last_name, u.first_name || ' ' || u.last_name, f.changed_on, f.done_at,
		       coalesce(d.first_name || ' ' || d.last_name, '')
		FROM family_checks f JOIN students s USING (student_id) JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		LEFT JOIN users d ON d.user_id = f.done_by
		WHERE f.done_at IS NULL OR f.done_at > $1
		ORDER BY f.done_at IS NOT NULL, f.done_at DESC, f.created_at, f.check_id`, now.AddDate(0, 0, -checkedDays))
	if err != nil {
		return nil, x.people.internal("the changes in the families", err)
	}
	out := &corev1.ListFamilyChangesResponse{}
	if out.Contracts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ContractCheck, error) {
		c := &corev1.ContractCheck{}
		var on time.Time
		var done *time.Time
		err := r.Scan(&c.Id, &c.StudentId, &c.StudentName, &c.GuardianName, &on, &done, &c.DoneByName)
		c.ChangedOn, c.DoneAt = dateProto(&on), timeProto(done)
		return c, err
	}); err != nil {
		return nil, x.people.internal("the changes in the families", err)
	}
	return out, nil
}

// CompleteContractCheck marks a contract as checked.
func (x *FamilyChanges) CompleteContractCheck(ctx context.Context, req *corev1.CompleteContractCheckRequest) (*corev1.CompleteContractCheckResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.CompleteContractCheckResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "CompleteContractCheck", out, func(tx pgx.Tx, now time.Time) error {
		if !isUUID(req.GetCheckId()) {
			return ErrNotFound
		}
		var guardian, student string
		var on time.Time
		var done bool
		err := tx.QueryRow(ctx, `
			SELECT guardian_id::text, student_id::text, changed_on, done_at IS NOT NULL FROM family_checks WHERE check_id = $1::uuid FOR UPDATE`, req.GetCheckId()).
			Scan(&guardian, &student, &on, &done)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil || done {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE family_checks SET done_at = $2, done_by = $3::uuid WHERE check_id = $1::uuid`, req.GetCheckId(), now, p.UserID); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.FamilyCheckDone,
			SubjectKind: audit.KindGuardian, SubjectID: guardian, RelatedID: student, Field: "contract", Before: on.Format(time.DateOnly)}); err != nil {
			return err
		}
		return familyChangesChanged(ctx, tx, now, req.GetCheckId())
	})
	if err != nil {
		return nil, s.commandError(err, "checking a contract")
	}
	return out, nil
}
