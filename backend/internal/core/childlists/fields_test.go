package childlists_test

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The own fields of a list (slice 9B.22; REQ-CUST-GOV-093): UJ-17.E216.

const (
	choice = corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE
	date   = corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY
)

func ownOf(name string, kind corev1.ChildFieldKind, perFamily bool, options ...string) *corev1.ChildListOwnField {
	return &corev1.ChildListOwnField{Id: key(), Name: name, Kind: kind, PerFamily: perFamily, Options: options}
}

// with is a list with own fields as its columns.
func with(title string, fields ...*corev1.ChildListOwnField) *def {
	d := &def{Title: title, Fields: fields, Shows: both}
	for _, f := range fields {
		d.Columns = append(d.Columns, col("own."+f.Id))
	}
	return d
}

func (s *site) save(who string, d *def) *corev1.ChildListSummary {
	s.t.Helper()
	x, err := s.svc.SaveChildList(s.as(who), &corev1.SaveChildListRequest{IdempotencyKey: key(), Definition: d})
	s.ok(err)
	return s.has(who, x.ListId)
}

func (s *site) has(who, id string) *corev1.ChildListSummary {
	s.t.Helper()
	all, err := s.svc.ListChildLists(s.as(who), &corev1.ListChildListsRequest{})
	s.ok(err)
	for _, l := range all.Lists {
		if l.Id == id {
			return l
		}
	}
	return nil
}

func (s *site) fill(who string, l *corev1.ChildListSummary, field int, student, unit string, v *corev1.ChildValue) error {
	_, err := s.svc.FillChildList(s.as(who), &corev1.FillChildListRequest{IdempotencyKey: key(), ListId: l.Id, FieldId: l.Definition.Fields[field].Id, StudentId: student, UnitId: unit, Value: v})
	return err
}

func (s *site) rowOf(who, list, student string) *corev1.ChildListRow {
	s.t.Helper()
	_, rows, err := s.read(s.as(who), &corev1.ReadChildListRequest{ListId: list})
	s.ok(err)
	i := slices.IndexFunc(rows, func(r *corev1.ChildListRow) bool { return r.StudentId == student })
	if i < 0 {
		return nil
	}
	return rows[i]
}

func (s *site) share(who, list string, with ...string) error {
	var ids []string
	for _, name := range with {
		ids = append(ids, s.user(name))
	}
	_, err := s.svc.ShareChildList(s.as(who), &corev1.ShareChildListRequest{IdempotencyKey: key(), ListId: list, UserIds: ids})
	return err
}

// Every kind is filled in, filtered, grouped, counted and printed like a field of the directory; the answers are sealed.
func TestFillChildList_kinds(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo Keller"), s.student("Mael Wyss")
	l := s.save(lukas, with("Lager", ownOf("Bemerkung", text, false), ownOf("Franken", number, false), ownOf("Darf baden", yesNo, false), ownOf("Zelt", choice, false, "Rot", "Blau"), ownOf("Ankunft", date, false)))
	day := &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: &commonv1.LocalDate{Year: 2027, Month: 2, Day: 1}}}
	for i, v := range []*corev1.ChildValue{childdata.Text("bringt Gitarre"), childdata.Text("20"), yes(true), childdata.Text("2"), day} {
		s.ok(s.fill(lukas, l, i, leo, leo, v))
	}
	var got []string
	for _, c := range s.rowOf(lukas, l.Id, leo).Cells {
		got = append(got, c.Text)
	}
	if want := []string{"bringt Gitarre", "20", "Ja", "Blau", "01.02.2027"}; !slices.Equal(got, want) {
		t.Errorf("filled in: %q", got)
	}
	if c := s.rowOf(lukas, l.Id, mael).Cells[0]; c.State != open || len(c.Units) != 1 || c.Units[0].Id != mael {
		t.Errorf("nobody has filled in: %v", c)
	}
	s.ok(s.fill(lukas, l, 1, mael, mael, childdata.Text("5")))
	table, _, err := s.read(s.as(lukas), &corev1.ReadChildListRequest{ListId: l.Id})
	s.ok(err)
	if n := table.Total.Numbers[1]; n.Sum != "25" {
		t.Errorf("the sum: %v", n)
	}
	d := s.has(lukas, l.Id).Definition
	d.Columns[3].Filter, d.GroupKey = []string{"=2"}, d.Columns[3].Key
	table, rows := s.table(lukas, d)
	if !slices.Equal(names(rows), []string{"Leo Keller"}) || table.Groups[0].Name != "Blau" {
		t.Errorf("only blue tents: %v in %v", names(rows), table.Groups)
	}
	_, data, err := s.print(s.as(lukas), d, nil)
	s.ok(err)
	if !bytes.Contains(pdftest.Plain(data), pdf.Literal("bringt Gitarre")) {
		t.Error("the paper has no answer")
	}
	var stored []byte
	s.ok(s.pool.QueryRow(context.Background(), `SELECT string_agg(value_sealed, ''::bytea) FROM child_list_answers`).Scan(&stored))
	if bytes.Contains(stored, []byte("Gitarre")) {
		t.Error("an answer is stored open")
	}
	// Without a value it is nobody's answer any more.
	s.ok(s.fill(lukas, l, 0, leo, leo, nil))
	if c := s.rowOf(lukas, l.Id, leo).Cells[0]; c.State != open {
		t.Errorf("taken away: %v", c)
	}
	s.want("a word for a number", s.fill(lukas, l, 1, leo, leo, childdata.Text("viel")), "number")
	s.want("an option that is none", s.fill(lukas, l, 3, leo, leo, childdata.Text("3")), "option")
}

