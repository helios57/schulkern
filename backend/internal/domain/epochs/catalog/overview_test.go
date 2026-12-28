package catalog_test

import (
	"context"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// UJ-02.S127: the text of the program holds until the school wrote one, in the language of the reader; an empty one leaves no box.
func TestExplanation(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	read := func(l i18n.Locale) string {
		t.Helper()
		text, err := catalog.Explanation(ctx, s.pool, l)
		if err != nil {
			t.Fatal(err)
		}
		out := text.GetTitle()
		for _, b := range text.GetBlocks() {
			for _, r := range b.Runs {
				out += "|" + r.Text
			}
		}
		return out
	}
	for l, want := range map[i18n.Locale]string{"de-CH": "mindestens 60 %", "fr-CH": "une époque", "it-CH": "si chiama epoca", "en": "called an epoch"} {
		if got := read(l); !strings.Contains(got, want) || strings.ContainsAny(got, "{}") {
			t.Errorf("%s: %q", l, got)
		}
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO overview_settings (title, body, pass_percent, updated_at) VALUES ('Titel', 'Ab {Mindestprozent} %.', 70, $1)`, s.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if got := read("fr-CH"); got != "Titel|Ab 70 %." {
		t.Errorf("the words of the school: %q", got)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE overview_settings SET body = ''`); err != nil {
		t.Fatal(err)
	}
	if got := read("de-CH"); got != "" {
		t.Errorf("an empty text: %q", got)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := catalog.Explanation(gone, s.pool, "en"); err == nil {
		t.Error("a failed read says nothing")
	}
}
