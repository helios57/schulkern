package childdata_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

var bg = context.Background()

type taught struct{ student string }

func (x taught) TaughtGroups(context.Context, people.Querier, time.Time, string) ([]people.TaughtGroup, error) {
	return nil, nil
}

func (x taught) Teaching(_ context.Context, _ people.Querier, _ time.Time, _, student string) ([]people.Teaches, error) {
	if student != x.student {
		return nil, nil
	}
	return []people.Teaches{{Student: student}}, nil
}

type site struct {
	t             *testing.T
	pool          *pgxpool.Pool
	now           time.Time
	keys          *crypto.Keys
	hooks         *people.Hooks
	dir           *childdata.Directory
	mael, sandra  string
	andrea, petra session.Principal
}

func newSite(t *testing.T) *site {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: testfx.NewPool(t), now: testfx.FixtureStart(), keys: keys, hooks: &people.Hooks{}, dir: &childdata.Directory{}}
	who := people.NewService(s.pool, clocktest.NewFakeClock(s.now), slog.New(slog.NewTextHandler(io.Discard, nil)), "").WithHooks(s.hooks).WithFieldKeys(keys)
	s.dir.Add(childdata.Core(keys, s.hooks, who.DataChanged)...)
	s.mael = s.text(`SELECT student_id::text FROM students WHERE first_name = 'Mael' AND last_name = 'Wyss'`)
	s.sandra = s.text(`SELECT user_id::text FROM users WHERE email = 'sandra@example.ch'`)
	s.andrea = session.Principal{UserID: s.text(`SELECT user_id::text FROM users WHERE first_name = 'Andrea' AND last_name = 'Brunner'`), Roles: authz.RoleSecretary}
	s.petra = session.Principal{UserID: s.text(`SELECT user_id::text FROM users WHERE first_name = 'Petra' AND last_name = 'Lang'`), Roles: authz.RoleTeacher}
	return s
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(bg, sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) in(do func(tx pgx.Tx) error) error { return pgx.BeginFunc(bg, s.pool, do) }

func (s *site) field(key string) childdata.Field {
	s.t.Helper()
	var all []childdata.Field
	if err := s.in(func(tx pgx.Tx) (err error) { all, err = s.dir.Fields(bg, tx); return err }); err != nil {
		s.t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(f childdata.Field) bool { return f.Key == key })
	if i < 0 {
		s.t.Fatalf("no field %s", key)
	}
	return all[i]
}

// put checks a value as a guardian sends it and takes it over, and returns what stands there then.
func (s *site) put(key string, v *corev1.ChildValue) (out *corev1.ChildValue, err error) {
	f := s.field(key)
	return out, s.in(func(tx pgx.Tx) error {
		if v, err = f.Clean(bg, tx, s.now, s.mael, v); err != nil {
			return err
		}
		if err := f.Take(bg, tx, childdata.Taking{Now: s.now, Actor: s.andrea, Asker: s.sandra, AskedAt: s.now, Student: s.mael, After: v}); err != nil {
			return err
		}
		out, err = f.Read(bg, tx, s.now, s.sandra, s.mael)
		return err
	})
}

func text(v string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Text{Text: v}}
}

func codesOf(v ...string) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: v}}}
}

func dayOf(y, m, d int32) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: &commonv1.LocalDate{Year: y, Month: m, Day: d}}}
}

func ownContact(c *corev1.ChildOwnContact) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_OwnContact{OwnContact: c}}
}

func people3(list ...*corev1.EmergencyContact) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_Contacts{Contacts: &corev1.EmergencyContacts{Contacts: list}}}
}