func (s *site) want(what string, err error, message string) {
	s.t.Helper()
	want(s.t, what, err, codes.InvalidArgument, message)
}

// A family is a household: it answers once for all its children and counts once; parents apart have an answer each, with their names.
func TestFillChildList_families(t *testing.T) {
	s := newSite(t)
	leo, norah, mael := s.student("Leo Keller"), s.student("Norah Keller"), s.student("Mael Wyss")
	for name, town := range map[string]string{"Reto Wyss": "Hofmatt", "Sandra Wyss": "Thun"} {
		s.exec(`WITH h AS (INSERT INTO households (street, postal_code, town, country_code) VALUES ('Dorfweg', '3000', $2, 'CH') RETURNING household_id)
			UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = $1::uuid`, s.user(name), town)
	}
	d := with("Schulfest", ownOf("Anzahl Personen", number, true))
	d.GroupKey = "core.class"
	l := s.save(andrea, d)
	home := s.rowOf(andrea, l.Id, leo).Cells[0].Units
	if len(home) != 1 || home[0].Name != "" {
		t.Fatalf("one family: %v", home)
	}
	s.ok(s.fill(andrea, l, 0, leo, home[0].Id, childdata.Text("4")))
	if c := s.rowOf(andrea, l.Id, norah).Cells[0]; c.Text != "4" || c.Units[0].Id != home[0].Id {
		t.Errorf("her brother's answer is the family's: %v", c)
	}
	apart := s.rowOf(andrea, l.Id, mael).Cells[0]
	if len(apart.Units) != 2 || apart.Units[0].Name != "Reto Wyss" || apart.Units[1].Name != "Sandra Wyss" {
		t.Fatalf("two households: %v", apart)
	}
	s.ok(s.fill(andrea, l, 0, mael, apart.Units[1].Id, childdata.Text("2")))
	c := s.rowOf(andrea, l.Id, mael).Cells[0]
	if c.State != corev1.ChildListCellState_CHILD_LIST_CELL_STATE_VALUE || c.Units[0].State != open || !strings.Contains(c.Text, "Sandra Wyss: 2") || !strings.Contains(c.Text, "Reto Wyss: noch nicht beantwortet") {
		t.Errorf("one of two has answered: %v", c)
	}
	table, _, err := s.read(s.as(andrea), &corev1.ReadChildListRequest{ListId: l.Id})
	s.ok(err)
	in := 0
	for _, g := range table.Groups {
		if strings.Contains(counted(g.Numbers[0]), "sum=4") {
			in++
		}
	}
	if in != 1 || table.Total.Numbers[0].Sum != "6" || !table.FamiliesOverlap || !table.Columns[0].PerFamily {
		t.Errorf("%d groups with the family, in total %v", in, table.Total.Numbers[0])
	}
	// The care staff read whose answer it is not.
	s.ok(s.share(andrea, l.Id, claudia))
	if c := s.rowOf(claudia, l.Id, mael).Cells[0]; c.Units[0].Name != "Familie 1" || c.Units[1].Name != "Familie 2" || strings.Contains(c.Text, "Wyss") {
		t.Errorf("the care staff reads: %v", c)
	}
	// A child for whom nobody can be asked counts as one without an answer.
	s.exec(`DELETE FROM student_guardians WHERE student_id = $1::uuid`, mael)
	table, _, err = s.read(s.as(andrea), &corev1.ReadChildListRequest{ListId: l.Id})
	s.ok(err)
	if n := table.Total.Numbers[0]; !strings.Contains(counted(n), "ohne Angabe=1") {
		t.Errorf("a child without a family: %s", counted(n))
	}
	s.want("the unit of another family", s.fill(andrea, l, 0, mael, home[0].Id, childdata.Text("1")), "unit")
	s.want("the child for a family", s.fill(andrea, l, 0, mael, mael, childdata.Text("1")), "unit")
}

