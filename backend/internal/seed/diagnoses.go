package seed

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// clearDiagnoses takes back the settings a visitor changed and forgets every document, before the children go: a file whose row went with its child would stay.
func clearDiagnoses(ctx context.Context, tx pgx.Tx, now time.Time) error {
	if err := documents.ClearAll(ctx, tx, now); err != nil {
		return err
	}
	for _, sql := range []string{`DELETE FROM student_diagnoses`, `UPDATE diagnosis_settings SET retention_years = NULL, row_version = row_version + 1`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM consents WHERE purpose = $1`, string(consent.DiagnosisTeam))
	return err
}

// demoDiagnosis is what the demo knows about a child: her text, whether her documents have been handed in, whether her guardian agrees that the team reads
// it, and what stands on the invented report, "" for none.
type demoDiagnosis struct {
	first, last, text string
	handedIn, agree   bool
	report            string
	// waits: a guardian sent the report, and the office has not looked at it yet.
	waits bool
}

var demoDiagnoses = []demoDiagnosis{
	{first: "Leo", last: "Keller", text: "Legasthenie, Abklärung im Mai.\nMehr Zeit bei Lernkontrollen, Texte vorlesen lassen.", handedIn: true, agree: true, report: "Legasthenie, Abklärung im Mai"},
	{first: "Lara", last: "Wenger", text: "ADHS, Bericht folgt.\nPlatz vorne, kurze Pausen helfen.", agree: true},
	{first: "Mael", last: "Wyss", text: "Dyskalkulie, Abklärung im Herbst.\nTaschenrechner erlaubt."},
	{first: "Norah", last: "Keller", report: "Abklärung Logopädie", waits: true},
}

// WriteDemoDiagnoses gives a demo that Reset has just restored invented diagnoses, so the pages of slice 9B.17 can be tried: children with and without the
// consent of a guardian, a document the office has checked and one that waits. Without keys (a demo whose
// reset job has none) nothing can be sealed, so there is none.
func WriteDemoDiagnoses(ctx context.Context, conn *pgx.Conn, blobs *blob.Store, keys *crypto.Keys, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := clearDiagnoses(ctx, tx, now); err != nil || keys == nil || keys.Version() == 0 {
			return err
		}
		var office string
		if err := tx.QueryRow(ctx, `SELECT user_id::text FROM demo_personas WHERE persona = $1`, Andrea.Persona).Scan(&office); err != nil {
			return err
		}
		for _, x := range demoDiagnoses {
			var id, guardian string
			if err := tx.QueryRow(ctx, `
				SELECT s.student_id::text, coalesce((SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
				       WHERE sg.student_id = s.student_id AND sg.custody AND g.user_id IS NOT NULL ORDER BY g.guardian_id LIMIT 1), '')
				FROM students s WHERE s.first_name = $1 AND s.last_name = $2`, x.first, x.last).Scan(&id, &guardian); err != nil {
				return fmt.Errorf("%s %s: %w", x.first, x.last, err)
			}
			if x.text != "" {
				if err := health.SetDiagnosis(ctx, tx, keys, now, id, office, x.text, x.handedIn); err != nil {
					return err
				}
			}
			if x.agree && guardian != "" {
				if err := consent.Give(ctx, tx, now, id, consent.DiagnosisTeam, guardian); err != nil {
					return err
				}
			}
			if x.report == "" {
				continue
			}
			file, err := documents.Take(ctx, tx, now, blobs, keys, id, "Bericht "+x.first+".pdf", bytes.NewReader(demoReport(x)))
			if err != nil {
				return err
			}
			defer file.Discard()
			d, err := file.Save(ctx, tx, now, health.ShelfDiagnoses, guardian, true)
			if err != nil {
				return err
			}
			if !x.waits {
				if _, err := documents.Check(ctx, tx, now, d, office); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// demoReport is the invented report about a child.
func demoReport(x demoDiagnosis) []byte {
	page := pdf.NewPage()
	y := pdf.PageHeight - 2*pdf.Margin
	for i, line := range []string{"Bericht über " + x.first + " " + x.last, x.report, "Beispiel für die Demo. Alle Angaben sind erfunden."} {
		page.TextIn(i == 0, 12, pdf.Margin, y, pdf.PageWidth-2*pdf.Margin, line)
		y -= 24
	}
	return pdf.Compose([]*pdf.Page{page})
}
