package childlists_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/prototext"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/permissions"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	andrea  = "Andrea Brunner" // secretary
	karin   = "Karin Tobler"   // school admin
	lukas   = "Lukas Meier"    // teacher, coach of some
	petra   = "Petra Lang"     // teacher
	claudia = "Claudia Schmid" // care staff
)

// value is what the test keeps for a field: by child, with the children who are asked and those whose value does not open.
type value struct {
	of     map[string]*corev1.ChildValue
	asked  map[string]bool
	broken map[string]bool
	// unread are the children of whom a teacher does not read it.
	unread map[string]bool
	paper  map[string]bool
	seen   []string
}

type site struct {
	t        *testing.T
	pool     *pgxpool.Pool
	clock    *clocktest.FakeClock
	dir      *childdata.Directory
	svc      *childlists.Service
	sessions map[string]string
	fields   map[string]*value
}

func newSite(t *testing.T) *site {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(testfx.FixtureStart()), dir: &childdata.Directory{}, sessions: map[string]string{}, fields: map[string]*value{}}
	hooks := &people.Hooks{}
	s.dir.Add(childdata.Core(keys, hooks, nil)...)
	s.dir.Add(childdata.School(hooks)...)
	s.dir.AddSource(permissions.ChildData)
	s.svc = childlists.NewService(s.pool, s.clock, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), s.dir, &duty.Hooks{}, keys)
	return s
}

// field adds a field of a kind that the test fills itself; the office reads it of everybody, a teacher but for the children in unread.
func (s *site) field(key string, kind corev1.ChildFieldKind, protection corev1.ChildFieldProtection, options ...*corev1.ChildFieldOption) *value {
	v := &value{of: map[string]*corev1.ChildValue{}, asked: map[string]bool{}, broken: map[string]bool{}, unread: map[string]bool{}, paper: map[string]bool{}}
	s.fields[key] = v
	f := childdata.Field{Key: key, Block: "test", Title: "Probe", Name: "Feld " + key, Kind: kind, Protection: protection, Options: options,
		ReadBy: func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, student string) (bool, error) {
			return p.Roles&authz.Office != 0 || p.Roles.Has(authz.RoleTeacher) && !v.unread[student], nil
		},
		Read: func(_ context.Context, _ pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
			if v.broken[student] {
				return nil, childdata.ErrUnreadable
			}
			return v.of[student], nil
		},
		Asked: func(context.Context, pgx.Tx, time.Time, []string) (map[string]bool, error) { return v.asked, nil }}
	if protection == corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH {
		f.Seen = func(_ context.Context, _ pgx.Tx, _ time.Time, _ session.Principal, purpose string, opened map[string]bool) error {
			v.seen = append(v.seen, fmt.Sprintf("%s %d", purpose, len(opened)))
			return nil
		}
		f.OnPaper = func(_ context.Context, _ pgx.Tx, _ session.Principal, _ []string) (map[string]bool, error) {
			return v.paper, nil
		}
	}
	s.dir.Add(f)
	return v
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) student(name string) string {
	return s.text(`SELECT student_id::text FROM students WHERE first_name || ' ' || last_name = $1`, name)
}

func (s *site) user(name string) string {
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a person with a session, whose second factor she gave when she first came.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	id := s.user(name)
	var roles int32
	if err := s.pool.QueryRow(context.Background(), `SELECT roles FROM users WHERE user_id = $1::uuid`, id).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	if s.sessions[name] == "" {
		hash := make([]byte, 64)
		_, _ = rand.Read(hash)
		s.sessions[name] = s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
			VALUES ($1::uuid, $2, $4::timestamptz + interval '15 minutes', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $4) RETURNING session_id::text`,
			id, hash[:32], hash[32:], s.clock.Now())
		s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, id)
		s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2) ON CONFLICT DO NOTHING`, id, s.clock.Now())
	}
	return session.WithPrincipal(context.Background(), session.Principal{UserID: id, SessionID: s.sessions[name], Roles: authz.Role(roles)})
}

