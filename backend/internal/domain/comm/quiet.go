package comm

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The quiet hours of the teachers (REQ-CUST-COMM-004): a message waits until they end. The school sets them for all.

// quiet are quiet hours: from a time of the day until another one, on the next day when that is earlier, and the whole weekend.
type quiet struct {
	from, until string // "17:30"; both empty: none at night
	weekend     bool
}

// minutes is a time of the day such as "17:30" in minutes.
func minutes(s string) int {
	t, _ := time.Parse("15:04", s) // checked when it was saved
	return t.Hour()*60 + t.Minute()
}

// ends is when a message written at the instant arrives: at once, or when the quiet hours that hold then are over. It is the wall clock of the
// school that counts, also on the days when the clocks change.
func (q quiet) ends(at time.Time) time.Time {
	z := at.In(clock.Zurich)
	on := func(days, minute int) time.Time {
		return time.Date(z.Year(), z.Month(), z.Day()+days, minute/60, minute%60, 0, 0, clock.Zurich)
	}
	// One night may end in the weekend, and the weekend in a night: a few steps lead out of all.
	for range 5 {
		next, minute := z, z.Hour()*60+z.Minute()
		from, until := minutes(q.from), minutes(q.until)
		switch {
		case q.weekend && z.Weekday() == time.Saturday:
			next = on(2, 0)
		case q.weekend && z.Weekday() == time.Sunday:
			next = on(1, 0)
		case q.from == "":
		case from > until && minute >= from:
			next = on(1, until)
		case minute < until && (from > until || minute >= from):
			next = on(0, until)
		}
		if !next.After(z) {
			break
		}
		z = next
	}
	return z
}

func (q quiet) wire() *commv1.QuietHours {
	return &commv1.QuietHours{From: q.from, Until: q.until, Weekend: q.weekend}
}

// text is the quiet hours as the audit trail and the notices store them: "17:30-07:30 weekend".
func (q quiet) text() string {
	out := []string{}
	if q.from != "" {
		out = append(out, q.from+"-"+q.until)
	}
	if q.weekend {
		out = append(out, "weekend")
	}
	return strings.Join(out, " ")
}

// readQuiet writes stored quiet hours in the reader's language: "Mo–Fr 17:30–07:30 und das ganze Wochenende".
func readQuiet(l i18n.Locale, stored string) string {
	hours, weekend := strings.CutSuffix(stored, "weekend")
	hours = strings.ReplaceAll(strings.TrimSpace(hours), "-", "–")
	text := i18n.QuietNone
	switch {
	case hours != "" && weekend:
		text = i18n.QuietBoth
	case hours != "":
		text = i18n.QuietNights
	case weekend:
		text = i18n.QuietWeekend
	}
	return i18n.T(l, text, map[string]string{"hours": hours})
}

func parseQuiet(in *commv1.QuietHours) (quiet, error) {
	q := quiet{from: in.GetFrom(), until: in.GetUntil(), weekend: in.GetWeekend()}
	none := q.from == "" && q.until == ""
	if in == nil || (!none && (!isClock(q.from) || !isClock(q.until) || q.from == q.until)) {
		return q, invalid("quiet_hours")
	}
	return q, nil
}

// schoolQuiet reads the quiet hours of the school.
func schoolQuiet(ctx context.Context, db querier) (q quiet, err error) {
	err = db.QueryRow(ctx, `SELECT `+quietColumns+` FROM comm_settings`).Scan(&q.from, &q.until, &q.weekend)
	return q, err
}

const quietColumns = `coalesce(to_char(quiet_from, 'HH24:MI'), ''), coalesce(to_char(quiet_until, 'HH24:MI'), ''), quiet_weekend`

// KindQuietHours tells the teachers that the school changed the quiet hours (Before and After as quiet.text writes them).
const KindQuietHours = "comm.quiet_hours"

// tellQuiet tells the teachers of other quiet hours.
func tellQuiet(ctx context.Context, tx pgx.Tx, now time.Time, actor string, old, next quiet) error {
	if old == next {
		return nil
	}
	teachers, err := column(ctx, tx, `SELECT user_id::text FROM users WHERE status = 'ACTIVE' AND roles_at(user_id, roles, $2) & $1 <> 0 ORDER BY 1`, int32(authz.RoleTeacher), now)
	if err != nil {
		return err
	}
	batch := notify.NewBatch(actor, now)
	for _, id := range teachers {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindQuietHours, SubjectKind: notify.SubjectAccount, SubjectID: id,
			Params: notify.Params{Before: old.text(), After: next.text()}}, id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}
