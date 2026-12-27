package health

import (
	"context"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
)

// The notices of the feature (PROFILES §3, *Changes and who is informed*): none of them says anything about the health of a child, and their
// neutral email names neither her nor the card. The feature registers no topic to choose for, so none can be muted.
const (
	// KindFlagOpened goes to every school admin after a revoked consent (subject the student).
	KindFlagOpened = "health.flag_opened"
	// KindFlagClosed goes to whoever revoked, after the talk (subject the student).
	KindFlagClosed = "health.flag_closed"
	// KindEmergency goes to every school admin when a card was opened with *Notfall* (subject her own account: the notice names no child;
	// Params.Subject the time, "10:10").
	KindEmergency = "health.emergency"
	// KindEmergencyFamily goes to the guardians with custody (subject the student; Params.Subject the time).
	KindEmergencyFamily = "health.emergency_family"
	// KindConsentGiven and KindConsentRevoked tell a student with a login that a guardian gave or revoked the consent to her health data, KindConsentAsked
	// that a guardian asks for the one she revoked herself (subject the student).
	KindConsentGiven   = "health.consent_given"
	KindConsentRevoked = "health.consent_revoked"
	KindConsentAsked   = "health.consent_asked"
	// KindStudentDecides and KindParentsDecide tell a student with a login and her guardians with custody who decides about her health data after the school
	// changed the grade (subject the student).
	KindStudentDecides = "health.student_decides"
	KindParentsDecide  = "health.parents_decide"
	// KindImportantChanged tells the guardians with custody and the coach that the important information of a child changed, KindImportantReported the
	// secretaries that a guardian reported a change, KindImportantDeclined whoever reported it that it was not taken over (subject the student).
	KindImportantChanged  = "health.important_changed"
	KindImportantReported = "health.important_reported"
	KindImportantDeclined = "health.important_declined"
	// KindDiagnosisChanged tells the guardians with custody that the school changed something about their child, KindDocumentSent the office that a document
	// of a guardian waits, KindDocumentRemoved whoever sent one that the office deleted it (subject the student). The notice of the guardians does not
	// say that it is about a diagnosis, nor does the one of the office.
	KindDiagnosisChanged = "health.diagnosis_changed"
	KindDocumentSent     = "health.document_sent"
	KindDocumentRemoved  = "health.document_removed"
)

// tellFlagOpened tells every school admin to talk to the parents.
func tellFlagOpened(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID string) error {
	who, err := admins(ctx, tx, now)
	if err != nil {
		return err
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindFlagOpened, SubjectKind: notify.SubjectStudent, SubjectID: studentID}, who...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// tellStudent tells the student herself about her consent; a student without a login has no list to read it in.
func tellStudent(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, userID, kind string) error {
	if userID == "" {
		return nil
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: studentID}, userID); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// GradeChanged tells the students between the old and the new co-deciding grade and their guardians whether she decides too from now on. Whoever made the last decision about
// her consent herself keeps it, so nothing changes for her, and a child without a login decides nothing.
func GradeChanged(ctx context.Context, tx pgx.Tx, fact feature.Fact) error {
	f, ok := fact.(settings.CoDecideGradeChanged)
	if !ok {
		return nil
	}
	kind := KindStudentDecides
	if f.After > f.Before {
		kind = KindParentsDecide
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.user_id::text FROM students s JOIN users u USING (user_id)
		WHERE u.status IN ('INVITED', 'ACTIVE') AND `+gradeSQL+` >= $2 AND `+gradeSQL+` < $3 AND NOT `+hersSQL+` ORDER BY s.student_id`,
		f.Today.Format(time.DateOnly), min(f.Before, f.After), max(f.Before, f.After))
	if err != nil {
		return err
	}
	type child struct{ ID, Account string }
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[child])
	if err != nil {
		return err
	}
	batch := notify.NewBatch(f.Actor, f.At)
	for _, c := range children {
		custodians, err := people.CustodiansOf(ctx, tx, f.Today, c.ID)
		if err != nil {
			return err
		}
		who := []string{c.Account}
		for _, g := range custodians {
			who = append(who, g.UserID)
		}
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: c.ID}, who...); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// tellFlagClosed tells whoever revoked the consent that the hint is gone.
func tellFlagClosed(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, revokedBy string) error {
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindFlagClosed, SubjectKind: notify.SubjectStudent, SubjectID: studentID}, revokedBy); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// tellEmergency tells every school admin that a card was opened, without the child, and the guardians with custody that it was their child's. Every
// notice carries the key of the opening (related_id), so toldOf finds who really got one.
func tellEmergency(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, key string, custodians []people.Custodian) error {
	who, err := admins(ctx, tx, now)
	if err != nil {
		return err
	}
	at := notify.Params{Subject: now.In(clock.Zurich).Format("15:04")}
	batch := notify.NewBatch(actor, now)
	for _, id := range who {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindEmergency, SubjectKind: notify.SubjectAccount, SubjectID: id, RelatedID: key, Params: at}, id); err != nil {
			return err
		}
	}
	for _, c := range custodians {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindEmergencyFamily, SubjectKind: notify.SubjectStudent, SubjectID: studentID, RelatedID: key, Params: at}, c.UserID); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// toldOf returns the guardians who can read the notice of an opening, by name, and whether a school admin can. An account that is invited or locked holds the
// notice for later, but nobody reads it now, so she is not among them.
func toldOf(ctx context.Context, tx pgx.Tx, key string) (guardians map[string]bool, admins bool, err error) {
	var ids []string
	err = tx.QueryRow(ctx, `
		SELECT coalesce(array_agg(DISTINCT u.user_id::text) FILTER (WHERE n.kind = $2), '{}'), coalesce(bool_or(n.kind = $3), false)
		FROM notifications n JOIN users u USING (user_id) WHERE n.related_id = $1::uuid AND n.kind IN ($2, $3) AND u.status = 'ACTIVE'`,
		key, KindEmergencyFamily, KindEmergency).Scan(&ids, &admins)
	guardians = map[string]bool{}
	for _, id := range ids {
		guardians[id] = true
	}
	return guardians, admins, err
}
