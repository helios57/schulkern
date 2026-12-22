package i18n

// The texts of the epoch printouts as A4 PDF (slice 2E.5; REQ-CUST-ACAD-023; UJ-16.S26, S29, UJ-15.S34, E23): the control
// sheet, the week plan, the week overview and the catalogue.
const (
	// PrintControlTitle takes {title}: the offering.
	PrintControlTitle Key = "print.control.title"
	PrintFactOffering Key = "print.fact.offering"
	PrintFactGroup    Key = "print.fact.group"
	// The four boxes of a week of the control sheet.
	PrintBoxPresent Key = "print.box.present"
	PrintBoxOnTime  Key = "print.box.on_time"
	PrintBoxTasks   Key = "print.box.tasks"
	PrintBoxEffort  Key = "print.box.effort"
	// PrintWeekPlanTitle takes {name}: the student.
	PrintWeekPlanTitle Key = "print.weekplan.title"
	PrintFactStudent   Key = "print.fact.student"
	// PrintTotal takes {n} (the modules), {ws} and {target}.
	PrintTotal Key = "print.total"
	// PrintOutside heads the modules without a fixed time.
	PrintOutside   Key = "print.outside"
	PrintPending   Key = "print.pending"
	PrintRequested Key = "print.requested"
	PrintWaitlist  Key = "print.waitlist"
	PrintTrial     Key = "print.trial"
	// PrintWS takes {n}.
	PrintWS Key = "print.ws"
	// The names of the module kinds.
	PrintKindGuided      Key = "print.kind.guided"
	PrintKindGuidedTasks Key = "print.kind.guided_tasks"
	PrintKindTasks       Key = "print.kind.tasks"
	PrintKindSelf        Key = "print.kind.self"
	PrintKindStudy       Key = "print.kind.study"
	PrintKindOffer       Key = "print.kind.offer"
	// PrintOverviewTitle takes {name}: the coach.
	PrintOverviewTitle Key = "print.overview.title"
	PrintFactCoachees  Key = "print.fact.coachees"
	PrintColStanding   Key = "print.col.standing"
	PrintNoPlan        Key = "print.no_plan"
	PrintStateDraft    Key = "print.state.draft"
	PrintStateSent     Key = "print.state.submitted"
	PrintStateDone     Key = "print.state.confirmed"
	// PrintStanding takes {state}, {ws} and {target}; PrintOpen {n}.
	PrintStanding Key = "print.standing"
	PrintOpen     Key = "print.open"
	// The catalogue: PrintCatalogueEpoch takes {n}, {first} and {last}; PrintFree {title}, {free} and {max}.
	PrintCatalogueTitle Key = "print.catalogue.title"
	// The timetable of all offerings of an epoch and the fact that names its time grid.
	PrintTimetableTitle Key = "print.timetable.title"
	PrintFactGrid       Key = "print.fact.grid"
	PrintFactWeek       Key = "print.fact.week"
	// PrintUnplaced heads the offerings that stand in no window of the timetable.
	PrintUnplaced Key = "print.unplaced"
	// PrintMarkIn, PrintMarkWaits and PrintMarkTrial mark the student's own enrolments in the timetable of all offerings.
	PrintMarkIn         Key = "print.mark.in"
	PrintMarkWaits      Key = "print.mark.waits"
	PrintMarkTrial      Key = "print.mark.trial"
	PrintCatalogueEpoch Key = "print.catalogue.epoch"
	PrintFree           Key = "print.free"
	PrintNoSubject      Key = "print.no_subject"
	PrintOwnTime        Key = "print.own_time"
	PrintGoals          Key = "print.goals"
)

