package i18n

// The texts of the requests to the owners of soft rules and of a removal after the window (ADR-23, UJ-15.E2).
const (
	// NoticeTopicRequest is the topic of the neutral email of the notice of a request or of its decision.
	NoticeTopicRequest Key = "notice.topic.request"
	// NoticePlanRemovedOwn and NoticePlanRemoved are told when the coach or the school admin removed an enrolment after the window,
	// to the student ("Own"), her guardians, her coach and the offering's teachers: {actor},
	// {student}, {module} and {reason}.
	NoticePlanRemovedOwn Key = "notice.plan_removed_own"
	NoticePlanRemoved    Key = "notice.plan_removed"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func requestCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicRequest:   "Anfrage",
			NoticePlanRemovedOwn: "{actor} hat dich aus «{module}» abgemeldet. Begründung: «{reason}»",
			NoticePlanRemoved:    "{actor} hat {student} aus «{module}» abgemeldet. Begründung: «{reason}»",
		},
		FrCH: {
			NoticeTopicRequest:   "Demande",
			NoticePlanRemovedOwn: "{actor} t'a désinscrit·e de « {module} ». Motif : « {reason} »",
			NoticePlanRemoved:    "{actor} a désinscrit {student} de « {module} ». Motif : « {reason} »",
		},
		ItCH: {
			NoticeTopicRequest:   "Richiesta",
			NoticePlanRemovedOwn: "{actor} ti ha cancellato/a da «{module}». Motivo: «{reason}»",
			NoticePlanRemoved:    "{actor} ha cancellato {student} da «{module}». Motivo: «{reason}»",
		},
		En: {
			NoticeTopicRequest:   "Request",
			NoticePlanRemovedOwn: "{actor} removed you from “{module}”. Reason: “{reason}”",
			NoticePlanRemoved:    "{actor} removed {student} from “{module}”. Reason: “{reason}”",
		},
	}
}
