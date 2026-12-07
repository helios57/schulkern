package main

import (
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scanSource(t *testing.T, src string) result {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x_test.go")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	var res result
	if err := scanFile(token.NewFileSet(), path, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestRules(t *testing.T) {
	cases := []struct {
		name, src string
		findings  []string
		shorts    int
		allowed   int
	}{
		{"clean", `package x
import "testing"
func TestA(t *testing.T) { t.Log("runs") }`, nil, 0, 0},
		{"bare skip", `package x
import "testing"
func TestA(t *testing.T) { t.Skip("later") }`, []string{"no-skip"}, 0, 0},
		{"skip in a helper and a closure", `package x
import "testing"
func helper(tb testing.TB) { tb.Skipf("no %s", "db") }
func TestA(t *testing.T) { t.Run("x", func(t *testing.T) { t.SkipNow() }) }`, []string{"no-skip", "no-skip"}, 0, 0},
		{"short guard", `package x
import "testing"
func TestA(t *testing.T) { if testing.Short() { t.Skip("slow") } }`, nil, 1, 0},
		{"negated short guard", `package x
import "testing"
func TestA(t *testing.T) { if !testing.Short() { t.Skip("never runs in CI") } }`, []string{"no-skip"}, 0, 0},
		{"else branch of the guard", `package x
import "testing"
func TestA(t *testing.T) { if testing.Short() { t.Log("x") } else { t.Skip("x") } }`, []string{"no-skip"}, 0, 0},
		{"allowed with a reason", `package x
import "testing"
func TestA(t *testing.T) {
	//skipguard:allow declared absence of the database
	t.Skip("no database")
}`, nil, 0, 1},
		{"allowance without a reason", `package x
import "testing"
func TestA(t *testing.T) {
	//skipguard:allow
	t.Skip("no database")
}`, []string{"no-skip", "stale-allowance"}, 0, 0},
		{"stale allowance", `package x
//skipguard:allow nothing here
func F() {}`, []string{"stale-allowance"}, 0, 0},
		{"not a testing handle", `package x
type s struct{}
func (s) Skip() {}
func F(t s) { t.Skip() }`, nil, 0, 0},
		{"bypass name", `package x
func ForceLogin() {}
var x = "SkipMFA=1"
// A comment may say ForceLogin.`, []string{"no-bypass", "no-bypass"}, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := scanSource(t, tc.src)
			if len(res.findings) != len(tc.findings) {
				t.Fatalf("findings = %v, want %v", res.findings, tc.findings)
			}
			joined := strings.Join(res.findings, "\n")
			for _, want := range tc.findings {
				if !strings.Contains(joined, "["+want+"]") {
					t.Errorf("findings = %v, want one of rule %s", res.findings, want)
				}
			}
			if res.shortSkips != tc.shorts || len(res.allowances) != tc.allowed {
				t.Errorf("short skips = %d (want %d), allowances = %d (want %d)", res.shortSkips, tc.shorts, len(res.allowances), tc.allowed)
			}
		})
	}
}

func TestScripts(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("gates.sh", "# never go test -short here\ngo test -race ./...\n")
	write("notes.txt", "go test -short ./...\n")
	var res result
	if err := scanScripts(dir, &res); err != nil {
		t.Fatal(err)
	}
	if res.scripts != 1 || res.goTests != 1 || len(res.findings) != 0 {
		t.Fatalf("clean script: %+v", res)
	}

	write("ci.yml", "      - run: go test -short ./...\n      - run: go test -run 'Test-shortcut' ./...\n")
	res = result{}
	if err := scanScripts(dir, &res); err != nil {
		t.Fatal(err)
	}
	if res.goTests != 3 || len(res.findings) != 1 || !strings.Contains(res.findings[0], "ci.yml:1") {
		t.Fatalf("script with -short: %+v", res)
	}
}

func TestScanTree_skipsVendoredTrees(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"pkg", "node_modules/dep", "testdata"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		src := "package x\nimport \"testing\"\nfunc TestA(t *testing.T) { t.Skip() }\n"
		if err := os.WriteFile(filepath.Join(root, dir, "a_test.go"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var res result
	if err := scanTree(root, &res); err != nil {
		t.Fatal(err)
	}
	if res.goFiles != 1 || len(res.findings) != 1 {
		t.Fatalf("scanned %d files with %d findings; want only pkg/", res.goFiles, len(res.findings))
	}
}
