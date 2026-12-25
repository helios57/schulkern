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

	"github.com/helios57/schulkern/backend/internal/core/auth"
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
	// Relationship is the name of the role, else what the family wrote (words); RoleID is "" without a role.
	ID, Name, Relationship, RoleID string
	// Kinds says what each of the phones is (people.PhoneKinds).
	Phones, Kinds []string
	// Email is "" for none and for a guardian, whose address is that of her account.
	Email            string
	Pickup, Guardian bool
	words            string
	setBy            string
	setAt            time.Time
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
	out := &corev1.EmergencyContact{Id: c.ID, Name: c.Name, Relationship: c.Relationship, Phones: c.Phones, Pickup: c.Pickup, Guardian: c.Guardian,
		RoleId: c.RoleID, Email: c.Email}
	for _, k := range c.Kinds {
		out.PhoneKinds = append(out.PhoneKinds, corev1.PhoneKind(corev1.PhoneKind_value["PHONE_KIND_"+k]))
	}
	return out
}

// swissMobile are the prefixes of the Swiss mobile numbers in E.164.
var swissMobile = []string{"+4175", "+4176", "+4177", "+4178", "+4179"}

// kindOf is what a number is when nobody said so: a Swiss mobile number is one, any other number is private.
func kindOf(number string) string {
	for _, p := range swissMobile {
		if strings.HasPrefix(number, p) {
			return people.PhoneMobile
		}
	}
	return people.PhonePrivate
}

// Of returns the list of a student on the day: the stored places, and guardians with custody who have none yet at the end.
func Of(ctx context.Context, db people.Querier, day time.Time, studentID string) (List, error) {
	all, err := OfEach(ctx, db, day, []string{studentID})
	return all[studentID], err
}

// OfEach is Of for several students at once, by student.
func OfEach(ctx context.Context, db people.Querier, day time.Time, studentIDs []string) (map[string]List, error) {
	custodians, err := people.CustodiansOfEach(ctx, db, day, studentIDs)
	if err != nil {
		return nil, err
	}
	out := map[string]List{}
	rows, err := db.Query(ctx, `SELECT student_id::text, row_version FROM emergency_contact_lists WHERE student_id = ANY($1::uuid[])`, studentIDs)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading: %w", err)
	}
	var student string
	var version int64
	if _, err := pgx.ForEachRow(rows, []any{&student, &version}, func() error {
		out[student] = List{Version: version}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("contacts: reading: %w", err)
	}
	rows, err = db.Query(ctx, `
		SELECT c.student_id::text, c.contact_id::text, c.guardian_id IS NOT NULL, coalesce(c.name, ''), c.relationship, coalesce(r.role_id::text, ''),
		       coalesce(r.name, ''), c.phones, c.phone_kinds, coalesce(c.email::text, ''), c.pickup, coalesce(c.set_by::text, ''), c.set_at
		FROM emergency_contacts c LEFT JOIN contact_roles r USING (role_id)
		WHERE c.student_id = ANY($1::uuid[]) ORDER BY c.student_id, c.place`, studentIDs)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading: %w", err)
	}
	stored := map[string][]Contact{}
	var c Contact
	var role string
	if _, err := pgx.ForEachRow(rows, []any{&student, &c.ID, &c.Guardian, &c.Name, &c.words, &c.RoleID, &role, &c.Phones, &c.Kinds, &c.Email, &c.Pickup,
		&c.setBy, &c.setAt}, func() error {
		c.Relationship = c.words
		if role != "" {
			c.Relationship = role
		}
		if len(c.Kinds) == 0 {
			for _, n := range c.Phones {
				c.Kinds = append(c.Kinds, kindOf(n))
			}
		}
		stored[student] = append(stored[student], c)
		c = Contact{}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("contacts: reading: %w", err)
	}
	for _, id := range studentIDs {
		l := out[id]
		l.Contacts = placed(stored[id], custodians[id])
		out[id] = l
	}
	return out, nil
}

