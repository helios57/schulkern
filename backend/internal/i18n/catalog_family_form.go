package i18n

// The notices about the form of the families (REQ-CUST-GOV-075, -076, -081, -082): {student} is the child, {reason} why the office declined a change, {date} the
// day until which the family answers.
const (
	NoticeTopicFamilyForm    Key = "notice.topic.familyform"
	NoticeFamilyFormAsked    Key = "notice.familyform.asked"
	NoticeFamilyFormPassedOn Key = "notice.familyform.passed"
	NoticeFamilyFormOther    Key = "notice.familyform.other"
	NoticeFamilyFormTaken    Key = "notice.familyform.taken"
	NoticeFamilyFormDeclined Key = "notice.familyform.declined"
	NoticeFamilyFormClosed   Key = "notice.familyform.closed"
	NoticeFamilyFormEntered  Key = "notice.familyform.entered"
	NoticeFamilyFormDue      Key = "notice.familyform.due"
	NoticeFamilyFormEntry    Key = "notice.familyform.entry"
	NoticeFamilyFormReminder Key = "notice.familyform.reminder"
	NoticeFamilyFormReason   Key = "notice.familyform.reason"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func familyFormCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicFamilyForm:    "Formular «Organisatorisches»",
			NoticeFamilyFormAsked:    "Die Familie von {student} hat Angaben geändert. Bitte prüfen.",
			NoticeFamilyFormPassedOn: "Eine Änderung im Formular von {student} weicht von einer Regel der Schule ab. Das Sekretariat bittet dich, zu entscheiden.",
			NoticeFamilyFormOther:    "Im Formular von {student} wurden Angaben geändert. Das Sekretariat prüft sie.",
			NoticeFamilyFormTaken:    "Das Sekretariat hat die Änderungen im Formular von {student} geprüft.",
			NoticeFamilyFormDeclined: "Das Sekretariat hat eine Änderung im Formular von {student} nicht übernommen. Die bisherige Angabe gilt weiter.",
			NoticeFamilyFormClosed:   "Die Angaben im Formular von {student}, die noch auf das Sekretariat warteten, wurden nicht übernommen, weil das Kind nicht mehr an der Schule ist.",
			NoticeFamilyFormEntered:  "Das Sekretariat hat das Formular von {student} eingetragen, das auf Papier gekommen ist. Schau es an, wenn etwas nicht stimmt.",
			NoticeFamilyFormDue:      "Bitte schau das Formular von {student} bis am {date} durch und bestätige es, auch wenn alles stimmt.",
			NoticeFamilyFormEntry:    "Willkommen an der Schule. Bitte fülle das Formular von {student} bis am {date} aus und bestätige es.",
			NoticeFamilyFormReminder: "Das Formular von {student} ist noch nicht bestätigt. Bitte schau es bis am {date} durch und bestätige es, auch wenn alles stimmt.",
			NoticeFamilyFormReason:   "Begründung: {reason}",
		},
		FrCH: {
			NoticeTopicFamilyForm:    "Formulaire «Organisation»",
			NoticeFamilyFormAsked:    "La famille de {student} a modifié des données. Merci de les vérifier.",
			NoticeFamilyFormPassedOn: "Une modification dans le formulaire de {student} s'écarte d'une règle de l'école. Le secrétariat te prie de décider.",
			NoticeFamilyFormOther:    "Des données ont été modifiées dans le formulaire de {student}. Le secrétariat les vérifie.",
			NoticeFamilyFormTaken:    "Le secrétariat a vérifié les modifications dans le formulaire de {student}.",
			NoticeFamilyFormDeclined: "Le secrétariat n'a pas repris une modification dans le formulaire de {student}. La donnée précédente reste valable.",
			NoticeFamilyFormClosed:   "Les données du formulaire de {student} qui attendaient encore le secrétariat n'ont pas été reprises, car l'enfant n'est plus à l'école.",
			NoticeFamilyFormEntered:  "Le secrétariat a saisi le formulaire de {student} reçu sur papier. Regarde-le si quelque chose n'est pas juste.",
			NoticeFamilyFormDue:      "Merci de parcourir le formulaire de {student} jusqu'au {date} et de le confirmer, même si tout est juste.",
			NoticeFamilyFormEntry:    "Bienvenue à l'école. Merci de remplir le formulaire de {student} jusqu'au {date} et de le confirmer.",
			NoticeFamilyFormReminder: "Le formulaire de {student} n'est pas encore confirmé. Merci de le parcourir jusqu'au {date} et de le confirmer, même si tout est juste.",
			NoticeFamilyFormReason:   "Motif: {reason}",
		},
		ItCH: {
			NoticeTopicFamilyForm:    "Modulo «Organizzazione»",
			NoticeFamilyFormAsked:    "La famiglia di {student} ha modificato dei dati. Da verificare.",
			NoticeFamilyFormPassedOn: "Una modifica nel modulo di {student} si discosta da una regola della scuola. Il segretariato ti chiede di decidere.",
			NoticeFamilyFormOther:    "Nel modulo di {student} sono stati modificati dei dati. Il segretariato li verifica.",
			NoticeFamilyFormTaken:    "Il segretariato ha verificato le modifiche nel modulo di {student}.",
			NoticeFamilyFormDeclined: "Il segretariato non ha ripreso una modifica nel modulo di {student}. Vale ancora il dato precedente.",
			NoticeFamilyFormClosed:   "I dati del modulo di {student} che aspettavano ancora il segretariato non sono stati ripresi, perché il bambino non è più a scuola.",
			NoticeFamilyFormEntered:  "Il segretariato ha inserito il modulo di {student} arrivato su carta. Guardalo se qualcosa non è giusto.",
			NoticeFamilyFormDue:      "Per favore controlla il modulo di {student} entro il {date} e confermalo, anche se tutto è giusto.",
			NoticeFamilyFormEntry:    "Benvenuti a scuola. Per favore compila il modulo di {student} entro il {date} e confermalo.",
			NoticeFamilyFormReminder: "Il modulo di {student} non è ancora confermato. Per favore controllalo entro il {date} e confermalo, anche se tutto è giusto.",
			NoticeFamilyFormReason:   "Motivo: {reason}",
		},
		En: {
			NoticeTopicFamilyForm:    "Form “Organisation”",
			NoticeFamilyFormAsked:    "The family of {student} changed some details. Please check them.",
			NoticeFamilyFormPassedOn: "A change in the form of {student} departs from a rule of the school. The office asks you to decide.",
			NoticeFamilyFormOther:    "Some details were changed in the form of {student}. The office is checking them.",
			NoticeFamilyFormTaken:    "The office has checked the changes in the form of {student}.",
			NoticeFamilyFormDeclined: "The office did not take over a change in the form of {student}. What was there before still holds.",
			NoticeFamilyFormClosed:   "The details in the form of {student} that were still waiting for the office were not taken over, because the child is no longer at the school.",
			NoticeFamilyFormEntered:  "The office has entered the form of {student} that came on paper. Have a look if something is not right.",
			NoticeFamilyFormDue:      "Please look through the form of {student} by {date} and confirm it, even if everything is right.",
			NoticeFamilyFormEntry:    "Welcome to the school. Please fill in the form of {student} by {date} and confirm it.",
			NoticeFamilyFormReminder: "The form of {student} is not confirmed yet. Please look through it by {date} and confirm it, even if everything is right.",
			NoticeFamilyFormReason:   "Reason: {reason}",
		},
	}
}
