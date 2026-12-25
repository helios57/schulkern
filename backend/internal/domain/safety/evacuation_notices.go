package safety

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindAlarm is a notice about an alarm at the assembly point, which nobody mutes; the related record is the alarm. Params.Subject says what happened, Before
// is the alarm as "DRILL|14:05|12.01.2027|Lernwil", After the children, adults and visitors who are missing as "1|0|0", "" for a reader who reads no
// number, "?" where nobody knows who is in the house.
const KindAlarm = Name + ".alarm"

// What happened to an alarm.
const (
	alarmStarted  = "started"
	alarmTurned   = "turned"
	alarmEnded    = "ended"
	alarmOpen     = "open"
	alarmNotEnded = "not_ended"
)

// tellAlarm tells whoever has to know (PROFILES §3, *Changes and who is informed*): a start, a drill that became an emergency and the end those who were
// told of the alarm; that nobody has ended it whoever started it and every school admin; that it was closed without an end the school admins.
func tellAlarm(ctx context.Context, tx pgx.Tx, now time.Time, actor string, a *alarm, what string) error {
	who := `SELECT user_id FROM evacuation_told WHERE event_id = $1::uuid`
	admins := `SELECT user_id FROM users WHERE roles_at(user_id, roles, $2) & $3 <> 0`
	switch what {
	case alarmOpen:
		who = admins + ` UNION SELECT user_id FROM evacuation_starts WHERE event_id = $1::uuid`
	case alarmNotEnded:
		who = admins
	}
	rows, err := tx.Query(ctx, `SELECT u.user_id::text FROM users u JOIN (`+who+`) w USING (user_id) WHERE u.status = 'ACTIVE' AND $1::uuid IS NOT NULL AND $2::timestamptz IS NOT NULL AND $3::int IS NOT NULL ORDER BY 1`,
		a.id, now, int32(authz.RoleSchoolAdmin))
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	blind, err := onsite.ReadersWithoutNumbers(ctx, tx, command.Today(now), a.siteID, users)
	if err != nil {
		return err
	}
	// Whoever may not know of a missing child reads the numbers without her.
	kept := map[string]int{}
	if len(a.missed) > 0 {
		rows, err := tx.Query(ctx, `SELECT u::text, count(*) FROM unnest($1::uuid[]) u, unnest($2::uuid[]) s WHERE pickup_restricted(s, u, daterange($3::date, NULL)) GROUP BY u`, users, a.missed, command.Today(now))
		if err != nil {
			return err
		}
		var id string
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { kept[id] = n; return nil }); err != nil {
			return err
		}
	}
	params := notify.Params{Subject: what, Before: strings.Join([]string{a.kind, clockOf(a.started), a.day.Format("02.01.2006"), a.site}, "|")}
	batch := notify.NewBatch(actor, now)
	for _, id := range users {
		params.After = ""
		if a.ended != nil && !blind[id] {
			params.After = strings.Join([]string{strconv.Itoa(a.total.children - kept[id]), strconv.Itoa(a.total.adults), strconv.Itoa(a.total.visits)}, "|")
			if a.unknown && a.total.missing() == kept[id] {
				params.After = "?"
			}
		}
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindAlarm, SubjectKind: notify.SubjectAccount, SubjectID: id, RelatedID: a.id, Params: params}, id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// alarmPath is the page of an alarm.
func alarmPath(id string) string { return "/attendance/assembly/" + id }

// renderAlarm: "Ernstfall in Lernwil seit 14:05", "Übung in Lernwil beendet, 1 Kind fehlt".
func renderAlarm(l i18n.Locale, v notify.View) notify.Text {
	t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicAlarm, nil), Link: notify.NotificationsPath}
	if v.Reader.Roles&onsite.Counters != 0 {
		t.Link = alarmPath(v.RelatedID)
	}
	f := strings.SplitN(v.Params.Before, "|", 4)
	if len(f) != 4 {
		return t
	}
	args := map[string]string{"kind": i18n.T(l, i18n.AlarmDrill, nil), "time": f[1], "date": f[2], "site": f[3], "missing": missingText(l, v.Params.After)}
	if f[0] == emergency {
		args["kind"] = i18n.T(l, i18n.AlarmEmergency, nil)
	}
	args["what"] = args["kind"]
	if f[3] != "" {
		args["what"] = i18n.T(l, i18n.AlarmAt, args)
	}
	key := map[string]i18n.Key{alarmStarted: i18n.NoticeAlarmStarted, alarmTurned: i18n.NoticeAlarmTurned, alarmOpen: i18n.NoticeAlarmOpen, alarmNotEnded: i18n.NoticeAlarmNotEnded,
		alarmEnded: i18n.NoticeAlarmEnded}[v.Params.Subject]
	switch {
	case v.Params.Subject == alarmEnded && v.Params.After == "0|0|0":
		key = i18n.NoticeAlarmAllThere
	case v.Params.Subject == alarmEnded && args["missing"] != "":
		key = i18n.NoticeAlarmMissing
	case v.Params.Subject == alarmNotEnded && args["missing"] != "":
		key = i18n.NoticeAlarmStillOpen
	}
	t.What = i18n.T(l, key, args)
	return t
}

// missingText writes "1|0|2" as "1 Kind und 2 Besuche"; "" for nobody and for a reader without numbers.
func missingText(l i18n.Locale, stored string) string {
	f := strings.Split(stored, "|")
	if len(f) != 3 {
		return ""
	}
	var parts []string
	n := 0
	for i, k := range [][2]i18n.Key{{i18n.AlarmChild, i18n.AlarmChildren}, {i18n.AlarmAdult, i18n.AlarmAdults}, {i18n.AlarmVisit, i18n.AlarmVisits}} {
		if f[i] == "0" {
			continue
		}
		one, _ := strconv.Atoi(f[i])
		n += one
		key := k[1]
		if one == 1 {
			key = k[0]
		}
		parts = append(parts, i18n.T(l, key, map[string]string{"n": f[i]}))
	}
	if n == 0 {
		return ""
	}
	text := strings.Join(parts, ", ")
	if m := len(parts); m > 1 {
		text = strings.Join(parts[:m-1], ", ") + " " + i18n.T(l, i18n.NoticeVisitAnd, nil) + " " + parts[m-1]
	}
	if n == 1 {
		return i18n.T(l, i18n.AlarmMissesOne, map[string]string{"who": text})
	}
	return i18n.T(l, i18n.AlarmMisses, map[string]string{"who": text})
}
