// Package childdata is the directory of the data of a child (REQ-CUST-GOV-074; ADR-24): for each field its name, what it holds, how it is protected, who
// reads it, how it is read, and how a change is taken over. Nothing is stored here. Core registers its own fields (core.go), an enabled feature those it
// keeps; the fields of a feature that is off are missing. The form of the families reads and writes through it (package familyform), and whatever lists the
// children by their data takes its columns from it.
package childdata

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// ErrUnreadable is a sealed value that does not open now: it is neither empty nor may anything take its place.
var ErrUnreadable = errors.New("childdata: the value does not open")

// MaxText is the longest text of a field that names no limit of its own.
const MaxText = 1000

// Taking is a change that the office takes over.
type Taking struct {
	Now time.Time
	// Actor decides, in the office; Asker is the guardian who asked, at AskedAt.
	Actor   session.Principal
	Asker   string
	AskedAt time.Time
	Student string
	// Before is what the guardian found, Now is not it when somebody changed it since; After what she wants.
	Before, After *corev1.ChildValue
	// Terms are those of the field when she agreed.
	Terms string
	// From is the day a dated field holds from; Reason why a rule of the school is left aside, "" for none.
	From   time.Time
	Reason string
}

// Field is a field of a child.
type Field struct {
	// Key names it for good: "<feature>.<field>".
	Key string
	// Block is the block of the form it belongs to: the builtin code, or the ID of a block of the school.
	Block string
	// Title is the title of a block of the school, "" for one of the program.
	Title string
	// Name is the name of a field of the school, "" for one of the program.
	Name       string
	Kind       corev1.ChildFieldKind
	Options    []*corev1.ChildFieldOption
	Protection corev1.ChildFieldProtection
	// Choices reads the options where a setting of the school has them; nil: Options are all.
	Choices func(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error)
	// Terms says whom the value is for where a setting of the school decides it, with the version of the text that a guardian agrees to; "" when she agrees to
	// nothing but the value. An answer for other terms holds no more (Taking.Terms).
	Terms string
	// Dated: a change holds from a day on. Personal: it is about the guardian who reads it, not about the child.
	Dated, Personal bool
	// Shared: it often says the same for brothers and sisters, so a guardian may answer it for all of them at once.
	Shared bool
	// Listed: only a list of children has it; the form and the page of a child leave it out, because they show it elsewhere.
	Listed bool
	// Open: the class list shows it, so a member of the staff reads it also of a child of her own.
	Open bool
	// Photo: the name is only the audience of a photo ("Klasse"); Words says the rest.
	Photo bool
	// ReadBy says whether somebody of the staff reads it of the child; it is never asked about a child of her own. A guardian with custody reads every field.
	ReadBy func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error)
	// Read returns what holds, nil for nothing; ErrUnreadable. reader is the guardian whom a personal field is about.
	Read func(ctx context.Context, tx pgx.Tx, now time.Time, reader, student string) (*corev1.ChildValue, error)
	// ReadByEach and ReadEach are ReadBy and Read for the children of a list at once, by child; nil: the list asks for one after the other (ReadableOf, ValuesOf).
	ReadByEach func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error)
	ReadEach   func(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]Got, error)
	// OnPaper says of which children a list on paper may name it to p, who reads it; nil: of every one.
	OnPaper func(ctx context.Context, tx pgx.Tx, p session.Principal, students []string) (map[string]bool, error)
	// Asked says which children somebody has to answer it for: where one of them has no value, the answer is missing. Nil: nobody is asked, and a missing value
	// says no more than that the school does not have it.
	Asked func(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]bool, error)
	// Seen keeps in the access log that p saw the values of the children for the purpose; false for one that did not open. Nil without a log. Call it last.
	Seen func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, purpose string, opened map[string]bool) error
	// Check returns the value as it is stored, or INVALID_ARGUMENT; it is never asked about nothing. Nil: Clean says enough.
	Check func(ctx context.Context, tx pgx.Tx, now time.Time, student string, v *corev1.ChildValue) (*corev1.ChildValue, error)
	// Take puts the value where it stands, with the rights, the log and the notices of that place.
	Take func(ctx context.Context, tx pgx.Tx, t Taking) error
}

// Proto is the field as the pages get it.
func (f Field) Proto() *corev1.ChildField {
	return &corev1.ChildField{Key: f.Key, Name: f.Name, Kind: f.Kind, Options: f.Options, Protection: f.Protection, Dated: f.Dated}
}

// Health reports whether the field belongs to the health tier.
func (f Field) Health() bool {
	return f.Protection == corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH
}

// Got is the value of a child, or that it does not open.
type Got struct {
	Value      *corev1.ChildValue
	Unreadable bool
}

