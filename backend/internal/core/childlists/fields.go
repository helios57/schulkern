package childlists

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The own fields of a list (REQ-CUST-GOV-093, -094; slice 9B.22): what the school wants to know once, for each child or for each of her families, filled in by whoever has
// the list or answered by the parents, whom the feature comm asks (Asking). A column names one by its key, and the table works with it as with a field of the directory.

// ownPrefix begins the key of the column of an own field; its ID follows.
const ownPrefix = "own."

const (
	maxFields  = 20
	maxName    = 120
	maxNote    = 2000
	maxOptions = 20
	maxOption  = 60
	maxShared  = 50
)

// Sealed are the answers for `schulkern rotate-keys`: the AAD names whose answer it is and the field.
var Sealed = sealed.Column{Table: "child_list_answers", ID: "unit_id", Column: "value_sealed", FieldColumn: "field_id", Label: "child_list"}

// Asking is what the feature that asks the parents does with a list; without it nobody is asked.
type Asking struct {
	// Filled follows an answer that the school entered. It refuses one that is too late for p.
	Filled func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list string, unit Unit) error
	// Removed takes back what the parents of a list are still asked, before the list goes.
	Removed func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list string) error
}

// SetAsking registers the feature that asks; only at the start.
func (s *Service) SetAsking(a Asking) { s.asking = a }

const kindPrefix = "CHILD_FIELD_KIND_"

var ownKinds = []corev1.ChildFieldKind{corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER, corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO,
	corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY}

