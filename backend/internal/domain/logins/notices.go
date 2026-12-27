package logins

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// KindChanged goes to a child with an account and to her guardians with custody when a stored login changed or was emptied (PROFILES §3, *Changes
// and who is informed*; subject the student; Params.Subject the name of the service). It never holds a value, and its email names neither the child
// nor the service. A first entry tells nobody: the school hands out the slip.
const KindChanged = "logins.changed"

func tellChanged(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, service string, who []string) error {
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindChanged, SubjectKind: notify.SubjectStudent, SubjectID: studentID, Params: notify.Params{Subject: service}}, who...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}
