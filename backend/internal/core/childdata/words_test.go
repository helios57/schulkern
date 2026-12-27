package childdata_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

func kindOf(name string) corev1.ChildFieldKind {
	return corev1.ChildFieldKind(corev1.ChildFieldKind_value["CHILD_FIELD_KIND_"+name])
}

// REQ-CUST-GOV-090: every kind of value has its words on paper and in a list.
func TestWords(t *testing.T) {
	w := childdata.Words{Locale: i18n.DeCH}
	yes := func(v bool) *corev1.ChildValue { return &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: v}} }
	options := []*corev1.ChildFieldOption{{Id: "a", Name: "Rot"}, {Id: "5", Builtin: "GRADE_5"}, {Id: "1", Builtin: "ALLOWED"}, {Id: "0", Builtin: "FORBIDDEN"}, {Id: "s", Builtin: "SWIM_ALONE"}}
	for _, c := range []struct {
		kind string
		v    *corev1.ChildValue
		want string
	}{
		{"TEXT", nil, ""}, {"TEXT", text("a\nb"), "a|b"}, {"NUMBER", text("3"), "3"}, {"YES_NO", yes(true), "Ja"}, {"YES_NO", yes(false), "Nein"},
		{"CHOICE", text("a"), "Rot"}, {"CHOICE", text("5"), "3. Klasse"}, {"CHOICE", text("3./4. Klasse"), "3./4. Klasse"},
		{"CHOICE", text("1"), "erlaubt"}, {"CHOICE", text("0"), "nicht erlaubt"},
		{"DAY", dayOf(2016, 3, 2), "02.03.2016"}, {"CODES", codesOf("CH", "de"), "Schweiz, Deutsch"},
		{"CONTACTS", people3(&corev1.EmergencyContact{Name: "Rosa", Relationship: "Oma", Phones: []string{"+41260001122"}, Pickup: true}, &corev1.EmergencyContact{Name: "Reto", Guardian: true, Email: "reto@example.ch"}),
			"1. Rosa · Oma · +41 26 000 11 22 · darf abholen|2. Reto · Elternteil · reto@example.ch"},
		{"OWN_CONTACT", ownContact(&corev1.ChildOwnContact{Address: &corev1.Address{Street: "Dorfweg", BuildingNumber: "2", PostalCode: "1700", Town: "Spielhausen", CountryCode: "CH"},
			Phones: []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: "+41790001122"}}}), "Dorfweg 2, 1700 Spielhausen, CH|Mobile: +41 79 000 11 22"},
		{"PHONES", &corev1.ChildValue{Value: &corev1.ChildValue_Phones{Phones: &corev1.ChildPhones{Phones: []*corev1.ChildPhone{{Label: "Mami", Number: "+41790001122"}}}}}, "Mami: +41 79 000 11 22"},
		{"WEEK", &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: &corev1.ChildWeek{HalfDays: "1100010100", Middays: "00001"}}}, "Mo, Di Vm, Mi Nm, Fr Mittag"},
		{"LUNCH", &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: []int32{1, 3}, Menu: "VEGETARIAN"}}}, "Mo, Mi (Vegetarisch)"},
	} {
		if got := strings.Join(w.Lines(childdata.Field{Kind: kindOf(c.kind), Options: options}, c.v), "|"); got != c.want {
			t.Errorf("%s: %q, want %q", c.kind, got, c.want)
		}
	}
	for _, c := range []struct {
		f    childdata.Field
		want string
	}{
		{childdata.Field{Key: "core.birth_date", Block: "PERSONAL"}, "Geburtsdatum"}, {childdata.Field{Key: "own", Name: "Kann schwimmen"}, "Kann schwimmen"},
		{childdata.Field{Key: "own", Title: "Turnen"}, "Turnen"}, {childdata.Field{Key: "permissions.class", Name: "Klasse", Photo: true}, "Fotos und Videos: Klasse"},
		{childdata.Field{Key: "core.contacts", Block: "CONTACTS"}, "Kontakte für den Notfall"},
	} {
		if got := w.Heading(c.f); got != c.want {
			t.Errorf("the heading of %s: %q, want %q", c.f.Key, got, c.want)
		}
	}
	f := childdata.Field{Key: "x", Name: "Diagnose", Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH}
	if p := f.Proto(); !f.Health() || p.Name != "Diagnose" || p.Protection != f.Protection {
		t.Errorf("as the pages get it: %v", p)
	}
}

