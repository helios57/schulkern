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
)

func init() {
	for locale, texts := range listCatalogs {
		for id, text := range texts {
			catalogs[locale][id] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var listCatalogs = map[Locale]map[Key]string{
	DeCH: {
		ListPhonesTitle: "Telefonnummern", ListPhonesFile: "telefonliste",
		ListChildren: "{n} Kinder", ListChildrenOne: "1 Kind", ListSelection: "Auswahl: {n} von {of}", ListAllSites: "Alle Standorte", ListAllLevels: "Alle Stufen",
		ListColRole: "Rolle", ListColName: "Name", ListColPrivate: "Telefon privat", ListColWork: "Telefon Geschäft", ListColMobile: "Natel", ListColEmail: "E-Mail",
		ListNotTo: "Nicht an {name} übergeben", ListHomeOf: "Bei {names}:", ListNoCustody: "ohne Sorgerecht",
		ListOwnChild: "Dein Kind: Hier steht, was du auch als Elternteil siehst.",
	},
	FrCH: {
		ListPhonesTitle: "Numéros de téléphone", ListPhonesFile: "liste-telephonique",
		ListChildren: "{n} enfants", ListChildrenOne: "1 enfant", ListSelection: "Sélection : {n} sur {of}", ListAllSites: "Tous les sites", ListAllLevels: "Tous les niveaux",
		ListColRole: "Rôle", ListColName: "Nom", ListColPrivate: "Téléphone privé", ListColWork: "Téléphone prof.", ListColMobile: "Mobile", ListColEmail: "E-mail",
		ListNotTo: "Ne pas remettre à {name}", ListHomeOf: "Chez {names} :", ListNoCustody: "sans autorité parentale",
		ListOwnChild: "Ton enfant : tu vois ici ce que tu vois aussi comme parent.",
	},
	ItCH: {
		ListPhonesTitle: "Numeri di telefono", ListPhonesFile: "elenco-telefonico",
		ListChildren: "{n} bambini", ListChildrenOne: "1 bambino", ListSelection: "Selezione: {n} di {of}", ListAllSites: "Tutte le sedi", ListAllLevels: "Tutti i livelli",
		ListColRole: "Ruolo", ListColName: "Nome", ListColPrivate: "Telefono privato", ListColWork: "Telefono lavoro", ListColMobile: "Cellulare", ListColEmail: "E-mail",
		ListNotTo: "Non consegnare a {name}", ListHomeOf: "Da {names}:", ListNoCustody: "senza autorità parentale",
		ListOwnChild: "Tuo figlio o tua figlia: qui vedi ciò che vedi anche come genitore.",
	},
	En: {
		ListPhonesTitle: "Telephone numbers", ListPhonesFile: "telephone-list",
		ListChildren: "{n} children", ListChildrenOne: "1 child", ListSelection: "Selection: {n} of {of}", ListAllSites: "All sites", ListAllLevels: "All levels",
		ListColRole: "Role", ListColName: "Name", ListColPrivate: "Private phone", ListColWork: "Work phone", ListColMobile: "Mobile", ListColEmail: "Email",
		ListNotTo: "Do not hand over to {name}", ListHomeOf: "With {names}:", ListNoCustody: "without custody",
		ListOwnChild: "Your child: you see here what you also see as a parent.",
	},
}
