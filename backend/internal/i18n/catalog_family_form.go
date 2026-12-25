package i18n

// The notices about the form of the families (REQ-CUST-GOV-075, -076): {student} is the child, {reason} why the office declined a change.
const (
	NoticeTopicFamilyForm    Key = "notice.topic.familyform"
	NoticeFamilyFormAsked    Key = "notice.familyform.asked"
	NoticeFamilyFormPassedOn Key = "notice.familyform.passed"
	NoticeFamilyFormOther    Key = "notice.familyform.other"
	NoticeFamilyFormTaken    Key = "notice.familyform.taken"
	NoticeFamilyFormDeclined Key = "notice.familyform.declined"
	NoticeFamilyFormClosed   Key = "notice.familyform.closed"
	NoticeFamilyFormReason   Key = "notice.familyform.reason"
)

func init() {
	for locale, texts := range familyFormCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var familyFormCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicFamilyForm:    "Formular «Organisatorisches»",
		NoticeFamilyFormAsked:    "Die Familie von {student} hat Angaben geändert. Bitte prüfen.",
		NoticeFamilyFormPassedOn: "Eine Änderung im Formular von {student} weicht von einer Regel der Schule ab. Das Sekretariat bittet dich, zu entscheiden.",
		NoticeFamilyFormOther:    "Im Formular von {student} wurden Angaben geändert. Das Sekretariat prüft sie.",
		NoticeFamilyFormTaken:    "Das Sekretariat hat die Änderungen im Formular von {student} geprüft.",
		NoticeFamilyFormDeclined: "Das Sekretariat hat eine Änderung im Formular von {student} nicht übernommen. Die bisherige Angabe gilt weiter.",
		NoticeFamilyFormClosed:   "Die Angaben im Formular von {student}, die noch auf das Sekretariat warteten, wurden nicht übernommen, weil das Kind nicht mehr an der Schule ist.",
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
		NoticeFamilyFormReason:   "Reason: {reason}",
	},
}
