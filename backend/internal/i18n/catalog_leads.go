package i18n

// The buttons of a notice: where its page leads (issue #509, UJ-11.S70). NoticeTo<Page> names the page, NoticeTo<Page>Of the page of the student {student}.
const (
	NoticeToStart              Key = "notice.to.start"
	NoticeToWeek               Key = "notice.to.week"
	NoticeToWeekOf             Key = "notice.to.week_of"
	NoticeToOverview           Key = "notice.to.overview"
	NoticeToAccount            Key = "notice.to.account"
	NoticeToAppearance         Key = "notice.to.appearance"
	NoticeToAPIKeys            Key = "notice.to.apikeys"
	NoticeToClasses            Key = "notice.to.classes"
	NoticeToStaffPlan          Key = "notice.to.staff_plan"
	NoticeToMyStaffWeek        Key = "notice.to.my_staff_week"
	NoticeToPerson             Key = "notice.to.person"
	NoticeToPersonOf           Key = "notice.to.person_of"
	NoticeToStudent            Key = "notice.to.student"
	NoticeToStudentOf          Key = "notice.to.student_of"
	NoticeToVisits             Key = "notice.to.visits"
	NoticeToChores             Key = "notice.to.chores"
	NoticeToOwnChores          Key = "notice.to.own_chores"
	NoticeToOwnChoresOf        Key = "notice.to.own_chores_of"
	NoticeToDates              Key = "notice.to.dates"
	NoticeToDatesPreview       Key = "notice.to.dates_preview"
	NoticeToClassList          Key = "notice.to.class_list"
	NoticeToCoachList          Key = "notice.to.coach_list"
	NoticeToOwnLists           Key = "notice.to.own_lists"
	NoticeToEarlyClasses       Key = "notice.to.early_classes"
	NoticeToEarlyCoaches       Key = "notice.to.early_coaches"
	NoticeToFormChanges        Key = "notice.to.form_changes"
	NoticeToFormChangesOf      Key = "notice.to.form_changes_of"
	NoticeToForm               Key = "notice.to.form"
	NoticeToLetters            Key = "notice.to.letters"
	NoticeToConfirmations      Key = "notice.to.confirmations"
	NoticeToPapers             Key = "notice.to.papers"
	NoticeToPapersOfChild      Key = "notice.to.papers_of_child"
	NoticeToPapersOf           Key = "notice.to.papers_of"
	NoticeToPaperList          Key = "notice.to.paper_list"
	NoticeToFormOf             Key = "notice.to.form_of"
	NoticeToPermissions        Key = "notice.to.permissions"
	NoticeToAllowed            Key = "notice.to.allowed"
	NoticeToAbsences           Key = "notice.to.absences"
	NoticeToBus                Key = "notice.to.bus"
	NoticeToMessage            Key = "notice.to.message"
	NoticeToMessages           Key = "notice.to.messages"
	NoticeToAnnouncement       Key = "notice.to.announcement"
	NoticeToConferences        Key = "notice.to.conferences"
	NoticeToConsents           Key = "notice.to.consents"
	NoticeToPhones             Key = "notice.to.phones"
	NoticeToRequests           Key = "notice.to.requests"
	NoticeToCompletions        Key = "notice.to.completions"
	NoticeToCompletionsOf      Key = "notice.to.completions_of"
	NoticeToReport             Key = "notice.to.report"
	NoticeToReportOf           Key = "notice.to.report_of"
	NoticeToOwnSelfModule      Key = "notice.to.own_self_module"
	NoticeToPlan               Key = "notice.to.plan"
	NoticeToPlanOf             Key = "notice.to.plan_of"
	NoticeToSelfModule         Key = "notice.to.self_module"
	NoticeToCoachees           Key = "notice.to.coachees"
	NoticeToCoacheesOf         Key = "notice.to.coachees_of"
	NoticeToOffering           Key = "notice.to.offering"
	NoticeToEnrolments         Key = "notice.to.enrolments"
	NoticeToModules            Key = "notice.to.modules"
	NoticeToSurveys            Key = "notice.to.surveys"
	NoticeToHealth             Key = "notice.to.health"
	NoticeToHealthOf           Key = "notice.to.health_of"
	NoticeToDiagnosis          Key = "notice.to.diagnosis"
	NoticeToDiagnosisOf        Key = "notice.to.diagnosis_of"
	NoticeToFamilyYearReport   Key = "notice.to.family_year_report"
	NoticeToFamilyYearReportOf Key = "notice.to.family_year_report_of"
	NoticeToOpenFields         Key = "notice.to.open_fields"
	NoticeToYearReports        Key = "notice.to.year_reports"
	NoticeToLogins             Key = "notice.to.logins"
	NoticeToOwnMeal            Key = "notice.to.own_meal"
	NoticeToMeals              Key = "notice.to.meals"
	NoticeToHalfDayRequests    Key = "notice.to.half_day_requests"
	NoticeToHalfDays           Key = "notice.to.half_days"
	NoticeToHalfDaysOf         Key = "notice.to.half_days_of"
	NoticeToAttendance         Key = "notice.to.attendance"
	NoticeToAssembly           Key = "notice.to.assembly"
	NoticeToMissing            Key = "notice.to.missing"
	NoticeToPage               Key = "notice.to.page"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func leadCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeToStart:              "Zum Start",
			NoticeToWeek:               "Zu deiner Woche",
			NoticeToWeekOf:             "Zur Woche von {student}",
			NoticeToOverview:           "Zur Übersicht",
			NoticeToAccount:            "Zu deinem Konto",
			NoticeToAppearance:         "Zur Darstellung",
			NoticeToAPIKeys:            "Zu deinen API-Schlüsseln",
			NoticeToClasses:            "Zu Klassen und Coaches",
			NoticeToStaffPlan:          "Zum Einsatzplan",
			NoticeToMyStaffWeek:        "Zu deinen Einsätzen",
			NoticeToPerson:             "Zur Seite der Person",
			NoticeToPersonOf:           "Zur Seite von {student}",
			NoticeToStudent:            "Zur Seite des Kindes",
			NoticeToStudentOf:          "Zur Seite von {student}",
			NoticeToVisits:             "Zu den Besuchen",
			NoticeToChores:             "Zu den Ämtli",
			NoticeToOwnChores:          "Zu deinen Ämtli",
			NoticeToOwnChoresOf:        "Zu den Ämtli von {student}",
			NoticeToDates:              "Zu den Terminen",
			NoticeToDatesPreview:       "Zu den Terminen fürs Team",
			NoticeToClassList:          "Zur Klassenliste",
			NoticeToCoachList:          "Zur Liste der Coaches",
			NoticeToOwnLists:           "Zu den eigenen Listen",
			NoticeToEarlyClasses:       "Zu den Klassen fürs Team",
			NoticeToEarlyCoaches:       "Zu den Coaches fürs Team",
			NoticeToFormChanges:        "Zu den Änderungen der Familie",
			NoticeToFormChangesOf:      "Zu den Änderungen für {student}",
			NoticeToForm:               "Zum Formular",
			NoticeToLetters:            "Zu den Briefen",
			NoticeToConfirmations:      "Zu den Bestätigungen",
			NoticeToPapers:             "Zu den Dokumenten",
			NoticeToPapersOfChild:      "Zu den Dokumenten des Kindes",
			NoticeToPapersOf:           "Zu den Dokumenten von {student}",
			NoticeToPaperList:          "Zur Liste der Dokumente",
			NoticeToFormOf:             "Zum Formular für {student}",
			NoticeToPermissions:        "Zu den Einwilligungen",
			NoticeToAllowed:            "Zur Liste «Was ist erlaubt»",
			NoticeToAbsences:           "Zu den Absenzen",
			NoticeToBus:                "Zum Schulbus",
			NoticeToMessage:            "Zur Nachricht",
			NoticeToMessages:           "Zu den Nachrichten",
			NoticeToAnnouncement:       "Zum Beitrag",
			NoticeToConferences:        "Zu den Elterngesprächen",
			NoticeToConsents:           "Zu den Einverständnissen",
			NoticeToPhones:             "Zu den Telefonnummern",
			NoticeToRequests:           "Zu den Anfragen",
			NoticeToCompletions:        "Zu deinen Abschlüssen",
			NoticeToCompletionsOf:      "Zu den Abschlüssen von {student}",
			NoticeToReport:             "Zu deiner Auswertung",
			NoticeToReportOf:           "Zur Auswertung von {student}",
			NoticeToOwnSelfModule:      "Zum Selbstmodul",
			NoticeToPlan:               "Zu deinem Epochenplan",
			NoticeToPlanOf:             "Zum Epochenplan von {student}",
			NoticeToSelfModule:         "Zum Selbstmodul",
			NoticeToCoachees:           "Zu deinen Coachees",
			NoticeToCoacheesOf:         "Zum Plan von {student}",
			NoticeToOffering:           "Zum Angebot",
			NoticeToEnrolments:         "Zu den Einschreibungen",
			NoticeToModules:            "Zu deinen Modulen",
			NoticeToSurveys:            "Zu den Umfragen",
			NoticeToHealth:             "Zu Gesundheit und Notfall",
			NoticeToHealthOf:           "Zu Gesundheit und Notfall von {student}",
			NoticeToDiagnosis:          "Zur Diagnose",
			NoticeToDiagnosisOf:        "Zur Diagnose von {student}",
			NoticeToFamilyYearReport:   "Zum Jahresbericht",
			NoticeToFamilyYearReportOf: "Zum Jahresbericht von {student}",
			NoticeToOpenFields:         "Zu den offenen Feldern",
			NoticeToYearReports:        "Zu den Jahresberichten",
			NoticeToLogins:             "Zu den Zugangsdaten",
			NoticeToOwnMeal:            "Zu deinem Mittagessen",
			NoticeToMeals:              "Zum Mittagstisch",
			NoticeToHalfDayRequests:    "Zu den Anträgen",
			NoticeToHalfDays:           "Zur Belegung",
			NoticeToHalfDaysOf:         "Zur Belegung von {student}",
			NoticeToAttendance:         "Zu «Wer ist da»",
			NoticeToAssembly:           "Zum Sammelplatz",
			NoticeToMissing:            "Zum fehlenden Kind",
			NoticeToPage:               "Zur Seite",
		},
		FrCH: {
			NoticeToStart:              "Vers l'accueil",
			NoticeToWeek:               "Vers ta semaine",
			NoticeToWeekOf:             "Vers la semaine de {student}",
			NoticeToOverview:           "Vers la vue d'ensemble",
			NoticeToAccount:            "Vers ton compte",
			NoticeToAppearance:         "Vers l'affichage",
			NoticeToAPIKeys:            "Vers tes clés API",
			NoticeToClasses:            "Vers les classes et les coachs",
			NoticeToStaffPlan:          "Vers le plan de service",
			NoticeToMyStaffWeek:        "Vers tes services",
			NoticeToPerson:             "Vers la page de la personne",
			NoticeToPersonOf:           "Vers la page de {student}",
			NoticeToStudent:            "Vers la page de l'enfant",
			NoticeToStudentOf:          "Vers la page de {student}",
			NoticeToVisits:             "Vers les visites",
			NoticeToChores:             "Vers les tâches",
			NoticeToOwnChores:          "Vers tes tâches",
			NoticeToOwnChoresOf:        "Vers les tâches de {student}",
			NoticeToDates:              "Vers les dates",
			NoticeToDatesPreview:       "Vers les dates pour l'équipe",
			NoticeToClassList:          "Vers la liste des classes",
			NoticeToCoachList:          "Vers la liste des coachs",
			NoticeToOwnLists:           "Vers les listes personnelles",
			NoticeToEarlyClasses:       "Vers les classes pour l'équipe",
			NoticeToEarlyCoaches:       "Vers les coachs pour l'équipe",
			NoticeToFormChanges:        "Vers les changements de la famille",
			NoticeToFormChangesOf:      "Vers les changements pour {student}",
			NoticeToForm:               "Vers le formulaire",
			NoticeToLetters:            "Vers les lettres",
			NoticeToConfirmations:      "Vers les attestations",
			NoticeToPapers:             "Vers les documents",
			NoticeToPapersOfChild:      "Vers les documents de l'enfant",
			NoticeToPapersOf:           "Vers les documents de {student}",
			NoticeToPaperList:          "Vers la liste des documents",
			NoticeToFormOf:             "Vers le formulaire pour {student}",
			NoticeToPermissions:        "Vers les autorisations",
			NoticeToAllowed:            "Vers la liste « Ce qui est permis »",
			NoticeToAbsences:           "Vers les absences",
			NoticeToBus:                "Vers le bus scolaire",
			NoticeToMessage:            "Vers le message",
			NoticeToMessages:           "Vers les messages",
			NoticeToAnnouncement:       "Vers l'annonce",
			NoticeToConferences:        "Vers les entretiens",
			NoticeToConsents:           "Vers les accords",
			NoticeToPhones:             "Vers les numéros de téléphone",
			NoticeToRequests:           "Vers les demandes",
			NoticeToCompletions:        "Vers tes évaluations",
			NoticeToCompletionsOf:      "Vers les évaluations de {student}",
			NoticeToReport:             "Vers ton bilan",
			NoticeToReportOf:           "Vers le bilan de {student}",
			NoticeToOwnSelfModule:      "Vers le module personnel",
			NoticeToPlan:               "Vers ton plan d'époque",
			NoticeToPlanOf:             "Vers le plan d'époque de {student}",
			NoticeToSelfModule:         "Vers le module personnel",
			NoticeToCoachees:           "Vers tes coachés",
			NoticeToCoacheesOf:         "Vers le plan de {student}",
			NoticeToOffering:           "Vers l'offre",
			NoticeToEnrolments:         "Vers les inscriptions",
			NoticeToModules:            "Vers tes modules",
			NoticeToSurveys:            "Vers les sondages",
			NoticeToHealth:             "Vers santé et urgence",
			NoticeToHealthOf:           "Vers santé et urgence de {student}",
			NoticeToDiagnosis:          "Vers le diagnostic",
			NoticeToDiagnosisOf:        "Vers le diagnostic de {student}",
			NoticeToFamilyYearReport:   "Vers le rapport annuel",
			NoticeToFamilyYearReportOf: "Vers le rapport annuel de {student}",
			NoticeToOpenFields:         "Vers les champs ouverts",
			NoticeToYearReports:        "Vers les rapports annuels",
			NoticeToLogins:             "Vers les accès",
			NoticeToOwnMeal:            "Vers ton repas de midi",
			NoticeToMeals:              "Vers les repas de midi",
			NoticeToHalfDayRequests:    "Vers les demandes",
			NoticeToHalfDays:           "Vers les demi-journées réservées",
			NoticeToHalfDaysOf:         "Vers les demi-journées réservées de {student}",
			NoticeToAttendance:         "Vers « Qui est là »",
			NoticeToAssembly:           "Vers le point de rassemblement",
			NoticeToMissing:            "Vers l'enfant manquant",
			NoticeToPage:               "Vers la page",
		},
		ItCH: {
			NoticeToStart:              "Vai all'inizio",
			NoticeToWeek:               "Vai alla tua settimana",
			NoticeToWeekOf:             "Vai alla settimana di {student}",
			NoticeToOverview:           "Vai alla panoramica",
			NoticeToAccount:            "Vai al tuo conto",
			NoticeToAppearance:         "Vai alla visualizzazione",
			NoticeToAPIKeys:            "Vai alle tue chiavi API",
			NoticeToClasses:            "Vai a classi e coach",
			NoticeToStaffPlan:          "Vai al piano di servizio",
			NoticeToMyStaffWeek:        "Vai ai tuoi turni",
			NoticeToPerson:             "Vai alla pagina della persona",
			NoticeToPersonOf:           "Vai alla pagina di {student}",
			NoticeToStudent:            "Vai alla pagina del bambino",
			NoticeToStudentOf:          "Vai alla pagina di {student}",
			NoticeToVisits:             "Vai alle visite",
			NoticeToChores:             "Vai agli incarichi",
			NoticeToOwnChores:          "Vai ai tuoi incarichi",
			NoticeToOwnChoresOf:        "Vai agli incarichi di {student}",
			NoticeToDates:              "Vai alle date",
			NoticeToDatesPreview:       "Alle date per il team",
			NoticeToClassList:          "All'elenco delle classi",
			NoticeToCoachList:          "All'elenco dei coach",
			NoticeToOwnLists:           "Vai alle liste proprie",
			NoticeToEarlyClasses:       "Alle classi per il team",
			NoticeToEarlyCoaches:       "Ai coach per il team",
			NoticeToFormChanges:        "Vai alle modifiche della famiglia",
			NoticeToFormChangesOf:      "Vai alle modifiche per {student}",
			NoticeToForm:               "Vai al modulo",
			NoticeToLetters:            "Alle lettere",
			NoticeToConfirmations:      "Alle attestazioni",
			NoticeToPapers:             "Ai documenti",
			NoticeToPapersOfChild:      "Ai documenti del bambino",
			NoticeToPapersOf:           "Ai documenti di {student}",
			NoticeToPaperList:          "All'elenco dei documenti",
			NoticeToFormOf:             "Vai al modulo per {student}",
			NoticeToPermissions:        "Vai alle autorizzazioni",
			NoticeToAllowed:            "Vai alla lista «Che cosa è permesso»",
			NoticeToAbsences:           "Vai alle assenze",
			NoticeToBus:                "Vai allo scuolabus",
			NoticeToMessage:            "Vai al messaggio",
			NoticeToMessages:           "Vai ai messaggi",
			NoticeToAnnouncement:       "Vai all'annuncio",
			NoticeToConferences:        "Vai ai colloqui",
			NoticeToConsents:           "Vai ai consensi",
			NoticeToPhones:             "Vai ai numeri di telefono",
			NoticeToRequests:           "Vai alle richieste",
			NoticeToCompletions:        "Vai alle tue valutazioni",
			NoticeToCompletionsOf:      "Vai alle valutazioni di {student}",
			NoticeToReport:             "Vai al tuo bilancio",
			NoticeToReportOf:           "Vai al bilancio di {student}",
			NoticeToOwnSelfModule:      "Vai al modulo personale",
			NoticeToPlan:               "Vai al tuo piano dell'epoca",
			NoticeToPlanOf:             "Vai al piano dell'epoca di {student}",
			NoticeToSelfModule:         "Vai al modulo personale",
			NoticeToCoachees:           "Vai ai tuoi coachee",
			NoticeToCoacheesOf:         "Vai al piano di {student}",
			NoticeToOffering:           "Vai all'offerta",
			NoticeToEnrolments:         "Vai alle iscrizioni",
			NoticeToModules:            "Vai ai tuoi moduli",
			NoticeToSurveys:            "Vai ai sondaggi",
			NoticeToHealth:             "Vai a salute ed emergenza",
			NoticeToHealthOf:           "Vai a salute ed emergenza di {student}",
			NoticeToDiagnosis:          "Vai alla diagnosi",
			NoticeToDiagnosisOf:        "Vai alla diagnosi di {student}",
			NoticeToFamilyYearReport:   "Vai al rapporto annuale",
			NoticeToFamilyYearReportOf: "Vai al rapporto annuale di {student}",
			NoticeToOpenFields:         "Vai ai campi aperti",
			NoticeToYearReports:        "Vai ai rapporti annuali",
			NoticeToLogins:             "Vai agli accessi",
			NoticeToOwnMeal:            "Vai al tuo pranzo",
			NoticeToMeals:              "Vai alla mensa",
			NoticeToHalfDayRequests:    "Vai alle richieste",
			NoticeToHalfDays:           "Vai alle mezze giornate prenotate",
			NoticeToHalfDaysOf:         "Vai alle mezze giornate prenotate di {student}",
			NoticeToAttendance:         "Vai a «Chi c'è»",
			NoticeToAssembly:           "Vai al punto di raccolta",
			NoticeToMissing:            "Vai al bambino mancante",
			NoticeToPage:               "Vai alla pagina",
		},
		En: {
			NoticeToStart:              "Go to the start page",
			NoticeToWeek:               "Go to your week",
			NoticeToWeekOf:             "Go to the week of {student}",
			NoticeToOverview:           "Go to the overview",
			NoticeToAccount:            "Go to your account",
			NoticeToAppearance:         "Go to the appearance",
			NoticeToAPIKeys:            "Go to your API keys",
			NoticeToClasses:            "Go to classes and coaches",
			NoticeToStaffPlan:          "Go to the staff plan",
			NoticeToMyStaffWeek:        "Go to your staff week",
			NoticeToPerson:             "Go to the page of the person",
			NoticeToPersonOf:           "Go to the page of {student}",
			NoticeToStudent:            "Go to the page of the child",
			NoticeToStudentOf:          "Go to the page of {student}",
			NoticeToVisits:             "Go to the visits",
			NoticeToChores:             "Go to the chores",
			NoticeToOwnChores:          "Go to your chores",
			NoticeToOwnChoresOf:        "Go to the chores of {student}",
			NoticeToDates:              "Go to the dates",
			NoticeToDatesPreview:       "To the dates for the team",
			NoticeToClassList:          "To the class list",
			NoticeToCoachList:          "To the list of the coaches",
			NoticeToOwnLists:           "Go to the own lists",
			NoticeToEarlyClasses:       "To the classes for the team",
			NoticeToEarlyCoaches:       "To the coaches for the team",
			NoticeToFormChanges:        "Go to the changes of the family",
			NoticeToFormChangesOf:      "Go to the changes for {student}",
			NoticeToForm:               "Go to the form",
			NoticeToLetters:            "To the letters",
			NoticeToConfirmations:      "To the confirmations",
			NoticeToPapers:             "Go to the documents",
			NoticeToPapersOfChild:      "Go to the documents of the child",
			NoticeToPapersOf:           "Go to the documents of {student}",
			NoticeToPaperList:          "Go to the list of documents",
			NoticeToFormOf:             "Go to the form for {student}",
			NoticeToPermissions:        "Go to the permissions",
			NoticeToAllowed:            "Go to the list “What is allowed”",
			NoticeToAbsences:           "Go to the absences",
			NoticeToBus:                "Go to the school bus",
			NoticeToMessage:            "Go to the message",
			NoticeToMessages:           "Go to the messages",
			NoticeToAnnouncement:       "Go to the announcement",
			NoticeToConferences:        "Go to the conferences",
			NoticeToConsents:           "Go to the consents",
			NoticeToPhones:             "Go to the phone numbers",
			NoticeToRequests:           "Go to the requests",
			NoticeToCompletions:        "Go to your completions",
			NoticeToCompletionsOf:      "Go to the completions of {student}",
			NoticeToReport:             "Go to your report",
			NoticeToReportOf:           "Go to the report of {student}",
			NoticeToOwnSelfModule:      "Go to the self module",
			NoticeToPlan:               "Go to your epoch plan",
			NoticeToPlanOf:             "Go to the epoch plan of {student}",
			NoticeToSelfModule:         "Go to the self module",
			NoticeToCoachees:           "Go to your coachees",
			NoticeToCoacheesOf:         "Go to the plan of {student}",
			NoticeToOffering:           "Go to the offering",
			NoticeToEnrolments:         "Go to the enrolments",
			NoticeToModules:            "Go to your modules",
			NoticeToSurveys:            "Go to the surveys",
			NoticeToHealth:             "Go to health and emergency",
			NoticeToHealthOf:           "Go to health and emergency of {student}",
			NoticeToDiagnosis:          "Go to the diagnosis",
			NoticeToDiagnosisOf:        "Go to the diagnosis of {student}",
			NoticeToFamilyYearReport:   "Go to the year report",
			NoticeToFamilyYearReportOf: "Go to the year report of {student}",
			NoticeToOpenFields:         "Go to the open fields",
			NoticeToYearReports:        "Go to the year reports",
			NoticeToLogins:             "Go to the logins",
			NoticeToOwnMeal:            "Go to your lunch",
			NoticeToMeals:              "Go to the school lunch",
			NoticeToHalfDayRequests:    "Go to the requests",
			NoticeToHalfDays:           "Go to the booked half-days",
			NoticeToHalfDaysOf:         "Go to the booked half-days of {student}",
			NoticeToAttendance:         "Go to “Who is here”",
			NoticeToAssembly:           "Go to the assembly point",
			NoticeToMissing:            "Go to the missing child",
			NoticeToPage:               "Go to the page",
		},
	}
}
