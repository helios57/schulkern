package i18n

// The texts of the notice of a class teacher (slice 1D.17; REQ-CUST-GOV-029).
const (
	// NoticeTopicClassTeacher is the topic of the neutral email of the notice.
	NoticeTopicClassTeacher Key = "notice.topic.class_teacher"
	// NoticeClassTeacherSet takes {class} and {after}: the person now teaches the class;
	// NoticeClassTeacherChanged {class}, {before} and {after}; NoticeClassTeacherCleared {class} and {before}.
	NoticeClassTeacherSet     Key = "notice.class_teacher_set"
	NoticeClassTeacherChanged Key = "notice.class_teacher_changed"
	NoticeClassTeacherCleared Key = "notice.class_teacher_cleared"
)

func init() {
	for locale, texts := range classCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var classCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicClassTeacher:   "Klassenlehrperson",
		NoticeClassTeacherSet:     "Klassenlehrperson von «{class}»: {after}",
		NoticeClassTeacherChanged: "Klassenlehrperson von «{class}»: {before} → {after}",
		NoticeClassTeacherCleared: "Klassenlehrperson von «{class}»: {before} → keine",
	},
	FrCH: {
		NoticeTopicClassTeacher:   "Titulaire de classe",
		NoticeClassTeacherSet:     "Titulaire de la classe « {class} » : {after}",
		NoticeClassTeacherChanged: "Titulaire de la classe « {class} » : {before} → {after}",
		NoticeClassTeacherCleared: "Titulaire de la classe « {class} » : {before} → aucun",
	},
	ItCH: {
		NoticeTopicClassTeacher:   "Docente di classe",
		NoticeClassTeacherSet:     "Docente della classe «{class}»: {after}",
		NoticeClassTeacherChanged: "Docente della classe «{class}»: {before} → {after}",
		NoticeClassTeacherCleared: "Docente della classe «{class}»: {before} → nessuno",
	},
	En: {
		NoticeTopicClassTeacher:   "Class teacher",
		NoticeClassTeacherSet:     "Class teacher of «{class}»: {after}",
		NoticeClassTeacherChanged: "Class teacher of «{class}»: {before} → {after}",
		NoticeClassTeacherCleared: "Class teacher of «{class}»: {before} → none",
	},
}
