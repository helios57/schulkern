package meals

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of the lunch (PROFILES §3, *Changes and who is informed*): what staff change in a child's lunch is told to the guardians
// who keep it, a waiver to the guardians with billing, never with the reason.
const (
	// KindSubscribed: staff subscribed the child (After the weekdays "2,4", Subject the first day).
	KindSubscribed = "meals.subscribed"
	// KindCancelled: staff cancelled a meal, or a new day of the school year took a single one away (After the day).
	KindCancelled = "meals.cancelled"
	// KindChanged: staff changed the subscription (After the weekdays, Subject the first day of the change).
	KindChanged = "meals.changed"
	// KindEnded: staff ended the subscription (After the last day).
	KindEnded = "meals.ended"
	// KindReduced: finance set, changed or removed the reduction (Before and After the percentages, Subject the day it holds from).
	KindReduced = "meals.reduced"
	// KindAdded: staff signed the child in for a single day, or the school year holds that day again (After the day).
	KindAdded = "meals.added"
	// KindWaived: a cancelled meal is not billed (After the day).
	KindWaived = "meals.waived"
	// KindWaivedMonth: a month at the flat rate is not billed (After the month "2027-02").
	KindWaivedMonth = "meals.waived_month"
	// KindWeekly: the office entered the weekly lunch of a member of the staff (Before and After the weekdays, Subject the first day); for her.
	KindWeekly = "meals.weekly"
	// KindOwnAdded and KindOwnCancelled: the office signed a member of the staff in for a single day, or off (After the day); for her.
	KindOwnAdded     = "meals.own_added"
	KindOwnCancelled = "meals.own_cancelled"
	// KindOwnGuestCancelled: the office cancelled the meal of a guest of hers (After the day).
	KindOwnGuestCancelled = "meals.own_guest_cancelled"
	// KindWithdrawn: staff took back a subscription that had not begun (After its first day).
	KindWithdrawn = "meals.withdrawn"
	// KindResumed: staff took back the end of the lunch (After the day it would have ended).
	KindResumed = "meals.resumed"
	// KindMoved: the child eats at the site of her new class (After the site, Subject the first day there, Before the weekdays of her
	// subscription without lunch there); for the office.
	KindMoved = "meals.moved"
	// KindYearFirst and KindYear: the days of the school year changed, and the first or the last day of the lunch with them (After the new day).
	KindYearFirst = "meals.year_first"
	KindYear      = "meals.year"
	// KindHalfDays: an approved change takes a half-day away on a weekday with lunch (After the weekdays, Subject the first day of the
	// change); for the guardians who keep her lunch and the office, who decide about the subscription.
	KindHalfDays = "meals.halfdays"
)

// Path is the page of the lunch.
const Path = "/meals"

// ChildrenPath leads a guardian to the lunch of her children, also one who is a teacher too, whose own page is Path.
const ChildrenPath = Path + "/children"

// OwnPath is *Mein Essen* of the staff.
const OwnPath = Path + "/staff"

// monthName writes a stored month "2027-02" as "Februar 2027".
func monthName(l i18n.Locale, stored string) string {
	d, err := time.Parse("2006-01", stored)
	if err != nil {
		return stored
	}
	return i18n.T(l, i18n.MealMonth(int(d.Month())), nil) + " " + d.Format("2006")
}

