package i18n

// The notices about a teacher who is away and the colleague who stands in for her in the messages (feature comm, slice 8A.4). They take {name},
// {from} and {to}, the changed one also {before} and {until}.
const (
	NoticeTopicAbsence       Key = "notice.topic.absence"
	NoticeStandIn            Key = "notice.stand_in"
	NoticeStandInChanged     Key = "notice.stand_in.changed"
	NoticeStandInRemoved     Key = "notice.stand_in.removed"
	NoticeStandInOver        Key = "notice.stand_in.over"
	NoticeBack               Key = "notice.back"
	NoticeDelegateAway       Key = "notice.delegate_away"
	NoticeDelegateGone       Key = "notice.delegate_gone"
	NoticeDelegateGoneOffice Key = "notice.delegate_gone.office"
	NoticeWaits              Key = "notice.message_waits"
	NoticeMessageFor         Key = "notice.message_for"
)

func init() {
	for locale, texts := range absenceCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var absenceCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeDelegateGone:       "Deine Vertretung vom {from} bis {to} kann dich nicht mehr vertreten. Bitte wähle im Konto jemand anderen, sonst warten die Nachrichten auf dich.",
		NoticeDelegateGoneOffice: "{name} ist vom {from} bis {to} abwesend, und die gewählte Vertretung kann nicht mehr einspringen. Nachrichten an {name} warten.",
		NoticeWaits:              "Während deiner Abwesenheit vom {from} bis {to} wartet eine Nachricht auf dich, weil deine Vertretung sie nicht lesen kann.",
		NoticeMessageFor:         "Neue Nachricht zu {student}, in Vertretung von {teacher}.",
		NoticeTopicAbsence:       "Abwesenheit",
		NoticeStandIn:            "{name} ist vom {from} bis {to} abwesend, und du vertrittst sie oder ihn in den Nachrichten.",
		NoticeStandInChanged:     "{name}: Die Abwesenheit ist neu vom {from} bis {to} (bisher vom {before} bis {until}). Du vertrittst sie oder ihn in den Nachrichten.",
		NoticeStandInRemoved:     "Du vertrittst {name} nicht mehr in den Nachrichten.",
		NoticeStandInOver:        "Deine Vertretung von {name} ist seit dem {to} zu Ende. Die Gespräche stehen nicht mehr bei dir.",
		NoticeBack:               "Du bist zurück: Die Vertretung durch {name} ist seit dem {to} zu Ende. Der ganze Verlauf steht bei deinen Nachrichten.",
		NoticeDelegateAway:       "{name}, deine Vertretung, ist vom {from} bis {to} selbst abwesend. Bitte wähle im Konto jemand anderen.",
	},
	FrCH: {
		NoticeDelegateGone:       "La personne qui devait te remplacer du {from} au {to} ne le peut plus. Choisis quelqu'un d'autre dans ton compte, sinon les messages t'attendent.",
		NoticeDelegateGoneOffice: "{name} est absent·e du {from} au {to}, et la personne choisie ne peut plus faire le remplacement. Les messages à {name} attendent.",
		NoticeWaits:              "Pendant ton absence du {from} au {to}, un message t'attend, parce que la personne qui te remplace ne peut pas le lire.",
		NoticeMessageFor:         "Nouveau message au sujet de {student}, en remplacement de {teacher}.",
		NoticeTopicAbsence:       "Absence",
		NoticeStandIn:            "{name} est absent·e du {from} au {to}, et tu fais son remplacement dans les messages.",
		NoticeStandInChanged:     "{name} : l'absence va désormais du {from} au {to} (avant : du {before} au {until}). Tu fais son remplacement dans les messages.",
		NoticeStandInRemoved:     "Tu ne remplaces plus {name} dans les messages.",
		NoticeStandInOver:        "Ton remplacement de {name} est terminé depuis le {to}. Ses conversations ne sont plus chez toi.",
		NoticeBack:               "Tu es de retour : le remplacement par {name} est terminé depuis le {to}. Tout l'historique est dans tes messages.",
		NoticeDelegateAway:       "{name}, qui te remplace, est aussi absent·e du {from} au {to}. Choisis quelqu'un d'autre dans ton compte.",
	},
	ItCH: {
		NoticeDelegateGone:       "Chi doveva sostituirti dal {from} al {to} non può più farlo. Scegli qualcun altro nel tuo conto, altrimenti i messaggi ti aspettano.",
		NoticeDelegateGoneOffice: "{name} è assente dal {from} al {to} e la persona scelta non può più fare la sostituzione. I messaggi a {name} aspettano.",
		NoticeWaits:              "Durante la tua assenza dal {from} al {to} un messaggio ti aspetta, perché chi ti sostituisce non può leggerlo.",
		NoticeMessageFor:         "Nuovo messaggio su {student}, in sostituzione di {teacher}.",
		NoticeTopicAbsence:       "Assenza",
		NoticeStandIn:            "{name} è assente dal {from} al {to} e tu fai la sostituzione nei messaggi.",
		NoticeStandInChanged:     "{name}: l'assenza ora va dal {from} al {to} (prima dal {before} al {until}). Tu fai la sostituzione nei messaggi.",
		NoticeStandInRemoved:     "Non sostituisci più {name} nei messaggi.",
		NoticeStandInOver:        "La tua sostituzione di {name} è finita dal {to}. Le sue conversazioni non sono più da te.",
		NoticeBack:               "Sei di ritorno: la sostituzione di {name} è finita dal {to}. Tutta la cronologia è nei tuoi messaggi.",
		NoticeDelegateAway:       "{name}, che ti sostituisce, è a sua volta assente dal {from} al {to}. Scegli qualcun altro nel tuo conto.",
	},
	En: {
		NoticeDelegateGone:       "Whoever was to stand in for you from {from} to {to} cannot any more. Please choose somebody else in your account, else the messages wait for you.",
		NoticeDelegateGoneOffice: "{name} is away from {from} to {to}, and the chosen stand-in cannot stand in any more. Messages to {name} wait.",
		NoticeWaits:              "During your absence from {from} to {to} a message waits for you, because your stand-in cannot read it.",
		NoticeMessageFor:         "New message about {student}, standing in for {teacher}.",
		NoticeTopicAbsence:       "Absence",
		NoticeStandIn:            "{name} is away from {from} to {to}, and you stand in for them in the messages.",
		NoticeStandInChanged:     "{name}: the absence is now from {from} to {to} (before: from {before} to {until}). You stand in for them in the messages.",
		NoticeStandInRemoved:     "You no longer stand in for {name} in the messages.",
		NoticeStandInOver:        "You have not stood in for {name} since the end of {to}. Their conversations are no longer with you.",
		NoticeBack:               "You are back: {name} stood in for you until {to}. The whole history is in your messages.",
		NoticeDelegateAway:       "{name}, who stands in for you, is away too from {from} to {to}. Please choose somebody else in your account.",
	},
}
