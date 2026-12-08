package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The CI fixture of UJ-13.E3: in testdata/crossimport the feature package internal/domain/meals
// imports the feature package internal/domain/epochs. The gate fails on exactly that import and
// says the rule; the same tree without it (testdata/independent) passes, so the failure is the
// cross import and nothing else.
//
// @UJ-13.E3
func TestImportGraph_aFeatureImportingAnotherFeatureFailsTheGate(t *testing.T) {
	var out strings.Builder
	if code := run(filepath.Join("testdata", "crossimport"), &out); code != 1 {
		t.Fatalf("exit %d, want 1 (findings):\n%s", code, out.String())
	}
	want := `internal/domain/meals/meals.go:6: the feature "meals" imports the feature "epochs" (internal/domain/epochs); ` +
		`a feature imports only internal/core/... and shared libraries, never another feature`
	if !strings.Contains(out.String(), want) {
		t.Fatalf("the output does not name the cross import:\n%s", out.String())
	}
	if n := strings.Count(out.String(), "imports the feature"); n != 1 {
		t.Fatalf("%d findings, want only the cross import:\n%s", n, out.String())
	}
	if !strings.Contains(out.String(), "import-graph: 1 findings; a feature imports only internal/core/... and shared libraries, never another feature, and core never imports a feature (ADR-24)") {
		t.Fatalf("the summary is missing:\n%s", out.String())
	}

	out.Reset()
	if code := run(filepath.Join("testdata", "independent"), &out); code != 0 {
		t.Fatalf("the same tree without the cross import: exit %d:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "import-graph: ok (4 packages, 2 features)") {
		t.Fatalf("the clean fixture: %s", out.String())
	}
}

// The real tree passes (the gate runs the same check on it).
func TestImportGraph_theBackendPasses(t *testing.T) {
	var out strings.Builder
	if code := run(filepath.Join("..", ".."), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

// tree writes files (path → content) under a new root with the module's go.mod.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module github.com/helios57/schulkern/backend\n\ngo 1.27.0\n"
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func imports(pkg string, paths ...string) string {
	var b strings.Builder
	b.WriteString("package " + pkg + "\n\nimport (\n")
	for _, p := range paths {
		b.WriteString("\t_ \"" + p + "\"\n")
	}
	b.WriteString(")\n")
	return b.String()
}

const mod = "github.com/helios57/schulkern/backend/"

func TestImportGraph_rules(t *testing.T) {
	for _, c := range []struct {
		name, file, content, want string
	}{
		{"core imports a feature", "internal/core/people/people.go", imports("people", mod+"internal/domain/epochs"),
			`internal/core/people imports the feature "epochs" (internal/domain/epochs); core and the shared libraries never import a feature`},
		{"a shared library imports a feature", "internal/httpapi/x.go", imports("httpapi", mod+"internal/domain/epochs/store"),
			`internal/httpapi imports the feature "epochs"`},
		{"a test of core imports a feature", "internal/core/authz/x_test.go", imports("authz", mod+"internal/domain/epochs"),
			`internal/core/authz imports the feature "epochs"`},
		{"a feature imports the composition root", "internal/domain/epochs/x.go", imports("epochs", mod+"internal/app"),
			`the feature "epochs" imports internal/app, which is neither internal/core/... nor a shared library`},
		{"a feature imports the seed", "internal/domain/epochs/x.go", imports("epochs", mod+"internal/seed"),
			`the feature "epochs" imports internal/seed`},
		{"a feature imports another feature's messages", "internal/domain/epochs/x.go", imports("epochs", mod+"internal/gen/schulkern/meals/v1"),
			`the feature "epochs" imports the generated package of "meals" (internal/gen/schulkern/meals/v1)`},
		{"a sub-package of a feature imports another feature", "internal/domain/epochs/draw/x_test.go", imports("draw", mod+"internal/domain/meals"),
			`the feature "epochs" imports the feature "meals"`},
		{"a file directly in internal/domain", "internal/domain/x.go", "package domain\n",
			`internal/domain/x.go: internal/domain holds only feature directories`},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out strings.Builder
			if code := run(tree(t, map[string]string{c.file: c.content}), &out); code != 1 || !strings.Contains(out.String(), c.want) {
				t.Fatalf("exit %d, want 1 with %q:\n%s", code, c.want, out.String())
			}
		})
	}
}

func TestImportGraph_allowed(t *testing.T) {
	root := tree(t, map[string]string{
		"internal/domain/epochs/x.go": imports("epochs", "context", "github.com/jackc/pgx/v5",
			mod+"internal/core/feature", mod+"internal/clock/clocktest", mod+"internal/httpapi", mod+"internal/qrbill",
			mod+"internal/gen/schulkern/common/v1", mod+"internal/gen/schulkern/epochs/v1", mod+"internal/domain/epochs/draw"),
		"internal/domain/epochs/draw/x.go": imports("draw", mod+"internal/domain/epochs"),
		"internal/app/x.go":                imports("app", mod+"internal/domain/epochs"),
		"internal/seed/x.go":               imports("seed", mod+"internal/domain/epochs"),
		"cmd/schulkern/main.go":            imports("main", mod+"internal/domain/epochs"),
		"tools/x/main.go":                  imports("main", mod+"internal/domain/epochs"),
		// Not Go, hidden or test data: not read.
		"internal/domain/epochs/testdata/x.go": imports("x", mod+"internal/domain/meals"),
		".cache/x.go":                          imports("x", mod+"internal/domain/meals"),
		"internal/domain/epochs/README.txt":    "internal/domain/meals",
	})
	var out strings.Builder
	if code := run(root, &out); code != 0 || !strings.Contains(out.String(), "import-graph: ok (6 packages, 1 features)") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestImportGraph_notMeasured(t *testing.T) {
	var out strings.Builder
	if code := run(t.TempDir(), &out); code != 2 || !strings.Contains(out.String(), "not measured") {
		t.Fatalf("without go.mod: exit %d: %s", code, out.String())
	}
	out.Reset()
	if code := run(tree(t, map[string]string{}), &out); code != 2 || !strings.Contains(out.String(), "no Go file") {
		t.Fatalf("without Go files: exit %d: %s", code, out.String())
	}
	out.Reset()
	if code := run(tree(t, map[string]string{"x.go": "package"}), &out); code != 2 || !strings.Contains(out.String(), "not measured") {
		t.Fatalf("a file that does not parse: exit %d: %s", code, out.String())
	}
	out.Reset()
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "go.mod"), []byte("go 1.27.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run(bad, &out); code != 2 || !strings.Contains(out.String(), "no module line") {
		t.Fatalf("go.mod without a module: exit %d: %s", code, out.String())
	}
}