func (s *site) ok(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if st, _ := status.FromError(err); st.Code() != code || st.Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

type pieces[T any] struct {
	grpc.ServerStream
	ctx context.Context
	got []*T
}

func (p *pieces[T]) Context() context.Context { return p.ctx }
func (p *pieces[T]) Send(m *T) error          { p.got = append(p.got, m); return nil }

type def = corev1.ChildListDefinition

func col(key string, filter ...string) *corev1.ChildListColumn {
	return &corev1.ChildListColumn{Key: key, Filter: filter}
}

func (s *site) read(ctx context.Context, req *corev1.ReadChildListRequest) (*corev1.ChildListTable, []*corev1.ChildListRow, error) {
	if req.OpeningId == "" {
		req.OpeningId = key()
	}
	out := &pieces[corev1.ReadChildListResponse]{ctx: ctx}
	if err := s.svc.ReadChildList(req, out); err != nil {
		return nil, nil, err
	}
	var rows []*corev1.ChildListRow
	for _, p := range out.got {
		rows = append(rows, p.Rows...)
	}
	return out.got[0].Table, rows, nil
}

func (s *site) table(who string, d *def) (*corev1.ChildListTable, []*corev1.ChildListRow) {
	s.t.Helper()
	t, rows, err := s.read(s.as(who), &corev1.ReadChildListRequest{Definition: d})
	s.ok(err)
	return t, rows
}

func (s *site) print(ctx context.Context, d *def, search *commonv1.ListSearch) (string, []byte, error) {
	out := &pieces[corev1.PrintChildListResponse]{ctx: ctx}
	err := s.svc.PrintChildList(&corev1.PrintChildListRequest{List: &corev1.ReadChildListRequest{Definition: d}, Search: search}, out)
	var name string
	var data []byte
	for _, p := range out.got {
		name += p.File.FileName
		data = append(data, p.File.Data...)
	}
	return name, data, err
}

func names(rows []*corev1.ChildListRow) (out []string) {
	for _, r := range rows {
		out = append(out, r.FirstName+" "+r.LastName)
	}
	return out
}

func counted(n *corev1.ChildListNumbers) string {
	var out []string
	for _, c := range n.GetCounts() {
		out = append(out, fmt.Sprintf("%s=%d", c.Name, c.Children))
	}
	if n.GetSum() != "" {
		out = append(out, "sum="+n.Sum)
	}
	return strings.Join(out, " ")
}

const (
	plain  = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN
	office = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_OFFICE
	health = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH

	number = corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER
	yesNo  = corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO
	text   = corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT

	noRight    = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_NO_RIGHT
	open       = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_OPEN
	empty      = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_EMPTY
	unreadable = corev1.ChildListCellState_CHILD_LIST_CELL_STATE_UNREADABLE

	both    = corev1.ChildListShows_CHILD_LIST_SHOWS_BOTH
	numbers = corev1.ChildListShows_CHILD_LIST_SHOWS_NUMBERS
)

func yes(b bool) *corev1.ChildValue {
	return &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: b}}
}

// The list has the names and the class, what was chosen with what holds now, and says apart what is missing, what nobody was asked, and what does not open.
func TestReadChildList_values(t *testing.T) {
	s := newSite(t)
	leo, norah, mael := s.student("Leo Keller"), s.student("Norah Keller"), s.student("Mael Wyss")
	v := s.field("test.n", number, plain)
	v.of[leo], v.of[norah], v.asked[mael] = childdata.Text("2.5"), childdata.Text("10"), true
	v.broken[s.student("Julia Widmer")] = true
	d := &def{Columns: []*corev1.ChildListColumn{col("test.n"), {Heading: "Bezahlt"}, col("core.coach")}, SortKey: "test.n", Shows: both}
	table, rows := s.table(andrea, d)
	if got := names(rows)[:2]; !slices.Equal(got, []string{"Leo Keller", "Norah Keller"}) {
		t.Errorf("by number, those without one last: %v", got)
	}
	state := map[string]corev1.ChildListCellState{}
	for _, r := range rows {
		state[r.StudentId] = r.Cells[0].State
	}
	if state[mael] != open || state[s.student("Julia Widmer")] != unreadable || state[s.student("Emma Vogel")] != empty {
		t.Errorf("the states: %v", state)
	}
	if rows[0].Cells[0].Text != "2.5" || rows[0].ClassName == "" || rows[0].Cells[2].Text == "" || table.Columns[1].Heading != "Bezahlt" {
		t.Errorf("a row: %v", rows[0])
	}
	if got := counted(table.Total.Numbers[0]); got != fmt.Sprintf("2.5=1 10=1 noch nicht beantwortet=1 ohne Angabe=%d lässt sich nicht öffnen=1 sum=12.5", len(rows)-4) {
		t.Errorf("the numbers: %s", got)
	}
	// Backwards the children without a value stay last.
	d.Descending = true
	if _, rows = s.table(andrea, d); names(rows)[0] != "Norah Keller" || rows[2].Cells[0].Text != "" {
		t.Errorf("backwards: %v", names(rows)[:3])
	}
	// The filter takes any of the answers, also a missing one; the numbers follow it.
	d.Columns[0].Filter = []string{"open", "=10"}
	table, rows = s.table(andrea, d)
	if got := names(rows); !slices.Equal(got, []string{"Norah Keller", "Mael Wyss"}) || table.Total.Children != 2 || counted(table.Total.Numbers[0]) != "10=1 noch nicht beantwortet=1 sum=10" {
		t.Errorf("filtered: %v, %v", got, table.Total)
	}
	// The numbers alone tell no name.
	d.Shows = numbers
	table, rows = s.table(andrea, d)
	if len(rows) != 0 || strings.Contains(prototext.Format(table), "Norah") {
		t.Errorf("the numbers alone: %v %v", table, rows)
	}
}

