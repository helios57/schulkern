package i18n

// The texts of the participant list as A4 PDF (slice 2E.1; REQ-TECH-SYS-009; UJ-16.S10).
const (
	// ExportListTitle takes {title}: the offering with its group.
	ExportListTitle Key = "exports.list.title"
	// ExportListSubtitle takes {module} (the code) and {school}.
	ExportListSubtitle Key = "exports.list.subtitle"
	ExportColName      Key = "exports.col.name"
	ExportColClass     Key = "exports.col.class"
	ExportColCoach     Key = "exports.col.coach"
	ExportColState     Key = "exports.col.state"
	ExportStateConfirm Key = "exports.state.confirmed"
	ExportStateTrial   Key = "exports.state.trial"
	// The facts under the title.
	ExportFactEpoch        Key = "exports.fact.epoch"
	ExportFactTime         Key = "exports.fact.time"
	ExportFactRoom         Key = "exports.fact.room"
	ExportFactTeacher      Key = "exports.fact.teacher"
	ExportFactParticipants Key = "exports.fact.participants"
	// ExportEpoch takes {n} and {first} and {last}; ExportParticipants {n} and, with a maximum, {max}.
	ExportEpoch           Key = "exports.epoch"
	ExportParticipants    Key = "exports.participants"
	ExportParticipantsMax Key = "exports.participants_max"
	ExportNoTime          Key = "exports.no_time"
	ExportNoRoom          Key = "exports.no_room"
	// ExportPrinted takes {date} and {time}; ExportPage {n} and {m}.
	ExportPrinted Key = "exports.printed"
	ExportPage    Key = "exports.page"
	// The short weekday names, Monday to Friday.
	ExportDay1 Key = "exports.day.1"
	ExportDay2 Key = "exports.day.2"
	ExportDay3 Key = "exports.day.3"
	ExportDay4 Key = "exports.day.4"
	ExportDay5 Key = "exports.day.5"
)

func init() {
	for locale, texts := range exportCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var exportCatalogs = map[Locale]map[Key]string{
	DeCH: {
		ExportListTitle: "Teilnehmende {title}", ExportListSubtitle: "{school} · Modul {module}",
		ExportColName: "Name", ExportColClass: "Klasse", ExportColCoach: "Coach", ExportColState: "Zustand",
		ExportStateConfirm: "Bestätigt", ExportStateTrial: "Schnuppern",
		ExportFactEpoch: "Epoche", ExportFactTime: "Zeit", ExportFactRoom: "Raum", ExportFactTeacher: "Lehrperson", ExportFactParticipants: "Teilnehmende",
		ExportEpoch: "Epoche {n} ({first} – {last})", ExportParticipants: "{n}", ExportParticipantsMax: "{n} von {max}",
		ExportNoTime: "Ohne feste Zeit", ExportNoRoom: "Ohne Raum",
		ExportPrinted: "Gedruckt am {date} um {time}", ExportPage: "Seite {n} von {m}",
		ExportDay1: "Mo", ExportDay2: "Di", ExportDay3: "Mi", ExportDay4: "Do", ExportDay5: "Fr",
	},
	FrCH: {
		ExportListTitle: "Participants {title}", ExportListSubtitle: "{school} · module {module}",
		ExportColName: "Nom", ExportColClass: "Classe", ExportColCoach: "Coach", ExportColState: "État",
		ExportStateConfirm: "Confirmé", ExportStateTrial: "Essai",
		ExportFactEpoch: "Époque", ExportFactTime: "Horaire", ExportFactRoom: "Salle", ExportFactTeacher: "Enseignant·e", ExportFactParticipants: "Participants",
		ExportEpoch: "Époque {n} ({first} – {last})", ExportParticipants: "{n}", ExportParticipantsMax: "{n} sur {max}",
		ExportNoTime: "Sans horaire fixe", ExportNoRoom: "Sans salle",
		ExportPrinted: "Imprimé le {date} à {time}", ExportPage: "Page {n} sur {m}",
		ExportDay1: "Lu", ExportDay2: "Ma", ExportDay3: "Me", ExportDay4: "Je", ExportDay5: "Ve",
	},
	ItCH: {
		ExportListTitle: "Partecipanti {title}", ExportListSubtitle: "{school} · modulo {module}",
		ExportColName: "Nome", ExportColClass: "Classe", ExportColCoach: "Coach", ExportColState: "Stato",
		ExportStateConfirm: "Confermato", ExportStateTrial: "Prova",
		ExportFactEpoch: "Epoca", ExportFactTime: "Orario", ExportFactRoom: "Aula", ExportFactTeacher: "Docente", ExportFactParticipants: "Partecipanti",
		ExportEpoch: "Epoca {n} ({first} – {last})", ExportParticipants: "{n}", ExportParticipantsMax: "{n} su {max}",
		ExportNoTime: "Senza orario fisso", ExportNoRoom: "Senza aula",
		ExportPrinted: "Stampato il {date} alle {time}", ExportPage: "Pagina {n} di {m}",
		ExportDay1: "Lu", ExportDay2: "Ma", ExportDay3: "Me", ExportDay4: "Gi", ExportDay5: "Ve",
	},
	En: {
		ExportListTitle: "Participants {title}", ExportListSubtitle: "{school} · module {module}",
		ExportColName: "Name", ExportColClass: "Class", ExportColCoach: "Coach", ExportColState: "State",
		ExportStateConfirm: "Confirmed", ExportStateTrial: "Trial",
		ExportFactEpoch: "Epoch", ExportFactTime: "Time", ExportFactRoom: "Room", ExportFactTeacher: "Teacher", ExportFactParticipants: "Participants",
		ExportEpoch: "Epoch {n} ({first} – {last})", ExportParticipants: "{n}", ExportParticipantsMax: "{n} of {max}",
		ExportNoTime: "No fixed time", ExportNoRoom: "No room",
		ExportPrinted: "Printed on {date} at {time}", ExportPage: "Page {n} of {m}",
		ExportDay1: "Mon", ExportDay2: "Tue", ExportDay3: "Wed", ExportDay4: "Thu", ExportDay5: "Fri",
	},
}
