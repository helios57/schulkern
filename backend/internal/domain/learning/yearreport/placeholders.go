package yearreport

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Placeholders in the texts of a template (YEAR-REPORT §2; REQ-CUST-ACAD-070, REQ-CUST-GOV-046; UJ-02.S81, S83, E95): words in braces in the
// language of the template that are filled in for one child, and words with three forms, {ihre/seine/die}, for whom sie, er or the
// first name stands. Nothing is ever derived from a name; a missing fact is said, never guessed.

// slot is what a placeholder stands for.
type slot int

const (
	slotFirst slot = iota
	slotLast
	slotPronoun
	slotEntry
	slotSchool
	slotYear
	slotTitle
	slotBirth
	slotEntryMonth
	// The two stand only in the opening sentence of modules.
	slotModules
	slotDuration
	slots
)

// language holds the words of one language.
type language struct {
	// names are the placeholders by slot, without braces.
	names [slots]string
	// firstWord is the word that stands for the first name in the third form.
	firstWord string
	she, he   string
	ms, mr    string
	months    [12]string
	// firstDay is the first of a month: "1er août", "1° agosto".
	firstDay string
	// dot is what follows the day: "15." in German.
	dot string
	// three is the example of a word with three forms, ready are those a text needs most.
	three string
	ready []string
	// schoolYear begins the line of the school year at the head of a report.
	schoolYear string
}

