package seed

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"math"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// clearLetters takes back what visitors made of the letters: the four start templates of the migration stand again.
func clearLetters(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM letters`, `DELETE FROM commune_confirmations`, `DELETE FROM commune_sendings`, `DELETE FROM commune_preparations`, `DELETE FROM student_communes`, `DELETE FROM communes`,
		`UPDATE commune_settings SET prepare_month = NULL, prepare_day = NULL, since = NULL, row_version = row_version + 1`, `DELETE FROM trial_children`, `DELETE FROM letter_signers`, `DELETE FROM letter_signatures`, `UPDATE letter_settings SET trial_months = 6, letter_years = 1, window_left = false, row_version = row_version + 1`,
		`DELETE FROM letter_templates`, `INSERT INTO letter_templates (name) VALUES ('Schnupperbestätigung'), ('Anmeldebestätigung'), ('Schulbestätigung'), ('Austrittsbestätigung')`,
		`INSERT INTO letter_template_texts (template_id, locale, title, body) SELECT t.template_id, 'de-CH', x.title, x.body FROM letter_templates t JOIN (VALUES
		    ('Schnupperbestätigung', 'Bestätigung Schnuppern für {Vorname} {Name}',
		     E'Wir bestätigen hiermit, dass {Vorname} {Name} {Schnupperdaten} an der {Schule} schnuppern wird.'),
		    ('Anmeldebestätigung', 'Anmeldebestätigung',
		     E'{Briefanrede}\n\nIch bestätige Ihnen hiermit die Anmeldung von {Vorname} an der {Schule} ab dem {Eintrittsdatum}.\n\nIch danke Ihnen für Ihr Vertrauen und freue mich auf das gemeinsame Begleiten von {Vorname}.\n\nMit herzlichen Grüssen'),
		    ('Schulbestätigung', 'Schulbestätigung für {Vorname} {Name}',
		     E'Wir bestätigen hiermit, dass {Vorname} {Name}, geboren am {Geburtsdatum}, im Schuljahr {Schuljahr} die {Schule} besucht.'),
		    ('Austrittsbestätigung', 'Austrittsbestätigung für {Vorname} {Name}',
		     E'Wir bestätigen hiermit, dass {Vorname} {Name}, geboren am {Geburtsdatum}, bis zum {Letzter Schultag} die {Schule} besucht hat.')) AS x (name, title, body) USING (name)`,
		`UPDATE commune_settings SET school_template_id = (SELECT template_id FROM letter_templates WHERE name = 'Schulbestätigung'),
		    exit_template_id = (SELECT template_id FROM letter_templates WHERE name = 'Austrittsbestätigung')`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// demoFrench is the text of the demo's Schulbestätigung for the parents who read French.
var demoFrench = [2]string{"Attestation de scolarité pour {Vorname} {Name}",
	"Nous attestons que {Vorname} {Name}, né-e le {Geburtsdatum}, fréquente la {Schule} pendant l'année scolaire {Schuljahr}."}

// WriteDemoLetters gives a demo that Reset has just restored letters to try (slice 9B.49): the school leadership signs with an invented signature, Lina Baumann comes for a
// trial and has a letter that goes by post, and the parents of Leo have one in Schulkern. Without keys nothing can be sealed, so there are only the settings and Lina.
func WriteDemoLetters(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var admin, leo, site, trial, school string
		if err := tx.QueryRow(ctx, `SELECT (SELECT user_id::text FROM demo_personas WHERE persona = $1), (SELECT student_id::text FROM students WHERE first_name = 'Leo' AND last_name = 'Keller'),
			(SELECT site_id::text FROM sites WHERE name = $2), (SELECT template_id::text FROM letter_templates WHERE name = 'Schnupperbestätigung'),
			(SELECT template_id::text FROM letter_templates WHERE name = 'Schulbestätigung')`, Karin.Persona, GridSites[1]).Scan(&admin, &leo, &site, &trial, &school); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO letter_template_texts (template_id, locale, title, body) VALUES ($1::uuid, $2, $3, $4)`, school, string(i18n.FrCH), demoFrench[0], demoFrench[1]); err != nil {
			return err
		}
		if err := demoCommunes(ctx, tx, now); err != nil {
			return fmt.Errorf("the communes: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO letter_signers (user_id) VALUES ($1::uuid)`, admin); err != nil {
			return err
		}
		dir := &childdata.Directory{}
		dir.Add(childdata.Core(keys, &people.Hooks{}, nil)...)
		svc := letters.NewService(command.InTx(tx), instant{now}, slog.New(slog.NewTextHandler(io.Discard, nil)), keys, dir, nil)
		karin := session.WithPrincipal(ctx, session.Principal{UserID: admin, SessionID: "demo-seed", Roles: Karin.Roles})
		key := func() string { return uuid.New().String() }
		first := command.Today(now).AddDate(0, 0, 21)
		for first.Weekday() != time.Wednesday {
			first = first.AddDate(0, 0, 1)
		}
		lina, err := svc.SaveTrialChild(karin, &corev1.SaveTrialChildRequest{IdempotencyKey: key(), Child: &corev1.TrialChild{FirstName: "Lina", LastName: "Baumann", SiteId: site,
			FirstDay: command.WireDay(first), LastDay: command.WireDay(first.AddDate(0, 0, 2)), Parents: "Eva und Jan Baumann",
			Address: &corev1.Address{Street: "Ahornweg", BuildingNumber: "7", PostalCode: "9999", Town: "Spielwil", CountryCode: "CH"}}})
		if err != nil {
			return fmt.Errorf("the trial child: %w", err)
		}
		if keys == nil || keys.Version() == 0 {
			return nil
		}
		if _, err := svc.SaveOwnSignature(karin, &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Function: "Schulleiterin", Picture: demoSignature(31)}); err != nil {
			return fmt.Errorf("the signature: %w", err)
		}
		// The coach of the example reports signs them (slice 9B.51); his picture is another line.
		var lukas string
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM demo_personas WHERE persona = $1`, Lukas.Persona).Scan(&lukas); err != nil {
			return err
		}
		if _, err := svc.SaveOwnSignature(session.WithPrincipal(ctx, session.Principal{UserID: lukas, SessionID: "demo-seed", Roles: Lukas.Roles}),
			&corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Picture: demoSignature(23)}); err != nil {
			return fmt.Errorf("the signature of the coach: %w", err)
		}
		var sent string
		for _, x := range []*corev1.GetLetterDraftRequest{{TrialChildId: lina.Id, TemplateId: trial}, {StudentId: leo, TemplateId: school}} {
			draft, err := svc.GetLetterDraft(karin, x)
			if err != nil {
				return fmt.Errorf("drafting a letter: %w", err)
			}
			for _, word := range draft.Open {
				switch word {
				case "place": // a class without a site
					x.Place = &GridSites[0]
				case "address":
					invented := "Mirjam Keller\nLindenweg 3\n9999 Spielwil"
					x.Address = &invented
				default:
					x.Values = append(x.Values, &corev1.LetterValue{Placeholder: word, Value: "1. Mai 2016"})
				}
			}
			if draft, err = svc.GetLetterDraft(karin, x); err != nil {
				return fmt.Errorf("drafting a letter: %w", err)
			}
			out, err := svc.WriteLetter(karin, &corev1.WriteLetterRequest{IdempotencyKey: key(), Letter: x, Fingerprint: draft.Fingerprint})
			if err != nil {
				return fmt.Errorf("writing a letter: %w", err)
			}
			sent = out.Id
		}
		if _, err := svc.SendLetter(karin, &corev1.SendLetterRequest{IdempotencyKey: key(), Id: sent}); err != nil {
			return err
		}
		// Mirjam finds the notice; the demo mails nobody when it begins again.
		_, err = tx.Exec(ctx, `DELETE FROM background_jobs WHERE feature = $1 AND kind = $2 AND created_at = $3 AND strpos(encode(payload, 'escape'), $4) > 0`,
			jobs.FeatureCore, notify.JobNoticeEmail, now, letters.KindSent)
		return err
	})
}

// demoCommunes gives the demo two invented communes (slice 9B.50): every child belongs to one of them but the last one of the alphabet, and the confirmations of the school year
// are prepared, so they wait to be checked. A demo sends none by email.
func demoCommunes(ctx context.Context, tx pgx.Tx, now time.Time) error {
	for _, sql := range []string{
		`INSERT INTO communes (name, email, street, building_number, postal_code, town, country_code) VALUES
			('Gemeinde Talwil', 'schule@talwil.example.ch', 'Dorfplatz', '1', '9998', 'Talwil', 'CH'), ('Gemeinde Bergwil', '', 'Schulstrasse', '4', '9997', 'Bergwil', 'CH')`,
		`WITH there AS (SELECT DISTINCT s.student_id, s.last_name, s.first_name FROM students s JOIN student_enrollments e USING (student_id) WHERE upper(e.active_period) IS NULL OR upper(e.active_period) > $1::date),
			n AS (SELECT student_id, row_number() OVER (ORDER BY last_name DESC, first_name DESC, student_id) AS place FROM there)
		INSERT INTO student_communes (student_id, commune_id) SELECT n.student_id, c.commune_id FROM n JOIN communes c ON c.name = CASE WHEN n.place % 3 = 0 THEN 'Gemeinde Bergwil' ELSE 'Gemeinde Talwil' END
		WHERE n.place > 1`,
		`UPDATE commune_settings SET prepare_month = 9, prepare_day = 1, since = $1::date - 365, row_version = row_version + 1`,
		`INSERT INTO commune_preparations (academic_year_id, prepared_on) SELECT academic_year_id, $1::date FROM released_years WHERE period @> $1::date`,
	} {
		args := []any{command.ISO(command.Today(now))}
		if strings.HasPrefix(sql, "INSERT INTO communes") {
			args = nil
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
	}
	return nil
}

// demoSignature draws a line that looks written and is nobody's signature; another swing makes another one.
func demoSignature(swing float64) []byte {
	img := image.NewGray(image.Rect(0, 0, 480, 140))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for t := 0.0; t < 1; t += 0.0004 {
		x, y := 30+400*t+18*math.Sin(38*t), 75-10*t+(42-26*t)*math.Sin(swing*t)*math.Cos(7*t)
		for dx := range 4 {
			for dy := range 3 {
				img.SetGray(int(x)+dx, int(y)+dy, color.Gray{Y: 0x20})
			}
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, img) // into memory
	return out.Bytes()
}
