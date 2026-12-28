package i18n

import "strconv"

// The texts of the school lunch (feature meals, slice 3A.1): the notices, and the text of a line on an invoice.
const (
	// NoticeTopicMeals is the topic of the feature: the neutral email, the list and the account page.
	NoticeTopicMeals Key = "notice.topic.meals"
	// NoticeMealSubscribed takes {student}, {after} (the weekdays) and {subject} (the first day).
	NoticeMealSubscribed Key = "notice.meals.subscribed"
	// NoticeMealCancelled and NoticeMealWaived take {student} and {after} (the day).
	NoticeMealCancelled Key = "notice.meals.cancelled"
	NoticeMealWaived    Key = "notice.meals.waived"
	NoticeMealAdded     Key = "notice.meals.added"
	// NoticeMealWithdrawn takes {student} and {after} (the first day it would have had). NoticeMealMoved takes {student}, {after} (the site) and
	// {subject} (the first day there); NoticeMealMovedDays also {days} (the weekdays without lunch there).
	NoticeMealWithdrawn Key = "notice.meals.withdrawn"
	NoticeMealMoved     Key = "notice.meals.moved"
	NoticeMealMovedDays Key = "notice.meals.moved_days"
	// NoticeMealHalfDays takes {student}, {subject} (the first day of the changed half-days) and {after} (the weekdays with lunch that lose
	// one). HalfDaysMealsStay and HalfDaysMealsHit are the line of the preview and take {days}. Those with Midday
	// belong to a school whose day has a midday.
	NoticeMealHalfDays       Key = "notice.meals.halfdays"
	NoticeMealHalfDaysMidday Key = "notice.meals.halfdays_midday"
	HalfDaysMealsStay        Key = "halfdays.meals.stay"
	HalfDaysMealsHit         Key = "halfdays.meals.hit"
	HalfDaysMealsHitMidday   Key = "halfdays.meals.hit_midday"
	// MealsAbsent: a reported absence takes the lunch of the {days} away; MealsAbsentStays: on {days} that she misses in part it stays;
	// MealsAbsentLate: the cutoff of today, {time}, has passed. MealsMoreDays shortens a long list to {days} and {n} more.
	MealsAbsent      Key = "meals.absent"
	MealsAbsentStays Key = "meals.absent_stays"
	MealsAbsentLate  Key = "meals.absent_late"
	MealsMoreDays    Key = "meals.more_days"
	// NoticeMealWithReduction ({percent}) and NoticeMealWithoutReduction follow NoticeMealSubscribed or NoticeMealChanged for who pays.
	NoticeMealWithReduction    Key = "notice.meals.with_reduction"
	NoticeMealWithoutReduction Key = "notice.meals.without_reduction"
	// NoticeMealChanged takes the same as NoticeMealSubscribed.
	NoticeMealChanged Key = "notice.meals.changed"
	// NoticeMealEnded takes {student} and {after} (the last day).
	NoticeMealEnded Key = "notice.meals.ended"
	// NoticeMealYearFirst takes {student} and {after} (the new first day of the lunch).
	NoticeMealYearFirst Key = "notice.meals.year_first"
	// NoticeMealYear takes {student} and {after} (the new last day of the lunch).
	NoticeMealYear Key = "notice.meals.year"
	// NoticeMealResumed takes {student} and {after} (the day it would have ended).
	NoticeMealResumed Key = "notice.meals.resumed"
	// NoticeMealReduced takes {student}, {after} (the percentage) and {subject} (the day), NoticeMealReductionRemoved the same.
	NoticeMealReduced          Key = "notice.meals.reduced"
	NoticeMealReductionRemoved Key = "notice.meals.reduction_removed"
	// NoticeMealMessage takes {message}, the message of the person who made the change.
	NoticeMealMessage Key = "notice.meals.message"

	// The lines per weekday take {day}.
	MealBillYear      Key = "meals.bill.year"
	MealBillChristmas Key = "meals.bill.christmas"
	MealBillEaster    Key = "meals.bill.easter"
	// MealBillMonth takes {month} and {year}, MealBillQuarter {quarter} and {year}.
	MealBillMonth   Key = "meals.bill.month"
	MealBillQuarter Key = "meals.bill.quarter"
	// MealBillFlat takes {month} and {year}: a month at the flat rate. MealBillFlatDay and MealBillFlatDays ({n}) are its weekdays.
	MealBillFlat     Key = "meals.bill.flat"
	MealBillFlatDay  Key = "meals.bill.flat_day"
	MealBillFlatDays Key = "meals.bill.flat_days"
	// The week of the lunch list on paper: LunchWeekOf takes {date} (its Monday), LunchWeekPortions {n}, LunchWeekAsk {name}.
	LunchWeekTitle    Key = "meals.lunch.title"
	LunchWeekFile     Key = "meals.lunch.file"
	LunchWeekOf       Key = "meals.lunch.of"
	LunchWeekNone     Key = "meals.lunch.none"
	LunchWeekPortion  Key = "meals.lunch.portion"
	LunchWeekPortions Key = "meals.lunch.portions"
	LunchWeekStaff    Key = "meals.lunch.staff"
	LunchWeekNoLevel  Key = "meals.lunch.no_level"
	LunchWeekOwn      Key = "meals.lunch.own"
	LunchWeekLegend   Key = "meals.lunch.legend"
	LunchWeekFoot     Key = "meals.lunch.foot"
	LunchWeekAsk      Key = "meals.lunch.ask"
	// LunchWeekOfSite and LunchWeekOfAll stand below the number when the paper shows the children of one level: it is that of everybody.
	LunchWeekOfSite Key = "meals.lunch.of_site"
	LunchWeekOfAll  Key = "meals.lunch.of_all"
	// NoticeMealWaivedMonth takes {student} and {after} (the month).
	NoticeMealWaivedMonth Key = "notice.meals.waived_month"
	// NoticeMealWeekly and NoticeMealWeeklyEnds take {after} (the weekdays) and {subject} (the first day), NoticeMealWeeklyChanged also {before}: the
	// lunch of a member of the staff.
	NoticeMealWeekly        Key = "notice.meals.weekly"
	NoticeMealWeeklyChanged Key = "notice.meals.weekly_changed"
	NoticeMealWeeklyEnds    Key = "notice.meals.weekly_ends"
	// NoticeMealOwnAdded and NoticeMealOwnCancelled take {after} (the day): a single day of a member of the staff.
	NoticeMealOwnAdded     Key = "notice.meals.own_added"
	NoticeMealOwnCancelled Key = "notice.meals.own_cancelled"
	// NoticeMealOwnGuestCancelled takes {after}: the meal of a guest of hers.
	NoticeMealOwnGuestCancelled Key = "notice.meals.own_guest_cancelled"
	// MealBillGoodwill is a waived meal.
	MealBillGoodwill Key = "meals.bill.goodwill"
	// MealBillSingle is a single meal outside a subscription.
	MealBillSingle Key = "meals.bill.single"
	// MealBillStaff and MealBillGuest are a meal of a staff member and of a guest.
	MealBillStaff Key = "meals.bill.staff"
	MealBillGuest Key = "meals.bill.guest"
	// MealBillOf takes {n} and {m}: the meals billed of those of the whole period.
	MealBillOf Key = "meals.bill.of"
	// MealBillReduction takes {percent} and {amount}.
	MealBillReduction Key = "meals.bill.reduction"
	// MealBillMore and MealBillFewer take {line}, the text of the line they correct.
	MealBillMore  Key = "meals.bill.more"
	MealBillFewer Key = "meals.bill.fewer"
)

