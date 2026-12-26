package seed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// clearChildLists takes back what visitors made of the lists of children: the start templates of the migration stand again.
func clearChildLists(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM child_list_openings`, `DELETE FROM child_lists`, `INSERT INTO child_lists (title, sort_key, group_key, shows) VALUES
		('Klassenliste', '', 'core.class', 'CHILDREN'), ('Mein Coach', '', 'core.coach', 'CHILDREN'), ('Geburtstage', 'core.birth_date', '', 'CHILDREN'),
		('GA oder Halbtax', '', '', 'BOTH'), ('Fotos und Videos', '', '', 'BOTH')`, `INSERT INTO child_list_columns (list_id, place, field_key)
		SELECT l.list_id, c.place, c.field_key FROM child_lists l JOIN (VALUES ('Klassenliste', 0, 'core.class'), ('Klassenliste', 1, 'core.level'), ('Klassenliste', 2, 'core.coach'),
			('Mein Coach', 0, 'core.coach'), ('Geburtstage', 0, 'core.birth_date'), ('GA oder Halbtax', 0, 'form.travelcard'),
			('Fotos und Videos', 0, 'permissions.class'), ('Fotos und Videos', 1, 'permissions.school'), ('Fotos und Videos', 2, 'permissions.public')) AS c (title, place, field_key) USING (title)`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// WriteDemoChildLists gives a demo two templates about what the demo school itself asks (WriteDemoPermissions), one of them with a filter, and the teacher a list of
// his own with a filter, a column of the form and one to tick (slice 9B.21).
func WriteDemoChildLists(ctx context.Context, conn *pgx.Conn, _ time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearChildLists(ctx, tx); err != nil {
			return err
		}
		for _, l := range []struct {
			title, owner, group, shows string
			columns                    string // the fields as rows (place, field_key, heading, filter)
		}{
			{"Mittags ins Dorf", "", "core.coach", "BOTH", `
				SELECT 0, 'permissions.' || topic_id, NULL, '{=1,=2}'::text[] FROM permission_topics WHERE name = 'Dorf am Mittag' UNION ALL VALUES (1, 'core.coach', NULL, '{}'::text[])`},
			{"Handy oder Laptop einziehen", "", "", "BOTH", `
				SELECT CASE name WHEN 'Handy einziehen' THEN 0 ELSE 1 END, 'permissions.' || topic_id, NULL, '{}'::text[] FROM permission_topics WHERE name IN ('Handy einziehen', 'Laptop einziehen')`},
			{"Ausflug am Mittwoch", Lukas.Email, "", "BOTH", `
				SELECT 1, 'form.' || field_id, NULL, '{}'::text[] FROM family_form_fields WHERE name = 'Kann schwimmen' UNION ALL
				VALUES (0, 'schedules.week', NULL, '{half:2}'::text[]), (2, NULL, 'Fahrkarte abgegeben', '{}'::text[])`},
		} {
			if _, err := tx.Exec(ctx, `
				WITH l AS (INSERT INTO child_lists (title, owner_id, group_key, shows) SELECT $1, (SELECT user_id FROM users WHERE email = NULLIF($2, '')), $3, $4 RETURNING list_id)
				INSERT INTO child_list_columns (list_id, place, field_key, heading, filter) SELECT l.list_id, c.* FROM l, (`+l.columns+`) c`, l.title, l.owner, l.group, l.shows); err != nil {
				return err
			}
		}
		return nil
	})
}
