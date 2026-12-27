package dates

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// NewService returns the service. wake is the job runner's Wake, for the neutral emails of the notices.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, calendar Calendar, wake func()) *Service {
	return &Service{run: command.Runner{Feature: Category, Pool: pool, Clock: c, Log: log, Wake: wake}, calendar: calendar}
}

// Register names the topic of the notices for the choice of the email and registers their texts.
func Register(notices *notify.Registry, topics *notify.Topics) {
	topics.Register(Category, i18n.NoticeTopicDates)
	for kind, key := range map[string]i18n.Key{KindNew: i18n.NoticeDateNew, KindMoved: i18n.NoticeDateMoved, KindCancelled: i18n.NoticeDateCancelled,
		KindEntered: i18n.NoticeDateEntered, KindTakenOff: i18n.NoticeDateTakenOff, KindSelfIn: i18n.NoticeDateSelfIn, KindSelfOut: i18n.NoticeDateSelfOut} {
		notify.RegisterTopic(kind, i18n.NoticeTopicDates)
		r := notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"title": v.Params.Subject, "by": v.By}
			if v.Params.Before != "" {
				args["before"] = when(decode(v.Params.Before))
			}
			if v.Params.After != "" {
				args["after"] = when(decode(v.Params.After))
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDates, nil), What: i18n.T(l, key, args), Link: "/dates"}
		}}
		switch kind {
		case KindEntered, KindTakenOff:
			r.View = authz.StaffRoles
		case KindSelfIn, KindSelfOut:
			r.View = authz.RoleSchoolAdmin
		}
		notices.Register(kind, r)
	}
	registerParts(notices)
}

// registerParts registers the texts about the dates as a part of the next school year. The reader is of the team, so the page opens in that view.
func registerParts(notices *notify.Registry) {
	for kind, key := range map[string]i18n.Key{yearparts.KindOpen: i18n.NoticeDatesPartOpen, yearparts.KindWithdrawn: i18n.NoticeDatesPartWithdrawn,
		yearparts.KindDeadline: i18n.NoticeDatesPartDeadline, yearparts.KindNews: i18n.NoticeDatesPartNews, yearparts.KindTold: i18n.NoticeDatesPartTold,
		yearparts.KindReminder: i18n.NoticeDatesPartReminder, yearparts.KindFeedback: i18n.NoticeDatesPartFeedback} {
		notify.RegisterTopic(Category+kind, i18n.NoticeTopicDates)
		r := notify.Renderer{View: authz.StaffRoles, Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"year": v.Params.Subject, "by": v.By, "after": v.Params.After, "about": v.Params.Before}
			k, link := key, "/dates?year="+v.RelatedID
			switch {
			case kind == yearparts.KindOpen && v.Params.After != "":
				k = i18n.NoticeDatesPartOpenUntil
			case kind == yearparts.KindWithdrawn:
				link = "/dates"
			case kind == yearparts.KindFeedback:
				link = "/dates/preview?year=" + v.RelatedID
				if v.Params.Before != "" {
					k = i18n.NoticeDatesPartFeedbackOn
				}
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicDates, nil), What: i18n.T(l, k, args), Link: link}
		}}
		if kind == yearparts.KindFeedback {
			r.View = authz.RoleSchoolAdmin
		}
		notices.Register(Category+kind, r)
	}
}

// EarlyPart is the dates as a part of the next school year that the team reads before its release (REQ-CUST-GOV-079, -080).
func (s *Service) EarlyPart() yearparts.Content { return early{s} }
