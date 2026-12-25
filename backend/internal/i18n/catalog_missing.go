package i18n

// The notices about a child who is missing after an alarm (slice 7B.5, REQ-CUST-SAFE-015). {after} is one of MissingAfter….
const (
	NoticeTopicMissing        Key = "notice.topic_missing"
	NoticeMissingOpened       Key = "notice.missing_opened"
	NoticeMissingParents      Key = "notice.missing_parents"
	NoticeMissingUndecided    Key = "notice.missing_undecided"
	NoticeMissingUnreached    Key = "notice.missing_unreached"
	NoticeMissingUnseen       Key = "notice.missing_unseen"
	NoticeMissingPolice       Key = "notice.missing_police"
	NoticeMissingPoliceWait   Key = "notice.missing_police_wait"
	NoticeMissingWithParent   Key = "notice.missing_with_parent"
	NoticeMissingSeen         Key = "notice.missing_seen"
	NoticeMissingLeft         Key = "notice.missing_left"
	NoticeMissingClosed       Key = "notice.missing_closed"
	NoticeMissingClosedUntold Key = "notice.missing_closed_untold"
	NoticeMissingClosedWith   Key = "notice.missing_closed_with"
	MissingAfterDrill         Key = "missing.after_drill"
	MissingAfterDrillAt       Key = "missing.after_drill_at"
	MissingAfterEmergency     Key = "missing.after_emergency"
	MissingAfterEmergencyAt   Key = "missing.after_emergency_at"
)

