package onsite

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
)

// Who is told (PROFILES §3, *Changes and who is informed*): a person of her week, with its first day, and of a day or an absence that the office
// entered for her; the secretary and every school admin of what she enters herself. Nobody is told a reason, because none is taken.

// tell writes one notice to each account; it is about the reader's own account, so only she reads it.
func tell(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, kind string, params notify.Params, users ...string) error {
	batch := notify.NewBatch(p.UserID, now)
	for _, id := range users {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: id, Params: params}, id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// offices are the accounts of the secretary and of every school admin.
func offices(ctx context.Context, tx pgx.Tx, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status <> 'LOCKED' ORDER BY user_id`, int32(authz.Office), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// tellPlan tells the person that a week of hers holds from a day on, or that she is in no plan any more.
func tellPlan(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, who Person, from time.Time, ends bool) error {
	if !who.Login() {
		return nil
	}
	params := notify.Params{From: from.Format("02.01.2006")}
	if ends {
		params.After = "ended"
	}
	return tell(ctx, tx, p, now, notify.KindStaffPlan, params, who.ID)
}

// about are the readers of a change of a day or an absence, and the name for the office, "" for the person herself.
func about(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, who Person) (string, []string, error) {
	if p.UserID == who.ID {
		ids, err := offices(ctx, tx, now)
		return who.First + " " + who.Last, ids, err
	}
	if !who.Login() {
		return "", nil, nil
	}
	return "", []string{who.ID}, nil
}

// How a part of a day differs.
const (
	asPlanned = "planned"
	nowhere   = "nowhere"
	elsewhere = "place"
)

type dayChange struct {
	day    time.Time
	part   settings.Part
	what   string
	siteID string
}

// tellDay tells of one part of a day: "2027-01-12|3|place|Spielhausen".
func tellDay(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, who Person, c dayChange) error {
	name, users, err := about(ctx, tx, p, now, who)
	if err != nil || len(users) == 0 {
		return err
	}
	var site string
	if c.siteID != "" {
		if err := tx.QueryRow(ctx, `SELECT name FROM sites WHERE site_id = $1::uuid`, c.siteID).Scan(&site); err != nil {
			return err
		}
	}
	return tell(ctx, tx, p, now, notify.KindStaffDay, notify.Params{Subject: name, Before: c.day.Format(time.DateOnly) + "|" + strconv.Itoa(int(c.part)),
		After: c.what, Message: site}, users...)
}

// tellAway tells of an absence: before and after as "2027-01-13|2027-01-15|111", "" for a new and for a removed one.
func tellAway(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, who Person, was, is *absence) error {
	name, users, err := about(ctx, tx, p, now, who)
	if err != nil {
		return err
	}
	days := func(a *absence) string {
		if a == nil {
			return ""
		}
		return a.first.Format(time.DateOnly) + "|" + a.last.Format(time.DateOnly) + "|" + a.parts
	}
	return tell(ctx, tx, p, now, notify.KindStaffAway, notify.Params{Subject: name, Before: days(was), After: days(is)}, users...)
}
