package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The operator steps of UJ-12 run the release binary as a Job does: a process with its command
// line and its environment, judged by its exit code and its output.

// build compiles the command as a static binary (no cgo, -trimpath) and returns its path. The image also packs the API documents and
// leaves gRPC's trace pages out (deploy/Dockerfile), which no operator step meets.
func build(t *testing.T) string {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("the go command is needed to build the release binary: %v", err)
	}
	bin := filepath.Join(t.TempDir(), "schulkern")
	cmd := exec.Command(goTool, "build", "-trimpath", "-o", bin, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

type result struct {
	code           int
	stdout, stderr string
}

// output is everything the process printed, as the Job's log shows it.
func (r result) output() string { return r.stdout + r.stderr }

// schulkern starts the binary with exactly the given environment and returns when it exits.
func schulkern(t *testing.T, bin string, env map[string]string, args ...string) result {
	t.Helper()
	cmd := startSchulkern(t, bin, env, args...)
	return wait(t, cmd)
}

func startSchulkern(t *testing.T, bin string, env map[string]string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = []string{}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdout, cmd.Stderr = &bytes.Buffer{}, &bytes.Buffer{}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func wait(t *testing.T, cmd *exec.Cmd) result {
	t.Helper()
	err := cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return collect(cmd)
}

// collect is the result of a process that has exited.
func collect(cmd *exec.Cmd) result {
	return result{code: cmd.ProcessState.ExitCode(), stdout: cmd.Stdout.(*bytes.Buffer).String(), stderr: cmd.Stderr.(*bytes.Buffer).String()}
}

// dsn is the connection string of the pool's database, as an operator's Secret holds it.
func dsn(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	c := pool.Config().ConnConfig
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port))), Path: "/" + c.Database}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	} else {
		u.User = url.User(c.User)
	}
	if c.TLSConfig == nil {
		u.RawQuery = "sslmode=disable"
	}
	return u.String()
}

// nextPort counts the ports freeAddr has handed out.
var nextPort atomic.Int32

// freeAddr is a loopback address nothing listens on and no other test of this process gets. The server under test takes
// the address from its environment, so the port is known before the server binds it: a port of the system's choice (":0")
// could go to a parallel test in between. These lie below the range the system takes its own from (32768 and up on Linux),
// and each is handed out once.
func freeAddr(t *testing.T) string {
	t.Helper()
	for range 1000 {
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(20000+int(nextPort.Add(1))))
		if l, err := net.Listen("tcp", addr); err == nil {
			l.Close()
			return addr
		}
	}
	t.Fatal("no free port between 20001 and 21000")
	return ""
}

// A field key as `crypto.NewKeySpec` makes one; only for these tests.
var fieldKeys = "v1:" + strings.Repeat("3c", 32)

// productionEnv is the Secret of a school's installation, complete.
func productionEnv(t *testing.T, db string) map[string]string {
	return map[string]string{
		"SCHULKERN_ENV":            "production",
		"SCHULKERN_BASE_URL":       "https://schule.example.ch",
		"SCHULKERN_LISTEN_ADDR":    freeAddr(t),
		"SCHULKERN_DB_URL":         db,
		"SCHULKERN_BLOB_DIR":       t.TempDir(),
		"SCHULKERN_FIELD_KEYS":     fieldKeys,
		"SMTP_HOST":                "127.0.0.1",
		"SMTP_PORT":                "2525",
		"SMTP_FROM":                "schule@example.ch",
		"SCHULKERN_OPERATOR_EMAIL": "betrieb@example.ch",
	}
}

