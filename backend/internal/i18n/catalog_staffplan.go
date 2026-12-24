package i18n

// The notices of the staff plan (slice 7B.2, REQ-CUST-GOV-055).
const (
	// NoticeTopicStaff is the topic of the neutral email of the notices.
	NoticeTopicStaff Key = "notice.topic.staff"
	// NoticeStaffPlan: the person's week holds from {date}; NoticeStaffPlanEnded: she is in no plan from {date} on.
	NoticeStaffPlan      Key = "notice.staff_plan"
	NoticeStaffPlanEnded Key = "notice.staff_plan_ended"
	// NoticeStaffDayOwn: the office changed a part of a day of the reader; NoticeStaffDay: {name} changed her own. {what} is one of the next four.
	NoticeStaffDayOwn     Key = "notice.staff_day_own"
	NoticeStaffDay        Key = "notice.staff_day"
	NoticeStaffDayPlanned Key = "notice.staff_day_planned"
	NoticeStaffDayNowhere Key = "notice.staff_day_nowhere"
	NoticeStaffDayThere   Key = "notice.staff_day_there"
	// NoticeStaffDayAtSchool: there, in a school without sites.
	NoticeStaffDayAtSchool Key = "notice.staff_day_at_school"
	// NoticeStaffAwayOwn: the office entered that the reader is away; NoticeStaffAway: {name} entered it herself. {days} are the days with their parts.
	NoticeStaffAwayOwn     Key = "notice.staff_away_own"
	NoticeStaffAway        Key = "notice.staff_away"
	NoticeStaffAwayMoved   Key = "notice.staff_away_moved"
	NoticeStaffBackOwn     Key = "notice.staff_back_own"
	NoticeStaffBack        Key = "notice.staff_back"
	NoticeStaffPartMorning Key = "notice.staff_part.1"
	NoticeStaffPartMidday  Key = "notice.staff_part.2"
	NoticeStaffPartAfter   Key = "notice.staff_part.3"
)

func init() {
	for locale, texts := range staffPlanCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var staffPlanCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicStaff:       "Einsatzplan",
		NoticeStaffPlan:        "Dein Einsatzplan ab {date} ist eingetragen.",
		NoticeStaffPlanEnded:   "Ab {date} stehst du nicht mehr im Einsatzplan.",
		NoticeStaffDayOwn:      "Dein Einsatz am {date}, {part}: {what}.",
		NoticeStaffDay:         "{name}, {date}, {part}: {what}.",
		NoticeStaffDayPlanned:  "wie im Plan",
		NoticeStaffDayNowhere:  "nicht da",
		NoticeStaffDayThere:    "in {site}",
		NoticeStaffDayAtSchool: "da",
		NoticeStaffAwayOwn:     "Du bist als weg eingetragen: {days}.",
		NoticeStaffAway:        "{name} ist weg: {days}.",
		NoticeStaffAwayMoved:   "{days} (vorher {before})",
		NoticeStaffBackOwn:     "Du bist nicht mehr als weg eingetragen: {before}.",
		NoticeStaffBack:        "{name} ist nicht mehr weg: {before}.",
		NoticeStaffPartMorning: "Vormittag",
		NoticeStaffPartMidday:  "Mittag",
		NoticeStaffPartAfter:   "Nachmittag",
	},
	FrCH: {
		NoticeTopicStaff:       "Plan de présence",
		NoticeStaffPlan:        "Ton plan de présence dès le {date} est saisi.",
		NoticeStaffPlanEnded:   "Dès le {date}, tu ne figures plus dans le plan de présence.",
		NoticeStaffDayOwn:      "Ta présence du {date}, {part} : {what}.",
		NoticeStaffDay:         "{name}, {date}, {part} : {what}.",
		NoticeStaffDayPlanned:  "comme prévu",
		NoticeStaffDayNowhere:  "pas là",
		NoticeStaffDayThere:    "à {site}",
		NoticeStaffDayAtSchool: "là",
		NoticeStaffAwayOwn:     "Tu es noté(e) absent(e) : {days}.",
		NoticeStaffAway:        "{name} est absent(e) : {days}.",
		NoticeStaffAwayMoved:   "{days} (avant : {before})",
		NoticeStaffBackOwn:     "Tu n'es plus noté(e) absent(e) : {before}.",
		NoticeStaffBack:        "{name} n'est plus absent(e) : {before}.",
		NoticeStaffPartMorning: "matin",
		NoticeStaffPartMidday:  "midi",
		NoticeStaffPartAfter:   "après-midi",
	},
	ItCH: {
		NoticeTopicStaff:       "Piano di presenza",
		NoticeStaffPlan:        "Il tuo piano di presenza dal {date} è registrato.",
		NoticeStaffPlanEnded:   "Dal {date} non sei più nel piano di presenza.",
		NoticeStaffDayOwn:      "La tua presenza del {date}, {part}: {what}.",
		NoticeStaffDay:         "{name}, {date}, {part}: {what}.",
		NoticeStaffDayPlanned:  "come nel piano",
		NoticeStaffDayNowhere:  "non c'è",
		NoticeStaffDayThere:    "a {site}",
		NoticeStaffDayAtSchool: "c'è",
		NoticeStaffAwayOwn:     "Risulti assente: {days}.",
		NoticeStaffAway:        "{name} è assente: {days}.",
		NoticeStaffAwayMoved:   "{days} (prima {before})",
		NoticeStaffBackOwn:     "Non risulti più assente: {before}.",
		NoticeStaffBack:        "{name} non è più assente: {before}.",
		NoticeStaffPartMorning: "mattina",
		NoticeStaffPartMidday:  "mezzogiorno",
		NoticeStaffPartAfter:   "pomeriggio",
	},
	En: {
		NoticeTopicStaff:       "Staff plan",
		NoticeStaffPlan:        "Your staff plan from {date} is entered.",
		NoticeStaffPlanEnded:   "From {date} on you are no longer in the staff plan.",
		NoticeStaffDayOwn:      "Your {part} on {date}: {what}.",
		NoticeStaffDay:         "{name}, {date}, {part}: {what}.",
		NoticeStaffDayPlanned:  "as planned",
		NoticeStaffDayNowhere:  "not there",
		NoticeStaffDayThere:    "at {site}",
		NoticeStaffDayAtSchool: "there",
		NoticeStaffAwayOwn:     "You are entered as away: {days}.",
		NoticeStaffAway:        "{name} is away: {days}.",
		NoticeStaffAwayMoved:   "{days} (before: {before})",
		NoticeStaffBackOwn:     "You are no longer entered as away: {before}.",
		NoticeStaffBack:        "{name} is no longer away: {before}.",
		NoticeStaffPartMorning: "morning",
		NoticeStaffPartMidday:  "midday",
		NoticeStaffPartAfter:   "afternoon",
	},
}