// Groups follow the answers; a child with several answers stands in each and counts once in all.
func TestReadChildList_groups(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo Keller"), s.student("Mael Wyss")
	v := s.field("test.codes", corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES, plain)
	v.of[leo] = &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: []string{"de", "it"}}}}
	v.of[mael] = &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: []string{"it"}}}}
	table, rows := s.table(andrea, &def{Columns: []*corev1.ChildListColumn{col("test.codes", "=de", "=it")}, GroupKey: "test.codes", Shows: both})
	var got []string
	for _, g := range table.Groups {
		got = append(got, fmt.Sprintf("%s %d", g.Name, g.Children))
	}
	if !slices.Equal(got, []string{"Deutsch 1", "Italienisch 2"}) || table.Total.Children != 2 || !table.Overlapping || len(rows) != 3 || rows[2].Group != 1 {
		t.Errorf("groups %v, total %d, %d rows", got, table.Total.Children, len(rows))
	}
	table, _ = s.table(andrea, &def{GroupKey: childdata.KeyClass})
	if len(table.Groups) < 2 || table.Overlapping || len(table.Classes) != len(table.Groups) {
		t.Errorf("by class: %v", table.Groups)
	}
}

// Every kind has answers to filter, group and count by, and the text of a value.
func TestReadChildList_kinds(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	week := func(half, midday string) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: &corev1.ChildWeek{HalfDays: half, Middays: midday}}}
	}
	for _, c := range []struct {
		name    string
		kind    corev1.ChildFieldKind
		options []*corev1.ChildFieldOption
		value   *corev1.ChildValue
		text    string
		counts  string
		filter  string
	}{
		{"yes", yesNo, nil, yes(true), "Ja", "Ja=1", "yes"},
		{"no", yesNo, nil, yes(false), "Nein", "Nein=1", "no"},
		{"choice", corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, []*corev1.ChildFieldOption{{Id: "a", Name: "Bus"}, {Id: "b", Name: "Velo"}}, childdata.Text("b"), "Velo", "Velo=1", "=b"},
		{"text", text, nil, childdata.Text("Eine Zeile\nund noch eine"), "Eine Zeile\nund noch eine", "vorhanden=1", "filled"},
		{"day", corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY, nil, &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: &commonv1.LocalDate{Year: 2020, Month: 3, Day: 9}}}, "09.03.2020", "März=1", "month:3"},
		{"week", corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, nil, week("1100010000", "01000"), "Mo, Di Vm+Mittag", "Mo Vm=1 Mo Nm=1 Di Vm=1", "half:1"},
		{"never", corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, nil, week("0000000000", ""), "", "nie da=1", "filled"},
		{"lunch", corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH, nil, &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: []int32{1, 4}, Menu: "VEGAN"}}},
			"Mo, Do (Vegan)", "Mo=1 Do=1 Vegan=1", "menu:VEGAN"},
		{"phones", corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES, nil, &corev1.ChildValue{Value: &corev1.ChildValue_Phones{Phones: &corev1.ChildPhones{Phones: []*corev1.ChildPhone{{Label: "Mama", Number: "+41790001122"}}}}},
			"Mama: +41 79 000 11 22", "vorhanden=1", "filled"},
	} {
		field := "test." + c.name
		s.field(field, c.kind, plain, c.options...).of[leo] = c.value
		table, rows := s.table(lukas, &def{Columns: []*corev1.ChildListColumn{col(field, c.filter)}, SortKey: field, GroupKey: field, Shows: both})
		if table.Total.Children != 1 || rows[0].Cells[0].Text != c.text || counted(table.Total.Numbers[0]) != c.counts || len(table.Groups) == 0 {
			t.Errorf("%s: %q, %s, %v", c.name, rows[0].Cells[0].Text, counted(table.Total.Numbers[0]), table.Groups)
		}
		if _, data, err := s.print(s.as(lukas), &def{Title: "Probe", Columns: []*corev1.ChildListColumn{col(field, c.filter)}, Shows: both}, nil); err != nil ||
			!bytes.Contains(pdftest.Plain(data), pdf.Literal("Keller Leo")) {
			t.Errorf("%s on paper: %v", c.name, err)
		}
	}
}

