package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// dsnFor is a connection string for the config, signed in as user (with password, if any).
func dsnFor(c *pgx.ConnConfig, user, password string) string {
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port))), Path: "/" + c.Database}
	if password != "" {
		u.User = url.UserPassword(user, password)
	} else {
		u.User = url.User(user)
	}
	if c.TLSConfig == nil {
		u.RawQuery = "sslmode=disable"
	}
	return u.String()
}

func superDSN(pool *pgxpool.Pool) string {
	c := pool.Config().ConnConfig
	return dsnFor(c, c.User, c.Password)
}

func initRun(t *testing.T, env map[string]string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := InitCommand(context.Background(), func(k string) string { return env[k] }, clocktest.NewFakeClock(testfx.FixtureStart()), args, &out)
	return out.String(), err
}

// The operator's mistakes on the command line are named, without repeating the values.
func TestInitCommand_refusesAWrongCommandLine(t *testing.T) {
	t.Parallel()
	env := map[string]string{"SCHULKERN_DB_URL": "postgres://schulkern_app@127.0.0.1:1/schulkern?sslmode=disable"}
	cases := []struct {
		name string
		env  map[string]string
		args []string
		want []string
	}{
		{"nothing given", nil, nil, []string{"--school-name is required", "--admin-email is required", "SCHULKERN_DB_URL is required"}},
		{"an unknown flag", env, []string{"--school", "Spiel-Schule"}, []string{"usage: schulkern init"}},
		{"a stray argument", env, []string{"--school-name", "Spiel-Schule", "--admin-email", "a@example.ch", "now"}, []string{"usage: schulkern init"}},
		{"an address that is none", env, []string{"--school-name", "Spiel-Schule", "--admin-email", "sekretariat-example.ch"}, []string{"--admin-email must be an email address"}},
		{"an empty name", env, []string{"--school-name", "Spiel-Schule", "--admin-email", "a@example.ch", "--admin-last-name", " "}, []string{"--admin-last-name must not be empty"}},
		{"an unknown language", env, []string{"--school-name", "Spiel-Schule", "--admin-email", "a@example.ch", "--admin-locale", "de-DE"}, []string{"--admin-locale must be"}},
		{"a DSN that is none", map[string]string{"SCHULKERN_DB_URL": "postgres://u:hunter2@[::1"}, []string{"--school-name", "Spiel-Schule", "--admin-email", "a@example.ch"}, []string{"SCHULKERN_DB_URL is not a valid"}},
		{"no database there", env, []string{"--school-name", "Spiel-Schule", "--admin-email", "a@example.ch"}, []string{"the database cannot be reached"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := initRun(t, tc.env, tc.args...)
			if err == nil || out != "" {
				t.Fatalf("init: %q, %v; want a refusal", out, err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("the error does not say %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "sekretariat") || strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("the error repeats a value: %v", err)
			}
		})
	}
}

func TestInitCommand_initialisesOnceWithTheGivenNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testfx.NewEmpty(t)
	env := map[string]string{"SCHULKERN_DB_URL": superDSN(pool)}
	out, err := initRun(t, env, "--school-name", "École du Lac", "--school-short-name", "Lac", "--admin-email", " Direction@Example.ch ",
		"--admin-first-name", "Aline", "--admin-last-name", "Rochat", "--admin-locale", "fr-CH")
	if err != nil || !strings.Contains(out, "initialised") {
		t.Fatalf("init: %q, %v", out, err)
	}
	var name, short, email, first, last, locale string
	if err := pool.QueryRow(ctx, `SELECT s.name, s.short_name, u.email::text, u.first_name, u.last_name, u.preferred_locale FROM school_settings s, users u`).
		Scan(&name, &short, &email, &first, &last, &locale); err != nil {
		t.Fatal(err)
	}
	if name != "École du Lac" || short != "Lac" || email != "direction@example.ch" || first != "Aline" || last != "Rochat" || locale != "fr-CH" {
		t.Fatalf("stored: %s %s %s %s %s %s", name, short, email, first, last, locale)
	}
	if _, err := initRun(t, env, "--school-name", "École du Lac", "--admin-email", "direction@example.ch"); !errors.Is(err, ErrAlreadyInitialised) {
		t.Fatalf("second run: %v", err)
	}
}
