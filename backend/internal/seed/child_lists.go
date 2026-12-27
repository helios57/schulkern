package seed

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/childlists"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// clearChildLists takes back what visitors made of the lists of children: the start templates of the migration stand again.
func clearChildLists(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM announcements WHERE kind = 'REQUEST'`, `DELETE FROM child_list_openings`, `DELETE FROM child_lists`, `INSERT INTO child_lists (title, sort_key, group_key, shows) VALUES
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
// his own with a filter, a column of the form and one to tick (slice 9B.21), and one whose parents he has asked, with some answers missing (slice 9B.22). Without keys nothing can be sealed, so there are no answers.
func WriteDemoChildLists(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearChildLists(ctx, tx); err != nil {
			return err
		}
		// By the persona: with testers or a domain of the demo she has another address (Reset).
		var teacher string
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM demo_personas WHERE persona = $1`, Lukas.Persona).Scan(&teacher); err != nil {
			return fmt.Errorf("%s: %w", Lukas.Persona, err)
		}
		for _, l := range []struct {
			title, owner, group, shows string
			columns                    string // the fields as rows (place, field_key, heading, filter)
		}{
			{"Mittags ins Dorf", "", "core.coach", "BOTH", `
				SELECT 0, 'permissions.' || topic_id, NULL, '{=1,=2}'::text[] FROM permission_topics WHERE name = 'Dorf am Mittag' UNION ALL VALUES (1, 'core.coach', NULL, '{}'::text[])`},
			{"Handy oder Laptop einziehen", "", "", "BOTH", `
				SELECT CASE name WHEN 'Handy einziehen' THEN 0 ELSE 1 END, 'permissions.' || topic_id, NULL, '{}'::text[] FROM permission_topics WHERE name IN ('Handy einziehen', 'Laptop einziehen')`},
			{"Ausflug am Mittwoch", teacher, "", "BOTH", `
				SELECT 1, 'form.' || field_id, NULL, '{}'::text[] FROM family_form_fields WHERE name = 'Kann schwimmen' UNION ALL
				VALUES (0, 'schedules.week', NULL, '{half:2}'::text[]), (2, NULL, 'Fahrkarte abgegeben', '{}'::text[])`},
		} {
			if _, err := tx.Exec(ctx, `
				WITH l AS (INSERT INTO child_lists (title, owner_id, group_key, shows) SELECT $1, NULLIF($2, '')::uuid, $3, $4 RETURNING list_id)
				INSERT INTO child_list_columns (list_id, place, field_key, heading, filter) SELECT l.list_id, c.* FROM l, (`+l.columns+`) c`, l.title, l.owner, l.group, l.shows); err != nil {
				return err
			}
		}
		return demoFest(ctx, tx, keys, teacher, now)
	})
}

// demoFest is the list *Schulfest* of the teacher: how many come from each family, what they bring, and who plays. The parents were asked four days ago and have ten
// days; the first families have answered, the others not.
func demoFest(ctx context.Context, tx pgx.Tx, keys *crypto.Keys, owner string, now time.Time) error {
	const note = "Am Samstag feiern wir zusammen auf dem Schulhof. Bitte sagt uns, wie viele ihr seid, damit genug Tische und Suppe da sind."
	var list string
	if err := tx.QueryRow(ctx, `INSERT INTO child_lists (title, owner_id, shows, note, asked) VALUES ('Schulfest', $1::uuid, 'BOTH', $2, true) RETURNING list_id::text`,
		owner, note).Scan(&list); err != nil {
		return err
	}
	fields := []*corev1.ChildListOwnField{
		{Name: "Anzahl Personen", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_NUMBER, PerFamily: true},
		{Name: "Bringt mit", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_CHOICE, Options: []string{"Salat", "Dessert", "Brot", "Nichts"}, PerFamily: true},
		{Name: "Spielt beim Theater mit", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_YES_NO},
	}
	for i, f := range fields {
		if err := tx.QueryRow(ctx, `
			WITH f AS (INSERT INTO child_list_fields (list_id, place, name, kind, options, per_family) VALUES ($1::uuid, $2, $3, $4, $5, $6) RETURNING list_id, place, field_id)
			INSERT INTO child_list_columns (list_id, place, field_key) SELECT list_id, place, 'own.' || field_id FROM f RETURNING substr(field_key, 5)`,
			list, i, f.Name, []string{"NUMBER", "CHOICE", "YES_NO"}[i], append([]string{}, f.Options...), f.PerFamily).Scan(&f.Id); err != nil {
			return err
		}
	}
	// The children of the class of Leo.
	if _, err := tx.Exec(ctx, `INSERT INTO child_list_columns (list_id, place, field_key, filter) VALUES ($1::uuid, 3, 'core.class', '{=3./4. Klasse}')`, list); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		WITH a AS (INSERT INTO announcements (kind, state, title, body, author_user_id, audience_kind, group_name, answer_until, list_id, created_at, updated_at, published_at)
			VALUES ('REQUEST', 'PUBLISHED', 'Schulfest', $1, $2::uuid, 'GROUP', 'Schulfest', $3, $4::uuid, $5, $5, $5) RETURNING announcement_id)
		INSERT INTO announcement_students (announcement_id, student_id) SELECT a.announcement_id, e.student_id FROM a, student_enrollments e JOIN classes c USING (class_id)
			WHERE c.name = '3./4. Klasse' AND e.active_period @> $6::date RETURNING student_id::text`, note, owner, now.AddDate(0, 0, 10), list, now.AddDate(0, 0, -4), now)
	if err != nil {
		return err
	}
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || keys == nil || keys.Version() == 0 {
		return err
	}
	svc := childlists.NewService(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil, keys)
	families, err := childlists.Families(ctx, tx, now, students)
	if err != nil {
		return err
	}
	for i, u := range families {
		if i%3 == 2 { // every third has not answered
			continue
		}
		who := u.Members[0].User
		if err := svc.Store(ctx, tx, now.AddDate(0, 0, -2), who, fields[0], *u, childdata.Text([]string{"3", "4", "2"}[i/3%3])); err != nil {
			return err
		}
		if err := svc.Store(ctx, tx, now.AddDate(0, 0, -2), who, fields[1], *u, childdata.Text([]string{"1", "2", "3", "4"}[i%4])); err != nil {
			return err
		}
		for _, id := range u.Students {
			if err := svc.Store(ctx, tx, now.AddDate(0, 0, -2), who, fields[2], childlists.Child(id), &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: i%2 == 0}}); err != nil {
				return err
			}
		}
	}
	return nil
}
