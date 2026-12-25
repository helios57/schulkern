package i18n

// The notices of the assembly point (slice 7B.4, REQ-CUST-SAFE-008). {what} is AlarmAt, or the kind alone in a school without sites; {missing} is
// AlarmMissesOne or AlarmMisses.
const (
	NoticeTopicAlarm     Key = "notice.topic_alarm"
	NoticeAlarmStarted   Key = "notice.alarm_started"
	NoticeAlarmTurned    Key = "notice.alarm_turned"
	NoticeAlarmOpen      Key = "notice.alarm_open"
	NoticeAlarmNotEnded  Key = "notice.alarm_not_ended"
	NoticeAlarmStillOpen Key = "notice.alarm_still_open"
	NoticeAlarmEnded     Key = "notice.alarm_ended"
	NoticeAlarmAllThere  Key = "notice.alarm_all_there"
	NoticeAlarmMissing   Key = "notice.alarm_missing"
	AlarmDrill           Key = "alarm.drill"
	AlarmEmergency       Key = "alarm.emergency"
	AlarmAt              Key = "alarm.at"
	AlarmChild           Key = "alarm.child"
	AlarmChildren        Key = "alarm.children"
	AlarmAdult           Key = "alarm.adult"
	AlarmAdults          Key = "alarm.adults"
	AlarmVisit           Key = "alarm.visit"
	AlarmVisits          Key = "alarm.visits"
	AlarmMissesOne       Key = "alarm.misses_one"
	AlarmMisses          Key = "alarm.misses"
)

func init() {
	for locale, texts := range alarmCatalogs {
		for key, text := range texts {
			catalogs[locale][key] = text
		}
	}
}

var alarmCatalogs = map[Locale]map[Key]string{
	DeCH: {
		NoticeTopicAlarm: "Alarm oder Übung", NoticeAlarmStarted: "{what} seit {time}. Geh zum Sammelplatz und hilf beim Zählen.",
		NoticeAlarmTurned: "{what}: Aus der Übung ist ein Ernstfall geworden.", NoticeAlarmOpen: "{what} ist nicht beendet, seit {time}. Bitte beenden.",
		NoticeAlarmNotEnded: "{what} vom {date}, {time}, hat niemand beendet. Bitte schau nach.", NoticeAlarmStillOpen: "{what} vom {date}, {time}, hat niemand beendet: {missing}. Bitte sag, was war.",
		NoticeAlarmEnded: "{what} beendet.", NoticeAlarmAllThere: "{what} beendet: Auf deiner Liste sind alle da.", NoticeAlarmMissing: "{what} beendet: {missing}.",
		AlarmDrill: "Übung", AlarmEmergency: "Ernstfall", AlarmAt: "{kind} in {site}",
		AlarmChild: "{n} Kind", AlarmChildren: "{n} Kinder", AlarmAdult: "{n} erwachsene Person", AlarmAdults: "{n} Erwachsene", AlarmVisit: "{n} Besuch", AlarmVisits: "{n} Besuche",
		AlarmMissesOne: "{who} fehlt", AlarmMisses: "{who} fehlen",
	},
	FrCH: {
		NoticeTopicAlarm: "Alarme ou exercice", NoticeAlarmStarted: "{what} depuis {time}. Allez au point de rassemblement et aidez à compter.",
		NoticeAlarmTurned: "{what} : l'exercice est devenu une urgence réelle.", NoticeAlarmOpen: "{what} n'est pas terminé, depuis {time}. Merci de le terminer.",
		NoticeAlarmNotEnded: "Personne n'a terminé {what} du {date}, {time}. Merci de vérifier.", NoticeAlarmStillOpen: "Personne n'a terminé {what} du {date}, {time} : {missing}. Merci d'indiquer ce qui s'est passé.",
		NoticeAlarmEnded: "{what} : terminé.", NoticeAlarmAllThere: "{what} : terminé, sur votre liste tout le monde est là.", NoticeAlarmMissing: "{what} : terminé, {missing}.",
		AlarmDrill: "Exercice", AlarmEmergency: "Urgence réelle", AlarmAt: "{kind} à {site}",
		AlarmChild: "{n} enfant", AlarmChildren: "{n} enfants", AlarmAdult: "{n} adulte", AlarmAdults: "{n} adultes", AlarmVisit: "{n} visite", AlarmVisits: "{n} visites",
		AlarmMissesOne: "{who} manque", AlarmMisses: "{who} manquent",
	},
	ItCH: {
		NoticeTopicAlarm: "Allarme o esercitazione", NoticeAlarmStarted: "{what} dalle {time}. Vai al punto di raccolta e aiuta a contare.",
		NoticeAlarmTurned: "{what}: l'esercitazione è diventata un'emergenza reale.", NoticeAlarmOpen: "{what} non è terminata, dalle {time}. Si prega di terminarla.",
		NoticeAlarmNotEnded: "Nessuno ha terminato {what} del {date}, {time}. Si prega di controllare.", NoticeAlarmStillOpen: "Nessuno ha terminato {what} del {date}, {time}: {missing}. Si prega di indicare cosa è successo.",
		NoticeAlarmEnded: "{what}: terminata.", NoticeAlarmAllThere: "{what}: terminata, sulla tua lista ci sono tutti.", NoticeAlarmMissing: "{what}: terminata, {missing}.",
		AlarmDrill: "Esercitazione", AlarmEmergency: "Emergenza reale", AlarmAt: "{kind} a {site}",
		AlarmChild: "{n} bambino", AlarmChildren: "{n} bambini", AlarmAdult: "{n} adulto", AlarmAdults: "{n} adulti", AlarmVisit: "{n} visita", AlarmVisits: "{n} visite",
		AlarmMissesOne: "manca {who}", AlarmMisses: "mancano {who}",
	},
	En: {
		NoticeTopicAlarm: "Alarm or drill", NoticeAlarmStarted: "{what} since {time}. Go to the assembly point and help to count.",
		NoticeAlarmTurned: "{what}: the drill has become an emergency.", NoticeAlarmOpen: "{what} has not been ended, since {time}. Please end it.",
		NoticeAlarmNotEnded: "Nobody ended {what} of {date}, {time}. Please have a look.", NoticeAlarmStillOpen: "Nobody ended {what} of {date}, {time}: {missing}. Please say what happened.",
		NoticeAlarmEnded: "{what} ended.", NoticeAlarmAllThere: "{what} ended: everybody on your list is there.", NoticeAlarmMissing: "{what} ended: {missing}.",
		AlarmDrill: "Drill", AlarmEmergency: "Emergency", AlarmAt: "{kind} at {site}",
		AlarmChild: "{n} child", AlarmChildren: "{n} children", AlarmAdult: "{n} adult", AlarmAdults: "{n} adults", AlarmVisit: "{n} visitor", AlarmVisits: "{n} visitors",
		AlarmMissesOne: "{who} is missing", AlarmMisses: "{who} are missing",
	},
}
