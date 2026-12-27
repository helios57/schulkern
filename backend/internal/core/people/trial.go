package people

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A child who came for a trial (package letters) and is enrolled now (REQ-CUST-COMM-033): her record becomes the student's in the transaction that adds the student.

// lettersType is the live event of the pages with the letters and the trial children.
var lettersType = string((&corev1.LettersChanged{}).ProtoReflect().Descriptor().FullName())

// errTrialGone answers that a trial child is gone or enrolled already.
var errTrialGone = status.Error(codes.NotFound, "trial_child")

// AdoptTrial makes the letters of a trial child those of the student she is now. NOT_FOUND "trial_child" for one who is gone or enrolled already.
func AdoptTrial(ctx context.Context, tx TxDB, now time.Time, actor Actor, trialID, studentID string) error {
	if !isUUID(trialID) {
		return errTrialGone
	}
	tag, err := tx.Exec(ctx, `UPDATE trial_children SET student_id = $2::uuid, row_version = row_version + 1 WHERE trial_child_id = $1::uuid AND student_id IS NULL`, trialID, studentID)
	if err != nil {
		return fmt.Errorf("people: taking over a trial child: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errTrialGone
	}
	if _, err := tx.Exec(ctx, `UPDATE letters SET student_id = $2::uuid, trial_child_id = NULL WHERE trial_child_id = $1::uuid`, trialID, studentID); err != nil {
		return fmt.Errorf("people: taking over the letters of a trial child: %w", err)
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.TrialChildChanged, SubjectKind: audit.KindStudent, SubjectID: studentID,
		RelatedID: trialID, Field: "trial_enrolled"}); err != nil {
		return err
	}
	payload, err := proto.Marshal(&corev1.LettersChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice}, Type: lettersType, EntityID: trialID, RowVersion: 1, Payload: payload})
}

// AddressKnown is the SQL condition that a guardian of a child has an address, today or from a later day on. As long as nobody has one, the address of the trial is kept
// and stands on the letters; child is a column, day the parameter with today.
func AddressKnown(child, day string) string {
	return `EXISTS (SELECT 1 FROM student_guardians ak JOIN guardians ag USING (guardian_id)
		WHERE ak.student_id = ` + child + ` AND ag.household_id IS NOT NULL AND coalesce(upper(ak.valid_period), 'infinity') > ` + day + `::date)`
}

// trialAddress is the address that was given with the trial of a child; empty without one.
func trialAddress(ctx context.Context, db rowReader, studentID string) (a Address, err error) {
	err = db.QueryRow(ctx, `SELECT street, building_number, postal_code, town, country_code FROM trial_children WHERE student_id = $1::uuid AND postal_code <> ''`, studentID).
		Scan(&a.Street, &a.BuildingNumber, &a.PostalCode, &a.Town, &a.CountryCode)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return a, fmt.Errorf("people: reading the address of a trial: %w", err)
	}
	return a, nil
}

// takeTrialAddress gives a guardian the address of the trial of the child, in one household with another one who got it: only LinkGuardian calls it, for whom the
// office named (NewGuardian.TrialAddress). Whoever has an address keeps it.
func takeTrialAddress(ctx context.Context, db DB, studentID, guardianID string) error {
	a, err := trialAddress(ctx, db, studentID)
	if err != nil || a.Empty() {
		return err
	}
	var email, household string
	if err := db.QueryRow(ctx, `
		SELECT u.email::text, coalesce((SELECT h.household_id::text FROM student_guardians sg JOIN guardians o USING (guardian_id) JOIN households h USING (household_id)
		                 WHERE sg.student_id = $1::uuid AND o.guardian_id <> g.guardian_id AND coalesce(h.street, '') = $3 AND coalesce(h.building_number, '') = $4
		                   AND h.postal_code = $5 AND h.town = $6 AND h.country_code = $7 LIMIT 1), '')
		FROM guardians g JOIN users u USING (user_id) WHERE g.guardian_id = $2::uuid`, studentID, guardianID, a.Street, a.BuildingNumber, a.PostalCode, a.Town, a.CountryCode).
		Scan(&email, &household); err != nil {
		return fmt.Errorf("people: reading the household of a trial: %w", err)
	}
	known := map[string]string{}
	if household != "" {
		known[a.String()] = household
	}
	_, err = FillGuardianContact(ctx, db, email, Contact{Address: a}, known)
	return err
}
