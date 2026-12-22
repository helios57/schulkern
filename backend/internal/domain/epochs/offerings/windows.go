package offerings

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindWindowChanged is the notice that a time window the offerings use got another start or end (slice
// 2C.4; PROFILES §3, "A time window that offerings use changed"): subject the reader's own account, once
// per person; before the changed windows as "weekday start end start end" lines joined by ";". It names
// no child and no module.
const KindWindowChanged = "epochs.window_changed"

// RegisterTopics names the topic of the neutral email of the notice (*Plan geändert*).
func RegisterTopics() {
	for _, kind := range []string{KindTeacherAdded, KindTeacherRemoved, KindTeacherLead, KindTeacherSecond, KindOfferingCancelled, KindPersonalOffering, KindOfferingsCreated,
		KindOfferingsCopied, KindOfferingsImported} {
		notify.RegisterTopic(kind, i18n.NoticeTopicOfferings)
	}
	notify.RegisterTopic(KindWindowChanged, i18n.NoticeTopicPlanChanged)
	notify.RegisterTopic(KindOfferingChanged, i18n.NoticeTopicPlanChanged)
	notify.RegisterTopic(KindCancelRequested, i18n.NoticeTopicRequest)
	notify.RegisterTopic(KindCancelDecided, i18n.NoticeTopicRequest)
	notify.RegisterTopic(KindOfferingCancelledPlan, i18n.NoticeTopicPlanChanged)
}

// Effects is what the feature does when a time window in use changes (slice 2C.4; UJ-17.S27, ADR-24): it
// counts what takes the window and tells the families of the enrolled students, their coaches and the
// teachers of the offerings, in the transaction of the save. The times of the planner and of *Meine
// Woche* follow live from the settings event; no enrolment changes.
type Effects struct{}

// open names the offerings a change of a window's time concerns, over the epochs e of the offerings o: not
// cancelled, in an epoch that is not over (its last day is not before the day $1; the rule of the epoch's
// state *Abgeschlossen*). The integrity count of a window in use takes every offering instead (usage.go).
const open = `o.status <> 'CANCELLED' AND upper(e.active_period) > $1::date`

// takes adds the window of a weekday ($2) and a position ($3) to open.
const takes = open + ` AND o.weekday = $2 AND $3 BETWEEN o.first_window AND o.last_window AND o.grid_id = coalesce(nullif($4, '')::uuid, default_time_grid_id())`

// Impact counts the offerings and the students enrolled in them (a pending, requested, confirmed or
// waitlisted enrolment) for each change.
func (Effects) Impact(ctx context.Context, db settings.Querier, changes []settings.WindowChange, now time.Time) ([]settings.WindowImpact, error) {
	out := make([]settings.WindowImpact, len(changes))
	for i, c := range changes {
		out[i].WindowChange = c
		rows, err := db.Query(ctx, `
			SELECT count(DISTINCT o.offering_id)::integer,
			       count(DISTINCT en.enrolment_id) FILTER (WHERE en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED'))::integer
			FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			LEFT JOIN enrolments en ON en.offering_id = o.offering_id
			WHERE `+takes, catalog.Day(now), c.Weekday, c.Position, c.GridID)
		if err != nil {
			return nil, fmt.Errorf("offerings: counting what takes a window: %w", err)
		}
		if out[i].Offerings, out[i].Enrolments, err = scanCounts(rows); err != nil {
			return nil, err
		}
		// A self module in the window counts as one enrolment, the unit of the banner's *Einschreibungen* (slice 2D.1).
		var selfs int
		if err := db.QueryRow(ctx, `
			SELECT count(*)::integer FROM self_modules sm JOIN epochs e ON e.epoch_id = sm.epoch_id
			WHERE upper(e.active_period) > $1::date AND sm.weekday = $2 AND sm.window_position = $3 AND sm.grid_id = coalesce(nullif($4, '')::uuid, default_time_grid_id())`,
			catalog.Day(now), c.Weekday, c.Position, c.GridID).Scan(&selfs); err != nil {
			return nil, fmt.Errorf("offerings: counting the self modules of a window: %w", err)
		}
		out[i].Enrolments += selfs
	}
	return out, nil
}

func scanCounts(rows pgx.Rows) (offerings, enrolments int, err error) {
	defer rows.Close()
	if rows.Next() {
		err = rows.Scan(&offerings, &enrolments)
	}
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return 0, 0, fmt.Errorf("offerings: counting what takes a window: %w", err)
	}
	return offerings, enrolments, nil
}

// Changed tells everyone concerned, one notice each with the windows that concern her.
func (Effects) Changed(ctx context.Context, tx settings.Querier, changes []settings.WindowChange, actor, _ string, now time.Time) error {
	lines, err := Concerned(ctx, tx, changes, now)
	if err != nil {
		return err
	}
	return TellWindows(ctx, tx, changes, lines, actor, now)
}

