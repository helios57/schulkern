package notify

import (
	"testing"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The notices of the personal API keys (slice 1D.20; UJ-17.S86): a key revoked by the school admin, and the access
// narrowed so the reader's keys stop working. Both are about the reader's own account and link to her keys.
func TestRenderAPIKeys(t *testing.T) {
	by := By(i18n.DeCH, nil, "Karin", "Tobler", authz.RoleSchoolAdmin)
	if by != "Karin Tobler (Schulleitung)" {
		t.Fatalf("By: %q", by)
	}
	got := renderAPIKeyRevoked(i18n.DeCH, View{Params: Params{Subject: "Unterrichtsplanung"}, By: by})
	if got.What != "Dein API-Schlüssel «Unterrichtsplanung» wurde von Karin Tobler (Schulleitung) widerrufen." || got.Link != APIKeysPath || got.Topic != "API-Zugang" {
		t.Errorf("revoked: %+v", got)
	}
	for after, want := range map[string]string{
		"off":   "Die Schule hat den API-Zugang ausgeschaltet. Deine API-Schlüssel wirken nicht mehr.",
		"staff": "Die Schule hat den API-Zugang auf Mitarbeitende beschränkt. Deine API-Schlüssel wirken nicht mehr.",
	} {
		if got := renderAPIAccess(i18n.DeCH, View{Params: Params{Before: "all", After: after}}); got.What != want || got.Link != APIKeysPath {
			t.Errorf("%s: %+v", after, got)
		}
	}
	if got := renderAPIAccess(i18n.En, View{Params: Params{After: "off"}}); got.What != "The school switched the API access off. Your API keys no longer work." {
		t.Errorf("en: %+v", got)
	}
	r := NewRegistry()
	for _, kind := range []string{KindAPIKeyRevoked, KindAPIAccessNarrowed} {
		if renderer, ok := r.lookup(kind); !ok || renderer.AboutStudent {
			t.Errorf("%s: %+v %v", kind, renderer, ok)
		}
	}
}
