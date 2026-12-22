package i18n

// The notices of a staff member's exit with the handover to a successor (slice 5C.3).
const (
	// NoticeTopicExit takes {name}, the leaver; NoticeTopicExitOwn is hers; NoticeTopicHandover takes {name}.
	NoticeTopicExit     Key = "notice.topic.exit"
	NoticeTopicExitOwn  Key = "notice.topic.exit_own"
	NoticeTopicHandover Key = "notice.topic.handover"
	// NoticeTopicExitMail is the topic of the neutral email of all of them: it names nobody.
	NoticeTopicExitMail Key = "notice.topic.exit_mail"
	// The leaver reads: planned {day} with {successor}, changed {before} → {day}, lifted, and that she stays because she is
	// the only school admin.
	NoticeExitOwnPlanned Key = "notice.exit_own_planned"
	NoticeExitOwnChanged Key = "notice.exit_own_changed"
	NoticeExitOwnLifted  Key = "notice.exit_own_lifted"
	NoticeExitOnlyAdmin  Key = "notice.exit_only_admin"
	// The successor reads: planned {day}, changed {before} → {day}, lifted.
	NoticeExitPlanned Key = "notice.exit_planned"
	NoticeExitChanged Key = "notice.exit_changed"
	NoticeExitLifted  Key = "notice.exit_lifted"
	// NoticeExitReplaced: a former successor reads that {successor} takes over.
	NoticeExitReplaced Key = "notice.exit_replaced"
	// NoticeHandover takes {items}, a list of the parts below with {n}; NoticeHandoverNothing without any.
	NoticeHandover        Key = "notice.handover"
	NoticeHandoverNothing Key = "notice.handover_nothing"
	NoticeHandoverAnd     Key = "notice.handover_and"
	NoticePartClass       Key = "notice.part.class"
	NoticePartClasses     Key = "notice.part.classes"
	NoticePartCoachee     Key = "notice.part.coachee"
	NoticePartCoachees    Key = "notice.part.coachees"
	NoticePartDeputy      Key = "notice.part.deputy"
	NoticePartDeputies    Key = "notice.part.deputies"
	NoticePartOffering    Key = "notice.part.offering"
	NoticePartOfferings   Key = "notice.part.offerings"
	NoticePartModule      Key = "notice.part.module"
	NoticePartModules     Key = "notice.part.modules"
	// NoticeCoachLeaves stands with a coach change on an exit: {before} leaves, {after} takes over.
	NoticeCoachLeaves Key = "notice.coach_leaves"
)

