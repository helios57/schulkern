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

// FillTrialAddress gives a guardian the school did not know before the address of the trial of the child, in one household with the others who got it.
func FillTrialAddress(ctx context.Context, tx TxDB, studentID, guardianID string) error {
	var a Address
	var email, household string
	err := tx.QueryRow(ctx, `
		SELECT t.street, t.building_number, t.postal_code, t.town, t.country_code, u.email::text,
		       coalesce((SELECT h.household_id::text FROM student_guardians sg JOIN guardians o USING (guardian_id) JOIN households h USING (household_id)
		                 WHERE sg.student_id = t.student_id AND o.guardian_id <> g.guardian_id AND coalesce(h.street, '') = t.street AND coalesce(h.building_number, '') = t.building_number
		                   AND h.postal_code = t.postal_code AND h.town = t.town AND h.country_code = t.country_code LIMIT 1), '')
		FROM trial_children t, guardians g JOIN users u USING (user_id) WHERE t.student_id = $1::uuid AND g.guardian_id = $2::uuid AND t.postal_code <> ''`, studentID, guardianID).
		Scan(&a.Street, &a.BuildingNumber, &a.PostalCode, &a.Town, &a.CountryCode, &email, &household)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("people: reading the address of a trial: %w", err)
	}
	known := map[string]string{}
	if household != "" {
		known[a.String()] = household
	}
	_, err = FillGuardianContact(ctx, tx, email, Contact{Address: a}, known)
	return err
}
