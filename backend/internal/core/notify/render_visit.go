package notify

import (
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

// renderVisit: "Morgen Besuch, Orientierungsschule Lernwil: Sara W., Vormittag und Mittag" (REQ-CUST-GOV-056). Once the visit is over the name is gone,
// and the entry reads "Besuch vom 14.01.2027".
func renderVisit(l i18n.Locale, v View) Text {
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicVisit, nil), Link: "/visits"}
	day, parts, where := visitOf(l, v.Params.Before)
	args := map[string]string{"name": v.Visitor, "date": plainDay(day), "parts": parts, "where": where, "what": joined(plainDay(day), parts, where)}
	mode, none := strings.CutSuffix(v.Params.Subject, "+none")
	switch {
	case v.Visitor == "":
		t.What = i18n.T(l, i18n.NoticeVisitOver, args)
		return t
	case mode == "cancelled":
		t.What = i18n.T(l, i18n.NoticeVisitCancelled, args)
		return t
	case mode == "changed":
		args["before"] = args["what"]
		day, parts, where = visitOf(l, v.Params.After)
		args["what"] = joined(plainDay(day), parts, where)
		t.What = i18n.T(l, i18n.NoticeVisitChanged, args)
		return t
	case mode == "tomorrow":
		args["when"] = i18n.T(l, i18n.NoticeVisitTomorrow, nil)
	default:
		args["when"] = i18n.T(l, i18n.NoticeVisitOn, args)
		if d, err := time.Parse(time.DateOnly, day); err == nil && d.Weekday() >= time.Monday && d.Weekday() <= time.Friday {
			args["weekday"] = i18n.T(l, i18n.MealWeekday(int(d.Weekday())), nil)
			args["when"] = i18n.T(l, i18n.NoticeVisitOnWeekday, args)
		}
	}
	key := i18n.NoticeVisit
	if where == "" {
		key = i18n.NoticeVisitNoPlace
	}
	t.What = i18n.T(l, key, args)
	if none {
		t.What += " " + i18n.T(l, i18n.NoticeVisitNoTeam, nil)
	}
	return t
}

// visitOf reads "2027-01-14|110|Orientierungsschule Lernwil": the day, "Vormittag und Mittag" and the place.
func visitOf(l i18n.Locale, stored string) (day, parts, where string) {
	f := strings.SplitN(stored, "|", 3)
	if len(f) != 3 {
		return "", "", ""
	}
	var names []string
	for i, c := range f[1] {
		if c == '1' {
			names = append(names, i18n.T(l, staffParts[string(rune('1'+i))], nil))
		}
	}
	parts = strings.Join(names, ", ")
	if n := len(names); n > 1 {
		parts = strings.Join(names[:n-1], ", ") + " " + i18n.T(l, i18n.NoticeVisitAnd, nil) + " " + names[n-1]
	}
	return f[0], parts, f[2]
}

// joined leaves out what is empty.
func joined(texts ...string) string {
	var out []string
	for _, t := range texts {
		if t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, ", ")
}
