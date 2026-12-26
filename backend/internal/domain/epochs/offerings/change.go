package offerings

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/printouts"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Changing a released offering (slice 2D.2; UJ-14.E12, E13, UJ-17.S47; PROFILES §3, "Changes and who is
// informed"): a change of time, room or teachers tells the families of the enrolled students, their coaches
// and the offering's other teachers, each person once; a teacher who is added or removed gets the notice of
// that instead, and the change as well when she is the coach or a guardian of an enrolled student (she needs
// the new time and room for the child). A maximum below the confirmed students is the soft rule CAPACITY
// (ADR-23).

// KindOfferingChanged is the notice of such a change: subject the reader's own account, related the offering,
// Params.Before the module's title, Params.After the changes as lines "key<US>old<US>new" joined by "\n" (key
// time, room, teachers, kind, hours or priority; a time is "weekday start end", empty without a fixed time, hours are tenths, the grades
// with priority as GradeSubjects writes them), Params.Message the
// optional message of the person who made it.
const KindOfferingChanged = "epochs.offering_changed"

// WarningWorkloadLow is the soft rule of a Modulform that leaves plans below their target, as a removal does (plans.WarnWorkloadLow).
const WarningWorkloadLow = "WORKLOAD_LOW"

// PlanHours is what the plan of a student counts and should count, in tenths of a WS.
type PlanHours struct {
	Student, Name string
	Total         int32
	// Target is the from of her target, Minimum the least of her level or of her individual target.
	Target, Minimum int32
}

// WarningCapacity is the soft rule of a maximum below the confirmed students of a released offering.
const WarningCapacity = "CAPACITY"

// MaxMessage is the longest message of a change.
const MaxMessage = 200

// unit separates the fields of a change in the notice.
const unit = "\x1f"

// counted are the states of an enrolment that holds a student's place or wish.
const counted = `('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED')`

// delta is one changed value of an offering.
type delta struct{ key, old, new string }

// values are the values of an offering a change can alter.
func values(o *epochsv1.Offering) map[string]string {
	when := ""
	if f := o.Fields; !f.NoFixedTime && f.Weekday > 0 && o.StartsAt != "" {
		when = fmt.Sprintf("%d %s %s", f.Weekday, o.StartsAt, o.EndsAt)
	}
	return map[string]string{
		"time": when, "room": o.RoomName, "teachers": strings.Join(o.TeacherNames, ", "),
		"max": maxText(o.Fields.MaxParticipants), "kind": modules.Kinds[o.ModuleKind], "hours": fmt.Sprint(o.WorkloadTenths),
		"priority": gradesText(o.PriorityGrades),
	}
}

func maxText(n int32) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// diff lists what differs between two states of an offering, in the order of keys.
func diff(before, after *epochsv1.Offering, keys ...string) []delta {
	b, a := values(before), values(after)
	var out []delta
	for _, k := range keys {
		if b[k] != a[k] {
			out = append(out, delta{k, b[k], a[k]})
		}
	}
	return out
}

// told lists the changes the families, coaches and teachers are told of: the time, the room, the teachers and the Modulform, with it the
// weekly hours it changes. Other hours of the same form are no news of their own, as before.
func told(before, after *epochsv1.Offering) []delta {
	return slices.Concat(diff(before, after, "time", "room", "teachers"), formOf(before, after), priorityOf(before, after))
}

// priorityOf is another priority of grades for the places; one that comes or goes with the maximum is no news of its own.
func priorityOf(before, after *epochsv1.Offering) []delta {
	if before.Fields.MaxParticipants == 0 || after.Fields.MaxParticipants == 0 {
		return nil
	}
	return diff(before, after, "priority")
}

func formOf(before, after *epochsv1.Offering) []delta {
	if before.ModuleKind == after.ModuleKind {
		return nil
	}
	return diff(before, after, "kind", "hours")
}

// wholeHours writes tenths as weekly hours ("15" as "1.5"); a form without weekly hours has no value.
func wholeHours(tenths string) string {
	n, _ := strconv.Atoi(tenths)
	if n == 0 {
		return ""
	}
	return strconv.FormatFloat(float64(n)/10, 'f', 1, 64)
}

// auditLines writes the changes as the audit trail keeps them: "key=value" joined by "; ", before and after.
func auditLines(changes []delta) (before, after string) {
	var b, a []string
	for _, c := range changes {
		if c.key == "hours" {
			c.old, c.new = wholeHours(c.old), wholeHours(c.new)
		}
		b, a = append(b, c.key+"="+c.old), append(a, c.key+"="+c.new)
	}
	return strings.Join(b, "; "), strings.Join(a, "; ")
}

// OverriddenSQL is the *Ausnahme* mark of the offering with the alias o: released over a soft rule with a
// reason, or a maximum lowered below the confirmed students with a reason while they are more than it (the
// capacity mark goes by itself when cancellations bring them to the maximum).
func OverriddenSQL(o string) string {
	return `(` + o + `.override_reason IS NOT NULL OR (` + o + `.capacity_override_reason IS NOT NULL AND ` + o + `.max_participants IS NOT NULL
	  AND (SELECT count(*) FROM enrolments ce WHERE ce.offering_id = ` + o + `.offering_id AND ce.status = 'CONFIRMED' AND NOT ce.trial) > ` + o + `.max_participants))`
}

