package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// What the directory of the data of a child reads and writes here (package childdata; REQ-CUST-GOV-074). It has no rights of its own: whoever calls it
// has asked.

// SetBirthDate changes the birth date of a student; the zero time removes it. On an imported record it is a correction with the reason, as the office
// makes one (UpdateStudent).
func SetBirthDate(ctx context.Context, db TxDB, now time.Time, actor Actor, id string, day time.Time, reason string) error {
	var have string
	var imported bool
	err := db.QueryRow(ctx, `SELECT coalesce(birth_date::text, ''), external_id IS NOT NULL FROM students WHERE student_id = $1::uuid FOR NO KEY UPDATE`, id).Scan(&have, &imported)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("people: reading a student: %w", err)
	}
	next := ""
	if !day.IsZero() {
		next = day.Format(time.DateOnly)
	}
	if next == have {
		return nil
	}
	sources, err := overrides(ctx, db, audit.KindStudent, id)
	if err != nil {
		return err
	}
	entry := audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, SubjectKind: audit.KindStudent, SubjectID: id, Field: "birth_date", Before: have, After: next}
	if err := correct(ctx, db, now, &entry, imported, sources, have, next, reason, "reason"); err != nil {
		return err
	}
	if err := setStudentField(ctx, db, id, "birth_date", next); err != nil {
		return err
	}
	if err := audit.Append(ctx, db, now, entry); err != nil {
		return err
	}
	return touchStudent(ctx, db, now, id)
}

// ReadStatistics reads a student's data for the statistics with the AHV number opened; crypto.ErrOpen when it does not open.
func ReadStatistics(ctx context.Context, db TxDB, keys *crypto.Keys, id string) (Statistics, error) {
	s, sealed, err := storedStatistics(ctx, db, id, false)
	if err != nil {
		return s, err
	}
	s.AHV, err = OpenAHV(keys, id, sealed)
	return s, err
}

// GuardianContact reads the address and the numbers of a guardian.
func GuardianContact(ctx context.Context, db Querier, guardianID string) (Contact, error) {
	all, err := contactOf(ctx, db, []string{guardianID})
	return all[guardianID], err
}

// AddressProto and PhonesProto are a contact as the pages get it, ContactOfProto reads one.
func AddressProto(a Address) *corev1.Address     { return addressProto(a) }
func PhonesProto(phones []Phone) []*corev1.Phone { return phonesProto(phones) }
func ContactOfProto(a *corev1.Address, phones []*corev1.Phone) (Contact, error) {
	return contactOfProto(a, phones)
}

// PhoneKindOf is the kind of a number as it is stored.
func PhoneKindOf(k corev1.PhoneKind) string {
	c, err := contactOfProto(nil, []*corev1.Phone{{Kind: k}})
	if err != nil {
		return ""
	}
	return c.Phones[0].Kind
}

// InvalidField is the field that an error of a change names (ErrInvalid).
func InvalidField(err error) (string, bool) {
	if !errors.Is(err, ErrInvalid) {
		return "", false
	}
	return fieldOf(err), true
}

// DataChanged tells everybody who follows the data of a student that some of it changed, and, for a guardian (her account) whose own contact changed, that
// her numbers did.
func (s *Service) DataChanged(ctx context.Context, tx pgx.Tx, now time.Time, student string, guardians ...string) error {
	if err := touchStudent(ctx, tx, now, student); err != nil {
		return err
	}
	for _, user := range guardians {
		var id string
		if err := tx.QueryRow(ctx, `SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, user).Scan(&id); err != nil {
			return fmt.Errorf("people: reading a guardian: %w", err)
		}
		if err := s.hooks.phonesChanged(ctx, tx, now, id); err != nil {
			return err
		}
		if err := changed(ctx, tx, now, id); err != nil {
			return err
		}
	}
	return s.studentChanged(ctx, tx, now, student)
}

// fieldOf is what an ErrInvalid names.
func fieldOf(err error) string {
	return strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": ")
}