// migrated reports whether the server has touched the database: its first act is the migrations.
func migrated(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(context.Background(), `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

// @UJ-12.E1
func TestServe_productionRefusesToStartWithoutFieldKeysOrWithAnHTTPBaseURL(t *testing.T) {
	t.Parallel()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	db := dsn(t, pool)
	secretKey := strings.Repeat("ab", 31) // a key cut short while copying it into the Secret

	cases := []struct {
		name   string
		change map[string]string
		want   []string
	}{
		{"the Secret lacks the field keys", map[string]string{"SCHULKERN_FIELD_KEYS": ""},
			[]string{"SCHULKERN_FIELD_KEYS is required in production"}},
		{"the base URL is http://", map[string]string{"SCHULKERN_BASE_URL": "http://schule.example.ch"},
			[]string{"SCHULKERN_BASE_URL must be https outside development"}},
		{"both at once: both are named", map[string]string{"SCHULKERN_FIELD_KEYS": "", "SCHULKERN_BASE_URL": "http://schule.example.ch"},
			[]string{"SCHULKERN_FIELD_KEYS is required in production", "SCHULKERN_BASE_URL must be https outside development"}},
		{"a field key cut short", map[string]string{"SCHULKERN_FIELD_KEYS": "v1:" + secretKey},
			[]string{"SCHULKERN_FIELD_KEYS: key v1 must be 64 hex digits"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := productionEnv(t, db)
			for k, v := range tc.change {
				env[k] = v
			}
			r := schulkern(t, bin, env, "serve")
			if r.code != 1 {
				t.Fatalf("exit code %d, want 1; output:\n%s", r.code, r.output())
			}
			for _, want := range tc.want {
				if !strings.Contains(r.stderr, want) {
					t.Fatalf("the error does not say %q:\n%s", want, r.stderr)
				}
			}
			if strings.Contains(r.output(), secretKey) || strings.Contains(r.output(), "serving") {
				t.Fatalf("the output repeats the key or claims to serve:\n%s", r.output())
			}
			// It refused before it touched anything: no listener, no migration.
			if c, err := net.Dial("tcp", env["SCHULKERN_LISTEN_ADDR"]); err == nil {
				c.Close()
				t.Fatal("something listens on the installation's address")
			}
			if migrated(t, pool) {
				t.Fatal("the refused boot migrated the database")
			}
		})
	}

	// The same Secret with keys and an https base URL starts, serves and stops on SIGTERM.
	env := productionEnv(t, db)
	cmd := startSchulkern(t, bin, env, "serve")
	exited := make(chan struct{})
	var r result
	go func() { _ = cmd.Wait(); r = collect(cmd); close(exited) }()
	status := 0
	testfx.Eventually(t, "the installation answers /healthz", func() bool {
		select {
		case <-exited:
			t.Fatalf("a complete production Secret: exit code %d; output:\n%s", r.code, r.output())
		default:
		}
		res, err := http.Get("http://" + env["SCHULKERN_LISTEN_ADDR"] + "/healthz")
		if err != nil {
			return false
		}
		res.Body.Close()
		status = res.StatusCode
		return true
	})
	if status != http.StatusOK {
		t.Errorf("/healthz: %d", status)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	http.DefaultClient.CloseIdleConnections()
	<-exited
	if r.code != 0 || !migrated(t, pool) {
		t.Fatalf("a complete production Secret: exit code %d, migrated %v; output:\n%s", r.code, migrated(t, pool), r.output())
	}
}

// snapshot is the installation's state that init writes, and the trail of what happened (the
// admin audit trail, the outbox and the job queue), as text.
func snapshot(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var out strings.Builder
	for _, table := range []string{"school_settings", "users", "admin_audit_log", "background_jobs", "auth_email_tokens", "auth_sessions", "domain_events", "schema_migrations"} {
		var rows string
		if err := pool.QueryRow(context.Background(), `SELECT coalesce(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM `+table+` t`).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		out.WriteString(table + ":\n" + rows + "\n")
	}
	return out.String()
}

// @UJ-12.E7
func TestInit_aSecondRunRefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bin := build(t)
	pool := testfx.NewEmpty(t)
	env := map[string]string{"SCHULKERN_DB_URL": dsn(t, pool)}

	// UJ-12.S1: the one-off Job initialises the empty installation.
	first := schulkern(t, bin, env, "init", "--school-name", "Spiel-Schule", "--admin-email", "admin@demo.schulkern.test")
	if first.code != 0 || !strings.Contains(first.stdout, "the installation is initialised") {
		t.Fatalf("first init: exit code %d; output:\n%s", first.code, first.output())
	}
	var school, roles, status string
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT name FROM school_settings`).Scan(&school); err != nil || school != "Spiel-Schule" {
		t.Fatalf("school settings: %q, %v", school, err)
	}
	if err := pool.QueryRow(ctx, `SELECT roles::text, status FROM users WHERE email = 'admin@demo.schulkern.test'`).Scan(&roles, &status); err != nil ||
		roles != strconv.Itoa(int(authz.RoleSchoolAdmin)) || status != "ACTIVE" {
		t.Fatalf("first admin: roles %s, status %s, %v", roles, status, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM background_jobs WHERE kind = 'auth.magic_link' AND status = 'QUEUED'`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("queued sign-in links: %d, %v", jobs, err)
	}
	before := snapshot(t, pool)

	// The Job runs a second time, by mistake with other values.
	second := schulkern(t, bin, env, "init", "--school-name", "Andere Schule", "--admin-email", "zweite.admin@demo.schulkern.test",
		"--admin-first-name", "Vera", "--admin-last-name", "Brunner")
	if second.code != 1 || !strings.Contains(second.stderr, "this database is already initialised") ||
		!strings.Contains(second.stderr, "changed nothing") {
		t.Fatalf("second init: exit code %d; want 1 with a precise error; output:\n%s", second.code, second.output())
	}
	if after := snapshot(t, pool); after != before {
		t.Fatalf("the second run changed the installation:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// No personal data in either run's output (the Job log): no address, no name, no school.
	for _, r := range []result{first, second} {
		for _, personal := range []string{"admin@", "zweite.admin", "demo.schulkern.test", "Vera", "Brunner", "Spiel-Schule", "Andere Schule", "Schul Admin"} {
			if strings.Contains(r.output(), personal) {
				t.Fatalf("the output shows %q:\n%s", personal, r.output())
			}
		}
	}
}
