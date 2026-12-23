package i18n

// The roles with their days (slice 9B.9; REQ-CUST-GOV-066): {role}, {from}, {until}.
const (
	RoleFrom  Key = "role.from"
	RoleUntil Key = "role.until"
	RoleSpan  Key = "role.span"
	// MailRolesPlannedBody is the body of MailRolesChangedSubject for a change that begins or ends later; its parameters are the same.
	MailRolesPlannedBody Key = "mail.roles_planned.body"
)

func init() {
	for locale, texts := range map[Locale]map[Key]string{
		DeCH: {
			RoleFrom: "{role} (ab {from})", RoleUntil: "{role} (bis {until})", RoleSpan: "{role} (ab {from} bis {until})",
			MailRolesPlannedBody: "Hallo {first_name}\n\n" +
				"Rollen: {before} → {after}\n" +
				"Geändert von {actor}.\n\n" +
				"Heute ändert sich für dich nichts. An dem Tag, an dem eine Rolle beginnt, oder nach ihrem letzten Tag meldest du dich bei {school} neu an.\n\n" +
				"Fragen dazu beantwortet das Schulbüro von {school}.\n\n" +
				"{school}\n",
		},
		FrCH: {
			RoleFrom: "{role} (dès le {from})", RoleUntil: "{role} (jusqu'au {until})", RoleSpan: "{role} (du {from} au {until})",
			MailRolesPlannedBody: "Bonjour {first_name}\n\n" +
				"Rôles : {before} → {after}\n" +
				"Modifiés par {actor}.\n\n" +
				"Rien ne change pour toi aujourd'hui. Le jour où un rôle commence, ou après son dernier jour, tu te reconnectes chez {school}.\n\n" +
				"Le secrétariat de {school} répond à tes questions.\n\n" +
				"{school}\n",
		},
		ItCH: {
			RoleFrom: "{role} (dal {from})", RoleUntil: "{role} (fino al {until})", RoleSpan: "{role} (dal {from} al {until})",
			MailRolesPlannedBody: "Ciao {first_name}\n\n" +
				"Ruoli: {before} → {after}\n" +
				"Modificati da {actor}.\n\n" +
				"Oggi per te non cambia nulla. Il giorno in cui un ruolo comincia, o dopo il suo ultimo giorno, accedi di nuovo a {school}.\n\n" +
				"Per domande rivolgiti alla segreteria di {school}.\n\n" +
				"{school}\n",
		},
		En: {
			RoleFrom: "{role} (from {from})", RoleUntil: "{role} (until {until})", RoleSpan: "{role} (from {from} to {until})",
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