func init() {
	for locale, texts := range missingCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var missingCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicMissing:        "Wichtige Mitteilung der Schule",
		NoticeMissingOpened:       "{name} fehlt {after}, seit {time}.",
		NoticeMissingParents:      "{first} fehlt {after}, seit {time}. Bitte antworte sofort, ob dein Kind bei dir ist.",
		NoticeMissingUndecided:    "{name} fehlt seit {time}, und die Eltern wissen es noch nicht. Bitte entscheide jetzt.",
		NoticeMissingUnreached:    "{name} fehlt seit {time}, und niemand von den Eltern konnte benachrichtigt werden. Bitte ruf sie an.",
		NoticeMissingUnseen:       "{name}: Die Meldung von {at} wurde zurückgenommen.",
		NoticeMissingPolice:       "{name}: Die Polizei ist informiert.",
		NoticeMissingPoliceWait:   "{name}: Die Polizei ist informiert. Sollen es die Eltern jetzt erfahren?",
		NoticeMissingWithParent:   "{name} ist bei {by}. Der Fall bleibt offen, bis die Polizei abgesagt ist.",
		NoticeMissingSeen:         "{name} wurde am Sammelplatz gesehen, um {at}, von {by}. Das kam erst jetzt an.",
		NoticeMissingLeft:         "{name} wurde um {at} als nicht anwesend gemeldet, von {by}. Das kam erst jetzt an.",
		NoticeMissingClosed:       "{name} ist gefunden.",
		NoticeMissingClosedUntold: "{name} ist gefunden. Die Eltern haben keinen Alarm erhalten.",
		NoticeMissingClosedWith:   "{name} ist bei {by}.",
		MissingAfterDrill:         "nach der Übung",
		MissingAfterDrillAt:       "nach der Übung in {site}",
		MissingAfterEmergency:     "nach dem Ernstfall",
		MissingAfterEmergencyAt:   "nach dem Ernstfall in {site}",
	},
	FrCH: {
		NoticeTopicMissing:        "Message important de l'école",
		NoticeMissingOpened:       "{name} manque {after}, depuis {time}.",
		NoticeMissingParents:      "{first} manque {after}, depuis {time}. Répondez tout de suite : votre enfant est-il avec vous ?",
		NoticeMissingUndecided:    "{name} manque depuis {time}, et les parents ne le savent pas encore. Merci de décider maintenant.",
		NoticeMissingUnreached:    "{name} manque depuis {time}, et aucun des parents n'a pu être prévenu. Merci de les appeler.",
		NoticeMissingUnseen:       "{name} : l'annonce de {at} a été retirée.",
		NoticeMissingPolice:       "{name} : la police est informée.",
		NoticeMissingPoliceWait:   "{name} : la police est informée. Faut-il prévenir les parents maintenant ?",
		NoticeMissingWithParent:   "{name} est avec {by}. Le cas reste ouvert jusqu'à ce que la police soit décommandée.",
		NoticeMissingSeen:         "{name} a été vu(e) au point de rassemblement, à {at}, par {by}. L'information vient d'arriver.",
		NoticeMissingLeft:         "{name} a été annoncé(e) comme pas présent(e) à {at}, par {by}. L'information vient d'arriver.",
		NoticeMissingClosed:       "{name} est retrouvé(e).",
		NoticeMissingClosedUntold: "{name} est retrouvé(e). Les parents n'ont pas reçu d'alerte.",
		NoticeMissingClosedWith:   "{name} est avec {by}.",
		MissingAfterDrill:         "après l'exercice",
		MissingAfterDrillAt:       "après l'exercice à {site}",
		MissingAfterEmergency:     "après l'urgence réelle",
		MissingAfterEmergencyAt:   "après l'urgence réelle à {site}",
	},
	ItCH: {
		NoticeTopicMissing:        "Comunicazione importante della scuola",
		NoticeMissingOpened:       "{name} manca {after}, dalle {time}.",
		NoticeMissingParents:      "{first} manca {after}, dalle {time}. Rispondi subito: tuo figlio o tua figlia è con te?",
		NoticeMissingUndecided:    "{name} manca dalle {time} e i genitori non lo sanno ancora. Decidi adesso.",
		NoticeMissingUnreached:    "{name} manca dalle {time} e nessuno dei genitori ha potuto essere avvisato. Chiamali, per favore.",
		NoticeMissingUnseen:       "{name}: la segnalazione delle {at} è stata ritirata.",
		NoticeMissingPolice:       "{name}: la polizia è informata.",
		NoticeMissingPoliceWait:   "{name}: la polizia è informata. I genitori devono saperlo adesso?",
		NoticeMissingWithParent:   "{name} è con {by}. Il caso resta aperto finché la polizia non è disdetta.",
		NoticeMissingSeen:         "{name} è stato/a visto/a al punto di raccolta alle {at}, da {by}. L'informazione è arrivata solo ora.",
		NoticeMissingLeft:         "{name} è stato/a segnalato/a non presente alle {at}, da {by}. L'informazione è arrivata solo ora.",
		NoticeMissingClosed:       "{name} è ritrovato/a.",
		NoticeMissingClosedUntold: "{name} è ritrovato/a. I genitori non hanno ricevuto alcun allarme.",
		NoticeMissingClosedWith:   "{name} è con {by}.",
		MissingAfterDrill:         "dopo l'esercitazione",
		MissingAfterDrillAt:       "dopo l'esercitazione a {site}",
		MissingAfterEmergency:     "dopo l'emergenza reale",
		MissingAfterEmergencyAt:   "dopo l'emergenza reale a {site}",
	},
	En: {
		NoticeTopicMissing:        "Important message from the school",
		NoticeMissingOpened:       "{name} is missing {after}, since {time}.",
		NoticeMissingParents:      "{first} is missing {after}, since {time}. Please answer at once whether your child is with you.",
		NoticeMissingUndecided:    "{name} has been missing since {time}, and the parents do not know yet. Please decide now.",
		NoticeMissingUnreached:    "{name} has been missing since {time}, and none of the parents could be notified. Please call them.",
		NoticeMissingUnseen:       "{name}: the report of {at} was taken back.",
		NoticeMissingPolice:       "{name}: the police has been informed.",
		NoticeMissingPoliceWait:   "{name}: the police has been informed. Should the parents be told now?",
		NoticeMissingWithParent:   "{name} is with {by}. The case stays open until the police has been called off.",
		NoticeMissingSeen:         "{name} was seen at the assembly point at {at}, by {by}. This arrived only now.",
		NoticeMissingLeft:         "{name} was reported as not here at {at}, by {by}. This arrived only now.",
		NoticeMissingClosed:       "{name} has been found.",
		NoticeMissingClosedUntold: "{name} has been found. The parents got no alert.",
		NoticeMissingClosedWith:   "{name} is with {by}.",
		MissingAfterDrill:         "after the drill",
		MissingAfterDrillAt:       "after the drill at {site}",
		MissingAfterEmergency:     "after the emergency",
		MissingAfterEmergencyAt:   "after the emergency at {site}",
	},
}