// REQ-CUST-GOV-074: every field of core is written where it always stood, once more or taken away, and refuses what cannot stand there.
func TestCore(t *testing.T) {
	s := newSite(t)
	contact := ownContact(&corev1.ChildOwnContact{Address: &corev1.Address{Street: "Dorfweg", PostalCode: "1700", Town: "Spielhausen", CountryCode: "CH"},
		Phones: []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_MOBILE, Number: "+41790001122"}}})
	for _, c := range []struct {
		key  string
		v    *corev1.ChildValue
		want *corev1.ChildValue
	}{
		{"core.birth_date", dayOf(2016, 3, 2), dayOf(2016, 3, 2)},
		{"core.birth_date", nil, nil},
		{"core.ahv_number", text("7561234567897"), text("756.1234.5678.97")},
		{"core.ahv_number", nil, nil},
		{"core.nationalities", codesOf("it", " ch "), codesOf("IT", "CH")},
		{"core.nationalities", codesOf("CH"), codesOf("CH")},
		{"core.nationalities", nil, nil},
		{"core.languages", codesOf("DE", "de", "fr"), codesOf("de", "fr")},
		{"core.languages", codesOf(), nil},
		{"core.own_contact", contact, contact},
		{"core.own_contact", contact, contact},
	} {
		if got, err := s.put(c.key, c.v); err != nil || !childdata.Equal(got, c.want) {
			t.Errorf("%s: %v, %v, want %v", c.key, got, err, c.want)
		}
	}
	// The family of an imported child corrects the source: the correction has a reason, the family's or the office's.
	if got := s.text(`SELECT count(*)::text FROM field_overrides WHERE field = 'birth_date' AND reason = 'Formular der Familie'`); got != s.text(`SELECT count(*)::text FROM students WHERE student_id = $1::uuid AND external_id IS NOT NULL AND birth_date IS NULL`, s.mael) {
		t.Errorf("%s corrections", got)
	}
	if o := s.field("core.contacts").Options; len(o) == 0 || o[0].Name == "" {
		t.Errorf("the roles of a contact: %v", o)
	}
	number := []string{"+41260001122"}
	list, err := s.put("core.contacts", people3(&corev1.EmergencyContact{Name: "Rosa", Relationship: "Oma", Phones: number}))
	if err != nil || list.GetContacts().Contacts[0].Name != "Rosa" || len(list.GetContacts().Contacts) != 3 || !list.GetContacts().Contacts[2].Guardian {
		t.Errorf("Rosa comes first, the guardians stay: %v, %v", list, err)
	}
	for what, c := range map[string]struct {
		key string
		v   *corev1.ChildValue
		msg string
	}{
		"tomorrow":        {"core.birth_date", dayOf(2027, 1, 12), "birth_date"},
		"a wrong number":  {"core.ahv_number", text("756"), "ahv_number"},
		"a wrong kind":    {"core.ahv_number", dayOf(2016, 1, 1), "value"},
		"a wrong country": {"core.nationalities", codesOf("Schweiz"), "codes"},
		"a wrong tongue":  {"core.languages", codesOf("d"), "codes"},
		"six tongues":     {"core.languages", codesOf("de", "fr", "it", "en", "es", "pt"), "codes"},
		"no town":         {"core.own_contact", ownContact(&corev1.ChildOwnContact{Address: &corev1.Address{PostalCode: "1700", CountryCode: "CH"}}), "town"},
		"no phone":        {"core.own_contact", ownContact(&corev1.ChildOwnContact{Phones: []*corev1.Phone{{Kind: corev1.PhoneKind_PHONE_KIND_WORK, Number: "x"}}}), "phone:WORK"},
		"no kind":         {"core.own_contact", ownContact(&corev1.ChildOwnContact{Phones: []*corev1.Phone{{Number: "x"}}}), "phone_kind"},
		"nobody's name":   {"core.contacts", people3(&corev1.EmergencyContact{Phones: number}), "name"},
		"a wrong sort":    {"core.contacts", people3(&corev1.EmergencyContact{Name: "Rosa", Phones: number, PhoneKinds: []corev1.PhoneKind{0}}), "phone_kinds"},
	} {
		if _, err := s.put(c.key, c.v); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != c.msg {
			t.Errorf("%s: %v, want %q", what, err, c.msg)
		}
	}
	// A number that does not open is neither empty nor replaced.
	if _, err := s.put("core.ahv_number", text("7561234567897")); err != nil {
		t.Fatal(err)
	}
	other, _ := crypto.ParseKeys(crypto.NewKeySpec())
	dir := &childdata.Directory{}
	dir.Add(childdata.Core(other, s.hooks, func(context.Context, pgx.Tx, time.Time, string, ...string) error { return nil })...)
	s.dir = dir
	f := s.field("core.ahv_number")
	if err := s.in(func(tx pgx.Tx) error { _, err := f.Read(bg, tx, s.now, "", s.mael); return err }); err != childdata.ErrUnreadable {
		t.Errorf("reading with another key: %v", err)
	}
	if _, err := s.put("core.nationalities", codesOf("FR")); status.Convert(err).Message() != "unreadable" {
		t.Errorf("writing beside it: %v", err)
	}
}