// tell writes the notice of a change by staff to the student's guardians: those with billing, or those who keep her lunch, without the
// silent ones.
func tell(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, kind string, params notify.Params, toBilling bool, silent ...string) error {
	booking, billing, err := guardians(ctx, tx, studentID, dayOf(now))
	if err != nil {
		return err
	}
	to := booking
	if toBilling {
		to = billing
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: studentID, Params: params}, slices.DeleteFunc(ids(to), func(id string) bool { return slices.Contains(silent, id) })...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// Renderers are the texts of the notices in the notification list.
func Renderers() map[string]notify.Renderer {
	// A renderer is registered once and renders for everyone: it keeps nothing from one entry to the next.
	render := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			text, also := key, i18n.Key("")
			args := map[string]string{"after": shortDay(l, v.Params.After), "subject": shortDay(l, v.Params.Subject), "message": v.Params.Message}
			if v.Student != nil {
				args["student"] = v.Student.FirstName
			}
			if v.Kind == KindSubscribed || v.Kind == KindChanged {
				days, percent, reduced := strings.Cut(v.Params.After, ";")
				args["after"] = weekdayNames(l, days)
				if reduced {
					args["percent"] = percent
					also = i18n.NoticeMealWithReduction
					if percent == "0" {
						also = i18n.NoticeMealWithoutReduction
					}
				}
			}
			if v.Kind == KindMoved {
				args["after"] = v.Params.After
				if v.Params.Before != "" {
					text, args["days"] = i18n.NoticeMealMovedDays, weekdayNames(l, v.Params.Before)
				}
			}
			if v.Kind == KindWaivedMonth {
				args["after"] = monthName(l, v.Params.After)
			}
			if v.Kind == KindHalfDays {
				args["after"] = weekdayNames(l, v.Params.After)
				if v.Params.Before == withMidday {
					text = i18n.NoticeMealHalfDaysMidday
				}
			}
			if v.Kind == KindReduced {
				args["after"] = v.Params.After
				if v.Params.After == "0" {
					text = i18n.NoticeMealReductionRemoved
				}
			}
			what := i18n.T(l, text, args)
			if also != "" {
				what += " " + i18n.T(l, also, args)
			}
			if v.Params.Message != "" {
				what += " " + i18n.T(l, i18n.NoticeMealMessage, args)
			}
			link := Path
			if v.Student != nil && v.Student.Keeps {
				link = ChildrenPath
			}
			if v.Kind == KindReduced || v.Kind == KindWaived || v.Kind == KindWaivedMonth {
				// A guardian who only pays keeps no lunch: the page would show her nothing.
				if v.Student != nil && !v.Student.Keeps {
					link = "/"
				}
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMeals, nil), What: what, Link: link}
		}}
	}
	weekly := notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
		text := i18n.NoticeMealWeekly
		switch {
		case v.Params.After == "":
			text = i18n.NoticeMealWeeklyEnds
		case v.Params.Before != "" && v.Params.Before != v.Params.After:
			text = i18n.NoticeMealWeeklyChanged
		}
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMeals, nil), Link: OwnPath,
			What: i18n.T(l, text, map[string]string{"before": weekdayNames(l, v.Params.Before), "after": weekdayNames(l, v.Params.After), "subject": shortDay(l, v.Params.Subject)})}
	}}
	own := func(text i18n.Key) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicMeals, nil), Link: OwnPath, What: i18n.T(l, text, map[string]string{"after": shortDay(l, v.Params.After)})}
		}}
	}
	return map[string]notify.Renderer{
		KindOwnAdded:          own(i18n.NoticeMealOwnAdded),
		KindOwnCancelled:      own(i18n.NoticeMealOwnCancelled),
		KindOwnGuestCancelled: own(i18n.NoticeMealOwnGuestCancelled),
		KindWaivedMonth:       render(i18n.NoticeMealWaivedMonth),
		KindWeekly:            weekly,
		KindSubscribed:        render(i18n.NoticeMealSubscribed),
		KindCancelled:         render(i18n.NoticeMealCancelled),
		KindChanged:           render(i18n.NoticeMealChanged),
		KindEnded:             render(i18n.NoticeMealEnded),
		KindReduced:           render(i18n.NoticeMealReduced),
		KindAdded:             render(i18n.NoticeMealAdded),
		KindWaived:            render(i18n.NoticeMealWaived),
		KindWithdrawn:         render(i18n.NoticeMealWithdrawn),
		KindResumed:           render(i18n.NoticeMealResumed),
		KindMoved:             render(i18n.NoticeMealMoved),
		KindYearFirst:         render(i18n.NoticeMealYearFirst),
		KindYear:              render(i18n.NoticeMealYear),
		KindHalfDays:          render(i18n.NoticeMealHalfDays),
	}
}

// RegisterTopics names the topic of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicMeals)
	}
}

// shortDay writes a stored day as "Do 12.11.2026"; anything else stays as it is.
func shortDay(l i18n.Locale, stored string) string {
	d, err := time.Parse(time.DateOnly, stored)
	if err != nil {
		return stored
	}
	return i18n.T(l, i18n.MealWeekdayShort((int(d.Weekday())+6)%7+1), nil) + " " + d.Format("02.01.2006")
}

// weekdayNames writes stored weekdays "2,4" as "Dienstag, Donnerstag".
func weekdayNames(l i18n.Locale, stored string) string {
	parts := strings.Split(stored, ",")
	for i, p := range parts {
		if len(p) == 1 && p[0] >= '1' && p[0] <= '5' {
			parts[i] = i18n.T(l, i18n.MealWeekday(int(p[0]-'0')), nil)
		}
	}
	return strings.Join(parts, ", ")
}
