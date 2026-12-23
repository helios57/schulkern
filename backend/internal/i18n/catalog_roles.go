package i18n

// The roles with their days (slice 9B.9; REQ-CUST-GOV-066): {role}, {from}, {until}.
const (
	RoleFrom  Key = "role.from"
	RoleUntil Key = "role.until"
	RoleSpan  Key = "role.span"
	// MailRolesPlannedBody is the body of MailRolesChangedSubject for a change that begins or ends later; its parameters are the same.
	MailRolesPlannedBody Key = "mail.roles_planned.body"
	// MailRolesEndedBody is the body for the end of a person's last role.
	MailRolesEndedBody Key = "mail.roles_ended.body"
	// The notices of the school admins about the days of somebody's roles: {name}, {day}, {before}.
	NoticeTopicRoleDays   Key = "notice.topic.role_days"
	NoticeRoleDaysPlanned Key = "notice.role_days.planned"
	NoticeRoleDaysChanged Key = "notice.role_days.changed"
	NoticeRoleDaysLifted  Key = "notice.role_days.lifted"
	NoticeRoleDaysFailed  Key = "notice.role_days.failed"
)

func init() {
	for locale, texts := range map[Locale]map[Key]string{
		DeCH: {
			MailRolesEndedBody: "Hallo {first_name}\n\n" +
				"Rollen: {before} → {after}\n" +
				"Festgelegt von {actor}.\n\n" +
				"Deine letzte Rolle bei {school} ist zu Ende, und damit dein Zugang für die Arbeit. Deine offenen Sitzungen sind beendet. Bist du auch Elternteil, meldest du dich wie bisher an.\n\n" +
				"Fragen dazu beantwortet das Schulbüro von {school}.\n\n" +
				"{school}\n",
			NoticeTopicRoleDays:   "Rollen von {name}",
			NoticeRoleDaysPlanned: "Die letzte Rolle endet am {day}, danach endet der Zugang. Wer etwas übernimmt, legst du mit dem Austritt auf der Personenseite fest.",
			NoticeRoleDaysChanged: "Die letzte Rolle endet am {day} statt am {before}, danach endet der Zugang.",
			NoticeRoleDaysLifted:  "Der Zugang endet nicht mehr am {before}.",
			NoticeRoleDaysFailed:  "Eine Rolle konnte am {day} nicht beginnen oder enden. Was zu Ende ist, gilt nicht mehr; was beginnen sollte, gilt noch nicht. Prüfe die Rollen auf der Personenseite.",
			RoleFrom:              "{role} (ab {from})", RoleUntil: "{role} (bis {until})", RoleSpan: "{role} (ab {from} bis {until})",
			MailRolesPlannedBody: "Hallo {first_name}\n\n" +
				"Rollen: {before} → {after}\n" +
				"Geändert von {actor}.\n\n" +
				"Heute ändert sich für dich nichts. An dem Tag, an dem eine Rolle beginnt, oder nach ihrem letzten Tag meldest du dich bei {school} neu an.\n\n" +
				"Fragen dazu beantwortet das Schulbüro von {school}.\n\n" +
				"{school}\n",
		},
		FrCH: {
			MailRolesEndedBody: "Bonjour {first_name}\n\n" +
				"Rôles : {before} → {after}\n" +
				"Décidé par {actor}.\n\n" +
				"Ton dernier rôle chez {school} est terminé, et avec lui ton accès pour le travail. Tes sessions ouvertes sont fermées. Si tu es aussi parent, tu te connectes comme avant.\n\n" +
				"Le secrétariat de {school} répond à tes questions.\n\n" +
				"{school}\n",
			NoticeTopicRoleDays:   "Rôles de {name}",
			NoticeRoleDaysPlanned: "Le dernier rôle se termine le {day}, puis l’accès prend fin. Planifie le départ sur la page de la personne pour dire qui prend la relève.",
			NoticeRoleDaysChanged: "Le dernier rôle se termine le {day} au lieu du {before}, puis l’accès prend fin.",
			NoticeRoleDaysLifted:  "L’accès ne prend plus fin le {before}.",
			NoticeRoleDaysFailed:  "Un rôle n’a pas pu commencer ou se terminer le {day}. Ce qui est terminé ne vaut plus ; ce qui devait commencer ne vaut pas encore. Vérifie les rôles sur la page de la personne.",
			RoleFrom:              "{role} (dès le {from})", RoleUntil: "{role} (jusqu'au {until})", RoleSpan: "{role} (du {from} au {until})",
			MailRolesPlannedBody: "Bonjour {first_name}\n\n" +
				"Rôles : {before} → {after}\n" +
				"Modifiés par {actor}.\n\n" +
				"Rien ne change pour toi aujourd'hui. Le jour où un rôle commence, ou après son dernier jour, tu te reconnectes chez {school}.\n\n" +
				"Le secrétariat de {school} répond à tes questions.\n\n" +
				"{school}\n",
		},
		ItCH: {
			MailRolesEndedBody: "Ciao {first_name}\n\n" +
				"Ruoli: {before} → {after}\n" +
				"Deciso da {actor}.\n\n" +
				"Il tuo ultimo ruolo presso {school} è terminato, e con esso il tuo accesso per il lavoro. Le tue sessioni aperte sono chiuse. Se sei anche genitore, accedi come prima.\n\n" +
				"Per domande rivolgiti alla segreteria di {school}.\n\n" +
				"{school}\n",
			NoticeTopicRoleDays:   "Ruoli di {name}",
			NoticeRoleDaysPlanned: "L’ultimo ruolo termina il {day}, poi termina l’accesso. Pianifica l’uscita nella pagina della persona per dire chi subentra.",
			NoticeRoleDaysChanged: "L’ultimo ruolo termina il {day} invece del {before}, poi termina l’accesso.",
			NoticeRoleDaysLifted:  "L’accesso non termina più il {before}.",
			NoticeRoleDaysFailed:  "Un ruolo non è potuto cominciare o terminare il {day}. Ciò che è terminato non vale più; ciò che doveva cominciare non vale ancora. Controlla i ruoli nella pagina della persona.",
			RoleFrom:              "{role} (dal {from})", RoleUntil: "{role} (fino al {until})", RoleSpan: "{role} (dal {from} al {until})",
			MailRolesPlannedBody: "Ciao {first_name}\n\n" +
				"Ruoli: {before} → {after}\n" +
				"Modificati da {actor}.\n\n" +
				"Oggi per te non cambia nulla. Il giorno in cui un ruolo comincia, o dopo il suo ultimo giorno, accedi di nuovo a {school}.\n\n" +
				"Per domande rivolgiti alla segreteria di {school}.\n\n" +
				"{school}\n",
		},
		En: {
			MailRolesEndedBody: "Hello {first_name}\n\n" +
				"Roles: {before} → {after}\n" +
				"Set by {actor}.\n\n" +
				"Your last role at {school} has ended, and with it your access for work. Your open sessions have ended. If you are a parent too, you sign in as before.\n\n" +
				"The office of {school} answers your questions.\n\n" +
				"{school}\n",
			NoticeTopicRoleDays:   "Roles of {name}",
			NoticeRoleDaysPlanned: "The last role ends on {day}, then the access ends. Plan the exit on the person’s page to say who takes over.",
			NoticeRoleDaysChanged: "The last role ends on {day} instead of {before}, then the access ends.",
			NoticeRoleDaysLifted:  "The access does not end on {before} any more.",
			NoticeRoleDaysFailed:  "A role could not begin or end on {day}. What has ended does not hold any more; what should have begun does not hold yet. Check the roles on the person’s page.",
			RoleFrom:              "{role} (from {from})", RoleUntil: "{role} (until {until})", RoleSpan: "{role} (from {from} to {until})",
			MailRolesPlannedBody: "Hello {first_name}\n\n" +
				"Roles: {before} → {after}\n" +
				"Changed by {actor}.\n\n" +
				"Nothing changes for you today. On the day a role begins, or after its last day, you sign in at {school} again.\n\n" +
				"The office of {school} answers your questions.\n\n" +
				"{school}\n",
		},
	} {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// RoleNames are the school's own names of the roles, by the role's name of internal/core/authz ("CARE_STAFF"); nil for none.
type RoleNames map[string]string

// Of is the name of a role: the school's, else the built-in one of the language.
func (n RoleNames) Of(l Locale, role string) string {
	if own := n[role]; own != "" {
		return own
	}
	return T(l, RoleKey(role), nil)
}