// UJ-17.E216: her own child, a list that is not shared, an answer that does not open, and a child who has left.
//
// @UJ-17.E216
func TestChildLists_ownFieldRights(t *testing.T) {
	t.Run("her own child", ownChildInAList)
	t.Run("shared or not", sharedList)
	t.Run("shared with somebody who has left", sharedWithSomebodyGone)
	t.Run("narrowed by a field that is gone", narrowedByAFieldGone)
	t.Run("narrowed by a sensitive field before", narrowedBefore)
	t.Run("her own household", ownHouseholdInAList)
	t.Run("an answer that does not open", brokenAnswer)
	t.Run("a year after leaving", answersAfterLeaving)
}

// An answer that does not open is neither empty nor missing.
func brokenAnswer(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael Wyss")
	l := s.save(lukas, with("Lager", ownOf("Franken", number, false)))
	s.ok(s.fill(lukas, l, 0, mael, mael, childdata.Text("5")))
	s.exec(`UPDATE child_list_answers SET value_sealed = '\x000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c' WHERE student_id = $1::uuid`, mael)
	if c := s.rowOf(lukas, l.Id, mael).Cells[0]; c.State != unreadable || c.Units[0].Value != nil {
		t.Errorf("broken: %v", c)
	}
}

// Shared with single people: they open, fill in and print the list, each with her rights; only the owner changes, shares and removes it.
func sharedList(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	secret := s.field("test.secret", text, plain)
	secret.of[leo], secret.unread[leo] = childdata.Text("nur fürs Büro"), true
	d := with("Ausflug", ownOf("Bezahlt", yesNo, false))
	d.Columns = append(d.Columns, col("test.secret"))
	l := s.save(andrea, d)
	if s.has(petra, l.Id) != nil {
		t.Error("it is there before it is shared")
	}
	want(t, "filling in what is not hers", s.fill(petra, l, 0, leo, leo, yes(true)), codes.NotFound, "list")
	s.ok(s.share(andrea, l.Id, petra, claudia))
	x := s.has(petra, l.Id)
	if x == nil || x.MayChange || x.OwnerName != andrea || len(x.SharedWith) != 0 || len(s.has(andrea, l.Id).SharedWith) != 2 {
		t.Fatalf("as Petra has it: %v", x)
	}
	s.ok(s.fill(petra, l, 0, leo, leo, yes(true)))
	if c := s.rowOf(petra, l.Id, leo).Cells; c[0].Text != "Ja" || c[1].State != noRight || c[1].Text != "" {
		t.Errorf("Petra reads: %v", c)
	}
	if c := s.rowOf(claudia, l.Id, leo).Cells; c[0].Text != "Ja" {
		t.Errorf("the care staff reads: %v", c)
	}
	_, _, err := s.print(s.as(petra), x.Definition, nil)
	s.ok(err)
	_, err = s.svc.SaveChildList(s.as(petra), &corev1.SaveChildListRequest{IdempotencyKey: key(), ListId: l.Id, RowVersion: x.RowVersion, Definition: x.Definition})
	want(t, "changing it", err, codes.PermissionDenied, "owner")
	_, err = s.svc.DeleteChildList(s.as(petra), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: l.Id, RowVersion: x.RowVersion})
	want(t, "removing it", err, codes.PermissionDenied, "owner")
	want(t, "sharing it on", s.share(petra, l.Id, lukas), codes.PermissionDenied, "owner")
	s.want("with a parent", s.share(andrea, l.Id, "Mirjam Keller"), "people")
	s.ok(s.share(andrea, l.Id, claudia))
	if s.has(petra, l.Id) != nil {
		t.Error("it is still there after sharing ended")
	}
	// Her definition alone does not open the answers of a list that is not hers.
	_, rows := s.table(petra, x.Definition)
	for _, r := range rows {
		if c := r.Cells[0]; c.State != open {
			t.Fatalf("the answers through the definition: %v", c)
		}
	}
	templates, err := s.svc.ListChildLists(s.as(andrea), &corev1.ListChildListsRequest{})
	s.ok(err)
	i := slices.IndexFunc(templates.Lists, func(l *corev1.ChildListSummary) bool { return l.Template })
	s.want("a template", s.share(andrea, templates.Lists[i].Id, petra), "people")
	if len(templates.People) == 0 || slices.ContainsFunc(templates.People, func(p *corev1.ChildListPerson) bool { return p.Name == andrea || p.Name == "Mirjam Keller" }) {
		t.Errorf("with whom she can share: %v", templates.People)
	}
}

