package i18n

// The texts of the surveys (slices 2H.1 and 2H.2; REQ-CUST-ACAD-032, -033; UJ-19.S14–S18): the notices to those who answer and to
// those who read the results, and the printout of the results.
const (
	// NoticeTopicSurvey is the topic of the neutral email.
	NoticeTopicSurvey Key = "notice.topic.survey"
	// NoticeSurveyOpen, NoticeSurveyMoved and NoticeSurveyReminder take {epoch} and {date}, the last day.
	NoticeSurveyOpen     Key = "notice.survey.open"
	NoticeSurveyMoved    Key = "notice.survey.moved"
	NoticeSurveyReminder Key = "notice.survey.reminder"
	// NoticeSurveyResults names no number, no person and no answer.
	NoticeSurveyResults Key = "notice.survey.results"
	// The same notices of the survey about the coaches.
	NoticeCoachSurveyOpen     Key = "notice.survey.coach.open"
	NoticeCoachSurveyMoved    Key = "notice.survey.coach.moved"
	NoticeCoachSurveyReminder Key = "notice.survey.coach.reminder"
	NoticeCoachSurveyResults  Key = "notice.survey.coach.results"

	// The printout: SurveyTitle and SurveyCoachTitle take {epoch}, SurveyScore {n} and {average}, SurveyScoreOne {average}, SurveyAsked {n} and {m},
	// SurveyScaleLine {low} and {high}.
	SurveyTitle        Key = "survey.title"
	SurveyCoachTitle   Key = "survey.coach.title"
	SurveyFactPeriod   Key = "survey.fact.period"
	SurveyFactAnswers  Key = "survey.fact.answers"
	SurveyAsked        Key = "survey.asked"
	SurveyFactScale    Key = "survey.fact.scale"
	SurveyScaleLine    Key = "survey.scale"
	SurveyScore        Key = "survey.score"
	SurveyScoreOne     Key = "survey.score.one"
	SurveyNoAnswers    Key = "survey.none"
	SurveyComments     Key = "survey.comments"
	SurveySurroundings Key = "survey.surroundings"
)

