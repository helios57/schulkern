package people_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// REQ-CUST-GOV-074: the birth date from the form is a change by the office like any other: of a child of the roster a correction with its reason.
func TestSetBirthDate(t *testing.T) {
	s := newSite(t)
	lara := s.student("Lara", "Wenger")
	bg := context.Background()
	andrea := people.Actor{UserID: s.user("Andrea", "Brunner"), Roles: authz.RoleSecretary}
	set := func(id, day, reason string) error {
		var d time.Time
		if day != "" {
			d, _ = time.Parse(time.DateOnly, day)
		}
		return pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error { return people.SetBirthDate(bg, tx, s.clock.Now(), andrea, id, d, reason) })
	}
	stands := func() string {
		return s.id(`SELECT coalesce(birth_date::text, '-') || ' ' || (SELECT count(*) FROM field_overrides WHERE entity_id = student_id) FROM students WHERE student_id = $1::uuid`, lara)
	}
	if err := set(key(1), "2016-01-02", "x"); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	s.exec(`UPDATE students SET birth_date = '2016-01-01', external_source = 'roster', external_id = 'S-x' WHERE student_id = $1::uuid`, lara)
	err := set(lara, "2016-01-02", "")
	if field, ok := people.InvalidField(err); !ok || field != "reason" {
		t.Errorf("without a reason: %v", err)
	}
	if _, ok := people.InvalidField(people.ErrNotFound); ok {
		t.Error("another error names a field")
	}
	for _, c := range [][2]string{{"2016-01-01", "2016-01-01 0"}, {"2016-01-02", "2016-01-02 1"}, {"2016-01-01", "2016-01-01 0"}, {"", "- 1"}} {
		if err := set(lara, c[0], "Formular"); err != nil || stands() != c[1] {
			t.Errorf("%s: %s, %v, want %s", c[0], stands(), err, c[1])
		}
	}
}

// What the directory reads of a child and her guardian, and who hears that it changed.
func TestFormData(t *testing.T) {
	s := newSite(t)
	bg, lara, mirjam := context.Background(), s.student("Lara", "Wenger"), s.user("Mirjam", "Keller")
	keys, _ := crypto.ParseKeys(crypto.NewKeySpec())
	in := func(do func(tx pgx.Tx) error) {
		t.Helper()
		if err := pgx.BeginFunc(bg, s.pool, do); err != nil {
			t.Fatal(err)
		}
	}
	guardian := s.id(`SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, mirjam)
	in(func(tx pgx.Tx) error {
		if _, _, _, err := people.SetStatistics(bg, tx, keys, lara, people.Statistics{Nationality: "CH", AHV: "7561234567897"}); err != nil {
			return err
		}
		x, err := people.ReadStatistics(bg, tx, keys, lara)
		if x.Nationality != "CH" || x.AHV != "7561234567897" {
			t.Errorf("the statistics: %+v", x)
		}
		if _, err := people.ReadStatistics(bg, tx, keys, key(1)); !errors.Is(err, people.ErrNotFound) {
			t.Errorf("nobody: %v", err)
		}
		return err
	})
	want := people.Contact{Address: people.Address{Street: "Dorfweg", PostalCode: "1700", Town: "Spielhausen", CountryCode: "CH"}, Phones: []people.Phone{{Kind: people.PhoneWork, Number: "+41790001122"}}}
	in(func(tx pgx.Tx) error {
		_, _, _, err := people.SetGuardianContact(bg, tx, guardian, want)
		return err
	})
	got, err := people.GuardianContact(bg, s.pool, guardian)
	if err != nil || got.String() != want.String() {
		t.Errorf("her contact: %v, %v", got, err)
	}
	if back, err := people.ContactOfProto(people.AddressProto(got.Address), people.PhonesProto(got.Phones)); err != nil || back.String() != want.String() {
		t.Errorf("there and back: %v, %v", back, err)
	}
	if people.PhoneKindOf(corev1.PhoneKind_PHONE_KIND_MOBILE) != people.PhoneMobile || people.PhoneKindOf(0) != "" {
		t.Error("the kinds of the numbers")
	}
	events := func() string {
		return s.id(`SELECT count(*)::text FROM domain_events WHERE entity_id IN ($1::uuid, $2::uuid)`, lara, guardian)
	}
	before := events()
	in(func(tx pgx.Tx) error { return s.svc.DataChanged(bg, tx, s.clock.Now(), lara, mirjam) })
	if events() == before {
		t.Error("nobody hears of a change")
	}
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error { return s.svc.DataChanged(bg, tx, s.clock.Now(), lara, key(1)) }); err == nil {
		t.Error("a guardian who is none")
	}
}
