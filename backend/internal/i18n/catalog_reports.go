package i18n

// The texts of the reports as A4 PDFs (slice 2G.2; REQ-CUST-ACAD-019; UJ-02.S11, S12, E12, E13; boards ReportPdf and ReportYearPdf). They say
// the same words as the screen (frontend dictionary reports).
const (
	// ReportEpochTitle takes {n}.
	ReportEpochTitle Key = "report.epoch_title"
	// ReportYearTitle takes {year}.
	ReportYearTitle Key = "report.year_title"
	// ReportSchoolYear takes {year}.
	ReportSchoolYear Key = "report.school_year"
	ReportIndividual Key = "report.individual"
	// ReportPreliminary takes {date}.
	ReportPreliminary Key = "report.preliminary"
	ReportEnrolled    Key = "report.enrolled"
	ReportCompleted   Key = "report.completed"
	ReportModules     Key = "report.modules"
	ReportShare       Key = "report.share"
	ReportTarget      Key = "report.target"
	ReportAverage     Key = "report.average"
	// ReportModuleOne and ReportModuleMany take {n}.
	ReportModuleOne  Key = "report.module_one"
	ReportModuleMany Key = "report.module_many"
	// ReportOf takes {n} and {m}.
	ReportOf Key = "report.of"
	// ReportOfModules takes {n} and {m}.
	ReportOfModules Key = "report.of_modules"
	// ReportRestOpen takes {n}.
	ReportRestOpen Key = "report.rest_open"
	// ReportRestNot takes {n}.
	ReportRestNot  Key = "report.rest_not"
	ReportRestNone Key = "report.rest_none"
	ReportReached  Key = "report.reached"
	// ReportUnder takes {n}.
	ReportUnder   Key = "report.under"
	ReportLater   Key = "report.later"
	ReportNoHours Key = "report.no_hours"
	// ReportNoModules: somebody, or a group, holds no module.
	ReportNoModules Key = "report.no_modules"
	ReportNoWS      Key = "report.nows"
	// ReportWS takes {n}.
	ReportWS         Key = "report.ws"
	ReportColModule  Key = "report.col_module"
	ReportColSubject Key = "report.col_subject"
	ReportColKind    Key = "report.col_kind"
	ReportColWS      Key = "report.colws"
	ReportColStatus  Key = "report.col_status"
	ReportColTests   Key = "report.col_tests"
	ReportColTasks   Key = "report.col_tasks"
	ReportOpenState  Key = "report.open_state"
	ReportUncounted  Key = "report.uncounted"
	// ReportWithdrawn takes {date}.
	ReportWithdrawn       Key = "report.withdrawn"
	ReportTrial           Key = "report.trial"
	ReportOpenHead        Key = "report.open_head"
	ReportOpenText        Key = "report.open_text"
	ReportComments        Key = "report.comments"
	ReportSubjectsWS      Key = "report.subjectsws"
	ReportSubjectsModules Key = "report.subjects_modules"
	ReportSelf            Key = "report.self"
	// ReportSelfTitle takes {title}.
	ReportSelfTitle Key = "report.self_title"
	ReportNoSubject Key = "report.no_subject"
	ReportEpochs    Key = "report.epochs"
	// ReportEpoch takes {n}.
	ReportEpoch            Key = "report.epoch"
	ReportColPeriod        Key = "report.col_period"
	ReportColDone          Key = "report.col_done"
	ReportColEnrolled      Key = "report.col_enrolled"
	ReportRunning          Key = "report.running"
	ReportPlanned          Key = "report.planned"
	ReportNoReport         Key = "report.no_report"
	ReportAllModules       Key = "report.all_modules"
	ReportShortDone        Key = "report.short_done"
	ReportShortUpgrade     Key = "report.short_upgrade"
	ReportShortAttended    Key = "report.short_attended"
	ReportShortNot         Key = "report.short_not"
	ReportNotCompletedHint Key = "report.not_completed_hint"
	ReportNotCompleted     Key = "report.not_completed"
	ReportSum              Key = "report.sum"
	// ReportShareWS takes {p}, {n} and {m}.
	ReportShareWS Key = "report.sharews"
	// ReportShareModules takes {p}, {n} and {m}.
	ReportShareModules Key = "report.share_modules"
	ReportWholeYear    Key = "report.whole_year"
	ReportYearSoFar    Key = "report.year_so_far"
	// ReportExcluded marks a module that does not count (slice 2G.6).
	ReportExcluded Key = "report.excluded"
	// ReportRemark is the heading of the coach's remark (slice 2G.3).
	ReportRemark Key = "report.remark"
	// ReportExplanationTitle and ReportExplanationBody are the explanation of the module overview while the school wrote none (REQ-CUST-ACAD-102). Their
	// braces are placeholders of the school's own text, the same words in every language, and stay as they are here.
	ReportExplanationTitle Key = "report.explanation_title"
	ReportExplanationBody  Key = "report.explanation_body"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func reportCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			ReportEpochTitle:       "Epochenauswertung Epoche {n}",
			ReportYearTitle:        "Jahresauswertung {year}",
			ReportSchoolYear:       "Schuljahr {year}",
			ReportIndividual:       "Eigene Vorgabe",
			ReportPreliminary:      "Vorläufig · Stand {date}",
			ReportEnrolled:         "Eingeschrieben",
			ReportCompleted:        "Abgeschlossen",
			ReportModules:          "Module",
			ReportShare:            "Anteil",
			ReportTarget:           "Ziel",
			ReportAverage:          "Ø pro Epoche",
			ReportModuleOne:        "{n} Modul",
			ReportModuleMany:       "{n} Module",
			ReportOf:               "{n} von {m}",
			ReportOfModules:        "{n} von {m} Modulen",
			ReportRestOpen:         "{n} offen",
			ReportRestNot:          "{n} nicht abgeschlossen",
			ReportRestNone:         "alles abgeschlossen",
			ReportReached:          "im Ziel",
			ReportUnder:            "{n} unter dem Ziel",
			ReportLater:            "nach dem Ende der Epoche",
			ReportNoHours:          "ohne Wochenstunden",
			ReportNoModules:        "keine Module",
			ReportNoWS:             "ohne WS",
			ReportWS:               "{n} WS",
			ReportColModule:        "Modul",
			ReportColSubject:       "Fach",
			ReportColKind:          "Modulform",
			ReportColWS:            "WS",
			ReportColStatus:        "Status",
			ReportColTests:         "Lernkontrollen",
			ReportColTasks:         "Aufträge",
			ReportOpenState:        "Offen",
			ReportUncounted:        "Nicht gezählt",
			ReportWithdrawn:        "abgebrochen am {date}",
			ReportTrial:            "Schnuppern",
			ReportOpenHead:         "Offene Abschlüsse",
			ReportOpenText:         "Die Zahlen können sich noch ändern.",
			ReportComments:         "Rückmeldungen der Lehrpersonen",
			ReportSubjectsWS:       "Wochenstunden nach Fach (abgeschlossen von eingeschrieben)",
			ReportSubjectsModules:  "Module nach Fach (abgeschlossen von eingeschrieben)",
			ReportSelf:             "Selbstmodule",
			ReportSelfTitle:        "Selbstmodul «{title}»",
			ReportNoSubject:        "ohne Fach",
			ReportEpochs:           "Epochen",
			ReportEpoch:            "Epoche {n}",
			ReportColPeriod:        "Zeitraum",
			ReportColDone:          "WS abgeschlossen",
			ReportColEnrolled:      "WS eingeschrieben",
			ReportRunning:          "läuft",
			ReportPlanned:          "geplant",
			ReportNoReport:         "keine Auswertung",
			ReportAllModules:       "Alle Module im Schuljahr",
			ReportShortDone:        "abgeschl.",
			ReportShortUpgrade:     "Upgrade",
			ReportShortAttended:    "besucht",
			ReportShortNot:         "nicht abgeschl.",
			ReportNotCompletedHint: "In der Spalte des Status stehen die WS des Moduls; unter «nicht abgeschl.» stehen die nicht abgeschlossenen und die offenen Module.",
			ReportNotCompleted:     "Nicht abgeschlossene Module",
			ReportSum:              "Summe",
			ReportShareWS:          "{p} % der WS abgeschlossen ({n} von {m} WS)",
			ReportShareModules:     "{p} % der Module abgeschlossen ({n} von {m})",
			ReportWholeYear:        "Ganzes Schuljahr",
			ReportRemark:           "Bemerkung des Coachs",
			ReportExplanationTitle: "Erklärungen zur Modulabschluss-Übersicht",
			ReportExplanationBody:  "Das Schuljahr an der {Schule} wird in Einheiten von jeweils sieben bis acht Wochen unterteilt. Diese Einheit heisst Epoche. Jede Epoche wird den Schülern in allen Fächern eine neue Auswahl an Unterrichtsthemen angeboten. Ein angebotenes Unterrichtsthema heisst Modul. Der Schüler kann beliebig viele Module in beliebigen Fächern auswählen und so individuell seinen Epochenplan zusammenstellen.\n\nJedes Modul wird entweder mit einer Lernzielkontrolle, einer selbständigen Vertiefungsarbeit oder einem Produkt abgeschlossen. Jedes Modul muss mit mindestens {Mindestprozent} % abgeschlossen oder das Produkt als genügend befunden werden. Werden diese Kriterien nicht erreicht, so gilt das Modul als nicht abgeschlossen. Die Schüler haben jederzeit die Möglichkeit, ein Upgrade, das heisst eine Nachholprüfung oder Verbesserung ihrer selbständigen Arbeit/ihres Produktes, zu machen. Module können als besucht abgeschlossen werden, wenn besondere Gründe vorliegen, die ein reguläres Abschliessen verhindern.\n\nAm Ende der Übersicht wird in Prozenten dargestellt, wie viele der Module erfolgreich abgeschlossen wurden.",
			ReportExcluded:         "zählt nicht",
			ReportYearSoFar:        "Schuljahr bisher",
		},
		FrCH: {
			ReportEpochTitle:       "Bilan de l’époque {n}",
			ReportYearTitle:        "Bilan de l’année {year}",
			ReportSchoolYear:       "Année scolaire {year}",
			ReportIndividual:       "Objectif individuel",
			ReportPreliminary:      "Provisoire · état au {date}",
			ReportEnrolled:         "Inscrit",
			ReportCompleted:        "Terminé",
			ReportModules:          "Modules",
			ReportShare:            "Part",
			ReportTarget:           "Objectif",
			ReportAverage:          "Ø par époque",
			ReportModuleOne:        "{n} module",
			ReportModuleMany:       "{n} modules",
			ReportOf:               "{n} sur {m}",
			ReportOfModules:        "{n} sur {m} modules",
			ReportRestOpen:         "{n} en attente",
			ReportRestNot:          "{n} non terminés",
			ReportRestNone:         "tout est terminé",
			ReportReached:          "objectif atteint",
			ReportUnder:            "{n} sous l’objectif",
			ReportLater:            "après la fin de l’époque",
			ReportNoHours:          "sans heures hebdomadaires",
			ReportNoModules:        "pas de modules",
			ReportNoWS:             "sans HS",
			ReportWS:               "{n} HS",
			ReportColModule:        "Module",
			ReportColSubject:       "Branche",
			ReportColKind:          "Forme",
			ReportColWS:            "HS",
			ReportColStatus:        "Statut",
			ReportColTests:         "Tests",
			ReportColTasks:         "Travaux",
			ReportOpenState:        "En attente",
			ReportUncounted:        "Non comptés",
			ReportWithdrawn:        "interrompu le {date}",
			ReportTrial:            "essai",
			ReportOpenHead:         "Résultats en attente",
			ReportOpenText:         "Les chiffres peuvent encore changer.",
			ReportComments:         "Retours des enseignants",
			ReportSubjectsWS:       "Heures hebdomadaires par branche (terminées sur inscrites)",
			ReportSubjectsModules:  "Modules par branche (terminés sur inscrits)",
			ReportSelf:             "Modules personnels",
			ReportSelfTitle:        "Module personnel « {title} »",
			ReportNoSubject:        "sans branche",
			ReportEpochs:           "Époques",
			ReportEpoch:            "Époque {n}",
			ReportColPeriod:        "Période",
			ReportColDone:          "HS terminées",
			ReportColEnrolled:      "HS inscrites",
			ReportRunning:          "en cours",
			ReportPlanned:          "planifié",
			ReportNoReport:         "pas de bilan",
			ReportAllModules:       "Tous les modules de l’année scolaire",
			ReportShortDone:        "terminé",
			ReportShortUpgrade:     "upgrade",
			ReportShortAttended:    "fréquenté",
			ReportShortNot:         "non terminé",
			ReportNotCompletedHint: "La colonne du statut contient les HS du module ; sous « non terminé » figurent les modules non terminés et ceux en attente.",
			ReportNotCompleted:     "Modules non terminés",
			ReportSum:              "Total",
			ReportShareWS:          "{p} % des HS terminées ({n} sur {m} HS)",
			ReportShareModules:     "{p} % des modules terminés ({n} sur {m})",
			ReportWholeYear:        "Toute l’année scolaire",
			ReportRemark:           "Remarque du coach",
			ReportExplanationTitle: "Explications sur l’aperçu des modules terminés",
			ReportExplanationBody:  "À {Schule}, l’année scolaire est divisée en unités de sept à huit semaines. Cette unité s’appelle une époque. À chaque époque, les élèves reçoivent dans toutes les branches un nouveau choix de thèmes. Un thème proposé s’appelle un module. L’élève peut choisir autant de modules qu’il le souhaite dans les branches de son choix et composer ainsi son propre plan d’époque.\n\nChaque module se termine par un contrôle des objectifs, un travail d’approfondissement personnel ou un produit. Chaque module doit être réussi à {Mindestprozent} % au moins, ou le produit doit être jugé suffisant. Si ces critères ne sont pas atteints, le module est considéré comme non terminé. Les élèves peuvent en tout temps faire un upgrade, c’est-à-dire un examen de rattrapage ou une amélioration de leur travail personnel ou de leur produit. Un module peut être terminé comme fréquenté lorsque des raisons particulières empêchent de le terminer normalement.\n\nÀ la fin de l’aperçu figure, en pour cent, la part des modules terminés avec succès.",
			ReportExcluded:         "ne compte pas",
			ReportYearSoFar:        "Année scolaire à ce jour",
		},
		ItCH: {
			ReportEpochTitle:       "Valutazione dell’epoca {n}",
			ReportYearTitle:        "Valutazione dell’anno {year}",
			ReportSchoolYear:       "Anno scolastico {year}",
			ReportIndividual:       "Obiettivo individuale",
			ReportPreliminary:      "Provvisorio · stato al {date}",
			ReportEnrolled:         "Iscritto",
			ReportCompleted:        "Concluso",
			ReportModules:          "Moduli",
			ReportShare:            "Quota",
			ReportTarget:           "Obiettivo",
			ReportAverage:          "Ø per epoca",
			ReportModuleOne:        "{n} modulo",
			ReportModuleMany:       "{n} moduli",
			ReportOf:               "{n} di {m}",
			ReportOfModules:        "{n} di {m} moduli",
			ReportRestOpen:         "{n} aperti",
			ReportRestNot:          "{n} non conclusi",
			ReportRestNone:         "tutto concluso",
			ReportReached:          "in obiettivo",
			ReportUnder:            "{n} sotto l’obiettivo",
			ReportLater:            "dopo la fine dell’epoca",
			ReportNoHours:          "senza ore settimanali",
			ReportNoModules:        "nessun modulo",
			ReportNoWS:             "senza OS",
			ReportWS:               "{n} OS",
			ReportColModule:        "Modulo",
			ReportColSubject:       "Materia",
			ReportColKind:          "Forma",
			ReportColWS:            "OS",
			ReportColStatus:        "Stato",
			ReportColTests:         "Verifiche",
			ReportColTasks:         "Compiti",
			ReportOpenState:        "Aperto",
			ReportUncounted:        "Non contati",
			ReportWithdrawn:        "interrotto il {date}",
			ReportTrial:            "prova",
			ReportOpenHead:         "Conclusioni aperte",
			ReportOpenText:         "Le cifre possono ancora cambiare.",
			ReportComments:         "Riscontri degli insegnanti",
			ReportSubjectsWS:       "Ore settimanali per materia (concluse su iscritte)",
			ReportSubjectsModules:  "Moduli per materia (conclusi su iscritti)",
			ReportSelf:             "Moduli personali",
			ReportSelfTitle:        "Modulo personale «{title}»",
			ReportNoSubject:        "senza materia",
			ReportEpochs:           "Epoche",
			ReportEpoch:            "Epoca {n}",
			ReportColPeriod:        "Periodo",
			ReportColDone:          "OS concluse",
			ReportColEnrolled:      "OS iscritte",
			ReportRunning:          "in corso",
			ReportPlanned:          "pianificato",
			ReportNoReport:         "nessuna valutazione",
			ReportAllModules:       "Tutti i moduli dell’anno scolastico",
			ReportShortDone:        "concluso",
			ReportShortUpgrade:     "upgrade",
			ReportShortAttended:    "frequent.",
			ReportShortNot:         "non concluso",
			ReportNotCompletedHint: "Nella colonna dello stato ci sono le OS del modulo; sotto «non concluso» i moduli non conclusi e quelli aperti.",
			ReportNotCompleted:     "Moduli non conclusi",
			ReportSum:              "Totale",
			ReportShareWS:          "{p} % delle OS concluse ({n} di {m} OS)",
			ReportShareModules:     "{p} % dei moduli conclusi ({n} di {m})",
			ReportWholeYear:        "Tutto l’anno scolastico",
			ReportRemark:           "Osservazione del coach",
			ReportExplanationTitle: "Spiegazioni sulla panoramica dei moduli conclusi",
			ReportExplanationBody:  "Presso {Schule} l’anno scolastico è suddiviso in unità di sette-otto settimane. Questa unità si chiama epoca. A ogni epoca gli allievi ricevono in tutte le materie una nuova scelta di temi. Un tema offerto si chiama modulo. L’allievo può scegliere quanti moduli vuole nelle materie che preferisce e comporre così il proprio piano dell’epoca.\n\nOgni modulo si conclude con una verifica degli obiettivi, un lavoro di approfondimento autonomo o un prodotto. Ogni modulo deve essere superato con almeno il {Mindestprozent} %, oppure il prodotto deve essere giudicato sufficiente. Se questi criteri non sono raggiunti, il modulo è considerato non concluso. Gli allievi possono in ogni momento fare un upgrade, cioè un esame di recupero o un miglioramento del lavoro autonomo o del prodotto. Un modulo può essere concluso come frequentato quando motivi particolari impediscono di concluderlo regolarmente.\n\nAlla fine della panoramica è indicata, in percentuale, la parte dei moduli conclusi con successo.",
			ReportExcluded:         "non conta",
			ReportYearSoFar:        "Anno scolastico finora",
		},
		En: {
			ReportEpochTitle:       "Report of epoch {n}",
			ReportYearTitle:        "Report of the year {year}",
			ReportSchoolYear:       "School year {year}",
			ReportIndividual:       "Individual target",
			ReportPreliminary:      "Preliminary · as of {date}",
			ReportEnrolled:         "Enrolled",
			ReportCompleted:        "Completed",
			ReportModules:          "Modules",
			ReportShare:            "Share",
			ReportTarget:           "Target",
			ReportAverage:          "Ø per epoch",
			ReportModuleOne:        "{n} module",
			ReportModuleMany:       "{n} modules",
			ReportOf:               "{n} of {m}",
			ReportOfModules:        "{n} of {m} modules",
			ReportRestOpen:         "{n} open",
			ReportRestNot:          "{n} not completed",
			ReportRestNone:         "everything completed",
			ReportReached:          "on target",
			ReportUnder:            "{n} below the target",
			ReportLater:            "after the end of the epoch",
			ReportNoHours:          "without weekly hours",
			ReportNoModules:        "no modules",
			ReportNoWS:             "no WS",
			ReportWS:               "{n} WS",
			ReportColModule:        "Module",
			ReportColSubject:       "Subject",
			ReportColKind:          "Kind",
			ReportColWS:            "WS",
			ReportColStatus:        "Status",
			ReportColTests:         "Tests",
			ReportColTasks:         "Assignments",
			ReportOpenState:        "Open",
			ReportUncounted:        "Not counted",
			ReportWithdrawn:        "withdrawn on {date}",
			ReportTrial:            "trial",
			ReportOpenHead:         "Open completions",
			ReportOpenText:         "The figures may still change.",
			ReportComments:         "Teachers’ feedback",
			ReportSubjectsWS:       "Weekly hours by subject (completed of enrolled)",
			ReportSubjectsModules:  "Modules by subject (completed of enrolled)",
			ReportSelf:             "Self modules",
			ReportSelfTitle:        "Self module “{title}”",
			ReportNoSubject:        "no subject",
			ReportEpochs:           "Epochs",
			ReportEpoch:            "Epoch {n}",
			ReportColPeriod:        "Period",
			ReportColDone:          "WS completed",
			ReportColEnrolled:      "WS enrolled",
			ReportRunning:          "running",
			ReportPlanned:          "planned",
			ReportNoReport:         "no report",
			ReportAllModules:       "All modules of the school year",
			ReportShortDone:        "completed",
			ReportShortUpgrade:     "upgrade",
			ReportShortAttended:    "attended",
			ReportShortNot:         "not completed",
			ReportNotCompletedHint: "The column of the status holds the module’s WS; “not completed” holds the modules not completed and the open ones.",
			ReportNotCompleted:     "Modules not completed",
			ReportSum:              "Total",
			ReportShareWS:          "{p} % of the WS completed ({n} of {m} WS)",
			ReportShareModules:     "{p} % of the modules completed ({n} of {m})",
			ReportWholeYear:        "Whole school year",
			ReportRemark:           "Remark of the coach",
			ReportExplanationTitle: "Explanation of the overview of completed modules",
			ReportExplanationBody:  "At {Schule} the school year is divided into units of seven to eight weeks. Such a unit is called an epoch. In every epoch the students are offered a new choice of topics in all subjects. A topic on offer is called a module. A student can choose as many modules in any subjects as she likes and so put together an epoch plan of her own.\n\nEvery module ends with a test of its learning goals, an in-depth piece of work of her own or a product. Every module must be completed with at least {Mindestprozent} %, or the product must be found sufficient. If these criteria are not met, the module counts as not completed. The students can do an upgrade at any time, which is a repeat test or an improvement of their own work or product. A module can be completed as attended when special reasons prevent a regular completion.\n\nThe end of the overview shows, in per cent, how many of the modules were completed successfully.",
			ReportExcluded:         "does not count",
			ReportYearSoFar:        "School year so far",
		},
	}
}