func checkedFields(list []*corev1.ChildListOwnField) (out []*corev1.ChildListOwnField, err error) {
	wrong := command.Invalid("fields")
	if len(list) > maxFields {
		return nil, wrong
	}
	seen := map[string]bool{}
	for _, f := range list {
		x := &corev1.ChildListOwnField{Id: command.Canonical(f.GetId()), Kind: f.GetKind(), PerFamily: f.GetPerFamily()}
		if x.Name, err = command.Name("fields", f.GetName(), maxName); err != nil {
			return nil, err
		}
		if x.Id == "" || seen[x.Id] || !slices.Contains(ownKinds, x.Kind) {
			return nil, wrong
		}
		seen[x.Id] = true
		if x.Kind == corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE {
			for _, o := range f.GetOptions() {
				name, err := command.Name("fields", o, maxOption)
				if err != nil || slices.Contains(x.Options, name) {
					return nil, wrong
				}
				x.Options = append(x.Options, name)
			}
			if len(x.Options) < 2 || len(x.Options) > maxOptions {
				return nil, wrong
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func sameQuestion(a, b *corev1.ChildListOwnField) bool {
	return a.Kind == b.Kind && a.PerFamily == b.PerFamily && slices.Equal(a.Options, b.Options)
}

func readFields(ctx context.Context, tx pgx.Tx, ids []string, each func(list string, f *corev1.ChildListOwnField)) error {
	rows, err := tx.Query(ctx, `SELECT list_id::text, field_id::text, name, kind, options, per_family FROM child_list_fields WHERE list_id = ANY($1::uuid[]) ORDER BY list_id, place, field_id`, ids)
	if err != nil {
		return err
	}
	var list, kind string
	var f corev1.ChildListOwnField
	_, err = pgx.ForEachRow(rows, []any{&list, &f.Id, &f.Name, &kind, &f.Options, &f.PerFamily}, func() error {
		each(list, &corev1.ChildListOwnField{Id: f.Id, Name: f.Name, Kind: corev1.ChildFieldKind(corev1.ChildFieldKind_value[kindPrefix+kind]), Options: slices.Clone(f.Options), PerFamily: f.PerFamily})
		return nil
	})
	return err
}

// writeFields keeps the own fields of a list and names the columns by them. A field that has answers, or that the parents were asked, stays as it is, also when the
// definition leaves it out: it can be put on the list again.
func writeFields(ctx context.Context, tx pgx.Tx, list string, was *corev1.ChildListSummary, d *corev1.ChildListDefinition) error {
	before := map[string]*corev1.ChildListOwnField{}
	for _, f := range was.GetDefinition().GetFields() {
		before[f.Id] = f
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT field_id::text FROM child_list_answers JOIN child_list_fields USING (field_id) WHERE list_id = $1::uuid`, list)
	if err != nil {
		return err
	}
	answered, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	fixed := func(id string) bool { return was.GetAsked() || slices.Contains(answered, id) }
	kept := []string{}
	for place, f := range d.Fields {
		old := before[f.Id]
		if old == nil {
			if was.GetAsked() {
				return command.Refused("answered")
			}
			sent := f.Id
			if err := tx.QueryRow(ctx, `INSERT INTO child_list_fields (list_id, place, name, kind, options, per_family) VALUES ($1::uuid, $2, $3, $4, $5, $6) RETURNING field_id::text`,
				list, place, f.Name, strings.TrimPrefix(f.Kind.String(), kindPrefix), append([]string{}, f.Options...), f.PerFamily).Scan(&f.Id); err != nil {
				return err
			}
			renamed(d, ownPrefix+sent, ownPrefix+f.Id)
			kept = append(kept, f.Id)
			continue
		}
		if fixed(f.Id) && !sameQuestion(old, f) || was.GetAsked() && old.Name != f.Name {
			return command.Refused("answered")
		}
		if _, err := tx.Exec(ctx, `UPDATE child_list_fields SET place = $2, name = $3, kind = $4, options = $5, per_family = $6 WHERE field_id = $1::uuid`,
			f.Id, place, f.Name, strings.TrimPrefix(f.Kind.String(), kindPrefix), append([]string{}, f.Options...), f.PerFamily); err != nil {
			return err
		}
		kept = append(kept, f.Id)
	}
	for id := range before {
		if fixed(id) {
			kept = append(kept, id)
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM child_list_fields WHERE list_id = $1::uuid AND field_id <> ALL($2::uuid[])`, list, kept)
	return err
}

// renamed gives a field another key wherever the definition names it.
func renamed(d *corev1.ChildListDefinition, from, to string) {
	for _, c := range d.Columns {
		if c.Key == from {
			c.Key = to
		}
	}
	if d.SortKey == from {
		d.SortKey = to
	}
	if d.GroupKey == from {
		d.GroupKey = to
	}
}

// ownField is an own field as the table works with it; stored: its answers are those of a list the reader has.
type ownField struct {
	childdata.Field
	id                string
	perFamily, stored bool
	list              source
	asks              []childdata.Field // that chose whom the list asked (source.known)
}

// source is the list an own field belongs to, for one reader; without an ID nobody has kept the field yet. narrowed are the fields that narrow it, or did when somebody
// was asked or had answered: an own field tells who was asked, and so who passed that filter.
type source struct {
	id       string
	owned    bool
	narrowed []string
}

// narrowedBy are the fields that narrow a list l now, or did before. An own field has the same readers as the others of its list, and the class stands beside every name.
const narrowedBy = `ARRAY(SELECT unnest(l.narrowed) UNION SELECT c.field_key FROM child_list_columns c
	WHERE c.list_id = l.list_id AND c.filter <> '{}' AND c.field_key <> '` + childdata.KeyClass + `' AND NOT starts_with(c.field_key, '` + ownPrefix + `') ORDER BY 1)`

// narrowed remembers what narrows a list before its columns change, once it has answers or its parents were asked.
func narrowed(ctx context.Context, tx pgx.Tx, list string) error {
	_, err := tx.Exec(ctx, `UPDATE child_lists l SET narrowed = `+narrowedBy+`
		WHERE l.list_id = $1::uuid AND (l.asked OR EXISTS (SELECT 1 FROM child_list_answers JOIN child_list_fields f USING (field_id) WHERE f.list_id = l.list_id))`, list)
	return err
}

// known are the children of whom p may learn whether they were asked: she reads every field that narrowed the list. One that the school does not have any more is read
// by the owner alone, who chose it. asks are those of the fields that ask for more than the right: an answer tells of a child that she passed them (told).
func (l source) known(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, fields []childdata.Field, children []people.ListedStudent, own map[string]bool) (out map[string]bool, asks []childdata.Field, err error) {
	out = map[string]bool{}
	for _, c := range children {
		out[c.ID] = true
	}
	for _, key := range l.narrowed {
		i := slices.IndexFunc(fields, func(f childdata.Field) bool { return f.Key == key && !f.Personal })
		if i < 0 {
			if l.owned {
				continue
			}
			return map[string]bool{}, nil, nil
		}
		if sensitive(fields[i]) {
			asks = append(asks, fields[i])
		}
		ids, err := readable(ctx, tx, now, p, fields[i], children, own)
		if err != nil {
			return nil, nil, err
		}
		for id := range out {
			out[id] = out[id] && slices.Contains(ids, id)
		}
	}
	return out, asks, nil
}

// askFor asks for the second factor before anything is told that a field of the health tier has chosen; nobody is asked who learns nothing.
func askFor(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, asks []childdata.Field, known map[string]bool) error {
	if confirms(asks, known) {
		return stepUp(ctx, tx, now, p)
	}
	return nil
}

func confirms(asks []childdata.Field, known map[string]bool) bool {
	return slices.ContainsFunc(asks, childdata.Field.Health) && slices.Contains(slices.Collect(maps.Values(known)), true)
}

func sources(ctx context.Context, tx pgx.Tx, p session.Principal, cond string, args ...any) ([]source, error) {
	rows, err := tx.Query(ctx, `SELECT l.list_id::text, l.owner_id IS NOT DISTINCT FROM $1::uuid, `+narrowedBy+` FROM child_lists l WHERE `+visible+` AND `+cond, append([]any{p.UserID, p.Roles&authz.Office != 0}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l source, err error) { return l, r.Scan(&l.id, &l.owned, &l.narrowed) })
}

// Sight is what somebody may know of the children of a list when she learns how its questions stand.
type Sight struct {
	children []people.ListedStudent // by last name
	own      map[string]bool
	home     map[string]bool // the units that are her own household
	initials bool
	known    map[string]bool
	asks     []childdata.Field
}

// sightOf reads for whom p may know that they are on a list or were asked. No value is opened.
func (s *Service) sightOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, l source) (x Sight, err error) {
	x.initials = initials(p)
	seen, err := lists.Reader{Now: now, Duty: s.duty}.Enrolled(ctx, tx, lists.Viewer{UserID: p.UserID, Roles: p.Roles}, authz.ActionChildLists)
	if err != nil {
		return x, err
	}
	if x.own, err = people.OwnChildren(ctx, tx, command.Today(now), p.UserID); err != nil {
		return x, err
	}
	fields, err := s.data.Fields(ctx, tx)
	if err != nil {
		return x, err
	}
	if x.home, err = homeOf(ctx, tx, p.UserID); err != nil {
		return x, err
	}
	x.known, x.asks, err = l.known(ctx, tx, now, p, fields, seen.List, x.own)
	for _, c := range seen.List {
		if x.known[c.ID] {
			x.children = append(x.children, c)
		}
	}
	return x, err
}

// Sight is the sight of p on a list that she has; NOT_FOUND "list" for another one.
func (s *Service) Sight(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list string) (Sight, error) {
	found, err := sources(ctx, tx, p, `l.list_id = NULLIF($3, '')::uuid`, command.Canonical(list))
	if err != nil {
		return Sight{}, err
	}
	if len(found) == 0 {
		return Sight{}, errMissing
	}
	return s.sightOf(ctx, tx, now, p, found[0])
}

// homeOf are the IDs of the units (Families) that somebody of the team belongs to herself.
func homeOf(ctx context.Context, tx pgx.Tx, user string) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `SELECT unnest(ARRAY[guardian_id, household_id])::text FROM guardians WHERE user_id = $1::uuid`, user)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[*string])
	out := map[string]bool{}
	for _, id := range ids {
		if id != nil {
			out[*id] = true
		}
	}
	return out, err
}