// Who of the staff reads a field: the office alone, or the coach, the class teacher and the teachers of the child too, between two school years as well.
func TestReadBy(t *testing.T) {
	s := newSite(t)
	lukas := session.Principal{UserID: s.text(`SELECT user_id::text FROM users WHERE first_name = 'Lukas' AND last_name = 'Meier'`), Roles: authz.RoleTeacher}
	reads := func(key string, p session.Principal) (may bool) {
		f := s.field(key)
		if err := s.in(func(tx pgx.Tx) (err error) { may, err = f.ReadBy(bg, tx, s.now, p, s.mael); return err }); err != nil {
			t.Fatal(err)
		}
		return may
	}
	for _, c := range []struct {
		what, key string
		p         session.Principal
		want      bool
	}{
		{"the office", "core.ahv_number", s.andrea, true}, {"the coach", "core.ahv_number", lukas, false}, {"the coach", "core.nationalities", lukas, false},
		{"the coach", "core.languages", lukas, true}, {"the office", "core.languages", s.andrea, true}, {"a colleague", "core.languages", s.petra, false},
		{"finance", "core.languages", session.Principal{UserID: s.petra.UserID, Roles: authz.RoleFinanceAdmin}, false}, {"the office", "core.own_contact", s.andrea, false},
	} {
		if got := reads(c.key, c.p); got != c.want {
			t.Errorf("%s reads %s: %t", c.what, c.key, got)
		}
	}
	s.hooks.AddTaught(taught{s.mael})
	if !reads("core.languages", s.petra) {
		t.Error("a teacher who teaches the child does not read it")
	}
	s.now = time.Date(2027, 7, 20, 8, 0, 0, 0, s.now.Location())
	if !reads("core.languages", lukas) {
		t.Error("the coach reads nothing in the summer")
	}
	if _, err := s.pool.Exec(bg, `DELETE FROM student_enrollments WHERE student_id = $1::uuid`, s.mael); err != nil {
		t.Fatal(err)
	}
	if reads("core.languages", lukas) {
		t.Error("a child who is not at the school")
	}
}

// The values: nothing and empty are the same, each kind takes its own, and a number is read as people write it.
func TestValues(t *testing.T) {
	const k = "CHILD_FIELD_KIND_"
	yes := &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: false}}
	lunch := &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: []int32{1}}}}
	week := &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: &corev1.ChildWeek{HalfDays: "1111111111"}}}
	phones := &corev1.ChildValue{Value: &corev1.ChildValue_Phones{Phones: &corev1.ChildPhones{Phones: []*corev1.ChildPhone{{Label: "Mami"}}}}}
	for _, v := range []*corev1.ChildValue{nil, {}, text(""), codesOf(), people3(), ownContact(&corev1.ChildOwnContact{}), {Value: &corev1.ChildValue_Phones{Phones: &corev1.ChildPhones{}}},
		{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Menu: "VEGAN"}}}} {
		if !childdata.Empty(v) || !childdata.Equal(v, nil) || childdata.Equal(v, yes) {
			t.Errorf("%v is something", v)
		}
	}
	if childdata.Empty(yes) || childdata.Empty(dayOf(2016, 1, 1)) || childdata.Empty(week) {
		t.Error("an answer is nothing")
	}
	s := newSite(t)
	options := []*corev1.ChildFieldOption{{Id: "a"}}
	for _, c := range []struct {
		kind    string
		v, want *corev1.ChildValue
		err     string
	}{
		{"NUMBER", text(" 1'200,50 "), text("1200.5"), ""}, {"NUMBER", text("viel"), nil, "number"}, {"NUMBER", text(" "), nil, ""}, {"NUMBER", yes, nil, "value"},
		{"CHOICE", text("a"), text("a"), ""}, {"CHOICE", text("b"), nil, "option"}, {"CHOICE", text(""), nil, ""}, {"YES_NO", yes, yes, ""}, {"YES_NO", text("ja"), nil, "value"},
		{"TEXT", text(" a\r\nb "), text("a\nb"), ""}, {"TEXT", text(strings.Repeat("ä", childdata.MaxText+1)), nil, "text"}, {"LUNCH", lunch, lunch, ""}, {"WEEK", week, week, ""},
		{"PHONES", phones, phones, ""}, {"DAY", dayOf(2016, 1, 1), dayOf(2016, 1, 1), ""}, {"TEXT", nil, nil, ""},
	} {
		f := childdata.Field{Kind: corev1.ChildFieldKind(corev1.ChildFieldKind_value[k+c.kind]), Options: options}
		got, err := f.Clean(bg, nil, s.now, "", c.v)
		if msg := status.Convert(err).Message(); msg != c.err || !proto.Equal(got, c.want) {
			t.Errorf("%s %v: %v, %q", c.kind, c.v, got, msg)
		}
	}
	list := []childdata.Field{{Block: "own"}, {Block: "SKILLS"}, {Block: "PERSONAL"}}
	if childdata.Order(list); list[0].Block != "PERSONAL" || list[2].Block != "own" {
		t.Errorf("the order: %v", list)
	}
	// A source is asked anew every time, and its error stops the reading.
	s.dir.AddSource(func(context.Context, pgx.Tx) ([]childdata.Field, error) { return nil, context.Canceled })
	if err := s.in(func(tx pgx.Tx) error { _, err := s.dir.Fields(bg, tx); return err }); err != context.Canceled {
		t.Error(err)
	}
}

