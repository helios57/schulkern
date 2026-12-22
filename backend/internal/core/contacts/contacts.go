// Package contacts is the list of whom the school calls about a student, in order (REQ-CUST-GOV-003, slice 6A.1; UJ-06.S1, S20), and serves
// schulkern.core.v1.EmergencyContactService. The guardians with custody keep it. They are always on it themselves, with the name and the
// numbers of their accounts, so nobody can take the other parent off, a card never lacks a number the school knows, and a guardian whose
// custody ends leaves the list by herself. The list is no health data and needs no health consent.
package contacts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The limits of a list and of a contact.
const (
	MaxContacts     = 10
	MaxName         = 80
	MaxRelationship = 40
	MaxPhones       = 2
)

// Contact is a person on the list.
type Contact struct {
	ID, Name, Relationship string
	Phones                 []string
	Pickup, Guardian       bool
	setBy                  string
	setAt                  time.Time
}

// List is a student's list with its version (0 while nobody has changed it).
type List struct {
	Contacts []Contact
	Version  int64
}

// Proto is the list as the pages get it.
func (l List) Proto() *corev1.EmergencyContacts {
	out := &corev1.EmergencyContacts{RowVersion: l.Version}
	for _, c := range l.Contacts {
		out.Contacts = append(out.Contacts, c.Proto())
	}
	return out
}

// Proto is the contact as the pages get it.
func (c Contact) Proto() *corev1.EmergencyContact {
	return &corev1.EmergencyContact{Id: c.ID, Name: c.Name, Relationship: c.Relationship, Phones: c.Phones, Pickup: c.Pickup, Guardian: c.Guardian}
}

// Of returns the list of a student on the day: the stored places, and guardians with custody who have none yet at the end.
func Of(ctx context.Context, db people.Querier, day time.Time, studentID string) (List, error) {
	custodians, err := people.CustodiansOf(ctx, db, day, studentID)
	if err != nil {
		return List{}, err
	}
	left := map[string]people.Custodian{}
	for _, c := range custodians {
		left[c.GuardianID] = c
	}
	var l List
	err = db.QueryRow(ctx, `SELECT row_version FROM emergency_contact_lists WHERE student_id = $1::uuid`, studentID).Scan(&l.Version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return List{}, fmt.Errorf("contacts: reading: %w", err)
	}
	rows, err := db.Query(ctx, `
		SELECT contact_id::text, guardian_id IS NOT NULL, coalesce(name, ''), relationship, phones, pickup, coalesce(set_by::text, ''), set_at
		FROM emergency_contacts WHERE student_id = $1::uuid ORDER BY place`, studentID)
	if err != nil {
		return List{}, fmt.Errorf("contacts: reading: %w", err)
	}
	stored, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c Contact, err error) {
		err = r.Scan(&c.ID, &c.Guardian, &c.Name, &c.Relationship, &c.Phones, &c.Pickup, &c.setBy, &c.setAt)
		return c, err
	})
	if err != nil {
		return List{}, fmt.Errorf("contacts: reading: %w", err)
	}
	for _, c := range stored {
		if c.Guardian {
			g, ok := left[c.ID]
			if !ok {
				continue // her custody ended
			}
			c.Name, c.Phones = g.Name, g.Phones
			delete(left, c.ID)
		}
		l.Contacts = append(l.Contacts, c)
	}
	for _, g := range custodians {
		if _, ok := left[g.GuardianID]; ok {
			l.Contacts = append(l.Contacts, Contact{ID: g.GuardianID, Name: g.Name, Phones: g.Phones, Guardian: true})
		}
	}
	return l, nil
}

// Errors of a change; the service answers with their code.
var (
	ErrStale    = errors.New("contacts: the list changed meanwhile")
	ErrUnknown  = errors.New("contacts: no such contact")
	ErrGuardian = errors.New("contacts: a guardian with custody is always on the list")
	ErrLast     = errors.New("contacts: the last contact stays")
	ErrFirst    = errors.New("contacts: she is the first already")
	ErrFull     = errors.New("contacts: the list is full")
)

// InvalidError is a value to correct: its field.
type InvalidError struct{ Field string }

func (e InvalidError) Error() string { return "contacts: invalid " + e.Field }

// Input is a contact as somebody typed it.
type Input struct {
	ID, Name, Relationship string
	Phones                 []string
	Pickup                 bool
	Place                  int // of a new one: 1 for the first, 0 for the last
}

