package childdata

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

type principal = session.Principal

func nobody(context.Context, pgx.Tx, time.Time, principal, string) (bool, error) { return false, nil }

// guardianOf is the guardian of an account.
func guardianOf(ctx context.Context, tx pgx.Tx, user string) (id string, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid), '')`, user).Scan(&id)
	return id, err
}

func readOwn(ctx context.Context, tx pgx.Tx, _ time.Time, reader, _ string) (*corev1.ChildValue, error) {
	id, err := guardianOf(ctx, tx, reader)
	if err != nil || id == "" {
		return nil, err
	}
	c, err := people.GuardianContact(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return own(c), nil
}

func own(c people.Contact) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: &corev1.ChildOwnContact{Address: people.AddressProto(c.Address), Phones: people.PhonesProto(c.Phones)}}}
}

func ownOf(v *corev1.ChildValue) (c people.Contact, err error) {
	if c, err = people.ContactOfProto(v.GetOwnContact().GetAddress(), v.GetOwnContact().GetPhones()); err != nil {
		return c, refusal(err)
	}
	if c.Address, err = people.CheckAddress(c.Address); err != nil {
		return c, refusal(err)
	}
	if c.Phones, err = people.CheckPhones(c.Phones); err != nil {
		return c, refusal(err)
	}
	return c, nil
}

func checkOwn(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
	c, err := ownOf(v)
	return own(c), err
}

// takeOwn writes the contact of the guardian who asked, as the office does it by hand.
func takeOwn(ctx context.Context, tx pgx.Tx, t Taking) error {
	id, err := guardianOf(ctx, tx, t.Asker)
	if err != nil {
		return err
	}
	c, err := ownOf(t.After)
	if err != nil {
		return err
	}
	before, after, did, err := people.SetGuardianContact(ctx, tx, id, c)
	if err != nil || !did {
		return err
	}
	return audit.Append(ctx, tx, t.Now, audit.Entry{ActorUserID: t.Actor.UserID, ActorRoles: t.Actor.Roles, Action: audit.ContactChanged,
		SubjectKind: audit.KindGuardian, SubjectID: id, Field: "contact", Before: before.String(), After: after.String()})
}

// shown is a list of contacts as the form shows it: of a guardian with custody her name and what she is to the child, because her numbers are her own.
func shown(l contacts.List) *corev1.ChildValue {
	out := &corev1.EmergencyContacts{}
	for _, c := range l.Contacts {
		x := c.Proto()
		if c.Guardian {
			x = &corev1.EmergencyContact{Id: c.ID, Name: c.Name, Relationship: c.Relationship, Guardian: true}
		}
		out.Contacts = append(out.Contacts, x)
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Contacts{Contacts: out}}
}

func readContacts(ctx context.Context, tx pgx.Tx, now time.Time, _, student string) (*corev1.ChildValue, error) {
	l, err := contacts.Of(ctx, tx, command.Today(now), student)
	if err != nil {
		return nil, err
	}
	return shown(l), nil
}

// contactsOfEach are the contacts for a list of children: with the numbers of the guardians, as the telephone list has them, and without whom a pickup
// restriction names, because nobody calls her or hands the child over to her.
func contactsOfEach(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]Got, error) {
	today := command.Today(now)
	all, err := contacts.OfEach(ctx, tx, today, students)
	if err != nil {
		return nil, err
	}
	notTo, err := people.NotToEach(ctx, tx, people.On(today), students)
	if err != nil {
		return nil, err
	}
	out := map[string]Got{}
	for id, l := range all {
		l.Contacts = slices.DeleteFunc(slices.Clone(l.Contacts), func(c contacts.Contact) bool {
			guardian := ""
			if c.Guardian {
				guardian = c.ID
			}
			return slices.ContainsFunc(notTo[id], func(n people.NotTo) bool { return n.Is(guardian, c.Name) })
		})
		if len(l.Contacts) > 0 {
			p := l.Proto()
			p.RowVersion = 0
			out[id] = Got{Value: &corev1.ChildValue{Value: &corev1.ChildValue_Contacts{Contacts: p}}}
		}
	}
	return out, nil
}

// contactRoles are the roles that the school has for a contact.
func contactRoles(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error) {
	rows, err := tx.Query(ctx, `SELECT role_id::text, name FROM contact_roles ORDER BY place, role_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChildFieldOption, error) {
		o := &corev1.ChildFieldOption{}
		return o, r.Scan(&o.Id, &o.Name)
	})
}

func inputOf(c *corev1.EmergencyContact) contacts.Input {
	in := contacts.Input{ID: c.GetId(), Name: c.GetName(), Relationship: c.GetRelationship(), RoleID: c.GetRoleId(), Email: c.GetEmail(), Phones: c.GetPhones(), Pickup: c.GetPickup()}
	for _, k := range c.GetPhoneKinds() {
		in.Kinds = append(in.Kinds, people.PhoneKindOf(k))
	}
	return in
}

// checkContacts returns the list as it will stand: the guardians where the family puts them, everybody else as she would be saved.
func checkContacts(ctx context.Context, tx pgx.Tx, now time.Time, student string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
	l, err := contacts.Of(ctx, tx, command.Today(now), student)
	if err != nil {
		return nil, err
	}
	next, err := contacts.Arrange(ctx, tx, l, inputs(v))
	if err != nil {
		return nil, refusal(err)
	}
	return shown(next), nil
}

func inputs(v *corev1.ChildValue) []contacts.Input {
	var in []contacts.Input
	for _, c := range v.GetContacts().GetContacts() {
		x := inputOf(c)
		if c.GetGuardian() {
			x = contacts.Input{ID: c.GetId()}
		}
		in = append(in, x)
	}
	return slices.Clip(in)
}

func takeContacts(ctx context.Context, tx pgx.Tx, t Taking) error {
	today := command.Today(t.Now)
	l, err := contacts.Of(ctx, tx, today, t.Student)
	if err != nil {
		return err
	}
	if l, err = contacts.Replace(ctx, tx, t.Now, today, t.Student, t.Asker, l.Version, inputs(t.After)); err != nil {
		return err
	}
	return contacts.Announce(ctx, tx, t.Now, today, t.Student, l.Version)
}
