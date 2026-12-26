package i18n

// The printed week plans of the children (REQ-CUST-ACAD-099): WeekPlanTitle takes {name}, WeekPlanDays {first} and {last}, WeekPlanWho {class} and {coach}; the
// three files are names without the date.
const (
	WeekPlanTitle      Key = "weekplans.title"
	WeekPlanDays       Key = "weekplans.days"
	WeekPlanDaysEmpty  Key = "weekplans.daysempty"
	WeekPlanWho        Key = "weekplans.who"
	WeekPlanDraft      Key = "weekplans.draft"
	WeekPlanImportant  Key = "weekplans.important"
	WeekPlanOwn        Key = "weekplans.own"
	WeekPlanLoose      Key = "weekplans.loose"
	WeekPlanGoal       Key = "weekplans.goal"
	WeekPlanMaterial   Key = "weekplans.material"
	WeekPlanLink       Key = "weekplans.link"
	WeekPlanLookBack   Key = "weekplans.lookback"
	WeekPlanInsights   Key = "weekplans.insights"
	WeekPlanProgress   Key = "weekplans.progress"
	WeekPlanChallenges Key = "weekplans.challenges"
	WeekPlanUnreadable Key = "weekplans.unreadable"
	WeekPlanFile       Key = "weekplans.file"
	WeekPlanFileEmpty  Key = "weekplans.fileempty"
	WeekPlanFileAll    Key = "weekplans.fileall"
)

func init() {
	for locale, texts := range weekPlanCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var weekPlanCatalogs = map[Locale]map[Key]string{
	DeCH: {
		WeekPlanTitle:      "Wochenplan von {name}",
		WeekPlanDays:       "{first} bis {last}",
		WeekPlanDaysEmpty:  "vom ______________ bis ______________",
		WeekPlanWho:        "Klasse: {class} · Coach: {coach}",
		WeekPlanDraft:      "Entwurf",
		WeekPlanImportant:  "Wichtig",
		WeekPlanOwn:        "vom Kind",
		WeekPlanLoose:      "Weitere eigene Aufgaben",
		WeekPlanGoal:       "Lernziel",
		WeekPlanMaterial:   "Material",
		WeekPlanLink:       "Link",
		WeekPlanLookBack:   "Rückblick",
		WeekPlanInsights:   "Erkenntnisse",
		WeekPlanProgress:   "Fortschritte",
		WeekPlanChallenges: "Herausforderungen",
		WeekPlanUnreadable: "Der Rückblick lässt sich im Moment nicht öffnen.",
		WeekPlanFile:       "wochenplan",
		WeekPlanFileEmpty:  "wochenplan-leer",
		WeekPlanFileAll:    "wochenplaene",
	},
	FrCH: {
		WeekPlanTitle:      "Plan de la semaine de {name}",
		WeekPlanDays:       "Du {first} au {last}",
		WeekPlanDaysEmpty:  "du ______________ au ______________",
		WeekPlanWho:        "Classe: {class} · Coach: {coach}",
		WeekPlanDraft:      "Brouillon",
		WeekPlanImportant:  "Important",
		WeekPlanOwn:        "de l'enfant",
		WeekPlanLoose:      "Autres tâches personnelles",
		WeekPlanGoal:       "Objectif",
		WeekPlanMaterial:   "Matériel",
		WeekPlanLink:       "Lien",
		WeekPlanLookBack:   "Rétrospective",
		WeekPlanInsights:   "Découvertes",
		WeekPlanProgress:   "Progrès",
		WeekPlanChallenges: "Défis",
		WeekPlanUnreadable: "La rétrospective ne peut pas être ouverte pour le moment.",
		WeekPlanFile:       "plan-semaine",
		WeekPlanFileEmpty:  "plan-semaine-vide",
		WeekPlanFileAll:    "plans-semaine",
	},
	ItCH: {
		WeekPlanTitle:      "Piano della settimana di {name}",
		WeekPlanDays:       "Dal {first} al {last}",
		WeekPlanDaysEmpty:  "dal ______________ al ______________",
		WeekPlanWho:        "Classe: {class} · Coach: {coach}",
		WeekPlanDraft:      "Bozza",
		WeekPlanImportant:  "Importante",
		WeekPlanOwn:        "del bambino",
		WeekPlanLoose:      "Altri compiti propri",
		WeekPlanGoal:       "Obiettivo",
		WeekPlanMaterial:   "Materiale",
		WeekPlanLink:       "Link",
		WeekPlanLookBack:   "Sguardo indietro",
		WeekPlanInsights:   "Scoperte",
		WeekPlanProgress:   "Progressi",
		WeekPlanChallenges: "Difficoltà",
		WeekPlanUnreadable: "Al momento lo sguardo indietro non si può aprire.",
		WeekPlanFile:       "piano-della-settimana",
		WeekPlanFileEmpty:  "piano-della-settimana-vuoto",
		WeekPlanFileAll:    "piani-della-settimana",
	},
	En: {
		WeekPlanTitle:      "Weekly plan of {name}",
		WeekPlanDays:       "{first} to {last}",
		WeekPlanDaysEmpty:  "from ______________ to ______________",
		WeekPlanWho:        "Class: {class} · Coach: {coach}",
		WeekPlanDraft:      "Draft",
		WeekPlanImportant:  "Important",
		WeekPlanOwn:        "by the child",
		WeekPlanLoose:      "More tasks of her own",
		WeekPlanGoal:       "Learning goal",
		WeekPlanMaterial:   "Material",
		WeekPlanLink:       "Link",
		WeekPlanLookBack:   "Look back",
		WeekPlanInsights:   "Insights",
		WeekPlanProgress:   "Progress",
		WeekPlanChallenges: "Challenges",
		WeekPlanUnreadable: "The look back cannot be opened at the moment.",
		WeekPlanFile:       "weekly-plan",
		WeekPlanFileEmpty:  "weekly-plan-empty",
		WeekPlanFileAll:    "weekly-plans",
	},
}
