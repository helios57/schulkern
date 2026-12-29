package surveys

import epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"

// statements is how many statements the survey about the coaches asks: a stored answer holds one rating for each, in their order.
const statements = 5

// questions are the questions of both surveys and the words of their scale in the four languages (REQ-CUST-ACAD-032, -033).
func questions() *epochsv1.SurveyQuestions {
	text := func(de, fr, it, en string) *epochsv1.SurveyText {
		return &epochsv1.SurveyText{De: de, Fr: fr, It: it, En: en}
	}
	return &epochsv1.SurveyQuestions{
		Offering: text("Wie hat dir dieses Angebot gefallen?", "Cette offre t'a-t-elle plu ?", "Ti è piaciuta questa offerta?", "How did you like this offering?"),
		Surroundings: text("Was möchtest du zur Umgebung sagen (Räume, Organisation)?", "Que veux-tu dire sur le cadre (locaux, organisation) ?",
			"Che cosa vuoi dire del contesto (locali, organizzazione)?", "What would you like to say about the surroundings (rooms, organisation)?"),
		ScaleLow:  text("gar nicht", "pas du tout", "per niente", "not at all"),
		ScaleHigh: text("sehr gut", "beaucoup", "molto", "very much"),
		Statements: []*epochsv1.SurveyText{
			text("Mein Coach hört mir zu.", "Mon coach m'écoute.", "Il mio coach mi ascolta.", "My coach listens to me."),
			text("Mein Coach hat Zeit für mich, wenn ich Fragen habe.", "Mon coach a du temps pour moi quand j'ai des questions.",
				"Il mio coach ha tempo per me quando ho domande.", "My coach has time for me when I have questions."),
			text("Mein Coach hilft mir, meine Ziele zu erreichen.", "Mon coach m'aide à atteindre mes objectifs.",
				"Il mio coach mi aiuta a raggiungere i miei obiettivi.", "My coach helps me to reach my goals."),
			text("Ich kann meinem Coach sagen, wenn mich etwas stört.", "Je peux dire à mon coach quand quelque chose me dérange.",
				"Posso dire al mio coach quando qualcosa mi disturba.", "I can tell my coach when something bothers me."),
			text("Die Gespräche mit meinem Coach bringen mich weiter.", "Les entretiens avec mon coach me font avancer.",
				"I colloqui con il mio coach mi fanno progredire.", "The talks with my coach help me to move on."),
		},
		AgreeLow:  text("stimmt gar nicht", "pas du tout d'accord", "per niente d'accordo", "do not agree at all"),
		AgreeHigh: text("stimmt genau", "tout à fait d'accord", "del tutto d'accordo", "fully agree"),
	}
}
