package childdata

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The builtin blocks of the form that core fills.
const (
	BlockPersonal   = "PERSONAL"
	BlockOwnContact = "OWN_CONTACT"
	BlockContacts   = "CONTACTS"
)

// maxCodes is the most nationalities or languages of a child.
const maxCodes = 5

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

// reasonOf is what a correction of an imported field keeps: the reason the office gave, else that the family said so.
func reasonOf(t Taking) string {
	if t.Reason != "" {
		return t.Reason
	}
	return "Formular der Familie"
}

// refusal turns the errors of core's packages into answers.
func refusal(err error) error {
	var field contacts.InvalidError
	switch {
	case errors.As(err, &field):
		return command.Invalid(field.Field)
	case errors.Is(err, contacts.ErrFull):
		return command.Refused("full")
	case errors.Is(err, contacts.ErrLast):
		return command.Refused("last")
	case errors.Is(err, contacts.ErrStale), errors.Is(err, contacts.ErrUnknown):
		return command.Stale()
	case errors.Is(err, crypto.ErrOpen):
		return command.Refused("unreadable")
	}
	if name, ok := people.InvalidField(err); ok {
		return command.Invalid(name)
	}
	return err
}

func readBirth(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
	var day *time.Time
	if err := tx.QueryRow(ctx, `SELECT birth_date FROM students WHERE student_id = $1::uuid`, student).Scan(&day); err != nil || day == nil {
		return nil, err
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: command.WireDay(*day)}}, nil
}

func readBirths(ctx context.Context, tx pgx.Tx, _ time.Time, students []string) (map[string]Got, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text, birth_date FROM students WHERE student_id = ANY($1::uuid[]) AND birth_date IS NOT NULL`, students)
	if err != nil {
		return nil, err
	}
	out := map[string]Got{}
	var id string
	var day time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &day}, func() error {
		out[id] = Got{Value: &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: command.WireDay(day)}}}
		return nil
	})
	return out, err
}

func checkBirth(_ context.Context, _ pgx.Tx, now time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
	day, ok := command.Day(v.GetDay())
	if today := command.Today(now); !ok || !day.Before(today) || day.Before(today.AddDate(-30, 0, 0)) {
		return nil, command.Invalid("birth_date")
	}
	return &corev1.ChildValue{Value: &corev1.ChildValue_Day{Day: command.WireDay(day)}}, nil
}

// statistics reads a child's data for the statistics with the AHV number opened.
func statistics(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, student string) (people.Statistics, error) {
	s, err := people.ReadStatistics(ctx, tx, keys, student)
	if errors.Is(err, crypto.ErrOpen) {
		err = ErrUnreadable
	}
	return s, err
}

func setStatistics(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, t Taking, set func(s *people.Statistics)) error {
	s, err := people.ReadStatistics(ctx, tx, keys, t.Student)
	if err != nil {
		return err
	}
	set(&s)
	before, after, did, err := people.SetStatistics(ctx, tx, keys, t.Student, s)
	if err != nil || !did {
		return err
	}
	return audit.Append(ctx, tx, t.Now, audit.Entry{ActorUserID: t.Actor.UserID, ActorRoles: t.Actor.Roles, Action: audit.StatisticsChanged,
		SubjectKind: audit.KindStudent, SubjectID: t.Student, Field: "statistics", Before: before, After: after})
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
