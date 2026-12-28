package notify

import (
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of a staff member's exit (slice 5C.3; UJ-11.S4, S41; PROFILES §3, "An exit of a staff member planned").
const (
	// KindStaffExit: an exit was planned, changed or lifted. The leaver reads it as her own (the related account is the
	// reader), the successor as hers to take over. Params.Before and After are the last days (2006-01-02; Before empty for
	// a new plan, After for a lifted one), Subject the leaver's name, From the successor's, Message the planner's.
	KindStaffExit = "core.staff_exit"
	// KindStaffHandover: on the day the successor reads what she took over: Params.After "coachees=10;offerings=6",
	// Subject the leaver's name, Message the planner's. With Params.Before one of the Handover reasons the reader took over
	// what the successor, Params.From, could not; with HandoverOpen a school admin reads what nobody took over.
	KindStaffHandover = "core.staff_handover"
	// ExitOnlyAdmin as Params.From: the exit of the only school admin who can act was moved on by a day.
	ExitOnlyAdmin = "\x1fonly_admin"
	// ExitAccessOpen as Params.From: the access of the leaver could not be ended at the end of her last day, Params.After.
	ExitAccessOpen = "\x1faccess_open"
	// Why something did not go to the successor: she has no working account, she is not of the staff any more, or it could
	// not be given to her.
	HandoverLocked = "LOCKED"
	HandoverGone   = "GONE"
	HandoverFailed = "FAILED"
	HandoverOpen   = "OPEN"
	// ExitReplaced as Params.After: the reader was the successor and is none any more; From names the new one.
	ExitReplaced = "REPLACED"
	// CoachLeaves as Params.Subject of KindCoachChanged: the coach before leaves the school.
	CoachLeaves = "\x1fleaves"
)

// KindRoleDays tells the school admins of the days of somebody's roles (REQ-CUST-GOV-066; the related account is hers, Params.Subject her name): her last
// role ends after the day Params.After ("": not any more), before that Params.Before. With RoleDaysFailed as Params.From a role did not begin or end on
// the day Params.After.
const (
	KindRoleDays   = "core.role_days"
	RoleDaysFailed = "\x1ffailed"
)

func renderRoleDays(l i18n.Locale, v View) Text {
	p := v.Params
	key := i18n.NoticeRoleDaysPlanned
	switch {
	case p.From == RoleDaysFailed:
		key = i18n.NoticeRoleDaysFailed
	case p.After == "":
		key = i18n.NoticeRoleDaysLifted
	case p.Before != "":
		key = i18n.NoticeRoleDaysChanged
	}
	params := map[string]string{"name": p.Subject, "before": exitDay(p.Before), "day": exitDay(p.After)}
	return Text{Topic: i18n.T(l, i18n.NoticeTopicRoleDays, params), Link: "/people/" + v.RelatedID, What: i18n.T(l, key, params)}
}

func renderExit(l i18n.Locale, v View) Text {
	p := v.Params
	own := v.RelatedID == v.Reader.UserID
	params := map[string]string{"name": p.Subject, "successor": p.From, "before": exitDay(p.Before), "day": exitDay(p.After)}
	pick := func(planned, changed, lifted i18n.Key) i18n.Key {
		switch {
		case p.After == "":
			return lifted
		case p.Before != "" && p.Before != p.After:
			return changed
		}
		return planned
	}
	if own {
		t := Text{Topic: i18n.T(l, i18n.NoticeTopicExitOwn, nil), Link: "/account"}
		key := pick(i18n.NoticeExitOwnPlanned, i18n.NoticeExitOwnChanged, i18n.NoticeExitOwnLifted)
		if p.From == ExitOnlyAdmin {
			key = i18n.NoticeExitOnlyAdmin
		}
		t.What = i18n.T(l, key, params)
		return t
	}
	key := pick(i18n.NoticeExitPlanned, i18n.NoticeExitChanged, i18n.NoticeExitLifted)
	switch {
	case p.From == ExitAccessOpen:
		return Text{Topic: i18n.T(l, i18n.NoticeTopicExit, params), Link: "/people/" + v.RelatedID, What: i18n.T(l, i18n.NoticeExitAccessOpen, params)}
	case p.From == ExitOnlyAdmin:
		return Text{Topic: i18n.T(l, i18n.NoticeTopicExit, params), Link: "/people/" + v.RelatedID, What: i18n.T(l, i18n.NoticeExitOnlyAdminOther, params)}
	case p.After == ExitReplaced:
		key = i18n.NoticeExitReplaced
	}
	return Text{Topic: i18n.T(l, i18n.NoticeTopicExit, params), Link: "/", What: i18n.T(l, key, params)}
}

// exitDay is a stored day as the notice shows it: 15.01.2027.
func exitDay(text string) string {
	t, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return ""
	}
	return t.Format("02.01.2006")
}

// parts are the kinds of what is handed over, in the order the notice lists them, with their texts for one and for more.
var parts = []struct {
	kind      string
	one, many i18n.Key
}{
	{"classes", i18n.NoticePartClass, i18n.NoticePartClasses},
	{"coachees", i18n.NoticePartCoachee, i18n.NoticePartCoachees},
	{"offerings", i18n.NoticePartOffering, i18n.NoticePartOfferings},
	{"sheets", i18n.NoticePartSheet, i18n.NoticePartSheets},
	{"modules", i18n.NoticePartModule, i18n.NoticePartModules},
	{"special_offerings", i18n.NoticePartSpecial, i18n.NoticePartSpecials},
	{"deputies", i18n.NoticePartDeputy, i18n.NoticePartDeputies},
}

func renderHandover(l i18n.Locale, v View) Text {
	counts := map[string]string{}
	for _, item := range strings.Split(v.Params.After, ";") {
		if kind, n, ok := strings.Cut(item, "="); ok {
			counts[kind] = n
		}
	}
	var items []string
	for _, p := range parts {
		n, ok := counts[p.kind]
		if !ok {
			continue
		}
		key := p.many
		if n == "1" {
			key = p.one
		}
		items = append(items, i18n.T(l, key, map[string]string{"n": n}))
	}
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicHandover, map[string]string{"name": v.Params.Subject}), Link: "/"}
	open := v.Params.Before == HandoverOpen
	if open {
		t.Link = "/people/" + v.RelatedID
	}
	if len(items) == 0 {
		if open {
			t.What = i18n.T(l, i18n.NoticeHandoverOpenAll, nil)
			return t
		}
		t.What = i18n.T(l, i18n.NoticeHandoverNothing, nil)
		return t
	}
	list := items[len(items)-1]
	if len(items) > 1 {
		list = strings.Join(items[:len(items)-1], ", ") + i18n.T(l, i18n.NoticeHandoverAnd, nil) + list
	}
	key := i18n.NoticeHandover
	switch v.Params.Before {
	case HandoverOpen:
		key = i18n.NoticeHandoverOpen
	case HandoverLocked:
		key = i18n.NoticeHandoverLocked
	case HandoverGone:
		key = i18n.NoticeHandoverGone
	case HandoverFailed:
		key = i18n.NoticeHandoverFailed
	}
	t.What = i18n.T(l, key, map[string]string{"items": list, "successor": v.Params.From})
	return t
}
