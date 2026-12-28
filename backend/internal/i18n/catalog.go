package i18n

// The keys of the emails.
const (
	// MailMagicLinkSubject takes {school}.
	MailMagicLinkSubject Key = "mail.magic_link.subject"
	// MailMagicLinkBody takes {first_name}, {school} and {link}.
	MailMagicLinkBody Key = "mail.magic_link.body"
	// MailAccountLockedSubject and the three keys after it take {first_name} and {school}: the
	// neutral emails of a lock and an unlock (UJ-01.S4, UJ-17.S10), without a reason.
	MailAccountLockedSubject   Key = "mail.account_locked.subject"
	MailAccountLockedBody      Key = "mail.account_locked.body"
	MailAccountUnlockedSubject Key = "mail.account_unlocked.subject"
	MailAccountUnlockedBody    Key = "mail.account_unlocked.body"
	// MailRolesChangedSubject takes {school}; MailRolesChangedBody {first_name}, {school}, {before},
	// {after} (the role names in the reader's language) and {actor}: the email of a role change
	// (UJ-01.S11), sent in any case (PROFILES §3).
	MailRolesChangedSubject Key = "mail.roles_changed.subject"
	MailRolesChangedBody    Key = "mail.roles_changed.body"
	// MailInvitationSubject takes {school}; MailInvitationBody {first_name}, {school}, {link} and
	// {until} (the last day the link works, dd.mm.yyyy): the invitation (UJ-01.S1, S5, E8).
	MailInvitationSubject Key = "mail.invitation.subject"
	MailInvitationBody    Key = "mail.invitation.body"
	// MailNoticeSubject takes {school}; MailNoticeBody {first_name}, {school}, {topic} and {link}: the
	// neutral email of a notice (slice 1A.8, PROFILES §3): a topic and a link, never a child's name,
	// a coach or another detail.
	MailNoticeSubject Key = "mail.notice.subject"
	MailNoticeBody    Key = "mail.notice.body"
	// The topics of the neutral email, one per group of notice kinds.
	NoticeTopicCoach    Key = "notice.topic.coach"
	NoticeTopicGuardian Key = "notice.topic.guardian"
	NoticeTopicRoles    Key = "notice.topic.roles"
	NoticeTopicOther    Key = "notice.topic.other"
	// The texts of the notification list (slice 1A.9), rendered on the server in the reader's
	// language. NoticeBy takes {name} and {role}: who made the change; NoticeBySchool is a change
	// without a person (an import, a job, a deleted account); NoticeNobody stands for a coach or a
	// right that is not there.
	NoticeBy       Key = "notice.by"
	NoticeBySchool Key = "notice.by_school"
	NoticeNobody   Key = "notice.nobody"
	// NoticeNone stands for an empty list of rights or roles.
	NoticeNone Key = "notice.none"
	// NoticeCoach takes {student}, {before} and {after}; NoticeCoachOwn, for the student herself,
	// {before} and {after}.
	NoticeCoach    Key = "notice.coach"
	NoticeCoachOwn Key = "notice.coach_own"
	// NoticeGuardianLinked takes {student} and {after} (the rights); NoticeGuardianFlags {student},
	// {before} and {after}; NoticeGuardianUnlinked {student}.
	NoticeGuardianLinked Key = "notice.guardian_linked"
	NoticeGuardianFlags  Key = "notice.guardian_flags"
	// NoticeGuardianFrom follows it when the rights hold from a later day on: {date}.
	NoticeGuardianFrom Key = "notice.guardian_from"
	// NoticeGuardianUntil follows them when the rights have a last day: {date}.
	NoticeGuardianUntil    Key = "notice.guardian_until"
	NoticeGuardianUnlinked Key = "notice.guardian_unlinked"
	// NoticeRoles takes {before} and {after} (the role names).
	NoticeRoles Key = "notice.roles"
	// MailPasswordSetSubject takes {school}; MailPasswordSetBody {first_name}, {school} and {link}
	// (the login page): a password was set for the account (UJ-11.S14), never the password itself.
	MailPasswordSetSubject Key = "mail.password_set.subject"
	MailPasswordSetBody    Key = "mail.password_set.body"
	// MailProviderLinkedSubject takes {method}; MailProviderLinkedBody {first_name}, {school},
	// {method} and {link}: a Google or Microsoft account now signs the person in (UJ-01.S2, S7).
	MailProviderLinkedSubject Key = "mail.provider_linked.subject"
	MailProviderLinkedBody    Key = "mail.provider_linked.body"
	// MethodGoogle and MethodMicrosoft are the names of the two providers as sign-in methods.
	MethodGoogle    Key = "method.google"
	MethodMicrosoft Key = "method.microsoft"
	// MailFactorAddedSubject takes {school}; MailFactorAddedBody {first_name}, {school} and {link}
	// (the login page): a guardian or student added a second factor (UJ-11.S12), never the secret.
	MailFactorAddedSubject Key = "mail.factor_added.subject"
	MailFactorAddedBody    Key = "mail.factor_added.body"
)

