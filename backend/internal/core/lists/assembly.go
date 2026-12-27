package lists

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// EarlyCoaches is which coach has which child of the next school year, as a part that the team reads before its release.
func EarlyCoaches() yearparts.Content { return early{yearparts.Coaches} }

// EarlyClasses is the classes of the next school year with their children, as such a part.
func EarlyClasses() yearparts.Content { return early{yearparts.Classes} }

func (e early) Category() string {
	if e.part == yearparts.Coaches {
		return CategoryCoaches
	}
	return CategoryClasses
}

// Register registers the texts of the notices about the two parts. They go to the team; what names children disappears for a reader whom a pickup restriction
// names for one of them (notify.Renderer.Children).
func Register(notices *notify.Registry) {
	for _, e := range []early{{yearparts.Coaches}, {yearparts.Classes}} {
		what, page, part := i18n.PartCoaches, "/lists/coaches", "coaches"
		if e.part == yearparts.Classes {
			what, page, part = i18n.PartClasses, "/lists/classes", "classes"
		}
		for kind, key := range map[string]i18n.Key{yearparts.KindOpen: i18n.NoticePartOpen, yearparts.KindWithdrawn: i18n.NoticePartWithdrawn,
			yearparts.KindDeadline: i18n.NoticePartDeadline, yearparts.KindNews: i18n.NoticePartNews, yearparts.KindTold: i18n.NoticePartTold,
			yearparts.KindReminder: i18n.NoticePartReminder, yearparts.KindFeedback: i18n.NoticePartFeedback} {
			notify.RegisterTopic(e.Category()+kind, i18n.NoticeTopicNextYear)
			names := kind == yearparts.KindNews || kind == yearparts.KindTold || kind == yearparts.KindFeedback
			r := notify.Renderer{View: authz.StaffRoles, Children: names, Render: func(l i18n.Locale, v notify.View) notify.Text {
				args := map[string]string{"part": i18n.T(l, what, map[string]string{"year": v.Params.Subject}), "by": v.By, "after": v.Params.After, "about": v.Params.Before}
				k, link := key, page+"?year="+v.RelatedID
				switch {
				case kind == yearparts.KindOpen && v.Params.After != "":
					k = i18n.NoticePartOpenUntil
				case kind == yearparts.KindWithdrawn:
					link = page
				case kind == yearparts.KindFeedback:
					link = "/school-year/team/" + part + "?year=" + v.RelatedID
					if v.Params.Before != "" {
						k = i18n.NoticePartFeedbackOn
					}
				}
				return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicNextYear, nil), What: i18n.T(l, k, args), Link: link}
			}}
			if kind == yearparts.KindFeedback {
				r.View = authz.RoleSchoolAdmin
			}
			notices.Register(e.Category()+kind, r)
		}
	}
}

// NewService returns the service. hooks may be nil.
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, hooks *duty.Hooks) *Service {
	return &Service{pool: pool, clock: c, log: log, duty: hooks}
}
