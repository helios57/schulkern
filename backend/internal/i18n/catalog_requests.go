package i18n

// The texts of the requests to the owners of soft rules (slice 2D.4; ADR-23, UJ-15.E2, UJ-16.S24, UJ-17.S45, S46).
const (
	// NoticeTopicRequest is the topic of the neutral email of the notice of a request or of a decision on a request for a place.
	NoticeTopicRequest Key = "notice.topic.request"
	// NoticeWithdrawRequested is told to the owners: {requester} asks to remove {student} from {module} after the window.
	NoticeWithdrawRequested Key = "notice.withdraw_requested"
	// NoticeWithdrawRequestedSelf is the same when the student asks herself: {student} and {module}.
	NoticeWithdrawRequestedSelf Key = "notice.withdraw_requested_self"
	// NoticeCapacityRequested is told to the offering's teachers: {requester} asks to enrol {student} although {module} is
	// full, with {reason}.
	NoticeCapacityRequested Key = "notice.capacity_requested"
	// The decisions, told to the requester: {decider}, {student}, {module} and {reason}.
	NoticeWithdrawApproved Key = "notice.withdraw_approved"
	NoticeWithdrawDeclined Key = "notice.withdraw_declined"
	NoticeCapacityApproved Key = "notice.capacity_approved"
	NoticeCapacityDeclined Key = "notice.capacity_declined"
	// NoticePlanRemovedOwn and NoticePlanRemoved are told when a request to remove an enrolment after the window was approved or
	// the owner removed it herself, to the student ("Own"), her guardians, her coach and the offering's teachers: {actor},
	// {student}, {module} and {reason}.
	NoticePlanRemovedOwn Key = "notice.plan_removed_own"
	NoticePlanRemoved    Key = "notice.plan_removed"
)

func init() {
	for locale, texts := range requestCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var requestCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicRequest:          "Anfrage",
		NoticeWithdrawRequested:     "{requester} bittet darum, {student} nach Fensterschluss aus «{module}» abzumelden.",
		NoticeWithdrawRequestedSelf: "{student} bittet darum, nach Fensterschluss aus «{module}» abgemeldet zu werden.",
		NoticeCapacityRequested:     "{requester} bittet darum, {student} in «{module}» einzuschreiben, obwohl das Angebot voll ist: «{reason}»",
		NoticeWithdrawApproved:      "{decider} hat deine Anfrage angenommen: {student} ist aus «{module}» abgemeldet. Begründung: «{reason}»",
		NoticeWithdrawDeclined:      "{decider} hat deine Anfrage zurückgewiesen, {student} aus «{module}» abzumelden. Begründung: «{reason}»",
		NoticeCapacityApproved:      "{decider} hat deine Anfrage angenommen: {student} ist in «{module}» eingeschrieben. Begründung: «{reason}»",
		NoticeCapacityDeclined:      "{decider} hat deine Anfrage zurückgewiesen, {student} in «{module}» einzuschreiben. Begründung: «{reason}»",
		NoticePlanRemovedOwn:        "{actor} hat dich aus «{module}» abgemeldet. Begründung: «{reason}»",
		NoticePlanRemoved:           "{actor} hat {student} aus «{module}» abgemeldet. Begründung: «{reason}»",
	},
	FrCH: {
		NoticeTopicRequest:          "Demande",
		NoticeWithdrawRequested:     "{requester} demande de désinscrire {student} de « {module} » après la clôture de la période d'inscription.",
		NoticeWithdrawRequestedSelf: "{student} demande à être désinscrit·e de « {module} » après la clôture de la période d'inscription.",
		NoticeCapacityRequested:     "{requester} demande d'inscrire {student} à « {module} » bien que l'offre soit complète : « {reason} »",
		NoticeWithdrawApproved:      "{decider} a accepté ta demande : {student} est désinscrit·e de « {module} ». Motif : « {reason} »",
		NoticeWithdrawDeclined:      "{decider} a refusé ta demande de désinscrire {student} de « {module} ». Motif : « {reason} »",
		NoticeCapacityApproved:      "{decider} a accepté ta demande : {student} est inscrit·e à « {module} ». Motif : « {reason} »",
		NoticeCapacityDeclined:      "{decider} a refusé ta demande d'inscrire {student} à « {module} ». Motif : « {reason} »",
		NoticePlanRemovedOwn:        "{actor} t'a désinscrit·e de « {module} ». Motif : « {reason} »",
		NoticePlanRemoved:           "{actor} a désinscrit {student} de « {module} ». Motif : « {reason} »",
	},
	ItCH: {
		NoticeTopicRequest:          "Richiesta",
		NoticeWithdrawRequested:     "{requester} chiede di cancellare {student} da «{module}» dopo la chiusura del periodo di iscrizione.",
		NoticeWithdrawRequestedSelf: "{student} chiede di essere cancellato/a da «{module}» dopo la chiusura del periodo di iscrizione.",
		NoticeCapacityRequested:     "{requester} chiede di iscrivere {student} a «{module}» anche se l'offerta è al completo: «{reason}»",
		NoticeWithdrawApproved:      "{decider} ha accettato la tua richiesta: {student} è cancellato/a da «{module}». Motivo: «{reason}»",
		NoticeWithdrawDeclined:      "{decider} ha respinto la tua richiesta di cancellare {student} da «{module}». Motivo: «{reason}»",
		NoticeCapacityApproved:      "{decider} ha accettato la tua richiesta: {student} è iscritto/a a «{module}». Motivo: «{reason}»",
		NoticeCapacityDeclined:      "{decider} ha respinto la tua richiesta di iscrivere {student} a «{module}». Motivo: «{reason}»",
		NoticePlanRemovedOwn:        "{actor} ti ha cancellato/a da «{module}». Motivo: «{reason}»",
		NoticePlanRemoved:           "{actor} ha cancellato {student} da «{module}». Motivo: «{reason}»",
	},
	En: {
		NoticeTopicRequest:          "Request",
		NoticeWithdrawRequested:     "{requester} asks to remove {student} from “{module}” after the enrolment window.",
		NoticeWithdrawRequestedSelf: "{student} asks to be removed from “{module}” after the enrolment window.",
		NoticeCapacityRequested:     "{requester} asks to enrol {student} in “{module}” although it is full: “{reason}”",
		NoticeWithdrawApproved:      "{decider} approved your request: {student} is removed from “{module}”. Reason: “{reason}”",
		NoticeWithdrawDeclined:      "{decider} declined your request to remove {student} from “{module}”. Reason: “{reason}”",
		NoticeCapacityApproved:      "{decider} approved your request: {student} is enrolled in “{module}”. Reason: “{reason}”",
		NoticeCapacityDeclined:      "{decider} declined your request to enrol {student} in “{module}”. Reason: “{reason}”",
		NoticePlanRemovedOwn:        "{actor} removed you from “{module}”. Reason: “{reason}”",
		NoticePlanRemoved:           "{actor} removed {student} from “{module}”. Reason: “{reason}”",
	},
}
