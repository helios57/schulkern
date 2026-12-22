package people

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// Contact and statistics data (slice 1A.10, REQ-CUST-GOV-025, REQ-TECH-SEC-005; DATA-MODEL §2;
// UJ-17.S58, S59, E30): a household's Type S address, a guardian's phone numbers in E.164, and a
// student's data for the official statistics with the AHV number sealed in internal/crypto
// (AAD = student_id ":" "ahv_number"). These fields are the school's own: the office changes them
// without a reason, and the roster's optional columns only fill what is empty (FillStatistics,
// FillGuardianContact).

// FieldAHV is the field name of the sealed AHV number (its AAD).
const FieldAHV = "ahv_number"

// Sealed is the column of the students' AHV numbers (`schulkern rotate-keys`).
var Sealed = sealed.Column{Table: "students", ID: "student_id", Column: "ahv_number_sealed", Field: FieldAHV}

// The kinds of a phone number, in the order of the form.
const (
	PhoneMobile  = "MOBILE"
	PhonePrivate = "PRIVATE"
	PhoneWork    = "WORK"
)

// PhoneKinds are the kinds in the order of the form.
var PhoneKinds = []string{PhoneMobile, PhonePrivate, PhoneWork}

// Address is a household's address (Type S).
type Address struct {
	Street, BuildingNumber, PostalCode, Town, CountryCode string
}

// Empty reports whether no field is set.
func (a Address) Empty() bool {
	return a.Street == "" && a.BuildingNumber == "" && a.PostalCode == "" && a.Town == "" && a.CountryCode == ""
}

// String is the address in one line, as the audit trail stores it: "Seefeldstrasse 42, 8008 Zürich, CH".
func (a Address) String() string {
	if a.Empty() {
		return ""
	}
	var parts []string
	if line := strings.TrimSpace(a.Street + " " + a.BuildingNumber); line != "" {
		parts = append(parts, line)
	}
	parts = append(parts, strings.TrimSpace(a.PostalCode+" "+a.Town), a.CountryCode)
	return strings.Join(parts, ", ")
}

// Phone is a phone number of a kind, in E.164.
type Phone struct{ Kind, Number string }

// Statistics are a student's data for the official statistics; "" is unknown. AHV holds the 13
// digits (never logged, never audited).
type Statistics struct {
	Sex, Nationality, FirstLanguage, CurriculumStatus, AHV string
	// KeepAHV keeps the stored AHV number whatever AHV says: a call with a personal API key neither reads nor
	// writes it (slice 1D.20, REQ-TECH-SEC-014), so a tool that sends back what it read clears nothing.
	KeepAHV bool
}

var (
	countryCode  = regexp.MustCompile(`^[A-Z]{2}$`)
	languageCode = regexp.MustCompile(`^[a-z]{2}$`)
	e164         = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
)

// CheckAddress trims an address and checks the Type S rules: postal code, town and country required
// once any field is set; the limits 70/16/16/35; ErrInvalid names the field. An empty address is valid.
func CheckAddress(a Address) (Address, error) {
	a = Address{Street: strings.TrimSpace(a.Street), BuildingNumber: strings.TrimSpace(a.BuildingNumber),
		PostalCode: strings.TrimSpace(a.PostalCode), Town: strings.TrimSpace(a.Town), CountryCode: strings.ToUpper(strings.TrimSpace(a.CountryCode))}
	if a.Empty() {
		return a, nil
	}
	for _, f := range []struct {
		name, value string
		max         int
		required    bool
	}{
		{"street", a.Street, 70, false}, {"building_number", a.BuildingNumber, 16, false},
		{"postal_code", a.PostalCode, 16, true}, {"town", a.Town, 35, true},
	} {
		if (f.required && f.value == "") || utf8.RuneCountInString(f.value) > f.max {
			return Address{}, invalid(f.name)
		}
	}
	if !countryCode.MatchString(a.CountryCode) {
		return Address{}, invalid("country_code")
	}
	return a, nil
}