// Tells is Sight for whoever is told how the questions to these children stand. A field that narrowed the list asks for the second factor as when its value is read, and
// its log says of whom she learns it, once for an opening, so the transaction must commit.
func (s *Service) Tells(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list, opening string, students []string) (Sight, error) {
	x, err := s.Sight(ctx, tx, now, p, list)
	if err != nil {
		return x, err
	}
	if err := askFor(ctx, tx, now, p, x.asks, x.known); err != nil {
		return x, err
	}
	var all []told
	for _, f := range x.asks {
		of := map[string]bool{}
		for _, id := range students {
			if x.Sees(id) {
				of[id] = true
			}
		}
		all = append(all, told{f, of})
	}
	return x, s.record(ctx, tx, now, p, all, opening)
}

// Confirms says that Tells asks for the second factor: what is told without one, like a notice, names no number then.
func (x Sight) Confirms() bool { return confirms(x.asks, x.known) }

// Hers says that the unit is her own household: what it answers she reads as a guardian, and never on a list, whoever's row it stands in.
func (x Sight) Hers(u *Unit) bool { return x.home[u.ID] }

// Sees says that she may know of the child that it is on the list or was asked.
func (x Sight) Sees(student string) bool {
	return slices.ContainsFunc(x.children, func(c people.ListedStudent) bool { return c.ID == student })
}

