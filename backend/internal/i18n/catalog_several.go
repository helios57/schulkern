package i18n

// The texts of several students enrolled at once and of the request to cancel an offering (slice 2D.5; UJ-17.S57, S66, UJ-14.E4).
const (
	// NoticeStaffBehalfClashOwn and NoticeStaffBehalfClash tell a student enrolled by staff in a module whose time overlaps another
	// one she holds: {actor}, {student}, {module} and {other}.
	NoticeStaffBehalfClashOwn Key = "notice.staff_behalf_clash_own"
	NoticeStaffBehalfClash    Key = "notice.staff_behalf_clash"
	// NoticeStaffEnrolments is told once to a teacher of the offering for a whole run: {actor}, {students} and {module}.
	NoticeStaffEnrolments Key = "notice.staff_enrolments"
	// NoticeStaffEnrolmentsWait is the same with the entries that wait for the teacher's decision: {waiting} (slice 2D.20).
	NoticeStaffEnrolmentsWait Key = "notice.staff_enrolments_wait"
	// NoticeStaffEnrolmentsRequested is the sentence about the students a class teacher asked a place for before the draw: {actor},
	// {requested} and {module} (slice 2D.20).
	NoticeStaffEnrolmentsRequested Key = "notice.staff_enrolments_requested"
	// NoticeCancelRequested is told to the school admin: {requester} asks to cancel {module} with {reason}; the decisions are
	// told to the requester: {decider}, {module} and {reason}.
	NoticeCancelRequested Key = "notice.cancel_requested"
	NoticeCancelApproved  Key = "notice.cancel_approved"
	NoticeCancelDeclined  Key = "notice.cancel_declined"
)

func init() {
	for locale, texts := range severalCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var severalCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeStaffBehalfClashOwn:      "{actor} hat dich in «{module}» eingeschrieben. Die Zeit überschneidet sich mit «{other}».",
		NoticeStaffBehalfClash:         "{actor} hat {student} in «{module}» eingeschrieben. Die Zeit überschneidet sich mit «{other}».",
		NoticeStaffEnrolments:          "{actor} hat {students} in «{module}» eingeschrieben.",
		NoticeStaffEnrolmentsWait:      "{actor} hat {students} in «{module}» eingeschrieben. Die Einschreibung von {waiting} wartet auf Entscheid.",
		NoticeStaffEnrolmentsRequested: "{actor} hat für {requested} einen Platz in «{module}» angefragt. Die Ziehung entscheidet.",
		NoticeCancelRequested:          "{requester} bittet darum, «{module}» abzusagen: «{reason}»",
		NoticeCancelApproved:           "{decider} hat deine Anfrage angenommen: «{module}» ist abgesagt. Begründung: «{reason}»",
		NoticeCancelDeclined:           "{decider} hat deine Anfrage zurückgewiesen, «{module}» abzusagen. Begründung: «{reason}»",
	},
	FrCH: {
		NoticeStaffBehalfClashOwn:      "{actor} t'a inscrit à « {module} ». L'horaire chevauche « {other} ».",
		NoticeStaffBehalfClash:         "{actor} a inscrit {student} à « {module} ». L'horaire chevauche « {other} ».",
		NoticeStaffEnrolments:          "{actor} a inscrit {students} à « {module} ».",
		NoticeStaffEnrolmentsWait:      "{actor} a inscrit {students} à « {module} ». L'inscription de {waiting} attend une décision.",
		NoticeStaffEnrolmentsRequested: "{actor} a demandé une place à « {module} » pour {requested}. Le tirage décide.",
		NoticeCancelRequested:          "{requester} demande d'annuler « {module} » : « {reason} »",
		NoticeCancelApproved:           "{decider} a accepté ta demande : « {module} » est annulé. Motif : « {reason} »",
		NoticeCancelDeclined:           "{decider} a refusé ta demande d'annuler « {module} ». Motif : « {reason} »",
	},
	ItCH: {
		NoticeStaffBehalfClashOwn:      "{actor} ti ha iscritto a «{module}». L'orario si sovrappone a «{other}».",
		NoticeStaffBehalfClash:         "{actor} ha iscritto {student} a «{module}». L'orario si sovrappone a «{other}».",
		NoticeStaffEnrolments:          "{actor} ha iscritto {students} a «{module}».",
		NoticeStaffEnrolmentsWait:      "{actor} ha iscritto {students} a «{module}». L'iscrizione di {waiting} attende una decisione.",
		NoticeStaffEnrolmentsRequested: "{actor} ha richiesto un posto in «{module}» per {requested}. Decide il sorteggio.",
		NoticeCancelRequested:          "{requester} chiede di annullare «{module}»: «{reason}»",
		NoticeCancelApproved:           "{decider} ha accettato la tua richiesta: «{module}» è annullato. Motivo: «{reason}»",
		NoticeCancelDeclined:           "{decider} ha respinto la tua richiesta di annullare «{module}». Motivo: «{reason}»",
	},
	En: {
		NoticeStaffBehalfClashOwn:      "{actor} enrolled you in “{module}”. The time overlaps “{other}”.",
		NoticeStaffBehalfClash:         "{actor} enrolled {student} in “{module}”. The time overlaps “{other}”.",
		NoticeStaffEnrolments:          "{actor} enrolled {students} in “{module}”.",
		NoticeStaffEnrolmentsWait:      "{actor} enrolled {students} in “{module}”. The enrolment of {waiting} waits for a decision.",
		NoticeStaffEnrolmentsRequested: "{actor} asked for a place in “{module}” for {requested}. The draw decides.",
		NoticeCancelRequested:          "{requester} asks to cancel “{module}”: “{reason}”",
		NoticeCancelApproved:           "{decider} accepted your request: “{module}” is cancelled. Reason: “{reason}”",
		NoticeCancelDeclined:           "{decider} declined your request to cancel “{module}”. Reason: “{reason}”",
	},
}