// placed puts the guardians with custody at the places the family gave them, and those who have none yet at the end.
func placed(stored []Contact, custodians []people.Custodian) []Contact {
	left := map[string]people.Custodian{}
	for _, c := range custodians {
		left[c.GuardianID] = c
	}
	as := func(c Contact, g people.Custodian) Contact {
		c.ID, c.Guardian, c.Name, c.Phones, c.Kinds, c.RoleID, c.Relationship = g.GuardianID, true, g.Name, g.Phones, g.Kinds, g.RoleID, g.Role
		return c
	}
	var out []Contact
	for _, c := range stored {
		if c.Guardian {
			g, ok := left[c.ID]
			if !ok {
				continue // her custody ended
			}
			c = as(c, g)
			delete(left, c.ID)
		}
		out = append(out, c)
	}
	for _, g := range custodians {
		if _, ok := left[g.GuardianID]; ok {
			out = append(out, as(Contact{}, g))
		}
	}
	return out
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
	ID, Name, Relationship, RoleID, Email string
	Phones                                []string
	// Kinds says what each of the phones is; empty: it follows from the number.
	Kinds  []string
	Pickup bool
	Place  int // of a new one: 1 for the first, 0 for the last
}

func (in Input) check() (Contact, error) {
	c := Contact{ID: in.ID, Name: strings.TrimSpace(in.Name), words: strings.TrimSpace(in.Relationship), RoleID: in.RoleID, Pickup: in.Pickup}
	if c.Name == "" || utf8.RuneCountInString(c.Name) > MaxName {
		return c, InvalidError{"name"}
	}
	if utf8.RuneCountInString(c.words) > MaxRelationship {
		return c, InvalidError{"relationship"}
	}
	if c.RoleID != "" {
		c.words = "" // the role says it
	}
	if strings.TrimSpace(in.Email) != "" {
		email, err := auth.NormalizeEmail(in.Email)
		if err != nil {
			return c, InvalidError{"email"}
		}
		c.Email = email
	}
	if len(in.Kinds) != 0 && len(in.Kinds) != len(in.Phones) {
		return c, InvalidError{"phone_kinds"}
	}
	for i, p := range in.Phones {
		if strings.TrimSpace(p) == "" {
			continue
		}
		n, ok := people.NormalizePhone(p)
		if !ok {
			return c, InvalidError{"phones"}
		}
		kind := kindOf(n)
		if len(in.Kinds) != 0 {
			if kind = in.Kinds[i]; !slices.Contains(people.PhoneKinds, kind) {
				return c, InvalidError{"phone_kinds"}
			}
		}
		c.Phones, c.Kinds = append(c.Phones, n), append(c.Kinds, kind)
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

// newVersion counts a change of a student's list; a list nobody has changed yet has no row.
const newVersion = `INSERT INTO emergency_contact_lists (student_id, row_version) VALUES ($1::uuid, 1)
	ON CONFLICT (student_id) DO UPDATE SET row_version = emergency_contact_lists.row_version + 1 RETURNING row_version`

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
		phones, kinds, role := c.Phones, c.Kinds, c.RoleID
		if c.Guardian { // her numbers and her role are kept with her
			phones, kinds, role = []string{}, []string{}, ""
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO emergency_contacts (student_id, contact_id, place, guardian_id, name, relationship, phones, pickup, set_by, set_at, role_id,
			                                phone_kinds, email)
			VALUES ($1::uuid, $2::uuid, $3, CASE WHEN $4 THEN $2::uuid END, CASE WHEN NOT $4 THEN $5 END, $6, $7, $8, NULLIF($9, '')::uuid, $10,
			        NULLIF($11, '')::uuid, $12, NULLIF($13, ''))`,
			studentID, c.ID, i+1, c.Guardian, c.Name, c.words, phones, c.Pickup, c.setBy, c.setAt, role, kinds, c.Email); err != nil {
			return List{}, fmt.Errorf("contacts: writing: %w", err)
		}
	}
	if err := tx.QueryRow(ctx, newVersion, studentID).Scan(&l.Version); err != nil {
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
	if c.RoleID != "" {
		// Held until the commit: SaveContactRoles deletes no role that somebody has.
		if err := tx.QueryRow(ctx, `SELECT name FROM contact_roles WHERE role_id = $1::uuid FOR SHARE`, c.RoleID).Scan(&c.Relationship); errors.Is(err, pgx.ErrNoRows) {
			return List{}, InvalidError{"role_id"}
		} else if err != nil {
			return List{}, fmt.Errorf("contacts: reading a role: %w", err)
		}
	} else {
		c.Relationship = c.words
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

// Arrange is the list as it stands with these people in this order: a guardian with custody is named by her ID alone and always stays on it, at the end when
// nobody named her; anybody else who is not named goes, and one without an ID is new. An ID that the list does not have is a new person too, so what was
// removed meanwhile comes back as the family wants it.
func Arrange(ctx context.Context, tx TxDB, l List, in []Input) (List, error) {
	out := List{Version: l.Version}
	for _, x := range in {
		i := l.index(x.ID)
		switch {
		case i >= 0 && l.Contacts[i].Guardian:
			if out.index(x.ID) < 0 {
				out.Contacts = append(out.Contacts, l.Contacts[i])
			}
			continue
		case x.Name == "" && x.ID != "":
			continue // a guardian whose custody has ended
		case i < 0 || out.index(x.ID) >= 0:
			x.ID = ""
		}
		c, err := x.check()
		if err != nil {
			return List{}, err
		}
		if c.Relationship = c.words; c.RoleID != "" {
			if err := tx.QueryRow(ctx, `SELECT name FROM contact_roles WHERE role_id = $1::uuid FOR SHARE`, c.RoleID).Scan(&c.Relationship); errors.Is(err, pgx.ErrNoRows) {
				return List{}, InvalidError{"role_id"}
			} else if err != nil {
				return List{}, fmt.Errorf("contacts: reading a role: %w", err)
			}
		}
		if c.ID == "" {
			c.ID = uuid.NewV7().String()
		}
		if i >= 0 && l.Contacts[i].same(c) {
			c = l.Contacts[i] // who entered her stays
		}
		out.Contacts = append(out.Contacts, c)
	}
	for _, c := range l.Contacts {
		if c.Guardian && out.index(c.ID) < 0 {
			out.Contacts = append(out.Contacts, c)
		}
	}
	switch n := len(out.Contacts); {
	case n == 0:
		return List{}, ErrLast
	case n > MaxContacts && n > len(l.Contacts):
		return List{}, ErrFull
	}
	return out, nil
}

// same reports whether two contacts say the same.
func (c Contact) same(o Contact) bool {
	return c.Name == o.Name && c.words == o.words && c.RoleID == o.RoleID && c.Email == o.Email && c.Pickup == o.Pickup && slices.Equal(c.Phones, o.Phones) && slices.Equal(c.Kinds, o.Kinds)
}

// Replace puts these people on the list in the place of those who are there (Arrange).
func Replace(ctx context.Context, tx TxDB, now, day time.Time, studentID, userID string, version int64, in []Input) (List, error) {
	return change(ctx, tx, now, day, studentID, userID, version, func(l *List) (err error) {
		*l, err = Arrange(ctx, tx, *l, in)
		return err
	})
}

// Fill gives a child whose list nobody has ever changed the people a source holds (the roster; REQ-CUST-GOV-051), after her guardians; it returns
// their names, none when somebody changed the list before or everybody is on it. With write false it only says what it would do. The input must
// be checked (CheckInput).
func Fill(ctx context.Context, tx TxDB, now, day time.Time, studentID, userID string, in []Input, write bool) ([]string, error) {
	l, err := Of(ctx, tx, day, studentID)
	if err != nil || l.Version != 0 {
		return nil, err
	}
	var names []string
	for _, i := range in {
		c, err := i.check()
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(l.Contacts, func(have Contact) bool { return strings.EqualFold(have.Name, c.Name) }) {
			continue
		}
		names = append(names, c.Name)
		if !write {
			continue
		}
		if l, err = Save(ctx, tx, now, day, studentID, userID, l.Version, i); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// CheckInput says what is wrong with a contact, nil for nothing (InvalidError).
func CheckInput(in Input) error {
	_, err := in.check()
	return err
}
