package seed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
)

// clearPermissions takes back what the visitors of a demo asked and answered: the topics of the school, the rules of the levels, every answer. The two
// questions about photos stay, with the texts of the program (migration 0734).
func clearPermissions(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM permission_requests`, `DELETE FROM permission_answers`, `DELETE FROM permission_levels`, `DELETE FROM permission_topics WHERE reach IS NULL`,
		`UPDATE permission_topics t SET name = d.name, description = d.description, offered = true, text_version = 1, row_version = row_version + 1
			FROM (VALUES ('SCHOOL', 'Schulintern', 'Klassenfotos, Fotos und Videos aus dem Unterricht und von Anlässen, für die Familien und das Team der Schule'),
			             ('PUBLIC', 'Öffentlich', 'Website, Flyer und Zeitung, Videos der Schule im Internet und Vorträge über die Schule')) d (reach, name, description) WHERE t.reach = d.reach`,
		`UPDATE permission_settings SET withdraw_at_once = false, row_version = row_version + 1`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// demoPermissions are what the demo school asks its oldest levels beside the photos, the most careful answer first.
var demoPermissions = []struct {
	name, text string
	options    []string
}{
	{"Dorf am Mittag", "Darf dein Kind über Mittag ins Dorf gehen? Es meldet sich immer am Morgen ab.",
		[]string{"Nicht erlaubt", "Nur mit schriftlicher Erlaubnis im Einzelfall", "Erlaubt, meldet sich jeweils am Morgen"}},
	{"Laptop einziehen", "Darf die Schule den Laptop für einen Tag einziehen, wenn dein Kind während der Schulzeit spielt?", []string{"Nein", "Ja"}},
	{"Handy einziehen", "Darf die Schule das Handy einziehen, wenn dein Kind es in der handyfreien Zeit braucht?", []string{"Nein", "Ja"}},
}

// demoAskedGrade is the first grade of the levels where the demo asks more, and the child herself about photos.
const demoAskedGrade = 9

// WriteDemoPermissions gives a demo that Reset has just restored permissions to try (slice 9B.20): the parents may consent, the photos with the children of the oldest levels answering too,
// three topics for these levels alone, answers of most families, some that nobody has given, and a permission and a withdrawal that wait for the office.
func WriteDemoPermissions(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearPermissions(ctx, tx); err != nil {
			return err
		}
		for i, t := range demoPermissions {
			if _, err := tx.Exec(ctx, `INSERT INTO permission_topics (name, description, options, position) VALUES ($1, $2, $3, $4)`, t.name, t.text, t.options, 100+i); err != nil {
				return err
			}
		}
		today := command.ISO(command.Today(now))
		if _, err := tx.Exec(ctx, `INSERT INTO permission_levels (topic_id, level_id, asked, child_answers)
			SELECT t.topic_id, l.level_id, t.reach IS NOT NULL OR l.grade_to >= $1, t.reach IS NOT NULL AND l.grade_to >= $1 FROM permission_topics t CROSS JOIN school_levels l`, demoAskedGrade); err != nil {
			return err
		}
		// Whoever has custody decides about consents.
		if _, err := tx.Exec(ctx, `UPDATE student_guardians SET consent_authority = true WHERE custody AND NOT info_only AND NOT consent_authority`); err != nil {
			return err
		}
		// Every child has a number, so the same children answer the same whenever the demo is made: every seventh is open, every fifth says no to something.
		const deciders = `
			WITH kids AS (
				SELECT s.student_id, row_number() OVER (ORDER BY s.last_name, s.first_name, s.student_id) AS n,
				       (SELECT g.user_id FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = s.student_id AND may_consent(g.user_id, s.student_id, $1::date)
				        ORDER BY EXISTS (SELECT 1 FROM demo_personas d WHERE d.user_id = g.user_id) DESC, g.guardian_id LIMIT 1) AS user_id
				FROM students s WHERE EXISTS (SELECT 1 FROM attending_stays($1::date) e WHERE e.student_id = s.student_id AND e.period @> $1::date)) `
		for _, sql := range []string{
			deciders + `INSERT INTO permission_answers (student_id, topic_id, user_id, choice, text_version, decided_at)
				SELECT k.student_id, t.topic_id, k.user_id, CASE WHEN t.reach IS NULL THEN (k.n + t.position) % cardinality(t.options) WHEN t.reach = 'SCHOOL' OR k.n % 5 <> 2 THEN 1 ELSE 0 END,
				       t.text_version, $2 FROM kids k CROSS JOIN permission_topics t WHERE k.user_id IS NOT NULL AND k.n % 7 <> 0 AND permission_asked(t.topic_id, k.student_id, $1::date)`,
			deciders + `INSERT INTO permission_answers (student_id, topic_id, choice, text_version, decided_at)
				SELECT k.student_id, x.topic_id, CASE WHEN x.reach = 'PUBLIC' AND k.n % 3 = 0 THEN 0 ELSE 1 END, x.text_version, $2 FROM kids k CROSS JOIN permission_topics x
				WHERE x.reach IS NOT NULL AND k.n % 4 <> 0 AND permission_child(x.topic_id, k.student_id, $1::date)`,
		} {
			if _, err := tx.Exec(ctx, sql, today, now.AddDate(0, 0, -20)); err != nil {
				return err
			}
		}
		// What waits: a withdrawal of the public photos where they are allowed, and a permission where nobody has answered; never of a family of somebody of the
		// office, who may not take it over.
		const free = ` AND NOT EXISTS (SELECT 1 FROM student_guardians o JOIN guardians og USING (guardian_id) JOIN users ou ON ou.user_id = og.user_id WHERE o.student_id = k.student_id AND ou.roles & $3 <> 0) ORDER BY k.n LIMIT 1`
		for _, sql := range []string{
			deciders + `INSERT INTO permission_requests (topic_id, student_id, user_id, choice, text_version, asked_at)
				SELECT x.topic_id, k.student_id, k.user_id, 0, x.text_version, $2 FROM kids k CROSS JOIN permission_topics x
				WHERE x.reach = 'PUBLIC' AND k.user_id IS NOT NULL AND permission_choice(x.topic_id, k.student_id, $1::date) > 0` + free,
			deciders + `INSERT INTO permission_requests (topic_id, student_id, user_id, choice, text_version, asked_at)
				SELECT x.topic_id, k.student_id, k.user_id, 1, x.text_version, $2 FROM kids k CROSS JOIN permission_topics x
				WHERE x.reach = 'SCHOOL' AND k.user_id IS NOT NULL AND permission_choice(x.topic_id, k.student_id, $1::date) IS NULL
				  AND NOT permission_child(x.topic_id, k.student_id, $1::date)` + free,
		} {
			if _, err := tx.Exec(ctx, sql, today, now.AddDate(0, 0, -1), int32(authz.Office)); err != nil {
				return err
			}
		}
		return nil
	})
}
