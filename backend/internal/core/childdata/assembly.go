package childdata

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// AddFiles registers the documents that a feature keeps itself; the page with the documents of a child names them (package papers).
func (d *Directory) AddFiles(f Files) { d.files = append(d.files, f) }

// Add registers fields.
func (d *Directory) Add(fields ...Field) { d.fields = append(d.fields, fields...) }

// AddSource registers a source of fields.
func (d *Directory) AddSource(s Source) { d.sources = append(d.sources, s) }

// Teachers lets the office, the coach and her deputy, the class teacher and the teachers of the child read a field. Between two school years those of her
// last day count (attending.At).
func Teachers(hooks *people.Hooks) func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
	each := TeachersEach(hooks)
	return func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		may, err := each(ctx, tx, now, p, []string{student})
		return may[student], err
	}
}

// readers are what TeachersEach has said to one question for several fields (OneQuestion).
type readers map[string]map[string]bool

type readersKey struct{}

// OneQuestion returns a context for asking who reads several fields one after the other: TeachersEach then works out whom a person teaches and coaches for the
// first of them, and says the same for the others. It lives as long as that one question of one call, in one transaction that changes nothing in between; whoever
// reads or writes values asks without it.
func OneQuestion(ctx context.Context) context.Context {
	return context.WithValue(ctx, readersKey{}, readers{})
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
		said, _ := ctx.Value(readersKey{}).(readers)
		question := p.UserID + " " + command.ISO(today) + " " + strings.Join(students, " ")
		if out, ok := said[question]; ok {
			return maps.Clone(out), nil
		}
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
		if said != nil {
			said[question] = maps.Clone(out)
		}
		return out, nil
	}
}

// Core returns the fields that core keeps: the personal data, the people the school calls, and the address and numbers of a guardian. changed tells the
// other parts that something about these people changed (the open pages, the phone lists).
func Core(keys *crypto.Keys, hooks *people.Hooks, changed func(ctx context.Context, tx pgx.Tx, now time.Time, student string, guardians ...string) error) []Field {
	const (
		plain  = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN
		office = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_OFFICE
		codes  = corev1.ChildFieldKind_CHILD_FIELD_KIND_CODES
	)
	fields := []Field{
		{Key: "core.birth_date", Block: BlockPersonal, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_DAY, Protection: plain, ReadBy: Teachers(hooks), ReadByEach: TeachersEach(hooks),
			Read: readBirth, ReadEach: readBirths, Check: checkBirth, Take: func(ctx context.Context, tx pgx.Tx, t Taking) error {
				day, _ := command.Day(t.After.GetDay())
				return people.SetBirthDate(ctx, tx, t.Now, people.Actor{UserID: t.Actor.UserID, Roles: t.Actor.Roles}, t.Student, day, reasonOf(t))
			}},
		{Key: "core.ahv_number", Block: BlockPersonal, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, Protection: office, ReadBy: ByOffice,
			Read: func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
				s, err := statistics(ctx, tx, keys, student)
				return Text(people.FormatAHV(s.AHV)), err
			},
			Check: func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
				digits, ok := people.NormalizeAHV(v.GetText())
				if !ok {
					return nil, command.Invalid(people.FieldAHV)
				}
				return Text(people.FormatAHV(digits)), nil
			},
			Take: func(ctx context.Context, tx pgx.Tx, t Taking) error {
				return setStatistics(ctx, tx, keys, t, func(s *people.Statistics) { s.AHV = t.After.GetText() })
			}},
		codesField("core.nationalities", codes, office, ByOffice, keys, true),
		codesField("core.languages", codes, plain, Teachers(hooks), keys, false).each(TeachersEach(hooks)),
		{Key: "core.own_contact", Block: BlockOwnContact, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_OWN_CONTACT, Protection: office, Personal: true, Shared: true, ReadBy: nobody,
			Read: readOwn, Check: checkOwn, Take: takeOwn},
		{Key: "core.contacts", Block: BlockContacts, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CONTACTS, Protection: plain, Shared: true, Choices: contactRoles, ReadBy: Teachers(hooks), ReadByEach: TeachersEach(hooks),
			Read: readContacts, ReadEach: contactsOfEach, Check: checkContacts, Take: takeContacts},
	}
	for i := range fields {
		take := fields[i].Take
		fields[i].Take = func(ctx context.Context, tx pgx.Tx, t Taking) error {
			if err := take(ctx, tx, t); err != nil {
				return refusal(err)
			}
			if fields[i].Personal {
				return changed(ctx, tx, t.Now, t.Student, t.Asker)
			}
			return changed(ctx, tx, t.Now, t.Student)
		}
	}
	return fields
}