// FlagKey is the key of a guardian right's name ("flag.custody"), as the person page shows it.
func FlagKey(name string) Key { return Key("flag." + name) }

// The names of a guardian's rights (internal/core/people Flags order: custody, academic_view, billing,
// pickup, consent_authority, info_only).
var flagNames = map[Locale][6]string{
	DeCH: {"Sorgerecht", "Schulisches", "Rechnungen", "Abholen", "Einwilligungen", "Nur Information"},
	FrCH: {"Autorité parentale", "Scolarité", "Factures", "Récupérer", "Consentements", "Information seulement"},
	ItCH: {"Autorità parentale", "Scuola", "Fatture", "Ritiro", "Consensi", "Solo informazione"},
	En:   {"Custody", "School matters", "Invoices", "Pick-up", "Consents", "Information only"},
}

var flagKeys = [6]string{"custody", "academic_view", "billing", "pickup", "consent_authority", "info_only"}

// RoleKey is the key of a role's name ("role.TEACHER"), as the role switcher shows it.
func RoleKey(name string) Key { return Key("role." + name) }

// The role names of the emails (internal/core/authz order).
var roleNames = map[Locale][10]string{
	DeCH: {"Elternteil", "Schülerin oder Schüler", "Lehrperson", "Sekretariat", "Küche", "Betreuung", "Busfahrdienst", "Finanzen", "Schulleitung", "Datenschutz"},
	FrCH: {"Parent", "Élève", "Enseignant·e", "Secrétariat", "Cuisine", "Accueil extrascolaire", "Transport scolaire", "Finances", "Direction", "Protection des données"},
	ItCH: {"Genitore", "Allieva o allievo", "Docente", "Segreteria", "Cucina", "Accoglienza", "Trasporto scolastico", "Finanze", "Direzione", "Protezione dei dati"},
	En:   {"Parent", "Student", "Teacher", "Office", "Kitchen", "Care", "School bus", "Finance", "School leadership", "Data protection"},
}

// roleKeys are the names of the roles in bit order (internal/core/authz).
var roleKeys = [10]string{"GUARDIAN", "STUDENT_OS", "TEACHER", "SECRETARY", "KITCHEN_STAFF", "CARE_STAFF", "BUS_DRIVER", "FINANCE_ADMIN", "SCHOOL_ADMIN", "DPO_AUDITOR"}

