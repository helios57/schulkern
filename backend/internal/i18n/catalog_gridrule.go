package i18n

// The texts of the notice that the school's rule shows the offerings of a grid to a grade (slice 2D.17;
// REQ-CUST-ACAD-043) and the names of the grades in it. The notice of the end of a rule reuses NoticeUnlockRemoved.
const (
	// NoticeGridRule takes {student}, {grid} and {grade}; NoticeGridRuleOwn is the same for the student herself.
	NoticeGridRule    Key = "notice.grid_rule"
	NoticeGridRuleOwn Key = "notice.grid_rule_own"
	// The grades as the phrase after "für": with the article, the school's own label as GradeOwn ({label}); GradePrimary and
	// GradeOS take {n}.
	GradeOwn          Key = "grade.own"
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
		NoticeGridRule:    "Für {student} sind jetzt auch die Angebote von «{grid}» sichtbar (Regel der Schule für {grade}).",
		NoticeGridRuleOwn: "Für dich sind jetzt auch die Angebote von «{grid}» sichtbar (Regel der Schule für {grade}).",
		GradeOwn:          "die Klassenstufe «{label}»", GradePlaygroup: "die Spielgruppe", GradeKindergarten: "den Kindergarten", GradePrimary: "die {n}. Klasse", GradeOS: "die OS {n}", GradeTenth: "das 10. Schuljahr",
	},
	FrCH: {
		NoticeGridRule:    "Pour {student}, les offres de «{grid}» sont maintenant aussi visibles (règle de l'école pour {grade}).",
		NoticeGridRuleOwn: "Pour toi, les offres de «{grid}» sont maintenant aussi visibles (règle de l'école pour {grade}).",
		GradeOwn:          "le degré «{label}»", GradePlaygroup: "le groupe de jeu", GradeKindergarten: "l'école enfantine", GradePrimary: "la {n}e classe", GradeOS: "le CO {n}", GradeTenth: "la 10e année",
	},
	ItCH: {
		NoticeGridRule:    "Per {student} ora sono visibili anche le offerte di «{grid}» (regola della scuola per {grade}).",
		NoticeGridRuleOwn: "Per te ora sono visibili anche le offerte di «{grid}» (regola della scuola per {grade}).",
		GradeOwn:          "il grado «{label}»", GradePlaygroup: "il gruppo di gioco", GradeKindergarten: "la scuola dell'infanzia", GradePrimary: "la {n}a classe", GradeOS: "la SM {n}", GradeTenth: "il 10° anno",
	},
	En: {
		NoticeGridRule:    "The offerings of «{grid}» are now also visible for {student} (the school's rule for {grade}).",
		NoticeGridRuleOwn: "The offerings of «{grid}» are now also visible for you (the school's rule for {grade}).",
		GradeOwn:          "grade «{label}»", GradePlaygroup: "playgroup", GradeKindergarten: "kindergarten", GradePrimary: "grade {n}", GradeOS: "OS {n}", GradeTenth: "year 10 (voluntary)",
	},
}