// REQ-CUST-GOV-090: what the school itself says about a child, for a list, and who reads it; a value that does not open is not empty.
func TestSchool(t *testing.T) {
	s := newSite(t)
	s.dir.Add(childdata.School(s.hooks)...)
	pupils := []string{s.mael}
	for key, sql := range map[string]string{
		childdata.KeyClass: `SELECT c.name FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid AND e.active_period @> '2027-01-11'::date`,
		childdata.KeyCoach: `SELECT coalesce(e.coach_user_id, c.class_teacher_user_id)::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $1::uuid AND e.active_period @> '2027-01-11'::date`,
		childdata.KeyLevel: `SELECT student_level_id($1::uuid, '2027-01-11', '2027-01-11')::text`,
		"core.grade":       `SELECT grade::text FROM student_enrollments WHERE student_id = $1::uuid AND active_period @> '2027-01-11'::date`,
		"core.birth_date":  "",
	} {
		f := s.field(key)
		if err := s.in(func(tx pgx.Tx) error {
			got, err := f.ValuesOf(bg, tx, s.now, pupils)
			if err != nil {
				return err
			}
			if sql == "" {
				one, err := f.Read(bg, tx, s.now, "", s.mael)
				if !childdata.Equal(got[s.mael].Value, one) {
					t.Errorf("%s: %v for a list, %v alone", key, got, one)
				}
				return err
			}
			if want := s.text(sql, s.mael); got[s.mael].Value.GetText() != want {
				t.Errorf("%s: %v, want %q", key, got, want)
			}
			if key != childdata.KeyClass && !slices.ContainsFunc(f.Options, func(o *corev1.ChildFieldOption) bool { return o.Id == got[s.mael].Value.GetText() }) {
				t.Errorf("%s has no option for it: %v", key, f.Options)
			}
			none, err := f.ValuesOf(bg, tx, s.now, nil)
			if len(none) > 0 {
				t.Errorf("%s of nobody: %v", key, none)
			}
			return err
		}); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
	reads := func(key string, roles authz.Role) (may bool) {
		f := s.field(key)
		if err := s.in(func(tx pgx.Tx) error {
			got, err := f.ReadableOf(bg, tx, s.now, session.Principal{UserID: s.petra.UserID, Roles: roles}, pupils)
			may = got[s.mael]
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return may
	}
	if !reads(childdata.KeyClass, authz.RoleCareStaff) || reads(childdata.KeyClass, authz.RoleFinanceAdmin) {
		t.Error("the class is for the team")
	}
	if !reads("core.grade", authz.RoleSecretary) || reads("core.grade", authz.RoleTeacher) || reads("core.own_contact", authz.RoleSecretary) {
		t.Error("the grade is for the office and who teaches the child, the own contact for nobody")
	}
	if err := s.in(func(tx pgx.Tx) error {
		levels, err := childdata.LevelsOf(bg, tx, s.now, pupils)
		if levels[s.mael] == "" {
			t.Errorf("the level: %v", levels)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// The contacts have the numbers of the guardians, and nobody whom a pickup restriction names.
	contacts := func() (out string) {
		f := s.field("core.contacts")
		if err := s.in(func(tx pgx.Tx) error {
			got, err := f.ValuesOf(bg, tx, s.now, pupils)
			out = strings.Join(childdata.Words{Locale: i18n.DeCH}.Lines(f, got[s.mael].Value), "\n")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := contacts(); !strings.Contains(got, "Sandra Wyss") || !strings.Contains(got, "Reto Wyss") {
		t.Errorf("the contacts: %s", got)
	}
	if _, err := s.pool.Exec(bg, `INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 2027-1', '[2027-01-01,)', $2 FROM guardians JOIN users USING (user_id) WHERE first_name = 'Reto' AND last_name = 'Wyss'`, s.mael, s.now); err != nil {
		t.Fatal(err)
	}
	if got := contacts(); !strings.Contains(got, "Sandra Wyss") || strings.Contains(got, "Reto Wyss") {
		t.Errorf("the contacts with a restriction: %s", got)
	}

	if _, err := s.put("core.ahv_number", text("7561234567897")); err != nil {
		t.Fatal(err)
	}
	other, _ := crypto.ParseKeys(crypto.NewKeySpec())
	for _, dir := range []struct {
		keys       *crypto.Keys
		text       string
		unreadable bool
	}{{s.keys, "756.1234.5678.97", false}, {other, "", true}} {
		s.dir = &childdata.Directory{}
		s.dir.Add(childdata.Core(dir.keys, s.hooks, nil)...)
		f := s.field("core.ahv_number")
		if err := s.in(func(tx pgx.Tx) error {
			got, err := f.ValuesOf(bg, tx, s.now, pupils)
			if x := got[s.mael]; x.Value.GetText() != dir.text || x.Unreadable != dir.unreadable {
				t.Errorf("the number: %v", x)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}