func init() {
	for locale, texts := range surveyCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var surveyCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicSurvey:         "Befragung",
		NoticeSurveyOpen:          "Befragung Angebote: Die anonyme Befragung zur Epoche {epoch} ist bis {date} offen.",
		NoticeSurveyMoved:         "Befragung Angebote: Die anonyme Befragung zur Epoche {epoch} ist neu bis {date} offen.",
		NoticeSurveyReminder:      "Befragung Angebote: Die anonyme Befragung zur Epoche {epoch} ist noch bis {date} offen. Deine Antwort fehlt noch.",
		NoticeCoachSurveyOpen:     "Umfrage zum Coaching: Die anonyme Umfrage zur Epoche {epoch} ist bis {date} offen.",
		NoticeCoachSurveyMoved:    "Umfrage zum Coaching: Die anonyme Umfrage zur Epoche {epoch} ist neu bis {date} offen.",
		NoticeCoachSurveyReminder: "Umfrage zum Coaching: Die anonyme Umfrage zur Epoche {epoch} ist noch bis {date} offen. Deine Antwort fehlt noch.",
		NoticeCoachSurveyResults:  "Umfrage zum Coaching: Ergebnisse liegen vor",
		SurveyCoachTitle:          "Umfrage zum Coaching · Epoche {epoch}",
		NoticeSurveyResults:       "Befragung Angebote: Ergebnisse liegen vor",
		SurveyTitle:               "Befragung Angebote · Epoche {epoch}", SurveyFactPeriod: "Offen", SurveyFactAnswers: "Antworten", SurveyAsked: "{n} von {m} haben geantwortet",
		SurveyFactScale: "Skala", SurveyScaleLine: "1 = {low} · 5 = {high}", SurveyScore: "{n} Antworten · Durchschnitt {average}",
		SurveyScoreOne: "1 Antwort · Durchschnitt {average}", SurveyNoAnswers: "0 Antworten", SurveyComments: "Kommentare", SurveySurroundings: "Umgebung",
	},
	FrCH: {
		NoticeTopicSurvey:         "Enquête",
		NoticeSurveyOpen:          "Enquête sur les offres : l'enquête anonyme sur l'époque {epoch} est ouverte jusqu'au {date}.",
		NoticeSurveyMoved:         "Enquête sur les offres : l'enquête anonyme sur l'époque {epoch} est désormais ouverte jusqu'au {date}.",
		NoticeSurveyReminder:      "Enquête sur les offres : l'enquête anonyme sur l'époque {epoch} est encore ouverte jusqu'au {date}. Il manque encore ta réponse.",
		NoticeCoachSurveyOpen:     "Enquête sur le coaching : l'enquête anonyme sur l'époque {epoch} est ouverte jusqu'au {date}.",
		NoticeCoachSurveyMoved:    "Enquête sur le coaching : l'enquête anonyme sur l'époque {epoch} est désormais ouverte jusqu'au {date}.",
		NoticeCoachSurveyReminder: "Enquête sur le coaching : l'enquête anonyme sur l'époque {epoch} est encore ouverte jusqu'au {date}. Il manque encore ta réponse.",
		NoticeCoachSurveyResults:  "Enquête sur le coaching : les résultats sont disponibles",
		SurveyCoachTitle:          "Enquête sur le coaching · Époque {epoch}",
		NoticeSurveyResults:       "Enquête sur les offres : les résultats sont disponibles",
		SurveyTitle:               "Enquête sur les offres · Époque {epoch}", SurveyFactPeriod: "Ouverte", SurveyFactAnswers: "Réponses", SurveyAsked: "{n} sur {m} ont répondu",
		SurveyFactScale: "Échelle", SurveyScaleLine: "1 = {low} · 5 = {high}", SurveyScore: "{n} réponses · moyenne {average}",
		SurveyScoreOne: "1 réponse · moyenne {average}", SurveyNoAnswers: "0 réponse", SurveyComments: "Commentaires", SurveySurroundings: "Cadre",
	},
	ItCH: {
		NoticeTopicSurvey:         "Sondaggio",
		NoticeSurveyOpen:          "Sondaggio sulle offerte: il sondaggio anonimo sull'epoca {epoch} è aperto fino al {date}.",
		NoticeSurveyMoved:         "Sondaggio sulle offerte: il sondaggio anonimo sull'epoca {epoch} è ora aperto fino al {date}.",
		NoticeSurveyReminder:      "Sondaggio sulle offerte: il sondaggio anonimo sull'epoca {epoch} è ancora aperto fino al {date}. Manca ancora la tua risposta.",
		NoticeCoachSurveyOpen:     "Sondaggio sul coaching: il sondaggio anonimo sull'epoca {epoch} è aperto fino al {date}.",
		NoticeCoachSurveyMoved:    "Sondaggio sul coaching: il sondaggio anonimo sull'epoca {epoch} è ora aperto fino al {date}.",
		NoticeCoachSurveyReminder: "Sondaggio sul coaching: il sondaggio anonimo sull'epoca {epoch} è ancora aperto fino al {date}. Manca ancora la tua risposta.",
		NoticeCoachSurveyResults:  "Sondaggio sul coaching: i risultati sono disponibili",
		SurveyCoachTitle:          "Sondaggio sul coaching · Epoca {epoch}",
		NoticeSurveyResults:       "Sondaggio sulle offerte: i risultati sono disponibili",
		SurveyTitle:               "Sondaggio sulle offerte · Epoca {epoch}", SurveyFactPeriod: "Aperto", SurveyFactAnswers: "Risposte", SurveyAsked: "{n} su {m} hanno risposto",
		SurveyFactScale: "Scala", SurveyScaleLine: "1 = {low} · 5 = {high}", SurveyScore: "{n} risposte · media {average}",
		SurveyScoreOne: "1 risposta · media {average}", SurveyNoAnswers: "0 risposte", SurveyComments: "Commenti", SurveySurroundings: "Contesto",
	},
	En: {
		NoticeTopicSurvey:         "Survey",
		NoticeSurveyOpen:          "Survey on the offerings: the anonymous survey on epoch {epoch} is open until {date}.",
		NoticeSurveyMoved:         "Survey on the offerings: the anonymous survey on epoch {epoch} is now open until {date}.",
		NoticeSurveyReminder:      "Survey on the offerings: the anonymous survey on epoch {epoch} is still open until {date}. Your answer is still missing.",
		NoticeCoachSurveyOpen:     "Survey on the coaching: the anonymous survey on epoch {epoch} is open until {date}.",
		NoticeCoachSurveyMoved:    "Survey on the coaching: the anonymous survey on epoch {epoch} is now open until {date}.",
		NoticeCoachSurveyReminder: "Survey on the coaching: the anonymous survey on epoch {epoch} is still open until {date}. Your answer is still missing.",
		NoticeCoachSurveyResults:  "Survey on the coaching: the results are available",
		SurveyCoachTitle:          "Survey on the coaching · Epoch {epoch}",
		NoticeSurveyResults:       "Survey on the offerings: the results are available",
		SurveyTitle:               "Survey on the offerings · Epoch {epoch}", SurveyFactPeriod: "Open", SurveyFactAnswers: "Answers", SurveyAsked: "{n} of {m} have answered",
		SurveyFactScale: "Scale", SurveyScaleLine: "1 = {low} · 5 = {high}", SurveyScore: "{n} answers · average {average}",
		SurveyScoreOne: "1 answer · average {average}", SurveyNoAnswers: "0 answers", SurveyComments: "Comments", SurveySurroundings: "Surroundings",
	},
}