// What a reader does not read of a child leaves no trace: whatever the value is, every list of hers is the same, letter by letter (UJ-17.E211).
//
// @UJ-17.E211
func TestReadChildList_nothingBetrayed(t *testing.T) {
	s := newSite(t)
	leo, norah := s.student("Leo Keller"), s.student("Norah Keller")
	day := func(month int32) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: &commonv1.LocalDate{Year: 2020, Month: month, Day: 9}}}
	}
	codesOf := func(c ...string) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: c}}}
	}
	week := func(half string) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Week{Week: &corev1.ChildWeek{HalfDays: half}}}
	}
	lunch := func(menu string) *corev1.ChildValue {
		return &corev1.ChildValue{Value: &corev1.ChildValue_Lunch{Lunch: &corev1.ChildLunch{Weekdays: []int32{2}, Menu: menu}}}
	}
	options := []*corev1.ChildFieldOption{{Id: "a", Name: "Bus"}, {Id: "b", Name: "Velo"}}
	for _, c := range []struct {
		name          string
		kind          corev1.ChildFieldKind
		one, other    *corev1.ChildValue
		first, second string
	}{
		{"yes_no", yesNo, yes(true), yes(false), "yes", "no"},
		{"number", number, childdata.Text("7"), childdata.Text("8"), "=7", "=8"},
		{"text", text, childdata.Text("geheim"), childdata.Text("anders"), "filled", "empty"},
		{"choice", corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, childdata.Text("a"), childdata.Text("b"), "=a", "=b"},
		{"day", corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY, day(1), day(2), "month:1", "month:2"},
		{"codes", corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES, codesOf("de"), codesOf("it", "fr"), "=de", "=fr"},
		{"week", corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, week("1000000000"), week("0100000000"), "half:0", "half:1"},
		{"lunch", corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH, lunch("VEGAN"), lunch("STANDARD"), "menu:VEGAN", "menu:STANDARD"},
	} {
		for who, unread := range map[string][]string{lukas: {leo}, claudia: nil} { // a teacher who reads it of others, and the care staff, who reads it of nobody
			field := "test." + c.name + "." + strings.Fields(who)[0]
			v := s.field(field, c.kind, plain, options...)
			v.of[norah] = c.one
			for _, id := range unread {
				v.unread[id] = true
			}
			lists := []*def{{Shows: both}, {Shows: numbers}, {SortKey: field}, {SortKey: field, Descending: true}, {GroupKey: field, Shows: both}}
			filters := [][]string{nil, {c.first}, {c.second, "open"}, {"empty", "unreadable"}}
			all := func() (out []string) {
				for _, d := range lists {
					for _, f := range filters {
						x := &def{Title: "x", Columns: []*corev1.ChildListColumn{col(field, f...)}, SortKey: d.SortKey, GroupKey: d.GroupKey, Descending: d.Descending, Shows: d.Shows}
						table, rows := s.table(who, x)
						if len(f) > 0 && slices.ContainsFunc(rows, func(r *corev1.ChildListRow) bool { return r.StudentId == leo }) {
							t.Errorf("%s, %s: a filter %v leaves a child of whom she does not read it", c.name, who, f)
						}
						one := prototext.Format(table)
						for _, r := range rows {
							one += prototext.Format(r)
						}
						if d == lists[4] {
							_, data, err := s.print(s.as(who), x, nil)
							if data != nil {
								data = pdftest.Plain(data)
							}
							one += string(data) + fmt.Sprint(err)
						}
						out = append(out, one)
					}
				}
				return out
			}
			v.of[leo] = c.one
			want := all()
			for what, set := range map[string]func(){"another value": func() { v.of[leo] = c.other }, "none": func() { delete(v.of, leo) }, "not answered": func() { v.asked[leo] = true }, "unreadable": func() { v.broken[leo] = true }} {
				set()
				for i, got := range all() {
					// prototext puts a random space after a colon, so the lines are compared without any.
					if a, b := strings.ReplaceAll(got, " ", ""), strings.ReplaceAll(want[i], " ", ""); a != b {
						t.Errorf("%s, %s: %s shows in list %d (filter %v)", c.name, who, what, i/len(filters), filters[i%len(filters)])
					}
				}
			}
		}
	}
}

