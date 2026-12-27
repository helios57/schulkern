package meals

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// ChildData is the lunch of a child in the directory of core (REQ-CUST-GOV-074): the weekdays and the menu of the subscription that was made last. A change is
// one of the commands that the office uses itself, so it is billed, told and kept in the trail like any other.
func (s *Service) ChildData() childdata.Field {
	return childdata.Field{Key: "meals.lunch", Block: "LUNCH", Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_LUNCH, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_PLAIN, Dated: true,
		ReadBy: func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, _ string) (bool, error) {
			return authz.Allow(subject(p), authz.ActionMealsOverview), nil
		},
		Read: func(ctx context.Context, tx pgx.Tx, now time.Time, _, student string) (*corev1.ChildValue, error) {
			r, err := readRules(ctx, tx, false)
			if err != nil {
				return nil, err
			}
			st, err := readState(ctx, tx, student, r, dayOf(now))
			if err != nil {
				return nil, err
			}
			day, err := childdata.AsOf(ctx, tx, st.today, student)
			if err != nil {
				return nil, err
			}
			list := st.coming(day)
			// One that somebody has ended is no lunch any more.
			if n := len(list); n > 0 && list[n-1].End == nil {
				return lunchValue(list[n-1].Weekdays.List(), list[n-1].Menu), nil
			}
			return nil, nil
		},
		Check: func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
			days, ok := ParseWeekdays(v.GetLunch().GetWeekdays())
			if !ok {
				return nil, invalid("weekdays")
			}
			if index(menuNames, v.GetLunch().GetMenu()) < 1 {
				return nil, invalid("menu")
			}
			return lunchValue(days.List(), v.GetLunch().GetMenu()), nil
		},
		Take: s.takeLunch}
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

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return &Service{pool: pool, commands: pool, clock: c, log: log}
}

// WithPresence sets who is expected at the school (feature.Deps.Presence).
func (s *Service) WithPresence(p *presence.Hooks) *Service {
	s.absences = Absences{Presence: p}
	return s
}