// ReadsAnswers says that she may also know whether somebody has answered: never about her own child.
func (x Sight) ReadsAnswers(student string) bool { return !x.own[student] && x.Sees(student) }

// Names are those of the children whom she sees, as the list writes them.
func (x Sight) Names(students []string) (out []string) {
	for _, c := range x.children {
		if slices.Contains(students, c.ID) {
			out = append(out, c.FirstName+" "+lastName(c, x.initials))
		}
	}
	return out
}

func fieldOf(f *corev1.ChildListOwnField) childdata.Field {
	out := childdata.Field{Key: ownPrefix + f.Id, Block: "own", Name: f.Name, Kind: f.Kind, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
		// Somebody is asked for every one of them, so a missing answer is one that is still to come.
		Asked: func(context.Context, pgx.Tx, time.Time, []string) (map[string]bool, error) { return nil, nil }}
	out.Options = OptionsOf(f)
	return out
}

// OptionsOf are the options of an own field; an answer names one by its number, so they never change once there is one.
func OptionsOf(f *corev1.ChildListOwnField) (out []*corev1.ChildFieldOption) {
	for i, name := range f.Options {
		out = append(out, &corev1.ChildFieldOption{Id: strconv.Itoa(i + 1), Name: name})
	}
	return out
}

// owned are the own fields of a definition. One that is only being put together can name the field of any list: its answers are read only when the reader has that
// list, and only while the question is the same.
func owned(ctx context.Context, tx pgx.Tx, p session.Principal, d *corev1.ChildListDefinition) ([]ownField, error) {
	if len(d.Fields) == 0 {
		return nil, nil
	}
	ids := make([]string, len(d.Fields))
	for i, f := range d.Fields {
		ids[i] = f.Id
	}
	found, err := sources(ctx, tx, p, `EXISTS (SELECT 1 FROM child_list_fields f WHERE f.list_id = l.list_id AND f.field_id = ANY($3::uuid[]))`, ids)
	if err != nil {
		return nil, err
	}
	hers, byID := make([]string, len(found)), map[string]source{}
	for i, l := range found {
		hers[i], byID[l.id] = l.id, l
	}
	stored, of := map[string]*corev1.ChildListOwnField{}, map[string]source{}
	if err := readFields(ctx, tx, hers, func(list string, f *corev1.ChildListOwnField) { stored[f.Id], of[f.Id] = f, byID[list] }); err != nil {
		return nil, err
	}
	out := make([]ownField, len(d.Fields))
	for i, f := range d.Fields {
		out[i] = ownField{Field: fieldOf(f), id: f.Id, perFamily: f.PerFamily, stored: stored[f.Id] != nil && sameQuestion(stored[f.Id], f), list: of[f.Id]}
	}
	return out, nil
}

// Member is a guardian of a family who answers for it.
type Member struct {
	User, Name string
	// Student is the first of her children among those asked for: whom a notice to her is about.
	Student string
	// Told: she hears of the child (guardian_is_told). Access: she was invited.
	Told, Access bool
}

// Unit is whose answer it is: a child, or a family. A family is a household, and a guardian without one is a family of her own.
type Unit struct {
	ID       string
	Students []string
	Members  []Member
	column   string // of child_list_answers
}

// Child is a child who has an answer of her own.
func Child(student string) Unit {
	return Unit{ID: student, Students: []string{student}, column: "student_id"}
}

// Name are the names of the members.
func (u Unit) Name() string {
	names := make([]string, len(u.Members))
	for i, m := range u.Members {
		names[i] = m.Name
	}
	return strings.Join(names, ", ")
}

