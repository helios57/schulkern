package comm_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// *Telefonnummern zum Abmachen* (slice 9B.8; REQ-CUST-COMM-017, -019; UJ-04.S12, S64, E11, E53, E61).

const (
	mirjamCell = "+41790001122"
	sandraCell = "+41790002211"
	retoCell   = "+41790004341"
	byLevel    = commv1.PhoneListPer_PHONE_LIST_PER_LEVEL
	byClass    = commv1.PhoneListPer_PHONE_LIST_PER_CLASS
	marcoA     = "marco.aeschlimann@example.ch"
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

// linkVersion is the version of a guardian's link, as the form of her rights reads it.
func (s *site) linkVersion(student, email string) int64 {
	s.t.Helper()
	return get[int64](s, `SELECT max(row_version) FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, student, s.guardian(email))
}

// enterPhone releases a number for a child.
func (s *site) enterPhone(email, student, label, number string) error {
	_, err := s.phones.SavePhoneEntry(s.as(email), &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: student, Label: label, Number: number, TextVersion: 2, Per: byLevel})
	return err
}

func (s *site) mustEnter(email, student, label, number string) {
	s.t.Helper()
	if err := s.enterPhone(email, student, label, number); err != nil {
		s.t.Fatal(err)
	}
}

// entry is the entry with the label of a child.
func (s *site) entry(student, label string) *commv1.PhoneEntry {
	s.t.Helper()
	out, err := s.phones.GetPhoneEntries(s.as(andrea), &commv1.GetPhoneEntriesRequest{StudentId: student})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, e := range out.Children[0].Entries {
		if e.Label == label {
			return e
		}
	}
	s.t.Fatalf("no entry %s", label)
	return nil
}

func numbersOf(list []*commv1.PhoneListPupil) string {
	var rows []string
	for _, x := range list {
		var numbers []string
		for _, n := range x.Numbers {
			numbers = append(numbers, n.Label+" "+n.Number)
		}
		rows = append(rows, fmt.Sprintf("%s %s: %s", x.FirstName, x.LastName, strings.Join(numbers, ", ")))
	}
	return strings.Join(rows, " | ")
}

// phoneList is the first list of a guardian: "Leo Keller: Mami +41790001122 | …".
func (s *site) phoneList(email string) string {
	s.t.Helper()
	out, err := s.phones.GetPhoneList(s.as(email), &commv1.GetPhoneListRequest{})
	switch {
	case err != nil:
		return err.Error()
	case !out.Offered:
		return "not offered"
	case out.ListId == "":
		return "by phone"
	}
	return numbersOf(out.Pupils)
}

// school is every list as a member of the staff reads it, only the children with a number.
func (s *site) schoolList(email string) string {
	s.t.Helper()
	out, err := s.phones.GetSchoolPhoneList(s.as(email), &commv1.GetSchoolPhoneListRequest{})
	if err != nil {
		return err.Error()
	}
	return numbersOf(slices.DeleteFunc(out.Pupils, func(x *commv1.PhoneListPupil) bool { return len(x.Numbers) == 0 }))
}

// log is who did what with the entries: "RELEASED mirjam@example.ch, …".
func (s *site) phoneLog() string {
	return get[string](s, `SELECT coalesce(string_agg(l.action || ' ' || coalesce(u.email::text, '-'), ', ' ORDER BY l.done_at, l.log_id), '') FROM phone_entry_log l LEFT JOIN users u ON u.user_id = l.done_by`)
}

func (s *site) ban(student, guardian, name string) {
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, person_name, reference, valid_period, recorded_at)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, ''), 'KESB 2026-1', '[2026-01-01,)', '2026-01-01')`, student, guardian, name)
}

func (s *site) setPhones(offered bool, per commv1.PhoneListPer, most int32) error {
	s.t.Helper()
	got, err := s.settings.GetCommSettings(s.as(karin), &commv1.GetCommSettingsRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	got.Settings.PhoneList, got.Settings.PhoneListPer, got.Settings.PhoneListEntries = offered, per, most
	_, err = s.settings.SaveCommSettings(s.as(karin), &commv1.SaveCommSettingsRequest{IdempotencyKey: key(), Settings: got.Settings})
	return err
}

// UJ-04.S12, S64 (Go): a list holds the children of the level with a number, by first name, whoever entered it; every parent of the level reads it.
func TestPhoneNumbers(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	s.graf(mael)
	s.eq("nobody released one", s.phoneList(sandra), "")
	s.mustEnter(mirjam, leo, " Mami ", "079 000 11 22")
	s.mustEnter(sandra, mael, "Sandra", sandraCell)
	s.mustEnter(sandra, mael, "Reto", retoCell)
	s.mustEnter(marcoA, ben, "Papi", "+41790003355")
	list := "Leo Keller: Mami +41790001122 | Mael Wyss: Sandra +41790002211, Reto +41790004341"
	for _, who := range []string{sandra, reto, daniel} { // Daniel has the information alone
		s.eq(who, s.phoneList(who), list)
	}
	s.eq("another level", s.phoneList(marcoA), "Ben Aeschlimann: Papi +41790003355")
	for _, who := range []string{lukas, andrea, karin} {
		s.eq(who+" reads every list", s.schoolList(who), "Ben Aeschlimann: Papi +41790003355 | "+list)
	}
	out, err := s.phones.GetPhoneList(s.as(mirjam), &commv1.GetPhoneListRequest{})
	if err != nil || len(out.Groups) != 2 || out.Groups[0].Children[0] != "Leo" || out.Groups[0].Site != "" || out.Groups[0].Name == "" || out.ByPhone {
		t.Errorf("Mirjam's lists: %v %v", out, err)
	}
	other, err := s.phones.GetPhoneList(s.as(mirjam), &commv1.GetPhoneListRequest{ListId: out.Groups[1].Id})
	if err != nil || other.ListId != out.Groups[1].Id || len(other.Pupils) != 0 {
		t.Errorf("the list of her other child: %v %v", other, err)
	}
	_, err = s.phones.GetPhoneList(s.as(marcoA), &commv1.GetPhoneListRequest{ListId: out.Groups[0].Id})
	s.want("the list of another level", err, codes.PermissionDenied, "list")

	// Reto hears of what Sandra entered, nobody of what she did herself, and no notice holds a number; nothing kept for a retry does either.
	s.run()
	s.wantTold(sandra)
	s.wantTold(reto, "Für Mael steht eine neue Telefonnummer auf der Liste zum Abmachen. Du kannst sie jederzeit zurückziehen.", "Für Mael steht eine neue Telefonnummer auf der Liste zum Abmachen. Du kannst sie jederzeit zurückziehen.")
	for _, table := range []string{"notifications", "comm_sendings"} {
		column := map[string]string{"notifications": "payload", "comm_sendings": "params"}[table]
		if n := get[int](s, `SELECT count(*)::int FROM `+table+` WHERE position(convert_to('+4179', 'UTF8') in `+column+`) > 0`); n != 0 {
			t.Errorf("%d rows of %s hold a number", n, table)
		}
	}
	if n := get[int](s, `SELECT count(*)::int FROM processed_commands WHERE position(convert_to('+4179', 'UTF8') in response) > 0`); n != 0 {
		t.Errorf("%d stored answers hold a number", n)
	}
	s.eq("who released", s.phoneLog(), "RELEASED "+mirjam+", RELEASED "+sandra+", RELEASED "+sandra+", RELEASED "+marcoA)
}

// UJ-04.S12, E61 (Go): who enters and withdraws, what is refused, and that a change needs the version she saw.
func TestPhoneNumbers_entering(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.graf(mael)
	for _, c := range []struct {
		who, student, label, number string
		code                        codes.Code
		says                        string
	}{
		{mirjam, "x", "Mami", mirjamCell, codes.InvalidArgument, "student_id"},
		{mirjam, leo, " ", mirjamCell, codes.InvalidArgument, "label"},
		{mirjam, leo, strings.Repeat("x", 31), mirjamCell, codes.InvalidArgument, "label"},
		{mirjam, leo, "Mami", "zwei", codes.InvalidArgument, "number"},
		{mirjam, mael, "Mami", mirjamCell, codes.PermissionDenied, "student"},
		{daniel, mael, "Daniel", mirjamCell, codes.PermissionDenied, "student"}, // the information alone
		{lukas, leo, "Coach", mirjamCell, codes.PermissionDenied, "student"},
	} {
		s.want(c.who+" "+c.label, s.enterPhone(c.who, c.student, c.label, c.number), c.code, c.says)
	}
	save := func(who, id string, version int64, label, number string) error {
		_, err := s.phones.SavePhoneEntry(s.as(who), &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: leo, EntryId: id, Version: version, Label: label, Number: number, TextVersion: 2, Per: byLevel})
		return err
	}
	s.want("no entry", save(mirjam, "x", 1, "Mami", mirjamCell), codes.InvalidArgument, "entry_id")
	s.want("an entry that is not there", save(mirjam, leo, 1, "Mami", mirjamCell), codes.NotFound, "entry")
	for _, req := range []*commv1.SavePhoneEntryRequest{{TextVersion: 1, Per: byLevel}, {TextVersion: 2, Per: byClass}} {
		req.IdempotencyKey, req.StudentId, req.Label, req.Number = key(), leo, "Mami", mirjamCell
		_, err := s.phones.SavePhoneEntry(s.as(mirjam), req)
		s.want("another text than the one that holds", err, codes.Aborted, "stale")
	}
	for i, n := range []string{mirjamCell, "+41790001123", "+41790001124"} {
		s.mustEnter(mirjam, leo, fmt.Sprintf("Nummer %d", i+1), n)
	}
	s.want("twice the same", s.enterPhone(mirjam, leo, "Mami", mirjamCell), codes.AlreadyExists, "number")
	s.want("a fourth", s.enterPhone(andrea, leo, "Mami", "+41790001125"), codes.FailedPrecondition, "full")

	e := s.entry(leo, "Nummer 1")
	if err := save(andrea, e.Id, e.Version, "Mami", mirjamCell); err != nil {
		t.Fatal(err)
	}
	s.want("the version of before", save(mirjam, e.Id, e.Version, "Mama", mirjamCell), codes.Aborted, "stale")
	e = s.entry(leo, "Mami")
	if err := save(andrea, e.Id, e.Version, "Mami", mirjamCell); err != nil || s.entry(leo, "Mami").Version != e.Version {
		t.Errorf("the same once more: %v", err)
	}

	// The office entered it: Mirjam is told, and it is new for her until she confirms.
	mine := func() *commv1.PhoneEntry {
		t.Helper()
		out, err := s.phones.GetPhoneEntries(s.as(mirjam), &commv1.GetPhoneEntriesRequest{})
		if err != nil || len(out.Children) != 2 || out.Most != 3 || out.TextVersion != 2 || out.Per != byLevel {
			t.Fatalf("%v %v", out, err)
		}
		at := slices.IndexFunc(out.Children, func(c *commv1.PhoneEntryChild) bool { return c.StudentId == leo })
		return out.Children[at].Entries[0]
	}
	if x := mine(); !x.New || !x.ByOffice || x.By != "Andrea Brunner" {
		t.Errorf("entered by the office: %v", x)
	}
	if _, err := s.phones.ConfirmPhoneEntries(s.as(mirjam), &commv1.ConfirmPhoneEntriesRequest{IdempotencyKey: key(), Entries: []*commv1.ReadPhoneEntry{{Id: mine().Id, Version: mine().Version}}}); err != nil || mine().New {
		t.Errorf("confirmed: %v", err)
	}
	remove := func(who, id string) error {
		_, err := s.phones.RemovePhoneEntry(s.as(who), &commv1.RemovePhoneEntryRequest{IdempotencyKey: key(), EntryId: id})
		return err
	}
	s.want("no entry to withdraw", remove(mirjam, "x"), codes.InvalidArgument, "entry_id")
	s.want("somebody else's", remove(sandra, e.Id), codes.PermissionDenied, "student")
	if err := remove(mirjam, e.Id); err != nil {
		t.Fatal(err)
	}
	s.want("withdrawn already", remove(mirjam, e.Id), codes.NotFound, "entry")
	s.eq("it is on no list", s.phoneList(sandra), "Leo Keller: Nummer 2 +41790001123, Nummer 3 +41790001124")

	for _, id := range []string{mael, ""} {
		out, err := s.phones.GetPhoneEntries(s.as(daniel), &commv1.GetPhoneEntriesRequest{StudentId: id})
		if id != "" {
			s.want("the entries for whom she does not decide", err, codes.PermissionDenied, "student")
		} else if err != nil || out.Offered {
			t.Errorf("nobody to decide for: %v %v", out, err)
		}
	}
	_, err := s.phones.GetPhoneEntries(s.as(andrea), &commv1.GetPhoneEntriesRequest{StudentId: "x"})
	s.want("no child", err, codes.InvalidArgument, "student_id")
	_, err = s.phones.GetPhoneList(s.as(lukas), &commv1.GetPhoneListRequest{})
	s.want("a teacher without a child", err, codes.PermissionDenied, "list")
}

// Two people who enter the last number at once: one is refused.
func TestPhoneNumbers_atOnce(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	if err := s.setPhones(true, byLevel, 1); err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		who := []string{mirjam, andrea}[i%2]
		wg.Go(func() { errs[i] = s.enterPhone(who, leo, "Mami", fmt.Sprintf("+4179000112%d", i)) })
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else {
			s.want("the others", err, codes.FailedPrecondition, "full")
		}
	}
	if n := get[int](s, `SELECT count(*)::int FROM phone_entries`); done != 1 || n != 1 {
		t.Errorf("%d released, %d entries", done, n)
	}
}

