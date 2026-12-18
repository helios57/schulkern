package i18n

// The texts of the individual learning goals (slice 2F.5; REQ-CUST-ACAD-031; UJ-16.S28, E18, E19).
const (
	// NoticeTopicGoals is the topic of the neutral email of the notices of the learning goals.
	NoticeTopicGoals Key = "notice.topic.goals"
	// NoticeGoalsSetOwn takes {by} and {module}; NoticeGoalsSetOther also {whose} (the student's name in the possessive).
	NoticeGoalsSetOwn   Key = "notice.goals_set_own"
	NoticeGoalsSetOther Key = "notice.goals_set_other"
	// NoticeGoalsResetOwn and NoticeGoalsResetOther take the same.
	NoticeGoalsResetOwn   Key = "notice.goals_reset_own"
	NoticeGoalsResetOther Key = "notice.goals_reset_other"
)

func init() {
	for locale, texts := range goalsCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var goalsCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicGoals:      "Lernziele",
		NoticeGoalsSetOwn:     "{by} hat deine Lernziele in «{module}» angepasst.",
		NoticeGoalsSetOther:   "{by} hat {whose} Lernziele in «{module}» angepasst.",
		NoticeGoalsResetOwn:   "{by} hat deine Lernziele in «{module}» auf die Modulziele zurückgesetzt.",
		NoticeGoalsResetOther: "{by} hat {whose} Lernziele in «{module}» auf die Modulziele zurückgesetzt.",
	},
	FrCH: {
		NoticeTopicGoals:      "Objectifs d'apprentissage",
		NoticeGoalsSetOwn:     "{by} a adapté tes objectifs d'apprentissage dans « {module} ».",
		NoticeGoalsSetOther:   "{by} a adapté les objectifs d'apprentissage de l'élève {whose} dans « {module} ».",
		NoticeGoalsResetOwn:   "{by} a rétabli les objectifs du module pour toi dans « {module} ».",
		NoticeGoalsResetOther: "{by} a rétabli les objectifs du module pour {whose} dans « {module} ».",
	},
	ItCH: {
		NoticeTopicGoals:      "Obiettivi di apprendimento",
		NoticeGoalsSetOwn:     "{by} ha adattato i tuoi obiettivi di apprendimento in «{module}».",
		NoticeGoalsSetOther:   "{by} ha adattato gli obiettivi di apprendimento di {whose} in «{module}».",
		NoticeGoalsResetOwn:   "{by} ha ripristinato per te gli obiettivi del modulo in «{module}».",
		NoticeGoalsResetOther: "{by} ha ripristinato gli obiettivi del modulo per {whose} in «{module}».",
	},
	En: {
		NoticeTopicGoals:      "Learning goals",
		NoticeGoalsSetOwn:     "{by} adjusted your learning goals in “{module}”.",
		NoticeGoalsSetOther:   "{by} adjusted {whose} learning goals in “{module}”.",
		NoticeGoalsResetOwn:   "{by} reset your learning goals in “{module}” to the module's goals.",
		NoticeGoalsResetOther: "{by} reset {whose} learning goals in “{module}” to the module's goals.",
	},
}
