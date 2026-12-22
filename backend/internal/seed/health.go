package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/diet"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
)

// Health is the invented health data of UJ-06: Leo's is what Mirjam enters in S1 and what the later steps start with; Nora has a note with
// consent from the beginning.
var Health = struct {
	MirjamPhone         string // E.164, a number nobody has
	Hint, Note          string // Leo's
	NoraNote            string
	RuthName, RuthIs    string
	RuthPhone, RuthE164 string
	// Operator is where the alarms of the test build go.
	Operator string
}{
	MirjamPhone: "+41790001122", Hint: "EpiPen im Rucksack", Note: "Kinderallergologe, jährliche Kontrolle", NoraNote: "Heuschnupfen",
	RuthName: "Ruth Keller", RuthIs: "Grossmutter", RuthPhone: "044 000 33 44", RuthE164: "+41440003344",
	Operator: "betrieb@demo.schulkern.test",
}

// WriteHealth writes the start of UJ-06 into a database that Fill has filled: Mirjam's number, Nora's note with Mirjam's consent, and nothing about Leo.
// With lost, Leo has the entries of S1, sealed with that key. The consents are three days old; the access log starts empty, because nobody accessed
// anything through the app.
func WriteHealth(ctx context.Context, tx pgx.Tx, keys, lost *crypto.Keys, now time.Time) error {
	given := now.AddDate(0, 0, -3)
	if _, err := tx.Exec(ctx, `
		INSERT INTO guardian_phones (guardian_id, kind, number) SELECT g.guardian_id, 'MOBILE', $1 FROM guardians g JOIN users u USING (user_id)
		WHERE u.first_name = $2 AND u.last_name = $3 ON CONFLICT DO NOTHING`, Health.MirjamPhone, Mirjam.FirstName, Mirjam.LastName); err != nil {
		return err
	}
	id := func(first string) (id string, err error) {
		err = tx.QueryRow(ctx, `SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = 'Keller'`, first).Scan(&id)
		return id, err
	}
	leo, err := id("Leo")
	if err != nil {
		return fmt.Errorf("Leo: %w", err)
	}
	nora, err := id("Norah")
	if err != nil {
		return fmt.Errorf("Nora: %w", err)
	}
	// The roster gives Leo his tag with a consent, for the kitchen; UJ-06 starts without both.
	if err := diet.Clear(ctx, tx, leo); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM consents WHERE student_id = $1::uuid`, leo); err != nil {
		return err
	}
	var mirjam string
	if err := tx.QueryRow(ctx, `SELECT user_id::text FROM users WHERE first_name = $1 AND last_name = $2`, Mirjam.FirstName, Mirjam.LastName).Scan(&mirjam); err != nil {
		return err
	}
	if err := health.Set(ctx, tx, keys, given, nora, mirjam, "", Health.NoraNote); err != nil {
		return err
	}
	if lost == nil {
		return nil
	}
	if err := diet.Set(ctx, tx, given, leo, diet.Tag{Allergen: diet.Peanuts, LifeThreatening: true}); err != nil {
		return err
	}
	return health.Set(ctx, tx, lost, given, leo, mirjam, Health.Hint, Health.Note)
}