// Families are the families of the children, in the order of their children. Only a guardian with custody answers, never one whom a pickup restriction names
// for the child (REQ-CUST-SAFE-012).
func Families(ctx context.Context, tx pgx.Tx, today time.Time, students []string) ([]*Unit, error) {
	rows, err := tx.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, coalesce(g.household_id::text, ''), g.user_id::text, u.first_name || ' ' || u.last_name,
		       guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view), u.status <> 'NOT_INVITED'
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id JOIN students s ON s.student_id = sg.student_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		ORDER BY s.first_name, s.student_id, u.last_name, u.first_name, g.guardian_id`, students, today)
	if err != nil {
		return nil, err
	}
	var out []*Unit
	byID := map[string]*Unit{}
	var student, guardian, household string
	var m Member
	_, err = pgx.ForEachRow(rows, []any{&student, &guardian, &household, &m.User, &m.Name, &m.Told, &m.Access}, func() error {
		id, column := household, "household_id"
		if id == "" {
			id, column = guardian, "guardian_id"
		}
		u := byID[id]
		if u == nil {
			u = &Unit{ID: id, column: column}
			byID[id], out = u, append(out, u)
		}
		if !slices.Contains(u.Students, student) {
			u.Students = append(u.Students, student)
		}
		i := slices.IndexFunc(u.Members, func(x Member) bool { return x.User == m.User })
		if i < 0 {
			m.Student = student
			u.Members = append(u.Members, m)
		} else if m.Told && !u.Members[i].Told {
			u.Members[i].Told, u.Members[i].Student = true, student
		}
		return nil
	})
	return out, err
}

// Answers are the answers to the fields, by field and whose it is; one that was left empty is there without a value.
func (s *Service) Answers(ctx context.Context, tx pgx.Tx, fields []string) (map[string]map[string]childdata.Got, error) {
	rows, err := tx.Query(ctx, `SELECT field_id::text, unit_id::text, value_sealed FROM child_list_answers WHERE field_id = ANY($1::uuid[])`, fields)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]childdata.Got{}
	for _, f := range fields {
		out[f] = map[string]childdata.Got{}
	}
	var field, unit string
	var sealed []byte
	_, err = pgx.ForEachRow(rows, []any{&field, &unit, &sealed}, func() error {
		got := childdata.Got{}
		if sealed != nil {
			got.Value = s.open(sealed, unit, field)
			got.Unreadable = got.Value == nil
		}
		out[field][unit] = got
		return nil
	})
	return out, err
}

// open opens an answer; nil for one that does not open.
func (s *Service) open(sealed []byte, unit, field string) *corev1.ChildValue {
	if s.keys == nil {
		return nil
	}
	v := &corev1.ChildValue{}
	if plain, err := s.keys.Open(sealed, crypto.AAD(unit, field)); err != nil || proto.Unmarshal(plain, v) != nil {
		return nil
	}
	return v
}

// opens refuses to change an answer that does not open now, because nobody would know what was lost: FAILED_PRECONDITION "unreadable". It holds the answer.
func (s *Service) opens(ctx context.Context, tx pgx.Tx, field string, u Unit) error {
	rows, err := tx.Query(ctx, `SELECT value_sealed FROM child_list_answers WHERE field_id = $1::uuid AND unit_id = $2::uuid AND value_sealed IS NOT NULL FOR UPDATE`, field, u.ID)
	if err != nil {
		return err
	}
	kept, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err == nil && len(kept) > 0 && s.open(kept[0], u.ID, field) == nil {
		return command.Refused("unreadable")
	}
	return err
}

// Store keeps the answer of a unit to a field of a list, the last one; nil for one that is left empty. INVALID_ARGUMENT when it does not fit the field,
// FAILED_PRECONDITION "unreadable" when the one before does not open.
func (s *Service) Store(ctx context.Context, tx pgx.Tx, now time.Time, actor string, f *corev1.ChildListOwnField, u Unit, v *corev1.ChildValue) error {
	if err := s.opens(ctx, tx, f.Id, u); err != nil {
		return err
	}
	v, err := fieldOf(f).Clean(ctx, tx, now, "", v)
	if err != nil {
		return err
	}
	var kept []byte
	if v != nil {
		plain, err := proto.Marshal(v)
		if err != nil {
			return err
		}
		if s.keys == nil {
			return people.ErrNoFieldKeys
		}
		if kept, err = s.keys.Seal(plain, crypto.AAD(u.ID, f.Id)); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO child_list_answers (field_id, `+u.column+`, value_sealed, answered_by, answered_at) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5)
		ON CONFLICT (field_id, unit_id) DO UPDATE SET value_sealed = EXCLUDED.value_sealed, answered_by = EXCLUDED.answered_by, answered_at = EXCLUDED.answered_at`,
		f.Id, u.ID, kept, actor, now)
	return err
}