// Somebody who has left the team stops nobody from taking the list away from the others, or from giving it to more people; only who is new is asked about.
func sharedWithSomebodyGone(t *testing.T) {
	s := newSite(t)
	l := s.save(andrea, with("Ausflug", ownOf("Bezahlt", yesNo, false)))
	s.ok(s.share(andrea, l.Id, petra, claudia))
	s.exec(`UPDATE users SET status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(petra))
	s.ok(s.share(andrea, l.Id, petra, claudia, lukas))
	if x := s.has(andrea, l.Id).SharedWith; len(x) != 2 || slices.Contains(x, s.user(petra)) {
		t.Errorf("shared with %v", x)
	}
	s.want("with her again", s.share(andrea, l.Id, petra), "people")
	s.ok(s.share(andrea, l.Id, lukas))
	s.ok(s.share(andrea, l.Id))
	if x := s.has(andrea, l.Id).SharedWith; len(x) != 0 {
		t.Errorf("taken away: %v", x)
	}
}

// Nobody can say any more who reads a field that the school has taken away, so what was asked of the children it chose stays with the owner, who chose them.
func narrowedByAFieldGone(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	l := s.save(andrea, with("Ausflug", ownOf("Bemerkung", text, false)))
	s.ok(s.fill(andrea, l, 0, leo, leo, childdata.Text("Büro")))
	s.ok(s.share(andrea, l.Id, petra))
	if c := s.rowOf(petra, l.Id, leo).Cells[0]; c.Text != "Büro" {
		t.Errorf("before: %v", c)
	}
	s.exec(`UPDATE child_lists SET narrowed = '{test.gone}' WHERE list_id = $1::uuid`, l.Id)
	if c := s.rowOf(petra, l.Id, leo).Cells[0]; c.State != corev1.ChildListCellState_CHILD_LIST_CELL_STATE_EMPTY || c.Text != "" || len(c.Units) != 0 { // the column says that she has no right
		t.Errorf("a colleague reads: %v", c)
	}
	want(t, "she fills in", s.fill(petra, l, 0, leo, leo, childdata.Text("x")), codes.PermissionDenied, "student")
	if c := s.rowOf(andrea, l.Id, leo).Cells[0]; c.Text != "Büro" {
		t.Errorf("the owner reads: %v", c)
	}
	s.ok(s.fill(andrea, l, 0, leo, leo, childdata.Text("neu")))
}

// The answers tell who passed a filter that is gone: they and whatever is told of the question ask for the second factor of the field, and its log keeps it.
func narrowedBefore(t *testing.T) {
	s := newSite(t)
	leo, mael := s.student("Leo Keller"), s.student("Mael Wyss")
	sick := s.field("test.sick", text, health)
	sick.of[leo] = childdata.Text("Nussallergie")
	l := s.save(andrea, with("Lager", ownOf("Bemerkung", text, false)))
	s.ok(s.fill(andrea, l, 0, leo, leo, childdata.Text("Büro")))
	ctx := s.as(andrea)
	p, _ := session.PrincipalFrom(ctx)
	tells := func(opening string) (x childlists.Sight, err error) {
		return x, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			x, err = s.svc.Tells(ctx, tx, s.clock.Now(), p, l.Id, opening, []string{leo, mael})
			return err
		})
	}
	if _, err := tells(key()); err != nil || len(sick.seen) != 0 {
		t.Errorf("without a filter: %v, %v", err, sick.seen)
	}
	s.exec(`UPDATE child_lists SET narrowed = '{test.sick}' WHERE list_id = $1::uuid`, l.Id)
	opening := key()
	for range 2 {
		_, _, err := s.read(ctx, &corev1.ReadChildListRequest{ListId: l.Id, OpeningId: opening})
		s.ok(err)
		x, err := tells(opening)
		s.ok(err)
		if !x.Sees(leo) {
			t.Error("the office does not see Leo")
		}
	}
	// The list tells of Leo, who has an answer; the question also of Mael.
	if !slices.Equal(sick.seen, []string{"CHILD_LIST 1", "CHILD_LIST 1"}) {
		t.Errorf("the log: %v", sick.seen)
	}
	s.clock.Advance(11 * time.Minute)
	_, err := tells(key())
	want(t, "the question with an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, _, err = s.read(ctx, &corev1.ReadChildListRequest{ListId: l.Id})
	want(t, "the list with an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
}

// The answer of her own household is not hers to read or to enter, also in the row of a child who is not linked to her.
func ownHouseholdInAList(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	s.exec(`WITH h AS (INSERT INTO households (street, postal_code, town, country_code) VALUES ('Dorfweg', '3000', 'Hofmatt', 'CH') RETURNING household_id)
		UPDATE guardians SET household_id = h.household_id FROM h WHERE user_id = $1::uuid`, s.user("Mirjam Keller"))
	l := s.save(andrea, with("Schulfest", ownOf("Anzahl Personen", number, true)))
	s.ok(s.share(andrea, l.Id, petra))
	home := s.rowOf(petra, l.Id, leo).Cells[0].Units[0].Id
	s.ok(s.fill(petra, l, 0, leo, home, childdata.Text("4")))
	s.exec(`INSERT INTO guardians (user_id, household_id, created_at, updated_at) VALUES ($1::uuid, $2::uuid, '2026-08-01', '2026-08-01')`, s.user(petra), home)
	if c := s.rowOf(petra, l.Id, leo).Cells[0]; c.State != noRight || c.Text != "" {
		t.Errorf("she reads: %v", c)
	}
	want(t, "she fills in", s.fill(petra, l, 0, leo, home, childdata.Text("5")), codes.PermissionDenied, "student")
	if c := s.rowOf(andrea, l.Id, leo).Cells[0]; c.Text != "4" {
		t.Errorf("the office reads: %v", c)
	}
}

// Nobody of the team reads here what was answered about a child of her own.
func ownChildInAList(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	l := s.save(andrea, with("Ausflug", ownOf("Bemerkung", text, false)))
	s.ok(s.fill(andrea, l, 0, leo, leo, childdata.Text("Büro")))
	s.exec(`WITH g AS (INSERT INTO guardians (user_id, created_at, updated_at) VALUES ($2::uuid, '2026-08-01', '2026-08-01') RETURNING guardian_id)
		INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period) SELECT $1::uuid, guardian_id, true, true, false, false, true, false, '[2026-08-01,)' FROM g`, leo, s.user(petra))
	s.ok(s.share(andrea, l.Id, petra))
	if c := s.rowOf(petra, l.Id, leo).Cells[0]; c.State != noRight || c.Text != "" || len(c.Units) != 0 {
		t.Errorf("she reads: %v", c)
	}
	want(t, "she fills in", s.fill(petra, l, 0, leo, leo, childdata.Text("x")), codes.PermissionDenied, "student")
}

// What was answered stays: a field with answers keeps its question, also when it is left out; a template has none; a copy begins without answers.
func TestSaveChildList_fields(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	d := with("Lager", ownOf("Zelt", choice, false, "Rot", "Blau"), ownOf("Znüni", text, false))
	d.SortKey, d.GroupKey = "own."+d.Fields[1].Id, "own."+d.Fields[0].Id
	l := s.save(lukas, d)
	if g := l.Definition; g.GroupKey != "own."+g.Fields[0].Id || g.SortKey != "own."+g.Fields[1].Id || g.Columns[0].Key != g.GroupKey {
		t.Fatalf("the new fields have other names: %v", g)
	}
	s.ok(s.fill(lukas, l, 0, leo, leo, childdata.Text("2")))
	save := func(change func(d *def)) error {
		x := s.has(lukas, l.Id)
		change(x.Definition)
		_, err := s.svc.SaveChildList(s.as(lukas), &corev1.SaveChildListRequest{IdempotencyKey: key(), ListId: l.Id, RowVersion: x.RowVersion, Definition: x.Definition})
		return err
	}
	want(t, "other options", save(func(d *def) { d.Fields[0].Options = []string{"Grün", "Gelb"} }), codes.FailedPrecondition, "answered")
	want(t, "for families", save(func(d *def) { d.Fields[0].PerFamily = true }), codes.FailedPrecondition, "answered")
	s.ok(save(func(d *def) { d.Fields[0].Name, d.Fields[1].Kind = "Zeltfarbe", number }))
	s.ok(save(func(d *def) { d.Fields, d.Columns, d.SortKey, d.GroupKey = nil, nil, "", "" }))
	if f := s.has(lukas, l.Id).Definition.Fields; len(f) != 1 || f[0].Name != "Zeltfarbe" {
		t.Errorf("left out: %v", f)
	}
	s.ok(save(func(d *def) { d.Columns = append(d.Columns, col("own."+d.Fields[0].Id)) }))
	if c := s.rowOf(lukas, l.Id, leo).Cells[0]; c.Text != "Blau" {
		t.Errorf("put back: %v", c)
	}
	again := s.save(lukas, s.has(lukas, l.Id).Definition)
	if c := s.rowOf(lukas, again.Id, leo).Cells[0]; again.Definition.Fields[0].Id == l.Definition.Fields[0].Id || c.State != open {
		t.Errorf("a copy: %v", c)
	}
	_, err := s.svc.SaveChildList(s.as(andrea), &corev1.SaveChildListRequest{IdempotencyKey: key(), Template: true, Definition: with("Vorlage", ownOf("Zelt", text, false))})
	s.want("a template", err, "fields")
	twice := ownOf("A", text, false)
	many := make([]*corev1.ChildListOwnField, 21)
	for i := range many {
		many[i] = ownOf("Feld "+strconv.Itoa(i), text, false)
	}
	for what, f := range map[string][]*corev1.ChildListOwnField{"no name": {ownOf(" ", text, false)}, "one option": {ownOf("A", choice, false, "x")}, "the same option": {ownOf("A", choice, false, "x", "x")},
		"another kind": {ownOf("A", corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK, false)}, "no ID": {{Name: "A", Kind: text}}, "twice": {twice, twice}, "too many": many} {
		_, _, err := s.read(s.as(lukas), &corev1.ReadChildListRequest{Definition: &def{Fields: f}})
		s.want(what, err, "fields")
	}
	_, _, err = s.read(s.as(lukas), &corev1.ReadChildListRequest{Definition: &def{Note: strings.Repeat("x", 2001)}})
	s.want("a long text", err, "note")
	want(t, "a field of another list", s.fill(lukas, again, 0, leo, leo, childdata.Text("9")), codes.InvalidArgument, "option")
	again.Definition.Fields[0].Id = l.Definition.Fields[0].Id
	want(t, "the ID of another list", s.fill(lukas, again, 0, leo, leo, childdata.Text("1")), codes.NotFound, "field")
}

// Once the parents were asked, the feature that asks hears of every answer the school enters and of the end of the list, and its word counts.
func TestAsk(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	var heard []string
	var says error
	s.svc.SetAsking(childlists.Asking{
		Filled: func(_ context.Context, _ pgx.Tx, _ time.Time, _ session.Principal, _ string, u childlists.Unit) error {
			heard = append(heard, "filled "+strconv.Itoa(len(u.Students)))
			return says
		},
		Removed: func(context.Context, pgx.Tx, time.Time, session.Principal, string) error {
			heard = append(heard, "removed")
			return nil
		}})
	d := with("Fest", ownOf("Kuchen", text, false))
	d.Columns = append(d.Columns, col("core.class", "=3./4. Klasse"))
	l := s.save(lukas, d)
	s.ok(s.fill(lukas, l, 0, leo, leo, childdata.Text("Apfel")))
	reached := func(who string) (n int, may bool, err error) {
		err = pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
			ctx := s.as(who)
			p, _ := session.PrincipalFrom(ctx)
			r, err := s.svc.Reached(ctx, tx, s.clock.Now(), p, l.Id, "", "", key())
			n, may = len(r.Students), r.May
			return err
		})
		return n, may, err
	}
	if n, may, err := reached(lukas); err != nil || !may || n == 0 || n > 12 {
		t.Errorf("his class: %d, %t, %v", n, may, err)
	}
	_, _, err := reached(karin)
	want(t, "the office before", err, codes.NotFound, "list")
	s.ok(pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error { return childlists.Ask(context.Background(), tx, l.Id) }))
	if _, may, err := reached(karin); err != nil || !may {
		t.Errorf("the office after: %t, %v", may, err)
	}
	s.ok(s.fill(karin, l, 0, leo, leo, childdata.Text("Birne")))
	says = context.Canceled
	if s.fill(lukas, l, 0, leo, leo, childdata.Text("Zwetschge")) == nil {
		t.Error("the feature refused it")
	}
	if c := s.rowOf(lukas, l.Id, leo).Cells[0]; c.Text != "Birne" {
		t.Errorf("what holds: %v", c)
	}
	x := s.has(lukas, l.Id)
	x.Definition.Fields = append(x.Definition.Fields, ownOf("Getränk", text, false))
	_, err = s.svc.SaveChildList(s.as(lukas), &corev1.SaveChildListRequest{IdempotencyKey: key(), ListId: l.Id, RowVersion: x.RowVersion, Definition: x.Definition})
	want(t, "one more question", err, codes.FailedPrecondition, "answered")
	_, err = s.svc.DeleteChildList(s.as(lukas), &corev1.DeleteChildListRequest{IdempotencyKey: key(), ListId: l.Id, RowVersion: x.RowVersion})
	s.ok(err)
	if !slices.Equal(heard, []string{"filled 1", "filled 1", "removed"}) {
		t.Errorf("heard: %v", heard)
	}
}

// The answers about a child go a year after the child has left, those of a family with its last child.
func answersAfterLeaving(t *testing.T) {
	s := newSite(t)
	leo := s.student("Leo Keller")
	l := s.save(andrea, with("Fest", ownOf("Kuchen", text, false), ownOf("Personen", number, true)))
	home := s.rowOf(andrea, l.Id, leo).Cells[1].Units[0].Id
	s.ok(s.fill(andrea, l, 0, leo, leo, childdata.Text("Apfel")))
	s.ok(s.fill(andrea, l, 1, leo, home, childdata.Text("4")))
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-01-01') WHERE student_id = $1::uuid`, leo)
	left := func(at time.Time) string {
		s.ok(childlists.Maintain(context.Background(), s.pool, at))
		return s.text(`SELECT count(student_id) || ' ' || count(*) FROM child_list_answers`)
	}
	if got := left(time.Date(2027, 12, 30, 4, 0, 0, 0, time.UTC)); got != "1 2" {
		t.Errorf("before the year is over: %s", got)
	}
	if got := left(time.Date(2028, 1, 2, 4, 0, 0, 0, time.UTC)); got != "0 1" {
		t.Errorf("after it, with a sister at the school: %s", got)
	}
}

// A print that finds nobody still says that nobody is it, so the log keeps whose value was opened for it.
func TestPrintChildList_nobodyIsLogged(t *testing.T) {
	s := newSite(t)
	v := s.field("test.sick", text, health)
	leo := s.student("Leo Keller")
	v.of[leo], v.paper[leo] = childdata.Text("Asthma"), true
	_, _, err := s.print(s.as(andrea), &def{Title: "Notfall", Columns: []*corev1.ChildListColumn{col("test.sick", "open")}}, nil)
	want(t, "nobody", err, codes.FailedPrecondition, "empty")
	if !slices.Equal(v.seen, []string{"CHILD_LIST_PRINT 1"}) {
		t.Errorf("the log: %v", v.seen)
	}
}

func TestFields_withoutSession(t *testing.T) {
	s := newSite(t)
	if _, err := s.svc.ShareChildList(context.Background(), nil); status.Code(err) != codes.Unauthenticated {
		t.Errorf("sharing: %v", err)
	}
	if _, err := s.svc.FillChildList(context.Background(), nil); status.Code(err) != codes.Unauthenticated {
		t.Errorf("filling in: %v", err)
	}
}