func init() {
	for locale, texts := range exitCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var exitCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicExit:       "Austritt von {name}",
		NoticeTopicExitOwn:    "Dein Austritt",
		NoticeTopicHandover:   "Übergabe von {name}",
		NoticeTopicExitMail:   "Austritt und Übergabe",
		NoticeExitOwnPlanned:  "Geplant auf {day}, 23:59. {successor} übernimmt deine Aufgaben",
		NoticeExitOwnChanged:  "Geplant auf {before} → {day}, 23:59. {successor} übernimmt deine Aufgaben",
		NoticeExitOwnLifted:   "Geplant auf {before} → aufgehoben",
		NoticeExitOnlyAdmin:   "Verschoben auf {day}: Du bist die einzige Person mit der Rolle Schuladministration. Gib die Rolle zuerst jemand anderem",
		NoticeExitPlanned:     "Geplant auf {day}. Du bist die Nachfolge",
		NoticeExitChanged:     "Geplant auf {before} → {day}. Du bist die Nachfolge",
		NoticeExitLifted:      "Geplant auf {before} → aufgehoben. Du übernimmst nichts",
		NoticeExitReplaced:    "Die Nachfolge übernimmt jetzt {successor}, nicht mehr du",
		NoticeHandover:        "Du übernimmst {items}",
		NoticeHandoverNothing: "Du bist die Nachfolge. Es war nichts zu übergeben",
		NoticeHandoverAnd:     " und ",
		NoticePartClass:       "{n} Klassenleitung",
		NoticePartClasses:     "{n} Klassenleitungen",
		NoticePartCoachee:     "{n} Coachee",
		NoticePartCoachees:    "{n} Coachees",
		NoticePartDeputy:      "{n} Stellvertretung",
		NoticePartDeputies:    "{n} Stellvertretungen",
		NoticePartOffering:    "{n} Angebot",
		NoticePartOfferings:   "{n} Angebote",
		NoticePartModule:      "{n} Modul",
		NoticePartModules:     "{n} Module",
		NoticeCoachLeaves:     "{before} verlässt die Schule. {after} übernimmt.",
	},
	FrCH: {
		NoticeTopicExit:       "Départ de {name}",
		NoticeTopicExitOwn:    "Ton départ",
		NoticeTopicHandover:   "Reprise de {name}",
		NoticeTopicExitMail:   "Départ et reprise",
		NoticeExitOwnPlanned:  "Prévu le {day}, 23:59. {successor} reprend tes tâches",
		NoticeExitOwnChanged:  "Prévu le {before} → {day}, 23:59. {successor} reprend tes tâches",
		NoticeExitOwnLifted:   "Prévu le {before} → annulé",
		NoticeExitOnlyAdmin:   "Reporté au {day} : tu es la seule personne avec le rôle d’administration de l’école. Donne d’abord ce rôle à quelqu’un d’autre",
		NoticeExitPlanned:     "Prévu le {day}. Tu prends la relève",
		NoticeExitChanged:     "Prévu le {before} → {day}. Tu prends la relève",
		NoticeExitLifted:      "Prévu le {before} → annulé. Tu ne reprends rien",
		NoticeExitReplaced:    "C’est maintenant {successor} qui prend la relève, plus toi",
		NoticeHandover:        "Tu reprends {items}",
		NoticeHandoverNothing: "Tu prends la relève. Il n’y avait rien à transmettre",
		NoticeHandoverAnd:     " et ",
		NoticePartClass:       "{n} classe",
		NoticePartClasses:     "{n} classes",
		NoticePartCoachee:     "{n} élève en coaching",
		NoticePartCoachees:    "{n} élèves en coaching",
		NoticePartDeputy:      "{n} remplacement",
		NoticePartDeputies:    "{n} remplacements",
		NoticePartOffering:    "{n} offre",
		NoticePartOfferings:   "{n} offres",
		NoticePartModule:      "{n} module",
		NoticePartModules:     "{n} modules",
		NoticeCoachLeaves:     "{before} quitte l’école. {after} prend la relève.",
	},
	ItCH: {
		NoticeTopicExit:       "Partenza di {name}",
		NoticeTopicExitOwn:    "La tua partenza",
		NoticeTopicHandover:   "Passaggio da {name}",
		NoticeTopicExitMail:   "Partenza e passaggio di consegne",
		NoticeExitOwnPlanned:  "Prevista il {day}, 23:59. {successor} assume i tuoi compiti",
		NoticeExitOwnChanged:  "Prevista il {before} → {day}, 23:59. {successor} assume i tuoi compiti",
		NoticeExitOwnLifted:   "Prevista il {before} → annullata",
		NoticeExitOnlyAdmin:   "Rinviata al {day}: sei l’unica persona con il ruolo di amministrazione della scuola. Assegna prima il ruolo a qualcun altro",
		NoticeExitPlanned:     "Prevista il {day}. Subentri tu",
		NoticeExitChanged:     "Prevista il {before} → {day}. Subentri tu",
		NoticeExitLifted:      "Prevista il {before} → annullata. Non assumi nulla",
		NoticeExitReplaced:    "Ora subentra {successor}, non più tu",
		NoticeHandover:        "Assumi {items}",
		NoticeHandoverNothing: "Subentri tu. Non c’era nulla da consegnare",
		NoticeHandoverAnd:     " e ",
		NoticePartClass:       "{n} classe",
		NoticePartClasses:     "{n} classi",
		NoticePartCoachee:     "{n} allievo in coaching",
		NoticePartCoachees:    "{n} allievi in coaching",
		NoticePartDeputy:      "{n} supplenza",
		NoticePartDeputies:    "{n} supplenze",
		NoticePartOffering:    "{n} offerta",
		NoticePartOfferings:   "{n} offerte",
		NoticePartModule:      "{n} modulo",
		NoticePartModules:     "{n} moduli",
		NoticeCoachLeaves:     "{before} lascia la scuola. Subentra {after}.",
	},
	En: {
		NoticeTopicExit:       "{name} leaves",
		NoticeTopicExitOwn:    "Your exit",
		NoticeTopicHandover:   "Handover from {name}",
		NoticeTopicExitMail:   "Exit and handover",
		NoticeExitOwnPlanned:  "Planned for {day}, 23:59. {successor} takes over your tasks",
		NoticeExitOwnChanged:  "Planned for {before} → {day}, 23:59. {successor} takes over your tasks",
		NoticeExitOwnLifted:   "Planned for {before} → lifted",
		NoticeExitOnlyAdmin:   "Moved to {day}: you are the only person with the school administration role. Give the role to somebody else first",
		NoticeExitPlanned:     "Planned for {day}. You are the successor",
		NoticeExitChanged:     "Planned for {before} → {day}. You are the successor",
		NoticeExitLifted:      "Planned for {before} → lifted. You take over nothing",
		NoticeExitReplaced:    "{successor} is the successor now, not you any more",
		NoticeHandover:        "You take over {items}",
		NoticeHandoverNothing: "You are the successor. There was nothing to hand over",
		NoticeHandoverAnd:     " and ",
		NoticePartClass:       "{n} class to lead",
		NoticePartClasses:     "{n} classes to lead",
		NoticePartCoachee:     "{n} coachee",
		NoticePartCoachees:    "{n} coachees",
		NoticePartDeputy:      "{n} deputy period",
		NoticePartDeputies:    "{n} deputy periods",
		NoticePartOffering:    "{n} offering",
		NoticePartOfferings:   "{n} offerings",
		NoticePartModule:      "{n} module",
		NoticePartModules:     "{n} modules",
		NoticeCoachLeaves:     "{before} leaves the school. {after} takes over.",
	},
}
