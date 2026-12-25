package people_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The contact and statistics data of slice 1A.10 (UJ-17.S58, S59, S60, E30).

// The published example of the Central Compensation Office, the only AHV number the repository holds.
const exampleAHV = "756.1234.5678.97"

func (s *site) withKeys() *crypto.Keys {
	s.t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		s.t.Fatal(err)
	}
	s.svc.WithFieldKeys(keys)
	return keys
}

func TestNormalizeAHV_checkDigit(t *testing.T) {
	for in, want := range map[string]string{
		exampleAHV:          "7561234567897",
		"7561234567897":     "7561234567897",
		" 756 1234 5678 97": "7561234567897",
		"756.1234.5678.90":  "", // the wrong check digit (UJ-17.E30)
		"756.1234.5678.9":   "", // too short
		"757.1234.5678.97":  "", // not 756
		"756.1234.5678.9x":  "",
		"":                  "",
	} {
		got, ok := people.NormalizeAHV(in)
		if got != want || ok != (want != "") {
			t.Errorf("NormalizeAHV(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if people.FormatAHV("7561234567897") != exampleAHV {
		t.Fatal(people.FormatAHV("7561234567897"))
	}
}

func TestNormalizePhone_E164(t *testing.T) {
	for in, want := range map[string]string{
		"079 000 11 22":        "+41790001122",
		"044 000 33 44":        "+41440003344",
		"+41 79 000 11 22":     "+41790001122",
		"0041 79 000 11 22":    "+41790001122",
		"+41 (0)79 000 11 22":  "+41790001122",
		"0041 (0)79 000 11 22": "+41790001122",
		"0041790001122":        "+41790001122",
		"079/000.11-22":        "+41790001122",
		"+49 30 1234567":       "+49301234567",
		"044 abc":              "", // UJ-17.E30
		"079 000 11":           "", // a Swiss number has nine digits
		"12345":                "",
		"+0 12 345 67 89":      "",
	} {
		got, ok := people.NormalizePhone(in)
		if got != want || ok != (want != "") {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, err := people.CheckPhones([]people.Phone{{Kind: "MOBILE", Number: "1"}, {Kind: "MOBILE"}}); !errors.Is(err, people.ErrInvalid) {
		t.Fatalf("a repeated kind: %v", err)
	}
	if _, err := people.CheckPhones([]people.Phone{{Kind: "FAX", Number: "079 000 11 22"}}); !errors.Is(err, people.ErrInvalid) {
		t.Fatalf("an unknown kind: %v", err)
	}
}

func TestCheckAddress_typeS(t *testing.T) {
	ok := people.Address{Street: " Seefeldstrasse ", BuildingNumber: "42", PostalCode: "8008", Town: "Zürich", CountryCode: "ch"}
	got, err := people.CheckAddress(ok)
	if err != nil || got.Street != "Seefeldstrasse" || got.CountryCode != "CH" || got.String() != "Seefeldstrasse 42, 8008 Zürich, CH" {
		t.Fatalf("%+v, %v", got, err)
	}
	// Street and building number are optional; postal code, town and country are not.
	if _, err := people.CheckAddress(people.Address{PostalCode: "1700", Town: "Fribourg", CountryCode: "CH"}); err != nil {
		t.Fatal(err)
	}
	for field, a := range map[string]people.Address{
		"postal_code":     {Street: "Seefeldstrasse", Town: "Zürich", CountryCode: "CH"},
		"town":            {PostalCode: "8008", CountryCode: "CH"},
		"country_code":    {PostalCode: "8008", Town: "Zürich", CountryCode: "Schweiz"},
		"street":          {Street: strings.Repeat("s", 71), PostalCode: "8008", Town: "Zürich", CountryCode: "CH"},
		"building_number": {BuildingNumber: strings.Repeat("1", 17), PostalCode: "8008", Town: "Zürich", CountryCode: "CH"},
		"town ":           {PostalCode: "8008", Town: strings.Repeat("Z", 36), CountryCode: "CH"},
	} {
		if _, err := people.CheckAddress(a); err == nil || !strings.HasSuffix(err.Error(), strings.TrimSpace(field)) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if a, err := people.CheckAddress(people.Address{}); err != nil || !a.Empty() {
		t.Fatalf("no address: %v", err)
	}
}

// statistics is Nora's statistics as the form of UJ-17.S58 sends them.
func noraStatistics(n int, id, ahv string) *corev1.UpdateStudentRequest {
	req := norahUpdate(n, "Norah", nil)
	req.Id = id
	req.Statistics = &corev1.StudentStatistics{Sex: "F", Nationality: "CH", FirstLanguage: "de", AhvNumber: ahv, CurriculumStatus: "REGULAR"}
	return req
}

// UJ-17.S58 (Go): the statistics are saved without a reason; the AHV number is sealed with its
// student's AAD, a ciphertext copied to another student fails to open, and the one audit row names
// the changed fields with the AHV number only as changed.
func TestStatistics_sealedAndAudited(t *testing.T) {
	s := newSite(t)
	keys := s.withKeys()
	ctx, bg := s.as("UP-09"), context.Background()
	nora := s.nora()
	if _, err := s.svc.UpdateStudent(ctx, noraStatistics(1, nora, exampleAHV)); err != nil {
		t.Fatal(err)
	}
	st := s.person(nora).GetStatistics()
	if st.GetSex() != "F" || st.GetNationality() != "CH" || st.GetFirstLanguage() != "de" || st.GetCurriculumStatus() != "REGULAR" ||
		st.GetAhvNumber() != exampleAHV {
		t.Fatalf("statistics: %v", st)
	}
	// Sealed: the digits are not in the column; the AAD binds it to Nora's row and the field.
	var sealed []byte
	if err := s.pool.QueryRow(bg, `SELECT ahv_number_sealed FROM students WHERE student_id = $1::uuid`, nora).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "7561234567897") {
		t.Fatal("the AHV number is stored in plain text")
	}
	if got, err := people.OpenAHV(keys, nora, sealed); err != nil || got != "7561234567897" {
		t.Fatalf("OpenAHV = %q, %v", got, err)
	}
	// Transplanted to Leo: it does not open, and his page fails closed instead of showing a number.
	leo := s.student("Leo", "Keller")
	if _, err := people.OpenAHV(keys, leo, sealed); !errors.Is(err, crypto.ErrOpen) {
		t.Fatalf("a transplanted ciphertext opened: %v", err)
	}
	if _, err := s.pool.Exec(bg, `UPDATE students SET ahv_number_sealed = $2 WHERE student_id = $1::uuid`, leo, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: leo}); code(err) != codes.Internal {
		t.Fatalf("Leo's page with Nora's ciphertext: %v", err)
	}
	// Given up by the operator, it counts as none: the page opens, and the office enters the number anew.
	if _, err := s.pool.Exec(bg, `UPDATE students SET ahv_number_sealed = $2 WHERE student_id = $1::uuid`, leo, crypto.GiveUp(sealed)); err != nil {
		t.Fatal(err)
	}
	if got := s.person(leo).GetStatistics().GetAhvNumber(); got != "" {
		t.Fatalf("a number that was given up shows as %q", got)
	}
	var filled []string
	if err := pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) (err error) {
		filled, err = people.FillStatistics(bg, tx, keys, leo, people.Statistics{AHV: "7561234567897"})
		return err
	}); err != nil || !slices.Contains(filled, people.FieldAHV) || s.person(leo).GetStatistics().GetAhvNumber() != exampleAHV {
		t.Fatalf("entered anew: %v, %v, %q", filled, err, s.person(leo).GetStatistics().GetAhvNumber())
	}

	// One audit row, no reason, no override, the AHV number as changed and nowhere its digits.
	var before, after, reason string
	var override bool
	if err := s.pool.QueryRow(bg, `
		SELECT coalesce(before_value, ''), after_value, coalesce(reason, ''), override FROM admin_audit_log
		WHERE action = 'STATISTICS_CHANGED' AND subject_id = $1::uuid AND field = 'statistics'`, nora).Scan(&before, &after, &reason, &override); err != nil {
		t.Fatal(err)
	}
	if after != "sex=F; nationality=CH; first_language=de; ahv_number=CHANGED; curriculum_status=REGULAR" || reason != "" || override {
		t.Fatalf("audit row: %q → %q (%q, %v)", before, after, reason, override)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE concat(before_value, after_value, reason) ~ '756'`); n != 0 {
		t.Fatalf("%d audit rows hold an AHV number", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid`, nora); n != 1 {
		t.Fatalf("%d audit rows for Nora", n)
	}
	// Nobody is notified: no event but the office's.
	if n := s.count(`SELECT count(*) FROM domain_events WHERE entity_id = $1::uuid AND NOT ('office' = ANY(scopes))`, nora); n != 0 {
		t.Fatalf("%d events beyond the office", n)
	}
	// The same again changes nothing; removing the number is audited without a value too.
	if _, err := s.svc.UpdateStudent(ctx, noraStatistics(2, nora, "7561234567897")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.UpdateStudent(ctx, noraStatistics(3, nora, "")); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE subject_id = $1::uuid AND after_value = 'ahv_number=CHANGED'`, nora); n != 1 {
		t.Fatalf("%d audit rows for the removal", n)
	}
	if n := s.count(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND ahv_number_sealed IS NULL`, nora); n != 1 {
		t.Fatal("the AHV number was not removed")
	}
}

// UJ-17.E30 (Go): a number without its check digit, an unknown value, and no field keys: nothing is saved.
// The caller writes the ID in capitals: the AHV number saved under it opens again.
func TestStatistics_anotherSpellingOfTheID(t *testing.T) {
	s := newSite(t)
	s.withKeys()
	nora := s.nora()
	if _, err := s.svc.UpdateStudent(s.as("UP-09"), noraStatistics(1, strings.ToUpper(nora), exampleAHV)); err != nil {
		t.Fatal(err)
	}
	if got := s.person(nora).GetStatistics().GetAhvNumber(); got != exampleAHV {
		t.Fatalf("the AHV number: %q", got)
	}
}

func TestStatistics_refused(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	nora := s.nora()
	if _, err := s.svc.UpdateStudent(ctx, noraStatistics(1, nora, exampleAHV)); code(err) != codes.FailedPrecondition {
		t.Fatalf("without field keys: %v", err)
	}
	s.withKeys()
	if _, err := s.svc.UpdateStudent(ctx, noraStatistics(2, nora, "756.1234.5678.90")); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "ahv_number") {
		t.Fatalf("a wrong check digit: %v", err)
	}
	req := noraStatistics(3, nora, "")
	req.Statistics.Sex = "X"
	if _, err := s.svc.UpdateStudent(ctx, req); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "sex") {
		t.Fatalf("an unknown sex: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM students WHERE student_id = $1::uuid AND (sex IS NOT NULL OR ahv_number_sealed IS NOT NULL)`, nora); n != 0 {
		t.Fatal("something was saved")
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Fatalf("%d audit rows", n)
	}
}