// counts reads the students enrolled in an offering (a pending, requested, confirmed or waitlisted
// enrolment) and the confirmed ones without trials.
func counts(ctx context.Context, db querier, offeringID string) (enrolled, confirmed int, err error) {
	err = db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status IN `+counted+`)::integer,
		       count(*) FILTER (WHERE status = 'CONFIRMED' AND NOT trial)::integer
		FROM enrolments WHERE offering_id = $1::uuid`, offeringID).Scan(&enrolled, &confirmed)
	return enrolled, confirmed, err
}

// clashingPlans lists the plans that hold the offering in the same real time as another of their active
// choices (a pending, requested or confirmed enrolment) or an approved self module (touching ends do not
// overlap): the double booking CLASH names, as the planner shows it.
func clashingPlans(ctx context.Context, db querier, offeringID string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `
		WITH me AS (
		    SELECT o.weekday, coalesce(o.starts_at, fw.starts_at) AS s, coalesce(o.ends_at, lw.ends_at) AS e
		    FROM module_offerings o
		    LEFT JOIN time_windows fw ON fw.weekday = o.weekday AND fw.grid_id = o.grid_id AND fw.position = o.first_window
		    LEFT JOIN time_windows lw ON lw.weekday = o.weekday AND lw.grid_id = o.grid_id AND lw.position = o.last_window
		    WHERE o.offering_id = $1::uuid)
		SELECT DISTINCT pl.plan_id::text
		FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id CROSS JOIN me
		WHERE en.offering_id = $1::uuid AND en.status IN ('PENDING', 'REQUESTED', 'CONFIRMED') AND me.weekday IS NOT NULL
		  AND (EXISTS (
		        SELECT 1 FROM enrolments e2 JOIN module_offerings o2 ON o2.offering_id = e2.offering_id
		        LEFT JOIN time_windows fw2 ON fw2.weekday = o2.weekday AND fw2.grid_id = o2.grid_id AND fw2.position = o2.first_window
		        LEFT JOIN time_windows lw2 ON lw2.weekday = o2.weekday AND lw2.grid_id = o2.grid_id AND lw2.position = o2.last_window
		        WHERE e2.plan_id = en.plan_id AND e2.offering_id <> $1::uuid AND e2.status IN ('PENDING', 'REQUESTED', 'CONFIRMED')
		          AND o2.weekday = me.weekday AND coalesce(o2.starts_at, fw2.starts_at) < me.e AND me.s < coalesce(o2.ends_at, lw2.ends_at))
		       OR EXISTS (
		        SELECT 1 FROM self_modules sm JOIN time_windows w ON w.weekday = sm.weekday AND w.grid_id = sm.grid_id AND w.position = sm.window_position
		        WHERE sm.student_id = pl.student_id AND sm.epoch_id = pl.epoch_id AND sm.state = 'APPROVED'
		          AND sm.weekday = me.weekday AND w.starts_at < me.e AND me.s < w.ends_at))`, offeringID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// teacherIDs lists the teachers of an offering.
func teacherIDs(ctx context.Context, db querier, offeringID string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid ORDER BY user_id`, offeringID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// tellChange tells the families, coaches and the staying teachers of a released offering what changed in its
// time, room or teachers: one notice each, whatever the number of children or roles. Nothing changed, nobody
// told. The person who made the change gets none (notify.Batch).
func tellChange(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, before, after *epochsv1.Offering,
	wasTeachers, nowTeachers, placed []string, message string) error {
	b := notify.NewBatch(p.UserID, now)
	if err := tellChanged(ctx, tx, b, now, before, after, wasTeachers, nowTeachers, placed, message); err != nil {
		return err
	}
	return b.Close(ctx, tx)
}

