package seed

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// clearDocuments takes back what visitors made of the kinds of documents: the start template of the migration stands again. What the kinds hold
// goes before.
func clearDocuments(ctx context.Context, tx pgx.Tx, now time.Time) error {
	for _, store := range []documents.Store{documents.Children, documents.Team} {
		if err := store.ClearAll(ctx, tx, now); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `SELECT notice_sha256 FROM document_kinds WHERE notice_sha256 IS NOT NULL`)
	if err != nil {
		return err
	}
	files, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, sql := range []string{`DELETE FROM document_kinds`, `INSERT INTO document_kinds (about, name, required, frequency, every_years, archive, bin, office, kept_years) VALUES
		('CHILD', 'Vertrag', true, 'ONCE', NULL, true, false, 'CHECKS', 10), ('CHILD', 'Zahnarztbestätigung', true, 'YEARLY', NULL, false, true, 'CHECKS', 1),
		('TEAM', 'Arbeitsvertrag', true, 'ONCE', NULL, true, false, 'NONE', 10), ('TEAM', 'Diplome', false, 'ONCE', NULL, false, true, 'NONE', 1),
		('TEAM', 'Strafregisterauszug', true, 'ONCE', NULL, true, false, 'NONE', 1), ('TEAM', 'Erste-Hilfe-Diplom', true, 'YEARS', 5, false, true, 'NONE', 1)`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return blob.MarkUnused(ctx, tx, now, files)
}

// demoDocuments are the invented documents: who has which kind, whether it waits to be checked, or why it is not needed.
var demoDocuments = []struct {
	first, last, kind string
	waits             bool
	excused           string
}{
	{first: "Leo", last: "Keller", kind: "Vertrag"},
	{first: "Norah", last: "Keller", kind: "Vertrag"},
	{first: "Norah", last: "Keller", kind: "Zahnarztbestätigung", waits: true},
	{first: "Leo", last: "Keller", kind: "Lernvereinbarung"},
	{first: "Lara", last: "Wenger", kind: "Vertrag"},
	{first: "Lara", last: "Wenger", kind: "Zahnarztbestätigung", excused: "Die Untersuchung war im Sommer in der alten Gemeinde."},
}

// demoTeamDocuments are the same for the team: a certificate that runs out soon, one that waits for the school leadership, and what is missing.
var demoTeamDocuments = []struct {
	who   Person
	kind  string
	years int // how long ago it was issued
	waits bool
}{
	{who: Lukas, kind: "Arbeitsvertrag"},
	{who: Lukas, kind: "Strafregisterauszug", waits: true},
	{who: Lukas, kind: "Erste-Hilfe-Diplom", years: 5},
	{who: Andrea, kind: "Arbeitsvertrag"},
	{who: Andrea, kind: "Diplome"},
}

// WriteDemoDocuments gives a demo that Reset has just restored documents to try (slices 9B.47, 9B.48): a family has one to send, one waits for the office, one is not
// needed, the coach reads one, and a teacher has her own for the school leadership. Without keys nothing can be sealed, so there are only the kinds.
func WriteDemoDocuments(ctx context.Context, conn *pgx.Conn, blobs *blob.Store, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		today := command.Today(now)
		for _, sql := range []string{
			`UPDATE document_kinds SET notice_text = 'Bitte schickt uns die Bestätigung der jährlichen Zahnkontrolle.', send_on = $1::date - 14, sent_at = $2, hinted_on = $1::date - 14,
			    due_on = $1::date + 21, remind_days = 14, reminded_on = $1 WHERE name = 'Zahnarztbestätigung'`,
			`INSERT INTO document_kinds (name, required, coach_reads, warn_days) SELECT 'Lernvereinbarung', false, true, 60 WHERE $1::date IS NOT NULL AND $2::timestamptz IS NOT NULL
			    ON CONFLICT DO NOTHING`} {
			if _, err := tx.Exec(ctx, sql, today, now.AddDate(0, 0, -14)); err != nil {
				return err
			}
		}
		if keys == nil || keys.Version() == 0 {
			return nil
		}
		var office string
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM demo_personas WHERE persona = $1`, Andrea.Persona).Scan(&office); err != nil {
			return err
		}
		for _, x := range demoDocuments {
			var id, kind, guardian string
			if err := tx.QueryRow(ctx, `
				SELECT s.student_id::text, k.kind_id::text, coalesce((SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
				       WHERE sg.student_id = s.student_id AND sg.custody AND g.user_id IS NOT NULL ORDER BY g.guardian_id LIMIT 1), $4)
				FROM students s, document_kinds k WHERE s.first_name = $1 AND s.last_name = $2 AND k.name = $3`, x.first, x.last, x.kind, office).Scan(&id, &kind, &guardian); err != nil {
				return fmt.Errorf("%s %s: %w", x.first, x.last, err)
			}
			if x.excused != "" {
				if err := papers.Excuse(ctx, tx, keys, now, office, id, kind, x.excused); err != nil {
					return err
				}
				continue
			}
			file, err := documents.Children.Take(ctx, tx, now, blobs, keys, id, x.kind+" "+x.first+".pdf", bytes.NewReader(demoPaper(x.kind, x.first+" "+x.last)))
			if err != nil {
				return err
			}
			defer file.Discard()
			by := office
			if x.waits {
				by = guardian
			}
			if _, err := file.File(ctx, tx, now, papers.Shelf, by, x.waits, documents.Filed{KindID: kind, Day: today}); err != nil {
				return err
			}
		}
		for _, x := range demoTeamDocuments {
			var id, name, kind string
			if err := tx.QueryRow(ctx, `SELECT u.user_id::text, u.first_name || ' ' || u.last_name, k.kind_id::text FROM demo_personas JOIN users u USING (user_id), document_kinds k
				WHERE persona = $1 AND k.name = $2 AND k.about = 'TEAM'`, x.who.Persona, x.kind).Scan(&id, &name, &kind); err != nil {
				return fmt.Errorf("%s: %w", x.kind, err)
			}
			file, err := documents.Team.Take(ctx, tx, now, blobs, keys, id, x.kind+".pdf", bytes.NewReader(demoPaper(x.kind, name)))
			if err != nil {
				return err
			}
			defer file.Discard()
			issued := today
			if x.years > 0 {
				issued = today.AddDate(-x.years, 0, 30)
			}
			if _, err := file.File(ctx, tx, now, papers.Shelf, id, x.waits, documents.Filed{KindID: kind, Day: issued}); err != nil {
				return err
			}
		}
		return nil
	})
}

// demoPaper is an invented document.
func demoPaper(lines ...string) []byte {
	page := pdf.NewPage()
	y := pdf.PageHeight - 2*pdf.Margin
	for i, line := range append(lines, "Beispiel für die Demo. Alle Angaben sind erfunden.") {
		page.TextIn(i == 0, 12, pdf.Margin, y, pdf.PageWidth-2*pdf.Margin, line)
		y -= 24
	}
	return pdf.Compose([]*pdf.Page{page})
}