// fillOwn reads an own field for the children: a child has one answer, or one of each of her families. Nobody reads that of a child of her own here, nor of one of
// whom she may not know whether it was asked, nor that of her own household (home) in the row of another child.
func (s *Service) fillOwn(ctx context.Context, tx pgx.Tx, now time.Time, t *table, x *column, children []people.ListedStudent, own, known, home map[string]bool) error {
	var ids []string
	for _, c := range children {
		if !own[c.ID] && known[c.ID] {
			ids = append(ids, c.ID)
		}
	}
	x.partly, x.cells = len(ids) < len(children), map[string]cell{}
	if len(ids) == 0 {
		if len(children) > 0 {
			x.state, x.partly = corev1.ChildListColumnState_CHILD_LIST_COLUMN_STATE_NO_RIGHT, false
		}
		return nil
	}
	of := map[string][]Unit{}
	if x.own.perFamily {
		families, err := Families(ctx, tx, command.Today(now), ids)
		if err != nil {
			return err
		}
		for _, u := range families {
			for _, id := range u.Students {
				of[id] = append(of[id], *u)
			}
		}
	} else {
		for _, id := range ids {
			of[id] = []Unit{Child(id)}
		}
	}
	var got map[string]childdata.Got
	if x.own.stored {
		all, err := s.Answers(ctx, tx, []string{x.own.id})
		if err != nil {
			return err
		}
		got = all[x.own.id]
	}
	for _, id := range ids {
		c, read := cell{state: stateEmpty}, 0
		for i, u := range of[id] {
			one := unit{id: u.ID, cell: cell{state: stateOpen}}
			if len(of[id]) > 1 {
				one.name = u.Name()
				if t.initials { // no last names, but two that differ
					one.name = i18n.T(t.words.Locale, i18n.ChildListFamily, map[string]string{"n": strconv.Itoa(i + 1)})
				}
			}
			if home[u.ID] {
				one.state = stateNoRight
			} else if g, ok := got[u.ID]; ok {
				switch one.state = stateEmpty; {
				case g.Unreadable:
					one.state = stateUnreadable
				case g.Value != nil:
					one.cell = cell{state: stateValue, value: g.Value, answers: answers(x.field.Kind, g.Value)}
				}
			}
			if one.state != stateValue {
				one.answers = []string{answerOf[one.state]}
			}
			c.units = append(c.units, one)
			if one.state == stateNoRight {
				continue
			}
			read++
			for _, a := range one.answers {
				if !slices.Contains(c.answers, a) {
					c.answers = append(c.answers, a)
				}
			}
			// The first answer orders the child; without one the cell says that an answer is missing. The units say it of each family.
			if read == 1 || one.state == stateValue && c.state != stateValue || one.state == stateOpen && c.state == stateEmpty {
				c.state, c.value = one.state, one.value
			}
		}
		if read == 0 && len(c.units) > 0 {
			x.partly = true
			continue // her own household alone
		}
		if len(c.answers) == 0 {
			c.answers = []string{answerEmpty} // nobody can be asked
		}
		x.cells[id] = c
	}
	return nil
}

