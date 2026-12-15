package i18n

// The texts of the personal API keys (slice 1D.20; REQ-TECH-SEC-014, REQ-CUST-GOV-031): the emails and the notices.
const (
	// MailAPIKeyCreatedSubject takes {school}; MailAPIKeyCreatedBody {first_name}, {school}, {name} (the key's name),
	// {expires} (its last day, dd.mm.yyyy) and {link} (the page of the keys).
	MailAPIKeyCreatedSubject Key = "mail.api_key_created.subject"
	MailAPIKeyCreatedBody    Key = "mail.api_key_created.body"
	// MailAPIKeyRevokedSubject takes {school}; MailAPIKeyRevokedBody {first_name}, {school}, {name}, {by} (who revoked
	// it, with the role) and {link}.
	MailAPIKeyRevokedSubject Key = "mail.api_key_revoked.subject"
	MailAPIKeyRevokedBody    Key = "mail.api_key_revoked.body"
	// NoticeTopicAPI is the topic of the notices about API keys and the neutral email of a narrowed access.
	NoticeTopicAPI Key = "notice.topic.api"
	// NoticeAPIKeyRevoked takes {name} and {by}: the school admin revoked the reader's key.
	NoticeAPIKeyRevoked Key = "notice.api_key_revoked"
	// NoticeAPIAccessOff and NoticeAPIAccessStaff: the school switched the API access off, or to the staff, so the
	// reader's keys stop working.
	NoticeAPIAccessOff   Key = "notice.api_access_off"
	NoticeAPIAccessStaff Key = "notice.api_access_staff"
)

func init() {
	for locale, texts := range apiKeyCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var apiKeyCatalogs = map[Locale]map[Key]string{
	DeCH: {
		MailAPIKeyCreatedSubject: "Ein API-Schlüssel wurde erstellt",
		MailAPIKeyCreatedBody: "Hallo {first_name}\n\n" +
			"Für dein Konto bei {school} wurde der API-Schlüssel «{name}» erstellt. Er gilt bis {expires}.\n\n" +
			"Warst du es nicht? Widerrufe den Schlüssel sofort unter {link} und melde dich bei der Schule.\n",
		MailAPIKeyRevokedSubject: "Dein API-Schlüssel wurde widerrufen",
		MailAPIKeyRevokedBody: "Hallo {first_name}\n\n" +
			"Dein API-Schlüssel «{name}» wurde von {by} widerrufen. Werkzeuge, die ihn benutzen, haben keinen Zugang mehr.\n\n" +
			"Deine Schlüssel: {link}\n",
		NoticeTopicAPI:       "API-Zugang",
		NoticeAPIKeyRevoked:  "Dein API-Schlüssel «{name}» wurde von {by} widerrufen.",
		NoticeAPIAccessOff:   "Die Schule hat den API-Zugang ausgeschaltet. Deine API-Schlüssel wirken nicht mehr.",
		NoticeAPIAccessStaff: "Die Schule hat den API-Zugang auf Mitarbeitende beschränkt. Deine API-Schlüssel wirken nicht mehr.",
	},
	FrCH: {
		MailAPIKeyCreatedSubject: "Une clé API a été créée",
		MailAPIKeyCreatedBody: "Bonjour {first_name}\n\n" +
			"La clé API « {name} » a été créée pour ton compte chez {school}. Elle est valable jusqu'au {expires}.\n\n" +
			"Ce n'était pas toi ? Révoque la clé tout de suite sous {link} et contacte l'école.\n",
		MailAPIKeyRevokedSubject: "Ta clé API a été révoquée",
		MailAPIKeyRevokedBody: "Bonjour {first_name}\n\n" +
			"Ta clé API « {name} » a été révoquée par {by}. Les outils qui l'utilisent n'ont plus d'accès.\n\n" +
			"Tes clés : {link}\n",
		NoticeTopicAPI:       "Accès API",
		NoticeAPIKeyRevoked:  "Ta clé API « {name} » a été révoquée par {by}.",
		NoticeAPIAccessOff:   "L'école a désactivé l'accès API. Tes clés API ne fonctionnent plus.",
		NoticeAPIAccessStaff: "L'école a limité l'accès API au personnel. Tes clés API ne fonctionnent plus.",
	},
	ItCH: {
		MailAPIKeyCreatedSubject: "È stata creata una chiave API",
		MailAPIKeyCreatedBody: "Ciao {first_name}\n\n" +
			"Per il tuo account presso {school} è stata creata la chiave API «{name}». È valida fino al {expires}.\n\n" +
			"Non sei stato tu? Revoca subito la chiave su {link} e contatta la scuola.\n",
		MailAPIKeyRevokedSubject: "La tua chiave API è stata revocata",
		MailAPIKeyRevokedBody: "Ciao {first_name}\n\n" +
			"La tua chiave API «{name}» è stata revocata da {by}. Gli strumenti che la usano non hanno più accesso.\n\n" +
			"Le tue chiavi: {link}\n",
		NoticeTopicAPI:       "Accesso API",
		NoticeAPIKeyRevoked:  "La tua chiave API «{name}» è stata revocata da {by}.",
		NoticeAPIAccessOff:   "La scuola ha disattivato l'accesso API. Le tue chiavi API non funzionano più.",
		NoticeAPIAccessStaff: "La scuola ha limitato l'accesso API al personale. Le tue chiavi API non funzionano più.",
	},
	En: {
		MailAPIKeyCreatedSubject: "An API key was created",
		MailAPIKeyCreatedBody: "Hello {first_name}\n\n" +
			"The API key \"{name}\" was created for your account at {school}. It is valid until {expires}.\n\n" +
			"Was it not you? Revoke the key at once at {link} and contact the school.\n",
		MailAPIKeyRevokedSubject: "Your API key was revoked",
		MailAPIKeyRevokedBody: "Hello {first_name}\n\n" +
			"Your API key \"{name}\" was revoked by {by}. Tools that use it have no access any more.\n\n" +
			"Your keys: {link}\n",
		NoticeTopicAPI:       "API access",
		NoticeAPIKeyRevoked:  "Your API key \"{name}\" was revoked by {by}.",
		NoticeAPIAccessOff:   "The school switched the API access off. Your API keys no longer work.",
		NoticeAPIAccessStaff: "The school limited the API access to the staff. Your API keys no longer work.",
	},
}