// Concerned finds who is told about the changed windows and which of them (their index in changes) concern her.
func Concerned(ctx context.Context, tx settings.Querier, changes []settings.WindowChange, now time.Time) (map[string]map[int]bool, error) {
	today := catalog.Day(now)
	circles := map[string][]string{}   // student -> circle, read once
	lines := map[string]map[int]bool{} // recipient -> changed windows that concern her
	add := func(user string, change int) {
		if lines[user] == nil {
			lines[user] = map[int]bool{}
		}
		lines[user][change] = true
	}
	for i, c := range changes {
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT pl.student_id::text FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			JOIN enrolments en ON en.offering_id = o.offering_id AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')
			JOIN epoch_plans pl ON pl.plan_id = en.plan_id
			WHERE `+takes, today, c.Weekday, c.Position, c.GridID)
		if err != nil {
			return nil, err
		}
		students, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		// The students whose self module holds the window, in every state: her circle and coach are told too.
		rows, err = tx.Query(ctx, `
			SELECT DISTINCT sm.student_id::text FROM self_modules sm JOIN epochs e ON e.epoch_id = sm.epoch_id
			WHERE upper(e.active_period) > $1::date AND sm.weekday = $2 AND sm.window_position = $3 AND sm.grid_id = coalesce(nullif($4, '')::uuid, default_time_grid_id())`, today, c.Weekday, c.Position, c.GridID)
		if err != nil {
			return nil, err
		}
		withSelf, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		students = append(students, withSelf...)
		for _, st := range students {
			if _, ok := circles[st]; !ok {
				if circles[st], err = catalog.CircleOf(ctx, tx, today, st); err != nil {
					return nil, err
				}
			}
			for _, u := range circles[st] {
				add(u, i)
			}
		}
		rows, err = tx.Query(ctx, `
			SELECT DISTINCT t.user_id::text FROM module_offerings o JOIN epochs e ON e.epoch_id = o.epoch_id
			JOIN module_offering_teachers t ON t.offering_id = o.offering_id
			WHERE `+takes, today, c.Weekday, c.Position, c.GridID)
		if err != nil {
			return nil, err
		}
		teachers, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		for _, u := range teachers {
			add(u, i)
		}
	}
	return lines, nil
}

// TellWindows writes each person one notice with the changed windows that concern her.
func TellWindows(ctx context.Context, tx settings.Querier, changes []settings.WindowChange, lines map[string]map[int]bool, actor string, now time.Time) error {
	people := make([]string, 0, len(lines))
	for u := range lines {
		people = append(people, u)
	}
	sort.Strings(people)
	b := notify.NewBatch(actor, now)
	for _, u := range people {
		var parts []string
		for i, c := range changes {
			if lines[u][i] {
				parts = append(parts, fmt.Sprintf("%d %s %s %s %s", c.Weekday, c.OldStart, c.OldEnd, c.Start, c.End))
			}
		}
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindWindowChanged, SubjectKind: notify.SubjectAccount, SubjectID: u,
			Params: notify.Params{Before: strings.Join(parts, ";")}}, u); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// weekdays are the short names of Monday to Friday by locale.
var weekdays = map[i18n.Locale][5]string{
	i18n.DeCH: {"Mo", "Di", "Mi", "Do", "Fr"},
	i18n.FrCH: {"lu", "ma", "me", "je", "ve"},
	i18n.ItCH: {"lu", "ma", "me", "gi", "ve"},
	i18n.En:   {"Mon", "Tue", "Wed", "Thu", "Fri"},
}

// windowsText renders the changed windows of a notice: "Mo 13:30–14:30 → 13:45–14:45; Mo …".
func windowsText(l i18n.Locale, params string) string {
	names, ok := weekdays[l]
	if !ok {
		names = weekdays[i18n.DeCH]
	}
	var out []string
	for _, part := range strings.Split(params, ";") {
		var day int
		var a, b, c, d string
		if n, _ := fmt.Sscanf(part, "%d %s %s %s %s", &day, &a, &b, &c, &d); n == 5 && day >= 1 && day <= 5 {
			out = append(out, fmt.Sprintf("%s %s–%s → %s–%s", names[day-1], a, b, c, d))
		}
	}
	return strings.Join(out, "; ")
}

// WindowRenderers is the text of the notice in the notification list; it links to the week.
func WindowRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{KindWindowChanged: {Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil),
			What: i18n.T(l, i18n.NoticeWindowChanged, map[string]string{"changes": windowsText(l, v.Params.Before)}), Link: "/"}
	}}}
}
