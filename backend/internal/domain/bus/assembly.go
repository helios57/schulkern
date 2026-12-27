package bus

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Usage is the feature's settings.Usage.
func Usage() settings.Usage { return usage{} }

// Effects is what the bus says about an absence before it is reported (presence.Effects): the child has a ride on one of these half-days, and
// nobody tells the driver by himself, so whoever reports the child absent does.
func Effects() presence.Effects { return effects{} }

// NewService returns the service.
func NewService(run command.Runner) *Service { return &Service{run: run} }

// Renderers are the texts of the notices in the notification list. A renderer keeps nothing from one entry to the next.
func Renderers() map[string]notify.Renderer {
	family := func(set, none i18n.Key) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Whereabouts: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"rides": text(l, v.Params.After), "route": v.Params.Subject, "from": v.Params.From, "message": v.Params.Message}
			if v.Student != nil {
				args["student"] = v.Student.FirstName
			}
			key := set
			if args["rides"] == "" {
				key = none
			}
			what := i18n.T(l, key, args)
			if v.Params.Message != "" {
				what += " " + i18n.T(l, i18n.NoticeBusMessage, args)
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicBus, nil), What: what, Link: "/"}
		}}
	}
	own := func(key, until i18n.Key) notify.Renderer {
		return notify.Renderer{Render: func(l i18n.Locale, v notify.View) notify.Text {
			key := key
			if v.Params.Before != "" {
				key = until
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicBus, nil), Link: "/",
				What: i18n.T(l, key, map[string]string{"route": v.Params.Subject, "child": fullName(v.Student), "from": v.Params.From, "last": v.Params.Before})}
		}}
	}
	halfDays := notify.Renderer{AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicBus, nil), Link: "/bus",
			What: i18n.T(l, i18n.NoticeBusHalfDays, map[string]string{"student": fullName(v.Student), "from": v.Params.From, "rides": plain(l, v.Params.After)})}
	}}
	return map[string]notify.Renderer{
		KindRidesSet:     family(i18n.NoticeBusRides, i18n.NoticeBusNoRides),
		KindRouteChanged: family(i18n.NoticeBusRouteChanged, i18n.NoticeBusRouteChanged),
		KindDriverRides:  own(i18n.NoticeBusDriverRides, i18n.NoticeBusDriverRidesUntil),
		KindDriverRoute:  own(i18n.NoticeBusDriverRoute, ""),
		KindDriverSet:    own(i18n.NoticeBusDriverSet, ""),
		KindDriverUnset:  own(i18n.NoticeBusDriverUnset, ""),
		KindHalfDays:     halfDays,
		KindDriverEnds:   own(i18n.NoticeBusDriverEnds, i18n.NoticeBusDriverOver),
	}
}

// RegisterTopics names the topic of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicBus)
	}
}