// tellChanged is tellChange into the batch of a larger change; the people of not are left out (they are told of the
// larger change itself).
func tellChanged(ctx context.Context, tx pgx.Tx, b *notify.Batch, now time.Time, before, after *epochsv1.Offering,
	wasTeachers, nowTeachers, placed []string, message string, not ...string) error {
	changes := told(before, after)
	if len(changes) == 0 {
		return nil
	}
	var lines []string
	for _, c := range changes {
		if c.key == "priority" {
			var err error
			if c.old, err = GradeSubjects(ctx, tx, before.PriorityGrades); err != nil {
				return err
			}
			if c.new, err = GradeSubjects(ctx, tx, after.PriorityGrades); err != nil {
				return err
			}
		}
		if c.key == "kind" {
			// The school's own name of the Modulform Blockzeit goes into the notice as it is today; without one the kind stays, and each reader
			// reads it in her language.
			own, err := printouts.StudyTimeName(ctx, tx)
			if err != nil {
				return err
			}
			for _, v := range []*string{&c.old, &c.new} {
				if own != "" && modules.KindOf(*v) == epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME {
					*v = own
				}
			}
		}
		lines = append(lines, strings.Join([]string{c.key, c.old, c.new}, unit))
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		WHERE en.offering_id = $1::uuid AND en.status IN `+counted, after.Id)
	if err != nil {
		return err
	}
	students, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	told := map[string]bool{}
	family := map[string]bool{} // the circles of the enrolled students: families and coaches
	today := catalog.Day(now)
	for _, st := range students {
		circle, err := catalog.CircleOf(ctx, tx, today, st)
		if err != nil {
			return err
		}
		for _, u := range circle {
			told[u], family[u] = true, true
		}
	}
	// A teacher who stays; one added or removed, or one who changed her place (the lead who becomes the second
	// teacher, or the second teacher who becomes the lead), is told of that instead, unless she is in the circle of an enrolled student: then she gets
	// this notice as well, for the child.
	for _, t := range nowTeachers {
		if slices.Contains(wasTeachers, t) {
			told[t] = true
		}
	}
	moved := append(slices.Clone(placed), wasTeachers...)
	moved = append(moved, nowTeachers...)
	for _, t := range moved {
		stays := slices.Contains(wasTeachers, t) && slices.Contains(nowTeachers, t) && !slices.Contains(placed, t)
		if !stays && !family[t] {
			delete(told, t)
		}
	}
	people := make([]string, 0, len(told))
	for u := range told {
		if !slices.Contains(not, u) {
			people = append(people, u)
		}
	}
	sort.Strings(people)
	for _, u := range people {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindOfferingChanged, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: after.Id,
			Params: notify.Params{Before: after.ModuleTitle, After: strings.Join(lines, "\n"), Message: message}}, u); err != nil {
			return err
		}
	}
	return nil
}

// auditChange writes the one audit row of a change of a released offering (nothing for a change of the other
// fields); an override carries the reason.
func auditChange(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, before, after *epochsv1.Offering, reason string) error {
	changes := slices.Concat(diff(before, after, "time", "room", "teachers", "max"), formOf(before, after), priorityOf(before, after))
	if len(changes) == 0 {
		return nil
	}
	was, is := auditLines(changes)
	return audit.Append(ctx, tx, now, audit.Entry{
		ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.OfferingChanged, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, RelatedID: after.Id, Field: after.ModuleTitle, Before: was, After: is, Reason: reason, Override: reason != "",
	})
}

// changeText renders one line of the notice in a locale.
func changeText(l i18n.Locale, line string) string {
	parts := strings.Split(line, unit)
	if len(parts) != 3 {
		return ""
	}
	key := map[string]i18n.Key{"time": i18n.NoticeChangeTime, "room": i18n.NoticeChangeRoom, "teachers": i18n.NoticeChangeTeachers,
		"kind": i18n.NoticeChangeKind, "hours": i18n.NoticeChangeHours, "priority": i18n.NoticeChangePriority}[parts[0]]
	if key == "" {
		return ""
	}
	show := func(v string) string {
		switch parts[0] {
		case "time":
			return timeText(l, v)
		case "room":
			if v == "" {
				return i18n.T(l, i18n.NoticeNoRoom, nil)
			}
		case "kind":
			if name := (printouts.Context{Locale: l}).KindName(modules.KindOf(v)); name != "" {
				return name
			}
		case "hours":
			tenths, _ := strconv.Atoi(v)
			return hoursText(l, tenths)
		case "priority":
			if v == "" {
				return i18n.T(l, i18n.NoticeNoPriority, nil)
			}
			return GradeNames(l, v)
		}
		return v
	}
	return i18n.T(l, key, map[string]string{"old": show(parts[1]), "new": show(parts[2])})
}

// timeText renders "2 13:30 15:45" as "Di 13:30–15:45"; "" is the offering without a fixed time.
func timeText(l i18n.Locale, v string) string { return TimeText(l, v) }

// TimeText is the text of a time given as "weekday start end" ("4 13:30 15:45"): "Do 13:30–15:45"; the text of no fixed time for
// anything else (slice 2D.24: the notices of plans show the time of an offering that joined a series).
func TimeText(l i18n.Locale, v string) string {
	var day int
	var a, b string
	if n, _ := fmt.Sscanf(v, "%d %s %s", &day, &a, &b); n != 3 || day < 1 || day > 5 {
		return i18n.T(l, i18n.NoticeNoTime, nil)
	}
	names, ok := weekdays[l]
	if !ok {
		names = weekdays[i18n.DeCH]
	}
	return fmt.Sprintf("%s %s–%s", names[day-1], a, b)
}

// changeRenderer is the text of the notice in the notification list; it links to the reader's start page,
// where the family's and the teacher's week show the new time and room.
func changeRenderer() notify.Renderer {
	return notify.Renderer{Whereabouts: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		var parts []string
		for _, line := range strings.Split(v.Params.After, "\n") {
			if t := changeText(l, line); t != "" {
				parts = append(parts, t)
			}
		}
		note := ""
		if v.Params.Message != "" {
			note = " «" + v.Params.Message + "»"
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil),
			What: i18n.T(l, i18n.NoticeOfferingChanged, map[string]string{"module": v.Params.Before, "changes": strings.Join(parts, "; "), "note": note}),
			Link: "/"}
	}}
}