// MealWeekday is the name of a weekday, 1 Monday … 5 Friday.
func MealWeekday(day int) Key { return Key("meals.weekday." + strconv.Itoa(day)) }

// MealWeekdayShort is the short name of a weekday, 1 Monday … 7 Sunday.
func MealWeekdayShort(day int) Key { return Key("meals.weekday.short." + strconv.Itoa(day)) }

// MealMonth is the name of a month, 1 to 12.
func MealMonth(month int) Key { return Key("meals.month." + strconv.Itoa(month)) }

// mealDays are the weekdays and months.
func mealDays() map[Locale]map[Key]string {
	out := map[Locale]map[Key]string{}
	for locale, lists := range mealNames {
		out[locale] = map[Key]string{}
		for i, name := range lists.days {
			out[locale][MealWeekday(i+1)] = name
		}
		for i, name := range lists.short {
			out[locale][MealWeekdayShort(i+1)] = name
		}
		for i, name := range lists.months {
			out[locale][MealMonth(i+1)] = name
		}
	}
	return out
}

// mealNames are the weekdays and months of each locale.
var mealNames = map[Locale]struct {
	days   [5]string
	short  [7]string
	months [12]string
}{
	DeCH: {
		[5]string{"Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag"},
		[7]string{"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"},
		[12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
	},
	FrCH: {
		[5]string{"lundi", "mardi", "mercredi", "jeudi", "vendredi"},
		[7]string{"lu", "ma", "me", "je", "ve", "sa", "di"},
		[12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
	},
	ItCH: {
		[5]string{"lunedì", "martedì", "mercoledì", "giovedì", "venerdì"},
		[7]string{"lu", "ma", "me", "gi", "ve", "sa", "do"},
		[12]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"},
	},
	En: {
		[5]string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"},
		[7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"},
		[12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	},
}

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func mealCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicMeals:            "Mittagstisch",
			NoticeMealSubscribed:        "{student} ist ab {subject} für den Mittagstisch angemeldet: {after}.",
			NoticeMealCancelled:         "Die Mahlzeit von {student} am {after} ist abgemeldet.",
			NoticeMealChanged:           "Das Mittagstisch-Abo von {student} ändert ab {subject}: {after}.",
			NoticeMealAdded:             "{student} ist am {after} für den Mittagstisch angemeldet.",
			NoticeMealWithdrawn:         "Das Mittagstisch-Abo von {student} ab {after} ist abgesagt.",
			NoticeMealMoved:             "{student} isst ab {subject} am Standort {after}, dem Standort der neuen Klasse.",
			NoticeMealMovedDays:         "{student} isst ab {subject} am Standort {after}, dem Standort der neuen Klasse. Dort gibt es an diesen Tagen kein Mittagessen: {days}.",
			NoticeMealHalfDays:          "Die Halbtage von {student} ändern ab {subject}. An diesen Tagen fällt ein Halbtag weg, und das Mittagessen ist angemeldet: {after}. Bitte entscheiden, ob das Abo so bleibt; es ändert sich nicht von selbst.",
			NoticeMealHalfDaysMidday:    "Die Halbtage von {student} ändern ab {subject}. An diesen Tagen fällt ein Halbtag oder der Mittag weg, und das Mittagessen ist angemeldet: {after}. Bitte entscheiden, ob das Abo so bleibt; es ändert sich nicht von selbst.",
			HalfDaysMealsStay:           "Das Abo bleibt, wie es ist: {days}.",
			HalfDaysMealsHit:            "An diesen Tagen fällt ein Halbtag weg, und das Mittagessen ist angemeldet: {days}. Das Abo ändert sich nicht von selbst.",
			HalfDaysMealsHitMidday:      "An diesen Tagen fällt ein Halbtag oder der Mittag weg, und das Mittagessen ist angemeldet: {days}. Das Abo ändert sich nicht von selbst.",
			MealsAbsent:                 "Abgemeldet: {days}.",
			MealsAbsentStays:            "Bleibt angemeldet, weil nur ein Teil des Tages fehlt: {days}. Wer dann nicht isst, meldet das Essen unter Mittagstisch ab.",
			MealsAbsentLate:             "Der Annahmeschluss des Mittagstischs ({time}) ist vorbei.",
			MealsMoreDays:               "{days} und {n} weitere Tage",
			NoticeMealWithReduction:     "Ermässigung: {percent} %.",
			NoticeMealWithoutReduction:  "Es gilt keine Ermässigung mehr.",
			MealBillStaff:               "Mittagstisch, Personal",
			MealBillGuest:               "Mittagstisch, Gast",
			MealBillSingle:              "Mittagstisch, einzelne Mahlzeit",
			NoticeMealEnded:             "Mittagstisch von {student}: Das Abo endet am {after}.",
			NoticeMealYearFirst:         "Mittagstisch von {student}: Die Daten des Schuljahrs haben geändert, das Abo beginnt neu am {after}.",
			NoticeMealYear:              "Mittagstisch von {student}: Die Daten des Schuljahrs haben geändert, das Abo läuft neu bis {after}.",
			NoticeMealResumed:           "Mittagstisch von {student}: Das Abo endet nicht mehr am {after}, es läuft weiter.",
			NoticeMealReduced:           "Ermässigung beim Mittagstisch von {student} ab {subject}: {after} %.",
			NoticeMealReductionRemoved:  "Der Mittagstisch von {student} hat ab {subject} keine Ermässigung mehr.",
			MealBillOf:                  "{n} von {m} Mahlzeiten",
			MealBillReduction:           "{percent} % Ermässigung ({amount})",
			NoticeMealWaived:            "Die abgemeldete Mahlzeit von {student} am {after} wird nicht verrechnet.",
			NoticeMealMessage:           "Nachricht dazu: «{message}»",
			MealBillYear:                "Mittagstisch {day}, Schuljahr",
			MealBillChristmas:           "Mittagstisch {day} bis Weihnachten",
			MealBillEaster:              "Mittagstisch {day} bis Ostern",
			MealBillMonth:               "Mittagstisch {month} {year}",
			MealBillQuarter:             "Mittagstisch {quarter}. Quartal {year}",
			LunchWeekTitle:              "Anmeldungen Mittagessen",
			LunchWeekFile:               "mittagessen",
			LunchWeekOf:                 "Woche vom {date}, wie angemeldet, ohne Absenzen",
			LunchWeekNone:               "Kein Mittagessen",
			LunchWeekPortion:            "1 Portion",
			LunchWeekPortions:           "{n} Portionen",
			LunchWeekStaff:              "Betreuungsteam",
			LunchWeekNoLevel:            "Ohne Stufe",
			LunchWeekOwn:                "Eigenes Essen",
			LunchWeekLegend:             "Eigenes Essen: über Mittag da, ohne Anmeldung, nicht in den Portionen.",
			LunchWeekFoot:               "Vertraulich. Nach Gebrauch vernichten.",
			LunchWeekAsk:                "Ohne Zahlen, weil nicht alle Kinder dieser Liste darauf stehen. Die Zahlen kennt {name}.",
			MealBillFlat:                "Mittagstisch Pauschale {month} {year}",
			MealBillFlatDay:             "1 Wochentag",
			MealBillFlatDays:            "{n} Wochentage",
			NoticeMealWaivedMonth:       "Der Mittagstisch von {student} im {after} wird nicht verrechnet.",
			NoticeMealWeekly:            "Du bist ab {subject} jede Woche für das Mittagessen angemeldet: {after}.",
			NoticeMealWeeklyChanged:     "Dein Mittagessen ändert ab {subject}: {after} statt {before}.",
			NoticeMealWeeklyEnds:        "Dein wöchentliches Mittagessen endet, ab {subject} bist du nicht mehr angemeldet.",
			NoticeMealOwnAdded:          "Das Sekretariat hat dich für das Mittagessen am {after} angemeldet.",
			NoticeMealOwnCancelled:      "Das Sekretariat hat dein Mittagessen am {after} abgemeldet.",
			NoticeMealOwnGuestCancelled: "Das Sekretariat hat das Essen deines Gastes am {after} abgemeldet.",
			LunchWeekOfSite:             "ganzer Standort",
			LunchWeekOfAll:              "ganze Schule",
			MealBillGoodwill:            "Mittagstisch, Kulanz",
			MealBillMore:                "{line}, zusätzliche Mahlzeiten",
			MealBillFewer:               "{line}, Gutschrift",
		},
		FrCH: {
			NoticeTopicMeals:            "Repas de midi",
			NoticeMealSubscribed:        "{student} est inscrit·e aux repas de midi dès le {subject} : {after}.",
			NoticeMealCancelled:         "Le repas de {student} du {after} est annulé.",
			NoticeMealChanged:           "L’abonnement aux repas de midi de {student} change dès le {subject} : {after}.",
			NoticeMealAdded:             "{student} est inscrit·e au repas de midi du {after}.",
			NoticeMealWithdrawn:         "L’abonnement aux repas de midi de {student} dès le {after} est annulé.",
			NoticeMealMoved:             "{student} mange dès le {subject} sur le site {after}, celui de sa nouvelle classe.",
			NoticeMealMovedDays:         "{student} mange dès le {subject} sur le site {after}, celui de sa nouvelle classe. Pas de repas de midi ces jours-là: {days}.",
			NoticeMealHalfDays:          "Les demi-journées de {student} changent dès le {subject}. Ces jours-là, une demi-journée tombe et le repas de midi est inscrit: {after}. Merci de décider si l’abonnement reste ainsi; il ne change pas tout seul.",
			NoticeMealHalfDaysMidday:    "Les demi-journées de {student} changent dès le {subject}. Ces jours-là, une demi-journée ou le midi tombe et le repas de midi est inscrit: {after}. Merci de décider si l’abonnement reste ainsi; il ne change pas tout seul.",
			HalfDaysMealsStay:           "L’abonnement reste tel quel: {days}.",
			HalfDaysMealsHit:            "Ces jours-là, une demi-journée tombe et le repas de midi est inscrit: {days}. L’abonnement ne change pas tout seul.",
			HalfDaysMealsHitMidday:      "Ces jours-là, une demi-journée ou le midi tombe et le repas de midi est inscrit: {days}. L’abonnement ne change pas tout seul.",
			MealsAbsent:                 "Désinscription: {days}.",
			MealsAbsentStays:            "Reste inscrit, car seule une partie de la journée manque: {days}. Si l’enfant ne mange pas, annule le repas sous Repas de midi.",
			MealsAbsentLate:             "L’heure limite des repas de midi ({time}) est passée.",
			MealsMoreDays:               "{days} et {n} autres jours",
			NoticeMealWithReduction:     "Réduction: {percent} %.",
			NoticeMealWithoutReduction:  "La réduction ne s’applique plus.",
			MealBillStaff:               "Repas de midi, personnel",
			MealBillGuest:               "Repas de midi, invité",
			MealBillSingle:              "Repas de midi isolé",
			NoticeMealEnded:             "Repas de midi de {student} : l’abonnement se termine le {after}.",
			NoticeMealYearFirst:         "Repas de midi de {student} : les dates de l’année scolaire ont changé, l’abonnement commence désormais le {after}.",
			NoticeMealYear:              "Repas de midi de {student} : les dates de l’année scolaire ont changé, l’abonnement court désormais jusqu’au {after}.",
			NoticeMealResumed:           "Repas de midi de {student} : l’abonnement ne se termine plus le {after}, il continue.",
			NoticeMealReduced:           "Réduction sur les repas de midi de {student} dès le {subject} : {after} %.",
			NoticeMealReductionRemoved:  "Les repas de midi de {student} n’ont plus de réduction dès le {subject}.",
			MealBillOf:                  "{n} repas sur {m}",
			MealBillReduction:           "{percent} % de réduction ({amount})",
			NoticeMealWaived:            "Le repas annulé de {student} du {after} n’est pas facturé.",
			NoticeMealMessage:           "Message : « {message} »",
			MealBillYear:                "Repas de midi {day}, année scolaire",
			MealBillChristmas:           "Repas de midi {day} jusqu’à Noël",
			MealBillEaster:              "Repas de midi {day} jusqu’à Pâques",
			MealBillMonth:               "Repas de midi {month} {year}",
			MealBillQuarter:             "Repas de midi, trimestre {quarter} {year}",
			LunchWeekTitle:              "Inscriptions au repas de midi",
			LunchWeekFile:               "repas-de-midi",
			LunchWeekOf:                 "Semaine du {date}, selon les inscriptions, sans les absences",
			LunchWeekNone:               "Pas de repas de midi",
			LunchWeekPortion:            "1 portion",
			LunchWeekPortions:           "{n} portions",
			LunchWeekStaff:              "Équipe d’encadrement",
			LunchWeekNoLevel:            "Sans degré",
			LunchWeekOwn:                "Propre repas",
			LunchWeekLegend:             "Propre repas : présent·e à midi, sans inscription, pas compté·e dans les portions.",
			LunchWeekFoot:               "Confidentiel. À détruire après usage.",
			LunchWeekAsk:                "Sans chiffres, car tous les enfants de cette liste n’y figurent pas. {name} connaît les nombres.",
			MealBillFlat:                "Repas de midi, forfait {month} {year}",
			MealBillFlatDay:             "1 jour par semaine",
			MealBillFlatDays:            "{n} jours par semaine",
			NoticeMealWaivedMonth:       "Les repas de midi de {student} en {after} ne sont pas facturés.",
			NoticeMealWeekly:            "Dès le {subject}, tu es inscrit·e au repas de midi chaque semaine : {after}.",
			NoticeMealWeeklyChanged:     "Ton repas de midi change dès le {subject} : {after} au lieu de {before}.",
			NoticeMealWeeklyEnds:        "Ton repas de midi hebdomadaire prend fin : dès le {subject}, tu n’es plus inscrit·e.",
			NoticeMealOwnAdded:          "Le secrétariat t’a inscrit·e au repas de midi du {after}.",
			NoticeMealOwnCancelled:      "Le secrétariat a annulé ton repas de midi du {after}.",
			NoticeMealOwnGuestCancelled: "Le secrétariat a annulé le repas de ton invité·e du {after}.",
			LunchWeekOfSite:             "tout le site",
			LunchWeekOfAll:              "toute l’école",
			MealBillGoodwill:            "Repas de midi, remise à bien plaire",
			MealBillMore:                "{line}, repas supplémentaires",
			MealBillFewer:               "{line}, avoir",
		},
		ItCH: {
			NoticeTopicMeals:            "Mensa",
			NoticeMealSubscribed:        "{student} è iscritto/a alla mensa dal {subject}: {after}.",
			NoticeMealCancelled:         "Il pasto di {student} del {after} è annullato.",
			NoticeMealChanged:           "L’abbonamento alla mensa di {student} cambia dal {subject}: {after}.",
			NoticeMealAdded:             "{student} è iscritto/a alla mensa per il {after}.",
			NoticeMealWithdrawn:         "L’abbonamento alla mensa di {student} dal {after} è annullato.",
			NoticeMealMoved:             "{student} mangia dal {subject} nella sede {after}, quella della nuova classe.",
			NoticeMealMovedDays:         "{student} mangia dal {subject} nella sede {after}, quella della nuova classe. In questi giorni lì non c’è mensa: {days}.",
			NoticeMealHalfDays:          "Le mezze giornate di {student} cambiano dal {subject}. In questi giorni una mezza giornata cade e il pranzo è iscritto: {after}. Decidere se l’abbonamento resta così; non cambia da solo.",
			NoticeMealHalfDaysMidday:    "Le mezze giornate di {student} cambiano dal {subject}. In questi giorni una mezza giornata o il mezzogiorno cade e il pranzo è iscritto: {after}. Decidere se l’abbonamento resta così; non cambia da solo.",
			HalfDaysMealsStay:           "L’abbonamento resta com’è: {days}.",
			HalfDaysMealsHit:            "In questi giorni una mezza giornata cade e il pranzo è iscritto: {days}. L’abbonamento non cambia da solo.",
			HalfDaysMealsHitMidday:      "In questi giorni una mezza giornata o il mezzogiorno cade e il pranzo è iscritto: {days}. L’abbonamento non cambia da solo.",
			MealsAbsent:                 "Disiscrizione: {days}.",
			MealsAbsentStays:            "Resta iscritto perché manca solo una parte della giornata: {days}. Se il bambino non mangia, annulla il pasto alla voce Pranzo.",
			MealsAbsentLate:             "Il termine per il pranzo ({time}) è passato.",
			MealsMoreDays:               "{days} e altri {n} giorni",
			NoticeMealWithReduction:     "Riduzione: {percent} %.",
			NoticeMealWithoutReduction:  "La riduzione non vale più.",
			MealBillStaff:               "Mensa, personale",
			MealBillGuest:               "Mensa, ospite",
			MealBillSingle:              "Mensa, singolo pasto",
			NoticeMealEnded:             "Mensa di {student}: l’abbonamento finisce il {after}.",
			NoticeMealYearFirst:         "Mensa di {student}: le date dell’anno scolastico sono cambiate, l’abbonamento inizia ora il {after}.",
			NoticeMealYear:              "Mensa di {student}: le date dell’anno scolastico sono cambiate, l’abbonamento vale ora fino al {after}.",
			NoticeMealResumed:           "Mensa di {student}: l’abbonamento non finisce più il {after}, continua.",
			NoticeMealReduced:           "Riduzione per la mensa di {student} dal {subject}: {after} %.",
			NoticeMealReductionRemoved:  "La mensa di {student} non ha più riduzione dal {subject}.",
			MealBillOf:                  "{n} pasti su {m}",
			MealBillReduction:           "{percent} % di riduzione ({amount})",
			NoticeMealWaived:            "Il pasto annullato di {student} del {after} non viene fatturato.",
			NoticeMealMessage:           "Messaggio: «{message}»",
			MealBillYear:                "Mensa {day}, anno scolastico",
			MealBillChristmas:           "Mensa {day} fino a Natale",
			MealBillEaster:              "Mensa {day} fino a Pasqua",
			MealBillMonth:               "Mensa {month} {year}",
			MealBillQuarter:             "Mensa, {quarter}º trimestre {year}",
			LunchWeekTitle:              "Iscrizioni al pranzo",
			LunchWeekFile:               "pranzo",
			LunchWeekOf:                 "Settimana del {date}, secondo le iscrizioni, senza le assenze",
			LunchWeekNone:               "Niente pranzo",
			LunchWeekPortion:            "1 porzione",
			LunchWeekPortions:           "{n} porzioni",
			LunchWeekStaff:              "Team di accompagnamento",
			LunchWeekNoLevel:            "Senza livello",
			LunchWeekOwn:                "Pranzo proprio",
			LunchWeekLegend:             "Pranzo proprio: presente a mezzogiorno, senza iscrizione, non nelle porzioni.",
			LunchWeekFoot:               "Confidenziale. Distruggere dopo l’uso.",
			LunchWeekAsk:                "Senza cifre, perché non ci sono tutti i bambini di questa lista. {name} conosce i numeri.",
			MealBillFlat:                "Mensa, forfait {month} {year}",
			MealBillFlatDay:             "1 giorno alla settimana",
			MealBillFlatDays:            "{n} giorni alla settimana",
			NoticeMealWaivedMonth:       "La mensa di {student} in {after} non viene fatturata.",
			NoticeMealWeekly:            "Dal {subject} il tuo pranzo è iscritto ogni settimana: {after}.",
			NoticeMealWeeklyChanged:     "Il tuo pranzo cambia dal {subject}: {after} invece di {before}.",
			NoticeMealWeeklyEnds:        "Il tuo pranzo settimanale termina: dal {subject} non c’è più un’iscrizione.",
			NoticeMealOwnAdded:          "La segreteria ti ha iscritto/a al pranzo del {after}.",
			NoticeMealOwnCancelled:      "La segreteria ha annullato il tuo pranzo del {after}.",
			NoticeMealOwnGuestCancelled: "La segreteria ha annullato il pranzo del tuo ospite del {after}.",
			LunchWeekOfSite:             "tutta la sede",
			LunchWeekOfAll:              "tutta la scuola",
			MealBillGoodwill:            "Mensa, condono",
			MealBillMore:                "{line}, pasti aggiuntivi",
			MealBillFewer:               "{line}, accredito",
		},
		En: {
			NoticeTopicMeals:            "School lunch",
			NoticeMealSubscribed:        "{student} is signed up for lunch from {subject}: {after}.",
			NoticeMealCancelled:         "{student}’s meal on {after} is cancelled.",
			NoticeMealChanged:           "{student}’s lunch subscription changes from {subject}: {after}.",
			NoticeMealAdded:             "{student} is signed up for lunch on {after}.",
			NoticeMealWithdrawn:         "The lunch subscription of {student} from {after} is called off.",
			NoticeMealMoved:             "{student} eats at the site {after} from {subject}, the site of the new class.",
			NoticeMealMovedDays:         "{student} eats at the site {after} from {subject}, the site of the new class. There is no lunch on these days there: {days}.",
			NoticeMealHalfDays:          "The half-days of {student} change from {subject}. On these days a half-day falls away and lunch is booked: {after}. Please decide whether the subscription stays like this; it does not change by itself.",
			NoticeMealHalfDaysMidday:    "The half-days of {student} change from {subject}. On these days a half-day or the midday falls away and lunch is booked: {after}. Please decide whether the subscription stays like this; it does not change by itself.",
			HalfDaysMealsStay:           "The subscription stays as it is: {days}.",
			HalfDaysMealsHit:            "On these days a half-day falls away and lunch is booked: {days}. The subscription does not change by itself.",
			HalfDaysMealsHitMidday:      "On these days a half-day or the midday falls away and lunch is booked: {days}. The subscription does not change by itself.",
			MealsAbsent:                 "Cancelled: {days}.",
			MealsAbsentStays:            "Stays booked because only part of the day is missed: {days}. If the child does not eat then, cancel the meal under Lunch.",
			MealsAbsentLate:             "The cutoff of the lunch ({time}) has passed.",
			MealsMoreDays:               "{days} and {n} more days",
			NoticeMealWithReduction:     "Reduction: {percent} %.",
			NoticeMealWithoutReduction:  "There is no reduction any more.",
			MealBillStaff:               "Lunch, staff",
			MealBillGuest:               "Lunch, guest",
			MealBillSingle:              "Lunch, single meal",
			NoticeMealEnded:             "Lunch for {student}: the subscription ends on {after}.",
			NoticeMealYearFirst:         "Lunch for {student}: the dates of the school year changed, and the subscription now begins on {after}.",
			NoticeMealYear:              "Lunch for {student}: the dates of the school year changed, and the subscription now runs until {after}.",
			NoticeMealResumed:           "Lunch for {student}: the subscription no longer ends on {after}, it goes on.",
			NoticeMealReduced:           "Reduction on {student}’s lunch from {subject}: {after} %.",
			NoticeMealReductionRemoved:  "{student}’s lunch has no reduction any more from {subject}.",
			MealBillOf:                  "{n} of {m} meals",
			MealBillReduction:           "{percent} % reduction ({amount})",
			NoticeMealWaived:            "{student}’s cancelled meal on {after} is not billed.",
			NoticeMealMessage:           "Message: “{message}”",
			MealBillYear:                "Lunch {day}, school year",
			MealBillChristmas:           "Lunch {day} until Christmas",
			MealBillEaster:              "Lunch {day} until Easter",
			MealBillMonth:               "Lunch {month} {year}",
			MealBillQuarter:             "Lunch, quarter {quarter} {year}",
			LunchWeekTitle:              "Lunch registrations",
			LunchWeekFile:               "lunch",
			LunchWeekOf:                 "Week of {date}, as registered, without absences",
			LunchWeekNone:               "No lunch",
			LunchWeekPortion:            "1 portion",
			LunchWeekPortions:           "{n} portions",
			LunchWeekStaff:              "Care team",
			LunchWeekNoLevel:            "Without a level",
			LunchWeekOwn:                "Own food",
			LunchWeekLegend:             "Own food: there at midday, not registered, not in the portions.",
			LunchWeekFoot:               "Confidential. Destroy after use.",
			LunchWeekAsk:                "Without numbers, because not every child of this list is on it. {name} knows them.",
			MealBillFlat:                "Lunch, flat rate {month} {year}",
			MealBillFlatDay:             "1 weekday",
			MealBillFlatDays:            "{n} weekdays",
			NoticeMealWaivedMonth:       "{student}’s lunch in {after} is not billed.",
			NoticeMealWeekly:            "From {subject} you are signed up for lunch every week: {after}.",
			NoticeMealWeeklyChanged:     "Your lunch changes from {subject}: {after} instead of {before}.",
			NoticeMealWeeklyEnds:        "Your weekly lunch ends: from {subject} you are no longer signed up.",
			NoticeMealOwnAdded:          "The school office signed you up for lunch on {after}.",
			NoticeMealOwnCancelled:      "The school office cancelled your lunch on {after}.",
			NoticeMealOwnGuestCancelled: "The school office cancelled the lunch of your guest on {after}.",
			LunchWeekOfSite:             "whole site",
			LunchWeekOfAll:              "whole school",
			MealBillGoodwill:            "Lunch, goodwill",
			MealBillMore:                "{line}, more meals",
			MealBillFewer:               "{line}, credit",
		},
	}
}