// FillChildList enters an answer. See the contract in child_lists.proto.
func (s *Service) FillChildList(ctx context.Context, req *corev1.FillChildListRequest) (*corev1.FillChildListResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.FillChildListResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "FillChildList", out, func(tx pgx.Tx, now time.Time) error {
		// Whoever changes the fields comes before or after.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM child_lists WHERE list_id = NULLIF($1, '')::uuid FOR SHARE`, command.Canonical(req.GetListId())); err != nil {
			return err
		}
		l, err := one(ctx, tx, p, req.GetListId())
		if err != nil {
			return err
		}
		i := slices.IndexFunc(l.Definition.Fields, func(f *corev1.ChildListOwnField) bool { return f.Id == command.Canonical(req.GetFieldId()) })
		if i < 0 {
			return command.Missing("field")
		}
		f, student := l.Definition.Fields[i], command.Canonical(req.GetStudentId())
		sight, err := s.Sight(ctx, tx, now, p, l.Id)
		if err != nil {
			return err
		}
		if !sight.ReadsAnswers(student) {
			return command.Denied("student")
		}
		u := Child(student)
		if f.PerFamily {
			families, err := Families(ctx, tx, command.Today(now), []string{student})
			if err != nil {
				return err
			}
			i := slices.IndexFunc(families, func(x *Unit) bool { return x.ID == command.Canonical(req.GetUnitId()) })
			if i < 0 {
				return command.Invalid("unit")
			}
			if u = *families[i]; sight.Hers(&u) {
				return command.Denied("student")
			}
		} else if command.Canonical(req.GetUnitId()) != student {
			return command.Invalid("unit")
		}
		if req.GetValue().GetValue() != nil {
			err = s.Store(ctx, tx, now, p.UserID, f, u, req.GetValue())
		} else if err = s.opens(ctx, tx, f.Id, u); err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM child_list_answers WHERE field_id = $1::uuid AND unit_id = $2::uuid`, f.Id, u.ID)
		}
		if err != nil {
			return err
		}
		if l.Asked && s.asking.Filled != nil {
			if err := s.asking.Filled(ctx, tx, now, p, l.Id, u); err != nil {
				return err
			}
		}
		return Changed(ctx, tx, now, l.Id)
	})
}

// Changed tells the open pages of whoever has the list that it changed.
func Changed(ctx context.Context, tx pgx.Tx, now time.Time, list string) error {
	rows, err := tx.Query(ctx, `
		SELECT owner_id::text, asked FROM child_lists WHERE list_id = $1::uuid AND owner_id IS NOT NULL
		UNION ALL SELECT s.user_id::text, false FROM child_list_shares s WHERE s.list_id = $1::uuid`, list)
	if err != nil {
		return err
	}
	var scopes []string
	var user string
	var office bool
	if _, err := pgx.ForEachRow(rows, []any{&user, &office}, func() error {
		if scopes = append(scopes, events.UserScope(user)); office {
			scopes = append(scopes, events.ScopeOffice)
		}
		return nil
	}); err != nil || len(scopes) == 0 {
		return err
	}
	return changed(ctx, tx, now, scopes)
}

// listers are the roles that have lists of children.
const listers = authz.Office | authz.RoleTeacher | authz.RoleCareStaff

// staff are those of the team who have lists of children, but for one.
func staff(ctx context.Context, tx pgx.Tx, now time.Time, besides string) ([]*corev1.ChildListPerson, error) {
	rows, err := tx.Query(ctx, `
		SELECT user_id::text, first_name || ' ' || last_name FROM users
		WHERE roles_at(user_id, roles, $1) & $2 <> 0 AND status <> 'LOCKED' AND user_id <> $3::uuid ORDER BY last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", user_id`, now, int32(listers), besides)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.ChildListPerson, error) {
		x := &corev1.ChildListPerson{}
		return x, r.Scan(&x.UserId, &x.Name)
	})
}

