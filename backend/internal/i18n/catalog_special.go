package i18n

// The notices about special days and weeks (issue #562, REQ-CUST-ACAD-111, REQ-CUST-ACAD-112). {title} is the special day or the offering.
const (
	NoticeTopicSpecial           Key = "notice.topic_special"
	NoticeSpecialReleased        Key = "notice.special_released"
	NoticeSpecialReleasedWindow  Key = "notice.special_released_window"
	NoticeSpecialChanged         Key = "notice.special_changed"
	NoticeSpecialWindow          Key = "notice.special_window"
	NoticeSpecialEnded           Key = "notice.special_ended"
	NoticeSpecialConfirmed       Key = "notice.special_confirmed"
	NoticeSpecialWaitlisted      Key = "notice.special_waitlisted"
	NoticeSpecialRemoved         Key = "notice.special_removed"
	NoticeSpecialOfferingChanged Key = "notice.special_offering_changed"
	NoticeSpecialOfferingGone    Key = "notice.special_offering_gone"
	NoticeSpecialPending         Key = "notice.special_pending"
	NoticeSpecialDropped         Key = "notice.special_dropped"
	NoticeSpecialUndropped       Key = "notice.special_undropped"
	NoticeSpecialTeacher         Key = "notice.special_teacher"
	NoticeSpecialTeacherGone     Key = "notice.special_teacher_gone"
	NoticeSpecialDayChanged      Key = "notice.special_day_changed"
	NoticeSpecialDayGone         Key = "notice.special_day_gone"
	NoticeSpecialCover           Key = "notice.special_cover"
	NoticeSpecialCoverGone       Key = "notice.special_cover_gone"
	NoticeSpecialOpen            Key = "notice.special_open"
	NoticeSpecialKept            Key = "notice.special_kept"
	NoticeSpecialUnkept          Key = "notice.special_unkept"
	NoticeToSpecialDays          Key = "notice.to.special_days"
	NoticeToSpecialDay           Key = "notice.to.special_day"
)

func specialCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicSpecial:           "Spezialtage",
			NoticeSpecialReleased:        "{name}: «{title}», {after}. An diesen Tagen gilt dieser Plan statt des üblichen.",
			NoticeSpecialReleasedWindow:  "{name}: «{title}», {after}. An diesen Tagen gilt dieser Plan statt des üblichen. Einschreiben von {from} bis {until}.",
			NoticeSpecialChanged:         "{name}: Neu gilt «{title}», {after} (bisher {before}).",
			NoticeSpecialWindow:          "{name}: Für «{title}», {after}, könnt ihr neu von {from} bis {until} einschreiben.",
			NoticeSpecialEnded:           "{name}: «{title}», {after}, gilt nicht mehr. Es gilt wieder der übliche Plan.",
			NoticeSpecialConfirmed:       "{name} hat einen Platz in «{title}» ({before}).",
			NoticeSpecialWaitlisted:      "{name} steht auf der Warteliste von «{title}» ({before}).",
			NoticeSpecialRemoved:         "{name} ist nicht mehr in «{title}» ({before}).",
			NoticeSpecialOfferingChanged: "{name}: Neu ist es {after} (bisher {before}).",
			NoticeSpecialOfferingGone:    "{name}: {before} findet nicht statt.",
			NoticeSpecialPending:         "{name} möchte in «{title}» ({before}). Bitte einschreiben oder ablehnen.",
			NoticeSpecialDropped:         "{name}: «{title}» am {from}, {before}, fällt aus.",
			NoticeSpecialUndropped:       "{name}: «{title}» am {from}, {before}, findet statt.",
			NoticeSpecialTeacher:         "Du leitest «{title}» ({before}).",
			NoticeSpecialTeacherGone:     "Du leitest «{title}» ({before}) nicht mehr.",
			NoticeSpecialDayChanged:      "«{title}», {before}, wurde geändert. Bitte sieh dein Angebot an.",
			NoticeSpecialDayGone:         "«{title}», {before}, wurde gelöscht, mit allen Angeboten.",
			NoticeSpecialCover:           "«{title}» am {from}, {before}: Die Vertretung übernimmt {extra}.",
			NoticeSpecialCoverGone:       "«{title}» am {from}, {before}: Es braucht keine Vertretung durch {extra} mehr.",
			NoticeSpecialOpen:            "«{title}» am {from}, {before}: {extra} kann die Vertretung nicht mehr übernehmen. Es braucht einen neuen Entscheid.",
			NoticeSpecialKept:            "«{title}» am {from}, {before}, findet trotz des Spezialtags statt.",
			NoticeSpecialUnkept:          "«{title}» am {from}, {before}, fällt wegen des Spezialtags aus.",
			NoticeToSpecialDays:          "Zu den Spezialtagen",
			NoticeToSpecialDay:           "Zum Spezialtag",
		},
		FrCH: {
			NoticeTopicSpecial:           "Journées spéciales",
			NoticeSpecialReleased:        "{name} : « {title} », {after}. Ces jours-là, cet horaire remplace l'horaire habituel.",
			NoticeSpecialReleasedWindow:  "{name} : « {title} », {after}. Ces jours-là, cet horaire remplace l'horaire habituel. Inscription du {from} au {until}.",
			NoticeSpecialChanged:         "{name} : nouveau, « {title} », {after} (avant {before}).",
			NoticeSpecialWindow:          "{name} : pour « {title} », {after}, l'inscription est désormais ouverte du {from} au {until}.",
			NoticeSpecialEnded:           "{name} : « {title} », {after}, ne s'applique plus. L'horaire habituel est de nouveau valable.",
			NoticeSpecialConfirmed:       "{name} a une place dans « {title} » ({before}).",
			NoticeSpecialWaitlisted:      "{name} est sur la liste d'attente de « {title} » ({before}).",
			NoticeSpecialRemoved:         "{name} n'est plus dans « {title} » ({before}).",
			NoticeSpecialOfferingChanged: "{name} : nouveau, {after} (avant {before}).",
			NoticeSpecialOfferingGone:    "{name} : {before} n'a pas lieu.",
			NoticeSpecialPending:         "{name} aimerait participer à « {title} » ({before}). Merci d'inscrire ou de refuser.",
			NoticeSpecialDropped:         "{name} : « {title} » du {from}, {before}, n'a pas lieu.",
			NoticeSpecialUndropped:       "{name} : « {title} » du {from}, {before}, a lieu.",
			NoticeSpecialTeacher:         "Tu animes « {title} » ({before}).",
			NoticeSpecialTeacherGone:     "Tu n'animes plus « {title} » ({before}).",
			NoticeSpecialDayChanged:      "« {title} », {before}, a été modifié. Merci de vérifier ton offre.",
			NoticeSpecialDayGone:         "« {title} », {before}, a été supprimé avec toutes ses offres.",
			NoticeSpecialCover:           "« {title} » du {from}, {before} : {extra} assure le remplacement.",
			NoticeSpecialCoverGone:       "« {title} » du {from}, {before} : le remplacement par {extra} n'est plus nécessaire.",
			NoticeSpecialOpen:            "« {title} » du {from}, {before} : {extra} ne peut plus assurer le remplacement. Il faut une nouvelle décision.",
			NoticeSpecialKept:            "« {title} » du {from}, {before}, a lieu malgré la journée spéciale.",
			NoticeSpecialUnkept:          "« {title} » du {from}, {before}, n'a pas lieu à cause de la journée spéciale.",
			NoticeToSpecialDays:          "Vers les journées spéciales",
			NoticeToSpecialDay:           "Vers la journée spéciale",
		},
		ItCH: {
			NoticeTopicSpecial:           "Giornate speciali",
			NoticeSpecialReleased:        "{name}: «{title}», {after}. In questi giorni questo orario sostituisce quello abituale.",
			NoticeSpecialReleasedWindow:  "{name}: «{title}», {after}. In questi giorni questo orario sostituisce quello abituale. Iscrizione dal {from} al {until}.",
			NoticeSpecialChanged:         "{name}: ora vale «{title}», {after} (prima {before}).",
			NoticeSpecialWindow:          "{name}: per «{title}», {after}, l'iscrizione è ora aperta dal {from} al {until}.",
			NoticeSpecialEnded:           "{name}: «{title}», {after}, non vale più. Vale di nuovo l'orario abituale.",
			NoticeSpecialConfirmed:       "{name} ha un posto in «{title}» ({before}).",
			NoticeSpecialWaitlisted:      "{name} è in lista d'attesa per «{title}» ({before}).",
			NoticeSpecialRemoved:         "{name} non è più in «{title}» ({before}).",
			NoticeSpecialOfferingChanged: "{name}: ora {after} (prima {before}).",
			NoticeSpecialOfferingGone:    "{name}: {before} non ha luogo.",
			NoticeSpecialPending:         "{name} vorrebbe partecipare a «{title}» ({before}). Iscrivi o rifiuta, per favore.",
			NoticeSpecialDropped:         "{name}: «{title}» del {from}, {before}, non ha luogo.",
			NoticeSpecialUndropped:       "{name}: «{title}» del {from}, {before}, ha luogo.",
			NoticeSpecialTeacher:         "Conduci «{title}» ({before}).",
			NoticeSpecialTeacherGone:     "Non conduci più «{title}» ({before}).",
			NoticeSpecialDayChanged:      "«{title}», {before}, è stato modificato. Controlla la tua offerta, per favore.",
			NoticeSpecialDayGone:         "«{title}», {before}, è stato eliminato con tutte le offerte.",
			NoticeSpecialCover:           "«{title}» del {from}, {before}: la supplenza è di {extra}.",
			NoticeSpecialCoverGone:       "«{title}» del {from}, {before}: la supplenza di {extra} non serve più.",
			NoticeSpecialOpen:            "«{title}» del {from}, {before}: {extra} non può più fare la supplenza. Serve una nuova decisione.",
			NoticeSpecialKept:            "«{title}» del {from}, {before}, ha luogo nonostante la giornata speciale.",
			NoticeSpecialUnkept:          "«{title}» del {from}, {before}, non ha luogo a causa della giornata speciale.",
			NoticeToSpecialDays:          "Alle giornate speciali",
			NoticeToSpecialDay:           "Alla giornata speciale",
		},
		En: {
			NoticeTopicSpecial:           "Special days",
			NoticeSpecialReleased:        "{name}: “{title}”, {after}. On these days this timetable takes the place of the usual one.",
			NoticeSpecialReleasedWindow:  "{name}: “{title}”, {after}. On these days this timetable takes the place of the usual one. Enrol from {from} to {until}.",
			NoticeSpecialChanged:         "{name}: “{title}” is now on {after} (before: {before}).",
			NoticeSpecialWindow:          "{name}: enrolment for “{title}”, {after}, is now open from {from} to {until}.",
			NoticeSpecialEnded:           "{name}: “{title}”, {after}, no longer applies. The usual timetable holds again.",
			NoticeSpecialConfirmed:       "{name} has a place in “{title}” ({before}).",
			NoticeSpecialWaitlisted:      "{name} is on the waitlist of “{title}” ({before}).",
			NoticeSpecialRemoved:         "{name} is no longer in “{title}” ({before}).",
			NoticeSpecialOfferingChanged: "{name}: it is now {after} (before: {before}).",
			NoticeSpecialOfferingGone:    "{name}: {before} does not take place.",
			NoticeSpecialPending:         "{name} would like to join “{title}” ({before}). Please enrol or decline.",
			NoticeSpecialDropped:         "{name}: “{title}” on {from}, {before}, is cancelled.",
			NoticeSpecialUndropped:       "{name}: “{title}” on {from}, {before}, takes place.",
			NoticeSpecialTeacher:         "You lead “{title}” ({before}).",
			NoticeSpecialTeacherGone:     "You no longer lead “{title}” ({before}).",
			NoticeSpecialDayChanged:      "“{title}”, {before}, was changed. Please look at your offering.",
			NoticeSpecialDayGone:         "“{title}”, {before}, was deleted with all its offerings.",
			NoticeSpecialCover:           "“{title}” on {from}, {before}: {extra} stands in.",
			NoticeSpecialCoverGone:       "“{title}” on {from}, {before}: {extra} no longer needs to stand in.",
			NoticeSpecialOpen:            "“{title}” on {from}, {before}: {extra} can no longer stand in. A new decision is needed.",
			NoticeSpecialKept:            "“{title}” on {from}, {before}, takes place despite the special day.",
			NoticeSpecialUnkept:          "“{title}” on {from}, {before}, is cancelled because of the special day.",
			NoticeToSpecialDays:          "Go to the special days",
			NoticeToSpecialDay:           "Go to the special day",
		},
	}
}
