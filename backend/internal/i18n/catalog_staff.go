package i18n

// The notices of milestone 5C about staff members: a recovery with two people (slice 5C.2).
const (
	// NoticeTopicRecovery is the topic of the neutral email of the notices.
	NoticeTopicRecovery Key = "notice.topic.recovery"
	// NoticeRecoveryOpened: a school admin reads it; NoticeRecoveryApproved, NoticeRecoveryDeclined and
	// NoticeRecoveryReplaced the opener. All take {name}, the staff member.
	NoticeRecoveryOpened   Key = "notice.recovery_opened"
	NoticeRecoveryApproved Key = "notice.recovery_approved"
	NoticeRecoveryDeclined Key = "notice.recovery_declined"
	NoticeRecoveryReplaced Key = "notice.recovery_replaced"
	// NoticeRecoveryExpired and NoticeRecoveryClosed: the opener reads that nobody decided it, or that it no longer stood.
	NoticeRecoveryExpired Key = "notice.recovery_expired"
	NoticeRecoveryClosed  Key = "notice.recovery_closed"
	// NoticeRecoveryOwn and NoticeRecoveryOwnEnded: the person reads that one was opened for her account, or that it ended.
	NoticeRecoveryOwn      Key = "notice.recovery_own"
	NoticeRecoveryOwnEnded Key = "notice.recovery_own_ended"

	// MailRecoveryOpened… and MailRecoveryEnded…, the subjects with {school}, the bodies with {first_name} and {school}:
	// the email to the person herself.
	MailRecoveryOpenedSubject Key = "mail.recovery_opened.subject"
	MailRecoveryOpenedBody    Key = "mail.recovery_opened.body"
	MailRecoveryEndedSubject  Key = "mail.recovery_ended.subject"
	MailRecoveryEndedBody     Key = "mail.recovery_ended.body"
	// MailRecoveryUnchanged is the sentence both end with ({unchanged} in the email) while her account works.
	MailRecoveryUnchanged Key = "mail.recovery_unchanged"
)