// UJ-04.E61 (Go): a pickup restriction hides the list with the child and the person's number, in every role, and forbids entries, also for old ones.
func TestPhoneNumbers_restriction(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	s.phone(reto, "MOBILE", retoCell)
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	s.mustEnter(sandra, mael, "Papi", retoCell)                       // his number of the contact data
	s.mustEnter(reto, mael, "Arbeit", "+41440004342")                 // he entered it himself
	s.exec(`DELETE FROM guardian_phones WHERE number = $1`, retoCell) // the office has another one now
	s.mustEnter(marcoA, ben, "Papi", "+41790003355")
	s.ban(mael, s.guardian(reto), "")

	list := "Leo Keller: Mami +41790001122 | Mael Wyss: Mami +41790002211"
	s.eq("Sandra", s.phoneList(sandra), list)
	s.eq("a teacher", s.schoolList(lukas), "Ben Aeschlimann: Papi +41790003355 | "+list)
	s.eq("Reto", s.phoneList(reto), "by phone")
	s.want("Reto enters", s.enterPhone(reto, mael, "Papi", "+41790009999"), codes.PermissionDenied, "student")
	_, err := s.phones.RemovePhoneEntry(s.as(reto), &commv1.RemovePhoneEntryRequest{IdempotencyKey: key(), EntryId: s.entry(mael, "Mami").Id})
	s.want("Reto withdraws", err, codes.PermissionDenied, "student")
	if out, err := s.phones.GetPhoneEntries(s.as(reto), &commv1.GetPhoneEntriesRequest{}); err != nil || out.Offered {
		t.Errorf("Reto's entries: %v %v", out, err)
	}
	if e := s.entry(mael, "Papi"); !e.Hidden || !s.entry(mael, "Arbeit").Hidden || s.entry(mael, "Mami").Hidden {
		t.Errorf("the office does not see which are hidden: %v", e)
	}
	s.phone(reto, "WORK", "+41440004343")
	s.want("his number once more", s.enterPhone(sandra, mael, "Geschäft", "+41440004343"), codes.FailedPrecondition, "restricted")

	// The same as a teacher and as the office: the lists of the other levels stay.
	for _, roles := range []int{5, 9} { // guardian with teacher, guardian with secretary
		s.exec(`UPDATE users SET roles = $2 WHERE user_id = $1::uuid`, s.user(reto), roles)
		s.eq("Reto on the staff", s.schoolList(reto), "Ben Aeschlimann: Papi +41790003355")
		s.want("Reto enters for the school", s.enterPhone(reto, mael, "Papi", "+41790009999"), codes.PermissionDenied, "student")
		out, err := s.phones.GetPhoneEntries(s.as(reto), &commv1.GetPhoneEntriesRequest{StudentId: mael})
		if err == nil {
			t.Errorf("Reto reads the entries: %v", out)
		}
	}
	if err := s.enterPhone(reto, ben, "Büro", "+41440009999"); err != nil {
		t.Errorf("for another child he acts as the office: %v", err)
	}

	// A person without an account, by her name on the list or in the emergency contacts.
	s.exec(`INSERT INTO emergency_contacts (student_id, contact_id, place, name, relationship, phones, phone_kinds, set_at)
		VALUES ($1::uuid, uuidv7(), 9, 'Karl Hug', 'Onkel', '{+41790007777}', '{MOBILE}', '2026-01-01')`, leo)
	s.ban(leo, "", "Karl Hug")
	s.want("by the emergency contact", s.enterPhone(mirjam, leo, "Onkel", "+41790007777"), codes.FailedPrecondition, "restricted")
	s.want("by the name", s.enterPhone(mirjam, leo, "Hug Karl", "+41790008888"), codes.FailedPrecondition, "restricted")
	s.mustEnter(mirjam, leo, "Tante", "+41790008888")
}

