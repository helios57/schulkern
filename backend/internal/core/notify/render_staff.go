package notify

import (
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindStaffPlan, KindStaffDay and KindStaffAway: the staff plan (slice 7B.2, REQ-CUST-GOV-055), each about the reader's own account. The first
// goes to the person: Params.From the first day of her week, After "ended" when she is in no plan from then on. The others go to the person when
// the office made the change, else to the office with her name in Params.Subject: a day as "2027-01-12|3" in Before (3 the afternoon) with
// "place" (Message the site), "nowhere" or "planned" in After; an absence as "2027-01-13|2027-01-15|111" in Before and After. Never a reason.
const (
	KindStaffPlan = "core.staff_plan"
	KindStaffDay  = "core.staff_day"
	KindStaffAway = "core.staff_away"
	// KindVisit: an announced visit (slice 7B.8, REQ-CUST-GOV-056), to its team, with the visit as the other record: the text takes the name from it while
	// it exists. Params.Subject says what (tomorrow, day, changed, cancelled; "+none" when no team is planned), Before is the visit as
	// "2027-01-14|110|Orientierungsschule Lernwil", for a change as it was, and After as it is.
	KindVisit = "core.visit"
)

// The pages of the staff plan (slice 7B.2): the office's table, and everybody's own week.
const (
	staffPlanPath = "/people/staff-plan"
	myStaffPath   = "/my-staff-week"
)

var staffParts = map[string]i18n.Key{"1": i18n.NoticeStaffPartMorning, "2": i18n.NoticeStaffPartMidday, "3": i18n.NoticeStaffPartAfter}

// renderStaff: "Dein Einsatzplan ab 11.01.2027 ist eingetragen.", "Dein Einsatz am 12.01.2027, Nachmittag: in Spielhausen.", and for the office
// "Lukas Meier ist weg: 13.01.2027 bis 15.01.2027." (REQ-CUST-GOV-055). Params.Subject is the name for the office, empty for the person herself.
func renderStaff(l i18n.Locale, v View) Text {
	p := v.Params
	t := Text{Topic: i18n.T(l, i18n.NoticeTopicStaff, nil), Link: myStaffPath}
	own := p.Subject == ""
	if !own && v.Reader.Roles&authz.Office != 0 {
		t.Link = staffPlanPath
	}
	pick := func(mine, others i18n.Key) i18n.Key {
		if own {
			return mine
		}
		return others
	}
	args := map[string]string{"name": p.Subject, "date": p.From}
	switch v.Kind {
	case KindStaffPlan:
		text := i18n.NoticeStaffPlan
		if p.After != "" {
			text = i18n.NoticeStaffPlanEnded
		}
		t.What = i18n.T(l, text, args)
	case KindStaffDay:
		day, part, _ := strings.Cut(p.Before, "|")
		args["date"], args["part"] = plainDay(day), i18n.T(l, staffParts[part], nil)
		switch {
		case p.After == "planned":
			args["what"] = i18n.T(l, i18n.NoticeStaffDayPlanned, nil)
		case p.After == "nowhere":
			args["what"] = i18n.T(l, i18n.NoticeStaffDayNowhere, nil)
		case p.Message != "":
			args["what"] = i18n.T(l, i18n.NoticeStaffDayThere, map[string]string{"site": p.Message})
		default: // a school without sites
			args["what"] = i18n.T(l, i18n.NoticeStaffDayAtSchool, nil)
		}
		t.What = i18n.T(l, pick(i18n.NoticeStaffDayOwn, i18n.NoticeStaffDay), args)
	default:
		args["before"], args["days"] = staffDays(l, p.Before), staffDays(l, p.After)
		switch {
		case p.After == "":
			t.What = i18n.T(l, pick(i18n.NoticeStaffBackOwn, i18n.NoticeStaffBack), args)
			return t
		case p.Before != "" && p.Before != p.After:
			args["days"] = i18n.T(l, i18n.NoticeStaffAwayMoved, args)
		}
		t.What = i18n.T(l, pick(i18n.NoticeStaffAwayOwn, i18n.NoticeStaffAway), args)
	}
	return t
}

// staffDays writes "2027-01-13|2027-01-15|111" as "13.01.2027–15.01.2027", with the parts when they are not whole days.
func staffDays(l i18n.Locale, period string) string {
	f := strings.Split(period, "|")
	if len(f) != 3 {
		return ""
	}
	text := plainDay(f[0])
	if f[1] != f[0] {
		text += "–" + plainDay(f[1])
	}
	if f[2] == "111" {
		return text
	}
	var parts []string
	for i, c := range f[2] {
		if c == '1' {
			parts = append(parts, i18n.T(l, staffParts[string(rune('1'+i))], nil))
		}
	}
	return text + " (" + strings.Join(parts, ", ") + ")"
}

func plainDay(iso string) string {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	return d.Format("02.01.2006")
}
