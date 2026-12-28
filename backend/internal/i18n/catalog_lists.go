package i18n

// The texts of the telephone list and the class list as A4 PDF (slices 9B.5 and 9B.6; REQ-CUST-GOV-049, -052; UJ-17.S123, S126).
const (
	ListPhonesTitle Key = "lists.phones.title"
	// ListPhonesFile and ListClassesFile are the names of the files without the date.
	ListPhonesFile Key = "lists.phones.file"
	// ListChildren takes {n}, ListSelection {n} and {of}: the page was searched, so the file holds fewer children than the site and level have.
	ListChildren    Key = "lists.children"
	ListChildrenOne Key = "lists.children.one"
	ListSelection   Key = "lists.selection"
	ListAllSites    Key = "lists.all_sites"
	ListAllLevels   Key = "lists.all_levels"
	ListColRole     Key = "lists.col.role"
	ListColName     Key = "lists.col.name"
	ListColPrivate  Key = "lists.col.private"
	ListColWork     Key = "lists.col.work"
	ListColMobile   Key = "lists.col.mobile"
	ListColEmail    Key = "lists.col.email"
	// ListNotTo takes {name}; ListHomeOf {names}, before the address of one of several households.
	ListNotTo     Key = "lists.not_to"
	ListHomeOf    Key = "lists.home_of"
	ListNoCustody Key = "lists.no_custody"
	ListOwnChild  Key = "lists.own_child"
	// ListClassesTitle takes {school} and {year}; ListTotal {n}, the number of children in words.
	ListClassesTitle Key = "lists.classes.title"
	ListClassesFile  Key = "lists.classes.file"
	ListCoachesTitle Key = "lists.coaches.title"
	ListCoachesFile  Key = "lists.coaches.file"
	// ListNumbers* are the phone list of the parents; ListNumbersSite takes {site}.
	ListNumbersTitle Key = "lists.numbers.title"
	ListNumbersFile  Key = "lists.numbers.file"
	ListNumbersSite  Key = "lists.numbers.site"
	// ListSearched takes {text}: what somebody typed into the search field of the list.
	ListSearched Key = "lists.searched"
	// ListAsOf takes {date}.
	ListAsOf     Key = "lists.as_of"
	ListColCoach Key = "lists.col.coach"
	// ListPrepared is ListAsOf of a school year in preparation, ListNoClass the heading of its children without a class.
	ListPrepared Key = "lists.prepared"
	ListNoClass  Key = "lists.no_class"
	ListNoLevel  Key = "lists.no_level"
	ListTotal    Key = "lists.total"
	// ListEmergency* are the emergency list to hang up (slice 9B.16): the title takes {date}, ListEmergencySchool {phone}. ListEmergencyNumbers and
	// ListEmergencySentence are the foot until the school writes its own.
	ListEmergencyTitle    Key = "lists.emergency.title"
	ListEmergencyFile     Key = "lists.emergency.file"
	ListEmergencyInfo     Key = "lists.emergency.info"
	ListEmergencyAsk      Key = "lists.emergency.ask"
	ListEmergencyOnly     Key = "lists.emergency.only"
	ListEmergencyNoPhone  Key = "lists.emergency.no_phone"
	ListEmergencySchool   Key = "lists.emergency.school"
	ListEmergencyNumbers  Key = "lists.emergency.numbers"
	ListEmergencySentence Key = "lists.emergency.sentence"
	// NoticeContactRole takes {student} and {role}.
	NoticeTopicContactRole Key = "notice.topic.contact_role"
	NoticeContactRole      Key = "notice.contact_role"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func listCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			ListEmergencyTitle: "Notfallliste vom {date}", ListEmergencyFile: "notfallliste", ListEmergencyInfo: "Wichtige Infos", ListEmergencyAsk: "im Sekretariat nachfragen", ListEmergencyOnly: "nur Kinder mit wichtigen Infos", ListEmergencyNoPhone: "Es ist keine Telefonnummer erfasst.", ListEmergencySchool: "Schule {phone}",
			ListEmergencyNumbers:  "144 Sanität · 117 Polizei · 118 Feuerwehr · 145 Tox Info Suisse",
			ListEmergencySentence: "Vertraulich: nur für das Team. Nicht dort aufhängen, wo Eltern, Kinder oder Besuch sie lesen können.",
			ListCoachesTitle:      "Mein Coach ist:", ListCoachesFile: "mein-coach-ist",
			ListNumbersTitle: "Telefonnummern zum Abmachen", ListNumbersFile: "telefonnummern-zum-abmachen", ListNumbersSite: "Standort {site}",
			ListSearched: "Suche: «{text}»",
			ListAsOf:     "Stand: {date}",
			ListPrepared: "In Vorbereitung, Stand {date}", ListNoClass: "ohne Klasse",
			NoticeTopicContactRole: "Notfallkontakte", NoticeContactRole: "Bei einem Notfallkontakt von {student} steht keine Rolle mehr: Das Sekretariat hat «{role}» entfernt. Bitte wähle eine andere.",
			ListClassesTitle: "{school} – Klassenliste {year}", ListClassesFile: "klassenliste", ListColCoach: "Coach", ListNoLevel: "ohne Stufe", ListTotal: "Total: {n}",
			ListPhonesTitle: "Telefonnummern", ListPhonesFile: "telefonliste",
			ListChildren: "{n} Kinder", ListChildrenOne: "1 Kind", ListSelection: "Auswahl: {n} von {of}", ListAllSites: "Alle Standorte", ListAllLevels: "Alle Stufen",
			ListColRole: "Rolle", ListColName: "Name", ListColPrivate: "Telefon privat", ListColWork: "Telefon Geschäft", ListColMobile: "Natel", ListColEmail: "E-Mail",
			ListNotTo: "Nicht an {name} übergeben", ListHomeOf: "Bei {names}:", ListNoCustody: "ohne Sorgerecht",
			ListOwnChild: "Dein Kind: Hier steht, was du auch als Elternteil siehst.",
		},
		FrCH: {
			ListEmergencyTitle: "Liste d'urgence du {date}", ListEmergencyFile: "liste-urgence", ListEmergencyInfo: "Informations importantes", ListEmergencyAsk: "se renseigner au secrétariat", ListEmergencyOnly: "seulement les enfants avec des informations importantes", ListEmergencyNoPhone: "Aucun numéro de téléphone n'est saisi.", ListEmergencySchool: "École {phone}",
			ListEmergencyNumbers:  "144 Ambulance · 117 Police · 118 Pompiers · 145 Tox Info Suisse",
			ListEmergencySentence: "Confidentiel : réservé à l'équipe. Ne pas afficher là où des parents, des enfants ou des visiteurs peuvent la lire.",
			ListCoachesTitle:      "Mon coach est :", ListCoachesFile: "mon-coach-est",
			ListNumbersTitle: "Numéros pour se donner rendez-vous", ListNumbersFile: "numeros-rendez-vous", ListNumbersSite: "site {site}",
			ListSearched: "Recherche : « {text} »",
			ListAsOf:     "État au {date}",
			ListPrepared: "En préparation, état au {date}", ListNoClass: "sans classe",
			NoticeTopicContactRole: "Contacts d'urgence", NoticeContactRole: "Un contact d'urgence de {student} n'a plus de rôle : le secrétariat a retiré « {role} ». Choisis-en un autre.",
			ListClassesTitle: "{school} – Liste des classes {year}", ListClassesFile: "liste-des-classes", ListColCoach: "Coach", ListNoLevel: "sans niveau", ListTotal: "Total : {n}",
			ListPhonesTitle: "Numéros de téléphone", ListPhonesFile: "liste-telephonique",
			ListChildren: "{n} enfants", ListChildrenOne: "1 enfant", ListSelection: "Sélection : {n} sur {of}", ListAllSites: "Tous les sites", ListAllLevels: "Tous les niveaux",
			ListColRole: "Rôle", ListColName: "Nom", ListColPrivate: "Téléphone privé", ListColWork: "Téléphone prof.", ListColMobile: "Mobile", ListColEmail: "E-mail",
			ListNotTo: "Ne pas remettre à {name}", ListHomeOf: "Chez {names} :", ListNoCustody: "sans autorité parentale",
			ListOwnChild: "Ton enfant : tu vois ici ce que tu vois aussi comme parent.",
		},
		ItCH: {
			ListEmergencyTitle: "Lista di emergenza del {date}", ListEmergencyFile: "lista-emergenza", ListEmergencyInfo: "Informazioni importanti", ListEmergencyAsk: "chiedere in segreteria", ListEmergencyOnly: "solo bambini con informazioni importanti", ListEmergencyNoPhone: "Non è registrato nessun numero di telefono.", ListEmergencySchool: "Scuola {phone}",
			ListEmergencyNumbers:  "144 Ambulanza · 117 Polizia · 118 Pompieri · 145 Tox Info Suisse",
			ListEmergencySentence: "Confidenziale: solo per il team. Non appendere dove genitori, bambini o visitatori possono leggerla.",
			ListCoachesTitle:      "Il mio coach è:", ListCoachesFile: "il-mio-coach-e",
			ListNumbersTitle: "Numeri per mettersi d'accordo", ListNumbersFile: "numeri-per-accordarsi", ListNumbersSite: "sede {site}",
			ListSearched: "Ricerca: «{text}»",
			ListAsOf:     "Stato al {date}",
			ListPrepared: "In preparazione, stato al {date}", ListNoClass: "senza classe",
			NoticeTopicContactRole: "Contatti di emergenza", NoticeContactRole: "Un contatto di emergenza di {student} non ha più un ruolo: la segreteria ha tolto «{role}». Scegline un altro.",
			ListClassesTitle: "{school} – Elenco delle classi {year}", ListClassesFile: "elenco-delle-classi", ListColCoach: "Coach", ListNoLevel: "senza livello", ListTotal: "Totale: {n}",
			ListPhonesTitle: "Numeri di telefono", ListPhonesFile: "elenco-telefonico",
			ListChildren: "{n} bambini", ListChildrenOne: "1 bambino", ListSelection: "Selezione: {n} di {of}", ListAllSites: "Tutte le sedi", ListAllLevels: "Tutti i livelli",
			ListColRole: "Ruolo", ListColName: "Nome", ListColPrivate: "Telefono privato", ListColWork: "Telefono lavoro", ListColMobile: "Cellulare", ListColEmail: "E-mail",
			ListNotTo: "Non consegnare a {name}", ListHomeOf: "Da {names}:", ListNoCustody: "senza autorità parentale",
			ListOwnChild: "Tuo figlio o tua figlia: qui vedi ciò che vedi anche come genitore.",
		},
		En: {
			ListEmergencyTitle: "Emergency list of {date}", ListEmergencyFile: "emergency-list", ListEmergencyInfo: "Important information", ListEmergencyAsk: "ask at the office", ListEmergencyOnly: "only children with important information", ListEmergencyNoPhone: "No phone number is recorded.", ListEmergencySchool: "School {phone}",
			ListEmergencyNumbers:  "144 Ambulance · 117 Police · 118 Fire brigade · 145 Tox Info Suisse",
			ListEmergencySentence: "Confidential: for the team only. Do not hang it where parents, children or visitors can read it.",
			ListCoachesTitle:      "My coach is:", ListCoachesFile: "my-coach-is",
			ListNumbersTitle: "Phone numbers to arrange to meet", ListNumbersFile: "phone-numbers-to-meet", ListNumbersSite: "site {site}",
			ListSearched: "Search: “{text}”",
			ListAsOf:     "As of {date}",
			ListPrepared: "In preparation, as of {date}", ListNoClass: "no class",
			NoticeTopicContactRole: "Emergency contacts", NoticeContactRole: "An emergency contact of {student} has no role any more: the school office removed “{role}”. Please choose another one.",
			ListClassesTitle: "{school} – Class list {year}", ListClassesFile: "class-list", ListColCoach: "Coach", ListNoLevel: "no level", ListTotal: "Total: {n}",
			ListPhonesTitle: "Telephone numbers", ListPhonesFile: "telephone-list",
			ListChildren: "{n} children", ListChildrenOne: "1 child", ListSelection: "Selection: {n} of {of}", ListAllSites: "All sites", ListAllLevels: "All levels",
			ListColRole: "Role", ListColName: "Name", ListColPrivate: "Private phone", ListColWork: "Work phone", ListColMobile: "Mobile", ListColEmail: "Email",
			ListNotTo: "Do not hand over to {name}", ListHomeOf: "With {names}:", ListNoCustody: "without custody",
			ListOwnChild: "Your child: you see here what you also see as a parent.",
		},
	}
}
