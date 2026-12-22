package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// SchoolSource is what the public school endpoints read (internal/core/settings on the pool).
type SchoolSource struct {
	School   func(ctx context.Context) (settings.School, error)
	ThemeCSS func(ctx context.Context) (string, error)
	// Theme is the theme's version and whether the school has a logo; Logo is the logo as PNG, nil for none (slice 5A.1).
	Theme func(ctx context.Context) (*corev1.ThemeState, error)
	Logo  func(ctx context.Context) ([]byte, error)
	// Languages are the languages the school offers and its default one (slice 5A.3).
	Languages func(ctx context.Context) (settings.Languages, error)
	// Testing is what the pages before sign-in show of a test build (the Testversion chip, the demo
	// start page); nil in production, whose /school.json names neither.
	Testing *Testing
	// Providers returns the sign-in providers the login page offers (configured and switched on by
	// the school: "MICROSOFT", "GOOGLE"); nil offers none (a demo instance, slice 1C.4).
	Providers func(ctx context.Context) ([]string, error)
}

// Testing describes a test build in /school.json.
type Testing struct {
	Build string `json:"build"`
	// Demo is true on a demo instance (SCHULKERN_DEMO=1): the pages offer /demo.
	Demo bool `json:"demo"`
	// VideosURL is the tutorial videos' page the demo start page links (SCHULKERN_DEMO_VIDEOS_URL).
	VideosURL string `json:"videos_url,omitempty"`
}

// register adds GET /theme.css, GET /logo.png and GET /school.json. All are public: the
// login page shows the school's name and logo in the school's colours before anyone
// has signed in. They are revalidated with an ETag on every load, so a change
// shows at once and an unchanged answer costs a 304.
func (s SchoolSource) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /theme.css", func(w http.ResponseWriter, r *http.Request) {
		css, err := s.ThemeCSS(r.Context())
		if err != nil {
			writeText(w, http.StatusServiceUnavailable, "not ready")
			return
		}
		revalidated(w, r, "text/css; charset=utf-8", []byte(css))
	})
	mux.HandleFunc("GET /logo.png", func(w http.ResponseWriter, r *http.Request) {
		logo, err := s.Logo(r.Context())
		if err != nil {
			writeText(w, http.StatusServiceUnavailable, "not ready")
			return
		}
		if logo == nil {
			writeText(w, http.StatusNotFound, "not found")
			return
		}
		// Always PNG, whatever was uploaded: the server wrote it itself (settings.CleanLogo).
		revalidated(w, r, "image/png", logo)
	})
	mux.HandleFunc("GET /school.json", func(w http.ResponseWriter, r *http.Request) {
		school, err := s.School(r.Context())
		if err != nil {
			writeText(w, http.StatusServiceUnavailable, "not ready")
			return
		}
		theme, err := s.Theme(r.Context())
		if err != nil {
			writeText(w, http.StatusServiceUnavailable, "not ready")
			return
		}
		languages, err := s.Languages(r.Context())
		if err != nil {
			writeText(w, http.StatusServiceUnavailable, "not ready")
			return
		}
		providers := []string{}
		if s.Providers != nil {
			on, err := s.Providers(r.Context())
			if err != nil {
				writeText(w, http.StatusServiceUnavailable, "not ready")
				return
			}
			providers = append(providers, on...)
		}
		body, _ := json.Marshal(struct {
			Name      string `json:"name"`
			ShortName string `json:"short_name"`
			// The privacy notice the login page links (slice 1B.1); absent without one.
			PrivacyURL string   `json:"privacy_url,omitempty"`
			Testing    *Testing `json:"testing,omitempty"`
			// The sign-in providers of the login page, the school account first (slice 1C.4).
			Providers []string `json:"providers"`
			// The version of the theme and whether GET /logo.png has a logo (slice 5A.1).
			ThemeVersion int64 `json:"theme_version"`
			Logo         bool  `json:"logo"`
			// The scheme a new account starts with (slice 5A.2): the invitation page shows it once she has accepted.
			DefaultScheme string `json:"default_scheme"`
			// The languages the pages offer, and the one a visitor's first page has (slice 5A.3).
			Languages       []i18n.Locale `json:"languages"`
			DefaultLanguage i18n.Locale   `json:"default_language"`
		}{school.Name, school.ShortName, school.PrivacyURL, s.Testing, providers, theme.GetVersion(), theme.GetHasLogo(), schemes[theme.GetTheme().GetDefaultScheme()], languages.Offered, languages.Default})
		revalidated(w, r, "application/json; charset=utf-8", append(body, '\n'))
	})
}

// schemes are the default schemes as the page names them (data-scheme).
var schemes = map[corev1.ThemeScheme]string{
	corev1.ThemeScheme_THEME_SCHEME_DEVICE: "device", corev1.ThemeScheme_THEME_SCHEME_LIGHT: "light", corev1.ThemeScheme_THEME_SCHEME_DARK: "dark",
}

// revalidated serves body with an ETag of its content and no-cache, or 304 when the client has it.
func revalidated(w http.ResponseWriter, r *http.Request, contentType string, body []byte) {
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", contentType)
	_, _ = w.Write(body)
}
