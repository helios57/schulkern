package seed

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/familyform"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// clearFamilyForm takes back what the visitors of a demo made of the form of the families: the answers of the children, the blocks of the school and what
// each level shows.
func clearFamilyForm(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`DELETE FROM family_form_answers`, `DELETE FROM family_form_changes`, `DELETE FROM family_form_confirmations`, `DELETE FROM child_field_values`,
		`DELETE FROM family_form_levels`, `DELETE FROM family_form_blocks WHERE builtin IS NULL`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// demoTrips is a block that the demo school made itself, with a field of every kind.
var demoTrips = struct {
	title, note string
	fields      [][2]string // the name and the kind
	options     []string    // of the choice
}{
	title: "Ausflüge und Lager", note: "Damit wir Ausflüge ohne viele Rückfragen planen können.",
	fields:  [][2]string{{"Kann schwimmen", "YES_NO"}, {"Schuhgrösse", "NUMBER"}, {"Unterwegs am liebsten", "CHOICE"}, {"Was wir wissen sollten", "TEXT"}},
	options: []string{"zu Fuss", "mit dem Velo", "mit dem Zug"},
}

// WriteDemoFamilyForm gives a demo that Reset has just restored a form of the families to try (slice 9B.18): a block of the school's own, Leo's form half filled
// in by his mother, and Mael's confirmed with changes that wait for the office. Without keys nothing can be sealed, so there are no answers.
func WriteDemoFamilyForm(ctx context.Context, conn *pgx.Conn, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearFamilyForm(ctx, tx); err != nil {
			return err
		}
		var block string
		if err := tx.QueryRow(ctx, `INSERT INTO family_form_blocks (title, note, readers, place) VALUES ($1, $2, 'TEACHERS', 11) RETURNING block_id::text`, demoTrips.title, demoTrips.note).
			Scan(&block); err != nil {
			return err
		}
		field := map[string]string{} // by its kind
		for i, f := range demoTrips.fields {
			var id string
			if err := tx.QueryRow(ctx, `INSERT INTO family_form_fields (block_id, name, kind, place) VALUES ($1::uuid, $2, $3, $4) RETURNING field_id::text`, block, f[0], f[1], i+1).Scan(&id); err != nil {
				return err
			}
			field[f[1]] = "form." + id
		}
		var train, card string
		if err := tx.QueryRow(ctx, `
			WITH o AS (INSERT INTO family_form_options (field_id, name, place)
				SELECT f.field_id, x.name, x.n FROM family_form_fields f, unnest($2::text[]) WITH ORDINALITY x (name, n) WHERE f.block_id = $1::uuid AND f.kind = 'CHOICE' RETURNING option_id, name)
			SELECT (SELECT option_id::text FROM o WHERE name = $3), (SELECT option_id::text FROM family_form_options WHERE builtin = 'HALF_FARE')`,
			block, demoTrips.options, demoTrips.options[2]).Scan(&train, &card); err != nil {
			return err
		}
		if keys == nil || keys.Version() == 0 {
			return nil
		}
		text := childdata.Text
		yes := &corev1.ChildValue{Value: &corev1.ChildValue_YesNo{YesNo: true}}
		languages := func(codes ...string) *corev1.ChildValue {
			return &corev1.ChildValue{Value: &corev1.ChildValue_Codes{Codes: &corev1.ChildCodes{Codes: codes}}}
		}
		dir, log := &childdata.Directory{}, slog.New(slog.NewTextHandler(io.Discard, nil))
		dir.Add(childdata.Core(keys, &people.Hooks{}, nil)...)
		dir.Add(health.NewService(nil, nil, log, keys, nil).EmergencyList().ChildData())
		forms := familyform.NewService(nil, nil, log, keys, dir, &people.Hooks{}, nil)
		for _, x := range []struct {
			first, last string
			answers     map[string]*corev1.ChildValue
			confirmed   bool
		}{
			{"Leo", "Keller", map[string]*corev1.ChildValue{"core.languages": languages("de", "fr"), "form.travelcard": text(card), field["YES_NO"]: yes, field["NUMBER"]: text("35")}, false},
			{"Mael", "Wyss", map[string]*corev1.ChildValue{"core.languages": languages("de", "it"), "form.skills": text("Backen mit der ganzen Klasse, Holzwerkstatt zu Hause."),
				"health.important": text("Heuschnupfen von April bis Juni, Tropfen im Rucksack."), field["CHOICE"]: text(train), field["TEXT"]: text("Mael wird im Bus schnell übel.")}, true},
		} {
			var student, guardian string
			if err := tx.QueryRow(ctx, `
				SELECT s.student_id::text, (SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = s.student_id AND sg.custody
				       ORDER BY EXISTS (SELECT 1 FROM demo_personas d WHERE d.user_id = g.user_id) DESC, g.guardian_id LIMIT 1)
				FROM students s WHERE s.first_name = $1 AND s.last_name = $2`, x.first, x.last).Scan(&student, &guardian); err != nil {
				return fmt.Errorf("%s %s: %w", x.first, x.last, err)
			}
			if err := forms.Example(ctx, tx, now, guardian, student, x.answers, x.confirmed); err != nil {
				return err
			}
		}
		return nil
	})
}