// UJ-04.E53 (Go): whom a list is for and how many numbers a child has are settings; other readers mean that everybody is asked again and told.
func TestPhoneNumbers_settings(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.exec(`UPDATE student_enrollments SET class_id = $1::uuid WHERE student_id = $2::uuid`, s.class("5./6. Klasse"), mael)
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	s.want("no such list", s.setPhones(true, 9, 3), codes.InvalidArgument, "phone_list_per")
	s.want("too many", s.setPhones(true, byLevel, 6), codes.InvalidArgument, "phone_list_entries")
	if err := s.setPhones(true, byLevel, 1); err != nil {
		t.Fatal(err)
	}
	s.eq("fewer entries leave what is there", s.phoneList(sandra), "Leo Keller: Mami +41790001122 | Mael Wyss: Mami +41790002211")
	s.run()
	s.exec(`DELETE FROM notifications`)
	if err := s.setPhones(true, byClass, 1); err != nil {
		t.Fatal(err)
	}
	s.eq("other readers", s.schoolList(karin), "")
	s.run()
	s.wantTold(mirjam, "Die Schule hat die Liste zum Abmachen geändert. Die Nummern von Leo stehen nicht mehr darauf. Gibt es die Liste noch, kannst du sie neu freigeben.")
	s.wantTold(sandra, "Die Schule hat die Liste zum Abmachen geändert. Die Nummern von Mael stehen nicht mehr darauf. Gibt es die Liste noch, kannst du sie neu freigeben.")
	s.want("the text of before", s.enterPhone(mirjam, leo, "Mami", mirjamCell), codes.Aborted, "stale")
	for who, student := range map[string]string{mirjam: leo, sandra: mael} {
		_, err := s.phones.SavePhoneEntry(s.as(who), &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: student, Label: "Mami", Number: mirjamCell, TextVersion: 2, Per: byClass})
		if err != nil {
			t.Fatal(err)
		}
	}
	s.eq("a class of her own", s.phoneList(sandra), "Mael Wyss: Mami +41790001122")
	if out, err := s.phones.GetPhoneList(s.as(sandra), &commv1.GetPhoneListRequest{}); err != nil || out.Groups[0].Name != "5./6. Klasse" {
		t.Errorf("the list of a class: %v %v", out, err)
	}
	if err := s.setPhones(false, byClass, 1); err != nil {
		t.Fatal(err)
	}
	s.eq("not offered", s.phoneList(sandra), "not offered")
	s.eq("nor to the school", s.schoolList(lukas), "")
	s.want("entering", s.enterPhone(mirjam, leo, "Mami", mirjamCell), codes.FailedPrecondition, "not_offered")
	if out, err := s.phones.GetPhoneEntries(s.as(mirjam), &commv1.GetPhoneEntriesRequest{}); err != nil || out.Offered {
		t.Errorf("the entries: %v %v", out, err)
	}
	_, err := s.phones.ExportPhoneListPdf(s.as(lukas), &commv1.ExportPhoneListPdfRequest{})
	s.want("the file", err, codes.FailedPrecondition, "not_offered")
}