func mirjamContact(n int, id string) *corev1.UpdateGuardianContactRequest {
	return &corev1.UpdateGuardianContactRequest{IdempotencyKey: key(n), Id: id,
		Address: &corev1.Address{Street: "Seefeldstrasse", BuildingNumber: "42", PostalCode: "8008", Town: "Zürich", CountryCode: "CH"},
		Phones: []*corev1.Phone{
			{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: "079 000 11 22"},
			{Kind: corev1.PhoneKind_PHONE_KIND_WORK, Number: "044 000 33 44"},
		}}
}

// UJ-17.S59 (Go): the numbers are stored in E.164, the address in the household; both children's
// pages show them; one audit row with before and after; nobody is notified.
func TestGuardianContact(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-12") // the secretary's contact changes (PROFILES §3)
	mirjam, mirjamUser := s.guardian("mirjam@example.ch")
	if _, err := s.svc.UpdateGuardianContact(ctx, mirjamContact(1, mirjam)); err != nil {
		t.Fatal(err)
	}
	want := func(p *corev1.Person, a *corev1.Address, phones []*corev1.Phone) {
		t.Helper()
		if a.GetStreet() != "Seefeldstrasse" || a.GetBuildingNumber() != "42" || a.GetPostalCode() != "8008" || a.GetTown() != "Zürich" ||
			a.GetCountryCode() != "CH" || len(phones) != 2 || phones[0].GetKind() != corev1.PhoneKind_PHONE_KIND_MOBILE ||
			phones[0].GetNumber() != "+41790001122" || phones[1].GetKind() != corev1.PhoneKind_PHONE_KIND_WORK || phones[1].GetNumber() != "+41440003344" {
			t.Fatalf("%s: %v %v", p.GetFirstName(), a, phones)
		}
	}
	p := s.person(mirjam)
	want(p, p.GetAddress(), p.GetPhones())
	for _, child := range []string{s.nora(), s.student("Leo", "Keller")} {
		p := s.person(child)
		if len(p.GetGuardians()) != 1 {
			t.Fatalf("%s: %v", p.GetFirstName(), p.GetGuardians())
		}
		g := p.GetGuardians()[0]
		want(p, g.GetAddress(), g.GetPhones())
	}
	var before, after string
	if err := s.pool.QueryRow(context.Background(), `
		SELECT coalesce(before_value, ''), after_value FROM admin_audit_log WHERE action = 'CONTACT_CHANGED' AND subject_id = $1::uuid`, mirjam).
		Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	if before != "" || after != "Seefeldstrasse 42, 8008 Zürich, CH · MOBILE +41790001122 · WORK +41440003344" {
		t.Fatalf("audit row: %q → %q", before, after)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE $1 = ANY(scopes)`, "user:"+mirjamUser); n != 0 {
		t.Fatalf("%d events to Mirjam", n)
	}
	if n := s.count(`SELECT count(*) FROM background_jobs`); n != 0 {
		t.Fatalf("%d jobs (an email?)", n)
	}

	// A change of the household: the same household, a number removed; the address removed.
	req := mirjamContact(2, mirjam)
	req.Address.Town, req.Phones = "Zürich-Riesbach", req.Phones[:1]
	if _, err := s.svc.UpdateGuardianContact(ctx, req); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM households`); n != 1 {
		t.Fatalf("%d households", n)
	}
	if p := s.person(mirjam); p.GetAddress().GetTown() != "Zürich-Riesbach" || len(p.GetPhones()) != 1 {
		t.Fatalf("after the change: %v %v", p.GetAddress(), p.GetPhones())
	}
	if _, err := s.svc.UpdateGuardianContact(ctx, &corev1.UpdateGuardianContactRequest{IdempotencyKey: key(3), Id: mirjam}); err != nil {
		t.Fatal(err)
	}
	if p := s.person(mirjam); p.GetAddress() != nil || len(p.GetPhones()) != 0 {
		t.Fatalf("after removing: %v %v", p.GetAddress(), p.GetPhones())
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'CONTACT_CHANGED'`); n != 3 {
		t.Fatalf("%d audit rows", n)
	}
}

// UJ-17.E30 (Go): a phone number that is none and an address without a postal code: nothing is saved.
func TestGuardianContact_refused(t *testing.T) {
	s := newSite(t)
	ctx := s.as("UP-09")
	mirjam, _ := s.guardian("mirjam@example.ch")
	req := mirjamContact(1, mirjam)
	req.Phones[1].Number = "044 abc"
	if _, err := s.svc.UpdateGuardianContact(ctx, req); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "phone:WORK") {
		t.Fatalf("a bad number: %v", err)
	}
	req = mirjamContact(2, mirjam)
	req.Address.PostalCode = ""
	if _, err := s.svc.UpdateGuardianContact(ctx, req); code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "postal_code") {
		t.Fatalf("no postal code: %v", err)
	}
	req = mirjamContact(3, mirjam)
	req.Phones = append(req.Phones, &corev1.Phone{Number: "079 000 11 22"})
	if _, err := s.svc.UpdateGuardianContact(ctx, req); code(err) != codes.InvalidArgument {
		t.Fatalf("a number without a kind: %v", err)
	}
	// A student is no guardian.
	if _, err := s.svc.UpdateGuardianContact(ctx, mirjamContact(4, s.nora())); code(err) != codes.NotFound {
		t.Fatalf("a student: %v", err)
	}
	if n := s.count(`SELECT (SELECT count(*) FROM households) + (SELECT count(*) FROM guardian_phones) + (SELECT count(*) FROM admin_audit_log)`); n != 0 {
		t.Fatalf("%d rows saved", n)
	}
}

// UJ-17.S60 (Go): the class list of OS 7/8 by last name with the guardians' contacts, an info-only
// guardian's rights, no statistics and no AHV number; one audit row with the filter and the rows.
func TestExportClassList(t *testing.T) {
	s := newSite(t)
	s.withKeys()
	admin, secretary := s.as("UP-09"), s.as("UP-12")
	nora := s.nora()
	if _, err := s.svc.UpdateStudent(admin, noraStatistics(1, nora, exampleAHV)); err != nil {
		t.Fatal(err)
	}
	mirjam, _ := s.guardian("mirjam@example.ch")
	if _, err := s.svc.UpdateGuardianContact(admin, mirjamContact(2, mirjam)); err != nil {
		t.Fatal(err)
	}
	lara := s.student("Lara", "Wenger")
	philipp := s.id(`SELECT sg.guardian_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u USING (user_id)
		WHERE sg.student_id = $1::uuid AND u.first_name = 'Philipp'`, lara)
	if _, err := s.svc.SetGuardianFlags(admin, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(3), StudentId: lara, GuardianId: philipp,
		Flags: &corev1.GuardianFlags{InfoOnly: true}}); err != nil {
		t.Fatal(err)
	}
	before := s.count(`SELECT count(*) FROM admin_audit_log`)

	class := s.class("OS 7/8")
	got, err := s.svc.ExportClassList(secretary, &corev1.ExportClassListRequest{ClassId: class})
	if err != nil {
		t.Fatal(err)
	}
	listed, err := s.svc.ListPeople(secretary, &corev1.ListPeopleRequest{Kind: corev1.PersonKind_PERSON_KIND_STUDENT, ClassId: class, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.GetRows()) != len(listed.GetRows()) || len(got.GetRows()) < 10 {
		t.Fatalf("%d rows, the list has %d", len(got.GetRows()), len(listed.GetRows()))
	}
	for i, r := range got.GetRows() {
		if r.GetLastName() != listed.GetRows()[i].GetLastName() || r.GetClassName() != "OS 7/8" {
			t.Fatalf("row %d: %v", i, r)
		}
	}
	var noraRow, laraRow *corev1.ClassListRow
	for _, r := range got.GetRows() {
		switch r.GetFirstName() + " " + r.GetLastName() {
		case "Norah Keller":
			noraRow = r
		case "Lara Wenger":
			laraRow = r
		}
	}
	if noraRow == nil || noraRow.GetBirthDate().GetYear() != 2012 || noraRow.GetGrade() != 10 || noraRow.GetCoachName() == "" ||
		len(noraRow.GetGuardians()) != 1 {
		t.Fatalf("Nora: %v", noraRow)
	}
	g := noraRow.GetGuardians()[0]
	if g.GetName() != "Mirjam Keller" || g.GetEmail() != "mirjam@example.ch" || g.GetAddress().GetTown() != "Zürich" || len(g.GetPhones()) != 2 ||
		!g.GetFlags().GetCustody() {
		t.Fatalf("Mirjam: %v", g)
	}
	if laraRow == nil || len(laraRow.GetGuardians()) != 2 {
		t.Fatalf("Lara: %v", laraRow)
	}
	infoOnly := 0
	for _, g := range laraRow.GetGuardians() {
		if g.GetFlags().GetInfoOnly() {
			infoOnly++
		}
	}
	if infoOnly != 1 {
		t.Fatalf("Lara's guardians: %v", laraRow.GetGuardians())
	}
	// No AHV number and no statistics in the answer.
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"756", "REGULAR", "statistic", "Sex", "nationality"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("the class list holds %q", leak)
		}
	}
	// One audit row: the class's name and the rows, by the secretary.
	var after string
	if err := s.pool.QueryRow(context.Background(), `
		SELECT after_value FROM admin_audit_log WHERE action = 'CLASS_LIST_EXPORTED' AND subject_kind = 'SCHOOL' AND actor_roles <> 0`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	var filter people.ClassListFilter
	if err := json.Unmarshal([]byte(after), &filter); err != nil || filter.Class != "OS 7/8" || filter.Rows != len(got.GetRows()) {
		t.Fatalf("audit row: %s, %v", after, err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log`); n != before+1 {
		t.Fatalf("%d audit rows, want %d", n, before+1)
	}
	// A search and a status narrow it; no match is an empty list, audited too.
	got, err = s.svc.ExportClassList(secretary, &corev1.ExportClassListRequest{Query: "zzz"})
	if err != nil || len(got.GetRows()) != 0 {
		t.Fatalf("no match: %v, %v", got, err)
	}
	// The trail says that it was a search, never for what.
	var last string
	if err := s.pool.QueryRow(context.Background(), `SELECT after_value FROM admin_audit_log ORDER BY entry_id DESC LIMIT 1`).Scan(&last); err != nil || last != `{"searched":true,"rows":0}` {
		t.Errorf("the trail of a search: %s, %v", last, err)
	}
	if _, err := s.svc.ExportClassList(secretary, &corev1.ExportClassListRequest{ClassId: "nope"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad class: %v", err)
	}
	if _, err := s.svc.ExportClassList(secretary, &corev1.ExportClassListRequest{SiteId: "nope"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a bad site: %v", err)
	}
}

// The roster's optional columns fill only what is empty (slice 1A.10): FillStatistics and
// FillGuardianContact never overwrite the school's values.
func TestFill_onlyWhatIsEmpty(t *testing.T) {
	s := newSite(t)
	keys := s.withKeys()
	bg := context.Background()
	nora := s.nora()
	if _, err := s.svc.UpdateStudent(s.as("UP-09"), &corev1.UpdateStudentRequest{IdempotencyKey: key(1), Id: nora, FirstName: "Norah",
		LastName: "Keller", Email: "nora.keller@example.ch", Locale: "de-CH", BirthDate: norahUpdate(1, "", nil).GetBirthDate(),
		Statistics: &corev1.StudentStatistics{Sex: "F"}}); err != nil {
		t.Fatal(err)
	}
	from := people.Statistics{Sex: "M", Nationality: "IT", FirstLanguage: "it", CurriculumStatus: "ADAPTED_GOALS", AHV: "7561234567897"}
	empty, err := people.EmptyStatistics(bg, s.pool, nora, from)
	if err != nil || strings.Join(empty, ",") != "nationality,first_language,ahv_number,curriculum_status" {
		t.Fatalf("empty: %v, %v", empty, err)
	}
	err = pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		filled, err := people.FillStatistics(bg, tx, keys, nora, from)
		if strings.Join(filled, ",") != "nationality,first_language,ahv_number,curriculum_status" {
			t.Errorf("filled %v", filled)
		}
		if err != nil {
			return err
		}
		again, err := people.FillStatistics(bg, tx, keys, nora, from)
		if len(again) != 0 {
			t.Errorf("filled twice: %v", again)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if st := s.person(nora).GetStatistics(); st.GetSex() != "F" || st.GetNationality() != "IT" || st.GetAhvNumber() != exampleAHV {
		t.Fatalf("after the fill: %v", st)
	}

	mirjam, _ := s.guardian("mirjam@example.ch")
	if _, err := s.svc.UpdateGuardianContact(s.as("UP-09"), &corev1.UpdateGuardianContactRequest{IdempotencyKey: key(2), Id: mirjam,
		Phones: []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: "079 000 11 22"}}}); err != nil {
		t.Fatal(err)
	}
	c := people.Contact{Address: people.Address{PostalCode: "8008", Town: "Zürich", CountryCode: "CH"},
		Phones: []people.Phone{{Kind: "MOBILE", Number: "+41790009999"}, {Kind: "PRIVATE", Number: "+41440001234"}}}
	if lacks, err := people.EmptyGuardianContact(bg, s.pool, "mirjam@example.ch", c); err != nil || !lacks {
		t.Fatalf("lacks: %v, %v", lacks, err)
	}
	if lacks, err := people.EmptyGuardianContact(bg, s.pool, "new.guardian@example.ch", c); err != nil || !lacks {
		t.Fatalf("an unknown guardian lacks everything: %v, %v", lacks, err)
	}
	err = pgx.BeginFunc(bg, s.pool, func(tx pgx.Tx) error {
		households := map[string]string{}
		filled, err := people.FillGuardianContact(bg, tx, "mirjam@example.ch", c, households)
		if err != nil || !filled || len(households) != 1 {
			t.Errorf("filled %v, %v", filled, households)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	p := s.person(mirjam)
	if p.GetAddress().GetTown() != "Zürich" || len(p.GetPhones()) != 2 || p.GetPhones()[0].GetNumber() != "+41790001122" {
		t.Fatalf("after the fill: %v %v", p.GetAddress(), p.GetPhones())
	}
	if lacks, err := people.EmptyGuardianContact(bg, s.pool, "mirjam@example.ch", c); err != nil || lacks {
		t.Fatalf("still lacks: %v, %v", lacks, err)
	}
}

// A guardian who shares her household with another moves alone: she gets a household of her own,
// the other guardian keeps the old address; a household she lives in alone changes in place.
func TestGuardianContact_sharedHousehold(t *testing.T) {
	s := newSite(t)
	ctx, bg := s.as("UP-09"), context.Background()
	reto, _ := s.guardian("reto@example.ch")
	sandra, _ := s.guardian("sandra@example.ch")
	var household string
	if err := s.pool.QueryRow(bg, `
		WITH h AS (INSERT INTO households (street, building_number, postal_code, town, country_code)
		           VALUES ('Dorfstrasse', '1', '1700', 'Fribourg', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE guardian_id = ANY($1::uuid[])
		RETURNING household_id::text`, []string{reto, sandra}).Scan(&household); err != nil {
		t.Fatal(err)
	}
	move := func(n int, id, town string) {
		t.Helper()
		if _, err := s.svc.UpdateGuardianContact(ctx, &corev1.UpdateGuardianContactRequest{IdempotencyKey: key(n), Id: id,
			Address: &corev1.Address{Street: "Seefeldstrasse", BuildingNumber: "42", PostalCode: "8008", Town: town, CountryCode: "CH"}}); err != nil {
			t.Fatal(err)
		}
	}
	move(1, reto, "Zürich")
	if p := s.person(sandra); p.GetAddress().GetTown() != "Fribourg" || p.GetAddress().GetStreet() != "Dorfstrasse" {
		t.Fatalf("Sandra moved too: %v", p.GetAddress())
	}
	if p := s.person(reto); p.GetAddress().GetTown() != "Zürich" {
		t.Fatalf("Reto: %v", p.GetAddress())
	}
	var retoHousehold string
	if err := s.pool.QueryRow(bg, `SELECT household_id::text FROM guardians WHERE guardian_id = $1::uuid`, reto).Scan(&retoHousehold); err != nil {
		t.Fatal(err)
	}
	if retoHousehold == household {
		t.Fatal("Reto kept the shared household")
	}
	// Alone in his household now: a change stays in it.
	move(2, reto, "Zürich-Riesbach")
	if n := s.count(`SELECT count(*) FROM guardians WHERE guardian_id = $1::uuid AND household_id = $2::uuid`, reto, retoHousehold); n != 1 {
		t.Fatal("a household of his own was replaced")
	}
	if n := s.count(`SELECT count(*) FROM households`); n != 2 {
		t.Fatalf("%d households", n)
	}
	if p := s.person(sandra); p.GetAddress().GetTown() != "Fribourg" {
		t.Fatalf("Sandra: %v", p.GetAddress())
	}
}

// A sealed field never leaves through a personal API key (slice 1D.20, ADR-29): GetPerson answers no AHV number to a
// call with a key, and statistics sent back through a key keep the stored number.
func TestStatistics_theAHVNumberStaysOutOfTheAPI(t *testing.T) {
	s := newSite(t)
	s.withKeys()
	ctx := s.as("UP-09")
	nora := s.nora()
	if _, err := s.svc.UpdateStudent(ctx, noraStatistics(1, nora, exampleAHV)); err != nil {
		t.Fatal(err)
	}
	p, _ := session.PrincipalFrom(ctx)
	p.SessionID, p.APIKeyID, p.APIKeyName = "", "key", "Claude"
	viaKey := session.WithPrincipal(context.Background(), p)
	got, err := s.svc.GetPerson(viaKey, &corev1.GetPersonRequest{Id: nora})
	if err != nil || got.GetPerson().GetStatistics().GetAhvNumber() != "" || got.GetPerson().GetStatistics().GetSex() != "F" {
		t.Fatalf("GetPerson with a key: %v %v", got.GetPerson().GetStatistics(), err)
	}
	req := noraStatistics(2, nora, "756.xxxx.xxxx.xx") // a masked number sent back is replaced, never refused
	req.Statistics.Sex = "M"
	if _, err := s.svc.UpdateStudent(viaKey, req); err != nil {
		t.Fatal(err)
	}
	if st := s.person(nora).GetStatistics(); st.GetAhvNumber() != exampleAHV || st.GetSex() != "M" {
		t.Fatalf("after a save through a key: %v", st)
	}
}