// A column that she reads of nobody is left out with its name; a filter on it leaves nobody, an order or groups by it are left out.
func TestReadChildList_withoutTheRight(t *testing.T) {
	s := newSite(t)
	d := &def{Columns: []*corev1.ChildListColumn{col("core.ahv_number"), col("test.gone")}}
	table, rows := s.table(lukas, d)
	if table.Columns[0].State != corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_NO_RIGHT || table.Columns[0].Heading != "AHV-Nummer" || !table.Columns[0].Sensitive || table.Columns[0].Answers != nil ||
		table.Columns[1].State != corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_GONE || len(rows) == 0 || table.WithoutRight {
		t.Errorf("the columns: %v", table.Columns)
	}
	d.SortKey, d.GroupKey = "core.ahv_number", "core.ahv_number"
	if table, rows = s.table(lukas, d); !table.WithoutRight || len(table.Groups) != 1 || table.Groups[0].Name != "" || len(rows) == 0 {
		t.Errorf("order and groups: %v", table)
	}
	d.Columns[0].Filter = []string{"filled"}
	if table, rows = s.table(lukas, d); !table.WithoutRight || len(rows) != 0 || table.Total.Children != 0 {
		t.Errorf("a filter: %v, %d rows", table, len(rows))
	}
	_, _, err := s.print(s.as(lukas), d, nil)
	want(t, "a list of nobody", err, codes.FailedPrecondition, "empty")
	d.Columns[0].Filter = nil
	if _, data, err := s.print(s.as(lukas), d, nil); err != nil || !bytes.Contains(pdftest.Plain(data), pdf.Literal("Für diese Angabe fehlt dir die Berechtigung: AHV-Nummer")) {
		t.Errorf("on paper: %v", err)
	}
	// Nor is it offered to her, and the logins for other services are offered to nobody.
	for who, may := range map[string]bool{lukas: false, claudia: false, andrea: true, karin: true} {
		out, err := s.svc.ListChildLists(s.as(who), &corev1.ListChildListsRequest{})
		s.ok(err)
		keys := map[string]bool{}
		for _, f := range out.Fields {
			keys[f.Key] = true
			if strings.Contains(f.Key, "login") || f.Key == "core.own_contact" {
				t.Errorf("%s may choose %s", who, f.Key)
			}
		}
		if keys["core.ahv_number"] != may || !keys["core.coach"] || !keys["permissions.class"] || out.MayKeepTemplates != may {
			t.Errorf("%s may choose %v", who, slices.Sorted(maps.Keys(keys)))
		}
	}
	// The care staff reads the first letter of a last name.
	if _, rows := s.table(claudia, &def{}); len(rows[0].LastName) > 3 {
		t.Errorf("the care staff reads %s", rows[0].LastName)
	}
}

// Of a child of her own, or one a restriction keeps from her, a member of the staff reads on the list what the class list shows, and nothing else.
func TestReadChildList_ownChild(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	s.field("test.n", number, plain).of[mael] = childdata.Text("3")
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($2::uuid, $3, $3) ON CONFLICT (user_id) DO UPDATE SET updated_at = $3 RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-01,)' FROM g`,
		mael, s.user(andrea), s.clock.Now())
	table, rows := s.table(andrea, &def{Columns: []*corev1.ChildListColumn{col("test.n"), col("core.coach"), col("permissions.class"), col("core.birth_date")}, Shows: both})
	at := slices.IndexFunc(rows, func(r *corev1.ChildListRow) bool { return r.StudentId == mael })
	if c := rows[at].Cells; c[0].State != noRight || c[1].Text == "" || c[2].State != noRight || c[3].State != noRight {
		t.Errorf("her own child: %v", c)
	}
	if !table.Columns[0].Partly || table.Columns[1].Partly || !strings.Contains(counted(table.Total.Numbers[0]), "keine Berechtigung=1") {
		t.Errorf("the columns: %v, %s", table.Columns, counted(table.Total.Numbers[0]))
	}
}

