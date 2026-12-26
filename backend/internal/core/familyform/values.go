package familyform

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// ownPrefix begins the key of a field whose answers are kept here: with the code of one of the program, which is the same in every school, else its ID.
const ownPrefix = "form."

// Who reads the answers to a block, as it is stored.
const (
	readersOffice   = "OFFICE"
	readersTeachers = "TEACHERS"
)

const kindPrefix = "CHILD_FIELD_KIND_"

// ownFields are the fields of the school's blocks, and those of the program that no other place keeps, in the directory.
func (s *Service) ownFields(ctx context.Context, tx pgx.Tx) ([]childdata.Field, error) {
	rows, err := tx.Query(ctx, `
		SELECT f.field_id::text, coalesce(b.builtin, b.block_id::text), coalesce(f.name, ''), f.kind, b.readers, coalesce(f.builtin, ''), b.block_id::text, coalesce(b.title, '')
		FROM family_form_fields f JOIN family_form_blocks b USING (block_id) ORDER BY b.place, b.block_id, f.place, f.field_id`)
	if err != nil {
		return nil, err
	}
	fields, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (f childdata.Field, err error) {
		var id, kind, readers, builtin, block string
		if err := r.Scan(&id, &f.Block, &f.Name, &kind, &readers, &builtin, &block, &f.Title); err != nil {
			return f, err
		}
		f.Key = ownPrefix + id
		if builtin != "" {
			f.Key = ownPrefix + strings.ToLower(builtin)
		}
		f.Kind = corev1.ChildFieldKind(corev1.ChildFieldKind_value[kindPrefix+kind])
		f.Protection, f.ReadBy = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_OFFICE, childdata.ByOffice
		if readers == readersTeachers {
			f.Protection, f.ReadBy = corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN, childdata.Teachers(s.hooks)
			f.ReadByEach = childdata.TeachersEach(s.hooks)
		}
		f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
			return s.value(ctx, tx, student, id)
		}
		f.ReadEach = func(ctx context.Context, tx pgx.Tx, _ time.Time, students []string) (map[string]childdata.Got, error) {
			return s.values(ctx, tx, students, id)
		}
		f.Asked = func(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]bool, error) {
			return asked(ctx, tx, now, students, block)
		}
		f.Terms = readers // whoever answered for the office alone has not said yes to the teachers
		key := f.Key
		f.Take = func(ctx context.Context, tx pgx.Tx, t childdata.Taking) error { return s.keep(ctx, tx, t, id, key) }
		return f, nil
	})
	if err != nil {
		return nil, err
	}
	options, err := readOptions(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i, f := range fields {
		fields[i].Options = options[f.Key]
	}
	return fields, nil
}

// readOptions reads the options by the key of their field.
func readOptions(ctx context.Context, tx pgx.Tx) (map[string][]*corev1.ChildFieldOption, error) {
	rows, err := tx.Query(ctx, `
		SELECT $1::text || coalesce(lower(f.builtin), f.field_id::text), o.option_id::text, coalesce(o.name, ''), coalesce(o.builtin, '')
		FROM family_form_options o JOIN family_form_fields f USING (field_id) ORDER BY o.place, o.option_id`, ownPrefix)
	if err != nil {
		return nil, err
	}
	out := map[string][]*corev1.ChildFieldOption{}
	var key, id, name, builtin string
	_, err = pgx.ForEachRow(rows, []any{&key, &id, &name, &builtin}, func() error {
		out[key] = append(out[key], &corev1.ChildFieldOption{Id: id, Name: name, Builtin: builtin})
		return nil
	})
	return out, err
}

// value reads the answer of a child to a field.
func (s *Service) value(ctx context.Context, tx pgx.Tx, student, field string) (*corev1.ChildValue, error) {
	all, err := s.values(ctx, tx, []string{student}, field)
	if err == nil && all[student].Unreadable {
		err = childdata.ErrUnreadable
	}
	return all[student].Value, err
}

// values reads the answers of several children to a field.
func (s *Service) values(ctx context.Context, tx pgx.Tx, students []string, field string) (map[string]childdata.Got, error) {
	rows, err := tx.Query(ctx, `SELECT student_id::text, value_sealed FROM child_field_values WHERE student_id = ANY($1::uuid[]) AND field_id = $2::uuid`, students, field)
	if err != nil {
		return nil, err
	}
	out := map[string]childdata.Got{}
	var student string
	var sealed []byte
	_, err = pgx.ForEachRow(rows, []any{&student, &sealed}, func() error {
		v := &corev1.ChildValue{}
		if s.unseal(student, field, sealed, v) != nil {
			out[student] = childdata.Got{Unreadable: true}
			return nil
		}
		out[student] = childdata.Got{Value: v}
		return nil
	})
	return out, err
}

// asked says which of the children have the block in their form: those of a level that shows it, and of one nobody has chosen the blocks for (sections).
func asked(ctx context.Context, tx pgx.Tx, now time.Time, students []string, block string) (map[string]bool, error) {
	chosen, err := readLevels(ctx, tx)
	if err != nil {
		return nil, err
	}
	of, err := childdata.LevelsOf(ctx, tx, now, students)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range students {
		l, narrowed := chosen[of[id]]
		out[id] = !narrowed || slices.Contains(l.blocks, block)
	}
	return out, nil
}

// keep writes the answer of a child to a field; nothing removes it. The trail names the field, never the answer.
func (s *Service) keep(ctx context.Context, tx pgx.Tx, t childdata.Taking, field, key string) error {
	if childdata.Empty(t.After) {
		if _, err := tx.Exec(ctx, `DELETE FROM child_field_values WHERE student_id = $1::uuid AND field_id = $2::uuid`, t.Student, field); err != nil {
			return err
		}
	} else {
		sealed, err := s.sealed(t.Student, field, t.After)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO child_field_values (student_id, field_id, value_sealed, updated_by, updated_at) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5)
			ON CONFLICT (student_id, field_id) DO UPDATE SET value_sealed = EXCLUDED.value_sealed, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`,
			t.Student, field, sealed, t.Actor.UserID, t.Now); err != nil {
			return err
		}
	}
	return audit.Append(ctx, tx, t.Now, audit.Entry{ActorUserID: t.Actor.UserID, ActorRoles: t.Actor.Roles, Action: audit.FamilyFormAnswerTaken, SubjectKind: audit.KindStudent,
		SubjectID: t.Student, Field: key})
}