// ReadableOf says of which of the children somebody of the staff reads the field. The caller leaves out the children of her own.
func (f Field) ReadableOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
	if f.Personal {
		return nil, nil
	}
	if f.ReadByEach != nil {
		return f.ReadByEach(ctx, tx, now, p, students)
	}
	out := map[string]bool{}
	for _, id := range students {
		may, err := f.ReadBy(ctx, tx, now, p, id)
		if err != nil {
			return nil, err
		}
		out[id] = may
	}
	return out, nil
}

// ValuesOf reads the field of the children; one without a value is missing.
func (f Field) ValuesOf(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]Got, error) {
	if f.ReadEach != nil {
		return f.ReadEach(ctx, tx, now, students)
	}
	out := map[string]Got{}
	for _, id := range students {
		v, err := f.Read(ctx, tx, now, "", id)
		if errors.Is(err, ErrUnreadable) {
			out[id] = Got{Unreadable: true}
			continue
		}
		if err != nil {
			return nil, err
		}
		if v != nil {
			out[id] = Got{Value: v}
		}
	}
	return out, nil
}

// Source has fields that are read anew every time: the school's own.
type Source func(ctx context.Context, tx pgx.Tx) ([]Field, error)

// Directory are the fields of core and of the enabled features, registered once at start and read-only afterwards.
type Directory struct {
	fields  []Field
	sources []Source
	files   []Files
}

// Kept are the documents about a child that a feature keeps itself, with what they are about ("DIAGNOSES").
type Kept struct {
	About          string
	Count, Waiting int
	Newest         time.Time
}

// Files says which documents a feature keeps about a child, as far as the reader may see there that they exist.
type Files func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (Kept, error)

// AddFiles registers the documents that a feature keeps itself; the page with the documents of a child names them (package papers).
func (d *Directory) AddFiles(f Files) { d.files = append(d.files, f) }

// FilesOf are the documents about a child that lie elsewhere.
func (d *Directory) FilesOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) ([]Kept, error) {
	var out []Kept
	for _, f := range d.files {
		k, err := f(ctx, tx, now, p, student)
		if err != nil {
			return nil, err
		}
		if k.Count > 0 {
			out = append(out, k)
		}
	}
	return out, nil
}

// Add registers fields.
func (d *Directory) Add(fields ...Field) { d.fields = append(d.fields, fields...) }

// AddSource registers a source of fields.
func (d *Directory) AddSource(s Source) { d.sources = append(d.sources, s) }