func init() {
	for locale, texts := range staffCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var staffCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicRecovery:       "Wiederherstellung",
		NoticeRecoveryOpened:      "Für {name} eröffnet, wartet auf deine Bewilligung",
		NoticeRecoveryApproved:    "Für {name}: offen → bewilligt, der Link ist unterwegs",
		NoticeRecoveryDeclined:    "Für {name}: offen → abgelehnt",
		NoticeRecoveryReplaced:    "Für {name}: von einer anderen Person neu eröffnet",
		NoticeRecoveryExpired:     "Für {name}: nach 24 Stunden ohne Entscheid beendet",
		NoticeRecoveryClosed:      "Für {name}: beendet, weil sich ein Konto oder eine Rolle geändert hat",
		NoticeRecoveryOwn:         "Für dein Konto wurde eine Wiederherstellung eröffnet. Warst du das nicht? Melde es sofort dem Schulbüro.",
		NoticeRecoveryOwnEnded:    "Die Wiederherstellung deines Kontos wurde nicht bewilligt und ist beendet.",
		MailRecoveryOpenedSubject: "Wiederherstellung deines Kontos bei {school} eröffnet",
		MailRecoveryOpenedBody:    "Hallo {first_name}\n\nIm Schulbüro wurde eine Wiederherstellung für dein Konto bei {school} eröffnet, weil du keinen zweiten Faktor mehr hast. Sobald eine zweite Person sie bewilligt, enden alle deine Sitzungen, und du bekommst einen Link. Bis dahin ändert sich nichts.\n\nWarst du das nicht? Melde es sofort dem Schulbüro.\n\n{school}\n",
		MailRecoveryEndedSubject:  "Wiederherstellung deines Kontos bei {school} beendet",
		MailRecoveryUnchanged:     "An deinem Zugang hat sich nichts geändert.",
		MailRecoveryEndedBody:     "Hallo {first_name}\n\nDie Wiederherstellung deines Kontos bei {school} wurde nicht bewilligt und ist beendet.{unchanged}\n\nBrauchst du sie noch? Dann melde dich beim Schulbüro.\n\n{school}\n",
	},
	FrCH: {
		NoticeTopicRecovery:       "Récupération d’accès",
		NoticeRecoveryOpened:      "Ouverte pour {name}, attend ton approbation",
		NoticeRecoveryApproved:    "Pour {name} : ouverte → approuvée, le lien est en route",
		NoticeRecoveryDeclined:    "Pour {name} : ouverte → refusée",
		NoticeRecoveryReplaced:    "Pour {name} : ouverte à nouveau par une autre personne",
		NoticeRecoveryExpired:     "Pour {name} : terminée après 24 heures sans décision",
		NoticeRecoveryClosed:      "Pour {name} : terminée, car un compte ou un rôle a changé",
		NoticeRecoveryOwn:         "Une récupération a été ouverte pour ton compte. Ce n’était pas toi ? Préviens tout de suite le secrétariat.",
		NoticeRecoveryOwnEnded:    "La récupération de ton compte n’a pas été approuvée et est terminée.",
		MailRecoveryOpenedSubject: "Récupération de ton compte chez {school} ouverte",
		MailRecoveryOpenedBody:    "Bonjour {first_name}\n\nLe secrétariat a ouvert une récupération de ton compte chez {school}, parce que tu n’as plus de deuxième facteur. Dès qu’une deuxième personne l’approuve, toutes tes sessions prennent fin et tu reçois un lien. D’ici là, rien ne change.\n\nCe n’était pas toi ? Préviens tout de suite le secrétariat.\n\n{school}\n",
		MailRecoveryEndedSubject:  "Récupération de ton compte chez {school} terminée",
		MailRecoveryUnchanged:     "Rien n’a changé pour ton accès.",
		MailRecoveryEndedBody:     "Bonjour {first_name}\n\nLa récupération de ton compte chez {school} n’a pas été approuvée et est terminée.{unchanged}\n\nTu en as encore besoin ? Adresse-toi au secrétariat.\n\n{school}\n",
	},
	ItCH: {
		NoticeTopicRecovery:       "Ripristino dell’accesso",
		NoticeRecoveryOpened:      "Aperto per {name}, attende la tua approvazione",
		NoticeRecoveryApproved:    "Per {name}: aperto → approvato, il link è in arrivo",
		NoticeRecoveryDeclined:    "Per {name}: aperto → rifiutato",
		NoticeRecoveryReplaced:    "Per {name}: aperto di nuovo da un’altra persona",
		NoticeRecoveryExpired:     "Per {name}: terminato dopo 24 ore senza decisione",
		NoticeRecoveryClosed:      "Per {name}: terminato perché un account o un ruolo è cambiato",
		NoticeRecoveryOwn:         "È stato aperto un ripristino per il tuo account. Non eri tu? Avvisa subito la segreteria.",
		NoticeRecoveryOwnEnded:    "Il ripristino del tuo account non è stato approvato ed è terminato.",
		MailRecoveryOpenedSubject: "Ripristino del tuo account presso {school} aperto",
		MailRecoveryOpenedBody:    "Ciao {first_name}\n\nLa segreteria ha aperto un ripristino del tuo account presso {school}, perché non hai più un secondo fattore. Appena una seconda persona lo approva, tutte le tue sessioni terminano e ricevi un link. Fino ad allora non cambia nulla.\n\nNon eri tu? Avvisa subito la segreteria.\n\n{school}\n",
		MailRecoveryEndedSubject:  "Ripristino del tuo account presso {school} terminato",
		MailRecoveryUnchanged:     "Per il tuo accesso non è cambiato nulla.",
		MailRecoveryEndedBody:     "Ciao {first_name}\n\nIl ripristino del tuo account presso {school} non è stato approvato ed è terminato.{unchanged}\n\nTi serve ancora? Rivolgiti alla segreteria.\n\n{school}\n",
	},
	En: {
		NoticeTopicRecovery:       "Account recovery",
		NoticeRecoveryOpened:      "Opened for {name}, waiting for your approval",
		NoticeRecoveryApproved:    "For {name}: open → approved, the link is on its way",
		NoticeRecoveryDeclined:    "For {name}: open → declined",
		NoticeRecoveryReplaced:    "For {name}: opened again by somebody else",
		NoticeRecoveryExpired:     "For {name}: ended after 24 hours without a decision",
		NoticeRecoveryClosed:      "For {name}: ended because an account or a role changed",
		NoticeRecoveryOwn:         "A recovery was opened for your account. Was that not you? Tell the school office right away.",
		NoticeRecoveryOwnEnded:    "The recovery of your account was not approved and has ended.",
		MailRecoveryOpenedSubject: "Recovery of your account at {school} opened",
		MailRecoveryOpenedBody:    "Hello {first_name}\n\nThe school office opened a recovery of your account at {school}, because you have no second factor any more. As soon as a second person approves it, all your sessions end and you get a link. Nothing changes until then.\n\nWas that not you? Tell the school office right away.\n\n{school}\n",
		MailRecoveryEndedSubject:  "Recovery of your account at {school} ended",
		MailRecoveryUnchanged:     "Nothing has changed for your access.",
		MailRecoveryEndedBody:     "Hello {first_name}\n\nThe recovery of your account at {school} was not approved and has ended.{unchanged}\n\nDo you still need it? Go to the school office.\n\n{school}\n",
	},
}
