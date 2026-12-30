package yearreport

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices to whoever writes (YEAR-REPORT §5; slice 6B.7): a number and a day, never a child and never a text. Each one is about the
// reader's own work, so its subject is her account.

// pathOpen is the page *Noch offen*.
const pathOpen = "/year-reports/open"

// untilWords is the day of a notice, ", bis 31.05.2027"; "" for none.
func untilWords(l i18n.Locale, day string) string {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return i18n.T(l, i18n.NoticeYearReportUntil, map[string]string{"date": at.Format("02.01.2006")})
}

// ownWork renders a notice about the reader's own work: the text, and the one for a single thing.
func ownWork(link string, one, many i18n.Key) notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		key := many
		if v.Params.Before == "1" {
			key = one
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearReport, nil), Link: link,
			What: i18n.T(l, key, map[string]string{"name": v.Params.Subject, "n": v.Params.Before, "until": untilWords(l, v.Params.After)})}
	}}
}

// tellOwn adds a notice about her own work for each person.
func tellOwn(ctx context.Context, tx pgx.Tx, batch *notify.Batch, kind string, params notify.Params, who []person) error {
	for _, p := range who {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: p.id, Params: params}, p.id); err != nil {
			return err
		}
	}
	return nil
}
