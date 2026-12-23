package i18n

// The notices about the dates of the school year (REQ-CUST-COMM-021): {title}, {before} and {after}, the days as numbers with time and place.
const (
	NoticeTopicDates    Key = "notice.topic.dates"
	NoticeDateMoved     Key = "notice.dates.moved"
	NoticeDateCancelled Key = "notice.dates.cancelled"
)

func init() {
	for locale, texts := range datesCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
var datesCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicDates:    "Termine der Schule",
		NoticeDateMoved:     "{title}: neu {after} (bisher {before})",
		NoticeDateCancelled: "{title} vom {before} ist für dich abgesagt",
	},
	FrCH: {
		NoticeTopicDates:    "Dates de l'école",
		NoticeDateMoved:     "{title}: nouvelle date {after} (jusqu'ici {before})",
		NoticeDateCancelled: "{title} du {before} est annulé pour toi",
	},
	ItCH: {
		NoticeTopicDates:    "Date della scuola",
		NoticeDateMoved:     "{title}: nuova data {after} (finora {before})",
		NoticeDateCancelled: "{title} del {before} è annullato per te",
	},
	En: {
		NoticeTopicDates:    "School dates",
		NoticeDateMoved:     "{title}: now {after} (before {before})",
		NoticeDateCancelled: "{title} on {before} is cancelled for you",
	},
}