// NormalizePhone turns a number as people write it into E.164: "079 000 11 22", "0041 79 …" and
// "+41 79 …" all become "+41790001122"; a national number (one leading 0) is Swiss. ok is false for
// anything else.
func NormalizePhone(text string) (string, bool) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(text) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '.' || r == '-' || r == '/' || r == '(' || r == ')':
		default:
			return "", false
		}
	}
	n := b.String()
	// The international prefix 00 first, then "+41 (0)79 …" and "0041 (0)79 …" lose the national 0
	// in brackets.
	if strings.HasPrefix(n, "00") {
		n = "+" + n[2:]
	}
	if strings.HasPrefix(n, "+410") {
		n = "+41" + n[4:]
	}
	switch {
	case strings.HasPrefix(n, "+"):
	case strings.HasPrefix(n, "0"):
		n = "+41" + n[1:]
	default:
		return "", false
	}
	if !e164.MatchString(n) || (strings.HasPrefix(n, "+41") && len(n) != 12) {
		return "", false
	}
	return n, true
}

// CheckPhones normalises the numbers: one per kind; an empty number is none. ErrInvalid
// "phone:<KIND>" for a number that is none, "phone_kind" for an unknown or repeated kind.
func CheckPhones(phones []Phone) ([]Phone, error) {
	seen := map[string]bool{}
	var out []Phone
	for _, p := range phones {
		known := false
		for _, k := range PhoneKinds {
			known = known || p.Kind == k
		}
		if !known || seen[p.Kind] {
			return nil, invalid("phone_kind")
		}
		seen[p.Kind] = true
		if strings.TrimSpace(p.Number) == "" {
			continue
		}
		n, ok := NormalizePhone(p.Number)
		if !ok {
			return nil, invalid("phone:" + p.Kind)
		}
		out = append(out, Phone{Kind: p.Kind, Number: n})
	}
	return sortPhones(out), nil
}

func sortPhones(phones []Phone) []Phone {
	var out []Phone
	for _, k := range PhoneKinds {
		for _, p := range phones {
			if p.Kind == k {
				out = append(out, p)
			}
		}
	}
	return out
}

// NormalizeAHV returns the 13 digits of an AHV number written with or without dots and spaces;
// ok is false unless it is 756 + 9 digits + the EAN-13 check digit.
func NormalizeAHV(text string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.TrimSpace(text) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == ' ':
		default:
			return "", false
		}
	}
	d := b.String()
	if len(d) != 13 || !strings.HasPrefix(d, "756") {
		return "", false
	}
	sum := 0
	for i := 0; i < 12; i++ {
		w := 1
		if i%2 == 1 {
			w = 3
		}
		sum += int(d[i]-'0') * w
	}
	if (10-sum%10)%10 != int(d[12]-'0') {
		return "", false
	}
	return d, true
}

// FormatAHV writes the 13 digits as "756.1234.5678.97".
func FormatAHV(d string) string {
	if len(d) != 13 {
		return d
	}
	return d[:3] + "." + d[3:7] + "." + d[7:11] + "." + d[11:]
}

// CheckStatistics trims and checks the data; ErrInvalid names the field. The AHV number becomes its
// 13 digits.
func CheckStatistics(s Statistics) (Statistics, error) {
	s = Statistics{Sex: strings.ToUpper(strings.TrimSpace(s.Sex)), Nationality: strings.ToUpper(strings.TrimSpace(s.Nationality)),
		FirstLanguage: strings.ToLower(strings.TrimSpace(s.FirstLanguage)), CurriculumStatus: strings.ToUpper(strings.TrimSpace(s.CurriculumStatus)),
		AHV: strings.TrimSpace(s.AHV)}
	switch {
	case s.Sex != "" && s.Sex != "F" && s.Sex != "M":
		return Statistics{}, invalid("sex")
	case s.Nationality != "" && !countryCode.MatchString(s.Nationality):
		return Statistics{}, invalid("nationality")
	case s.FirstLanguage != "" && !languageCode.MatchString(s.FirstLanguage):
		return Statistics{}, invalid("first_language")
	case s.CurriculumStatus != "" && s.CurriculumStatus != "REGULAR" && s.CurriculumStatus != "ADAPTED_GOALS":
		return Statistics{}, invalid("curriculum_status")
	}
	if s.AHV != "" {
		d, ok := NormalizeAHV(s.AHV)
		if !ok {
			return Statistics{}, invalid(FieldAHV)
		}
		s.AHV = d
	}
	return s, nil
}

