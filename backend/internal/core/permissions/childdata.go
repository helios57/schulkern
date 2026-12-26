package permissions

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Block holds what is allowed, one field for each topic, in the directory of the data of a child.
const Block = "PERMISSIONS"

const keyPrefix = "permissions."

// ChildData are the topics as fields for a list of children (REQ-CUST-GOV-090): what is allowed, for the readers of *Was ist erlaubt* and like there without who
// said no. The family answers them on their own page, so no form has them.
func ChildData(ctx context.Context, tx pgx.Tx) ([]childdata.Field, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.topic_id::text, coalesce(t.reach, ''), t.name, coalesce(t.options, '{}') FROM permission_texts t
		WHERE t.offered OR EXISTS (SELECT 1 FROM permission_held h WHERE h.topic_id = t.topic_id) ORDER BY t.position, t.topic_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (childdata.Field, error) {
		var id, reach string
		var options []string
		f := childdata.Field{Block: Block, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN,
			Listed: true, ReadBy: team}
		if err := r.Scan(&id, &reach, &f.Name, &options); err != nil {
			return f, err
		}
		f.Key = keyPrefix + id
		if reach != "" { // the same in every school, so a template of the program can name it
			f.Key = keyPrefix + strings.ToLower(reach)
			f.Photo = true
			f.Options = []*corev1.ChildFieldOption{{Id: "1", Builtin: "ALLOWED"}, {Id: "0", Builtin: "FORBIDDEN"}}
		}
		for i, name := range options {
			f.Options = append(f.Options, &corev1.ChildFieldOption{Id: strconv.Itoa(i), Name: name})
		}
		f.ReadEach = func(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]childdata.Got, error) {
			rows, err := tx.Query(ctx, `SELECT s::text, permission_choice($2::uuid, s, $3::date)::text FROM unnest($1::uuid[]) s
				WHERE permission_asked($2::uuid, s, $3::date) AND permission_choice($2::uuid, s, $3::date) IS NOT NULL`, students, id, command.ISO(command.Today(now)))
			if err != nil {
				return nil, err
			}
			out := map[string]childdata.Got{}
			var student, choice string
			_, err = pgx.ForEachRow(rows, []any{&student, &choice}, func() error { out[student] = childdata.Got{Value: childdata.Text(choice)}; return nil })
			return out, err
		}
		f.Asked = func(ctx context.Context, tx pgx.Tx, now time.Time, students []string) (map[string]bool, error) {
			rows, err := tx.Query(ctx, `SELECT s::text, permission_asked($2::uuid, s, $3::date) FROM unnest($1::uuid[]) s`, students, id, command.ISO(command.Today(now)))
			if err != nil {
				return nil, err
			}
			out := map[string]bool{}
			var student string
			var on bool
			_, err = pgx.ForEachRow(rows, []any{&student, &on}, func() error { out[student] = on; return nil })
			return out, err
		}
		return f, nil
	})
}

func team(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, _ string) (bool, error) {
	return authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPermissionRead), nil
}
