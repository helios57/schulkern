package yearreport

import (
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/i18n"
)

func date(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

// Every placeholder in the four languages, for sie, er and the first name (YEAR-REPORT §2; REQ-CUST-ACAD-070; UJ-02.S83, E93, E95).
func TestFill(t *testing.T) {
	child := func(sex string, tick bool) facts {
		return facts{first: "Levin", last: "Kaufmann", form: formOf(sex, tick), school: "Spiel-Schule", year: "2026/27", birth: date(2015, time.April, 1), entered: date(2023, time.August, 16)}
	}
	for _, c := range []struct {
		name, text string
		lang       i18n.Locale
		facts      facts
		want       string
	}{
		{"the opening", "{Vorname} {Name} kam am {Eintrittsdatum} an unsere Schule ({Schule}).", i18n.DeCH, child("M", false), "Levin Kaufmann kam am 16. August 2023 an unsere Schule (Spiel-Schule)."},
		{"er", "{sie/er} lernte, wie {sie/er} wollte. {sie/er} plante {ihre/seine/die} Woche.", i18n.DeCH, child("M", false), "Er lernte, wie er wollte. Er plante seine Woche."},
		{"sie", "{sie/er} lernte. Dann, sagte {sie/er}, {ihre/seine/die} Ziele!  {ihre/seine/die} Woche?", i18n.DeCH, child("F", false), "Sie lernte. Dann, sagte sie, ihre Ziele!  Ihre Woche?"},
		{"the tick wins over the sex", "{sie/er} plante {ihre/seine/die} Woche, und wir ermunterten {sie/ihn/Vorname}.", i18n.DeCH, child("M", true), "Levin plante die Woche, und wir ermunterten Levin."},
		{"no sex is the first name", "Hier war {sie/er}.", i18n.DeCH, child("", false), "Hier war Levin."},
		{"the address", "{Anrede} {Vorname} {Name} wurde am {Geburtsdatum} geboren und ist seit {Eintritt Monat Jahr} an unserer Schule.", i18n.DeCH, child("M", false),
			"Herr Levin Kaufmann wurde am 1. April 2015 geboren und ist seit August 2023 an unserer Schule."},
		{"no address, no space too many", "{Anrede} {Vorname} {Name} im Jahr {Schuljahr}, wie {Anrede} {Name}.", i18n.DeCH, child("F", true), "Levin Kaufmann im Jahr 2026/27, wie Kaufmann."},
		{"French, il", "{elle/il} a participé après avoir été {encouragée/encouragé/encouragé·e}, {qu'elle/qu'il/que Prénom} dise.", i18n.FrCH, child("M", false),
			"Il a participé après avoir été encouragé, qu'il dise."},
		{"French, the first name", "{Civilité} {Prénom} {Nom}, {née/né/né·e} le {Date de naissance}, {qu'elle/qu'il/que Prénom} dise, depuis {Mois d'entrée} à {École}, {Année scolaire}.", i18n.FrCH,
			child("M", true), "Levin Kaufmann, né·e le 1er avril 2015, que Levin dise, depuis août 2023 à Spiel-Schule, 2026/27."},
		{"French, elle", "{Civilité} {Prénom} depuis le {Date d'entrée}", i18n.FrCH, child("F", false), "Madame Levin depuis le 16 août 2023"},
		{"Italian", "{Titolo} {Nome} {Cognome}, {nata/nato/nato·a} il {Data di nascita}, a {Scuola} dal {Data d'entrata}, da {Mese d'entrata}, {Anno scolastico}; {lei/lui}", i18n.ItCH, child("M", false),
			"Signor Levin Kaufmann, nato il 1° aprile 2015, a Spiel-Schule dal 16 agosto 2023, da agosto 2023, 2026/27; lui"},
		{"Italian, the word for the first name", "quando {l'abbiamo incoraggiata/l'abbiamo incoraggiato/abbiamo incoraggiato Nome}. {lei/lui}", i18n.ItCH, child("", false), "quando abbiamo incoraggiato Levin. Levin"},
		{"English", "{Title} {First name} {Last name} was born on {Date of birth}, at {School} since {Start date} ({Start month}, {School year}). {she/he} planned {her/his/the} week.", i18n.En, child("F", false),
			"Ms Levin Kaufmann was born on 1 April 2015, at Spiel-Schule since 16 August 2023 (August 2023, 2026/27). She planned her week."},
		{"the first-name word beside other words", "{a/b/«Vorname», also Vorname}", i18n.DeCH, child("", false), "«Levin», also Levin"},
		{"a quotation begins a sentence", "Sagte: «gut». «{sie/er} kam.»", i18n.DeCH, child("F", false), "Sagte: «gut». «Sie kam.»"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := checkText(c.lang, c.text, maxText, false); err != nil {
				t.Fatal(err)
			}
			spans, miss := fill(c.lang, c.text, c.facts)
			if got := plain(spans); got != c.want || miss.any() {
				t.Errorf("%q, want %q (%+v)", got, c.want, miss)
			}
		})
	}
}

