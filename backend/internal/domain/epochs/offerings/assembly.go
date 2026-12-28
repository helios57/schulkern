package offerings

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
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UseOverrides sets the registry of the requests and registers the kind of this package there.
func (s *Service) UseOverrides(reg *override.Registry) *Service {
	s.overrides = reg
	reg.Register(override.Kind{
		Name: KindCancelRequest, Owner: corev1.OwnerRole_OWNER_ROLE_SCHOOL_ADMIN, Requested: KindCancelRequested, Decided: KindCancelDecided,
		Owners: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
			rows, err := db.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleSchoolAdmin), now)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowTo[string])
		},
		Describe: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) (d override.Detail, err error) {
			// The cancel ends every place: the confirmed participants go to none. A request about an offering without enrolments comes from somebody whom a
			// pickup restriction names (Service.cancelIn), or they have ended since: its warning does not hold.
			var enrolled int
			err = db.QueryRow(ctx, `
				SELECT m.title || coalesce(' · ' || o.group_label, ''),
				       (SELECT count(*) FROM enrolments WHERE offering_id = o.offering_id AND status = 'CONFIRMED' AND NOT trial)::integer,
				       (SELECT count(*) FROM enrolments WHERE offering_id = o.offering_id AND status IN `+counted+`)::integer
				FROM module_offerings o JOIN modules m ON m.module_id = o.module_id WHERE o.offering_id = $1::uuid`, r.TargetID).Scan(&d.Subject, &d.Before, &enrolled)
			if enrolled == 0 {
				d.Lapsed = []string{WarningHasEnrolments}
			}
			return d, err
		},
		// The series of the module, the plans of the enrolled students, then the offering with its series, are locked before the request, as
		// the cancel does (series, plans, offering, request everywhere; a teacher's request takes the offering and then the request).
		Lock: func(ctx context.Context, tx pgx.Tx, _ time.Time, r override.Request) error {
			err := lockSeriesCommand(ctx, tx, r.TargetID)
			if err == nil && s.Places != nil {
				err = s.Places.LockPlans(ctx, tx, r.TargetID, false)
			}
			// The offering with its series, as the cancel takes them (lockFor).
			if err == nil {
				err = lockSeriesOf(ctx, tx, r.TargetID)
			}
			return err
		},
		Replay: s.replayCancel,
	})
	return s
}

// RequestRenderers are the texts of the notices of the cancel request in the notification list.
func RequestRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindCancelRequested: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: "/requests",
				What: i18n.T(l, i18n.NoticeCancelRequested, map[string]string{"requester": v.Params.Message, "module": v.Params.After, "reason": v.Params.Subject})}
		}},
		KindCancelDecided: {Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := i18n.NoticeCancelDeclined
			if v.Params.Before == "approved" {
				key = i18n.NoticeCancelApproved
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicRequest, nil), Link: "/modules",
				What: i18n.T(l, key, map[string]string{"decider": v.Params.Message, "module": v.Params.After, "reason": v.Params.Subject})}
		}},
	}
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

// NewService returns the service.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger) *Service {
	return NewServiceOn(pool, c, log)
}

// NewServiceOn returns the service on a pool or a transaction.
func NewServiceOn(db Conn, c clock.Clock, log *slog.Logger) *Service {
	return (&Service{pool: db, clock: c, log: log}).UseOverrides(override.NewRegistry())
}

// Renderers are the texts of the notices of an offering in the notification list: the topic
// *Module*, what happened to the module and the teacher's module page.
func Renderers() map[string]notify.Renderer {
	text := func(key i18n.Key) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			k := key
			if key == i18n.NoticeTeacherAdded && v.Params.Before == SoleTeacher {
				k = i18n.NoticeTeacherAddedSole
			}
			what := i18n.T(l, k, map[string]string{"module": v.Params.After})
			if key == i18n.NoticeOfferingCancelled && v.Params.Message != "" {
				what += " «" + v.Params.Message + "»"
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicOfferings, nil), What: what, Link: "/modules"}
		}}
	}
	// The offerings someone else made for the reader: one text for one, another for several.
	count := func(one, many i18n.Key) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := many
			if v.Params.After == "1" {
				key = one
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicOfferings, nil),
				What: i18n.T(l, key, map[string]string{"n": v.Params.After, "epoch": v.Params.Before}), Link: "/modules"}
		}}
	}
	return map[string]notify.Renderer{
		KindTeacherAdded:      text(i18n.NoticeTeacherAdded),
		KindTeacherRemoved:    text(i18n.NoticeTeacherRemoved),
		KindTeacherLead:       text(i18n.NoticeTeacherLead),
		KindTeacherSecond:     text(i18n.NoticeTeacherSecond),
		KindOfferingCancelled: text(i18n.NoticeOfferingCancelled),
		KindOfferingCancelledPlan: {Whereabouts: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			note := ""
			if v.Params.Message != "" {
				note = " «" + v.Params.Message + "»"
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil),
				What: i18n.T(l, i18n.NoticeOfferingCancelledPlan, map[string]string{"module": v.Params.Before, "time": timeText(l, v.Params.After), "note": note}),
				Link: "/"}
		}},
		KindPersonalOffering: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicOfferings, nil),
				What: i18n.T(l, i18n.NoticePersonalOffering, map[string]string{"module": v.Params.After}), Link: "/plan"}
		}},
		KindOfferingChanged:   changeRenderer(),
		KindOfferingsCreated:  count(i18n.NoticeOfferingCreated, i18n.NoticeOfferingsCreated),
		KindOfferingsCopied:   count(i18n.NoticeOfferingCopied, i18n.NoticeOfferingsCopied),
		KindOfferingsImported: count(i18n.NoticeOfferingImported, i18n.NoticeOfferingsImported),
	}
}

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

// WindowRenderers is the text of the notice in the notification list; it links to the week.
func WindowRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{KindWindowChanged: {Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicPlanChanged, nil),
			What: i18n.T(l, i18n.NoticeWindowChanged, map[string]string{"changes": windowsText(l, v.Params.Before)}), Link: "/"}
	}}}
}
