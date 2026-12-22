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
	// Subject the leaver's name, Message the planner's.
	KindStaffHandover = "core.staff_handover"
	// ExitOnlyAdmin as Params.Subject: the exit of the only school admin was moved on by a day.
	ExitOnlyAdmin = "\x1fonly_admin"
	// ExitReplaced as Params.After: the reader was the successor and is none any more; From names the new one.
	ExitReplaced = "REPLACED"
	// CoachLeaves as Params.Subject of KindCoachChanged: the coach before leaves the school.
	CoachLeaves = "\x1fleaves"
)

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
		if p.Subject == ExitOnlyAdmin {
			key = i18n.NoticeExitOnlyAdmin
		}
		t.What = i18n.T(l, key, params)
		return t
	}
	key := pick(i18n.NoticeExitPlanned, i18n.NoticeExitChanged, i18n.NoticeExitLifted)
	if p.After == ExitReplaced {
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
	{"modules", i18n.NoticePartModule, i18n.NoticePartModules},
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
	if len(items) == 0 {
		t.What = i18n.T(l, i18n.NoticeHandoverNothing, nil)
		return t
	}
	list := items[len(items)-1]
	if len(items) > 1 {
		list = strings.Join(items[:len(items)-1], ", ") + i18n.T(l, i18n.NoticeHandoverAnd, nil) + list
	}
	t.What = i18n.T(l, i18n.NoticeHandover, map[string]string{"items": list})
	return t
}
