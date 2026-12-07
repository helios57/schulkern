package main

import (
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scanNamed(t *testing.T, name, src string) result {
	t.Helper()
	path := filepath.Join(t.TempDir(), filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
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
		name, file, src string
		findings        []string
		allowed         int
	}{
		{"clean", "x_test.go", `package x
import "testing"
func TestA(t *testing.T) { t.Log("runs") }`, nil, 0},
		{"bare skip", "x_test.go", `package x
import "testing"
func TestA(t *testing.T) { t.Skip("later") }`, []string{"no-skip"}, 0},
		{"skip in a helper and a closure", "x_test.go", `package x
import "testing"
func helper(tb testing.TB) { tb.Skipf("no %s", "db") }
func TestA(t *testing.T) { t.Run("x", func(t *testing.T) { t.SkipNow() }) }`, []string{"no-skip", "no-skip"}, 0},
		{"short guard (no carve-out)", "x_test.go", `package x
import "testing"
func TestA(t *testing.T) { if testing.Short() { t.Skip("slow") } }`, []string{"no-skip"}, 0},
		{"free-text allowance", "x_test.go", `package x
import "testing"
func TestA(t *testing.T) {
	//skipguard:allow declared absence of the database
	t.Skip("no database")
}`, []string{"no-allowance", "no-skip"}, 0},
		{"the fixed allowance in another file", "x_test.go", `package x
import "testing"
func TestA(t *testing.T) {
	//skipguard:allow no-database
	t.Skip("no database")
}`, []string{"no-allowance", "no-skip"}, 0},
		{"the fixed allowance in testfx", "internal/testfx/testfx.go", `package testfx
import "testing"
func adminOrSkip(t testing.TB) {
	//skipguard:allow no-database
	t.Skipf("no database")
}`, nil, 1},
		{"a second, free-text allowance in testfx", "internal/testfx/testfx.go", `package testfx
import "testing"
func other(t testing.TB) {
	//skipguard:allow it is slow
	t.Skipf("slow")
}`, []string{"no-allowance", "no-skip"}, 0},
		{"the fixed allowance without a skip", "internal/testfx/testfx.go", `package testfx
//skipguard:allow no-database
func F() {}`, []string{"no-allowance"}, 0},
		{"any receiver in a test file", "x_test.go", `package x
type s struct{}
func (s) Skip() {}
func F(t s) { t.Skip() }`, []string{"no-skip"}, 0},
		{"a handle reached through a field", "x_test.go", `package x
import "testing"
type suite struct{ t *testing.T }
func (s suite) run() { s.t.Skip("later") }`, []string{"no-skip"}, 0},
		{"the method taken as a value", "x_test.go", `package x
import "testing"
func TestA(t *testing.T) { later := t.SkipNow; later() }`, []string{"no-skip"}, 0},
		{"TestMain", "x_test.go", `package x
import ("os"; "testing")
func TestMain(m *testing.M) { os.Exit(0) }`, []string{"no-testmain"}, 0},
		{"TestMain with a reason", "x_test.go", `package x
import ("os"; "testing")
//skipguard:allow starts the shared fixture and always calls m.Run
func TestMain(m *testing.M) { os.Exit(m.Run()) }`, []string{"no-allowance", "no-testmain"}, 0},
		{"unused build tag", "x_test.go", `//go:build integration

package x
import "testing"
func TestA(t *testing.T) {}`, []string{"no-build-tag"}, 0},
		{"negated or combined build tag", "cmd/schulkern-e2e/x_test.go", `//go:build e2e && !race

package x`, []string{"no-e2e-tag"}, 0},
		{"old build tag syntax", "x_test.go", `// +build ignore

package x`, []string{"no-build-tag"}, 0},
		{"the e2e build tag in the test build", "cmd/schulkern-e2e/x_test.go", `//go:build e2e

package x
import "testing"
func TestA(t *testing.T) {}`, nil, 0},
		{"the e2e build tag in the test build, not a test", "cmd/schulkern-e2e/sub/x.go", `//go:build e2e

package x`, nil, 0},
		{"the e2e build tag elsewhere", "internal/app/x_test.go", `//go:build e2e

package x`, []string{"no-e2e-tag"}, 0},
		{"the e2e build tag elsewhere, not a test", "internal/app/extra.go", `//go:build e2e

package x`, []string{"no-e2e-tag"}, 0},
		{"release-only code", "internal/app/strict.go", `//go:build !e2e

package x`, []string{"no-e2e-tag"}, 0},
		{"release-only code in the test build's directory", "cmd/schulkern-e2e/strict.go", `//go:build !e2e

package x`, []string{"no-e2e-tag"}, 0},
		{"e2e inside a larger constraint", "internal/app/x.go", `//go:build linux && (e2e || debug)

package x`, []string{"no-e2e-tag"}, 0},
		{"a test only for another system", "x_windows_test.go", `package x
import "testing"
func TestA(t *testing.T) {}`, []string{"no-build-tag"}, 0},
		{"a test only for another architecture", "x_arm64_test.go", `package x`, []string{"no-build-tag"}, 0},
		{"a test only for one system and architecture", "x_linux_amd64_test.go", `package x`, []string{"no-build-tag"}, 0},
		{"a test named after a system, without a prefix", "linux_test.go", `package x`, nil, 0},
		{"bypass name", "x_test.go", `package x
func ForceLogin() {}
var x = "SkipMFA=1"
// A comment may say ForceLogin.`, []string{"no-bypass", "no-bypass"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := scanNamed(t, tc.file, tc.src)
			if len(res.findings) != len(tc.findings) {
				t.Fatalf("findings = %v, want %v", res.findings, tc.findings)
			}
			joined := strings.Join(res.findings, "\n")
			for _, want := range tc.findings {
				if !strings.Contains(joined, "["+want+"]") {
					t.Errorf("findings = %v, want one of rule %s", res.findings, want)
				}
			}
			if len(res.allowances) != tc.allowed {
				t.Errorf("allowances = %d, want %d", len(res.allowances), tc.allowed)
			}
		})
	}
}

// Outside test files the receiver decides (a production type may have a Skip method), and build
// constraints other than e2e are the business of the compiler.
func TestRules_nonTestFiles(t *testing.T) {
	res := scanNamed(t, "x_linux.go", `//go:build linux

package x
type s struct{}
func (s) Skip() {}
func F(t s) { t.Skip() }
func TestMain() {}`)
	if len(res.findings) != 0 {
		t.Fatalf("findings = %v, want none", res.findings)
	}
	res = scanNamed(t, "fixture.go", `package x
import "testing"
func Need(tb testing.TB) { tb.Skip("no database") }`)
	if len(res.findings) != 1 || !strings.Contains(res.findings[0], "[no-skip]") {
		t.Fatalf("findings = %v, want one no-skip", res.findings)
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
