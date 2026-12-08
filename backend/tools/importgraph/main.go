// Command importgraph is the import-graph gate of ADR-24 (AGENTS.md §0.3, §5 "Features &
// adapters"): features are independent of each other and core does not depend on them.
//
// Rules, on the direct imports of every .go file under the root (tests and every build tag
// included; testdata and hidden directories left out):
//
//	feature    a package under internal/domain/<feature> imports only internal/core/..., the
//	           shared libraries (internal/{clock,crypto,httpapi,i18n,migrate,pdf,qr,qrbill,
//	           iso20022,testfx}), the generated packages of core (internal/gen/schulkern/
//	           {common,core,events}) and its own (internal/gen/schulkern/<feature>), and its own
//	           packages; never another feature, the composition roots or anything else of the
//	           module.
//	core       no other package imports internal/domain/..., except the composition roots
//	           internal/app, internal/seed, cmd/... and tools/..., which wire the features.
//
// The direct imports suffice: a feature reaches another one only through a package that
// imports it, and every package but the roots is held to the rules.
//
// Usage: go run ./tools/importgraph [root]   (root: the directory of backend/go.mod, default ".")
// Exit codes: 0 clean, 1 findings, 2 nothing was measured.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const domain = "internal/domain/"

// shared are the shared libraries a feature may import (AGENTS.md §4, layout).
var shared = []string{
	"internal/clock", "internal/crypto", "internal/httpapi", "internal/i18n", "internal/migrate",
	"internal/pdf", "internal/qr", "internal/qrbill", "internal/iso20022", "internal/testfx",
}

// coreGen are the generated packages of core's proto packages.
var coreGen = []string{"common", "core", "events"}

// roots may import features: they wire the installation.
var roots = []string{"internal/app", "internal/seed", "cmd", "tools"}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	os.Exit(run(root, os.Stdout))
}

// run checks the tree at root and returns the exit code.
func run(root string, out io.Writer) int {
	module, err := modulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		fmt.Fprintf(out, "import-graph: not measured: %v\n", err)
		return 2
	}
	findings, packages, features, err := check(root, module)
	if err != nil {
		fmt.Fprintf(out, "import-graph: not measured: %v\n", err)
		return 2
	}
	if packages == 0 {
		fmt.Fprintln(out, "import-graph: not measured: no Go file under", root)
		return 2
	}
	for _, f := range findings {
		fmt.Fprintln(out, f)
	}
	if len(findings) > 0 {
		fmt.Fprintf(out, "import-graph: %d findings; a feature imports only internal/core/... and shared libraries, never another feature, and core never imports a feature (ADR-24)\n", len(findings))
		return 1
	}
	fmt.Fprintf(out, "import-graph: ok (%d packages, %d features)\n", packages, features)
	return 0
}

// modulePath reads the module line of a go.mod.
func modulePath(goMod string) (string, error) {
	f, err := os.Open(goMod)
	if err != nil {
		return "", err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(s.Text()), "module "); ok {
			if p, err := strconv.Unquote(strings.TrimSpace(rest)); err == nil {
				return p, nil
			}
			return strings.TrimSpace(rest), nil
		}
	}
	if err := s.Err(); err != nil {
		return "", err
	}
	return "", errors.New(goMod + " has no module line")
}

// featureOf returns the feature a package directory (relative, slash-separated) belongs to.
func featureOf(dir string) (name string, ok bool) {
	rest, ok := strings.CutPrefix(dir+"/", domain)
	if !ok {
		return "", false
	}
	name, _, _ = strings.Cut(rest, "/")
	return name, true
}

// under reports whether dir is p or below it.
func under(dir, p string) bool { return dir == p || strings.HasPrefix(dir, p+"/") }

func check(root, module string) (findings []string, packages, features int, err error) {
	fset := token.NewFileSet()
	dirs := map[string]bool{}
	feats := map[string]bool{}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (name == "testdata" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		relFile, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		relFile = filepath.ToSlash(relFile)
		dir := path.Dir(relFile)
		file, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		dirs[dir] = true
		own, inFeature := featureOf(dir)
		if inFeature && own == "" {
			findings = append(findings, relFile+": internal/domain holds only feature directories (internal/domain/<feature>)")
			return nil
		}
		if inFeature {
			feats[own] = true
		}
		for _, spec := range file.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			target, ok := strings.CutPrefix(imp, module+"/")
			if !ok {
				continue // the standard library or another module (the dependency gate judges those)
			}
			if f := judge(dir, own, inFeature, target); f != "" {
				findings = append(findings, fmt.Sprintf("%s:%d: %s", relFile, fset.Position(spec.Pos()).Line, f))
			}
		}
		return nil
	})
	slices.Sort(findings)
	return findings, len(dirs), len(feats), err
}

// judge returns why an import of target (module-relative) from dir is not allowed, or "".
func judge(dir, own string, inFeature bool, target string) string {
	other, targetIsFeature := featureOf(target)
	if !inFeature {
		if !targetIsFeature {
			return ""
		}
		for _, r := range roots {
			if under(dir, r) {
				return ""
			}
		}
		return fmt.Sprintf("%s imports the feature %q (%s); core and the shared libraries never import a feature, only the composition roots (internal/app, internal/seed, cmd, tools) do", dir, other, target)
	}
	switch {
	case targetIsFeature && other == own:
		return ""
	case targetIsFeature:
		return fmt.Sprintf("the feature %q imports the feature %q (%s); a feature imports only internal/core/... and shared libraries, never another feature", own, other, target)
	case under(target, "internal/core"):
		return ""
	}
	for _, s := range shared {
		if under(target, s) {
			return ""
		}
	}
	if gen, ok := strings.CutPrefix(target, "internal/gen/schulkern/"); ok {
		pkg, _, _ := strings.Cut(gen, "/")
		if pkg == own || slices.Contains(coreGen, pkg) {
			return ""
		}
		return fmt.Sprintf("the feature %q imports the generated package of %q (%s); a feature imports only core's and its own messages", own, pkg, target)
	}
	return fmt.Sprintf("the feature %q imports %s, which is neither internal/core/... nor a shared library", own, target)
}