var languages = map[i18n.Locale]language{
	i18n.DeCH: {
		names:     [slots]string{"Vorname", "Name", "sie/er", "Eintrittsdatum", "Schule", "Schuljahr", "Anrede", "Geburtsdatum", "Eintritt Monat Jahr", "Module", "Dauer"},
		firstWord: "Vorname", she: "sie", he: "er", ms: "Frau", mr: "Herr", dot: ".", firstDay: "1.", three: "{ihre/seine/die}",
		ready: []string{"{ihr/ihm/Vorname}", "{sie/ihn/Vorname}", "{ihr/sein/das}", "{ihre/seine/die}", "{Schülerin/Schüler/Schüler:in}"}, schoolYear: "Schuljahr",
		months: [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
	},
	i18n.FrCH: {
		names:     [slots]string{"Prénom", "Nom", "elle/il", "Date d'entrée", "École", "Année scolaire", "Civilité", "Date de naissance", "Mois d'entrée", "Modules", "Durée"},
		firstWord: "Prénom", she: "elle", he: "il", ms: "Madame", mr: "Monsieur", firstDay: "1er", three: "{encouragée/encouragé/encouragé·e}",
		ready: []string{"{elle/lui/Prénom}", "{une/un/un·e}", "{attentive/attentif/attentif·ve}", "{encouragée/encouragé/encouragé·e}", "{écolière/écolier/élève}"}, schoolYear: "Année scolaire",
		months: [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
	},
	i18n.ItCH: {
		names:     [slots]string{"Nome", "Cognome", "lei/lui", "Data d'entrata", "Scuola", "Anno scolastico", "Titolo", "Data di nascita", "Mese d'entrata", "Moduli", "Durata"},
		firstWord: "Nome", she: "lei", he: "lui", ms: "Signora", mr: "Signor", firstDay: "1°", three: "{nata/nato/nato·a}",
		ready: []string{"{lei/lui/Nome}", "{una/un/un·a}", "{attenta/attento/attento·a}", "{incoraggiata/incoraggiato/incoraggiato·a}", "{allieva/allievo/allievo·a}"}, schoolYear: "Anno scolastico",
		months: [12]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"},
	},
	i18n.En: {
		names:     [slots]string{"First name", "Last name", "she/he", "Start date", "School", "School year", "Title", "Date of birth", "Start month", "Modules", "Duration"},
		firstWord: "First name", she: "she", he: "he", ms: "Ms", mr: "Mr", firstDay: "1", three: "{her/his/their}",
		ready: []string{"{her/him/First name}", "{her/his/their}", "{herself/himself/themselves}", "{girl/boy/child}"}, schoolYear: "School year",
		months: [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	},
}

// form is how a text speaks of a child: sie, er, or her first name.
type form int

const (
	formFirstName form = iota
	formShe
	formHe
)

// formOf takes the form from the sex of the master data; the tick, or no sex, is the first name.
func formOf(sex string, firstName bool) form {
	switch {
	case firstName:
		return formFirstName
	case sex == "F":
		return formShe
	case sex == "M":
		return formHe
	}
	return formFirstName
}

// facts are what the placeholders are filled with; a nil day is unknown.
type facts struct {
	first, last    string
	form           form
	school, year   string
	birth, entered *time.Time
	// modules are those an opening sentence speaks of.
	modules []people.AttendedModule
	// listed: also a single module is named with its epochs.
	listed bool
}

// span is a stretch of a filled text: words as they were written, or filled in.
type span struct {
	text   string
	filled bool
}

func plain(spans []span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.text)
	}
	return b.String()
}

// missing says which facts a text waits for.
type missing struct{ birth, entered bool }

func (m missing) any() bool { return m.birth || m.entered }

// date is a day in words: "15. August 2022", "15 août 2022".
func (l language) date(t time.Time) string {
	day := strconv.Itoa(t.Day()) + l.dot
	if t.Day() == 1 {
		day = l.firstDay
	}
	return day + " " + l.month(t)
}

// month is a month with its year: "August 2022".
func (l language) month(t time.Time) string {
	return l.months[t.Month()-1] + " " + strconv.Itoa(t.Year())
}

// token is a piece of a template's text: words, or what stands in a pair of braces.
type token struct {
	words string
	brace bool
	// slot is the placeholder; -1 for a word with three forms.
	slot  slot
	three [3]string
}

const threeForms slot = -1

// textError is what is wrong with a text of a template; the page says it next to the line.
type textError struct{ code string }

func (e textError) Error() string { return e.code }

// parse reads a text of a template in its language.
func parse(lang i18n.Locale, text string) ([]token, error) {
	l := languages[lang]
	var out []token
	for text != "" {
		open := strings.IndexAny(text, "{}")
		if open < 0 {
			return append(out, token{words: text}), nil
		}
		if open > 0 {
			out = append(out, token{words: text[:open]})
		}
		if text[open] == '}' {
			return nil, textError{"brace"}
		}
		text = text[open+1:]
		end := strings.IndexAny(text, "{}")
		if end < 0 || text[end] == '{' {
			if end > 0 && strings.Count(text[:end], "/") == 2 {
				// "{ihre/seine/{Vorname}}": in the third part the word stands without braces.
				return nil, textError{"first_word:{" + text[:end] + "}:" + l.firstWord + ":" + l.three}
			}
			return nil, textError{"brace"}
		}
		name := text[:end]
		text = text[end+1:]
		t, err := l.braces(name)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (l language) braces(name string) (token, error) {
	for s, n := range l.names {
		if name == n {
			return token{brace: true, slot: slot(s)}, nil
		}
	}
	parts := strings.Split(name, "/")
	switch {
	case len(parts) == 3 && strings.TrimSpace(strings.Join(parts, "")) != "":
		// In the third part the word for the first name stands for it, but only alone: "Vornames" would be printed as it is.
		if w := strings.Count(parts[2], l.firstWord); w != l.firstNames(parts[2]) {
			return token{}, textError{"first_word:{" + name + "}:" + l.firstWord + ":" + l.three}
		}
		return token{brace: true, slot: threeForms, three: [3]string{parts[0], parts[1], parts[2]}}, nil
	case len(parts) == 2:
		return token{}, textError{"third_form:{" + name + "}"}
	}
	return token{}, textError{"unknown:{" + name + "}:{" + l.nearest(name) + "}"}
}

// nearest is the placeholder whose name differs least from the one typed.
func (l language) nearest(name string) string {
	best, least := l.names[0], -1
	for _, n := range l.names {
		if d := distance(strings.ToLower(name), strings.ToLower(n)); least < 0 || d < least {
			best, least = n, d
		}
	}
	return best
}

// distance is the edit distance of two words.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(x); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(y); j++ {
			cost := diagonal
			if x[i-1] != y[j-1] {
				cost++
			}
			diagonal = row[j]
			row[j] = min(cost, row[j]+1, row[j-1]+1)
		}
	}
	return row[len(y)]
}

// checkText checks a text of a template: at most `most` characters, every pair of braces known, and not empty unless it may be.
func checkText(lang i18n.Locale, text string, most int, mayBeEmpty bool) error {
	switch {
	case strings.TrimSpace(text) == "" && !mayBeEmpty:
		return textError{"empty"}
	case utf8.RuneCountInString(text) > most:
		return textError{"too_long"}
	}
	_, err := parse(lang, text)
	if err != nil {
		return err
	}
	return onlyInOpenings(lang, text)
}

