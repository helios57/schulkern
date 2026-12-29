package i18n

// The texts that the printouts share (REQ-TECH-SYS-009).
const (
	ExportColName  Key = "exports.col.name"
	ExportColClass Key = "exports.col.class"
	ExportColCoach Key = "exports.col.coach"
	// The facts under the title.
	ExportFactEpoch   Key = "exports.fact.epoch"
	ExportFactTime    Key = "exports.fact.time"
	ExportFactRoom    Key = "exports.fact.room"
	ExportFactTeacher Key = "exports.fact.teacher"
	// ExportEpoch takes {n} and {first} and {last}.
	ExportEpoch  Key = "exports.epoch"
	ExportNoTime Key = "exports.no_time"
	ExportNoRoom Key = "exports.no_room"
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

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func exportCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			ExportColName: "Name", ExportColClass: "Klasse", ExportColCoach: "Coach",
			ExportFactEpoch: "Epoche", ExportFactTime: "Zeit", ExportFactRoom: "Raum", ExportFactTeacher: "Lehrperson",
			ExportEpoch:  "Epoche {n} ({first} – {last})",
			ExportNoTime: "Ohne feste Zeit", ExportNoRoom: "Ohne Raum",
			ExportPrinted: "Gedruckt am {date} um {time}", ExportPage: "Seite {n} von {m}",
			ExportDay1: "Mo", ExportDay2: "Di", ExportDay3: "Mi", ExportDay4: "Do", ExportDay5: "Fr",
		},
		FrCH: {
			ExportColName: "Nom", ExportColClass: "Classe", ExportColCoach: "Coach",
			ExportFactEpoch: "Époque", ExportFactTime: "Horaire", ExportFactRoom: "Salle", ExportFactTeacher: "Enseignant·e",
			ExportEpoch:  "Époque {n} ({first} – {last})",
			ExportNoTime: "Sans horaire fixe", ExportNoRoom: "Sans salle",
			ExportPrinted: "Imprimé le {date} à {time}", ExportPage: "Page {n} sur {m}",
			ExportDay1: "Lu", ExportDay2: "Ma", ExportDay3: "Me", ExportDay4: "Je", ExportDay5: "Ve",
		},
		ItCH: {
			ExportColName: "Nome", ExportColClass: "Classe", ExportColCoach: "Coach",
			ExportFactEpoch: "Epoca", ExportFactTime: "Orario", ExportFactRoom: "Aula", ExportFactTeacher: "Docente",
			ExportEpoch:  "Epoca {n} ({first} – {last})",
			ExportNoTime: "Senza orario fisso", ExportNoRoom: "Senza aula",
			ExportPrinted: "Stampato il {date} alle {time}", ExportPage: "Pagina {n} di {m}",
			ExportDay1: "Lu", ExportDay2: "Ma", ExportDay3: "Me", ExportDay4: "Gi", ExportDay5: "Ve",
		},
		En: {
			ExportColName: "Name", ExportColClass: "Class", ExportColCoach: "Coach",
			ExportFactEpoch: "Epoch", ExportFactTime: "Time", ExportFactRoom: "Room", ExportFactTeacher: "Teacher",
			ExportEpoch:  "Epoch {n} ({first} – {last})",
			ExportNoTime: "No fixed time", ExportNoRoom: "No room",
			ExportPrinted: "Printed on {date} at {time}", ExportPage: "Page {n} of {m}",
			ExportDay1: "Mon", ExportDay2: "Tue", ExportDay3: "Wed", ExportDay4: "Thu", ExportDay5: "Fri",
		},
	}
}
