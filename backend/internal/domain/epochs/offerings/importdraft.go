package offerings

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// KindOfferingsImported is the notice that a catalog import named the reader as a teacher of drafts (slice 2E.4; one notice
// per run and teacher): related the epoch, after the number of drafts.
const KindOfferingsImported = "epochs.offerings_imported"

// ImportDraft creates a draft of the module for a catalog import, in the import's transaction: the fields are checked as
// the form checks them, the lead teacher teaches it (second too when named, with no notice of its own: the import tells
// each teacher once), the ID of the file is kept and the live event goes to the teachers and the office. p is the school
// admin who imports. Any error aborts the whole import.
func ImportDraft(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, moduleID, lead, second, source, externalID string,
	in *epochsv1.OfferingFields) (string, error) {
	if err := notArchived(ctx, tx, moduleID); err != nil {
		return "", err
	}
	f, err := check(ctx, tx, moduleID, "", in)
	if err != nil {
		return "", err
	}
	id, err := insertDraft(ctx, tx, now, moduleID, lead, f)
	if err != nil {
		return "", err
	}
	if second != "" && second != lead {
		if _, err := tx.Exec(ctx, `INSERT INTO module_offering_teachers (offering_id, user_id, lead) VALUES ($1::uuid, $2::uuid, false)`, id, second); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE module_offerings SET external_source = $2, external_id = $3 WHERE offering_id = $1::uuid`, id, source, externalID); err != nil {
		return "", err
	}
	r, err := one(ctx, tx, p, now, id)
	if err != nil {
		return "", err
	}
	return id, changed(ctx, tx, now, p.UserID, r.offering)
}

// ImportedNotices tells each teacher once how many drafts the import made for her (counts by account ID), as the office does
// for the offerings it creates and copies.
func ImportedNotices(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, epochID string, counts map[string]int) error {
	return made(ctx, tx, p, now, KindOfferingsImported, epochID, "", counts)
}