// REQ-CUST-GOV-062: between two years a child keeps the half-days and the lunch of her last school day, until a later enrolment is entered; whoever has left
// within the year keeps none.
func TestAsOf(t *testing.T) {
	s := newSite(t)
	asOf := func(what string, today, want time.Time) {
		t.Helper()
		if err := s.in(func(tx pgx.Tx) error {
			got, err := childdata.AsOf(bg, tx, today, s.mael)
			if err == nil && !got.Equal(want) {
				t.Errorf("%s: %s, want %s", what, got.Format(time.DateOnly), want.Format(time.DateOnly))
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2027, m, d, 0, 0, 0, 0, time.UTC) }
	asOf("in the year", day(1, 11), day(1, 11))
	asOf("in the summer", day(7, 20), day(7, 2))
	s.text(`INSERT INTO academic_years (name, period) VALUES ('2027/28', '[2027-08-16,2028-07-08)') RETURNING name`)
	asOf("with a year in preparation", day(8, 20), day(7, 2))
	s.text(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-03-01') WHERE student_id = $1::uuid RETURNING grade::text`, s.mael)
	asOf("she left in spring", day(7, 20), day(7, 20))
	s.text(`UPDATE academic_years SET released_at = '2027-07-01' WHERE name = '2027/28' RETURNING name`)
	s.text(`WITH c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neu' FROM academic_years WHERE name = '2027/28' RETURNING class_id)
		INSERT INTO student_enrollments (student_id, class_id, grade, active_period) SELECT $1::uuid, class_id, 5, '[2027-08-16,2028-07-08)' FROM c RETURNING grade::text`, s.mael)
	asOf("enrolled for the next year", day(7, 20), day(7, 20))
}

// REQ-CUST-GOV-086: the page with the documents of a child names what a feature keeps itself, asked for this child and this reader; a feature
// that has nothing of her, or nothing this reader may know of, is not named, and one that cannot answer is no "nothing".
func TestFilesOf(t *testing.T) {
	s := newSite(t)
	newest := s.now.Add(-time.Hour)
	s.dir.AddFiles(func(_ context.Context, _ pgx.Tx, now time.Time, p session.Principal, student string) (childdata.Kept, error) {
		if !now.Equal(s.now) || p.UserID != s.andrea.UserID || student != s.mael {
			return childdata.Kept{About: "DIAGNOSES"}, nil
		}
		return childdata.Kept{About: "DIAGNOSES", Count: 2, Waiting: 1, Newest: newest}, nil
	})
	of := func(p session.Principal, student string) (out []childdata.Kept, err error) {
		return out, s.in(func(tx pgx.Tx) error { out, err = s.dir.FilesOf(bg, tx, s.now, p, student); return err })
	}
	got, err := of(s.andrea, s.mael)
	if want := (childdata.Kept{About: "DIAGNOSES", Count: 2, Waiting: 1, Newest: newest}); err != nil || len(got) != 1 || got[0] != want {
		t.Errorf("the secretariat reads %+v, %v; want %+v", got, err, want)
	}
	if got, err := of(s.petra, s.mael); err != nil || len(got) != 0 {
		t.Errorf("who may not know of them reads %+v, %v", got, err)
	}
	down := status.Error(codes.Unavailable, "down")
	s.dir.AddFiles(func(context.Context, pgx.Tx, time.Time, session.Principal, string) (childdata.Kept, error) {
		return childdata.Kept{}, down
	})
	if got, err := of(s.andrea, s.mael); status.Code(err) != codes.Unavailable || got != nil {
		t.Errorf("with a feature that cannot answer: %+v, %v", got, err)
	}
}