func (in Input) check() (Contact, error) {
	c := Contact{ID: in.ID, Name: strings.TrimSpace(in.Name), Relationship: strings.TrimSpace(in.Relationship), Pickup: in.Pickup}
	if c.Name == "" || utf8.RuneCountInString(c.Name) > MaxName {
		return c, InvalidError{"name"}
	}
	if utf8.RuneCountInString(c.Relationship) > MaxRelationship {
		return c, InvalidError{"relationship"}
	}
	for _, p := range in.Phones {
		if strings.TrimSpace(p) == "" {
			continue
		}
		n, ok := people.NormalizePhone(p)
		if !ok {
			return c, InvalidError{"phones"}
		}
		c.Phones = append(c.Phones, n)
	}
	if len(c.Phones) == 0 || len(c.Phones) > MaxPhones {
		return c, InvalidError{"phones"}
	}
	return c, nil
}

// TxDB is the transaction of a change.
type TxDB interface {
	people.Querier
	people.DB
}

// change locks the student, reads her list, checks the version the caller saw, applies do and writes the list back.
func change(ctx context.Context, tx TxDB, now time.Time, day time.Time, studentID, userID string, version int64, do func(l *List) error) (List, error) {
	if err := people.LockStudents(ctx, tx, []string{studentID}); err != nil {
		return List{}, err
	}
	l, err := Of(ctx, tx, day, studentID)
	if err != nil {
		return List{}, err
	}
	if l.Version != version {
		return List{}, ErrStale
	}
	if err := do(&l); err != nil {
		return List{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM emergency_contacts WHERE student_id = $1::uuid`, studentID); err != nil {
		return List{}, fmt.Errorf("contacts: writing: %w", err)
	}
	for i, c := range l.Contacts {
		if c.setAt.IsZero() {
			c.setBy, c.setAt = userID, now
		}
		phones := c.Phones
		if c.Guardian {
			phones = []string{}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO emergency_contacts (student_id, contact_id, place, guardian_id, name, relationship, phones, pickup, set_by, set_at)
			VALUES ($1::uuid, $2::uuid, $3, CASE WHEN $4 THEN $2::uuid END, CASE WHEN NOT $4 THEN $5 END, $6, $7, $8, NULLIF($9, '')::uuid, $10)`,
			studentID, c.ID, i+1, c.Guardian, c.Name, c.Relationship, phones, c.Pickup, c.setBy, c.setAt); err != nil {
			return List{}, fmt.Errorf("contacts: writing: %w", err)
		}
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO emergency_contact_lists (student_id, row_version) VALUES ($1::uuid, 1)
		ON CONFLICT (student_id) DO UPDATE SET row_version = emergency_contact_lists.row_version + 1 RETURNING row_version`, studentID).Scan(&l.Version); err != nil {
		return List{}, fmt.Errorf("contacts: writing: %w", err)
	}
	return l, nil
}

func (l *List) index(id string) int {
	return slices.IndexFunc(l.Contacts, func(c Contact) bool { return c.ID == id })
}

// Save adds a contact or changes one.
func Save(ctx context.Context, tx TxDB, now, day time.Time, studentID, userID string, version int64, in Input) (List, error) {
	c, err := in.check()
	if err != nil {
		return List{}, err
	}
	return change(ctx, tx, now, day, studentID, userID, version, func(l *List) error {
		if c.ID == "" {
			if len(l.Contacts) >= MaxContacts {
				return ErrFull
			}
			c.ID = uuid.NewV7().String()
			at := len(l.Contacts)
			if in.Place > 0 {
				at = min(in.Place-1, at)
			}
			l.Contacts = slices.Insert(l.Contacts, at, c)
			return nil
		}
		i := l.index(c.ID)
		if i < 0 {
			return ErrUnknown
		}
		if l.Contacts[i].Guardian {
			return ErrGuardian
		}
		l.Contacts[i] = c
		return nil
	})
}

// MoveUp moves a contact one place up.
func MoveUp(ctx context.Context, tx TxDB, now, day time.Time, studentID, userID string, version int64, id string) (List, error) {
	return change(ctx, tx, now, day, studentID, userID, version, func(l *List) error {
		i := l.index(id)
		if i < 0 {
			return ErrUnknown
		}
		if i == 0 {
			return ErrFirst
		}
		l.Contacts[i-1], l.Contacts[i] = l.Contacts[i], l.Contacts[i-1]
		return nil
	})
}

// Remove takes a contact off the list.
func Remove(ctx context.Context, tx TxDB, now, day time.Time, studentID, userID string, version int64, id string) (List, error) {
	return change(ctx, tx, now, day, studentID, userID, version, func(l *List) error {
		i := l.index(id)
		switch {
		case i < 0:
			return ErrUnknown
		case l.Contacts[i].Guardian:
			return ErrGuardian
		case len(l.Contacts) == 1:
			return ErrLast
		}
		l.Contacts = slices.Delete(l.Contacts, i, i+1)
		return nil
	})
}
