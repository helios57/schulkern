package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/crypto"
)

// DemoSchoolPhone is the number of the invented school on its emergency list.
const DemoSchoolPhone = "+41440003300"

// clearEmergencyList takes back what the visitors of a demo printed and set; what they wrote about a child goes with her.
func clearEmergencyList(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM emergency_list_prints`,
		`UPDATE emergency_list_settings SET phone = NULL, numbers = NULL, sentence = NULL, row_version = row_version + 1`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// WriteDemoEmergencyList gives a demo that Reset has just restored invented important information about a few children, so the emergency list shows what
// it is for (slice 9B.16): two children with the consent of a guardian, one without, a report that waits for the office, and a list that was printed
// before something changed. Without keys (a demo whose reset job has none) nothing can be sealed, so there is none.
func WriteDemoEmergencyList(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearEmergencyList(ctx, tx); err != nil || keys == nil || keys.Version() == 0 {
			return err
		}
		for _, table := range []string{"student_important_infos", "student_important_info_reports"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM consents WHERE purpose = $1`, string(consent.EmergencyList)); err != nil {
			return err
		}
		type child struct{ ID, Guardian string }
		find := func(first, last string) (c child, err error) {
			err = tx.QueryRow(ctx, `
				SELECT s.student_id::text, coalesce((SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
				       WHERE sg.student_id = s.student_id AND sg.custody AND g.user_id IS NOT NULL ORDER BY g.guardian_id LIMIT 1), '')
				FROM students s WHERE s.first_name = $1 AND s.last_name = $2`, first, last).Scan(&c.ID, &c.Guardian)
			if err != nil {
				err = fmt.Errorf("%s %s: %w", first, last, err)
			}
			return c, err
		}
		for _, x := range []struct {
			first, last, text string
			agree             bool
		}{
			{"Leo", "Keller", "Diabetes – Traubenzucker im Schulsack. Zittert er, sofort geben und die Eltern anrufen.", true},
			{"Lara", "Wenger", "Asthma – Spray in der Jackentasche, vor dem Turnen benutzen.", true},
			{"Mael", "Wyss", "Epilepsie – bei einem Anfall die Zeit stoppen, nach 3 Minuten 144 anrufen.", false},
		} {
			c, err := find(x.first, x.last)
			if err != nil {
				return err
			}
			if _, _, err := importantinfo.Save(ctx, tx, keys, now, c.ID, "", 0, x.text); err != nil {
				return err
			}
			if x.agree && c.Guardian != "" {
				if err := consent.Give(ctx, tx, now, c.ID, consent.EmergencyList, c.Guardian); err != nil {
					return err
				}
			}
		}
		norah, err := find("Norah", "Keller")
		if err != nil {
			return err
		}
		if err := importantinfo.SaveReport(ctx, tx, keys, now, norah.ID, norah.Guardian, "Heuschnupfen – Tropfen im Etui."); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE emergency_list_settings SET phone = $1`, DemoSchoolPhone); err != nil {
			return err
		}
		// The list of Leo's site and level hangs since a week, and it says something else than today.
		_, err = tx.Exec(ctx, `
			INSERT INTO emergency_list_prints (site_id, level_id, only_important, content, printed_by, printed_at)
			SELECT coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)), student_level_id(e.student_id, $1::date, $1::date), false,
			       decode(repeat('00', 32), 'hex'), (SELECT user_id FROM demo_personas WHERE persona = $2), $3::timestamptz
			FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = (SELECT student_id FROM students WHERE first_name = 'Leo' AND last_name = 'Keller')
			ORDER BY e.active_period LIMIT 1`, now.Format(time.DateOnly), Andrea.Persona, now.AddDate(0, 0, -7))
		return err
	})
}