// UJ-04.S12 (Go): the entries follow the child to another level, end when she leaves or the right of who released them ends, and only who released or
// withdrew when stays for a year, without the number.
func TestPhoneNumbers_followTheChild(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	s.mustEnter(andrea, mael, "Büro", "+41440009999")
	// Leo's grade is now one of another level.
	s.exec(`UPDATE student_enrollments SET grade = 1 WHERE student_id = $1::uuid`, leo)
	s.eq("the level he left", s.phoneList(sandra), "Mael Wyss: Mami +41790002211, Büro +41440009999")
	s.eq("the level he came to", s.phoneList(marcoA), "Leo Keller: Mami +41790001122")

	before := get[int](s, `SELECT count(*)::int FROM domain_events WHERE type = 'schulkern.comm.v1.PhoneListChanged'`)
	if _, err := s.people.SetGuardianFlags(s.as(karin), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(), StudentId: mael, GuardianId: s.guardian(sandra),
		Flags: &corev1.GuardianFlags{InfoOnly: true}}); err != nil {
		t.Fatal(err)
	}
	s.eq("she decides no more", s.phoneList(reto), "Mael Wyss: Büro +41440009999")
	if after := get[int](s, `SELECT count(*)::int FROM domain_events WHERE type = 'schulkern.comm.v1.PhoneListChanged'`); after != before+1 {
		t.Errorf("%d events for the open lists", after-before)
	}

	// Mael's last day is today: tomorrow he is on no list, and the look in the morning deletes his entries.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-09-22') WHERE student_id = $1::uuid`, mael)
	s.clock.Set(time.Date(2026, 9, 22, 0, 30, 0, 0, clock.Zurich))
	s.eq("gone at midnight", s.schoolList(karin), "Leo Keller: Mami +41790001122")
	s.clock.Set(time.Date(2026, 9, 22, 6, 0, 0, 0, clock.Zurich))
	s.run()
	if n := get[int](s, `SELECT count(*)::int FROM phone_entries WHERE student_id = $1::uuid`, mael); n != 0 {
		t.Errorf("%d entries of a child who left", n)
	}
	s.want("for a child who left", s.enterPhone(andrea, mael, "Büro", "+41440009999"), codes.PermissionDenied, "student")
	s.eq("what is kept", s.phoneLog(), "RELEASED "+mirjam+", RELEASED "+sandra+", RELEASED "+andrea+", ENDED -, ENDED -")

	// The summer after the last year nobody has left; a year after the end the log goes, but not that of an entry that is still there.
	s.clock.Set(time.Date(2027, 7, 20, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("in the holidays", s.phoneList(mirjam), "Leo Keller: Mami +41790001122")
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Mittelstufe' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-16,2028-07-08)', 6, class_id FROM classes WHERE name = 'Mittelstufe'`, leo)
	s.clock.Set(time.Date(2027, 9, 21, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("within the year", s.phoneLog(), "RELEASED "+mirjam+", RELEASED "+sandra+", RELEASED "+andrea+", ENDED -, ENDED -")
	s.clock.Set(time.Date(2027, 9, 23, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("a year later", s.phoneLog(), "RELEASED "+mirjam)
	s.eq("and Leo in his new level", s.phoneList(mirjam), "Leo Keller: Mami +41790001122")
	s.pool.Close()
	if err := comm.PhonesJob(s.pool, s.clock); err == nil {
		t.Error("without a database the look runs again")
	}
}

// Between the first day of a school year and the last import of its classes no entry is lost, and the parents and the office go on entering numbers (#499).
// Whoever leaves within the year loses hers at once all the same.
func TestPhoneNumbers_betweenTwoYears(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	morning := func(year int, month time.Month, day int) {
		t.Helper()
		s.clock.Set(time.Date(year, month, day, 6, 0, 0, 0, clock.Zurich))
		s.run()
		// Every change of a link or an enrolment looks too.
		if err := pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error { return s.hooks.PeopleChanged(context.Background(), tx, s.clock.Now(), leo) }); err != nil {
			t.Fatal(err)
		}
	}
	entries := func() string {
		return get[string](s, `SELECT coalesce(string_agg(s.first_name || ' ' || e.label, ', ' ORDER BY s.first_name, e.label), '') FROM phone_entries e JOIN students s USING (student_id)`)
	}
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	morning(2027, 8, 17)
	s.eq("without a class", entries(), "Leo Mami, Mael Mami")
	s.eq("the list of the office", s.schoolList(karin), "Leo Keller: Mami +41790001122 | Mael Wyss: Mami +41790002211")
	s.mustEnter(mirjam, leo, "Festnetz", "+41440009998")
	s.mustEnter(andrea, mael, "Büro", "+41440009999")
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-20,2028-07-08)', 6, class_id FROM classes WHERE name = 'Neu'`, leo)
	morning(2027, 9, 18)
	s.eq("half imported", entries(), "Leo Festnetz, Leo Mami, Mael Büro, Mael Mami")
	s.mustEnter(sandra, mael, "Oma", "+41440009997")
	morning(2027, 9, 19)
	s.eq("once the year is settled", entries(), "Leo Festnetz, Leo Mami")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-10-04') WHERE student_id = $1::uuid AND active_period @> DATE '2027-10-04'`, leo)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-09-20,2028-07-08)', 6, class_id FROM classes WHERE name = 'Neu'`, mael)
	morning(2027, 10, 4)
	s.eq("he left within the year", entries(), "")
}

// The import enters the first children in the holidays, from that day on: the others keep their entries until school has gone on for a month.
func TestPhoneNumbers_importedInTheHolidays(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-08)', '2026-08-17')`)
	s.exec(`INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28'`)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-07-05,2028-07-08)', 6, class_id FROM classes WHERE name = 'Neu'`, leo)
	for _, day := range []time.Time{time.Date(2027, 8, 5, 6, 0, 0, 0, clock.Zurich), time.Date(2027, 9, 14, 6, 0, 0, 0, clock.Zurich)} {
		s.clock.Set(day)
		s.run()
		s.eq(day.Format(time.DateOnly), get[string](s, `SELECT string_agg(s.first_name, ' ' ORDER BY s.first_name) FROM phone_entries JOIN students s USING (student_id)`), "Leo Mael")
	}
	s.clock.Set(time.Date(2027, 9, 15, 6, 0, 0, 0, clock.Zurich))
	s.run()
	s.eq("a month after school began", get[string](s, `SELECT string_agg(s.first_name, ' ') FROM phone_entries JOIN students s USING (student_id)`), "Leo")
}

