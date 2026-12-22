package comm_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

const (
	mobile     = corev1.PhoneKind_PHONE_KIND_MOBILE
	landline   = corev1.PhoneKind_PHONE_KIND_PRIVATE
	noNumber   = corev1.PhoneKind_PHONE_KIND_UNSPECIFIED
	mirjamCell = "+41790001122"
)

func (s *site) phone(email, kind, number string) {
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) SELECT guardian_id, $2, $3 FROM guardians WHERE user_id = $1::uuid
		ON CONFLICT (guardian_id, kind) DO UPDATE SET number = EXCLUDED.number`, s.user(email), kind, number)
}

// guardian is the ID of the person as a guardian.
func (s *site) guardian(email string) string {
	s.t.Helper()
	return get[string](s, `SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid`, s.user(email))
}

// sharePhone shares the number of a kind for a child, or withdraws it, and reads what holds after it.
func (s *site) sharePhone(email, student string, kind corev1.PhoneKind) (*commv1.GetPhoneShareResponse, error) {
	seen := ""
	if kind != noNumber {
		name := strings.TrimPrefix(kind.String(), "PHONE_KIND_")
		seen = get[string](s, `SELECT coalesce((SELECT number FROM guardian_phones JOIN guardians USING (guardian_id) WHERE user_id = $1::uuid AND kind = $2), '')`, s.user(email), name)
	}
	if err := s.shareSeen(email, student, kind, seen); err != nil {
		return nil, err
	}
	return s.phones.GetPhoneShare(s.as(email), &commv1.GetPhoneShareRequest{})
}

// shareSeen shares the number of a kind for a child after she saw the number.
func (s *site) shareSeen(email, student string, kind corev1.PhoneKind, number string) error {
	_, err := s.phones.SetPhoneShare(s.as(email), &commv1.SetPhoneShareRequest{IdempotencyKey: key(), StudentId: student, Kind: kind, TextVersion: 1, Number: number})
	return err
}

// listEvents are the persons told so far that a list changed.
func (s *site) listEvents() int {
	return get[int](s, `SELECT count(*)::int FROM domain_events WHERE type = 'schulkern.comm.v1.PhoneListChanged'`)
}

// toldLast reports whether the newest event about a list goes to the person.
func (s *site) toldLast(email string) bool {
	return get[bool](s, `SELECT 'user:' || $1 = ANY(scopes) FROM domain_events WHERE type = 'schulkern.comm.v1.PhoneListChanged' ORDER BY event_id DESC LIMIT 1`, s.user(email))
}

// sharing is what a guardian shares: "Leo +41790001122, Norah -".
func (s *site) sharing(email string) string {
	s.t.Helper()
	out, err := s.phones.GetPhoneShare(s.as(email), &commv1.GetPhoneShareRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	var rows []string
	for _, c := range out.Children {
		number := c.Number
		if number == "" {
			number = "-"
		}
		rows = append(rows, c.FirstName+" "+number)
	}
	return strings.Join(rows, ", ")
}

// office changes the numbers of a guardian as the office does.
func (s *site) office(email string, phones ...*corev1.Phone) {
	s.t.Helper()
	if _, err := s.people.UpdateGuardianContact(s.as(andrea), &corev1.UpdateGuardianContactRequest{IdempotencyKey: key(), Id: s.guardian(email), Phones: phones}); err != nil {
		s.t.Fatal(err)
	}
}

// phoneList is a list as "Mirjam Keller (Leo Keller) +41790001122*", the own row with a star.
func (s *site) phoneList(email, class string) (string, error) {
	out, err := s.phones.GetPhoneList(s.as(email), &commv1.GetPhoneListRequest{ClassId: class})
	if err != nil {
		return "", err
	}
	if !out.Offered {
		return "not offered", nil
	}
	var rows []string
	for _, x := range out.Entries {
		row := fmt.Sprintf("%s (%s) %s", x.Name, strings.Join(x.Children, "+"), x.Number)
		if x.Own {
			row += "*"
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, " | "), nil
}

// UJ-04.S12, E11: only shared numbers, read only by the guardians of a child in the class who are not information-only.
func TestPhoneList(t *testing.T) {
	s := newSite(t)
	leo, norah, mael := s.student("Leo", "Keller"), s.norah(), s.student("Mael", "Wyss")
	s.graf(mael)
	class, basis := s.class("3./4. Klasse"), s.class("Basisstufe")
	want := func(what, email, list string) {
		t.Helper()
		got, err := s.phoneList(email, class)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		s.eq(what, got, list)
	}
	want("nobody shares", mirjam, "")
	s.phone(mirjam, "MOBILE", mirjamCell)
	s.phone(mirjam, "PRIVATE", "+41440003344")
	s.phone(sandra, "MOBILE", "+41790002211")
	_, err := s.sharePhone(mirjam, leo, corev1.PhoneKind_PHONE_KIND_WORK)
	s.want("a number she does not have", err, codes.InvalidArgument, "kind")
	_, err = s.sharePhone(mirjam, mael, mobile)
	s.want("the child of another family", err, codes.PermissionDenied, "phone_list")
	_, err = s.sharePhone(mirjam, "x", mobile)
	s.want("no child", err, codes.InvalidArgument, "student_id")
	_, err = s.phones.SetPhoneShare(s.as(mirjam), &commv1.SetPhoneShareRequest{IdempotencyKey: key(), StudentId: leo, Kind: mobile, TextVersion: 2})
	s.want("another text than the one that holds", err, codes.Aborted, "stale")

	// She agrees for Leo; Norah's class is asked for on its own.
	out, err := s.sharePhone(mirjam, leo, mobile)
	if err != nil || len(out.Phones) != 2 || out.Phones[0].Kind != mobile || !out.Offered || out.TextVersion != 1 || out.Children[0].Name != "Leo Keller" {
		t.Fatalf("%v %v", out, err)
	}
	s.eq("for Leo alone", s.sharing(mirjam), "Leo "+mirjamCell+", Norah -")
	want("Mirjam's list", mirjam, "Mirjam Keller (Leo Keller) +41790001122*")
	want("Sandra reads it and is not on it", sandra, "Mirjam Keller (Leo Keller) +41790001122")
	if _, err := s.sharePhone(mirjam, norah, landline); err != nil {
		t.Fatal(err)
	}
	s.eq("another number for Norah", s.sharing(mirjam), "Leo "+mirjamCell+", Norah +41440003344")
	first, err := s.phones.GetPhoneList(s.as(mirjam), &commv1.GetPhoneListRequest{})
	if err != nil || len(first.Classes) != 2 || first.ClassId != class || first.OwnNumber != mirjamCell || first.Classes[0].Children[0] != "Leo" {
		t.Errorf("without a class: %v %v", first, err)
	}
	if _, err = s.sharePhone(mirjam, leo, noNumber); err != nil {
		t.Fatal(err)
	}
	s.eq("Norah's stays", s.sharing(mirjam), "Leo -, Norah +41440003344")
	want("withdrawn", sandra, "")
	// Nothing that is kept for a retry holds a number.
	if n := get[int](s, `SELECT count(*)::int FROM processed_commands WHERE position(convert_to('+4179', 'UTF8') in response) > 0`); n != 0 {
		t.Errorf("%d stored answers hold a number", n)
	}

	// E11: another class, an information-only guardian, the class teacher and the office.
	_, err = s.phoneList(sandra, basis)
	s.want("a guardian of another class", err, codes.PermissionDenied, "class")
	for _, who := range []string{daniel, lukas, karin} {
		_, err = s.phoneList(who, class)
		s.want(who+" reads the list", err, codes.PermissionDenied, "class")
		_, err = s.sharePhone(who, mael, mobile)
		s.want(who+" shares a number", err, codes.PermissionDenied, "phone_list")
	}
	_, err = s.phoneList(mirjam, "x")
	s.want("no class", err, codes.InvalidArgument, "class_id")

	// Whose right ends is on no list any more and reads none; a locked account is on none either.
	if _, err := s.sharePhone(sandra, mael, mobile); err != nil {
		t.Fatal(err)
	}
	want("Sandra shares", mirjam, "Sandra Wyss (Mael Wyss) +41790002211")
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(sandra))
	want("a locked account", mirjam, "")
	s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, s.user(sandra))
	s.infoOnly(sandra, mael)
	want("information-only", mirjam, "")
}

// A consent is for one number and ends for good: when the number changes, also when the old one comes back, and when the school stops its
// lists. What stays for a year is that there was one, without the number.
func TestPhoneList_aConsentEnds(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	cell := &corev1.Phone{Kind: mobile, Number: mirjamCell}
	home := &corev1.Phone{Kind: landline, Number: "+41440003344"}
	s.office(mirjam, cell)
	agree := func() {
		t.Helper()
		if _, err := s.sharePhone(mirjam, leo, mobile); err != nil {
			t.Fatal(err)
		}
	}
	agree()
	s.office(mirjam, cell, home)
	s.eq("another number beside it", s.sharing(mirjam), "Leo "+mirjamCell+", Norah -")
	s.office(mirjam, &corev1.Phone{Kind: mobile, Number: "+41790009999"}, home)
	s.eq("a new number", s.sharing(mirjam), "Leo -, Norah -")
	s.office(mirjam, cell, home)
	s.eq("the old one again", s.sharing(mirjam), "Leo -, Norah -")
	agree()

	settings := func(offered bool) {
		t.Helper()
		got, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		got.Settings.PhoneList = offered
		if _, err := s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: got.Settings}); err != nil {
			t.Fatal(err)
		}
	}
	settings(false)
	if list, err := s.phoneList(mirjam, s.class("3./4. Klasse")); err != nil || list != "not offered" {
		t.Errorf("not offered: %q %v", list, err)
	}
	_, err := s.sharePhone(mirjam, leo, mobile)
	s.want("sharing", err, codes.FailedPrecondition, "not_offered")
	if out, err := s.sharePhone(mirjam, leo, noNumber); err != nil || out.Offered || len(out.Phones) != 0 {
		t.Errorf("withdrawing always works: %v %v", out, err)
	}
	settings(true)
	s.eq("offered again", s.sharing(mirjam), "Leo -, Norah -")

	proof := func() string {
		return get[string](s, `SELECT coalesce(string_agg(granted_on || '/' || coalesce(ended_on::text, '-') || '/' || text_version || '/' || (number IS NULL), ' ' ORDER BY consent_id), '') FROM phone_list_consents`)
	}
	s.eq("what is kept", proof(), "2026-09-21/2026-09-21/1/true 2026-09-21/2026-09-21/1/true")
	s.clock.Set(time.Date(2027, 9, 21, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("a year later", proof(), "2026-09-21/2026-09-21/1/true 2026-09-21/2026-09-21/1/true")
	s.clock.Set(time.Date(2027, 9, 22, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("a day more", proof(), "")
	s.pool.Close()
	if err := comm.PhonesJob(s.pool, s.clock); err == nil {
		t.Error("without a database the look runs again")
	}
}

// The consent follows the child: to another class, not out of the school, and not beyond the link; in the summer the list is that of the
// coming year.
func TestPhoneList_followsTheChild(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	class, basis := s.class("3./4. Klasse"), s.class("Basisstufe")
	const father = "marco.aeschlimann@example.ch"
	s.phone(mirjam, "MOBILE", mirjamCell)
	s.phone(sandra, "MOBILE", "+41790002211")
	for who, student := range map[string]string{mirjam: leo, sandra: mael} {
		if _, err := s.sharePhone(who, student, mobile); err != nil {
			t.Fatal(err)
		}
	}
	read := func(email, class string) string {
		t.Helper()
		out, err := s.phoneList(email, class)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = $2::uuid`, basis, leo)
	s.eq("the old class", read(sandra, class), "Sandra Wyss (Mael Wyss) +41790002211*")
	s.eq("the new class", read(father, basis), "Mirjam Keller (Leo Keller) "+mirjamCell)
	s.morning(9, 22)
	s.eq("the next morning", read(father, basis), "Mirjam Keller (Leo Keller) "+mirjamCell)

	// Sandra's link ends, Leo leaves the school: the lists lose them at once, and the consents end in the morning.
	s.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2026-09-22') WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, mael, s.guardian(sandra))
	s.eq("an ended link", read(reto, class), "")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-22') WHERE student_id = $1::uuid`, leo)
	s.eq("a child who left", read(father, basis), "")
	open := func() int {
		return get[int](s, `SELECT count(*)::int FROM phone_list_consents WHERE ended_on IS NULL`)
	}
	if open() != 2 {
		t.Fatalf("%d consents before the morning", open())
	}
	s.morning(9, 23)
	if open() != 0 {
		t.Errorf("%d consents of nobody", open())
	}

	// Summer: next year's classes hold already, and nobody has left.
	s.phone(father, "MOBILE", "+41790003355")
	if _, err := s.sharePhone(father, s.student("Ben", "Aeschlimann"), mobile); err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	next := get[string](s, `INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Mittelstufe' FROM academic_years WHERE name = '2027/28' RETURNING class_id::text`)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-08)', 6, $2::uuid)`, s.student("Ben", "Aeschlimann"), next)
	s.clock.Set(time.Date(2027, 8, 1, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("in the summer", read(father, next), "Marco Aeschlimann (Ben Aeschlimann) +41790003355*")
}

// She agrees to the number she saw: when the office stored another one meanwhile, neither is shared, and her open page reads the new one.
func TestPhoneList_theNumberSheSaw(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.office(mirjam, &corev1.Phone{Kind: mobile, Number: mirjamCell})
	before := s.listEvents()
	s.office(mirjam, &corev1.Phone{Kind: mobile, Number: "+41790009999"})
	if s.listEvents() != before+1 || !s.toldLast(mirjam) || s.toldLast(sandra) {
		t.Error("her page does not follow a number she does not share, or somebody else is told")
	}
	s.want("the number of before", s.shareSeen(mirjam, leo, mobile, mirjamCell), codes.Aborted, "stale")
	s.want("no number", s.shareSeen(mirjam, leo, mobile, ""), codes.Aborted, "stale")
	s.eq("nothing is shared", s.sharing(mirjam), "Leo -, Norah -")
	if err := s.shareSeen(mirjam, leo, mobile, "+41790009999"); err != nil {
		t.Fatal(err)
	}
	s.eq("the one she saw", s.sharing(mirjam), "Leo +41790009999, Norah -")
}

// The open lists of the others lose a row at once when its owner's rights, link or account or her child's place in the class change, and a
// link that ends or becomes information-only ends the consent for good.
func TestPhoneList_live(t *testing.T) {
	s := newSite(t)
	mael, leo := s.student("Mael", "Wyss"), s.student("Leo", "Keller")
	class := s.class("3./4. Klasse")
	s.phone(sandra, "MOBILE", "+41790002211")
	admin := s.as(karin)
	flags := func(f *corev1.GuardianFlags) {
		t.Helper()
		if _, err := s.people.SetGuardianFlags(admin, &corev1.SetGuardianFlagsRequest{IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra), Flags: f}); err != nil {
			t.Fatal(err)
		}
	}
	full := &corev1.GuardianFlags{Custody: true, AcademicView: true, Pickup: true}
	open := func() int { return get[int](s, `SELECT count(*)::int FROM phone_list_consents WHERE ended_on IS NULL`) }
	share := func() {
		t.Helper()
		if _, err := s.sharePhone(sandra, mael, mobile); err != nil {
			t.Fatal(err)
		}
	}
	// step runs a change and reads what the others see.
	step := func(what string, do func(), list string, consents int) {
		t.Helper()
		before := s.listEvents()
		do()
		if s.listEvents() != before+1 || !s.toldLast(mirjam) {
			t.Errorf("%s: the open lists are not told", what)
		}
		got, err := s.phoneList(mirjam, class)
		if err != nil || got != list || open() != consents {
			t.Errorf("%s: %q, %d consents, %v", what, got, open(), err)
		}
	}
	row := "Sandra Wyss (Mael Wyss) +41790002211"
	flags(full)
	step("she shares", share, row, 1)
	step("another right", func() { flags(&corev1.GuardianFlags{Custody: true}) }, row, 1)
	step("the account is locked", func() {
		if _, err := s.people.LockAccount(admin, &corev1.LockAccountRequest{IdempotencyKey: key(), Id: s.guardian(sandra)}); err != nil {
			t.Fatal(err)
		}
	}, "", 1)
	step("and unlocked", func() {
		if _, err := s.people.UnlockAccount(admin, &corev1.UnlockAccountRequest{IdempotencyKey: key(), Id: s.guardian(sandra)}); err != nil {
			t.Fatal(err)
		}
	}, row, 1)
	step("the information alone", func() { flags(&corev1.GuardianFlags{InfoOnly: true}) }, "", 0)
	before := s.listEvents()
	flags(full)
	if got, _ := s.phoneList(mirjam, class); got != "" || s.listEvents() != before {
		t.Errorf("her right comes back, the consent does not: %q", got)
	}
	step("she agrees again", share, row, 1)
	step("the link ends", func() {
		if _, err := s.people.UnlinkGuardian(admin, &corev1.UnlinkGuardianRequest{IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra)}); err != nil {
			t.Fatal(err)
		}
	}, "", 0)

	// Leo moves to another class (as the roster sync writes it): the class he left is told too.
	s.phone(mirjam, "MOBILE", mirjamCell)
	if _, err := s.sharePhone(mirjam, leo, mobile); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-21') WHERE student_id = $1::uuid`, leo)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2026-09-21,2027-07-03)', 3, $2::uuid)`, leo, s.class("Basisstufe"))
	if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error { return s.hooks.PeopleChanged(context.Background(), tx, s.clock.Now(), leo) }); err != nil {
		t.Fatal(err)
	}
	if !s.toldLast(reto) || !s.toldLast("marco.aeschlimann@example.ch") {
		t.Error("the old and the new class are not both told")
	}
}

// She saw a number that is gone since, or stands as another kind now: nothing is shared without a word.
func TestPhoneList_theNumberIsGone(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.office(mirjam, &corev1.Phone{Kind: mobile, Number: mirjamCell})
	s.office(mirjam, &corev1.Phone{Kind: landline, Number: mirjamCell})
	s.want("another kind", s.shareSeen(mirjam, leo, mobile, mirjamCell), codes.Aborted, "stale")
	s.office(mirjam)
	s.want("removed", s.shareSeen(mirjam, leo, landline, mirjamCell), codes.Aborted, "stale")
	s.eq("nothing is shared", s.sharing(mirjam), "Leo -, Norah -")
}

// July: the office has entered the coming school year with the newcomers alone. Nobody has left: every consent stays and can be withdrawn,
// and the list of the others comes with their classes.
func TestPhoneList_holidays(t *testing.T) {
	s := newSite(t)
	leo, norah, mael := s.student("Leo", "Keller"), s.norah(), s.student("Mael", "Wyss")
	s.phone(mirjam, "MOBILE", mirjamCell)
	s.phone(sandra, "MOBILE", "+41790002211")
	for _, x := range [][2]string{{mirjam, leo}, {mirjam, norah}, {sandra, mael}} {
		if _, err := s.sharePhone(x[0], x[1], mobile); err != nil {
			t.Fatal(err)
		}
	}
	open := func() int { return get[int](s, `SELECT count(*)::int FROM phone_list_consents WHERE ended_on IS NULL`) }
	s.exec(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)')`)
	next := get[string](s, `INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Mittelstufe' FROM academic_years WHERE name = '2027/28' RETURNING class_id::text`)
	enrol := func(student string) {
		s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) VALUES ($1::uuid, '[2027-08-16,2028-07-08)', 6, $2::uuid)`, student, next)
	}
	enrol(mael)
	at := func(month time.Month, day int) {
		s.clock.Set(time.Date(2027, month, day, 6, 0, 0, 0, clock.Zurich))
		s.run()
	}
	at(7, 20)
	if open() != 3 {
		t.Fatalf("%d consents in the holidays", open())
	}
	if list, err := s.phoneList(sandra, ""); err != nil || list != "Sandra Wyss (Mael Wyss) +41790002211*" {
		t.Errorf("the list of the newcomers: %q %v", list, err)
	}
	if got, err := s.phones.GetPhoneList(s.as(mirjam), &commv1.GetPhoneListRequest{}); err != nil || !got.Offered || !got.Waiting || len(got.Entries)+len(got.Classes) != 0 {
		t.Errorf("hers comes with the classes: %v %v", got, err)
	}
	_, err := s.phoneList(mirjam, next)
	s.want("the class of somebody else", err, codes.PermissionDenied, "class")
	s.eq("her card stays", s.sharing(mirjam), "Leo "+mirjamCell+", Norah "+mirjamCell)
	if _, err := s.sharePhone(mirjam, leo, noNumber); err != nil {
		t.Fatal(err)
	}
	s.eq("she withdraws it for Leo", s.sharing(mirjam), "Leo -, Norah "+mirjamCell)
	s.want("without a class nothing is shared", s.shareSeen(mirjam, leo, mobile, mirjamCell), codes.PermissionDenied, "phone_list")
	enrol(norah)
	at(8, 1)
	if list, err := s.phoneList(mirjam, ""); err != nil || list != "Mirjam Keller (Norah Keller) "+mirjamCell+"* | Sandra Wyss (Mael Wyss) +41790002211" {
		t.Errorf("with Norah's class: %q %v", list, err)
	}
	s.eq("Leo still waits", s.sharing(mirjam), "Leo -, Norah "+mirjamCell)
	at(8, 17)
	if open() != 2 {
		t.Errorf("%d consents in the new year", open())
	}
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-08-18') WHERE student_id = $1::uuid AND class_id = $2::uuid`, norah, next)
	at(8, 18)
	if open() != 1 {
		t.Errorf("%d consents after the office ended Norah's enrolment", open())
	}
}
