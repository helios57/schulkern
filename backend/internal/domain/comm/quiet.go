package comm

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The quiet hours of the teachers (REQ-CUST-COMM-004): a message waits until they end. The school sets them, and a teacher may choose her own.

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

const quietColumns = `coalesce(to_char(starts_at, 'HH24:MI'), ''), coalesce(to_char(ends_at, 'HH24:MI'), ''), weekend`

// quietOf reads the quiet hours of teachers by account: their own, else those of the school.
func quietOf(ctx context.Context, db querier, teachers []string) (map[string]quiet, error) {
	rows, err := db.Query(ctx, `
		SELECT u::text, `+quietColumns+` FROM unnest($1::uuid[]) u
		JOIN quiet_hours q ON q.user_id = u OR (q.user_id IS NULL AND NOT EXISTS (SELECT 1 FROM quiet_hours own WHERE own.user_id = u))`, teachers)
	if err != nil {
		return nil, err
	}
	out := map[string]quiet{}
	var id string
	var q quiet
	_, err = pgx.ForEachRow(rows, []any{&id, &q.from, &q.until, &q.weekend}, func() error { out[id] = q; return nil })
	return out, err
}

func readSchoolQuiet(ctx context.Context, db querier) (q quiet, err error) {
	err = db.QueryRow(ctx, `SELECT `+quietColumns+` FROM quiet_hours WHERE user_id IS NULL`).Scan(&q.from, &q.until, &q.weekend)
	return q, err
}

// ownQuiet reads the quiet hours a teacher chose herself, with their version; nil while those of the school hold for her.
func ownQuiet(ctx context.Context, db querier, userID string) (*quiet, int64, error) {
	var q quiet
	var version int64
	err := db.QueryRow(ctx, `SELECT `+quietColumns+`, row_version FROM quiet_hours WHERE user_id = $1::uuid`, userID).Scan(&q.from, &q.until, &q.weekend, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	return &q, version, err
}

// saveQuiet stores the quiet hours of a teacher, or of the school ("").
func saveQuiet(ctx context.Context, tx pgx.Tx, userID string, q quiet) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO quiet_hours (user_id, starts_at, ends_at, weekend) VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::time, NULLIF($3, '')::time, $4)
		ON CONFLICT (user_id) DO UPDATE SET starts_at = EXCLUDED.starts_at, ends_at = EXCLUDED.ends_at, weekend = EXCLUDED.weekend, row_version = EXCLUDED.row_version`,
		userID, q.from, q.until, q.weekend)
	return err
}

// KindQuietHours tells a teacher without quiet hours of her own that the school changed its (Before and After as quiet.text writes them).
const KindQuietHours = "comm.quiet_hours"

// schoolQuiet stores the quiet hours of the school and tells the teachers they hold for.
func schoolQuiet(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, old, next quiet) error {
	if old == next {
		return nil
	}
	if err := saveQuiet(ctx, tx, "", next); err != nil {
		return err
	}
	teachers, err := column(ctx, tx, `
		SELECT user_id::text FROM users u WHERE u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $2) & $1 <> 0 AND NOT EXISTS (SELECT 1 FROM quiet_hours q WHERE q.user_id = u.user_id)
		ORDER BY 1`, int32(authz.RoleTeacher), now)
	if err != nil {
		return err
	}
	batch := notify.NewBatch(p.UserID, now)
	for _, id := range teachers {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindQuietHours, SubjectKind: notify.SubjectAccount, SubjectID: id,
			Params: notify.Params{Before: old.text(), After: next.text()}}, id); err != nil {
			return err
		}
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	return announce(ctx, tx, now, audit.SchoolID, &commv1.MessagesChanged{}, teachers)
}

func quietHours(ctx context.Context, tx pgx.Tx, userID string, out *commv1.GetQuietHoursResponse) error {
	school, err := readSchoolQuiet(ctx, tx)
	if err != nil {
		return err
	}
	own, version, err := ownQuiet(ctx, tx, userID)
	out.School, out.Version = school.wire(), version
	if own != nil {
		out.Own = own.wire()
	}
	return err
}

// GetQuietHours reads the quiet hours that hold for the caller.
func (s MessageService) GetQuietHours(ctx context.Context, _ *commv1.GetQuietHoursRequest) (*commv1.GetQuietHoursResponse, error) {
	out := &commv1.GetQuietHoursResponse{}
	return out, s.read(ctx, "reading the quiet hours", func(tx pgx.Tx, p session.Principal, _ time.Time) error {
		return quietHours(ctx, tx, p.UserID, out)
	})
}

// SetQuietHours stores the caller's own quiet hours, or forgets them.
func (s MessageService) SetQuietHours(ctx context.Context, req *commv1.SetQuietHoursRequest) (*commv1.SetQuietHoursResponse, error) {
	out := &commv1.SetQuietHoursResponse{QuietHours: &commv1.GetQuietHoursResponse{}}
	again := func(tx pgx.Tx, p session.Principal, _ time.Time) error {
		out.QuietHours = &commv1.GetQuietHoursResponse{}
		return quietHours(ctx, tx, p.UserID, out.QuietHours)
	}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SetQuietHours", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		var next *quiet
		if req.GetOwn() != nil {
			q, err := parseQuiet(req.GetOwn())
			if err != nil {
				return err
			}
			next = &q
		}
		// Her account's row holds a second tab back, also while she has no quiet hours of her own.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE user_id = $1::uuid FOR NO KEY UPDATE`, p.UserID); err != nil {
			return err
		}
		old, version, err := ownQuiet(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if version != req.GetVersion() {
			return errStale()
		}
		if next == nil {
			_, err = tx.Exec(ctx, `DELETE FROM quiet_hours WHERE user_id = $1::uuid`, p.UserID)
		} else {
			err = saveQuiet(ctx, tx, p.UserID, *next)
		}
		if err != nil {
			return err
		}
		stored := func(q *quiet) string {
			if q == nil {
				return "school"
			}
			return "own " + q.text()
		}
		if stored(old) != stored(next) {
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
				SubjectKind: audit.KindStaff, SubjectID: p.UserID, Field: "quiet_hours", Before: stored(old), After: stored(next)}); err != nil {
				return err
			}
		}
		return again(tx, p, now)
	}, again)
}
