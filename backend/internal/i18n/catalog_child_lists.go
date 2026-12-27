package i18n

// The lists of children that the team puts together (REQ-CUST-GOV-090 to -094). ChildListFilter and ChildListLeftOut take {what}.
const (
	ChildListOpen       Key = "childlists.open"
	ChildListEmpty      Key = "childlists.empty"
	ChildListUnreadable Key = "childlists.unreadable"
	ChildListNoRight    Key = "childlists.no_right"
	ChildListFilled     Key = "childlists.filled"
	ChildListNever      Key = "childlists.never"
	ChildListFile       Key = "childlists.file"
	ChildListTitle      Key = "childlists.title"
	ChildListName       Key = "childlists.name"
	ChildListClass      Key = "childlists.class"
	ChildListFilter     Key = "childlists.filter"
	ChildListTotal      Key = "childlists.total"
	ChildListSum        Key = "childlists.sum"
	ChildListLeftOut    Key = "childlists.left_out"
	ChildListOverlap    Key = "childlists.overlap"
	ChildListSensitive  Key = "childlists.sensitive"
	ChildListNumbers    Key = "childlists.numbers"
	// ChildListFamilies takes {n}, how many; ChildListFamily which one of a child.
	ChildListFamilies        Key = "childlists.families"
	ChildListFamily          Key = "childlists.family"
	ChildListFamiliesOverlap Key = "childlists.families_overlap"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func childListCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			ChildListOpen:            "noch nicht beantwortet",
			ChildListEmpty:           "ohne Angabe",
			ChildListUnreadable:      "lässt sich nicht öffnen",
			ChildListNoRight:         "keine Berechtigung",
			ChildListFilled:          "vorhanden",
			ChildListNever:           "nie da",
			ChildListFile:            "liste",
			ChildListTitle:           "Liste",
			ChildListName:            "Name",
			ChildListClass:           "Klasse",
			ChildListFilter:          "Nur: {what}",
			ChildListTotal:           "Gesamttotal",
			ChildListSum:             "Summe",
			ChildListLeftOut:         "Für diese Angabe fehlt dir die Berechtigung: {what}",
			ChildListOverlap:         "Ein Kind kann in mehreren Gruppen vorkommen. Im Gesamttotal zählt es nur einmal.",
			ChildListSensitive:       "Vertraulich: Diese Liste enthält heikle Angaben.",
			ChildListNumbers:         "Auswertung",
			ChildListFamilies:        "{n} Familien",
			ChildListFamily:          "Familie {n}",
			ChildListFamiliesOverlap: "Familien mit mehreren Kindern können in mehreren Gruppen vorkommen. Im Gesamttotal zählen sie nur einmal.",
		},
		FrCH: {
			ChildListOpen:            "pas encore répondu",
			ChildListEmpty:           "sans indication",
			ChildListUnreadable:      "ne peut pas être ouvert",
			ChildListNoRight:         "pas d'autorisation",
			ChildListFilled:          "présent",
			ChildListNever:           "jamais là",
			ChildListFile:            "liste",
			ChildListTitle:           "Liste",
			ChildListName:            "Nom",
			ChildListClass:           "Classe",
			ChildListFilter:          "Seulement: {what}",
			ChildListTotal:           "Total général",
			ChildListSum:             "Somme",
			ChildListLeftOut:         "Tu n'as pas l'autorisation pour cette donnée: {what}",
			ChildListOverlap:         "Un enfant peut figurer dans plusieurs groupes. Dans le total général, il ne compte qu'une fois.",
			ChildListSensitive:       "Confidentiel: cette liste contient des données sensibles.",
			ChildListNumbers:         "Évaluation",
			ChildListFamilies:        "{n} familles",
			ChildListFamily:          "Famille {n}",
			ChildListFamiliesOverlap: "Les familles avec plusieurs enfants peuvent figurer dans plusieurs groupes. Dans le total général, elles ne comptent qu'une fois.",
		},
		ItCH: {
			ChildListOpen:            "non ancora risposto",
			ChildListEmpty:           "senza indicazione",
			ChildListUnreadable:      "non si può aprire",
			ChildListNoRight:         "nessuna autorizzazione",
			ChildListFilled:          "presente",
			ChildListNever:           "mai presente",
			ChildListFile:            "elenco",
			ChildListTitle:           "Elenco",
			ChildListName:            "Nome",
			ChildListClass:           "Classe",
			ChildListFilter:          "Solo: {what}",
			ChildListTotal:           "Totale generale",
			ChildListSum:             "Somma",
			ChildListLeftOut:         "Non hai l'autorizzazione per questo dato: {what}",
			ChildListOverlap:         "Un bambino può comparire in più gruppi. Nel totale generale conta una sola volta.",
			ChildListSensitive:       "Confidenziale: questo elenco contiene dati sensibili.",
			ChildListNumbers:         "Valutazione",
			ChildListFamilies:        "{n} famiglie",
			ChildListFamily:          "Famiglia {n}",
			ChildListFamiliesOverlap: "Le famiglie con più figli possono comparire in più gruppi. Nel totale generale contano una sola volta.",
		},
		En: {
			ChildListOpen:            "not answered yet",
			ChildListEmpty:           "not given",
			ChildListUnreadable:      "cannot be opened",
			ChildListNoRight:         "no permission",
			ChildListFilled:          "given",
			ChildListNever:           "never there",
			ChildListFile:            "list",
			ChildListTitle:           "List",
			ChildListName:            "Name",
			ChildListClass:           "Class",
			ChildListFilter:          "Only: {what}",
			ChildListTotal:           "Grand total",
			ChildListSum:             "Sum",
			ChildListLeftOut:         "You do not have permission for this information: {what}",
			ChildListOverlap:         "A child can stand in several groups. The grand total counts it once.",
			ChildListSensitive:       "Confidential: this list contains sensitive information.",
			ChildListNumbers:         "Evaluation",
			ChildListFamilies:        "{n} families",
			ChildListFamily:          "Family {n}",
			ChildListFamiliesOverlap: "Families with several children can stand in several groups. In the grand total they count only once.",
		},
	}
}