// Who agreed to the list of a class agreed to other readers: nothing of it is shown, and the look in the morning ends it.
func TestPhoneNumbers_theOldList(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.exec(`INSERT INTO phone_list_consents (guardian_id, student_id, kind, number, text_version, granted_on) VALUES ($1::uuid, $2::uuid, 'MOBILE', $3, 1, '2026-09-01')`, s.guardian(mirjam), leo, mirjamCell)
	s.eq("her list", s.phoneList(mirjam), "")
	if err := comm.PhonesJob(s.pool, s.clock); err != nil {
		t.Fatal(err)
	}
	s.eq("what is kept", get[string](s, `SELECT string_agg(granted_on || '/' || coalesce(ended_on::text, '-') || '/' || (number IS NULL), ' ') FROM phone_list_consents`), "2026-09-01/2026-09-21/true")
}

// UJ-04.S64 (Go): the page with the day, for a guardian her list, for the staff what they chose, one audit row without a name.
func TestPhoneNumbers_pdf(t *testing.T) {
	s := newSite(t)
	leo, mael, ben := s.student("Leo", "Keller"), s.student("Mael", "Wyss"), s.student("Ben", "Aeschlimann")
	s.exec(`INSERT INTO sites (name) VALUES ('Lernwil')`)
	spielhausen := get[string](s, `INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	s.exec(`UPDATE classes SET site_id = $1::uuid WHERE name IN ('Basisstufe', '3./4. Klasse')`, spielhausen)
	pdf := func(who string, req *commv1.ExportPhoneListPdfRequest) string {
		t.Helper()
		out, err := s.phones.ExportPhoneListPdf(s.as(who), req)
		if err != nil {
			t.Fatal(err)
		}
		if out.FileName != "telefonnummern-zum-abmachen-2026-09-21.pdf" {
			t.Errorf("the file is %q", out.FileName)
		}
		return string(pdftest.Plain(out.Data))
	}
	_, err := s.phones.ExportPhoneListPdf(s.as(karin), &commv1.ExportPhoneListPdfRequest{})
	s.want("nobody released one", err, codes.FailedPrecondition, "empty")
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Sandra", sandraCell)
	s.mustEnter(marcoA, ben, "Papi", "+41790003355")
	list, err := s.phones.GetPhoneList(s.as(mirjam), &commv1.GetPhoneListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	level := list.Groups[0].Name
	file := pdf(mirjam, &commv1.ExportPhoneListPdfRequest{ListId: list.ListId})
	for _, text := range []string{"Standort", "Spielhausen", level, "Stand: 21.09.2026", "2 Kinder", "Leo Keller", "Mami", "+41 79 000 11 22", "Mael Wyss"} {
		if !strings.Contains(file, text) {
			t.Errorf("no %q in Mirjam's file", text)
		}
	}
	if strings.Contains(file, "Aeschlimann") {
		t.Error("a child of another level is in Mirjam's file")
	}
	file = pdf(mirjam, &commv1.ExportPhoneListPdfRequest{ListId: list.ListId, Search: &commonv1.ListSearch{Text: "wyss", Ids: []string{mael, ben}}})
	if !strings.Contains(file, "Mael Wyss") || strings.Contains(file, "Leo Keller") || strings.Contains(file, "Aeschlimann") || !strings.Contains(file, "1 Kind") || !strings.Contains(file, "wyss") {
		t.Error("the file of a search")
	}
	_, err = s.phones.ExportPhoneListPdf(s.as(mirjam), &commv1.ExportPhoneListPdfRequest{ListId: list.ListId, Search: &commonv1.ListSearch{Text: strings.Repeat("a", 101)}})
	s.want("a long search", err, codes.InvalidArgument, "search")
	_, err = s.phones.ExportPhoneListPdf(s.as(marcoA), &commv1.ExportPhoneListPdfRequest{ListId: list.ListId})
	s.want("the file of another level", err, codes.PermissionDenied, "list")
	if n := get[int](s, `SELECT count(*)::int FROM admin_audit_log WHERE action = 'NUMBER_LIST_PRINTED'`); n != 0 {
		t.Errorf("%d audit rows of a guardian", n)
	}
	file = pdf(lukas, &commv1.ExportPhoneListPdfRequest{SiteId: spielhausen})
	if !strings.Contains(file, "Ben Aeschlimann") || !strings.Contains(file, level) || !strings.Contains(file, "3 Kinder") {
		t.Error("the file of the site is not whole")
	}
	id := strings.Split(list.ListId, ".")
	if file = pdf(lukas, &commv1.ExportPhoneListPdfRequest{SiteId: id[0], LevelId: id[1]}); strings.Contains(file, "Aeschlimann") {
		t.Error("another level is in the file")
	}
	if got := get[string](s, `SELECT after_value FROM admin_audit_log WHERE action = 'NUMBER_LIST_PRINTED' ORDER BY entry_id LIMIT 1`); got != `{"site":"Spielhausen","children":3,"of":3}` {
		t.Errorf("the trail: %s", got)
	}
	pdf(lukas, &commv1.ExportPhoneListPdfRequest{SiteId: spielhausen, Search: &commonv1.ListSearch{Text: "wyss", Ids: []string{mael}}})
	if got := get[string](s, `SELECT after_value FROM admin_audit_log WHERE action = 'NUMBER_LIST_PRINTED' ORDER BY entry_id DESC LIMIT 1`); got != `{"site":"Spielhausen","children":1,"of":3}` {
		t.Errorf("the trail of a search: %s", got)
	}
	// The choice of the filter is kept like for every list.
	if head, err := s.phones.GetSchoolPhoneList(s.as(lukas), &commv1.GetSchoolPhoneListRequest{}); err != nil || len(head.Head.Sites) != 2 || head.CanEnter || head.Per != byLevel {
		t.Errorf("the filter: %v %v", head, err)
	}
}

// What the notices of an entry say: whose child, never the label or the number.
func TestPhoneNumbers_notices(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.mustEnter(andrea, leo, "Mami", mirjamCell)
	e := s.entry(leo, "Mami")
	if _, err := s.phones.SavePhoneEntry(s.as(andrea), &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: leo, EntryId: e.Id, Version: e.Version, Label: "Mama", Number: mirjamCell, TextVersion: 2, Per: byLevel}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.phones.RemovePhoneEntry(s.as(andrea), &commv1.RemovePhoneEntryRequest{IdempotencyKey: key(), EntryId: e.Id}); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.wantTold(mirjam, "Für Leo steht eine neue Telefonnummer auf der Liste zum Abmachen. Du kannst sie jederzeit zurückziehen.", "Eine Telefonnummer von Leo auf der Liste zum Abmachen wurde geändert.",
		"Eine Telefonnummer von Leo steht nicht mehr auf der Liste zum Abmachen.")
}

// change sends an entry again as somebody has read it, with another label or number.
func (s *site) changePhone(email string, e *commv1.PhoneEntry, student, label, number string) error {
	_, err := s.phones.SavePhoneEntry(s.as(email), &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: student, EntryId: e.Id, Version: e.Version, Label: label,
		Number: number, TextVersion: 2, Per: byLevel})
	return err
}

// REQ-CUST-SAFE-012 (Go): whose number it is stays with the number. Another label brings no number of a restricted person back, whoever changes it and when.
func TestPhoneNumbers_restrictionOutlivesTheLabel(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	const work = "+41440004342"
	s.phone(reto, "MOBILE", retoCell)
	s.mustEnter(sandra, mael, "Papi", retoCell) // his by the contact data of that day
	s.mustEnter(reto, mael, "Arbeit", work)     // he entered it himself
	s.exec(`DELETE FROM guardian_phones WHERE number = $1`, retoCell)
	// Before there is a restriction Sandra and the office give them other labels.
	if err := s.changePhone(sandra, s.entry(mael, "Arbeit"), mael, "Büro", work); err != nil {
		t.Fatal(err)
	}
	if err := s.changePhone(andrea, s.entry(mael, "Papi"), mael, "Vater", retoCell); err != nil {
		t.Fatal(err)
	}
	s.eq("before", s.phoneList(sandra), "Mael Wyss: Vater "+retoCell+", Büro "+work)
	s.ban(mael, s.guardian(reto), "")
	s.eq("with the restriction", s.phoneList(sandra), "")
	for label, number := range map[string]string{"Büro": work, "Vater": retoCell} {
		for _, who := range []string{sandra, andrea} {
			s.want(who+" gives "+label+" another label", s.changePhone(who, s.entry(mael, label), mael, "Mami", number), codes.FailedPrecondition, "restricted")
		}
	}
	// Another number is hers.
	if err := s.changePhone(sandra, s.entry(mael, "Büro"), mael, "Mami", sandraCell); err != nil {
		t.Fatal(err)
	}
	s.eq("her own", s.phoneList(sandra), "Mael Wyss: Mami "+sandraCell)
}

// REQ-CUST-SAFE-012 (Go): a restriction for one child takes nobody the numbers of another: he keeps and withdraws them, though he reads no list with both.
func TestPhoneNumbers_restrictionOfASibling(t *testing.T) {
	s := newSite(t)
	mael, leo := s.student("Mael", "Wyss"), s.student("Leo", "Keller") // on one list
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		VALUES ($1::uuid, $2::uuid, true, true, false, true, false, false, '[2026-01-01,)')`, leo, s.guardian(reto))
	s.mustEnter(reto, leo, "Papi", retoCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	s.ban(mael, s.guardian(reto), "")
	s.eq("the list", s.phoneList(reto), "by phone")
	out, err := s.phones.GetPhoneEntries(s.as(reto), &commv1.GetPhoneEntriesRequest{})
	if err != nil || len(out.Children) != 1 || out.Children[0].StudentId != leo || len(out.Children[0].Entries) != 1 {
		t.Fatalf("his entries: %v %v", out, err)
	}
	if _, err := s.phones.RemovePhoneEntry(s.as(reto), &commv1.RemovePhoneEntryRequest{IdempotencyKey: key(), EntryId: out.Children[0].Entries[0].Id}); err != nil {
		t.Errorf("he withdraws it: %v", err)
	}
	s.eq("withdrawn", s.schoolList(lukas), "Mael Wyss: Mami "+sandraCell)
}

// UJ-04.S64 (Go): she confirms what she has read; an entry that came or changed meanwhile stays new.
func TestPhoneNumbers_confirmsWhatSheRead(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo", "Keller")
	s.mustEnter(andrea, leo, "Mami", mirjamCell)
	s.mustEnter(andrea, leo, "Büro", "+41440001122")
	read := func(e *commv1.PhoneEntry) *commv1.ReadPhoneEntry {
		return &commv1.ReadPhoneEntry{Id: e.Id, Version: e.Version}
	}
	seen := []*commv1.ReadPhoneEntry{read(s.entry(leo, "Mami")), read(s.entry(leo, "Büro"))}
	if err := s.changePhone(andrea, s.entry(leo, "Büro"), leo, "Büro", "+41440001199"); err != nil {
		t.Fatal(err)
	}
	s.mustEnter(andrea, leo, "Gotte", "+41790001133")
	confirm := func(who string, entries []*commv1.ReadPhoneEntry) error {
		_, err := s.phones.ConfirmPhoneEntries(s.as(who), &commv1.ConfirmPhoneEntriesRequest{IdempotencyKey: key(), Entries: entries})
		return err
	}
	if err := confirm(mirjam, seen); err != nil {
		t.Fatal(err)
	}
	fresh := func() string {
		t.Helper()
		out, err := s.phones.GetPhoneEntries(s.as(mirjam), &commv1.GetPhoneEntriesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, c := range out.Children {
			for _, e := range c.Entries {
				if e.New {
					labels = append(labels, e.Label)
				}
			}
		}
		return strings.Join(labels, " ")
	}
	s.eq("still new", fresh(), "Büro Gotte")
	if err := confirm(sandra, []*commv1.ReadPhoneEntry{read(s.entry(leo, "Gotte"))}); err != nil || s.count("phone_entry_seen") != 1 {
		t.Errorf("somebody else's child: %v", err)
	}
	s.want("no ID", confirm(mirjam, []*commv1.ReadPhoneEntry{{Id: "x"}}), codes.InvalidArgument, "entries")
	s.want("too many", confirm(mirjam, make([]*commv1.ReadPhoneEntry, 101)), codes.InvalidArgument, "entries")
}

// REQ-CUST-COMM-017 (Go): custody that ends while the guardian releases a number leaves no entry of hers, whichever of the two comes first.
func TestPhoneNumbers_custodyEndsAtTheSameMoment(t *testing.T) {
	for name, c := range map[string]struct {
		hold      string // where the first one stands still
		saveFirst bool
	}{
		"the entry first":   {`BEFORE INSERT ON phone_entries FOR EACH ROW`, true},
		"the custody first": {`BEFORE INSERT ON phone_entry_log FOR EACH ROW`, false}, // her other entry has just ended
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			mael := s.student("Mael", "Wyss")
			s.mustEnter(sandra, mael, "Mami", sandraCell)
			mother, admin, link := s.as(sandra), s.as(karin), s.guardian(sandra)
			var entered, changed error
			var wg sync.WaitGroup
			defer wg.Wait()
			release := testfx.Hold(t, s.pool, c.hold)
			defer release()
			save := func() {
				_, entered = s.phones.SavePhoneEntry(mother, &commv1.SavePhoneEntryRequest{IdempotencyKey: key(), StudentId: mael, Label: "Büro", Number: "+41440002211",
					TextVersion: 2, Per: byLevel})
			}
			end := func() {
				_, changed = s.people.SetGuardianFlags(admin, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(), StudentId: mael, GuardianId: link,
					Flags: &corev1.GuardianFlags{AcademicView: true}})
			}
			first, second := end, save
			if c.saveFirst {
				first, second = save, end
			}
			wg.Go(first)
			testfx.Eventually(t, "the first one stands still", testfx.Waiting(t, s.pool, 1))
			var over atomic.Bool
			wg.Go(func() { second(); over.Store(true) })
			waits := testfx.Waiting(t, s.pool, 2)
			testfx.Eventually(t, "the second one waits or is through", func() bool { return over.Load() || waits() })
			release()
			wg.Wait()
			if changed != nil {
				t.Fatalf("the change of the rights: %v", changed)
			}
			if c.saveFirst && entered != nil {
				t.Errorf("the entry before it: %v", entered)
			} else if !c.saveFirst {
				s.want("the entry after it", entered, codes.PermissionDenied, "student")
			}
			if n := s.count("phone_entries"); n != 0 {
				t.Errorf("%d entries of a guardian without custody", n)
			}
		})
	}
}

// REQ-CUST-SAFE-012: a restriction that begins later keeps the list from whoever it names from today on, as every other page does.
func TestPhoneNumbers_aRestrictionThatBeginsLater(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo", "Keller"), s.student("Mael", "Wyss")
	s.mustEnter(mirjam, leo, "Mami", mirjamCell)
	s.mustEnter(sandra, mael, "Mami", sandraCell)
	if got := s.phoneList(reto); !strings.Contains(got, sandraCell) {
		t.Fatalf("before the restriction: %s", got)
	}
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		VALUES ($1::uuid, $2::uuid, 'KESB 2026-2', '[2027-06-01,)', '2026-01-01')`, mael, s.guardian(reto))
	s.eq("Reto", s.phoneList(reto), "by phone")
	s.want("Reto enters", s.enterPhone(reto, mael, "Papi", "+41790009999"), codes.PermissionDenied, "student")
}
