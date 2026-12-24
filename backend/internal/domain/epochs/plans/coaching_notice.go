package plans

// The notices of a coaching appointment (REQ-CUST-ACAD-054; PROFILES §3, *Changes and who is informed*): each student it adds,
// removes or moves is told (old → new, the coach's name), and her guardians with academic view where the grid's *Eltern
// benachrichtigen* is on; where it is off only the student (one without a login: nobody). A change of the note alone tells nobody.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The kinds of the coaching notices (subject the student, related the appointment; Params.Subject the coach's name, After the new
// time as "weekday|start|end|first day", Before the old time as "weekday|start|end" after a change).
const (
	KindCoachingNew     = "epochs.coaching_new"
	KindCoachingChanged = "epochs.coaching_changed"
	KindCoachingRemoved = "epochs.coaching_removed"
)

// enc is the time of an appointment in a notice: "2|11:00|12:00|2026-10-20".
func (a *appt) enc(from time.Time) string {
	return strconv.Itoa(a.weekday) + "|" + a.starts + "|" + a.ends + "|" + from.Format(time.DateOnly)
}

// sameTime tells whether two versions of an appointment have the same weekday, time, repetition, days and coach.
func (a *appt) sameTime(b *appt) bool {
	return a.weekday == b.weekday && a.starts == b.starts && a.ends == b.ends && a.repeat == b.repeat && a.first.Equal(b.first) &&
		a.last.Equal(b.last) && a.coach == b.coach
}

// recipients are the accounts told about a student: her own and, when the grid says so, her guardians who are told.
func recipients(ctx context.Context, tx interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, now time.Time, student string, guardians bool) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u FROM (
		    SELECT user_id::text AS u FROM students WHERE student_id = $1::uuid
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            WHERE $3::boolean AND sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		              AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))) x
		WHERE u IS NOT NULL ORDER BY u`, student, catalog.Day(now).Format(time.DateOnly), guardians)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// tellStudents tells the students a change adds, removes or moves (a is the appointment after the change, with no students after a
// removal; prev the one before, nil for a new one). g are the settings of the grid.
func (c *CoachingService) tellStudents(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a, prev *appt, g gridCoaching) error {
	all := slices.Clone(a.students)
	if prev != nil {
		for _, s := range prev.students {
			if !slices.Contains(all, s) {
				all = append(all, s)
			}
		}
	}
	today := catalog.Day(now)
	b := notify.NewBatch(p.UserID, now)
	for _, s := range all {
		inNew, inOld := slices.Contains(a.students, s), prev != nil && slices.Contains(prev.students, s)
		var n notify.Notice
		switch {
		case inNew && !inOld:
			n = notify.Notice{Kind: KindCoachingNew, Params: notify.Params{Subject: a.coachName, After: a.enc(a.first)}}
		case inOld && !inNew:
			day := laterDay(prev.first, today)
			if !prev.leaves.IsZero() {
				day = prev.leaves
			}
			n = notify.Notice{Kind: KindCoachingRemoved, Params: notify.Params{Subject: prev.coachName, After: prev.enc(day)}}
		case !a.sameTime(prev):
			n = notify.Notice{Kind: KindCoachingChanged, Params: notify.Params{Subject: a.coachName, Before: prev.enc(prev.first), After: a.enc(a.first)}}
		default:
			continue
		}
		to, err := recipients(ctx, tx, now, s, g.notify)
		if err != nil {
			return err
		}
		n.SubjectKind, n.SubjectID, n.RelatedID = notify.SubjectStudent, s, a.id
		if _, err := b.Add(ctx, tx, n, to...); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// laterDay is the later of two days.
func laterDay(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// RegisterCoachingTopics names the coaching notices in the neutral email: the topic of the epoch plan.
func RegisterCoachingTopics() {
	for _, k := range []string{KindCoachingNew, KindCoachingChanged, KindCoachingRemoved} {
		notify.RegisterTopic(k, i18n.NoticeTopicPlan)
	}
}

// whenText writes "Dienstag 11:00–12:00" and the first day "20.10.2026" of an encoded time.
func whenText(l i18n.Locale, enc string) (when, from string) {
	f := strings.Split(enc, "|")
	if len(f) < 3 {
		return enc, ""
	}
	when = i18n.T(l, i18n.Key("daysheet.day."+f[0]), nil) + " " + f[1] + "–" + f[2]
	if len(f) > 3 {
		if d, err := time.Parse(time.DateOnly, f[3]); err == nil {
			from = d.Format("02.01.2006")
		}
	}
	return when, from
}

// CoachingRenderers are the texts of the three notices in the notification list: about a student, listed only while the reader may
// see her.
func CoachingRenderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			when, from := whenText(l, v.Params.After)
			old, _ := whenText(l, v.Params.Before)
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlan, nil), Link: "/",
				What: i18n.T(l, key, map[string]string{"when": when, "from": from, "coach": v.Params.Subject, "old": old})}
		}}
	}
	return map[string]notify.Renderer{
		KindCoachingNew: text(i18n.NoticeCoachingNew), KindCoachingChanged: text(i18n.NoticeCoachingChanged), KindCoachingRemoved: text(i18n.NoticeCoachingRemoved),
	}
}
