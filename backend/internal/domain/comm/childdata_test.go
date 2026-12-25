package comm_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// REQ-CUST-GOV-074: the numbers of the list of the parents in the directory, while the school offers the list. What the office takes over is entered in the
// name of the guardian who agreed, and a number that a pickup restriction hides stays out of sight.
func TestChildData(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	svc := s.phones.(comm.PhoneListService)
	in := func(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(context.Background(), s.pool, do) }
	fields := func() (list []childdata.Field) {
		t.Helper()
		if err := in(func(tx pgx.Tx) (err error) { list, err = svc.ChildData(context.Background(), tx); return err }); err != nil {
			t.Fatal(err)
		}
		return list
	}
	f := fields()[0]
	phones := func(list ...string) *corev1.ChildValue {
		out := &corev1.ChildPhones{}
		for i := 0; i < len(list); i += 2 {
			out.Phones = append(out.Phones, &corev1.ChildPhone{Label: list[i], Number: list[i+1]})
		}
		return &corev1.ChildValue{Value: &corev1.ChildValue_Phones{Phones: out}}
	}
	terms := f.Terms
	take := func(asker string, v *corev1.ChildValue) error {
		return in(func(tx pgx.Tx) error {
			v, err := f.Clean(context.Background(), tx, s.clock.Now(), mael, v)
			if err != nil {
				return err
			}
			return f.Take(context.Background(), tx, childdata.Taking{Now: s.clock.Now(), Asker: s.user(asker), Student: mael, After: v, Terms: terms})
		})
	}
	read := func() (out string) {
		t.Helper()
		if err := in(func(tx pgx.Tx) error {
			v, err := f.Read(context.Background(), tx, s.clock.Now(), "", mael)
			for _, p := range v.GetPhones().GetPhones() {
				out += p.Label + p.Number + " "
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := func(t *testing.T, what string, err error, code codes.Code, message string) {
		t.Helper()
		if status.Code(err) != code || status.Convert(err).Message() != message {
			t.Errorf("%s: %v, want %s %q", what, err, code, message)
		}
	}
	const one, two = "+41790001122", "+41790003344"
	if err := take(sandra, phones("Mami", "079 000 11 22", "Papi", two)); err != nil {
		t.Fatal(err)
	}
	s.eq("both", read(), "Mami"+one+" Papi"+two+" ")
	s.eq("in her name", get[string](s, `SELECT DISTINCT u.email::text || by_office FROM phone_entries e JOIN users u ON u.user_id = e.released_by`), sandra+"false")
	if err := take(sandra, phones("Mama", one)); err != nil {
		t.Fatal(err)
	}
	s.eq("another label, and one has gone", read(), "Mama"+one+" ")
	if err := take(sandra, phones("Mama", one)); err != nil {
		t.Fatal(err)
	}
	want(t, "no label", take(sandra, phones("", one)), codes.InvalidArgument, "label")
	want(t, "no number", take(sandra, phones("Mami", "x")), codes.InvalidArgument, "phone_number")
	want(t, "twice", take(sandra, phones("Mami", one, "Papi", one)), codes.InvalidArgument, "phone_number")
	want(t, "too many", take(sandra, phones("a", one, "b", two, "c", "+41790005566", "d", "+41790007788")), codes.InvalidArgument, "full")
	want(t, "somebody without custody", take(mirjam, phones("Mami", two)), codes.PermissionDenied, "student")
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2026-9', '[2026-09-01,)', '2026-09-01' FROM guardians WHERE user_id = $2::uuid`, mael, s.user(sandra))
	s.eq("a number of hers is hidden", read(), "")
	if err := take(sandra, nil); err == nil {
		s.eq("nothing of hers is touched", get[string](s, `SELECT count(*)::text FROM phone_entries`), "1")
	}
	// She agreed to the parents of the level: when the list is for the class now, her number reaches nobody.
	s.exec(`DELETE FROM pickup_restrictions`)
	s.exec(`UPDATE comm_settings SET phone_list_per = CASE phone_list_per WHEN 'LEVEL' THEN 'CLASS' ELSE 'LEVEL' END`)
	if fields()[0].Terms == terms || terms == "" {
		t.Errorf("the terms of the list: %q", terms)
	}
	want(t, "for other readers", take(sandra, phones("Mami", two)), codes.Aborted, "stale")
	s.eq("nothing is released", get[string](s, `SELECT count(*)::text FROM phone_entries WHERE number = $1`, two), "0")
	s.exec(`UPDATE comm_settings SET phone_list = false`)
	if len(fields()) != 0 {
		t.Error("a school without the list has no such field")
	}
}