// ShareChildList says who else has the list. See the contract in child_lists.proto.
func (s *Service) ShareChildList(ctx context.Context, req *corev1.ShareChildListRequest) (*corev1.ShareChildListResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ShareChildListResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "ShareChildList", out, func(tx pgx.Tx, now time.Time) error {
		if err := lock(ctx, tx, req.GetListId()); err != nil {
			return err
		}
		l, err := one(ctx, tx, p, req.GetListId())
		if err != nil {
			return err
		}
		if !l.Template && !l.MayChange {
			return errOwner
		}
		able, err := staff(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		with := []string{}
		for _, id := range req.GetUserIds() {
			id = command.Canonical(id)
			if !slices.ContainsFunc(able, func(x *corev1.ChildListPerson) bool { return x.UserId == id }) {
				if slices.Contains(l.SharedWith, id) {
					continue // she has left the team since, and falls out
				}
				return command.Invalid("people")
			}
			if !slices.Contains(with, id) {
				with = append(with, id)
			}
		}
		if l.Template || len(with) > maxShared {
			return command.Invalid("people")
		}
		// Those before and those after: whoever does not have it any more sees it go.
		if err := Changed(ctx, tx, now, l.Id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM child_list_shares WHERE list_id = $1::uuid AND user_id <> ALL($2::uuid[])`, l.Id, with); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO child_list_shares (list_id, user_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, l.Id, with); err != nil {
			return err
		}
		return Changed(ctx, tx, now, l.Id)
	})
}

// Asked is a list as the feature that asks the parents needs it.
type Asked struct {
	ID, Title, Note, Owner string
	Fields                 []*corev1.ChildListOwnField
}

// AskedOf reads the questions of a list, whoever asks; false when it is gone.
func AskedOf(ctx context.Context, tx pgx.Tx, list string) (a Asked, ok bool, err error) {
	rows, err := tx.Query(ctx, `SELECT list_id::text, title, note, coalesce(owner_id::text, '') FROM child_lists WHERE list_id = NULLIF($1, '')::uuid`, list)
	if err != nil {
		return a, false, err
	}
	found, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (a Asked, err error) {
		err = r.Scan(&a.ID, &a.Title, &a.Note, &a.Owner)
		return a, err
	})
	if err != nil || len(found) == 0 {
		return a, false, err
	}
	a = found[0]
	return a, true, readFields(ctx, tx, []string{a.ID}, func(_ string, f *corev1.ChildListOwnField) { a.Fields = append(a.Fields, f) })
}

// Reach is whom the questions of a list reach, as somebody who has it may know.
type Reach struct {
	List Asked
	// Students are on the list now; Sight says of whom she may know that they were asked.
	Students []string
	Sight    Sight
	// May: she may ask the parents. The list is hers, or the office's because they were asked before.
	May bool
}

// Reached are the questions of a list that p has, and the children on it with its filter, a site and a level ("" for all). FAILED_PRECONDITION as ReadChildList when a
// field of the health tier narrows it. What it opens stands in the log, once for an opening, so the transaction must commit.
func (s *Service) Reached(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list, site, level, opening string) (r Reach, err error) {
	if opening = command.Canonical(opening); opening == "" {
		return r, command.Invalid("opening_id")
	}
	l, err := one(ctx, tx, p, list)
	if err != nil {
		return r, err
	}
	if r.List, _, err = AskedOf(ctx, tx, l.Id); err != nil {
		return r, err
	}
	if r.Sight, err = s.Sight(ctx, tx, now, p, l.Id); err != nil {
		return r, err
	}
	r.May = !l.Template && (l.MayChange || l.Asked && p.Roles&authz.Office != 0)
	// Who is on it, and nothing else about them: only what narrows the list is read.
	only := &corev1.ChildListDefinition{Fields: l.Definition.Fields}
	for _, c := range l.Definition.Columns {
		if len(c.Filter) > 0 {
			only.Columns = append(only.Columns, c)
		}
	}
	t, err := s.workOut(ctx, tx, now, p, only, look{site: command.Canonical(site), level: command.Canonical(level), opening: opening})
	if err != nil {
		return r, err
	}
	for _, c := range t.total {
		if r.Sight.Sees(c.ID) {
			r.Students = append(r.Students, c.ID)
		}
	}
	return r, nil
}

// Ask fixes the questions of a list, because the parents get them, until the commit and after it.
func Ask(ctx context.Context, tx pgx.Tx, list string) error {
	_, err := tx.Exec(ctx, `UPDATE child_lists SET asked = true WHERE list_id = NULLIF($1, '')::uuid AND owner_id IS NOT NULL`, command.Canonical(list))
	return err
}

// Maintain forgets the openings of yesterday, and the answers about whoever left a year ago; those of a family go with its last child.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM child_list_openings WHERE opened_at < $1`, now.AddDate(0, 0, -1)); err != nil {
			return err
		}
		today := command.Today(now)
		_, left, err := attending.At(ctx, tx, today)
		if err != nil {
			return err
		}
		gone := []string{}
		for id, l := range left {
			if !l.Since.AddDate(1, 0, 0).After(today) {
				gone = append(gone, id)
			}
		}
		if len(gone) == 0 {
			return nil
		}
		_, err = tx.Exec(ctx, `
			DELETE FROM child_list_answers a WHERE a.student_id = ANY($1::uuid[]) OR a.student_id IS NULL AND NOT EXISTS (
				SELECT 1 FROM guardians g JOIN student_guardians sg USING (guardian_id)
				WHERE (g.guardian_id = a.guardian_id OR g.household_id = a.household_id) AND sg.student_id <> ALL($1::uuid[]))`, gone)
		return err
	})
}