// ownNames are the names of the roles and of a guardian's rights.
func ownNames() map[Locale]map[Key]string {
	out := map[Locale]map[Key]string{}
	for _, locale := range Locales {
		out[locale] = map[Key]string{}
		for i, name := range roleNames[locale] {
			out[locale][RoleKey(roleKeys[i])] = name
		}
		for i, name := range flagNames[locale] {
			out[locale][FlagKey(flagKeys[i])] = name
		}
	}
	return out
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func mainCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			MailMagicLinkSubject: "Dein Anmeldelink für {school}",
			MailMagicLinkBody: "Hallo {first_name}\n\n" +
				"Mit diesem Link meldest du dich bei {school} an:\n\n" +
				"{link}\n\n" +
				"Der Link ist 10 Minuten gültig und funktioniert einmal. Angemeldet wird das Gerät, auf dem du ihn öffnest.\n\n" +
				"Hast du keinen Link angefordert? Dann lösche diese E-Mail. Ohne deinen Klick passiert nichts.\n\n" +
				"{school}\n",
			MailAccountLockedSubject: "Konto gesperrt",
			MailAccountLockedBody: "Hallo {first_name}\n\n" +
				"Dein Konto bei {school} ist gesperrt. Du kannst dich im Moment nicht anmelden; deine Angaben bleiben erhalten.\n\n" +
				"Fragen dazu beantwortet das Sekretariat von {school}.\n\n" +
				"{school}\n",
			MailAccountUnlockedSubject: "Konto entsperrt",
			MailAccountUnlockedBody: "Hallo {first_name}\n\n" +
				"Dein Konto bei {school} ist wieder entsperrt. Du kannst dich wie gewohnt anmelden.\n\n" +
				"Fragen dazu beantwortet das Sekretariat von {school}.\n\n" +
				"{school}\n",
			MailRolesChangedSubject: "Rollen geändert",
			MailRolesChangedBody: "Hallo {first_name}\n\n" +
				"Rollen: {before} → {after}\n" +
				"Geändert von {actor}.\n\n" +
				"Deine offenen Sitzungen bei {school} sind beendet. Melde dich neu an; danach wechselst du die Ansicht über dein Konto-Menü.\n\n" +
				"Fragen dazu beantwortet das Sekretariat von {school}.\n\n" +
				"{school}\n",
			MailInvitationSubject: "Einladung zu {school}",
			MailInvitationBody: "Hallo {first_name}\n\n" +
				"{school} lädt dich ins Schulportal ein. Mit diesem Link nimmst du die Einladung an:\n\n" +
				"{link}\n\n" +
				"Der Link ist bis am {until} gültig und funktioniert einmal. Beim Annehmen wählst du deine Sprache und wie du dich künftig anmeldest.\n\n" +
				"Ist die Einladung nicht für dich? Dann lösche diese E-Mail und melde es der Schule.\n\n" +
				"{school}\n",
			MailNoticeSubject: "Neue Mitteilung von {school}",
			MailNoticeBody: "Hallo {first_name}\n\n" +
				"Bei {school} gibt es eine neue Mitteilung für dich: {topic}.\n\n" +
				"Du liest sie nach der Anmeldung hier:\n\n" +
				"{link}\n\n" +
				"{school}\n",
			NoticeTopicCoach:       "Coach-Wechsel",
			NoticeTopicGuardian:    "Verknüpfung und Rechte als Elternteil",
			NoticeTopicRoles:       "Rollen",
			NoticeTopicOther:       "Änderung",
			NoticeBy:               "{name} ({role})",
			NoticeBySchool:         "Die Schule",
			NoticeNobody:           "niemand",
			NoticeNone:             "keine",
			NoticeCoach:            "Coach von {student}: {before} → {after}",
			NoticeCoachOwn:         "Dein Coach: {before} → {after}",
			NoticeGuardianLinked:   "{student} ist jetzt mit deinem Konto verknüpft. Deine Rechte: {after}",
			NoticeGuardianFlags:    "Deine Rechte für {student}: {before} → {after}",
			NoticeGuardianFrom:     "(ab {date})",
			NoticeGuardianUntil:    "(bis {date})",
			NoticeGuardianUnlinked: "{student} ist nicht mehr mit deinem Konto verknüpft.",
			NoticeRoles:            "Deine Rollen: {before} → {after}",
			MailPasswordSetSubject: "Neue Anmeldemethode: Passwort",
			MailPasswordSetBody: "Hallo {first_name}\n\n" +
				"Für dein Konto bei {school} ist jetzt ein Passwort festgelegt. Damit meldest du dich auf der Anmeldeseite an:\n\n" +
				"{link}\n\n" +
				"Warst du das nicht? Melde dich mit dem Anmeldelink an, lege unter «Konto» ein neues Passwort fest und melde es dem Sekretariat.\n\n" +
				"{school}\n",
			MailProviderLinkedSubject: "Neue Anmeldemethode: {method}",
			MailProviderLinkedBody: "Hallo {first_name}\n\n" +
				"Dein Konto bei {school} ist jetzt mit deinem {method} verbunden. Damit meldest du dich auf der Anmeldeseite an:\n\n" +
				"{link}\n\n" +
				"Warst du das nicht? Melde es sofort dem Sekretariat.\n\n" +
				"{school}\n",
			MethodGoogle:           "Google-Konto",
			MethodMicrosoft:        "Schulkonto (Microsoft)",
			MailFactorAddedSubject: "Neue Anmeldemethode: zweiter Faktor",
			MailFactorAddedBody: "Hallo {first_name}\n\n" +
				"Für dein Konto bei {school} ist jetzt ein zweiter Faktor (Authenticator-App) eingerichtet. Ab sofort fragt die Anmeldung nach dem Code:\n\n" +
				"{link}\n\n" +
				"Warst du das nicht? Melde es sofort dem Sekretariat.\n\n" +
				"{school}\n",
		},
		FrCH: {
			MailMagicLinkSubject: "Ton lien de connexion pour {school}",
			MailMagicLinkBody: "Bonjour {first_name}\n\n" +
				"Avec ce lien, tu te connectes à {school} :\n\n" +
				"{link}\n\n" +
				"Le lien est valable 10 minutes et ne fonctionne qu’une fois. C’est l’appareil sur lequel tu l’ouvres qui est connecté.\n\n" +
				"Tu n’as pas demandé de lien ? Supprime cet e-mail. Sans ton clic, rien ne se passe.\n\n" +
				"{school}\n",
			MailAccountLockedSubject: "Compte bloqué",
			MailAccountLockedBody: "Bonjour {first_name}\n\n" +
				"Ton compte chez {school} est bloqué. Tu ne peux pas te connecter pour le moment ; tes données sont conservées.\n\n" +
				"Le secrétariat de {school} répond à tes questions.\n\n" +
				"{school}\n",
			MailAccountUnlockedSubject: "Compte débloqué",
			MailAccountUnlockedBody: "Bonjour {first_name}\n\n" +
				"Ton compte chez {school} est de nouveau débloqué. Tu peux te connecter comme d’habitude.\n\n" +
				"Le secrétariat de {school} répond à tes questions.\n\n" +
				"{school}\n",
			MailRolesChangedSubject: "Rôles modifiés",
			MailRolesChangedBody: "Bonjour {first_name}\n\n" +
				"Rôles : {before} → {after}\n" +
				"Modifiés par {actor}.\n\n" +
				"Tes sessions ouvertes chez {school} sont terminées. Reconnecte-toi ; ensuite, tu changes de vue dans le menu de ton compte.\n\n" +
				"Le secrétariat de {school} répond à tes questions.\n\n" +
				"{school}\n",
			MailInvitationSubject: "Invitation à {school}",
			MailInvitationBody: "Bonjour {first_name}\n\n" +
				"{school} t’invite à son portail scolaire. Avec ce lien, tu acceptes l’invitation :\n\n" +
				"{link}\n\n" +
				"Le lien est valable jusqu’au {until} et ne fonctionne qu’une fois. En l’acceptant, tu choisis ta langue et ta façon de te connecter.\n\n" +
				"Cette invitation ne t’est pas destinée ? Supprime cet e-mail et signale-le à l’école.\n\n" +
				"{school}\n",
			MailNoticeSubject: "Nouveau message de {school}",
			MailNoticeBody: "Bonjour {first_name}\n\n" +
				"{school} a un nouveau message pour toi : {topic}.\n\n" +
				"Tu le lis après la connexion ici :\n\n" +
				"{link}\n\n" +
				"{school}\n",
			NoticeTopicCoach:       "Changement de coach",
			NoticeTopicGuardian:    "Lien et droits de parent",
			NoticeTopicRoles:       "Rôles",
			NoticeTopicOther:       "Modification",
			NoticeBy:               "{name} ({role})",
			NoticeBySchool:         "L’école",
			NoticeNobody:           "personne",
			NoticeNone:             "aucun",
			NoticeCoach:            "Coach de {student} : {before} → {after}",
			NoticeCoachOwn:         "Ton coach : {before} → {after}",
			NoticeGuardianLinked:   "{student} est maintenant lié·e à ton compte. Tes droits : {after}",
			NoticeGuardianFlags:    "Tes droits pour {student} : {before} → {after}",
			NoticeGuardianFrom:     "(dès le {date})",
			NoticeGuardianUntil:    "(jusqu’au {date})",
			NoticeGuardianUnlinked: "{student} n’est plus lié·e à ton compte.",
			NoticeRoles:            "Tes rôles : {before} → {after}",
			MailPasswordSetSubject: "Nouvelle méthode de connexion : mot de passe",
			MailPasswordSetBody: "Bonjour {first_name}\n\n" +
				"Un mot de passe est maintenant défini pour ton compte chez {school}. Tu l’utilises sur la page de connexion :\n\n" +
				"{link}\n\n" +
				"Ce n’était pas toi ? Connecte-toi avec le lien de connexion, définis un nouveau mot de passe sous « Compte » et signale-le au secrétariat.\n\n" +
				"{school}\n",
			MailProviderLinkedSubject: "Nouvelle méthode de connexion : {method}",
			MailProviderLinkedBody: "Bonjour {first_name}\n\n" +
				"Ton compte chez {school} est maintenant relié à ton {method}. Tu l’utilises sur la page de connexion :\n\n" +
				"{link}\n\n" +
				"Ce n’était pas toi ? Signale-le tout de suite au secrétariat.\n\n" +
				"{school}\n",
			MethodGoogle:           "compte Google",
			MethodMicrosoft:        "compte de l’école (Microsoft)",
			MailFactorAddedSubject: "Nouvelle méthode de connexion : deuxième facteur",
			MailFactorAddedBody: "Bonjour {first_name}\n\n" +
				"Un deuxième facteur (application d’authentification) est maintenant configuré pour ton compte chez {school}. Dès maintenant, la connexion demande le code :\n\n" +
				"{link}\n\n" +
				"Ce n’était pas toi ? Signale-le tout de suite au secrétariat.\n\n" +
				"{school}\n",
		},
		ItCH: {
			MailMagicLinkSubject: "Il tuo link di accesso per {school}",
			MailMagicLinkBody: "Ciao {first_name}\n\n" +
				"Con questo link accedi a {school}:\n\n" +
				"{link}\n\n" +
				"Il link è valido 10 minuti e funziona una sola volta. Viene connesso il dispositivo su cui lo apri.\n\n" +
				"Non hai richiesto un link? Elimina questa e-mail. Senza il tuo clic non succede nulla.\n\n" +
				"{school}\n",
			MailAccountLockedSubject: "Account bloccato",
			MailAccountLockedBody: "Ciao {first_name}\n\n" +
				"Il tuo account presso {school} è bloccato. Al momento non puoi accedere; i tuoi dati restano conservati.\n\n" +
				"Per domande rivolgiti alla segreteria di {school}.\n\n" +
				"{school}\n",
			MailAccountUnlockedSubject: "Account sbloccato",
			MailAccountUnlockedBody: "Ciao {first_name}\n\n" +
				"Il tuo account presso {school} è di nuovo sbloccato. Puoi accedere come sempre.\n\n" +
				"Per domande rivolgiti alla segreteria di {school}.\n\n" +
				"{school}\n",
			MailRolesChangedSubject: "Ruoli modificati",
			MailRolesChangedBody: "Ciao {first_name}\n\n" +
				"Ruoli: {before} → {after}\n" +
				"Modificati da {actor}.\n\n" +
				"Le tue sessioni aperte presso {school} sono terminate. Accedi di nuovo; poi cambi la vista dal menu del tuo account.\n\n" +
				"Per domande rivolgiti alla segreteria di {school}.\n\n" +
				"{school}\n",
			MailInvitationSubject: "Invito a {school}",
			MailInvitationBody: "Ciao {first_name}\n\n" +
				"{school} ti invita al suo portale scolastico. Con questo link accetti l’invito:\n\n" +
				"{link}\n\n" +
				"Il link è valido fino al {until} e funziona una sola volta. Accettando scegli la tua lingua e come accedere in futuro.\n\n" +
				"L’invito non è per te? Elimina questa e-mail e segnalalo alla scuola.\n\n" +
				"{school}\n",
			MailNoticeSubject: "Nuovo messaggio da {school}",
			MailNoticeBody: "Ciao {first_name}\n\n" +
				"{school} ha un nuovo messaggio per te: {topic}.\n\n" +
				"Lo leggi dopo l’accesso qui:\n\n" +
				"{link}\n\n" +
				"{school}\n",
			NoticeTopicCoach:       "Cambio di coach",
			NoticeTopicGuardian:    "Collegamento e diritti di genitore",
			NoticeTopicRoles:       "Ruoli",
			NoticeTopicOther:       "Modifica",
			NoticeBy:               "{name} ({role})",
			NoticeBySchool:         "La scuola",
			NoticeNobody:           "nessuno",
			NoticeNone:             "nessuno",
			NoticeCoach:            "Coach di {student}: {before} → {after}",
			NoticeCoachOwn:         "Il tuo coach: {before} → {after}",
			NoticeGuardianLinked:   "{student} è ora collegato/a al tuo account. I tuoi diritti: {after}",
			NoticeGuardianFlags:    "I tuoi diritti per {student}: {before} → {after}",
			NoticeGuardianFrom:     "(dal {date})",
			NoticeGuardianUntil:    "(fino al {date})",
			NoticeGuardianUnlinked: "{student} non è più collegato/a al tuo account.",
			NoticeRoles:            "I tuoi ruoli: {before} → {after}",
			MailPasswordSetSubject: "Nuovo metodo di accesso: password",
			MailPasswordSetBody: "Ciao {first_name}\n\n" +
				"Per il tuo account presso {school} ora è impostata una password. La usi nella pagina di accesso:\n\n" +
				"{link}\n\n" +
				"Non sei stata o stato tu? Accedi con il link di accesso, imposta una nuova password sotto «Account» e segnalalo alla segreteria.\n\n" +
				"{school}\n",
			MailProviderLinkedSubject: "Nuovo metodo di accesso: {method}",
			MailProviderLinkedBody: "Ciao {first_name}\n\n" +
				"Il tuo account presso {school} è ora collegato al tuo {method}. Lo usi nella pagina di accesso:\n\n" +
				"{link}\n\n" +
				"Non sei stata o stato tu? Segnalalo subito alla segreteria.\n\n" +
				"{school}\n",
			MethodGoogle:           "account Google",
			MethodMicrosoft:        "account della scuola (Microsoft)",
			MailFactorAddedSubject: "Nuovo metodo di accesso: secondo fattore",
			MailFactorAddedBody: "Ciao {first_name}\n\n" +
				"Per il tuo account presso {school} ora è configurato un secondo fattore (app di autenticazione). D’ora in poi l’accesso chiede il codice:\n\n" +
				"{link}\n\n" +
				"Non sei stata o stato tu? Segnalalo subito alla segreteria.\n\n" +
				"{school}\n",
		},
		En: {
			MailMagicLinkSubject: "Your sign-in link for {school}",
			MailMagicLinkBody: "Hello {first_name}\n\n" +
				"Use this link to sign in to {school}:\n\n" +
				"{link}\n\n" +
				"The link is valid for 10 minutes and works once. The device on which you open it is signed in.\n\n" +
				"Did you not ask for a link? Delete this email. Nothing happens without your click.\n\n" +
				"{school}\n",
			MailAccountLockedSubject: "Account locked",
			MailAccountLockedBody: "Hello {first_name}\n\n" +
				"Your account at {school} is locked. You cannot sign in for now; your data is kept.\n\n" +
				"The office of {school} answers your questions.\n\n" +
				"{school}\n",
			MailAccountUnlockedSubject: "Account unlocked",
			MailAccountUnlockedBody: "Hello {first_name}\n\n" +
				"Your account at {school} is unlocked again. You can sign in as usual.\n\n" +
				"The office of {school} answers your questions.\n\n" +
				"{school}\n",
			MailRolesChangedSubject: "Roles changed",
			MailRolesChangedBody: "Hello {first_name}\n\n" +
				"Roles: {before} → {after}\n" +
				"Changed by {actor}.\n\n" +
				"Your open sessions at {school} have ended. Sign in again; then you switch the view in your account menu.\n\n" +
				"The office of {school} answers your questions.\n\n" +
				"{school}\n",
			MailInvitationSubject: "Invitation to {school}",
			MailInvitationBody: "Hello {first_name}\n\n" +
				"{school} invites you to its school portal. Use this link to accept the invitation:\n\n" +
				"{link}\n\n" +
				"The link is valid until {until} and works once. When you accept, you choose your language and how you sign in from then on.\n\n" +
				"Is this invitation not for you? Delete this email and tell the school.\n\n" +
				"{school}\n",
			MailNoticeSubject: "New message from {school}",
			MailNoticeBody: "Hello {first_name}\n\n" +
				"{school} has a new message for you: {topic}.\n\n" +
				"You can read it after signing in here:\n\n" +
				"{link}\n\n" +
				"{school}\n",
			NoticeTopicCoach:       "Coach change",
			NoticeTopicGuardian:    "Link and rights as a parent",
			NoticeTopicRoles:       "Roles",
			NoticeTopicOther:       "Change",
			NoticeBy:               "{name} ({role})",
			NoticeBySchool:         "The school",
			NoticeNobody:           "nobody",
			NoticeNone:             "none",
			NoticeCoach:            "Coach of {student}: {before} → {after}",
			NoticeCoachOwn:         "Your coach: {before} → {after}",
			NoticeGuardianLinked:   "{student} is now linked to your account. Your rights: {after}",
			NoticeGuardianFlags:    "Your rights for {student}: {before} → {after}",
			NoticeGuardianFrom:     "(from {date})",
			NoticeGuardianUntil:    "(until {date})",
			NoticeGuardianUnlinked: "{student} is no longer linked to your account.",
			NoticeRoles:            "Your roles: {before} → {after}",
			MailPasswordSetSubject: "New sign-in method: password",
			MailPasswordSetBody: "Hello {first_name}\n\n" +
				"A password is now set for your account at {school}. You use it on the sign-in page:\n\n" +
				"{link}\n\n" +
				"Wasn't this you? Sign in with the sign-in link, set a new password under \"Account\" and tell the school office.\n\n" +
				"{school}\n",
			MailProviderLinkedSubject: "New sign-in method: {method}",
			MailProviderLinkedBody: "Hello {first_name}\n\n" +
				"Your account at {school} is now connected to your {method}. You use it on the sign-in page:\n\n" +
				"{link}\n\n" +
				"Wasn't this you? Tell the school office at once.\n\n" +
				"{school}\n",
			MethodGoogle:           "Google account",
			MethodMicrosoft:        "school account (Microsoft)",
			MailFactorAddedSubject: "New sign-in method: second factor",
			MailFactorAddedBody: "Hello {first_name}\n\n" +
				"A second factor (authenticator app) is now set up for your account at {school}. From now on, signing in asks for the code:\n\n" +
				"{link}\n\n" +
				"Wasn't this you? Tell the school office at once.\n\n" +
				"{school}\n",
		},
	}
}
