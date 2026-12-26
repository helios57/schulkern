package i18n

// The notices about the parts of the next school year that name children (REQ-CUST-GOV-079, -080): {part} is one of the two parts with its {year}.
const (
	NoticeTopicNextYear  Key = "notice.topic.next_year"
	PartCoaches          Key = "year_part.coaches"
	PartClasses          Key = "year_part.classes"
	NoticePartOpen       Key = "notice.year_part.open"
	NoticePartOpenUntil  Key = "notice.year_part.open_until"
	NoticePartWithdrawn  Key = "notice.year_part.withdrawn"
	NoticePartDeadline   Key = "notice.year_part.deadline"
	NoticePartNews       Key = "notice.year_part.news"
	NoticePartTold       Key = "notice.year_part.told"
	NoticePartReminder   Key = "notice.year_part.reminder"
	NoticePartFeedback   Key = "notice.year_part.feedback"
	NoticePartFeedbackOn Key = "notice.year_part.feedback_on"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func yearPartsCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicNextYear:  "Nächstes Schuljahr",
			PartCoaches:          "Coaches {year}",
			PartClasses:          "Klassen {year}",
			NoticePartOpen:       "{part}: Die Einteilung ist für dich bereit. Bitte schau sie an und bestätige sie.",
			NoticePartOpenUntil:  "{part}: Die Einteilung ist für dich bereit. Bitte schau sie an und bestätige sie bis am {after}.",
			NoticePartWithdrawn:  "{part}: Die Einteilung ist noch nicht so weit, du siehst sie im Moment nicht mehr.",
			NoticePartDeadline:   "{part}: Bitte bestätige die Einteilung bis am {after}.",
			NoticePartNews:       "{part}: Die Einteilung hat sich geändert, bitte bestätige sie:\n{after}",
			NoticePartTold:       "{part}: Die Einteilung hat sich geändert:\n{after}",
			NoticePartReminder:   "{part}: Du hast die Einteilung noch nicht bestätigt (Frist {after}).",
			NoticePartFeedback:   "{part}: {by} hat eine Rückmeldung geschrieben.",
			NoticePartFeedbackOn: "{part}: {by} hat eine Rückmeldung zu {about} geschrieben.",
		},
		FrCH: {
			NoticeTopicNextYear:  "Prochaine année scolaire",
			PartCoaches:          "Coachs {year}",
			PartClasses:          "Classes {year}",
			NoticePartOpen:       "{part}: la répartition est prête pour toi. Regarde-la et confirme-la.",
			NoticePartOpenUntil:  "{part}: la répartition est prête pour toi. Regarde-la et confirme-la jusqu'au {after}.",
			NoticePartWithdrawn:  "{part}: la répartition n'est pas encore prête, tu ne la vois plus pour le moment.",
			NoticePartDeadline:   "{part}: confirme la répartition jusqu'au {after}.",
			NoticePartNews:       "{part}: la répartition a changé, à confirmer:\n{after}",
			NoticePartTold:       "{part}: la répartition a changé:\n{after}",
			NoticePartReminder:   "{part}: tu n'as pas encore confirmé la répartition (délai {after}).",
			NoticePartFeedback:   "{part}: {by} a écrit un retour.",
			NoticePartFeedbackOn: "{part}: {by} a écrit un retour sur {about}.",
		},
		ItCH: {
			NoticeTopicNextYear:  "Prossimo anno scolastico",
			PartCoaches:          "Coach {year}",
			PartClasses:          "Classi {year}",
			NoticePartOpen:       "{part}: la suddivisione è pronta per te. Guardala e confermala.",
			NoticePartOpenUntil:  "{part}: la suddivisione è pronta per te. Guardala e confermala entro il {after}.",
			NoticePartWithdrawn:  "{part}: la suddivisione non è ancora pronta, per ora non la vedi più.",
			NoticePartDeadline:   "{part}: conferma la suddivisione entro il {after}.",
			NoticePartNews:       "{part}: la suddivisione è cambiata, da confermare:\n{after}",
			NoticePartTold:       "{part}: la suddivisione è cambiata:\n{after}",
			NoticePartReminder:   "{part}: non hai ancora confermato la suddivisione (termine {after}).",
			NoticePartFeedback:   "{part}: {by} ha scritto un riscontro.",
			NoticePartFeedbackOn: "{part}: {by} ha scritto un riscontro su {about}.",
		},
		En: {
			NoticeTopicNextYear:  "Next school year",
			PartCoaches:          "Coaches {year}",
			PartClasses:          "Classes {year}",
			NoticePartOpen:       "{part}: the allocation is ready for you. Please look at it and confirm it.",
			NoticePartOpenUntil:  "{part}: the allocation is ready for you. Please look at it and confirm it by {after}.",
			NoticePartWithdrawn:  "{part}: the allocation is not ready yet, you do not see it for now.",
			NoticePartDeadline:   "{part}: please confirm the allocation by {after}.",
			NoticePartNews:       "{part}: the allocation changed, please confirm it:\n{after}",
			NoticePartTold:       "{part}: the allocation changed:\n{after}",
			NoticePartReminder:   "{part}: you have not confirmed the allocation yet (deadline {after}).",
			NoticePartFeedback:   "{part}: {by} wrote back.",
			NoticePartFeedbackOn: "{part}: {by} wrote back about {about}.",
		},
	}
}
