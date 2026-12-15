package i18n

// The texts of the notice that the school's rule shows the offerings of a grid to a grade (slice 2D.17;
// REQ-CUST-ACAD-043) and the names of the grades in it. The notice of the end of a rule reuses NoticeUnlockRemoved.
const (
	// NoticeGridRule takes {student}, {grid} and {grade}; NoticeGridRuleOwn is the same for the student herself.
	NoticeGridRule    Key = "notice.grid_rule"
	NoticeGridRuleOwn Key = "notice.grid_rule_own"
	// The built-in names of the grades: GradePrimary and GradeOS take {n}.
	GradePlaygroup    Key = "grade.playgroup"
	GradeKindergarten Key = "grade.kindergarten"
	GradePrimary      Key = "grade.primary"
	GradeOS           Key = "grade.os"
	GradeTenth        Key = "grade.tenth"
)

func init() {
	for locale, texts := range gridRuleCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var gridRuleCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeGridRule:    "Für {student} sind jetzt auch die Angebote von «{grid}» sichtbar (Regel der Schule für die {grade}).",
		NoticeGridRuleOwn: "Für dich sind jetzt auch die Angebote von «{grid}» sichtbar (Regel der Schule für die {grade}).",
		GradePlaygroup:    "Spielgruppe", GradeKindergarten: "Kindergarten", GradePrimary: "{n}. Klasse", GradeOS: "OS {n}", GradeTenth: "10. Schuljahr",
	},
	FrCH: {
		NoticeGridRule:    "Pour {student}, les offres de «{grid}» sont maintenant aussi visibles (règle de l'école pour la {grade}).",
		NoticeGridRuleOwn: "Pour toi, les offres de «{grid}» sont maintenant aussi visibles (règle de l'école pour la {grade}).",
		GradePlaygroup:    "Groupe de jeu", GradeKindergarten: "École enfantine", GradePrimary: "{n}e classe", GradeOS: "CO {n}", GradeTenth: "10e année",
	},
	ItCH: {
		NoticeGridRule:    "Per {student} ora sono visibili anche le offerte di «{grid}» (regola della scuola per la {grade}).",
		NoticeGridRuleOwn: "Per te ora sono visibili anche le offerte di «{grid}» (regola della scuola per la {grade}).",
		GradePlaygroup:    "Gruppo di gioco", GradeKindergarten: "Scuola dell'infanzia", GradePrimary: "{n}a classe", GradeOS: "SM {n}", GradeTenth: "10° anno",
	},
	En: {
		NoticeGridRule:    "The offerings of «{grid}» are now also visible for {student} (the school's rule for {grade}).",
		NoticeGridRuleOwn: "The offerings of «{grid}» are now also visible for you (the school's rule for {grade}).",
		GradePlaygroup:    "Playgroup", GradeKindergarten: "Kindergarten", GradePrimary: "Grade {n}", GradeOS: "OS {n}", GradeTenth: "Year 10 (voluntary)",
	},
}
