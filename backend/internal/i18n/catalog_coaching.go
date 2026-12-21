package i18n

// The texts of the coaching appointments (slice 2F.9d; REQ-CUST-ACAD-054, REQ-CUST-ACAD-023; UJ-16.S56, UJ-15.S49): the three
// notices to a student and her guardians and the card in the week plan PDF.
const (
	// NoticeCoachingNew takes {when} (weekday and time), {from} (the first day) and {coach}.
	NoticeCoachingNew Key = "notice.coaching_new"
	// NoticeCoachingChanged takes {old} and {when} (weekday and time), {from} and {coach}.
	NoticeCoachingChanged Key = "notice.coaching_changed"
	// NoticeCoachingRemoved takes {when}, {from} and {coach}.
	NoticeCoachingRemoved Key = "notice.coaching_removed"
	// PrintCoaching is the lead of a coaching card in the week plan.
	PrintCoaching Key = "print.coaching"
	// The repetitions printed on the card of an appointment that does not hold every week of the epoch.
	PrintCoachingWeekly   Key = "print.coaching.weekly"
	PrintCoachingBiweekly Key = "print.coaching.biweekly"
	PrintCoachingOnce     Key = "print.coaching.once"
)

func init() {
	for locale, texts := range coachingCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var coachingCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeCoachingNew:     "Neue Coaching-Zeit: {when}, ab {from} ({coach}).",
		NoticeCoachingChanged: "Coaching-Zeit geändert: {old} → {when}, ab {from} ({coach}).",
		NoticeCoachingRemoved: "Coaching-Termin entfällt: {when}, ab {from} ({coach}).",
		PrintCoaching:         "Coaching", PrintCoachingWeekly: "wöchentlich", PrintCoachingBiweekly: "alle zwei Wochen", PrintCoachingOnce: "einmal",
	},
	FrCH: {
		NoticeCoachingNew:     "Nouveau moment de coaching : {when}, dès le {from} ({coach}).",
		NoticeCoachingChanged: "Moment de coaching modifié : {old} → {when}, dès le {from} ({coach}).",
		NoticeCoachingRemoved: "Rendez-vous de coaching supprimé : {when}, dès le {from} ({coach}).",
		PrintCoaching:         "Coaching", PrintCoachingWeekly: "chaque semaine", PrintCoachingBiweekly: "toutes les deux semaines", PrintCoachingOnce: "une fois",
	},
	ItCH: {
		NoticeCoachingNew:     "Nuovo orario di coaching: {when}, dal {from} ({coach}).",
		NoticeCoachingChanged: "Orario di coaching modificato: {old} → {when}, dal {from} ({coach}).",
		NoticeCoachingRemoved: "Appuntamento di coaching annullato: {when}, dal {from} ({coach}).",
		PrintCoaching:         "Coaching", PrintCoachingWeekly: "ogni settimana", PrintCoachingBiweekly: "ogni due settimane", PrintCoachingOnce: "una volta",
	},
	En: {
		NoticeCoachingNew:     "New coaching time: {when}, from {from} ({coach}).",
		NoticeCoachingChanged: "Coaching time changed: {old} → {when}, from {from} ({coach}).",
		NoticeCoachingRemoved: "Coaching appointment cancelled: {when}, from {from} ({coach}).",
		PrintCoaching:         "Coaching", PrintCoachingWeekly: "weekly", PrintCoachingBiweekly: "every two weeks", PrintCoachingOnce: "once",
	},
}