// onlyInOpenings refuses the modules and their duration where nobody knows of which modules it speaks.
func onlyInOpenings(lang i18n.Locale, text string) error {
	l := languages[lang]
	for _, s := range []slot{slotModules, slotDuration} {
		if name := "{" + l.names[s] + "}"; strings.Contains(text, name) {
			return textError{"opening_only:" + name}
		}
	}
	return nil
}

// checkOpening checks the opening sentence of modules; an empty one leaves it out.
func checkOpening(lang i18n.Locale, text string) error {
	if utf8.RuneCountInString(text) > maxSentence {
		return textError{"too_long"}
	}
	_, err := parse(lang, text)
	return err
}

// beginsWith puts the beginning of a sentence of a list before it.
func beginsWith(lang i18n.Locale, begin, sentence string) string {
	l := languages[lang]
	switch begin {
	case beginFirstName:
		return "{" + l.names[slotFirst] + "} " + sentence
	case beginPronoun:
		return "{" + l.names[slotPronoun] + "} " + sentence
	}
	return sentence
}

// fill fills a text of a template in for a child. A form of address that is left out takes the space after it along. A placeholder at
// the beginning of the text or after the end of a sentence begins with a capital letter.
func fill(lang i18n.Locale, text string, f facts) ([]span, missing) {
	tokens, err := parse(lang, text)
	if err != nil {
		// Saved texts were checked; whatever does not parse is shown as it is.
		return []span{{text: text}}, missing{}
	}
	l := languages[lang]
	var out []span
	var miss missing
	begins, eat := true, false
	add := func(s string, filled bool) {
		if s == "" {
			return
		}
		if filled && begins {
			r, n := utf8.DecodeRuneInString(s)
			s = string(unicode.ToUpper(r)) + s[n:]
		}
		out = append(out, span{text: s, filled: filled})
		begins = endsSentence(s, begins)
	}
	for _, t := range tokens {
		if !t.brace {
			words := t.words
			if eat {
				words = strings.TrimPrefix(words, " ")
			}
			eat = false
			add(words, false)
			continue
		}
		eat = false
		switch t.slot {
		case threeForms:
			add(l.agree(t.three, f), true)
		case slotFirst:
			add(f.first, true)
		case slotLast:
			add(f.last, true)
		case slotPronoun:
			add([]string{f.first, l.she, l.he}[f.form], true)
		case slotTitle:
			title := []string{"", l.ms, l.mr}[f.form]
			eat = title == ""
			add(title, true)
		case slotSchool:
			add(f.school, true)
		case slotYear:
			add(f.year, true)
		case slotModules:
			add(spells[lang].named(f.modules, f.listed), true)
		case slotDuration:
			add(spells[lang].duration(f.modules), true)
		case slotBirth:
			if f.birth == nil {
				miss.birth = true
				continue
			}
			add(l.date(*f.birth), true)
		case slotEntry, slotEntryMonth:
			switch {
			case f.entered == nil:
				miss.entered = true
			case t.slot == slotEntry:
				add(l.date(*f.entered), true)
			default:
				add(l.month(*f.entered), true)
			}
		}
	}
	return out, miss
}

// firstNames counts where the word for the first name stands alone.
func (l language) firstNames(part string) int {
	const mark = "\x00"
	return strings.Count(l.agree([3]string{2: part}, facts{first: mark}), mark)
}

// agree picks one of the three forms; in the third the word for the first name stands for it.
func (l language) agree(three [3]string, f facts) string {
	switch f.form {
	case formShe:
		return three[0]
	case formHe:
		return three[1]
	}
	word, from := three[2], 0
	for {
		i := strings.Index(word[from:], l.firstWord)
		if i < 0 {
			return word
		}
		i += from
		end := i + len(l.firstWord)
		before, _ := utf8.DecodeLastRuneInString(word[:i])
		after, _ := utf8.DecodeRuneInString(word[end:])
		if (i > 0 && unicode.IsLetter(before)) || (end < len(word) && unicode.IsLetter(after)) {
			from = end
			continue
		}
		word = word[:i] + f.first + word[end:]
		from = i + len(f.first)
	}
}

// endsSentence reports whether the next word begins a sentence after s; begins is whether s itself stood at a beginning (spaces and
// opening quotation marks change nothing).
func endsSentence(s string, begins bool) bool {
	for s != "" {
		r, n := utf8.DecodeLastRuneInString(s)
		switch {
		case unicode.IsSpace(r), strings.ContainsRune("«»“”„\"'()", r):
			s = s[:len(s)-n]
			continue
		case r == '.' || r == '!' || r == '?':
			return true
		}
		return false
	}
	return begins
}
