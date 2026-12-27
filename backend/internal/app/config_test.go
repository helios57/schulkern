package app

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfig(t *testing.T) {
	t.Parallel()
	cfg, err := LoadConfig(env(map[string]string{
		"SCHULKERN_ENV":            "production",
		"SCHULKERN_BASE_URL":       "https://schule.example.ch/",
		"SCHULKERN_DB_URL":         "postgres://schulkern_app@postgres:5432/schulkern",
		"SMTP_HOST":                "smtp.example.ch",
		"SMTP_USER":                "schule",
		"SMTP_PASSWORD":            "hunter2",
		"SMTP_FROM":                "schule@example.ch",
		"SCHULKERN_BLOB_DIR":       "/data/blobs",
		"SCHULKERN_OPERATOR_EMAIL": "betrieb@example.ch",
		"SCHULKERN_FIELD_KEYS":     "v2:" + strings.Repeat("2", 64) + ",v1:" + strings.Repeat("1", 64),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FieldKeys == nil || cfg.FieldKeys.Version() != 2 {
		t.Fatalf("field keys: %+v", cfg.FieldKeys)
	}
	if want := (SMTP{Host: "smtp.example.ch", Port: "587", User: "schule", Password: "hunter2", From: "schule@example.ch"}); cfg.SMTP != want || cfg.SMTP.Addr() != "smtp.example.ch:587" {
		t.Fatalf("SMTP = %+v, want %+v", cfg.SMTP, want)
	}
	if cfg.Env != EnvProduction || cfg.BaseURL.String() != "https://schule.example.ch" ||
		cfg.ListenAddr != "127.0.0.1:8080" || cfg.DBURL == "" {
		t.Fatalf("config = %+v", cfg)
	}

	cfg, err = LoadConfig(env(map[string]string{
		"SCHULKERN_ENV":         "development",
		"SCHULKERN_BASE_URL":    "http://127.0.0.1:8080",
		"SCHULKERN_DB_URL":      "postgres://postgres@postgres:5432/schulkern",
		"SCHULKERN_LISTEN_ADDR": ":8080",
		"SMTP_HOST":             "mailpit",
		"SMTP_PORT":             "1025",
		"SMTP_FROM":             "schule@demo.schulkern.test",
		"SCHULKERN_BLOB_DIR":    "/tmp/blobs",
	}))
	if err != nil || cfg.ListenAddr != ":8080" || cfg.BaseURL.Scheme != "http" || cfg.SMTP.Addr() != "mailpit:1025" || cfg.SMTP.User != "" {
		t.Fatalf("development: %+v, %v", cfg, err)
	}
	if !cfg.Feedback() || cfg.FeedbackToken != "" || cfg.BlobDir != "/tmp/blobs" {
		t.Fatalf("development takes feedback, without a token the routes refuse: %+v", cfg)
	}

	// The test instance takes feedback with its token; production has none and ignores a token.
	token := strings.Repeat("t", 32)
	vars := map[string]string{
		"SCHULKERN_ENV": "test", "SCHULKERN_BASE_URL": "https://test.example.ch", "SCHULKERN_DB_URL": "postgres://x@postgres/schulkern",
		"SMTP_HOST": "smtp.example.ch", "SMTP_FROM": "schule@example.ch", "SCHULKERN_BLOB_DIR": "/data/blobs", "SCHULKERN_FEEDBACK_TOKEN": token,
		"SCHULKERN_OPERATOR_EMAIL": "betrieb@example.ch",
	}
	if cfg, err := LoadConfig(env(vars)); err != nil || !cfg.Feedback() || cfg.FeedbackToken != token {
		t.Fatalf("test: %+v, %v", cfg, err)
	}
	vars["SCHULKERN_ENV"] = "production"
	vars["SCHULKERN_FIELD_KEYS"] = "v1:" + strings.Repeat("1", 64)
	if cfg, err := LoadConfig(env(vars)); err != nil || cfg.Feedback() || cfg.FeedbackToken != "" {
		t.Fatalf("production: %+v, %v", cfg, err)
	}
}

func TestLoadConfig_refusesMissingAndInsecureValues(t *testing.T) {
	t.Parallel()
	valid := map[string]string{
		"SCHULKERN_ENV":            "production",
		"SCHULKERN_BASE_URL":       "https://schule.example.ch",
		"SCHULKERN_DB_URL":         "postgres://schulkern_app:hunter2@postgres:5432/schulkern",
		"SMTP_HOST":                "smtp.example.ch",
		"SMTP_FROM":                "schule@example.ch",
		"SCHULKERN_BLOB_DIR":       "/data/blobs",
		"SCHULKERN_OPERATOR_EMAIL": "betrieb@example.ch",
		// A key that looks like a password, so the leak check below also covers it.
		"SCHULKERN_FIELD_KEYS": "v1:" + strings.Repeat("1", 64),
	}
	cases := []struct {
		name, key, value, want string
	}{
		{"no env", "SCHULKERN_ENV", "", "SCHULKERN_ENV is required"},
		{"unknown env", "SCHULKERN_ENV", "staging", "SCHULKERN_ENV must be"},
		{"no base url", "SCHULKERN_BASE_URL", "", "SCHULKERN_BASE_URL is required"},
		{"http in production", "SCHULKERN_BASE_URL", "http://schule.example.ch", "must be https outside development"},
		{"http in test", "SCHULKERN_BASE_URL", "http://test.example.ch", "must be https outside development"},
		{"path in base url", "SCHULKERN_BASE_URL", "https://schule.example.ch/app", "must be an origin"},
		{"no scheme", "SCHULKERN_BASE_URL", "schule.example.ch", "must start with https://"},
		{"no database", "SCHULKERN_DB_URL", "", "SCHULKERN_DB_URL is required"},
		{"no mail server", "SMTP_HOST", "", "SMTP_HOST is required"},
		{"no sender", "SMTP_FROM", "", "SMTP_FROM is required"},
		{"a sender that is no address", "SMTP_FROM", "Spiel-Schule", "SMTP_FROM must be an email address"},
		{"a port that is no number", "SMTP_PORT", "smtp", "SMTP_PORT must be a port number"},
		{"a port out of range", "SMTP_PORT", "70000", "SMTP_PORT must be a port number"},
		{"a user without a password", "SMTP_USER", "schule", "SMTP_USER and SMTP_PASSWORD must be set together"},
		{"a password without a user", "SMTP_PASSWORD", "hunter2", "SMTP_USER and SMTP_PASSWORD must be set together"},
		{"no blob directory", "SCHULKERN_BLOB_DIR", "", "SCHULKERN_BLOB_DIR is required"},
		{"no operator address", "SCHULKERN_OPERATOR_EMAIL", "", "SCHULKERN_OPERATOR_EMAIL is required outside development"},
		{"an operator address that is none", "SCHULKERN_OPERATOR_EMAIL", "Betrieb", "SCHULKERN_OPERATOR_EMAIL must be an email address"},
		{"no feedback token in test", "SCHULKERN_FEEDBACK_TOKEN", "", "SCHULKERN_FEEDBACK_TOKEN is required on the test instance"},
		{"a short feedback token in test", "SCHULKERN_FEEDBACK_TOKEN", "hunter2", "SCHULKERN_FEEDBACK_TOKEN must have at least 32 characters"},
		{"no field keys in production", "SCHULKERN_FIELD_KEYS", "", "SCHULKERN_FIELD_KEYS is required in production"},
		{"field keys that are no keys", "SCHULKERN_FIELD_KEYS", "v1:hunter2", "SCHULKERN_FIELD_KEYS: key v1 must be 64 hex digits"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{}
			for k, v := range valid {
				vars[k] = v
			}
			vars[tc.key] = tc.value
			if tc.name == "http in test" || strings.Contains(tc.name, "in test") {
				vars["SCHULKERN_ENV"] = "test"
			}
			_, err := LoadConfig(env(vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("the error leaks a value: %v", err)
			}
		})
	}

	_, err := LoadConfig(env(nil))
	for _, want := range []string{"SCHULKERN_ENV", "SCHULKERN_BASE_URL", "SCHULKERN_DB_URL", "SMTP_HOST", "SMTP_FROM", "SCHULKERN_BLOB_DIR"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v; want every missing variable named, also %s", err, want)
		}
	}
}

// The demo mode (REQ-TECH-QA-012, UJ-13.E7): off by default, on with 1 outside production, refused in
// production; the videos link only as an absolute https URL and only with the demo mode.
func TestLoadConfig_demo(t *testing.T) {
	t.Parallel()
	base := func(envName string, extra map[string]string) map[string]string {
		m := map[string]string{
			"SCHULKERN_ENV": envName, "SCHULKERN_BASE_URL": "https://test.example.ch", "SCHULKERN_DB_URL": "postgres://x@postgres/schulkern",
			"SMTP_HOST": "smtp.example.ch", "SMTP_FROM": "schule@example.ch", "SCHULKERN_BLOB_DIR": "/data/blobs",
			"SCHULKERN_FEEDBACK_TOKEN": strings.Repeat("t", 32), "SCHULKERN_OPERATOR_EMAIL": "betrieb@example.ch",
			"SCHULKERN_FIELD_KEYS": "v1:" + strings.Repeat("1", 64),
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	cfg, err := LoadConfig(env(base("test", nil)))
	if err != nil || cfg.Demo || cfg.DemoVideosURL != "" || cfg.GalleryDir != "" {
		t.Fatalf("off by default: %+v, %v", cfg, err)
	}
	cfg, err = LoadConfig(env(base("test", map[string]string{"SCHULKERN_DEMO": "1", "SCHULKERN_DEMO_VIDEOS_URL": "https://videos.example.ch/", "SCHULKERN_GALLERY_DIR": "/gallery"})))
	if err != nil || !cfg.Demo || cfg.DemoVideosURL != "https://videos.example.ch/" || cfg.GalleryDir != "/gallery" {
		t.Fatalf("demo on: %+v, %v", cfg, err)
	}
	if cfg, err = LoadConfig(env(base("test", map[string]string{"SCHULKERN_DEMO": "0", "SCHULKERN_DEMO_VIDEOS_URL": "https://videos.example.ch/"}))); err != nil || cfg.Demo || cfg.DemoVideosURL != "" {
		t.Fatalf("SCHULKERN_DEMO=0 and a videos URL: %+v, %v", cfg, err)
	}
	for _, c := range []struct {
		name  string
		vars  map[string]string
		wants string
	}{
		{"production", base("production", map[string]string{"SCHULKERN_DEMO": "1"}), "SCHULKERN_DEMO is refused in production"},
		{"yes", base("test", map[string]string{"SCHULKERN_DEMO": "yes"}), "SCHULKERN_DEMO must be 1 or empty"},
		{"the communes of a demo", base("test", map[string]string{"SCHULKERN_DEMO": "1", "SCHULKERN_COMMUNE_MAIL": "1"}), "SCHULKERN_COMMUNE_MAIL is refused with SCHULKERN_DEMO"},
		{"half a word", base("production", map[string]string{"SCHULKERN_COMMUNE_MAIL": "yes"}), "SCHULKERN_COMMUNE_MAIL must be 1 or empty"},
		{"http videos", base("test", map[string]string{"SCHULKERN_DEMO": "1", "SCHULKERN_DEMO_VIDEOS_URL": "http://videos.example.ch/"}), "SCHULKERN_DEMO_VIDEOS_URL must be an absolute https URL"},
		{"relative videos", base("test", map[string]string{"SCHULKERN_DEMO": "1", "SCHULKERN_DEMO_VIDEOS_URL": "/videos"}), "SCHULKERN_DEMO_VIDEOS_URL must be an absolute https URL"},
	} {
		if _, err := LoadConfig(env(c.vars)); err == nil || !strings.Contains(err.Error(), c.wants) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// No email goes to a commune unless the operator says so (REQ-CUST-COMM-037).
	for value, want := range map[string]bool{"": false, "0": false, "1": true} {
		if cfg, err := LoadConfig(env(base("production", map[string]string{"SCHULKERN_COMMUNE_MAIL": value}))); err != nil || cfg.CommuneMail != want {
			t.Errorf("SCHULKERN_COMMUNE_MAIL=%q: %t, %v", value, cfg.CommuneMail, err)
		}
	}
	// Production never has a gallery, whatever the variable says.
	if cfg, err := LoadConfig(env(base("production", map[string]string{"SCHULKERN_GALLERY_DIR": "/gallery"}))); err != nil || cfg.GalleryDir != "" {
		t.Fatalf("production gallery: %+v, %v", cfg, err)
	}
	// A Config built by hand cannot start a demo in production either.
	if _, err := Start(t.Context(), Config{Env: EnvProduction, Demo: true}, Options{}); err == nil || !strings.Contains(err.Error(), "SCHULKERN_DEMO is refused in production") {
		t.Fatalf("Start: %v", err)
	}
}

// The OAuth clients (slice 1C.4): only complete ones, Microsoft bound to one tenant; without them
// no provider exists.
func TestLoadConfig_oauthClients(t *testing.T) {
	t.Parallel()
	base := map[string]string{
		"SCHULKERN_ENV": "development", "SCHULKERN_BASE_URL": "http://127.0.0.1:8080", "SCHULKERN_DB_URL": "postgres://x@postgres/schulkern",
		"SMTP_HOST": "mailpit", "SMTP_FROM": "schule@demo.schulkern.test", "SCHULKERN_BLOB_DIR": "/tmp/blobs",
	}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	cfg, err := LoadConfig(env(base))
	if err != nil || cfg.Google != nil || cfg.Microsoft != nil || len(cfg.OAuthProviders()) != 0 {
		t.Fatalf("none: %+v %v", cfg, err)
	}
	cfg, err = LoadConfig(env(with(map[string]string{
		"GOOGLE_OAUTH_CLIENT_ID": "g-id", "GOOGLE_OAUTH_CLIENT_SECRET": "g-secret",
		"MICROSOFT_OAUTH_CLIENT_ID": "m-id", "MICROSOFT_OAUTH_CLIENT_SECRET": "m-secret",
		"MICROSOFT_OAUTH_TENANT_ID": "00000000-0000-0000-0000-000000000000",
	})))
	if err != nil {
		t.Fatal(err)
	}
	providers := cfg.OAuthProviders()
	if len(providers) != 2 || providers[0].Name != "MICROSOFT" || providers[0].Tenant != "00000000-0000-0000-0000-000000000000" ||
		providers[1].Name != "GOOGLE" || providers[1].ClientID != "g-id" {
		t.Fatalf("providers %+v", providers)
	}
	// An upper-case tenant GUID (as pasted from the portal) is compared as Microsoft sends it: lower case.
	cfg, err = LoadConfig(env(with(map[string]string{
		"MICROSOFT_OAUTH_CLIENT_ID": "m-id", "MICROSOFT_OAUTH_CLIENT_SECRET": "m-secret",
		"MICROSOFT_OAUTH_TENANT_ID": "ABCDEF01-2345-6789-ABCD-EF0123456789",
	})))
	if err != nil || cfg.Microsoft == nil || cfg.Microsoft.Tenant != "abcdef01-2345-6789-abcd-ef0123456789" {
		t.Fatalf("upper-case tenant: %+v %v", cfg.Microsoft, err)
	}
	for name, extra := range map[string]map[string]string{
		"google without secret":    {"GOOGLE_OAUTH_CLIENT_ID": "g-id"},
		"microsoft without tenant": {"MICROSOFT_OAUTH_CLIENT_ID": "m-id", "MICROSOFT_OAUTH_CLIENT_SECRET": "s"},
		"microsoft common":         {"MICROSOFT_OAUTH_CLIENT_ID": "m-id", "MICROSOFT_OAUTH_CLIENT_SECRET": "s", "MICROSOFT_OAUTH_TENANT_ID": "common"},
	} {
		_, err := LoadConfig(env(with(extra)))
		if err == nil || strings.Contains(err.Error(), "s\"") || strings.Contains(err.Error(), "g-id") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