// Who saw a sensitive value stands in the log once for an opening, however often the page asks, and for every print (UJ-17.E212).
//
// @UJ-17.E212
func TestReadChildList_log(t *testing.T) {
	s := newSite(t)
	leo, norah := s.student("Leo Keller"), s.student("Norah Keller")
	sick, card := s.field("test.sick", text, health), s.field("test.card", text, office)
	sick.of[leo], sick.of[norah], card.of[leo] = childdata.Text("x"), childdata.Text("y"), childdata.Text("z")
	trail := func() string {
		return s.text(`SELECT coalesce(string_agg(field || ' ' || after_value, ', ' ORDER BY entry_id), '') FROM admin_audit_log WHERE action = 'CHILD_LIST_SEEN'`)
	}
	opening := key()
	see := func(who string, d *def) {
		t.Helper()
		_, _, err := s.read(s.as(who), &corev1.ReadChildListRequest{Definition: d, OpeningId: opening})
		s.ok(err)
	}
	d := &def{Title: "x", Columns: []*corev1.ChildListColumn{col("test.sick"), col("test.card"), col("core.class", "="+s.text(`SELECT c.name FROM classes c JOIN student_enrollments e USING (class_id) WHERE e.student_id = $1::uuid AND e.active_period @> $2::date`, leo, s.clock.Now()))}}
	see(andrea, d)
	see(andrea, d)
	if len(sick.seen) != 1 || trail() != "child_list_seen 1|Feld test.card" {
		t.Errorf("one opening: %v, %s", sick.seen, trail())
	}
	// A filter on the column itself tells of everybody it leaves out as well.
	d.Columns[0].Filter, d.Columns[2].Filter = []string{"empty"}, nil
	see(andrea, d)
	if !slices.Equal(sick.seen, []string{"CHILD_LIST 1", "CHILD_LIST 1"}) {
		t.Errorf("a filter: %v", sick.seen)
	}
	d.Columns[0].Filter = nil
	// On paper stands only what may, and every print is kept.
	sick.paper[leo] = true
	for range 2 {
		_, _, err := s.print(s.as(andrea), d, nil)
		s.ok(err)
	}
	if !slices.Equal(sick.seen[2:], []string{"CHILD_LIST_PRINT 1", "CHILD_LIST_PRINT 1"}) || !strings.HasSuffix(trail(), "child_list_printed 1|Feld test.card, child_list_printed 1|Feld test.card") {
		t.Errorf("two prints: %v, %s", sick.seen, trail())
	}
	// Without a recent second factor nothing of the health tier is read, and the other columns are.
	s.clock.Advance(11 * time.Minute)
	_, _, err := s.read(s.as(andrea), &corev1.ReadChildListRequest{Definition: d})
	want(t, "an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	s.table(andrea, &def{Columns: []*corev1.ChildListColumn{col("test.card")}})
	// The care staff reads none of it, so nothing asks her.
	s.table(claudia, d)
	s.clock.Advance(25 * time.Hour)
	s.ok(childlists.Maintain(context.Background(), s.pool, s.clock.Now()))
	if n := s.text(`SELECT count(*)::text FROM child_list_openings`); n != "0" {
		t.Errorf("%s openings are kept", n)
	}
}

// An own list is there for its owner alone; a template is everybody's to open and the office's to change.
func TestSaveChildList(t *testing.T) {
	s := newSite(t)
	save := func(who string, req *corev1.SaveChildListRequest) (*corev1.SaveChildListResponse, error) {
		if req.IdempotencyKey = key(); req.Definition == nil {
			req.Definition = &def{Title: "Meine Liste", Columns: []*corev1.ChildListColumn{col("core.coach", "=x"), {Heading: "Da"}, {Heading: ""}}, SortKey: "first_name", GroupKey: "core.coach", Shows: both, Landscape: true}
		}
		return s.svc.SaveChildList(s.as(who), req)
	}
	mine := func(who string) (out []string) {
		got, err := s.svc.ListChildLists(s.as(who), &corev1.ListChildListsRequest{})
		s.ok(err)
		for _, l := range got.Lists {
			if !l.Template {
				out = append(out, l.Title)
			}
		}
		return out
	}
	x, err := save(lukas, &corev1.SaveChildListRequest{})
	s.ok(err)
	if len(mine(lukas)) != 1 || len(mine(petra)) != 0 || len(mine(karin)) != 0 {
		t.Errorf("own lists: %v, %v, %v", mine(lukas), mine(petra), mine(karin))
	}
	table, _, err := s.read(s.as(lukas), &corev1.ReadChildListRequest{ListId: x.ListId})
	s.ok(err)
	if d := table.Definition; d.Title != "Meine Liste" || d.Columns[0].Filter[0] != "=x" || d.Columns[1].Heading != "Da" || d.SortKey != "first_name" || d.GroupKey != "core.coach" || d.Shows != both || !d.Landscape || table.Total.Children != 0 {
		t.Errorf("as it was saved: %v", table)
	}
	_, _, err = s.read(s.as(karin), &corev1.ReadChildListRequest{ListId: x.ListId})
	want(t, "a list of somebody else", err, codes.NotFound, "list")
	_, err = save(karin, &corev1.SaveChildListRequest{ListId: x.ListId, RowVersion: 1})
	want(t, "changing it", err, codes.NotFound, "list")
	_, err = s.svc.DeleteChildList(s.as(karin), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: x.ListId, RowVersion: 1})
	want(t, "removing it", err, codes.NotFound, "list")
	_, err = save(lukas, &corev1.SaveChildListRequest{Template: true})
	want(t, "a template by a teacher", err, codes.PermissionDenied, "template")
	y, err := save(andrea, &corev1.SaveChildListRequest{Template: true})
	s.ok(err)
	_, err = save(karin, &corev1.SaveChildListRequest{Template: true})
	want(t, "a second one of the name", err, codes.AlreadyExists, "title")
	_, _, err = s.read(s.as(claudia), &corev1.ReadChildListRequest{ListId: y.ListId})
	s.ok(err)
	_, err = save(petra, &corev1.SaveChildListRequest{ListId: y.ListId, RowVersion: 1})
	want(t, "a teacher changes a template", err, codes.PermissionDenied, "template")
	_, err = s.svc.DeleteChildList(s.as(petra), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: y.ListId, RowVersion: 1})
	want(t, "a teacher removes a template", err, codes.PermissionDenied, "template")
	z, err := save(karin, &corev1.SaveChildListRequest{ListId: y.ListId, RowVersion: 1, Definition: &def{Title: "Neu"}})
	s.ok(err)
	_, err = save(andrea, &corev1.SaveChildListRequest{ListId: y.ListId, RowVersion: 1})
	want(t, "over a version she did not see", err, codes.Aborted, "stale")
	_, err = s.svc.DeleteChildList(s.as(andrea), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: y.ListId, RowVersion: z.RowVersion})
	s.ok(err)
	if got := s.text(`SELECT string_agg(coalesce(after_value, '-'), ',' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'CHILD_LIST_TEMPLATE'`); !strings.HasPrefix(got, "Meine Liste,Neu,") {
		t.Errorf("the trail: %s", got)
	}
	s.exec(`INSERT INTO child_lists (owner_id, title) SELECT $1::uuid, 'Liste ' || n FROM generate_series(2, 100) n`, s.user(lukas))
	_, err = save(lukas, &corev1.SaveChildListRequest{})
	want(t, "one list too many", err, codes.FailedPrecondition, "full")
}