// each adds the readers of many children at once.
func (f Field) each(readBy func(context.Context, pgx.Tx, time.Time, principal, []string) (map[string]bool, error)) Field {
	f.ReadByEach = readBy
	return f
}

// codesField is a field of several codes, whose first one the statistics have.
func codesField(key string, kind corev1.ChildFieldKind, protection corev1.ChildFieldProtection, readBy func(context.Context, pgx.Tx, time.Time, principal, string) (bool, error),
	keys *crypto.Keys, countries bool) Field {
	column, one := "more_languages", "first_language"
	if countries {
		column, one = "more_nationalities", "nationality"
	}
	return Field{Key: key, Block: BlockPersonal, Kind: kind, Shared: true, Protection: protection, ReadBy: readBy,
		Read: func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
			var first string
			var more, list []string
			if err := tx.QueryRow(ctx, `SELECT coalesce(`+one+`, ''), `+column+` FROM students WHERE student_id = $1::uuid`, student).Scan(&first, &more); err != nil {
				return nil, err
			}
			for _, c := range append([]string{first}, more...) {
				if c != "" && !slices.Contains(list, c) { // the office may have made one of the others the first
					list = append(list, c)
				}
			}
			if len(list) == 0 {
				return nil, nil
			}
			return &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: list}}}, nil
		},
		Check: func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
			var list []string
			for _, c := range v.GetCodes().GetCodes() {
				if countries {
					c = strings.ToUpper(strings.TrimSpace(c))
				} else {
					c = strings.ToLower(strings.TrimSpace(c))
				}
				if s := (people.Statistics{Nationality: c}); countries {
					if _, err := people.CheckStatistics(s); err != nil || c == "" {
						return nil, command.Invalid("codes")
					}
				} else if _, err := people.CheckStatistics(people.Statistics{FirstLanguage: c}); err != nil || c == "" {
					return nil, command.Invalid("codes")
				}
				if !slices.Contains(list, c) {
					list = append(list, c)
				}
			}
			if len(list) > maxCodes {
				return nil, command.Invalid("codes")
			}
			return &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: list}}}, nil
		},
		Take: func(ctx context.Context, tx pgx.Tx, t Taking) error {
			list := append([]string{}, t.After.GetCodes().GetCodes()...)
			first := ""
			if len(list) > 0 {
				first, list = list[0], list[1:]
			}
			if err := setStatistics(ctx, tx, keys, t, func(s *people.Statistics) {
				if countries {
					s.Nationality = first
				} else {
					s.FirstLanguage = first
				}
			}); err != nil {
				return err
			}
			var was []string
			err := tx.QueryRow(ctx, `UPDATE students n SET `+column+` = $2 FROM students o WHERE n.student_id = $1::uuid AND o.student_id = n.student_id RETURNING o.`+column,
				t.Student, list).Scan(&was)
			if err != nil || slices.Equal(was, list) {
				return err
			}
			return audit.Append(ctx, tx, t.Now, audit.Entry{ActorUserID: t.Actor.UserID, ActorRoles: t.Actor.Roles, Action: audit.StatisticsChanged,
				SubjectKind: audit.KindStudent, SubjectID: t.Student, Field: column, Before: strings.Join(was, " "), After: strings.Join(list, " ")})
		}}
}

// School returns what stands on the class list and the coach list, and the grade: fields for a list of children, with the class, level, coach and grade of the
// day that counts (attending.At).
func School(hooks *people.Hooks) []Field {
	fact := func(key string, choices func(ctx context.Context, tx pgx.Tx) ([]*corev1.ChildFieldOption, error), of func(s people.ListedStudent) string) Field {
		return Field{Key: key, Block: BlockSchool, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
			Listed: true, Open: true, Choices: choices, ReadBy: team,
			ReadEach: func(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]Got, error) {
				list, err := listed(ctx, tx, now, students)
				out := map[string]Got{}
				for _, s := range list {
					if v := Text(of(s)); v != nil {
						out[s.ID] = Got{Value: v}
					}
				}
				return out, err
			}}
	}
	return []Field{
		// The name and not the ID: the class of the next school year is another one with the same name, and a filter on it goes on.
		fact(KeyClass, nil, func(s people.ListedStudent) string { return s.ClassName }),
		fact(KeyLevel, levelNames, func(s people.ListedStudent) string { return s.LevelID }),
		fact(KeySite, siteNames, func(s people.ListedStudent) string { return s.SiteID }),
		fact(KeyCoach, coachNames, func(s people.ListedStudent) string { return s.CoachID }),
		{Key: "core.grade", Block: BlockSchool, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN, Listed: true,
			Choices: gradeNames, ReadBy: Teachers(hooks), ReadByEach: TeachersEach(hooks), ReadEach: readGrades},
	}
}
