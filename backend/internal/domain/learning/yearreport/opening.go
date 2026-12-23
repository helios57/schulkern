package yearreport

import (
	"slices"
	"strconv"
	"strings"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The opening sentence of the modules a child attended (YEAR-REPORT §3; REQ-CUST-ACAD-072; UJ-02.S84, S85, E81): the school writes one
// sentence for one module and one for several, {Module} and {Dauer} are filled in from the enrolments. It is made at every reading, so it
// follows an enrolment at once until somebody edits it.

// spell are the words a language needs for the epochs of a module.
type spell struct {
	// whole is a module of the whole school year, one of one epoch ({n} its ordinal) and more of several ({n} their number in words).
	whole, one, more string
	// in names the epochs of a module in a list: one of them, or several.
	in, ins string
	and     string
	ordinal func(int) string
	numbers []string
}

var spells = map[i18n.Locale]spell{
	i18n.DeCH: {whole: "während des ganzen Schuljahrs", one: "in der {n} Epoche", more: "während {n} Epochen", in: "in der {n} Epoche", ins: "in der {n} Epoche", and: "und",
		ordinal: func(n int) string { return strconv.Itoa(n) + "." },
		numbers: []string{"zwei", "drei", "vier", "fünf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwölf"}},
	i18n.FrCH: {whole: "durant toute l'année scolaire", one: "durant la {n} époque", more: "durant {n} époques", in: "durant la {n} époque", ins: "durant les {n} époques", and: "et",
		ordinal: func(n int) string {
			if n == 1 {
				return "1re"
			}
			return strconv.Itoa(n) + "e"
		},
		numbers: []string{"deux", "trois", "quatre", "cinq", "six", "sept", "huit", "neuf", "dix", "onze", "douze"}},
	i18n.ItCH: {whole: "per tutto l'anno scolastico", one: "nella {n} epoca", more: "per {n} epoche", in: "nella {n} epoca", ins: "nelle epoche {n}", and: "e",
		ordinal: func(n int) string { return strconv.Itoa(n) + "ª" },
		numbers: []string{"due", "tre", "quattro", "cinque", "sei", "sette", "otto", "nove", "dieci", "undici", "dodici"}},
	i18n.En: {whole: "for the whole school year", one: "in the {n} epoch", more: "for {n} epochs", in: "in the {n} epoch", ins: "in the {n} epochs", and: "and",
		ordinal: func(n int) string {
			switch {
			case n%100 >= 11 && n%100 <= 13:
			case n%10 == 1:
				return strconv.Itoa(n) + "st"
			case n%10 == 2:
				return strconv.Itoa(n) + "nd"
			case n%10 == 3:
				return strconv.Itoa(n) + "rd"
			}
			return strconv.Itoa(n) + "th"
		},
		numbers: []string{"two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}},
}

// list joins words: "a", "a und b", "a, b und c".
func (s spell) list(words []string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " " + s.and + " " + words[n-1]
	}
	return strings.Join(words, "")
}

func (s spell) number(n int) string {
	if n >= 2 && n-2 < len(s.numbers) {
		return s.numbers[n-2]
	}
	return strconv.Itoa(n)
}

// duration is how long a child attended the modules: how many epochs, whichever of them.
func (s spell) duration(modules []people.AttendedModule) string {
	epochs := map[int]bool{}
	whole := false
	for _, m := range modules {
		whole = whole || m.WholeYear
		for _, e := range m.Epochs {
			epochs[e] = true
		}
	}
	switch {
	case whole:
		return s.whole
	case len(epochs) == 1:
		return put(s.one, "{n}", s.ordinal(modules[0].Epochs[0]))
	}
	return put(s.more, "{n}", s.number(len(epochs)))
}

// quoted is the title of a module in the quotation marks of the report.
func quoted(title string) string { return "«" + title + "»" }

// named names the modules: the only one by its title, unless it is listed, several with their epochs.
func (s spell) named(modules []people.AttendedModule, listed bool) string {
	if len(modules) == 1 && !listed {
		return quoted(modules[0].Title)
	}
	var out []string
	for _, m := range modules {
		var epochs []string
		for _, e := range slices.Sorted(slices.Values(m.Epochs)) {
			epochs = append(epochs, s.ordinal(e))
		}
		in := s.in
		if len(epochs) > 1 {
			in = s.ins
		}
		out = append(out, quoted(m.Title)+" "+put(in, "{n}", s.list(epochs)))
	}
	return s.list(out)
}