func TestChildLists_invalid(t *testing.T) {
	s := newSite(t)
	many := func(n int) (out []*corev1.ChildListColumn) {
		for range n {
			out = append(out, &corev1.ChildListColumn{Heading: "x"})
		}
		return out
	}
	for name, d := range map[string]*def{
		"title":   {Title: strings.Repeat("x", 81)},
		"shows":   {Shows: 9},
		"columns": {Columns: many(21)},
		"sort":    {SortKey: "core.coach"},
		"group":   {GroupKey: "core.coach"},
	} {
		_, _, err := s.read(s.as(lukas), &corev1.ReadChildListRequest{Definition: d})
		want(t, name, err, codes.InvalidArgument, name)
	}
	for _, c := range [][]*corev1.ChildListColumn{{col("core.coach"), col("core.coach")}, {col("", "yes")}, {col("core.coach", "")}, {{Heading: strings.Repeat("x", 41)}}} {
		_, _, err := s.read(s.as(lukas), &corev1.ReadChildListRequest{Definition: &def{Columns: c}})
		want(t, "a column", err, codes.InvalidArgument, "columns")
	}
	_, err := s.svc.SaveChildList(s.as(lukas), &corev1.SaveChildListRequest{IdempotencyKey: key(), Definition: &def{}})
	want(t, "without a title", err, codes.InvalidArgument, "title")
	err = s.svc.ReadChildList(&corev1.ReadChildListRequest{OpeningId: "x"}, &pieces[corev1.ReadChildListResponse]{ctx: s.as(lukas)})
	want(t, "without an opening", err, codes.InvalidArgument, "opening_id")
	_, _, err = s.read(s.as(lukas), &corev1.ReadChildListRequest{ListId: "x"})
	want(t, "no ID", err, codes.NotFound, "list")
	_, _, err = s.print(s.as(lukas), &def{}, &commonv1.ListSearch{Text: strings.Repeat("x", 101)})
	want(t, "a long search", err, codes.InvalidArgument, "search")
	for what, err := range map[string]error{
		"list":   func() error { _, err := s.svc.ListChildLists(context.Background(), nil); return err }(),
		"save":   func() error { _, err := s.svc.SaveChildList(context.Background(), nil); return err }(),
		"delete": func() error { _, err := s.svc.DeleteChildList(context.Background(), nil); return err }(),
		"read":   s.svc.ReadChildList(nil, &pieces[corev1.ReadChildListResponse]{ctx: context.Background()}),
		"print":  s.svc.PrintChildList(nil, &pieces[corev1.PrintChildListResponse]{ctx: context.Background()}),
	} {
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", what, err)
		}
	}
}