// What Schulkern put in is marked, the words of the school are not; a missing day is said and never guessed.
func TestFill_spansAndMissing(t *testing.T) {
	spans, _ := fill(i18n.DeCH, "Hallo {Vorname}!", facts{first: "Julia"})
	if len(spans) != 3 || spans[0].filled || !spans[1].filled || spans[1].text != "Julia" || spans[2].filled {
		t.Errorf("%+v", spans)
	}
	for text, want := range map[string]missing{
		"seit dem {Eintrittsdatum}":      {entered: true},
		"seit {Eintritt Monat Jahr}":     {entered: true},
		"geboren am {Geburtsdatum}":      {birth: true},
		"{Vorname} ohne Datum":           {},
		"{Geburtsdatum}{Eintrittsdatum}": {birth: true, entered: true},
	} {
		if _, miss := fill(i18n.DeCH, text, facts{first: "Julia"}); miss != want {
			t.Errorf("%q: %+v", text, miss)
		}
	}
}

// What is wrong with a text is said with the way out (UJ-02.S81).
func TestCheckText(t *testing.T) {
	for text, want := range map[string]string{
		"freute sich über {Vornahme}s Erfolge.":     "unknown:{Vornahme}:{Vorname}",
		"freute sich über {ihre/seine} Erfolge.":    "third_form:{ihre/seine}",
		"freute sich über {ihre/seine/die} Erfolge": "",
		"am {geburtsdatum}":                         "unknown:{geburtsdatum}:{Geburtsdatum}",
		"eine {Klammer":                             "brace",
		"eine Klammer}":                             "brace",
		"zwei {offene {Vorname}":                    "brace",
		"{//}":                                      "unknown:{//}:{Name}",
		"  ":                                        "empty",
		"zu lang ist dieser Satz":                   "",
	} {
		err := checkText(i18n.DeCH, text, 60, false)
		if got := ""; err != nil {
			got = err.Error()
			if got != want {
				t.Errorf("%q: %s, want %s", text, got, want)
			}
		} else if got != want {
			t.Errorf("%q passed, want %s", text, want)
		}
	}
	if err := checkText(i18n.DeCH, "Länger als erlaubt", 17, false); err == nil || err.Error() != "too_long" {
		t.Error(err)
	}
	if err := checkText(i18n.DeCH, "", 17, true); err != nil {
		t.Error(err)
	}
	// A saved text that no longer parses is shown as it stands.
	if spans, _ := fill(i18n.DeCH, "{", facts{}); plain(spans) != "{" {
		t.Error(spans)
	}
}

// Every text of the starting templates is complete, parses in its language and fills in for each form.
func TestStarts(t *testing.T) {
	for id, s := range starts {
		for _, l := range i18n.Locales {
			for _, must := range []texts{s.title, s.guide} {
				if must.in(l) == "" {
					t.Errorf("%v: a text is missing in %s", id, l)
				}
			}
			if tooLong(s.guide.in(l), maxGuide) || tooLong(s.title.in(l), maxTitle) {
				t.Errorf("%v %s: too long", id, l)
			}
			for _, sec := range s.sections {
				for _, b := range sec.blocks {
					if b.name.in(l) == "" {
						t.Errorf("%v: a block without a name in %s", id, l)
					}
					if err := checkText(l, b.text.in(l), maxText, true); err != nil {
						t.Errorf("%v %s %q: %v", id, l, b.text.in(l), err)
					}
					for _, x := range b.sentences {
						if err := checkText(l, x.in(l), maxSentence, false); err != nil {
							t.Errorf("%v %s %q: %v", id, l, x.in(l), err)
						}
						for _, f := range []form{formFirstName, formShe, formHe} {
							spans, _ := fill(l, beginsWith(l, b.begins, x.in(l)), facts{first: "Kim", form: f})
							if got := plain(spans); got == "" || got[0] == ' ' || got[0] >= 'a' && got[0] <= 'z' {
								t.Errorf("%s: %q", l, got)
							}
						}
					}
				}
			}
		}
	}
}
