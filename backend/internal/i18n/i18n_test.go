package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

func placeholders(text string) string {
	set := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		set[m[1]] = true
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// The parity gate of the server's catalogs (ADR-15): every key in all four locales, no empty text,
// the same placeholders, and de-CH without the sharp s.
func TestCatalogs_parity(t *testing.T) {
	reference := catalogs()[DeCH]
	if len(reference) == 0 {
		t.Fatal("the de-CH catalog is empty")
	}
	if len(catalogs()) != len(Locales) {
		t.Fatalf("%d catalogs for %d locales", len(catalogs()), len(Locales))
	}
	for _, locale := range Locales {
		catalog := catalogs()[locale]
		for key, text := range reference {
			got, ok := catalog[key]
			switch {
			case !ok:
				t.Errorf("%s: key %q is missing", locale, key)
			case strings.TrimSpace(got) == "":
				t.Errorf("%s: %q is empty", locale, key)
			case placeholders(got) != placeholders(text):
				t.Errorf("%s: %q has the placeholders {%s}, de-CH has {%s}", locale, key, placeholders(got), placeholders(text))
			}
		}
		for key := range catalog {
			if _, ok := reference[key]; !ok {
				t.Errorf("%s: key %q is not in de-CH", locale, key)
			}
		}
	}
	for key, text := range reference {
		if strings.ContainsRune(text, '\u00df') {
			t.Errorf("de-CH: %q holds a sharp s; Swiss German writes ss", key)
		}
	}
}

// A function of texts that sources does not name would leave its keys without a text in every language alike, which the parity does not see.
func TestSources_complete(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	made := regexp.MustCompile(`(?m)^func (\w+)\(\) map\[Locale\]map\[Key\]string \{`)
	raw, err := os.ReadFile("i18n.go")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(raw), "var sources = ")
	list, _, _ = strings.Cut(list, "}\n")
	found := 0
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range made.FindAllStringSubmatch(string(text), -1) {
			found++
			if !strings.Contains(list, "\t"+m[1]+",\n") {
				t.Errorf("%s: sources in i18n.go lacks %s", file, m[1])
			}
		}
	}
	if found < len(sources) {
		t.Errorf("%d functions found for %d sources", found, len(sources))
	}
}

func TestT(t *testing.T) {
	got := T(FrCH, MailMagicLinkSubject, map[string]string{"school": "Spiel-Schule"})
	if got != "Ton lien de connexion pour Spiel-Schule" {
		t.Fatalf("T: %q", got)
	}
	body := T(DeCH, MailMagicLinkBody, map[string]string{"first_name": "Mirjam", "school": "Spiel-Schule", "link": "https://schule.example.ch/login/confirm#abc"})
	for _, want := range []string{"Hallo Mirjam\n", "bei Spiel-Schule an:", "\nhttps://schule.example.ch/login/confirm#abc\n", "10 Minuten gültig und funktioniert einmal"} {
		if !strings.Contains(body, want) {
			t.Errorf("the body lacks %q:\n%s", want, body)
		}
	}
	if placeholder.MatchString(body) {
		t.Errorf("a placeholder was not filled:\n%s", body)
	}
	// Without params the text comes back as it is; an unknown key comes back as the key.
	if got := T(En, MailMagicLinkSubject, nil); got != "Your sign-in link for {school}" {
		t.Errorf("T without params: %q", got)
	}
	if got := T(En, "mail.unknown", nil); got != "mail.unknown" {
		t.Errorf("T of an unknown key: %q", got)
	}
	// A locale without a catalog falls back to the default.
	if got := T("rm", MailMagicLinkSubject, map[string]string{"school": "S"}); got != "Dein Anmeldelink für S" {
		t.Errorf("T of an unknown locale: %q", got)
	}
}

func TestParse(t *testing.T) {
	for tag, want := range map[string]Locale{"de-CH": DeCH, "fr-CH": FrCH, "it-CH": ItCH, "en": En, "": DeCH, "rm": DeCH, "FR-ch": DeCH} {
		if got := Parse(tag); got != want {
			t.Errorf("Parse(%q) = %s, want %s", tag, got, want)
		}
	}
}