// Fields returns every field.
func (d *Directory) Fields(ctx context.Context, tx pgx.Tx) ([]Field, error) {
	out := slices.Clone(d.fields)
	for i, f := range out {
		if f.Choices == nil {
			continue
		}
		var err error
		if out[i].Options, err = f.Choices(ctx, tx); err != nil {
			return nil, err
		}
	}
	for _, s := range d.sources {
		more, err := s(ctx, tx)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// Equal reports whether two values say the same; nothing and an empty value are the same.
func Equal(a, b *corev1.ChildValue) bool {
	if Empty(a) || Empty(b) {
		return Empty(a) && Empty(b)
	}
	return proto.Equal(a, b)
}

// Empty reports whether a value says nothing.
func Empty(v *corev1.ChildValue) bool {
	switch x := v.GetValue().(type) {
	case nil:
		return true
	case *corev1.ChildValue_Text:
		return x.Text == ""
	case *corev1.ChildValue_Codes:
		return len(x.Codes.GetCodes()) == 0
	case *corev1.ChildValue_Contacts:
		return len(x.Contacts.GetContacts()) == 0
	case *corev1.ChildValue_Phones:
		return len(x.Phones.GetPhones()) == 0
	case *corev1.ChildValue_Lunch:
		return len(x.Lunch.GetWeekdays()) == 0
	case *corev1.ChildValue_OwnContact:
		return x.OwnContact.GetAddress() == nil && len(x.OwnContact.GetPhones()) == 0
	}
	return false
}

// Text is a value of a text, nil for "".
func Text(text string) *corev1.ChildValue {
	if text == "" {
		return nil
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Text{Text: text}}
}

// CleanText trims a text of several lines and refuses one that is longer than most.
func CleanText(v *corev1.ChildValue, most int) (string, error) {
	text := strings.TrimSpace(strings.ReplaceAll(v.GetText(), "\r\n", "\n"))
	if utf8.RuneCountInString(text) > most {
		return "", command.Invalid("text")
	}
	return text, nil
}

// kinds says which value a kind has.
func fits(k corev1.ChildFieldKind, v *corev1.ChildValue) bool {
	ok := false
	switch v.GetValue().(type) {
	case *corev1.ChildValue_Text:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT || k == corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER || k == corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE
	case *corev1.ChildValue_YesNo:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO
	case *corev1.ChildValue_Day:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY
	case *corev1.ChildValue_Codes:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES
	case *corev1.ChildValue_Contacts:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_CONTACTS
	case *corev1.ChildValue_OwnContact:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_OWN_CONTACT
	case *corev1.ChildValue_Phones:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_PHONES
	case *corev1.ChildValue_Week:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK
	case *corev1.ChildValue_Lunch:
		ok = k == corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH
	}
	return ok
}

// Clean checks a value against the field and returns it as it is stored, nil for nothing.
func (f Field) Clean(ctx context.Context, tx pgx.Tx, now time.Time, student string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
	if v.GetValue() == nil {
		return nil, nil
	}
	if !fits(f.Kind, v) {
		return nil, command.Invalid("value")
	}
	var err error
	switch f.Kind {
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER:
		v, err = number(v.GetText())
	case corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE:
		if v.GetText() != "" && !slices.ContainsFunc(f.Options, func(o *corev1.ChildFieldOption) bool { return o.Id == v.GetText() }) {
			err = command.Invalid("option")
		}
	}
	if err != nil || Empty(v) && f.Kind != corev1.ChildFieldKind_CHILD_FIELD_KIND_WEEK {
		return nil, err
	}
	if f.Check == nil {
		if f.Kind != corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT {
			return v, nil
		}
		text, err := CleanText(v, MaxText)
		return Text(text), err
	}
	return f.Check(ctx, tx, now, student, v)
}

// number reads a number as people write it: 12, 1.5, 1,5 or 1'200.
func number(text string) (*corev1.ChildValue, error) {
	text = strings.NewReplacer("'", "", "’", "", " ", "", ",", ".").Replace(text)
	if text == "" {
		return nil, nil
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || n > 1e12 || n < -1e12 {
		return nil, command.Invalid("number")
	}
	return Text(strconv.FormatFloat(n, 'f', -1, 64)), nil
}

// ByOffice lets the office alone read a field.
func ByOffice(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, _ string) (bool, error) {
	return p.Roles&authz.Office != 0, nil
}

// Teachers lets the office, the coach and her deputy, the class teacher and the teachers of the child read a field. Between two school years those of her
// last day count (attending.At).
func Teachers(hooks *people.Hooks) func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
	each := TeachersEach(hooks)
	return func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		may, err := each(ctx, tx, now, p, []string{student})
		return may[student], err
	}
}

// TeachersEach is Teachers for several children at once.
func TeachersEach(hooks *people.Hooks) func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
	return func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
		out := map[string]bool{}
		if p.Roles&authz.Office != 0 {
			for _, id := range students {
				out[id] = true
			}
			return out, nil
		}
		if !p.Roles.Has(authz.RoleTeacher) || len(students) == 0 {
			return out, nil
		}
		today := command.Today(now)
		here, _, err := attending.At(ctx, tx, today, students...)
		if err != nil {
			return nil, err
		}
		on := map[time.Time][]string{}
		for _, id := range students {
			if day, ok := here[id]; ok {
				on[day] = append(on[day], id)
			}
		}
		for day, ids := range on {
			rel, err := people.CoachRelationsAt(ctx, tx, day, today, p.UserID, ids...)
			if err != nil {
				return nil, err
			}
			one := ""
			if len(ids) == 1 {
				one = ids[0]
			}
			taught, err := hooks.Teaching(ctx, tx, day, p.UserID, one)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				out[id] = rel.Coachees[id] || rel.ClassMembers[id] || slices.ContainsFunc(taught, func(t people.Teaches) bool { return t.Student == id })
			}
		}
		return out, nil
	}
}

// AsOf is the day whose half-days and lunch are those of a child: today, and once her last school year is over the last day of it, until an enrolment for a later
// one is entered. Between two years what she had is not gone, and a year in preparation says nothing about her (REQ-CUST-GOV-062).
func AsOf(ctx context.Context, tx pgx.Tx, today time.Time, student string) (time.Time, error) {
	var goes bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments WHERE student_id = $1::uuid AND (upper_inf(active_period) OR upper(active_period) > $2::date))`,
		student, command.ISO(today)).Scan(&goes); err != nil || goes {
		return today, err
	}
	here, _, err := attending.At(ctx, tx, today, student)
	if day, ok := here[student]; ok {
		return day, err
	}
	return today, err
}

// Order sorts the fields as the blocks of the program and then those of the school stand, for a page that shows no form.
func Order(fields []Field) {
	place := map[string]int{"PERSONAL": 1, "OWN_CONTACT": 2, "CONTACTS": 3, "PHONES": 4, "HALF_DAYS": 5, "LUNCH": 6, "TRAVELCARD": 7, "IMPORTANT": 8, "DIAGNOSES": 9, "SKILLS": 10,
		BlockSchool: 11, "PERMISSIONS": 12, "MODULES": 13}
	at := func(f Field) int {
		if n := place[f.Block]; n > 0 {
			return n
		}
		return len(place) + 1
	}
	slices.SortStableFunc(fields, func(a, b Field) int { return cmp.Compare(at(a), at(b)) })
}
