package letters

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/households"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The placeholders: the closed list of the words that can stand in braces, the same in every language of a template. What stands for one is of the child, of the school
// year, of the trial or of the person who signs; those of fields come from the directory of the data of a child.
const (
	wordFirst    = "Vorname"
	wordLast     = "Name"
	wordBirth    = "Geburtsdatum"
	wordClass    = "Klasse"
	wordSchool   = "Schule"
	wordYear     = "Schuljahr"
	wordSite     = "Standort"
	wordTrial    = "Schnupperdaten"
	wordEntry    = "Eintrittsdatum"
	wordLastDay  = "Letzter Schultag"
	wordGreeting = "Briefanrede"
	wordLeader   = "Name Schulleitung"
	wordFunction = "Funktion"
	wordDate     = "Datum"
)

var (
	words = []string{wordFirst, wordLast, wordBirth, wordClass, wordSchool, wordYear, wordSite, wordTrial, wordEntry, wordLastDay, wordGreeting, wordLeader, wordFunction, wordDate}
	// fields are the words that a field of a child stands for.
	fields = map[string]string{"core.birth_date": wordBirth, childdata.KeyClass: wordClass}
	braces = regexp.MustCompile(`\{([^{}\n]*)\}`)
)

// used are the placeholders of the texts, each once; INVALID_ARGUMENT "placeholder:<word>" for one that does not exist.
func used(texts ...string) ([]string, error) {
	var out []string
	for _, text := range texts {
		for _, m := range braces.FindAllStringSubmatch(text, -1) {
			if !slices.Contains(words, m[1]) {
				return nil, command.Invalid("placeholder:" + m[1])
			}
			if !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	return out, nil
}

// fill puts the values in the place of the words; a word without one stays in its braces.
func fill(text string, values map[string]string) string {
	return braces.ReplaceAllStringFunc(text, func(s string) string {
		if v := values[s[1:len(s)-1]]; v != "" {
			return v
		}
		return s
	})
}

// say is a text of the program in the language of the letter, with pairs of a name and what stands for it.
func say(l i18n.Locale, key i18n.Key, pairs ...string) string {
	params := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		params[pairs[i]] = pairs[i+1]
	}
	return i18n.T(l, key, params)
}

// dayNumber is the day of the month as it stands before a month.
func dayNumber(l i18n.Locale, t time.Time) string {
	if t.Day() == 1 {
		return say(l, i18n.LetterFirstOf)
	}
	if l == i18n.DeCH {
		return strconv.Itoa(t.Day()) + "."
	}
	return strconv.Itoa(t.Day())
}

// day is a date in words: "3. März 2027".
func day(l i18n.Locale, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return say(l, i18n.LetterDay, "day", dayNumber(l, t), "month", i18n.T(l, i18n.MealMonth(int(t.Month())), nil), "year", strconv.Itoa(t.Year()))
}

// days are the trial days as they stand in a sentence: "vom 3. bis 5. März 2027", "am 3. März 2027".
func days(l i18n.Locale, first, last time.Time) string {
	switch {
	case first.IsZero():
		return ""
	case first.Equal(last):
		return say(l, i18n.LetterDayOne, "day", day(l, first))
	case first.Year() == last.Year() && first.Month() == last.Month():
		return say(l, i18n.LetterDaysMonth, "first", dayNumber(l, first), "last", dayNumber(l, last), "month", i18n.T(l, i18n.MealMonth(int(last.Month())), nil), "year", strconv.Itoa(last.Year()))
	}
	return say(l, i18n.LetterDays, "first", day(l, first), "last", day(l, last))
}

// salutation greets the recipients: a family by its name when they share it, otherwise each by her name; without recipients the parents as the office wrote them.
func salutation(l i18n.Locale, to []households.Guardian, parents string) string {
	if len(to) == 0 {
		if parents == "" {
			return ""
		}
		return say(l, i18n.LetterGreeting, "names", parents)
	}
	if len(to) > 1 && !slices.ContainsFunc(to, func(g households.Guardian) bool { return g.Last != to[0].Last }) {
		return say(l, i18n.LetterFamily, "name", to[0].Last)
	}
	return say(l, i18n.LetterGreeting, "names", joined(l, to))
}

// joined are the names of the recipients in one line: "Anna und Peter Muster" for two who share the last name.
func joined(l i18n.Locale, to []households.Guardian) string {
	if len(to) == 0 {
		return ""
	}
	same := !slices.ContainsFunc(to, func(g households.Guardian) bool { return g.Last != to[0].Last })
	var names []string
	for i, g := range to {
		if same && i < len(to)-1 {
			names = append(names, g.First)
			continue
		}
		names = append(names, g.Name())
	}
	last := len(names) - 1
	if last == 0 {
		return names[0]
	}
	return strings.Join(names[:last], ", ") + say(l, i18n.LetterAnd) + names[last]
}
