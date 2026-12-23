package seed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// The contact data of the public demo (slice 9B.5; REQ-CUST-GOV-049, -051): every family has an address, numbers and roles, some children a grandmother or a
// parent's partner, so the telephone list shows what it is for. Towns, streets and numbers are invented; the fixtures of the tests have none of it.

// contactRoles are the roles as migration 0320 writes them; the reset gives them back to the demo.
var contactRoles = [][2]string{{"Mutter", "MOTHER"}, {"Vater", "FATHER"}, {"Partner:in", "PARTNER"}, {"Grosseltern", ""}, {"Beistand", ""}}

// fathers are the first names of the fathers in the roster.
var fathers = []string{"Marco", "Urs", "Roman", "Patrick", "Matthias", "Adrian", "Bruno", "Michael", "Hans", "Rolf", "Markus", "Peter", "Thomas", "Walter", "Christian", "Roger", "Stefan", "Martin",
	"Philipp", "Erich", "Bernhard", "Hansruedi", "Oliver", "Kurt", "Driton", "Pascal", "Ueli", "Besim", "Werner", "Paolo", "Fritz", "Agim", "Reto", "Lukas"}

// resetContactLists takes back what a visitor made of the lists. The children and guardians are gone by then, and with them every use of a role.
func resetContactLists(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM contact_list_scopes`, `DELETE FROM contact_roles`, `UPDATE contact_list_settings SET teachers_own_site = DEFAULT, row_version = row_version + 1`,
		`DELETE FROM coach_roles`, `UPDATE coach_settings SET role_required = DEFAULT, row_version = row_version + 1`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	for i, r := range contactRoles {
		if _, err := tx.Exec(ctx, `INSERT INTO contact_roles (name, place, import_code) VALUES ($1, $2, NULLIF($3, ''))`, r[0], i+1, r[1]); err != nil {
			return err
		}
	}
	return nil
}

// writeContacts enters the contact data.
func writeContacts(ctx context.Context, tx pgx.Tx, now time.Time) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO guardian_roles (student_id, guardian_id, role_id)
		SELECT DISTINCT sg.student_id, sg.guardian_id, r.role_id FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		JOIN contact_roles r ON r.import_code = CASE WHEN u.first_name = ANY ($1::text[]) THEN 'FATHER' ELSE 'MOTHER' END`, fathers); err != nil {
		return err
	}
	for _, sql := range []string{
		// One household per family; the parents of Mael live apart, so they get one each.
		`WITH family AS (
			SELECT array_agg(g.guardian_id) AS members, row_number() OVER (ORDER BY min(u.last_name), min(u.first_name)) AS n, min(u.last_name) AS name
			FROM guardians g JOIN users u USING (user_id) WHERE g.household_id IS NULL
			GROUP BY u.last_name, CASE WHEN u.last_name = 'Wyss' THEN u.first_name END),
		home AS (
			INSERT INTO households (street, building_number, postal_code, town, country_code)
			SELECT (ARRAY['Beispielweg', 'Lindenstrasse', 'Bachgasse', 'Schulmatte'])[1 + n % 4], n::text, (ARRAY['9998', '9999'])[1 + n % 2],
			       (ARRAY['Lernwil', 'Spielhausen'])[1 + n % 2], 'CH' FROM family ORDER BY n
			RETURNING household_id, building_number)
		UPDATE guardians g SET household_id = home.household_id FROM family JOIN home ON home.building_number = family.n::text WHERE g.guardian_id = ANY (family.members)`,
		`INSERT INTO guardian_phones (guardian_id, kind, number)
		SELECT guardian_id, kind, start || lpad((n * 7 + place)::text, 4, '0')
		FROM (SELECT g.guardian_id, row_number() OVER (ORDER BY u.last_name, u.first_name, g.guardian_id) AS n,
		             dense_rank() OVER (ORDER BY g.household_id) AS home FROM guardians g JOIN users u USING (user_id)) p,
		     (VALUES ('MOBILE', '+4179000', 1), ('WORK', '+4144000', 2)) k (kind, start, place)
		WHERE kind = 'MOBILE' OR n % 3 = 0
		UNION ALL
		SELECT guardian_id, 'PRIVATE', '+4126000' || lpad((dense_rank() OVER (ORDER BY household_id) + 100)::text, 4, '0') FROM guardians WHERE household_id IS NOT NULL
		ON CONFLICT DO NOTHING`,
		`UPDATE students SET mobile = '+4178000' || lpad((hashtext(student_id::text) & 8191)::text, 4, '0') WHERE user_id IS NOT NULL`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO emergency_contacts (student_id, contact_id, place, name, relationship, phones, phone_kinds, email, role_id, set_at)
		SELECT s.student_id, gen_random_uuid(), 1, x.name || ' ' || CASE WHEN x.role = 'Grosseltern' THEN s.last_name ELSE 'Beispiel' END, '',
		       ARRAY['+4126000' || lpad((900 + s.n)::text, 4, '0'), '+4179000' || lpad((900 + s.n)::text, 4, '0')], ARRAY['PRIVATE', 'MOBILE'], NULL,
		       (SELECT role_id FROM contact_roles WHERE name = x.role), $1
		FROM (SELECT student_id, last_name, row_number() OVER (ORDER BY last_name, first_name, student_id) AS n FROM students) s
		JOIN (VALUES (0, 'Rosmarie', 'Grosseltern'), (4, 'Robin', 'Partner:in')) x (rest, name, role) ON s.n % 7 = x.rest`, now)
	if err != nil {
		return err
	}
	// Some parents have released a number, so the children can arrange to meet (slice 9B.8).
	if _, err := tx.Exec(ctx, `INSERT INTO phone_entries (student_id, label, number, owner_id, text_version, by_office, released_by, released_at)
		SELECT DISTINCT ON (x.student_id) x.student_id, CASE WHEN x.father THEN 'Papi' ELSE 'Mami' END, x.number, x.guardian_id, 2, false, x.user_id, $1::timestamptz
		FROM (SELECT sg.student_id, g.guardian_id, g.user_id, ph.number, u.first_name = ANY ($2::text[]) AS father, dense_rank() OVER (ORDER BY sg.student_id) AS n
		      FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		      JOIN guardian_phones ph ON ph.guardian_id = g.guardian_id AND ph.kind = 'MOBILE' WHERE sg.custody AND NOT sg.info_only) x
		WHERE x.n % 3 <> 0 ORDER BY x.student_id, x.father`, now, fathers); err != nil {
		return err
	}
	// The parents have written these lists.
	_, err = tx.Exec(ctx, `INSERT INTO emergency_contact_lists (student_id, row_version) SELECT DISTINCT student_id, 1 FROM emergency_contacts ON CONFLICT DO NOTHING`)
	return err
}
