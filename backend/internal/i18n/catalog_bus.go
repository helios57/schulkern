package i18n

import "strconv"

// The texts of the notices of the school bus (slice 6C.0; REQ-CUST-OPS-006). {student} is the child's first name, {rides} her rides as
// BusRideOut and BusRideHome write them, {route} a line, {from} a day ("17.11.2026").
const (
	NoticeTopicBus Key = "notice.topic.bus"
	// BusEffect: what an absence does to the {lines} she would ride; BusEffectTell: nobody tells the driver by himself.
	BusEffect     Key = "bus.effect"
	BusEffectTell Key = "bus.effect_tell"
	// NoticeBusRides: the office set the rides of a child; NoticeBusNoRides: she no longer rides.
	NoticeBusRides   Key = "notice.bus_rides"
	NoticeBusNoRides Key = "notice.bus_no_rides"
	// NoticeBusRouteChanged: a line changes and with it the rides of the child, each before and after.
	NoticeBusRouteChanged Key = "notice.bus_route_changed"
	NoticeBusMessage      Key = "notice.bus_message"
	// The driver's: the rides of {child} on her line, her line changed, she drives it now, or no longer.
	NoticeBusDriverRides Key = "notice.bus_driver_rides"
	// NoticeBusHalfDays: the office reads which {rides} of a {student} lie on half-days that she no longer attends {from} a day on; HalfDaysBus is
	// the line of the preview.
	NoticeBusHalfDays    Key = "notice.bus_half_days"
	HalfDaysBus          Key = "halfdays.bus"
	NoticeBusDriverRoute Key = "notice.bus_driver_route"
	NoticeBusDriverSet   Key = "notice.bus_driver_set"
	NoticeBusDriverUnset Key = "notice.bus_driver_unset"
	// NoticeBusDriverRidesUntil: as NoticeBusDriverRides, with a {last} day; NoticeBusDriverEnds: her line runs for the last time on {from};
	// NoticeBusDriverOver: it has done so already.
	NoticeBusDriverRidesUntil Key = "notice.bus_driver_rides_until"
	NoticeBusDriverOver       Key = "notice.bus_driver_over"
	NoticeBusDriverEnds       Key = "notice.bus_driver_ends"
	// BusRideOut and BusRideHome: {days} "Mo, Di" and the {ride}: BusAtOut or BusAtHome ({time} "07:28", {stop}, {route}) with BusSchoolOut
	// or BusSchoolHome where the time at the {school} changes, or BusNoRide.
	BusRideOut    Key = "bus.ride_out"
	BusRideHome   Key = "bus.ride_home"
	BusAtOut      Key = "bus.at_out"
	BusAtHome     Key = "bus.at_home"
	BusSchoolOut  Key = "bus.school_out"
	BusSchoolHome Key = "bus.school_home"
	BusNoRide     Key = "bus.no_ride"
	// BusFrom, BusBetween and BusOn: the {rides} of a stretch of days.
	BusFrom Key = "bus.from"
	// BusYear: as BusFrom, agreed to the end of the school year, {last}.
	BusYear    Key = "bus.year"
	BusBetween Key = "bus.between"
	BusOn      Key = "bus.on"
)