func init() {
	for locale, texts := range printCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var printCatalogs = map[Locale]map[Key]string{
	DeCH: {
		PrintControlTitle: "Kontrollblatt {title}", PrintFactOffering: "Angebot", PrintFactGroup: "Gruppe",
		PrintBoxPresent: "Anwesend", PrintBoxOnTime: "Rechtzeitig", PrintBoxTasks: "Aufträge erledigt", PrintBoxEffort: "Einsatz",
		PrintWeekPlanTitle: "Wochenplan {name}", PrintFactStudent: "Schüler/in",
		PrintTotal: "{n} Module · {ws} WS · Ziel {target}", PrintOutside: "Ohne feste Zeit",
		PrintPending: "wartet auf Entscheid", PrintRequested: "Platz angefragt", PrintWaitlist: "Warteliste", PrintTrial: "Schnuppern",
		PrintWS:         "{n} WS",
		PrintKindGuided: "Treffpunkt", PrintKindGuidedTasks: "Treffpunkt mit Aufträgen", PrintKindTasks: "Selbstauftrag",
		PrintKindSelf: "Selbstmodul", PrintKindStudy: "Lernzeit/Blockzeit", PrintKindOffer: "Angebot",
		PrintOverviewTitle: "Wochenübersicht {name}", PrintFactCoachees: "Coachees", PrintColStanding: "Stand", PrintNoPlan: "Kein Plan",
		PrintStateDraft: "Entwurf", PrintStateSent: "Eingereicht", PrintStateDone: "Bestätigt",
		PrintStanding: "{state} · {ws} WS · Ziel {target}", PrintOpen: "{n} offen",
		PrintTimetableTitle: "Stundenplan aller Angebote", PrintFactGrid: "Zeitraster", PrintFactWeek: "Woche", PrintUnplaced: "Ohne Zeitfenster",
		PrintMarkIn: "eingeschrieben", PrintMarkWaits: "wartet", PrintMarkTrial: "Schnuppern",
		PrintCatalogueTitle: "Modulkatalog", PrintCatalogueEpoch: "Epoche {n} · {first}–{last}", PrintFree: "{title}: {free} von {max} frei",
		PrintNoSubject: "Ohne Fach", PrintOwnTime: "eigene Zeit", PrintGoals: "Lernziele",
	},
	FrCH: {
		PrintControlTitle: "Feuille de contrôle {title}", PrintFactOffering: "Offre", PrintFactGroup: "Groupe",
		PrintBoxPresent: "Présent", PrintBoxOnTime: "À l’heure", PrintBoxTasks: "Tâches faites", PrintBoxEffort: "Engagement",
		PrintWeekPlanTitle: "Plan de la semaine {name}", PrintFactStudent: "Élève",
		PrintTotal: "{n} modules · {ws} HS · objectif {target}", PrintOutside: "Sans horaire fixe",
		PrintPending: "en attente de décision", PrintRequested: "place demandée", PrintWaitlist: "liste d’attente", PrintTrial: "Essai",
		PrintWS:         "{n} HS",
		PrintKindGuided: "Rencontre", PrintKindGuidedTasks: "Rencontre avec tâches", PrintKindTasks: "Tâches autonomes",
		PrintKindSelf: "Module personnel", PrintKindStudy: "Temps d’étude/de bloc", PrintKindOffer: "Activité",
		PrintOverviewTitle: "Aperçu des semaines {name}", PrintFactCoachees: "Coachés", PrintColStanding: "Situation", PrintNoPlan: "Pas de plan",
		PrintStateDraft: "Brouillon", PrintStateSent: "Soumis", PrintStateDone: "Confirmé",
		PrintStanding: "{state} · {ws} HS · objectif {target}", PrintOpen: "{n} en suspens",
		PrintTimetableTitle: "Horaire de toutes les offres", PrintFactGrid: "Grille horaire", PrintFactWeek: "Semaine", PrintUnplaced: "Sans plage horaire",
		PrintMarkIn: "inscription faite", PrintMarkWaits: "en attente", PrintMarkTrial: "essai",
		PrintCatalogueTitle: "Catalogue des modules", PrintCatalogueEpoch: "Époque {n} · {first}–{last}", PrintFree: "{title} : {free} sur {max} libres",
		PrintNoSubject: "Sans branche", PrintOwnTime: "horaire propre", PrintGoals: "Objectifs d’apprentissage",
	},
	ItCH: {
		PrintControlTitle: "Foglio di controllo {title}", PrintFactOffering: "Offerta", PrintFactGroup: "Gruppo",
		PrintBoxPresent: "Presente", PrintBoxOnTime: "Puntuale", PrintBoxTasks: "Compiti svolti", PrintBoxEffort: "Impegno",
		PrintWeekPlanTitle: "Piano settimanale {name}", PrintFactStudent: "Allievo/a",
		PrintTotal: "{n} moduli · {ws} OS · obiettivo {target}", PrintOutside: "Senza orario fisso",
		PrintPending: "in attesa di decisione", PrintRequested: "posto richiesto", PrintWaitlist: "lista d’attesa", PrintTrial: "Prova",
		PrintWS:         "{n} OS",
		PrintKindGuided: "Incontro", PrintKindGuidedTasks: "Incontro con compiti", PrintKindTasks: "Compiti autonomi",
		PrintKindSelf: "Modulo personale", PrintKindStudy: "Tempo di studio/blocco", PrintKindOffer: "Attività",
		PrintOverviewTitle: "Panoramica settimanale {name}", PrintFactCoachees: "Coachee", PrintColStanding: "Stato", PrintNoPlan: "Nessun piano",
		PrintStateDraft: "Bozza", PrintStateSent: "Inviato", PrintStateDone: "Confermato",
		PrintStanding: "{state} · {ws} OS · obiettivo {target}", PrintOpen: "{n} in sospeso",
		PrintTimetableTitle: "Orario di tutte le offerte", PrintFactGrid: "Griglia oraria", PrintFactWeek: "Settimana", PrintUnplaced: "Senza fascia oraria",
		PrintMarkIn: "iscrizione fatta", PrintMarkWaits: "in attesa", PrintMarkTrial: "prova",
		PrintCatalogueTitle: "Catalogo dei moduli", PrintCatalogueEpoch: "Epoca {n} · {first}–{last}", PrintFree: "{title}: {free} su {max} liberi",
		PrintNoSubject: "Senza materia", PrintOwnTime: "orario proprio", PrintGoals: "Obiettivi di apprendimento",
	},
	En: {
		PrintControlTitle: "Control sheet {title}", PrintFactOffering: "Offering", PrintFactGroup: "Group",
		PrintBoxPresent: "Present", PrintBoxOnTime: "On time", PrintBoxTasks: "Tasks done", PrintBoxEffort: "Effort",
		PrintWeekPlanTitle: "Week plan {name}", PrintFactStudent: "Student",
		PrintTotal: "{n} modules · {ws} WS · target {target}", PrintOutside: "No fixed time",
		PrintPending: "waiting for a decision", PrintRequested: "place requested", PrintWaitlist: "waitlist", PrintTrial: "Trial",
		PrintWS:         "{n} WS",
		PrintKindGuided: "Meeting", PrintKindGuidedTasks: "Meeting with assignments", PrintKindTasks: "Self-paced assignments",
		PrintKindSelf: "Self module", PrintKindStudy: "Study time/block time", PrintKindOffer: "Activity",
		PrintOverviewTitle: "Week overview {name}", PrintFactCoachees: "Coachees", PrintColStanding: "Standing", PrintNoPlan: "No plan",
		PrintStateDraft: "Draft", PrintStateSent: "Submitted", PrintStateDone: "Confirmed",
		PrintStanding: "{state} · {ws} WS · target {target}", PrintOpen: "{n} open",
		PrintTimetableTitle: "Timetable of all offerings", PrintFactGrid: "Time grid", PrintFactWeek: "Week", PrintUnplaced: "Without a time window",
		PrintMarkIn: "enrolled", PrintMarkWaits: "waiting", PrintMarkTrial: "trial",
		PrintCatalogueTitle: "Module catalogue", PrintCatalogueEpoch: "Epoch {n} · {first}–{last}", PrintFree: "{title}: {free} of {max} free",
		PrintNoSubject: "No subject", PrintOwnTime: "own time", PrintGoals: "Learning goals",
	},
}
