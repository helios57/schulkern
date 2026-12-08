package app

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadConfig(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{
		"SCHULKERN_ENV":      "production",
		"SCHULKERN_BASE_URL": "https://schule.example.ch/",
		"SCHULKERN_DB_URL":   "postgres://schulkern_app@postgres:5432/schulkern",
		"SMTP_HOST":          "smtp.example.ch",
		"SMTP_USER":          "schule",
		"SMTP_PASSWORD":      "hunter2",
		"SMTP_FROM":          "schule@example.ch",
	}))
	if err != nil {
		t.Fatal(err)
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
	}))
	if err != nil || cfg.ListenAddr != ":8080" || cfg.BaseURL.Scheme != "http" || cfg.SMTP.Addr() != "mailpit:1025" || cfg.SMTP.User != "" {
		t.Fatalf("development: %+v, %v", cfg, err)
	}
}

func TestLoadConfig_refusesMissingAndInsecureValues(t *testing.T) {
	valid := map[string]string{
		"SCHULKERN_ENV":      "production",
		"SCHULKERN_BASE_URL": "https://schule.example.ch",
		"SCHULKERN_DB_URL":   "postgres://schulkern_app:hunter2@postgres:5432/schulkern",
		"SMTP_HOST":          "smtp.example.ch",
		"SMTP_FROM":          "schule@example.ch",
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{}
			for k, v := range valid {
				vars[k] = v
			}
			vars[tc.key] = tc.value
			if tc.name == "http in test" {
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
	for _, want := range []string{"SCHULKERN_ENV", "SCHULKERN_BASE_URL", "SCHULKERN_DB_URL", "SMTP_HOST", "SMTP_FROM"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v; want every missing variable named, also %s", err, want)
		}
	}
}
