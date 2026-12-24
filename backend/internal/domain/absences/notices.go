package absences

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of the absences (PROFILES §3, *Changes and who is informed*). None carries the category or the note, and none goes to a guardian
// whom a pickup restriction names. The days are stored as `span.text` writes them.
const (
	// KindReported: the child is absent and was not before (After the days). KindWithdrawn: she is expected again (Before the days, After
	// those around them that stay reported). To the other guardians with custody.
	KindReported  = "absences.reported"
	KindWithdrawn = "absences.withdrawn"
	// KindRequested: a report about days that are over waits for the secretary; KindDecided: her decision, to whoever reported it.
	KindRequested = "absences.requested"
	KindDecided   = "absences.decided"
	// KindRestrictedReported: a guardian whom a pickup restriction names reported an absence; the office calls the other guardian first.
	KindRestrictedReported = "absences.restricted_reported"
)

// over in Params.From: the days were over when the notice was written.
const over = "over"

// Path is the page of the absences.
const Path = "/absences"

// tell writes the notices of what a change does for the child to the other guardians with custody, without those in skip: the half-days on
// which she is absent now and was not, and those on which she is expected again, with the days that stay reported.
func (d difference) tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, student string, skip []string) error {
	list, err := others(ctx, tx, command.Today(now), span{First: d.slots[0].Day, Last: d.slots[len(d.slots)-1].Day}, student, actor)
	if err != nil {
		return err
	}
	to := slices.DeleteFunc(people.UserIDs(list), func(id string) bool { return slices.Contains(skip, id) })
	today := command.Today(now)
	past, coming := d.on(func(day time.Time) bool { return day.Before(today) }), d.on(func(day time.Time) bool { return !day.Before(today) })
	rest := coming.still(func(presence.Slot) presence.Halves { return presence.Whole })
	b := notify.NewBatch(actor, now)
	for _, n := range []notify.Notice{
		{Kind: KindReported, Params: notify.Params{After: texts(past.added()), From: over}},
		{Kind: KindReported, Params: notify.Params{After: texts(coming.added())}},
		{Kind: KindWithdrawn, Params: notify.Params{Before: texts(past.freed()), From: over}},
		{Kind: KindWithdrawn, Params: notify.Params{Before: texts(coming.freed()), After: texts(rest)}},
	} {
		if (n.Kind == KindReported && n.Params.After == "") || (n.Kind == KindWithdrawn && n.Params.Before == "") {
			continue
		}
		n.SubjectKind, n.SubjectID = notify.SubjectStudent, student
		if _, err := b.Add(ctx, tx, n, to...); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

// daysText writes stored days in a language: "Fr 14.05. bis Di 18.05.2027", "Mo 16.11.2026, Nachmittag".
func daysText(l i18n.Locale, stored string) string {
	var out []string
	for _, part := range strings.Split(stored, ";") {
		s, ok := parseSpan(part)
		if !ok {
			continue
		}
		day := func(d time.Time) string {
			return i18n.T(l, i18n.WeekdayShort((int(d.Weekday())+6)%7+1), nil) + " " + d.Format("02.01.2006")
		}
		text := day(s.First)
		if !s.First.Equal(s.Last) {
			text = i18n.T(l, i18n.AbsenceRange, map[string]string{"first": day(s.First), "last": day(s.Last)})
		}
		switch s.Part {
		case morning:
			text += ", " + i18n.T(l, i18n.AbsenceMorning, nil)
		case afternoon:
			text += ", " + i18n.T(l, i18n.AbsenceAfternoon, nil)
		}
		out = append(out, text)
	}
	return strings.Join(out, "; ")
}

// Renderers are the texts of the notices in the notification list. A renderer keeps nothing from one entry to the next.
func Renderers() map[string]notify.Renderer {
	// What tells where the child is and what became of a report disappears for a guardian whom a pickup restriction names.
	render := func(key func(v notify.View) i18n.Key, path string, whereabouts bool) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Whereabouts: whereabouts, Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"days": daysText(l, v.Params.After), "before": daysText(l, v.Params.Before), "actor": v.Params.Message, "by": v.By, "reason": v.Params.Subject}
			if v.Student != nil {
				args["student"], args["name"] = v.Student.FirstName, v.Student.Name()
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStudentAbsence, nil), What: i18n.T(l, key(v), args), Link: path}
		}}
	}
	fixed := func(k i18n.Key) func(notify.View) i18n.Key { return func(notify.View) i18n.Key { return k } }
	return map[string]notify.Renderer{
		KindReported: render(func(v notify.View) i18n.Key {
			if v.Params.From == over {
				return i18n.NoticeAbsenceReportedPast
			}
			return i18n.NoticeAbsenceReported
		}, Path, true),
		KindWithdrawn: render(func(v notify.View) i18n.Key {
			switch {
			case v.Params.From == over:
				return i18n.NoticeAbsenceWithdrawnPast
			case v.Params.After != "":
				return i18n.NoticeAbsenceShortened
			}
			return i18n.NoticeAbsenceWithdrawn
		}, Path, true),
		KindRequested:          render(fixed(i18n.NoticeAbsenceRequested), "/requests", false),
		KindRestrictedReported: render(fixed(i18n.NoticeAbsenceRestricted), "/requests", false),
		KindDecided: render(func(v notify.View) i18n.Key {
			if v.Params.Before == "approved" {
				return i18n.NoticeAbsenceConfirmed
			}
			return i18n.NoticeAbsenceDeclined
		}, Path, true),
	}
}

// RegisterTopics names the topic of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicStudentAbsence)
	}
}
