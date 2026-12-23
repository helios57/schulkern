package yearreport

import (
	"slices"

	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The starting templates (YEAR-REPORT §8; REQ-CUST-ACAD-069; UJ-02.S80): neutral texts of the program, copied into the school's own template
// in the language it picks. The school changes everything in them; nothing here names a level, a site or a grade.

// texts is one text in the four languages, in the order of i18n.Locales.
type texts [4]string

func (t texts) in(l i18n.Locale) string { return t[slices.Index(i18n.Locales, l)] }

// startBlock is a block of a starting template.
type startBlock struct {
	kind, begins, responsible string
	name, heading, text       texts
	maxLength                 int
	optional                  bool
	sentences                 []texts
	modulesOf                 string
	openingOne, openingMany   texts
	showsFeedback             bool
}

type startSection struct {
	title  texts
	blocks []startBlock
}

type start struct {
	title    texts
	guide    texts
	encloses bool
	sections []startSection
}

func choose(name texts, begins string, sentences ...texts) startBlock {
	return startBlock{kind: kindSentence, name: name, begins: begins, responsible: byCoach, sentences: sentences}
}

func standard(name, text texts) startBlock {
	return startBlock{kind: kindStandard, name: name, text: text}
}

func free(name texts, responsible string, maxLength int, optional bool) startBlock {
	return startBlock{kind: kindFree, name: name, responsible: responsible, maxLength: maxLength, optional: optional}
}

var (
	nameReport       = texts{"Jahresbericht", "Rapport annuel", "Rapporto annuale", "Year report"}
	nameOpening      = texts{"Einstiegssatz", "Phrase d'ouverture", "Frase d'apertura", "Opening sentence"}
	nameIntroduction = texts{"Einleitung", "Introduction", "Introduzione", "Introduction"}
	nameSchoolText   = texts{"Text der Schule", "Texte de l'école", "Testo della scuola", "Text of the school"}
	nameClosing      = texts{"Schlusssatz", "Phrase de conclusion", "Frase conclusiva", "Closing sentence"}
	nameOwnClosing   = texts{"Persönlicher Schlusssatz", "Conclusion personnelle", "Conclusione personale", "Personal closing sentence"}
	nameGroup        = texts{"Gruppencoaching", "Coaching de groupe", "Coaching di gruppo", "Group coaching"}
	nameMore         = texts{"Weitere Rückmeldungen", "Autres retours", "Altri riscontri", "Further feedback"}
	nameDaily        = texts{"Beobachtungen aus dem Schulalltag", "Observations du quotidien scolaire", "Osservazioni dalla vita scolastica", "Observations from daily school life"}

	nameEvery   = texts{"Jedes Fach mit Modulen", "Chaque branche avec des modules", "Ogni materia con moduli", "Every subject with modules"}
	nameRunning = texts{"Fliesstext", "Texte suivi", "Testo continuo", "Running text"}
	nameOffers  = texts{"Rückmeldungen aller Angebote", "Retours de toutes les offres", "Riscontri di tutte le offerte", "Feedback of all offerings"}

	titleLearning = texts{"Lernen und Arbeiten", "Apprendre et travailler", "Imparare e lavorare", "Learning and working"}
	titleModules  = texts{"Rückmeldungen aus den Modulen", "Retours des modules", "Riscontri dai moduli", "Feedback from the modules"}
	titleWeeks    = texts{"Besondere Wochen und Anlässe", "Semaines et événements particuliers", "Settimane ed eventi speciali", "Special weeks and events"}
	titleDaily    = texts{"Entwicklung im Schulalltag", "Évolution au quotidien", "Sviluppo nella vita scolastica", "Development in daily school life"}
	titleOffers   = texts{"Angebote", "Offres", "Offerte", "Offerings"}
	titleEnd      = texts{"Zum Schluss", "Pour conclure", "In conclusione", "In closing"}
	titleYear     = texts{"Das Schuljahr im Überblick", "L'année en bref", "L'anno in breve", "The year at a glance"}
	titleSubjects = texts{"Rückmeldungen aus den Fächern", "Retours des branches", "Riscontri dalle materie", "Feedback from the subjects"}
	titleSelf     = texts{"Selbstmodule und Projekte", "Modules personnels et projets", "Moduli personali e progetti", "Self modules and projects"}

	nameInterest      = texts{"Interesse", "Intérêt", "Interesse", "Interest"}
	nameGoals         = texts{"Ziele", "Objectifs", "Obiettivi", "Goals"}
	nameUnderstanding = texts{"Verstehen", "Comprendre", "Capire", "Understanding"}
	namePractice      = texts{"Üben", "Exercer", "Esercitarsi", "Practising"}
	namePlanning      = texts{"Planen", "Planifier", "Pianificare", "Planning"}
)

// starts are the starting templates that exist, in the order the page offers them.
var starts = map[learningv1.YearReportStart]start{
	learningv1.YearReportStart_YEAR_REPORT_START_SENTENCES: {title: nameReport, guide: textGuide, sections: []startSection{
		{blocks: []startBlock{standard(nameOpening, textOpening)}},
		{title: titleLearning, blocks: []startBlock{
			choose(nameInterest, beginFirstName, textInterest1, textInterest2, textInterest3),
			choose(nameGoals, beginPronoun, textGoals1, textGoals2, textGoals3),
			choose(nameUnderstanding, beginFirstName, textUnderstanding1, textUnderstanding2, textUnderstanding3),
			choose(namePractice, beginPronoun, textPractice1, textPractice2, textPractice3),
			choose(namePlanning, beginFirstName, textPlanning1, textPlanning2, textPlanning3),
		}},
		{title: titleModules, blocks: []startBlock{
			free(nameGroup, byPeople, defaultLength, false),
			free(nameMore, byCoach, defaultLength, true),
		}},
		{title: titleWeeks, blocks: []startBlock{standard(nameSchoolText, texts{})}},
		{title: titleDaily, blocks: []startBlock{
			standard(nameSchoolText, textDailyLife),
			free(nameDaily, byPeople, defaultLength, false),
		}},
		{title: titleOffers, blocks: []startBlock{{kind: kindOfferings, responsible: byTeachers, name: nameOffers, openingOne: textOffering, openingMany: textOffering}}},
		{title: titleEnd, blocks: []startBlock{
			standard(nameClosing, textClosing),
			free(nameOwnClosing, byCoach, defaultLength, true),
		}},
	}},
	learningv1.YearReportStart_YEAR_REPORT_START_SUBJECTS: {title: nameReport, guide: textGuide, encloses: true, sections: []startSection{
		{blocks: []startBlock{standard(nameIntroduction, textIntroduction)}},
		{title: titleYear, blocks: []startBlock{free(titleYear, byCoach, maxText, false)}},
		{title: titleSubjects, blocks: []startBlock{{kind: kindModules, responsible: byTeachers, name: nameEvery, modulesOf: ofEvery, openingOne: textModule, openingMany: textModules}}},
		{title: titleSelf, blocks: []startBlock{{kind: kindSelf, responsible: byCoach, name: titleSelf, maxLength: defaultLength, openingOne: textSelf, openingMany: textSelf}}},
	}},
	learningv1.YearReportStart_YEAR_REPORT_START_RUNNING_TEXT: {title: nameReport, guide: textGuide, sections: []startSection{
		{blocks: []startBlock{{kind: kindRunning, responsible: byCoach, name: nameRunning, maxLength: defaultRunning, showsFeedback: true}}},
	}},
}

// startOrder lists them as the page offers them.
var startOrder = []learningv1.YearReportStart{learningv1.YearReportStart_YEAR_REPORT_START_SENTENCES, learningv1.YearReportStart_YEAR_REPORT_START_SUBJECTS, learningv1.YearReportStart_YEAR_REPORT_START_RUNNING_TEXT}

// The opening sentences a new block of modules begins with, and the modules of the examples.
var (
	textModule = texts{
		"{Vorname} war {Dauer} im Modul {Module}.",
		"{Prénom} a suivi le module {Modules} {Durée}.",
		"{Nome} ha seguito il modulo {Moduli} {Durata}.",
		"{First name} attended the module {Modules} {Duration}.",
	}
	textModules = texts{
		"{Vorname} war in diesen Modulen: {Module}.",
		"{Prénom} a suivi ces modules : {Modules}.",
		"{Nome} ha seguito questi moduli: {Moduli}.",
		"{First name} attended these modules: {Modules}.",
	}
	textOffering = texts{
		"{Vorname} machte {Dauer} beim Angebot {Module} mit.",
		"{Prénom} a participé à l'offre {Modules} {Durée}.",
		"{Nome} ha partecipato all'offerta {Moduli} {Durata}.",
		"{First name} took part in the offering {Modules} {Duration}.",
	}
	textSelf = texts{
		"{Vorname} arbeitete an eigenen Modulen: {Module}.",
		"{Prénom} a travaillé à ses propres modules : {Modules}.",
		"{Nome} ha lavorato a moduli propri: {Moduli}.",
		"{First name} worked on modules of {her/his/their} own: {Modules}.",
	}
	textExampleOne = texts{"Bruchrechnen", "Fractions", "Frazioni", "Fractions"}
	textExampleTwo = texts{"Geometrie", "Géométrie", "Geometria", "Geometry"}
)

// The texts of the starting templates, in the order de-CH, fr-CH, it-CH, en (YEAR-REPORT §8).
var (
	textOpening = texts{
		"{Vorname} {Name} kam am {Eintrittsdatum} an unsere Schule ({Schule}).",
		"{Prénom} {Nom} fréquente notre école ({École}) depuis le {Date d'entrée}.",
		"{Nome} {Cognome} frequenta la nostra scuola ({Scuola}) dal {Data d'entrata}.",
		"{First name} {Last name} has been at our school ({School}) since {Start date}.",
	}
	textIntroduction = texts{
		"{Anrede} {Vorname} {Name} wurde am {Geburtsdatum} geboren und ist seit {Eintritt Monat Jahr} an unserer Schule.",
		"{Civilité} {Prénom} {Nom}, {née/né/né·e} le {Date de naissance}, fréquente notre école depuis {Mois d'entrée}.",
		"{Titolo} {Nome} {Cognome}, {nata/nato/nato·a} il {Data di nascita}, frequenta la nostra scuola da {Mese d'entrata}.",
		"{Title} {First name} {Last name} was born on {Date of birth} and has been at our school since {Start month}.",
	}
	textInterest1 = texts{
		"war an fast allen Themen sehr interessiert und arbeitete aus eigenem Antrieb.",
		"a montré un grand intérêt pour presque tous les thèmes et a travaillé de sa propre initiative.",
		"ha mostrato grande interesse per quasi tutti i temi e ha lavorato di propria iniziativa.",
		"was very interested in almost all topics and worked without being asked.",
	}
	textInterest2 = texts{
		"war an vielen Themen interessiert und arbeitete gerne mit.",
		"a montré de l'intérêt pour beaucoup de thèmes et a participé volontiers.",
		"ha mostrato interesse per molti temi e ha partecipato volentieri.",
		"was interested in many topics and joined in gladly.",
	}
	textInterest3 = texts{
		"war an einzelnen Themen interessiert und arbeitete mit, wenn wir {sie/ihn/Vorname} dazu ermunterten.",
		"a montré de l'intérêt pour certains thèmes et a participé après avoir été {encouragée/encouragé/encouragé·e}.",
		"ha mostrato interesse per alcuni temi e ha partecipato quando {l'abbiamo incoraggiata/l'abbiamo incoraggiato/abbiamo incoraggiato Nome}.",
		"was interested in some topics and joined in when we encouraged {her/him/them}.",
	}
	textGoals1 = texts{
		"setzte sich eigene Ziele und erreichte sie meistens ohne Hilfe.",
		"a choisi ses propres objectifs et les a atteints le plus souvent sans aide.",
		"ha scelto i propri obiettivi e li ha raggiunti quasi sempre senza aiuto.",
		"set {her/his/their} own goals and mostly reached them without help.",
	}
	textGoals2 = texts{
		"setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.",
		"a choisi des objectifs avec nous et y a travaillé de manière autonome.",
		"ha scelto gli obiettivi insieme a noi e ci ha lavorato in modo autonomo.",
		"set goals together with us and worked on them independently.",
	}
	textGoals3 = texts{
		"brauchte beim Setzen und beim Erreichen der Ziele unsere Begleitung.",
		"a eu besoin de notre accompagnement pour choisir et atteindre ses objectifs.",
		"ha avuto bisogno del nostro sostegno per scegliere e raggiungere gli obiettivi.",
		"needed our support to set and to reach goals.",
	}
	textUnderstanding1 = texts{
		"verstand Neues schnell und konnte es anderen erklären.",
		"a vite compris les nouveautés et a su les expliquer aux autres.",
		"ha capito in fretta le cose nuove e ha saputo spiegarle agli altri.",
		"understood new things quickly and could explain them to others.",
	}
	textUnderstanding2 = texts{
		"verstand Neues gut, wenn genug Zeit zum Üben blieb.",
		"a bien compris les nouveautés quand il restait assez de temps pour pratiquer.",
		"ha capito bene le cose nuove quando c'era abbastanza tempo per esercitarsi.",
		"understood new things well when there was enough time to practise.",
	}
	textUnderstanding3 = texts{
		"verstand Neues besser, wenn wir es Schritt für Schritt zusammen anschauten.",
		"a mieux compris les nouveautés quand nous les avons regardées ensemble, pas à pas.",
		"ha capito meglio le cose nuove quando le abbiamo guardate insieme, passo dopo passo.",
		"understood new things better when we looked at them together, step by step.",
	}
	textPractice1 = texts{
		"übte regelmässig und wählte dafür passendes Material.",
		"a pratiqué régulièrement et a choisi un matériel adapté.",
		"ha fatto esercizio regolarmente e ha scelto materiale adatto.",
		"practised regularly and chose suitable material.",
	}
	textPractice2 = texts{
		"übte am liebsten mit Spielen und zusammen mit anderen.",
		"a aimé apprendre par le jeu et avec les autres.",
		"ha imparato volentieri giocando e insieme agli altri.",
		"liked best to practise with games and together with others.",
	}
	textPractice3 = texts{
		"übte, wenn wir die Zeit dafür gemeinsam planten.",
		"a pratiqué quand nous avons planifié ce temps ensemble.",
		"ha fatto esercizio quando abbiamo pianificato insieme il tempo.",
		"practised when we planned the time for it together.",
	}
	textPlanning1 = texts{
		"plante {ihre/seine/die} Woche selbst und hielt sich an den Plan.",
		"a planifié sa semaine et a suivi son plan.",
		"ha pianificato la settimana e ha seguito il piano.",
		"planned {her/his/the} week alone and kept to the plan.",
	}
	textPlanning2 = texts{
		"plante {ihre/seine/die} Woche mit uns und passte den Plan unterwegs an.",
		"a planifié sa semaine avec nous et a adapté le plan en cours de route.",
		"ha pianificato la settimana con noi e ha adattato il piano strada facendo.",
		"planned {her/his/the} week with us and adapted the plan along the way.",
	}
	textPlanning3 = texts{
		"besuchte auch Module einer anderen Stufe.",
		"a aussi suivi des modules d'un autre niveau.",
		"ha frequentato anche moduli di un altro livello.",
		"also attended modules of another level.",
	}
	textDailyLife = texts{
		"Auch neben den Modulen lernte {Vorname} viel: beim Spielen, beim Werken, draussen und im Zusammensein mit anderen Kindern.",
		"{Prénom} a aussi beaucoup appris en dehors des modules : en jouant, en bricolant, dehors et au contact des autres enfants.",
		"{Nome} ha imparato molto anche fuori dai moduli: giocando, costruendo, all'aperto e stando con gli altri.",
		"{First name} also learned a lot outside the modules: playing, making things, outdoors and in the company of other children.",
	}
	textClosing = texts{
		"Wir haben {Vorname} gerne durch dieses Schuljahr begleitet.",
		"Nous avons eu plaisir à accompagner {Prénom} durant cette année scolaire.",
		"Abbiamo accompagnato con piacere {Nome} in quest'anno scolastico.",
		"We enjoyed accompanying {First name} through this school year.",
	}
	textGuide = texts{
		"Schreibe in der Vergangenheit, in ganzen Sätzen und so, dass das Kind den Bericht selbst lesen kann. Beschreibe, was du gesehen hast, statt zu werten. Keine Gesundheitsangaben und keine Namen anderer Kinder.",
		"Écris au passé, en phrases complètes et de façon que l'enfant puisse lire le rapport. Décris ce que tu as vu au lieu de juger. Pas de données de santé ni de noms d'autres enfants.",
		"Scrivi al passato, con frasi complete e in modo che l'alunno possa leggere il rapporto. Descrivi quello che hai visto invece di giudicare. Niente dati sulla salute e niente nomi di altri alunni.",
		"Write in the past tense, in full sentences and so that the child can read the report. Describe what you saw instead of judging. No health details and no names of other children.",
	}
)
