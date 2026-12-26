package i18n

// The texts of the statistics as A4 PDFs (slice 2G.4; REQ-CUST-ACAD-019; UJ-16.S17, S77; board StatisticsPdf).
const (
	// StatisticsGroupTitle takes {period}, the name of the epoch or the school year.
	StatisticsGroupTitle  Key = "statistics.group_title"
	StatisticsGroup       Key = "statistics.group"
	StatisticsColCoachees Key = "statistics.col_coachees"
	// StatisticsCoachees takes {n}.
	StatisticsCoachees Key = "statistics.coachees"
	StatisticsCoachee  Key = "statistics.coachee"
	// StatisticsWithHours takes {n}.
	StatisticsWithHours Key = "statistics.with_hours"
	StatisticsHoursOnly Key = "statistics.hours_only"
	StatisticsAverage   Key = "statistics.average"
	// StatisticsAverageEnrolled takes {n}.
	StatisticsAverageEnrolled Key = "statistics.average_enrolled"
	StatisticsBelow           Key = "statistics.below"
	StatisticsUnder           Key = "statistics.under"
	StatisticsNoTarget        Key = "statistics.no_target"
	StatisticsOpen            Key = "statistics.open"
	// StatisticsByStudents takes {n}.
	StatisticsByStudents   Key = "statistics.by_students"
	StatisticsByStudent    Key = "statistics.by_student"
	StatisticsColTarget    Key = "statistics.col_target"
	StatisticsColStanding  Key = "statistics.col_standing"
	StatisticsColOfferings Key = "statistics.col_offerings"
	StatisticsColFeedback  Key = "statistics.col_feedback"
	StatisticsFeedback     Key = "statistics.feedback"
	StatisticsNote         Key = "statistics.note"
	// StatisticsSchoolPeople takes {period}.
	StatisticsSchoolPeople Key = "statistics.school_people"
	// StatisticsSchoolSubjects takes {period}.
	StatisticsSchoolSubjects Key = "statistics.school_subjects"
	StatisticsAllGrades      Key = "statistics.all_grades"
	StatisticsGrades         Key = "statistics.grades"
	StatisticsCount          Key = "statistics.count"
	// StatisticsStudents takes {n}.
	StatisticsStudents Key = "statistics.students"
	StatisticsStudent  Key = "statistics.student"
	// StatisticsPlusFeedback takes {n}.
	StatisticsPlusFeedback  Key = "statistics.plus_feedback"
	StatisticsReports       Key = "statistics.reports"
	StatisticsNobody        Key = "statistics.nobody"
	StatisticsColEnrolments Key = "statistics.col_enrolments"
	StatisticsSubjectNote   Key = "statistics.subject_note"
	// The heads of a narrow table, broken by hand.
	StatisticsShortEnrolled  Key = "statistics.short_enrolled"
	StatisticsShortDone      Key = "statistics.short_done"
	StatisticsShortNot       Key = "statistics.short_not"
	StatisticsShortWithdrawn Key = "statistics.short_withdrawn"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func statisticsCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			StatisticsShortEnrolled:   "WS einge- schrieben",
			StatisticsShortDone:       "WS abge- schlossen",
			StatisticsShortNot:        "Nicht abge- schlossen",
			StatisticsShortWithdrawn:  "Abge- brochen",
			StatisticsSchoolPeople:    "Schulstatistik {period}, pro Person",
			StatisticsSchoolSubjects:  "Schulstatistik {period}, pro Fach",
			StatisticsAllGrades:       "Alle",
			StatisticsGrades:          "Klassenstufen",
			StatisticsCount:           "Umfang",
			StatisticsStudents:        "{n} Schülerinnen und Schüler",
			StatisticsStudent:         "1 Schülerin oder Schüler",
			StatisticsPlusFeedback:    "dazu {n} mit Rückmeldung",
			StatisticsReports:         "Mit Auswertung",
			StatisticsNobody:          "Keine Auswertung für diese Klassenstufen.",
			StatisticsColEnrolments:   "Einschreibungen",
			StatisticsSubjectNote:     "Ohne Schnuppern, «{study}» und Module, die nicht zählen. Als abgeschlossen zählen auch «mit Upgrade» und «besucht».",
			StatisticsGroupTitle:      "Gruppenübersicht {period}",
			StatisticsGroup:           "Gruppe",
			StatisticsColCoachees:     "Coachees",
			StatisticsCoachees:        "{n} Coachees",
			StatisticsCoachee:         "1 Coachee",
			StatisticsWithHours:       "{n} mit Wochenstunden",
			StatisticsHoursOnly:       "mit Wochenstunden",
			StatisticsAverage:         "Ø WS abgeschlossen",
			StatisticsAverageEnrolled: "Ø {n} eingeschrieben",
			StatisticsBelow:           "Unter dem Ziel",
			StatisticsUnder:           "unter dem Ziel",
			StatisticsNoTarget:        "ohne Ziel",
			StatisticsOpen:            "noch offen",
			StatisticsByStudents:      "Module von {n} Lernenden",
			StatisticsByStudent:       "Module von 1 Person",
			StatisticsColTarget:       "Ziel WS",
			StatisticsColStanding:     "Stand",
			StatisticsColOfferings:    "Angebote",
			StatisticsColFeedback:     "Rückmeldungen",
			StatisticsFeedback:        "Mit Rückmeldung (keine Abschlüsse, kein Ziel)",
			StatisticsNote:            "Ziel: die Vorgabe des Coachs, im Ziel ab der unteren Grenze. «{study}», Schnuppern und Module, die nicht zählen, sind in keiner Summe.",
		},
		FrCH: {
			StatisticsShortEnrolled:   "HS inscrites",
			StatisticsShortDone:       "HS terminées",
			StatisticsShortNot:        "Non terminés",
			StatisticsShortWithdrawn:  "Inter- rompus",
			StatisticsSchoolPeople:    "Statistique de l’école {period}, par personne",
			StatisticsSchoolSubjects:  "Statistique de l’école {period}, par branche",
			StatisticsAllGrades:       "Tous",
			StatisticsGrades:          "Degrés",
			StatisticsCount:           "Étendue",
			StatisticsStudents:        "{n} élèves",
			StatisticsStudent:         "1 élève",
			StatisticsPlusFeedback:    "et {n} avec un retour",
			StatisticsReports:         "Avec un bilan",
			StatisticsNobody:          "Pas de bilan pour ces degrés.",
			StatisticsColEnrolments:   "Inscriptions",
			StatisticsSubjectNote:     "Sans les essais, « {study} » et les modules qui ne comptent pas. « Avec upgrade » et « fréquenté » comptent aussi comme terminé.",
			StatisticsGroupTitle:      "Vue d’ensemble du groupe, {period}",
			StatisticsGroup:           "Groupe",
			StatisticsColCoachees:     "Coachés",
			StatisticsCoachees:        "{n} coachés",
			StatisticsCoachee:         "1 coaché",
			StatisticsWithHours:       "{n} avec heures hebdomadaires",
			StatisticsHoursOnly:       "avec heures hebdomadaires",
			StatisticsAverage:         "Ø HS terminées",
			StatisticsAverageEnrolled: "Ø {n} inscrites",
			StatisticsBelow:           "Sous l’objectif",
			StatisticsUnder:           "sous l’objectif",
			StatisticsNoTarget:        "sans objectif",
			StatisticsOpen:            "en attente",
			StatisticsByStudents:      "modules de {n} élèves",
			StatisticsByStudent:       "modules d’un élève",
			StatisticsColTarget:       "Objectif HS",
			StatisticsColStanding:     "État",
			StatisticsColOfferings:    "Offres",
			StatisticsColFeedback:     "Retours",
			StatisticsFeedback:        "Avec un retour (ni résultats, ni objectif)",
			StatisticsNote:            "Objectif : la consigne du coach, atteint dès la limite inférieure. « {study} », les essais et les modules qui ne comptent pas ne figurent dans aucune somme.",
		},
		ItCH: {
			StatisticsShortEnrolled:   "OS iscritte",
			StatisticsShortDone:       "OS concluse",
			StatisticsShortNot:        "Non conclusi",
			StatisticsShortWithdrawn:  "Interrotti",
			StatisticsSchoolPeople:    "Statistica della scuola {period}, per persona",
			StatisticsSchoolSubjects:  "Statistica della scuola {period}, per materia",
			StatisticsAllGrades:       "Tutti",
			StatisticsGrades:          "Gradi",
			StatisticsCount:           "Estensione",
			StatisticsStudents:        "{n} allieve e allievi",
			StatisticsStudent:         "1 allieva o allievo",
			StatisticsPlusFeedback:    "più {n} con riscontro",
			StatisticsReports:         "Con valutazione",
			StatisticsNobody:          "Nessuna valutazione per questi gradi.",
			StatisticsColEnrolments:   "Iscrizioni",
			StatisticsSubjectNote:     "Senza prove, «{study}» e moduli che non contano. Anche «con upgrade» e «frequentato» contano come concluso.",
			StatisticsGroupTitle:      "Panoramica del gruppo, {period}",
			StatisticsGroup:           "Gruppo",
			StatisticsColCoachees:     "Coachee",
			StatisticsCoachees:        "{n} coachee",
			StatisticsCoachee:         "1 coachee",
			StatisticsWithHours:       "{n} con ore settimanali",
			StatisticsHoursOnly:       "con ore settimanali",
			StatisticsAverage:         "Ø OS concluse",
			StatisticsAverageEnrolled: "Ø {n} iscritte",
			StatisticsBelow:           "Sotto l’obiettivo",
			StatisticsUnder:           "sotto l’obiettivo",
			StatisticsNoTarget:        "senza obiettivo",
			StatisticsOpen:            "ancora aperto",
			StatisticsByStudents:      "moduli di {n} allievi",
			StatisticsByStudent:       "moduli di 1 allievo",
			StatisticsColTarget:       "Obiettivo OS",
			StatisticsColStanding:     "Stato",
			StatisticsColOfferings:    "Offerte",
			StatisticsColFeedback:     "Riscontri",
			StatisticsFeedback:        "Con riscontro (nessuna conclusione, nessun obiettivo)",
			StatisticsNote:            "Obiettivo: quello fissato dal coach, raggiunto dal limite inferiore. «{study}», prove e moduli che non contano non figurano in nessuna somma.",
		},
		En: {
			StatisticsShortEnrolled:   "WS enrolled",
			StatisticsShortDone:       "WS completed",
			StatisticsShortNot:        "Not completed",
			StatisticsShortWithdrawn:  "With- drawn",
			StatisticsSchoolPeople:    "School statistics {period}, per student",
			StatisticsSchoolSubjects:  "School statistics {period}, per subject",
			StatisticsAllGrades:       "All",
			StatisticsGrades:          "Grades",
			StatisticsCount:           "Students",
			StatisticsStudents:        "{n} students",
			StatisticsStudent:         "1 student",
			StatisticsPlusFeedback:    "and {n} with feedback",
			StatisticsReports:         "With a report",
			StatisticsNobody:          "No report for these grades.",
			StatisticsColEnrolments:   "Enrolments",
			StatisticsSubjectNote:     "Without trials, “{study}” and modules that do not count. “With upgrade” and “attended” count as completed too.",
			StatisticsGroupTitle:      "Group overview, {period}",
			StatisticsGroup:           "Group",
			StatisticsColCoachees:     "Coachees",
			StatisticsCoachees:        "{n} coachees",
			StatisticsCoachee:         "1 coachee",
			StatisticsWithHours:       "{n} with weekly hours",
			StatisticsHoursOnly:       "with weekly hours",
			StatisticsAverage:         "Ø WS completed",
			StatisticsAverageEnrolled: "Ø {n} enrolled",
			StatisticsBelow:           "Below the target",
			StatisticsUnder:           "below the target",
			StatisticsNoTarget:        "no target",
			StatisticsOpen:            "still open",
			StatisticsByStudents:      "modules of {n} students",
			StatisticsByStudent:       "modules of 1 student",
			StatisticsColTarget:       "Target WS",
			StatisticsColStanding:     "Standing",
			StatisticsColOfferings:    "Offerings",
			StatisticsColFeedback:     "Feedback",
			StatisticsFeedback:        "With feedback (no completions, no target)",
			StatisticsNote:            "Target: the one set by the coach, reached from its lower limit. “{study}”, trials and modules that do not count are in no sum.",
		},
	}
}
