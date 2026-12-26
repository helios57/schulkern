package i18n

// The notices about a child who is missing after an alarm (slice 7B.5, REQ-CUST-SAFE-015). {after} is one of MissingAfter….
const (
	NoticeTopicMissing          Key = "notice.topic_missing"
	NoticeMissingOpened         Key = "notice.missing_opened"
	NoticeMissingParents        Key = "notice.missing_parents"
	NoticeMissingUndecided      Key = "notice.missing_undecided"
	NoticeMissingUnreached      Key = "notice.missing_unreached"
	NoticeMissingUnseen         Key = "notice.missing_unseen"
	NoticeMissingAgain          Key = "notice.missing_again"
	NoticeMissingPolice         Key = "notice.missing_police"
	NoticeMissingPoliceWait     Key = "notice.missing_police_wait"
	NoticeMissingWithParent     Key = "notice.missing_with_parent"
	NoticeMissingSeen           Key = "notice.missing_seen"
	NoticeMissingLeft           Key = "notice.missing_left"
	NoticeMissingClosed         Key = "notice.missing_closed"
	NoticeMissingClosedUntold   Key = "notice.missing_closed_untold"
	NoticeMissingClosedWith     Key = "notice.missing_closed_with"
	MissingAfterDrill           Key = "missing.after_drill"
	MissingAfterDrillAt         Key = "missing.after_drill_at"
	MissingAfterEmergency       Key = "missing.after_emergency"
	MissingAfterEmergencyAt     Key = "missing.after_emergency_at"
	NoticeMissingNotArrived     Key = "notice.missing_not_arrived"
	NoticeMissingNotAfternoon   Key = "notice.missing_not_arrived_afternoon"
	NoticeMissingGone           Key = "notice.missing_gone"
	NoticeMissingEscalated      Key = "notice.missing_escalated"
	NoticeMissingHint           Key = "notice.missing_hint"
	NoticeMissingHere           Key = "notice.missing_here"
	NoticeMissingClosedLate     Key = "notice.missing_closed_late"
	NoticeMissingClosedWasHere  Key = "notice.missing_closed_was_here"
	NoticeMissingClosedExcused  Key = "notice.missing_closed_excused"
	NoticeMissingClosedReported Key = "notice.missing_closed_reported"
	MissingAtMorning            Key = "missing.at_morning"
	MissingAtAfternoon          Key = "missing.at_afternoon"
	MissingGone                 Key = "missing.gone"
	NoticeTopicRollCall         Key = "topic.roll_call"
	NoticeRollCallDue           Key = "notice.roll_call_due"
	NoticeRollCallLater         Key = "notice.roll_call_later"
	NoticeRollCallMarked        Key = "notice.roll_call_marked"
	NoticeRollCallDiffer        Key = "notice.roll_call_differ"
	NoticeRollCallDoubt         Key = "notice.roll_call_doubt"
	RollCallMorning             Key = "roll_call.morning"
	RollCallAfternoon           Key = "roll_call.afternoon"
	RollCallCSV                 Key = "roll_call.csv"
)

func missingCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeMissingNotArrived:     "{first} ist heute nicht in der Schule angekommen (Stand {time}). Bitte antworte sofort, ob dein Kind bei dir ist.",
			NoticeMissingNotAfternoon:   "{first} ist am Nachmittag nicht in der Schule angekommen (Stand {time}). Bitte antworte sofort, ob dein Kind bei dir ist.",
			NoticeMissingGone:           "{first} ist seit {time} nicht mehr in der Klasse. Bitte antworte sofort, ob dein Kind bei dir ist.",
			NoticeMissingEscalated:      "{name} fehlt seit {time}, und die Eltern haben nicht bestätigt, wo das Kind ist. Bitte sofort anrufen.",
			NoticeMissingHint:           "{by} sagt: {name} ist hier. Das ist nur ein Hinweis, der Fall bleibt offen. Bitte frag einen Elternteil mit Sorgerecht.",
			NoticeMissingHere:           "{name} ist da, um {at} abgehakt von {by}. Der Fall bleibt offen, bis die Polizei abgesagt ist.",
			NoticeMissingClosedLate:     "{name} ist um {by} verspätet angekommen.",
			NoticeMissingClosedWasHere:  "{name} war da und ist um {by} abgehakt worden. Das kam erst jetzt an. Der Fall ist geschlossen.",
			NoticeMissingClosedExcused:  "{name} ist entschuldigt. Der Fall ist geschlossen.",
			NoticeMissingClosedReported: "{name} ist jetzt als abwesend gemeldet. Der Fall ist geschlossen.",
			MissingAtMorning:            "am Vormittag ohne Meldung",
			MissingAtAfternoon:          "am Nachmittag ohne Meldung",
			MissingGone:                 "seit dem Check-in",
			NoticeTopicRollCall:         "Check-in-Liste",
			NoticeRollCallDue:           "Die Check-in-Liste {list} vom {half} ist noch nicht fertig (Frist {time}).",
			NoticeRollCallLater:         "Check-in-Liste {list} vom {half}: Jemand sollte jetzt da sein und ist noch nicht abgehakt.",
			NoticeRollCallMarked:        "Check-in-Liste {list} vom {half}: Ein Kind ist als fehlend markiert, und die Liste ist noch nicht fertig. Niemand ist alarmiert.",
			NoticeRollCallDiffer:        "Check-in-Liste {list} vom {half}: Zwei Personen sagen Verschiedenes über ein Kind. Bitte entscheidet, was gilt.",
			NoticeRollCallDoubt:         "Check-in-Liste {list} vom {half}: Von einem Kind weiss seit dem Vormittag niemand, ob es da ist.",
			RollCallMorning:             "Vormittag",
			RollCallAfternoon:           "Nachmittag",
			RollCallCSV:                 "Klasse;Kinder;Halbtage;Gemeldet;Ohne Meldung;Verspätet",
			NoticeTopicMissing:          "Wichtige Mitteilung der Schule",
			NoticeMissingOpened:         "{name} fehlt {after}, seit {time}.",
			NoticeMissingParents:        "{first} fehlt {after}, seit {time}. Bitte antworte sofort, ob dein Kind bei dir ist.",
			NoticeMissingUndecided:      "{name} fehlt seit {time}, und die Eltern wissen es noch nicht. Bitte entscheide jetzt.",
			NoticeMissingUnreached:      "{name} fehlt seit {time}, und niemand von den Eltern konnte benachrichtigt werden. Bitte ruf sie an.",
			NoticeMissingUnseen:         "{name}: Die Meldung von {at} wurde zurückgenommen.",
			NoticeMissingAgain:          "{name} fehlt wieder.",
			NoticeMissingPolice:         "{name}: Die Polizei ist informiert.",
			NoticeMissingPoliceWait:     "{name}: Die Polizei ist informiert. Sollen es die Eltern jetzt erfahren?",
			NoticeMissingWithParent:     "{name} ist bei {by}. Der Fall bleibt offen, bis die Polizei abgesagt ist.",
			NoticeMissingSeen:           "{name} wurde am Sammelplatz gesehen, um {at}, von {by}. Das kam erst jetzt an.",
			NoticeMissingLeft:           "{name} wurde um {at} als nicht anwesend gemeldet, von {by}. Das kam erst jetzt an.",
			NoticeMissingClosed:         "{name} ist gefunden.",
			NoticeMissingClosedUntold:   "{name} ist gefunden. Die Eltern haben keinen Alarm erhalten.",
			NoticeMissingClosedWith:     "{name} ist bei {by}.",
			MissingAfterDrill:           "nach der Übung",
			MissingAfterDrillAt:         "nach der Übung in {site}",
			MissingAfterEmergency:       "nach dem Ernstfall",
			MissingAfterEmergencyAt:     "nach dem Ernstfall in {site}",
		},
		FrCH: {
			NoticeMissingNotArrived:     "{first} n'est pas arrivé(e) à l'école aujourd'hui (état à {time}). Répondez tout de suite : votre enfant est-il avec vous ?",
			NoticeMissingNotAfternoon:   "{first} n'est pas arrivé(e) à l'école cet après-midi (état à {time}). Répondez tout de suite : votre enfant est-il avec vous ?",
			NoticeMissingGone:           "{first} n'est plus dans la classe depuis {time}. Répondez tout de suite : votre enfant est-il avec vous ?",
			NoticeMissingEscalated:      "{name} manque depuis {time}, et les parents n'ont pas confirmé où est l'enfant. Merci d'appeler tout de suite.",
			NoticeMissingHint:           "{by} dit : {name} est ici. Ce n'est qu'une indication, le cas reste ouvert. Merci de demander à un parent qui a l'autorité parentale.",
			NoticeMissingHere:           "{name} est là, coché(e) à {at} par {by}. Le cas reste ouvert jusqu'à ce que la police soit décommandée.",
			NoticeMissingClosedLate:     "{name} est arrivé(e) en retard, à {by}.",
			NoticeMissingClosedWasHere:  "{name} était là, coché(e) à {by}. L'information n'est arrivée que maintenant. Le cas est clos.",
			NoticeMissingClosedExcused:  "{name} est excusé(e). Le cas est clos.",
			NoticeMissingClosedReported: "L'absence de {name} est maintenant annoncée. Le cas est clos.",
			MissingAtMorning:            "le matin sans annonce",
			MissingAtAfternoon:          "l'après-midi sans annonce",
			MissingGone:                 "depuis le contrôle de présence",
			NoticeTopicRollCall:         "Liste de présence",
			NoticeRollCallDue:           "La liste de présence {list} ({half}) n'est pas encore terminée (délai {time}).",
			NoticeRollCallLater:         "Liste de présence {list} ({half}) : quelqu'un devrait être là maintenant et n'est pas encore coché.",
			NoticeRollCallMarked:        "Liste de présence {list} ({half}) : un enfant est marqué absent, et la liste n'est pas encore terminée. Personne n'est alerté.",
			NoticeRollCallDiffer:        "Liste de présence {list} ({half}) : deux personnes disent des choses différentes au sujet d'un enfant. Décidez ce qui est juste.",
			NoticeRollCallDoubt:         "Liste de présence {list} ({half}) : depuis le matin, personne ne sait si un enfant est là.",
			RollCallMorning:             "matin",
			RollCallAfternoon:           "après-midi",
			RollCallCSV:                 "Classe;Enfants;Demi-journées;Annoncées;Sans annonce;En retard",
			NoticeTopicMissing:          "Message important de l'école",
			NoticeMissingOpened:         "{name} manque {after}, depuis {time}.",
			NoticeMissingParents:        "{first} manque {after}, depuis {time}. Répondez tout de suite : votre enfant est-il avec vous ?",
			NoticeMissingUndecided:      "{name} manque depuis {time}, et les parents ne le savent pas encore. Merci de décider maintenant.",
			NoticeMissingUnreached:      "{name} manque depuis {time}, et aucun des parents n'a pu être prévenu. Merci de les appeler.",
			NoticeMissingUnseen:         "{name} : l'annonce de {at} a été retirée.",
			NoticeMissingAgain:          "{name} manque de nouveau.",
			NoticeMissingPolice:         "{name} : la police est informée.",
			NoticeMissingPoliceWait:     "{name} : la police est informée. Faut-il prévenir les parents maintenant ?",
			NoticeMissingWithParent:     "{name} est avec {by}. Le cas reste ouvert jusqu'à ce que la police soit décommandée.",
			NoticeMissingSeen:           "{name} a été vu(e) au point de rassemblement, à {at}, par {by}. L'information vient d'arriver.",
			NoticeMissingLeft:           "{name} a été annoncé(e) comme pas présent(e) à {at}, par {by}. L'information vient d'arriver.",
			NoticeMissingClosed:         "{name} est retrouvé(e).",
			NoticeMissingClosedUntold:   "{name} est retrouvé(e). Les parents n'ont pas reçu d'alerte.",
			NoticeMissingClosedWith:     "{name} est avec {by}.",
			MissingAfterDrill:           "après l'exercice",
			MissingAfterDrillAt:         "après l'exercice à {site}",
			MissingAfterEmergency:       "après l'urgence réelle",
			MissingAfterEmergencyAt:     "après l'urgence réelle à {site}",
		},
		ItCH: {
			NoticeMissingNotArrived:     "{first} oggi non è arrivato/a a scuola (stato alle {time}). Rispondi subito: tuo figlio o tua figlia è con te?",
			NoticeMissingNotAfternoon:   "{first} nel pomeriggio non è arrivato/a a scuola (stato alle {time}). Rispondi subito: tuo figlio o tua figlia è con te?",
			NoticeMissingGone:           "{first} non è più in classe dalle {time}. Rispondi subito: tuo figlio o tua figlia è con te?",
			NoticeMissingEscalated:      "{name} manca dalle {time} e i genitori non hanno confermato dove si trova. Chiamali subito, per favore.",
			NoticeMissingHint:           "{by} dice: {name} è qui. È solo un'indicazione, il caso resta aperto. Chiedi a un genitore con l'autorità parentale.",
			NoticeMissingHere:           "{name} è presente, spuntato/a alle {at} da {by}. Il caso resta aperto finché la polizia non è disdetta.",
			NoticeMissingClosedLate:     "{name} è arrivato/a in ritardo alle {by}.",
			NoticeMissingClosedWasHere:  "{name} era presente, spuntato/a alle {by}. L'informazione è arrivata solo adesso. Il caso è chiuso.",
			NoticeMissingClosedExcused:  "{name} è giustificato/a. Il caso è chiuso.",
			NoticeMissingClosedReported: "L'assenza di {name} è ora annunciata. Il caso è chiuso.",
			MissingAtMorning:            "la mattina senza avviso",
			MissingAtAfternoon:          "il pomeriggio senza avviso",
			MissingGone:                 "dopo il controllo delle presenze",
			NoticeTopicRollCall:         "Lista delle presenze",
			NoticeRollCallDue:           "La lista delle presenze {list} ({half}) non è ancora conclusa (termine {time}).",
			NoticeRollCallLater:         "Lista delle presenze {list} ({half}): qualcuno dovrebbe essere qui adesso e non è ancora spuntato.",
			NoticeRollCallMarked:        "Lista delle presenze {list} ({half}): un bambino è segnato come mancante, e la lista non è ancora conclusa. Nessuno è avvisato.",
			NoticeRollCallDiffer:        "Lista delle presenze {list} ({half}): due persone dicono cose diverse su un bambino. Decidete che cosa vale.",
			NoticeRollCallDoubt:         "Lista delle presenze {list} ({half}): dalla mattina nessuno sa se un bambino è presente.",
			RollCallMorning:             "mattina",
			RollCallAfternoon:           "pomeriggio",
			RollCallCSV:                 "Classe;Bambini;Mezze giornate;Annunciate;Senza avviso;In ritardo",
			NoticeTopicMissing:          "Comunicazione importante della scuola",
			NoticeMissingOpened:         "{name} manca {after}, dalle {time}.",
			NoticeMissingParents:        "{first} manca {after}, dalle {time}. Rispondi subito: tuo figlio o tua figlia è con te?",
			NoticeMissingUndecided:      "{name} manca dalle {time} e i genitori non lo sanno ancora. Decidi adesso.",
			NoticeMissingUnreached:      "{name} manca dalle {time} e nessuno dei genitori ha potuto essere avvisato. Chiamali, per favore.",
			NoticeMissingUnseen:         "{name}: la segnalazione delle {at} è stata ritirata.",
			NoticeMissingAgain:          "{name} manca di nuovo.",
			NoticeMissingPolice:         "{name}: la polizia è informata.",
			NoticeMissingPoliceWait:     "{name}: la polizia è informata. I genitori devono saperlo adesso?",
			NoticeMissingWithParent:     "{name} è con {by}. Il caso resta aperto finché la polizia non è disdetta.",
			NoticeMissingSeen:           "{name} è stato/a visto/a al punto di raccolta alle {at}, da {by}. L'informazione è arrivata solo ora.",
			NoticeMissingLeft:           "{name} è stato/a segnalato/a non presente alle {at}, da {by}. L'informazione è arrivata solo ora.",
			NoticeMissingClosed:         "{name} è ritrovato/a.",
			NoticeMissingClosedUntold:   "{name} è ritrovato/a. I genitori non hanno ricevuto alcun allarme.",
			NoticeMissingClosedWith:     "{name} è con {by}.",
			MissingAfterDrill:           "dopo l'esercitazione",
			MissingAfterDrillAt:         "dopo l'esercitazione a {site}",
			MissingAfterEmergency:       "dopo l'emergenza reale",
			MissingAfterEmergencyAt:     "dopo l'emergenza reale a {site}",
		},
		En: {
			NoticeMissingNotArrived:     "{first} has not arrived at school today (as of {time}). Please answer at once whether your child is with you.",
			NoticeMissingNotAfternoon:   "{first} did not arrive at school in the afternoon (as of {time}). Please answer at once whether your child is with you.",
			NoticeMissingGone:           "{first} has not been in class since {time}. Please answer at once whether your child is with you.",
			NoticeMissingEscalated:      "{name} has been missing since {time}, and the parents have not confirmed where the child is. Please call now.",
			NoticeMissingHint:           "{by} says: {name} is here. This is only a hint, the case stays open. Please ask a parent with custody.",
			NoticeMissingHere:           "{name} is here, ticked at {at} by {by}. The case stays open until the police has been called off.",
			NoticeMissingClosedLate:     "{name} arrived late, at {by}.",
			NoticeMissingClosedWasHere:  "{name} was there, ticked at {by}. That arrived only now. The case is closed.",
			NoticeMissingClosedExcused:  "{name} is excused. The case is closed.",
			NoticeMissingClosedReported: "{name} has now been reported absent. The case is closed.",
			MissingAtMorning:            "in the morning without a report",
			MissingAtAfternoon:          "in the afternoon without a report",
			MissingGone:                 "since the check-in",
			NoticeTopicRollCall:         "Check-in list",
			NoticeRollCallDue:           "The check-in list {list} of the {half} is not finished yet (deadline {time}).",
			NoticeRollCallLater:         "Check-in list {list} of the {half}: somebody should be here now and has not been ticked yet.",
			NoticeRollCallMarked:        "Check-in list {list} of the {half}: a child is marked missing, and the list is not finished yet. Nobody has been alerted.",
			NoticeRollCallDiffer:        "Check-in list {list} of the {half}: two people say different things about a child. Please decide which holds.",
			NoticeRollCallDoubt:         "Check-in list {list} of the {half}: since the morning nobody knows whether a child is there.",
			RollCallMorning:             "morning",
			RollCallAfternoon:           "afternoon",
			RollCallCSV:                 "Class;Children;Half-days;Reported;Unreported;Late",
			NoticeTopicMissing:          "Important message from the school",
			NoticeMissingOpened:         "{name} is missing {after}, since {time}.",
			NoticeMissingParents:        "{first} is missing {after}, since {time}. Please answer at once whether your child is with you.",
			NoticeMissingUndecided:      "{name} has been missing since {time}, and the parents do not know yet. Please decide now.",
			NoticeMissingUnreached:      "{name} has been missing since {time}, and none of the parents could be notified. Please call them.",
			NoticeMissingUnseen:         "{name}: the report of {at} was taken back.",
			NoticeMissingAgain:          "{name} is missing again.",
			NoticeMissingPolice:         "{name}: the police has been informed.",
			NoticeMissingPoliceWait:     "{name}: the police has been informed. Should the parents be told now?",
			NoticeMissingWithParent:     "{name} is with {by}. The case stays open until the police has been called off.",
			NoticeMissingSeen:           "{name} was seen at the assembly point at {at}, by {by}. This arrived only now.",
			NoticeMissingLeft:           "{name} was reported as not here at {at}, by {by}. This arrived only now.",
			NoticeMissingClosed:         "{name} has been found.",
			NoticeMissingClosedUntold:   "{name} has been found. The parents got no alert.",
			NoticeMissingClosedWith:     "{name} is with {by}.",
			MissingAfterDrill:           "after the drill",
			MissingAfterDrillAt:         "after the drill at {site}",
			MissingAfterEmergency:       "after the emergency",
			MissingAfterEmergencyAt:     "after the emergency at {site}",
		},
	}
}