// The start templates open for every role, and the paper has the title, the site, the level and the day, in portrait and in landscape.
func TestPrintChildList(t *testing.T) {
	s := newSite(t)
	got, err := s.svc.ListChildLists(s.as(petra), &corev1.ListChildListsRequest{})
	s.ok(err)
	var titles []string
	for _, l := range got.Lists {
		titles = append(titles, l.Title)
		for _, who := range []string{petra, claudia, andrea, karin} {
			table, _, err := s.read(s.as(who), &corev1.ReadChildListRequest{ListId: l.Id})
			if err != nil || table.Total.Children == 0 {
				t.Errorf("%s, %s: %v", l.Title, who, err)
			}
		}
	}
	if !slices.Equal(titles, []string{"Fotos und Videos", "GA oder Halbtax", "Geburtstage", "Klassenliste", "Mein Coach"}) {
		t.Errorf("the start templates: %v", titles)
	}
	leo := s.student("Leo Keller")
	d := &def{Title: "Mein Coach", Columns: []*corev1.ChildListColumn{col("core.coach"), {Heading: "Da"}}, GroupKey: "core.coach", Shows: both}
	name, data, err := s.print(s.as(andrea), d, nil)
	s.ok(err)
	plainText := pdftest.Plain(data)
	for _, want := range []string{"Mein Coach", "Keller Leo", "Da", "Auswertung"} {
		if !bytes.Contains(plainText, pdf.Literal(want)) {
			t.Errorf("the paper has no %q", want)
		}
	}
	if name != "mein-coach-2027-01-11.pdf" || !bytes.Contains(plainText, []byte("Alle Stufen \xb7 11.01.2027")) || !bytes.Contains(data, []byte("/MediaBox [0 0 595")) {
		t.Errorf("%s: the head or the page", name)
	}
	d.Landscape = true
	if _, data, err = s.print(s.as(andrea), d, nil); err != nil || !bytes.Contains(data, []byte("/MediaBox [0 0 841")) {
		t.Errorf("in landscape: %v", err)
	}
	// A searched page prints the children it found, and no numbers of others.
	_, data, err = s.print(s.as(andrea), d, &commonv1.ListSearch{Text: "leo", Ids: []string{leo}})
	s.ok(err)
	if plainText = pdftest.Plain(data); !bytes.Contains(plainText, pdf.Literal("Keller Leo")) || bytes.Contains(plainText, pdf.Literal("Keller Norah")) || bytes.Contains(plainText, pdf.Literal("Auswertung")) {
		t.Error("a searched list")
	}
	// The numbers alone name nobody.
	d.Shows = numbers
	_, data, err = s.print(s.as(andrea), d, nil)
	s.ok(err)
	if plainText = pdftest.Plain(data); bytes.Contains(plainText, []byte("Norah")) || !bytes.Contains(plainText, pdf.Literal("Auswertung")) {
		t.Error("the numbers alone")
	}
	// A long text goes on on the next page.
	s.field("test.long", text, plain).of[leo] = childdata.Text(strings.Repeat("Zeile\n", 150) + "Schluss")
	if _, data, err = s.print(s.as(andrea), &def{Columns: []*corev1.ChildListColumn{col("test.long", "filled")}}, nil); err != nil || !bytes.Contains(pdftest.Plain(data), pdf.Literal("Schluss")) {
		t.Errorf("a long text: %v", err)
	}
}

// The site and the level narrow the page and the paper, which names them; what the school says of a child itself can be chosen like a field of the form.
func TestChildLists_place(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	s.exec(`INSERT INTO sites (name) VALUES ('Dorf'), ('Berg')`)
	s.exec(`UPDATE classes SET site_id = (SELECT site_id FROM sites WHERE name = 'Berg') WHERE class_id IN (SELECT class_id FROM student_enrollments WHERE student_id = $1::uuid)`, leo)
	d := &def{Columns: []*corev1.ChildListColumn{col("core.level"), col("core.site"), col("core.grade"), col("core.birth_date"), col("core.languages"), col("core.contacts")}, Shows: both, SortKey: "core.birth_date"}
	all, rows := s.table(andrea, d)
	own := rows[slices.IndexFunc(rows, func(r *corev1.ChildListRow) bool { return r.StudentId == leo })].Cells
	levelName, siteName := own[0].Text, own[1].Text
	req := &corev1.ReadChildListRequest{Definition: d, SiteId: s.text(`SELECT site_id::text FROM sites WHERE name = $1`, siteName), LevelId: s.text(`SELECT level_id::text FROM school_levels WHERE name = $1`, levelName)}
	table, rows, err := s.read(s.as(andrea), req)
	s.ok(err)
	if table.Total.Children == 0 || table.Total.Children >= all.Total.Children {
		t.Errorf("%d of %d children", table.Total.Children, all.Total.Children)
	}
	for _, r := range rows {
		if r.Cells[0].Text != levelName || r.Cells[1].Text != siteName || r.Cells[2].Text == "" {
			t.Errorf("%s: %v", r.FirstName, r.Cells)
		}
	}
	out := &pieces[corev1.PrintChildListResponse]{ctx: s.as(andrea)}
	s.ok(s.svc.PrintChildList(&corev1.PrintChildListRequest{List: req}, out))
	var data []byte
	for _, p := range out.got {
		data = append(data, p.File.Data...)
	}
	if head := pdftest.Plain(data); !bytes.Contains(head, []byte(siteName)) || !bytes.Contains(head, []byte(levelName)) || !strings.HasPrefix(out.got[0].File.FileName, "liste-") {
		t.Errorf("the head of %s", out.got[0].File.FileName)
	}
}
