package comm

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// ChildData are the entries of a child in the phone list of the parents, in the directory of core (REQ-CUST-GOV-074), while the school offers the list. The
// form shows the text that a guardian agrees to; what the office takes over is entered in her name, as if she had released it on the page of the list.
func (s PhoneListService) ChildData(ctx context.Context, tx pgx.Tx) ([]childdata.Field, error) {
	r, err := readRules(ctx, tx, "")
	if err != nil || !r.phoneList {
		return nil, err
	}
	return []childdata.Field{{Key: "comm.phones", Block: "PHONES", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
		// Whom the list is for: the text that a guardian agrees to says it.
		Options: []*corev1.ChildFieldOption{{Builtin: r.phonePer}}, Terms: r.phoneTerms(), Shared: true, ReadBy: childdata.ByOffice,
		Read: func(ctx context.Context, tx pgx.Tx, now time.Time, _, student string) (*corev1.ChildValue, error) {
			list, err := shownPhones(ctx, tx, now, student)
			if err != nil || len(list) == 0 {
				return nil, err
			}
			out := &corev1.ChildPhones{}
			for _, e := range list {
				out.Phones = append(out.Phones, &corev1.ChildPhone{Label: e.label, Number: e.number})
			}
			return phonesValue(out), nil
		},
		Check: func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
			out := &corev1.ChildPhones{}
			for _, x := range v.GetPhones().GetPhones() {
				label := line(x.GetLabel())
				if label == "" || tooLong(label, MaxPhoneLabel) {
					return nil, invalid("label")
				}
				number, ok := people.NormalizePhone(x.GetNumber())
				if !ok || slices.ContainsFunc(out.Phones, func(o *corev1.ChildPhone) bool { return o.Number == number }) {
					return nil, invalid("phone_number")
				}
				out.Phones = append(out.Phones, &corev1.ChildPhone{Label: label, Number: number})
			}
			if len(out.Phones) > r.phoneMost {
				return nil, invalid("full")
			}
			return phonesValue(out), nil
		},
		Take: s.takePhones}}, nil
}

func phonesValue(p *corev1.ChildPhones) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Phones{Phones: p}}
}

// shownPhones are the entries of a child that a list shows (phoneEntries).
func shownPhones(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]phoneEntry, error) {
	notTo, err := people.NotHandedTo(ctx, tx, []string{student})
	if err != nil {
		return nil, err
	}
	all, err := phoneEntries(ctx, tx, []string{student}, notTo)
	return all[student], err
}

// phoneTerms are what a guardian agrees to with a number: whom the list is for, and the version of the text that says it.
func (r rules) phoneTerms() string { return r.phonePer + " " + strconv.Itoa(phoneText) }

func (s PhoneListService) takePhones(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
	r, err := readRules(ctx, tx, " FOR SHARE")
	if err != nil {
		return err
	}
	if t.Terms != r.phoneTerms() { // under the lock: somebody else may have changed the setting this moment
		return command.Stale()
	}
	have, err := shownPhones(ctx, tx, t.Now, t.Student)
	if err != nil {
		return err
	}
	asker := session.Principal{UserID: t.Asker, Roles: authz.RoleGuardian}
	wanted := t.After.GetPhones().GetPhones()
	// Those that go make room for those that come.
	for _, e := range have {
		if !slices.ContainsFunc(wanted, func(w *corev1.ChildPhone) bool { return w.Number == e.number }) {
			if err := s.withdraw(ctx, tx, asker, t.Now, &commv1.RemovePhoneEntryRequest{EntryId: e.id}); err != nil {
				return err
			}
		}
	}
	for _, w := range wanted {
		req := &commv1.SavePhoneEntryRequest{StudentId: t.Student, Label: w.Label, Number: w.Number, TextVersion: phoneText, Per: phonePers[r.phonePer]}
		if i := slices.IndexFunc(have, func(e phoneEntry) bool { return e.number == w.Number }); i >= 0 {
			if have[i].label == w.Label {
				continue
			}
			req.EntryId, req.Version = have[i].id, have[i].version
		}
		if err := s.enter(ctx, tx, asker, t.Now, req); err != nil {
			return err
		}
	}
	return nil
}