// BusDay is the short name of a weekday, 1 for Monday to 5.
func BusDay(weekday int) Key { return Key("exports.day." + strconv.Itoa(weekday)) }

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func busCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicBus:            "Schulbus",
			BusEffect:                 "Fahrten an diesen Tagen: {lines}.",
			BusEffectTell:             "Der Bus erfährt noch nichts von selbst. Bitte sag ihm ab.",
			NoticeBusRides:            "So fährt {student} mit dem Schulbus: {rides}.",
			NoticeBusNoRides:          "Ab {from} fährt {student} nicht mehr mit dem Schulbus.",
			NoticeBusRouteChanged:     "Die Linie {route} ändert sich. Für {student}: {rides}.",
			NoticeBusMessage:          "Nachricht: «{message}»",
			NoticeBusDriverRides:      "Linie {route}: Die Fahrten von {child} ändern sich ab {from}.",
			NoticeBusHalfDays:         "{student} ist ab {from} an einigen Halbtagen nicht mehr in der Schule, fährt dann aber noch mit dem Schulbus: {rides}. Die Fahrten bleiben, bis du sie änderst.",
			HalfDaysBus:               "Diese Fahrten bleiben eingetragen, bis das Sekretariat sie ändert: {rides}.",
			NoticeBusDriverRoute:      "Deine Linie {route} ändert sich ab {from}.",
			NoticeBusDriverSet:        "Du fährst jetzt die Linie {route}.",
			NoticeBusDriverUnset:      "Du fährst die Linie {route} nicht mehr.",
			BusRideOut:                "{days} hin {ride}",
			BusRideHome:               "{days} zurück {ride}",
			NoticeBusDriverRidesUntil: "Linie {route}: Die Fahrten von {child} ändern sich vom {from} bis {last}.",
			NoticeBusDriverEnds:       "Deine Linie {route} fährt am {from} zum letzten Mal.",
			NoticeBusDriverOver:       "Deine Linie {route} fährt nicht mehr.",
			BusAtOut:                  "{time} ab {stop} ({route})",
			BusAtHome:                 "{time} bis {stop} ({route})",
			BusSchoolOut:              ", an der Schule {school}",
			BusSchoolHome:             ", ab der Schule {school}",
			BusNoRide:                 "keine Fahrt",
			BusFrom:                   "Ab {from}: {rides}",
			BusYear:                   "Ab {from} bis Ende Schuljahr ({last}): {rides}",
			BusBetween:                "Vom {from} bis {last}: {rides}",
			BusOn:                     "Am {from}: {rides}",
		},
		FrCH: {
			NoticeTopicBus:            "Bus scolaire",
			BusEffect:                 "Trajets ces jours-là : {lines}.",
			BusEffectTell:             "Le bus n'est pas encore averti automatiquement. Merci de le prévenir.",
			NoticeBusRides:            "Trajets de {student} en bus scolaire : {rides}.",
			NoticeBusNoRides:          "Dès le {from}, {student} ne prend plus le bus scolaire.",
			NoticeBusRouteChanged:     "La ligne {route} change. Pour {student} : {rides}.",
			NoticeBusMessage:          "Message : « {message} »",
			NoticeBusDriverRides:      "Ligne {route} : les trajets de {child} changent dès le {from}.",
			NoticeBusHalfDays:         "Dès le {from}, {student} n'est plus à l'école certaines demi-journées, mais prend encore le bus scolaire : {rides}. Les trajets restent jusqu'à ce que tu les changes.",
			HalfDaysBus:               "Ces trajets restent inscrits jusqu'à ce que le secrétariat les change : {rides}.",
			NoticeBusDriverRoute:      "Ta ligne {route} change dès le {from}.",
			NoticeBusDriverSet:        "Tu conduis désormais la ligne {route}.",
			NoticeBusDriverUnset:      "Tu ne conduis plus la ligne {route}.",
			BusRideOut:                "{days} aller {ride}",
			BusRideHome:               "{days} retour {ride}",
			NoticeBusDriverRidesUntil: "Ligne {route} : les trajets de {child} changent du {from} au {last}.",
			NoticeBusDriverEnds:       "Ta ligne {route} circule pour la dernière fois le {from}.",
			NoticeBusDriverOver:       "Ta ligne {route} ne circule plus.",
			BusAtOut:                  "{time} depuis {stop} ({route})",
			BusAtHome:                 "{time} jusqu'à {stop} ({route})",
			BusSchoolOut:              ", à l'école {school}",
			BusSchoolHome:             ", départ de l'école {school}",
			BusNoRide:                 "aucun trajet",
			BusFrom:                   "Dès le {from} : {rides}",
			BusYear:                   "Dès le {from} et jusqu'à la fin de l'année scolaire ({last}) : {rides}",
			BusBetween:                "Du {from} au {last} : {rides}",
			BusOn:                     "Le {from} : {rides}",
		},
		ItCH: {
			NoticeTopicBus:            "Scuolabus",
			BusEffect:                 "Corse in questi giorni: {lines}.",
			BusEffectTell:             "Lo scuolabus non viene ancora avvisato da sé. Avvisalo tu.",
			NoticeBusRides:            "Così viaggia {student} con lo scuolabus: {rides}.",
			NoticeBusNoRides:          "Dal {from} {student} non viaggia più con lo scuolabus.",
			NoticeBusRouteChanged:     "La linea {route} cambia. Per {student}: {rides}.",
			NoticeBusMessage:          "Messaggio: «{message}»",
			NoticeBusDriverRides:      "Linea {route}: i viaggi di {child} cambiano dal {from}.",
			NoticeBusHalfDays:         "Dal {from} {student} non è più a scuola in alcune mezze giornate, ma viaggia ancora con lo scuolabus: {rides}. Le corse restano finché non le cambi.",
			HalfDaysBus:               "Queste corse restano iscritte finché la segreteria non le cambia: {rides}.",
			NoticeBusDriverRoute:      "La tua linea {route} cambia dal {from}.",
			NoticeBusDriverSet:        "Ora guidi la linea {route}.",
			NoticeBusDriverUnset:      "Non guidi più la linea {route}.",
			BusRideOut:                "{days} andata {ride}",
			BusRideHome:               "{days} ritorno {ride}",
			NoticeBusDriverRidesUntil: "Linea {route}: i viaggi di {child} cambiano dal {from} al {last}.",
			NoticeBusDriverEnds:       "La tua linea {route} circola per l'ultima volta il {from}.",
			NoticeBusDriverOver:       "La tua linea {route} non circola più.",
			BusAtOut:                  "{time} da {stop} ({route})",
			BusAtHome:                 "{time} fino a {stop} ({route})",
			BusSchoolOut:              ", a scuola {school}",
			BusSchoolHome:             ", partenza da scuola {school}",
			BusNoRide:                 "nessun viaggio",
			BusFrom:                   "Dal {from}: {rides}",
			BusYear:                   "Dal {from} alla fine dell'anno scolastico ({last}): {rides}",
			BusBetween:                "Dal {from} al {last}: {rides}",
			BusOn:                     "Il {from}: {rides}",
		},
		En: {
			NoticeTopicBus:            "School bus",
			BusEffect:                 "Rides on these days: {lines}.",
			BusEffectTell:             "The bus is not told by itself yet. Please tell it.",
			NoticeBusRides:            "This is how {student} takes the school bus: {rides}.",
			NoticeBusNoRides:          "From {from} {student} no longer takes the school bus.",
			NoticeBusRouteChanged:     "The line {route} changes. For {student}: {rides}.",
			NoticeBusMessage:          "Message: “{message}”",
			NoticeBusDriverRides:      "Line {route}: the rides of {child} change from {from}.",
			NoticeBusHalfDays:         "From {from} {student} is no longer at school on some half-days but still takes the school bus: {rides}. The rides stay until you change them.",
			HalfDaysBus:               "These rides stay until the office changes them: {rides}.",
			NoticeBusDriverRoute:      "Your line {route} changes from {from}.",
			NoticeBusDriverSet:        "You now drive the line {route}.",
			NoticeBusDriverUnset:      "You no longer drive the line {route}.",
			BusRideOut:                "{days} to school {ride}",
			BusRideHome:               "{days} home {ride}",
			NoticeBusDriverRidesUntil: "Line {route}: the rides of {child} change from {from} to {last}.",
			NoticeBusDriverEnds:       "Your line {route} runs for the last time on {from}.",
			NoticeBusDriverOver:       "Your line {route} no longer runs.",
			BusAtOut:                  "{time} from {stop} ({route})",
			BusAtHome:                 "{time} to {stop} ({route})",
			BusSchoolOut:              ", at school {school}",
			BusSchoolHome:             ", leaving school {school}",
			BusNoRide:                 "no ride",
			BusFrom:                   "From {from}: {rides}",
			BusYear:                   "From {from} to the end of the school year ({last}): {rides}",
			BusBetween:                "From {from} to {last}: {rides}",
			BusOn:                     "On {from}: {rides}",
		},
	}
}
