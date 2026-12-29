package covers

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
)

// TeamEventType is the live event of a change of the view *Team*, without any detail.
const TeamEventType = "schulkern.epochs.v1.TeamDayChanged"

// KindSubstitute is the notice about an entry of the view *Team* (PROFILES §3, *Changes and who is informed*), about the reader's own account:
// Params.Subject the title, "" for a coaching, Before the day and the time as "2027-01-11|10:25–11:10"; After EnteredIn to whoever stands in, EnteredOut to
// whoever does not any more. It names neither a reason nor a child, nor whom she stands in for.
const KindSubstitute = "epochs.substitute"

// What a notice of KindSubstitute says (Params.After).
const (
	EnteredIn  = "in"
	EnteredOut = "out"
)

// Entry is a lesson of a day at which somebody stands in by an entry of the view *Team* (daysheet.SaveSubstitute). Title is "" for a coaching.
type Entry struct {
	Title        string
	Day          time.Time
	Starts, Ends string
}

// Tell writes the notice about the entry to whoever stands in; person may be somebody without a login, who hears nothing.
func (e Entry) Tell(ctx context.Context, db catalog.DB, b *notify.Batch, after, person string) error {
	users, err := all(ctx, db, pgx.RowTo[string], `SELECT user_id::text FROM users WHERE user_id = $1::uuid`, person)
	if err != nil || len(users) == 0 {
		return err
	}
	_, err = b.Add(ctx, db, notify.Notice{Kind: KindSubstitute, SubjectKind: notify.SubjectAccount, SubjectID: person,
		Params: notify.Params{Subject: e.Title, Before: command.ISO(e.Day) + "|" + e.Starts + "–" + e.Ends, After: after}}, users...)
	return err
}
