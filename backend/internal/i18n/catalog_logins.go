package i18n

// The texts of the feature logins (issue #398; REQ-CUST-GOV-060): the notice about a changed login, and the slip, which is written in the language of
// the child.
const (
	NoticeTopicLogins Key = "notice.topic.logins"
	// NoticeLoginChanged takes {first_name} and {service}, never a value.
	NoticeLoginChanged Key = "notice.logins.changed"
	// LoginSlipTitle stands under the name of the child, LoginSlipUnreadable in the place of a value that does not open.
	LoginSlipTitle      Key = "logins.slip.title"
	LoginSlipUnreadable Key = "logins.slip.unreadable"
)

func init() {
	for locale, texts := range loginsCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var loginsCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicLogins:   "Zugangsdaten",
		NoticeLoginChanged:  "Die Zugangsdaten von {first_name} für {service} wurden geändert",
		LoginSlipTitle:      "Zugangsdaten",
		LoginSlipUnreadable: "nicht lesbar, bitte im Sekretariat melden",
	},
	FrCH: {
		NoticeTopicLogins:   "Données d'accès",
		NoticeLoginChanged:  "Les données d'accès de {first_name} pour {service} ont été modifiées",
		LoginSlipTitle:      "Données d'accès",
		LoginSlipUnreadable: "illisible, merci de t'adresser au secrétariat",
	},
	ItCH: {
		NoticeTopicLogins:   "Dati di accesso",
		NoticeLoginChanged:  "I dati di accesso di {first_name} per {service} sono stati modificati",
		LoginSlipTitle:      "Dati di accesso",
		LoginSlipUnreadable: "illeggibile, rivolgiti alla segreteria",
	},
	En: {
		NoticeTopicLogins:   "Logins",
		NoticeLoginChanged:  "The login of {first_name} for {service} was changed",
		LoginSlipTitle:      "Logins",
		LoginSlipUnreadable: "not readable, please ask the school office",
	},
}