// ErrNoFieldKeys means the installation has no field keys (SCHULKERN_FIELD_KEYS): no AHV number
// can be stored or read.
var ErrNoFieldKeys = errors.New("people: no field keys are configured (SCHULKERN_FIELD_KEYS)")

// SealAHV seals a student's AHV number (13 digits) for her row; nil for none.
func SealAHV(keys *crypto.Keys, studentID, digits string) ([]byte, error) {
	if digits == "" {
		return nil, nil
	}
	if keys == nil {
		return nil, ErrNoFieldKeys
	}
	return keys.Seal([]byte(digits), crypto.AAD(studentID, FieldAHV))
}

// noAHV reports whether there is no number: none was stored, or the operator gave it up (crypto.GiveUp) and the office enters it anew.
func noAHV(sealed []byte) bool { return len(sealed) == 0 || crypto.GivenUp(sealed) }

// OpenAHV opens a student's sealed AHV number; "" for none. A ciphertext of another row or field
// does not open (crypto.ErrOpen).
func OpenAHV(keys *crypto.Keys, studentID string, sealed []byte) (string, error) {
	if noAHV(sealed) {
		return "", nil
	}
	if keys == nil {
		return "", ErrNoFieldKeys
	}
	plain, err := keys.Open(sealed, crypto.AAD(studentID, FieldAHV))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// statisticsFields are the fields of the statistics in the order of the form and the audit row.
var statisticsFields = []string{"sex", "nationality", "first_language", FieldAHV, "curriculum_status"}

// AHVChanged is what the audit row says for a changed AHV number instead of its value.
const AHVChanged = "CHANGED"

// rowReader reads one row: a pool or a transaction.
type rowReader interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// storedStatistics reads a student's statistics; the AHV number stays sealed.
func storedStatistics(ctx context.Context, db rowReader, id string, lock bool) (Statistics, []byte, error) {
	var s Statistics
	var sealed []byte
	forUpdate := ""
	if lock {
		forUpdate = " FOR UPDATE"
	}
	err := db.QueryRow(ctx, `
		SELECT coalesce(sex, ''), coalesce(nationality, ''), coalesce(first_language, ''), coalesce(curriculum_status, ''), ahv_number_sealed
		FROM students WHERE student_id = $1::uuid`+forUpdate, id).Scan(&s.Sex, &s.Nationality, &s.FirstLanguage, &s.CurriculumStatus, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Statistics{}, nil, ErrNotFound
	}
	if err != nil {
		return Statistics{}, nil, fmt.Errorf("people: reading the statistics: %w", err)
	}
	return s, sealed, nil
}

// SetStatistics stores a student's statistics as given (a field "" removes it) and returns the
// audit values of what changed: the changed fields "key=value" joined by "; ", the AHV number only
// as "ahv_number=CHANGED" (its value is never in the trail). changed is false when nothing changed.
func SetStatistics(ctx context.Context, db DB, keys *crypto.Keys, id string, next Statistics) (before, after string, changed bool, err error) {
	cur, sealed, err := storedStatistics(ctx, db, id, true)
	if err != nil {
		return "", "", false, err
	}
	curAHV, err := OpenAHV(keys, id, sealed)
	if err != nil {
		return "", "", false, fmt.Errorf("people: opening an AHV number: %w", err)
	}
	cur.AHV = curAHV
	// Before the check: a blank or masked number a key sends back is replaced, never refused.
	if next.KeepAHV {
		next.AHV = cur.AHV
	}
	next, err = CheckStatistics(next)
	if err != nil {
		return "", "", false, err
	}
	have := map[string]string{"sex": cur.Sex, "nationality": cur.Nationality, "first_language": cur.FirstLanguage, FieldAHV: cur.AHV, "curriculum_status": cur.CurriculumStatus}
	want := map[string]string{"sex": next.Sex, "nationality": next.Nationality, "first_language": next.FirstLanguage, FieldAHV: next.AHV, "curriculum_status": next.CurriculumStatus}
	var b, a []string
	for _, f := range statisticsFields {
		if have[f] == want[f] {
			continue
		}
		if f == FieldAHV {
			b, a = append(b, f+"="), append(a, f+"="+AHVChanged)
			continue
		}
		b, a = append(b, f+"="+have[f]), append(a, f+"="+want[f])
	}
	if len(a) == 0 {
		return "", "", false, nil
	}
	newSealed := sealed
	if next.AHV != cur.AHV {
		if newSealed, err = SealAHV(keys, id, next.AHV); err != nil {
			return "", "", false, err
		}
	}
	if _, err := db.Exec(ctx, `
		UPDATE students SET sex = NULLIF($2, ''), nationality = NULLIF($3, ''), first_language = NULLIF($4, ''),
		                    curriculum_status = NULLIF($5, ''), ahv_number_sealed = $6
		WHERE student_id = $1::uuid`, id, next.Sex, next.Nationality, next.FirstLanguage, next.CurriculumStatus, newSealed); err != nil {
		return "", "", false, fmt.Errorf("people: storing the statistics: %w", err)
	}
	return strings.Join(b, "; "), strings.Join(a, "; "), true, nil
}

// FillStatistics writes the values a source (the roster's optional columns) holds into the fields
// that are empty; the school's values win. It returns the fields it filled. The data must be checked
// (CheckStatistics).
func FillStatistics(ctx context.Context, db DB, keys *crypto.Keys, id string, s Statistics) ([]string, error) {
	cur, sealed, err := storedStatistics(ctx, db, id, true)
	if err != nil {
		return nil, err
	}
	var filled []string
	pick := func(field, have, from string) string {
		if have == "" && from != "" {
			filled = append(filled, field)
			return from
		}
		return have
	}
	next := Statistics{Sex: pick("sex", cur.Sex, s.Sex), Nationality: pick("nationality", cur.Nationality, s.Nationality),
		FirstLanguage: pick("first_language", cur.FirstLanguage, s.FirstLanguage)}
	newSealed := sealed
	if noAHV(sealed) && s.AHV != "" {
		if newSealed, err = SealAHV(keys, id, s.AHV); err != nil {
			return nil, err
		}
		filled = append(filled, FieldAHV)
	}
	next.CurriculumStatus = pick("curriculum_status", cur.CurriculumStatus, s.CurriculumStatus)
	if len(filled) == 0 {
		return nil, nil
	}
	if _, err := db.Exec(ctx, `
		UPDATE students SET sex = NULLIF($2, ''), nationality = NULLIF($3, ''), first_language = NULLIF($4, ''),
		                    curriculum_status = NULLIF($5, ''), ahv_number_sealed = $6
		WHERE student_id = $1::uuid`, id, next.Sex, next.Nationality, next.FirstLanguage, next.CurriculumStatus, newSealed); err != nil {
		return nil, fmt.Errorf("people: filling the statistics: %w", err)
	}
	return filled, nil
}

// EmptyStatistics reports which of the fields a source holds are empty for the student: what
// FillStatistics would fill (the dry run's report).
func EmptyStatistics(ctx context.Context, db rowReader, id string, s Statistics) ([]string, error) {
	cur, sealed, err := storedStatistics(ctx, db, id, false)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range [][3]string{{"sex", cur.Sex, s.Sex}, {"nationality", cur.Nationality, s.Nationality}, {"first_language", cur.FirstLanguage, s.FirstLanguage}} {
		if f[1] == "" && f[2] != "" {
			out = append(out, f[0])
		}
	}
	if noAHV(sealed) && s.AHV != "" {
		out = append(out, FieldAHV)
	}
	if cur.CurriculumStatus == "" && s.CurriculumStatus != "" {
		out = append(out, "curriculum_status")
	}
	return out, nil
}

// Contact is a guardian's household address and phone numbers.
type Contact struct {
	Address Address
	Phones  []Phone
}

// String is the contact in one line for the audit trail: the address, then the numbers by kind.
func (c Contact) String() string {
	var parts []string
	if !c.Address.Empty() {
		parts = append(parts, c.Address.String())
	}
	for _, p := range c.Phones {
		parts = append(parts, p.Kind+" "+p.Number)
	}
	return strings.Join(parts, " · ")
}

// contactOf reads guardians' contacts by guardian ID.
func contactOf(ctx context.Context, db Querier, guardianIDs []string) (map[string]Contact, error) {
	out := map[string]Contact{}
	if len(guardianIDs) == 0 {
		return out, nil
	}
	rows, err := db.Query(ctx, `
		SELECT g.guardian_id::text, coalesce(h.street, ''), coalesce(h.building_number, ''), coalesce(h.postal_code, ''),
		       coalesce(h.town, ''), coalesce(h.country_code, '')
		FROM guardians g LEFT JOIN households h USING (household_id)
		WHERE g.guardian_id = ANY($1::uuid[])`, guardianIDs)
	if err != nil {
		return nil, fmt.Errorf("people: reading addresses: %w", err)
	}
	var id string
	var a Address
	if _, err := pgx.ForEachRow(rows, []any{&id, &a.Street, &a.BuildingNumber, &a.PostalCode, &a.Town, &a.CountryCode}, func() error {
		out[id] = Contact{Address: a}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading addresses: %w", err)
	}
	rows, err = db.Query(ctx, `
		SELECT guardian_id::text, kind, number FROM guardian_phones WHERE guardian_id = ANY($1::uuid[])
		ORDER BY guardian_id, array_position(ARRAY['MOBILE', 'PRIVATE', 'WORK'], kind)`, guardianIDs)
	if err != nil {
		return nil, fmt.Errorf("people: reading phone numbers: %w", err)
	}
	var p Phone
	if _, err := pgx.ForEachRow(rows, []any{&id, &p.Kind, &p.Number}, func() error {
		c := out[id]
		c.Phones = append(c.Phones, p)
		out[id] = c
		return nil
	}); err != nil {
		return nil, fmt.Errorf("people: reading phone numbers: %w", err)
	}
	return out, nil
}

// SetGuardianContact stores a guardian's address (in her household; a new household when she has
// none or when another guardian shares hers, who keeps the old address; none when the address is
// empty) and phone numbers. It returns the contact before and after; changed is false when nothing changed.
func SetGuardianContact(ctx context.Context, db TxDB, guardianID string, next Contact) (before, after Contact, changed bool, err error) {
	if !isUUID(guardianID) {
		return Contact{}, Contact{}, false, ErrNotFound
	}
	if next.Address, err = CheckAddress(next.Address); err != nil {
		return Contact{}, Contact{}, false, err
	}
	if next.Phones, err = CheckPhones(next.Phones); err != nil {
		return Contact{}, Contact{}, false, err
	}
	var household *string
	err = db.QueryRow(ctx, `SELECT household_id::text FROM guardians WHERE guardian_id = $1::uuid FOR UPDATE`, guardianID).Scan(&household)
	if errors.Is(err, pgx.ErrNoRows) {
		return Contact{}, Contact{}, false, ErrNotFound
	}
	if err != nil {
		return Contact{}, Contact{}, false, fmt.Errorf("people: reading a guardian: %w", err)
	}
	all, err := contactOf(ctx, db, []string{guardianID})
	if err != nil {
		return Contact{}, Contact{}, false, err
	}
	before = all[guardianID]
	if before.String() == next.String() {
		return before, before, false, nil
	}
	if before.Address != next.Address {
		a := next.Address
		shared := false
		if household != nil {
			if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM guardians WHERE household_id = $1::uuid AND guardian_id <> $2::uuid)`,
				*household, guardianID).Scan(&shared); err != nil {
				return Contact{}, Contact{}, false, fmt.Errorf("people: reading a household: %w", err)
			}
		}
		switch {
		case a.Empty():
			_, err = db.Exec(ctx, `UPDATE guardians SET household_id = NULL WHERE guardian_id = $1::uuid`, guardianID)
		case household == nil || shared:
			// No household yet, or one another guardian still lives in: she gets a household of her
			// own, and the other guardian keeps hers unchanged.
			_, err = db.Exec(ctx, `
				WITH h AS (INSERT INTO households (street, building_number, postal_code, town, country_code)
				           VALUES (NULLIF($2, ''), NULLIF($3, ''), $4, $5, $6) RETURNING household_id)
				UPDATE guardians SET household_id = (SELECT household_id FROM h) WHERE guardian_id = $1::uuid`,
				guardianID, a.Street, a.BuildingNumber, a.PostalCode, a.Town, a.CountryCode)
		default:
			_, err = db.Exec(ctx, `
				UPDATE households SET street = NULLIF($2, ''), building_number = NULLIF($3, ''), postal_code = $4, town = $5, country_code = $6
				WHERE household_id = $1::uuid`, *household, a.Street, a.BuildingNumber, a.PostalCode, a.Town, a.CountryCode)
		}
		if err != nil {
			return Contact{}, Contact{}, false, fmt.Errorf("people: storing an address: %w", err)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM guardian_phones WHERE guardian_id = $1::uuid`, guardianID); err != nil {
		return Contact{}, Contact{}, false, fmt.Errorf("people: storing phone numbers: %w", err)
	}
	for _, p := range next.Phones {
		if _, err := db.Exec(ctx, `INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, $2, $3)`,
			guardianID, p.Kind, p.Number); err != nil {
			return Contact{}, Contact{}, false, fmt.Errorf("people: storing phone numbers: %w", err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE guardians SET row_version = row_version + 1 WHERE guardian_id = $1::uuid`, guardianID); err != nil {
		return Contact{}, Contact{}, false, fmt.Errorf("people: changing a guardian: %w", err)
	}
	return before, next, true, nil
}

// FillGuardianContact writes what a source (the roster's optional columns) holds for the guardian
// with the address into what is empty: the address when she has none (a household another guardian
// of the same row got with the same address is shared), each number whose kind she lacks. It
// returns whether anything was filled. The contact must be checked (CheckAddress, CheckPhones).
func FillGuardianContact(ctx context.Context, db TxDB, email string, c Contact, households map[string]string) (bool, error) {
	var guardianID string
	var household *string
	err := db.QueryRow(ctx, `
		SELECT g.guardian_id::text, g.household_id::text FROM guardians g JOIN users u USING (user_id)
		WHERE u.email = $1 FOR UPDATE OF g`, email).Scan(&guardianID, &household)
	if err != nil {
		return false, fmt.Errorf("people: reading a guardian: %w", err)
	}
	filled := false
	if household == nil && !c.Address.Empty() {
		a := c.Address
		id, ok := households[a.String()]
		if !ok {
			if err := db.QueryRow(ctx, `
				INSERT INTO households (street, building_number, postal_code, town, country_code)
				VALUES (NULLIF($1, ''), NULLIF($2, ''), $3, $4, $5) RETURNING household_id::text`,
				a.Street, a.BuildingNumber, a.PostalCode, a.Town, a.CountryCode).Scan(&id); err != nil {
				return false, fmt.Errorf("people: adding a household: %w", err)
			}
			households[a.String()] = id
		}
		if _, err := db.Exec(ctx, `UPDATE guardians SET household_id = $2::uuid WHERE guardian_id = $1::uuid`, guardianID, id); err != nil {
			return false, fmt.Errorf("people: adding a household: %w", err)
		}
		filled = true
	}
	for _, p := range c.Phones {
		tag, err := db.Exec(ctx, `INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, $2, $3) ON CONFLICT DO NOTHING`,
			guardianID, p.Kind, p.Number)
		if err != nil {
			return false, fmt.Errorf("people: adding a phone number: %w", err)
		}
		filled = filled || tag.RowsAffected() == 1
	}
	return filled, nil
}

// EmptyGuardianContact reports whether the guardian with the address lacks a part of the contact
// the source holds (what FillGuardianContact would fill). A guardian the school does not know yet
// lacks everything.
func EmptyGuardianContact(ctx context.Context, db Querier, email string, c Contact) (bool, error) {
	var guardianID string
	var hasAddress bool
	err := db.QueryRow(ctx, `
		SELECT g.guardian_id::text, g.household_id IS NOT NULL FROM guardians g JOIN users u USING (user_id)
		WHERE u.email = $1`, email).Scan(&guardianID, &hasAddress)
	if errors.Is(err, pgx.ErrNoRows) {
		return !c.Address.Empty() || len(c.Phones) > 0, nil
	}
	if err != nil {
		return false, fmt.Errorf("people: reading a guardian: %w", err)
	}
	if !hasAddress && !c.Address.Empty() {
		return true, nil
	}
	for _, p := range c.Phones {
		var have bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM guardian_phones WHERE guardian_id = $1::uuid AND kind = $2)`,
			guardianID, p.Kind).Scan(&have); err != nil {
			return false, fmt.Errorf("people: reading phone numbers: %w", err)
		}
		if !have {
			return true, nil
		}
	}
	return false, nil
}
