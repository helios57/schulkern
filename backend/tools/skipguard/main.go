// Command skipguard fails the build when a Go test can report success without
// running (AGENTS.md §6.1, ADR-11).
//
// Ported from lernja-proto/sdk/go/cmd/skipguard: the same AST rules, on the
// standard library only. The workflow rule is simpler than the original (no
// YAML resolution of variables), because here every `go test` call lives in
// ci/gates.sh.
//
// Rules:
//
//	no-skip      no t.Skip, t.Skipf or t.SkipNow on a *testing.T, *testing.B or
//	             testing.TB, unless it sits inside `if testing.Short()` or carries
//	             a `//skipguard:allow <reason>` directive on its line or the line
//	             above. In a _test.go file the rule covers every .Skip, .Skipf
//	             and .SkipNow selector, whatever its receiver and whether it is
//	             called or only named (a wrapper, a struct field, a method
//	             value). Allowances are printed on every run; one that
//	             suppresses nothing is a finding.
//	no-testmain  no TestMain without a directive: it decides whether m.Run() is
//	             called at all, so a package's tests can pass without running.
//	no-build-tag no build constraint in a _test.go file other than `e2e` (the
//	             test build's tag, which the gates always set): a test behind a
//	             tag nobody passes compiles nowhere and counts as green.
//	no-bypass    none of the bypass names (ForceLogin, SkipMFA) as an identifier
//	             or inside a string literal. Comments may name them.
//	no-short     no script or workflow passes -short to `go test`; otherwise the
//	             testing.Short() carve-out would switch tests off everywhere.
//
// Usage: go run ./tools/skipguard [-scripts dir,dir] [root ...]
// Exit codes: 0 clean, 1 findings, 2 nothing was measured.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const allowDirective = "//skipguard:allow"

var bypassTokens = []string{"ForceLogin", "SkipMFA"}

type result struct {
	findings   []string
	allowances []string
	goFiles    int
	shortSkips int
	scripts    int
	goTests    int
}

func main() {
	scripts := flag.String("scripts", "", "comma-separated directories whose *.sh, *.yml and *.yaml files are checked for `go test -short`")
	flag.Parse()
	roots := flag.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}

	var res result
	for _, root := range roots {
		if err := scanTree(root, &res); err != nil {
			fmt.Fprintf(os.Stderr, "skipguard: not measured: %v\n", err)
			os.Exit(2)
		}
	}
	if res.goFiles == 0 {
		fmt.Fprintf(os.Stderr, "skipguard: not measured: no Go files under %v\n", roots)
		os.Exit(2)
	}
	if *scripts != "" {
		for _, dir := range strings.Split(*scripts, ",") {
			if err := scanScripts(dir, &res); err != nil {
				fmt.Fprintf(os.Stderr, "skipguard: not measured: %v\n", err)
				os.Exit(2)
			}
		}
		if res.goTests == 0 {
			fmt.Fprintf(os.Stderr, "skipguard: not measured: no `go test` call in %s\n", *scripts)
			os.Exit(2)
		}
	}

	sort.Strings(res.allowances)
	for _, a := range res.allowances {
		fmt.Printf("skipguard: allowed %s\n", a)
	}
	if len(res.findings) > 0 {
		sort.Strings(res.findings)
		for _, f := range res.findings {
			fmt.Fprintln(os.Stderr, f)
		}
		fmt.Fprintf(os.Stderr, "skipguard: %d finding(s)\n", len(res.findings))
		os.Exit(1)
	}
	fmt.Printf("skipguard: ok (%d Go files, %d script files with %d `go test` calls, %d testing.Short() skips, %d allowances)\n",
		res.goFiles, res.scripts, res.goTests, res.shortSkips, len(res.allowances))
}

func scanTree(root string, res *result) error {
	fset := token.NewFileSet()
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "vendor", ".git", "node_modules", "testdata":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		return scanFile(fset, path, res)
	})
}

type allowance struct {
	reason, pos string
	used        bool
}

func scanFile(fset *token.FileSet, path string, res *result) error {
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	res.goFiles++
	isTest := strings.HasSuffix(path, "_test.go")

	allowed := map[int]*allowance{}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, allowDirective) {
				p := fset.Position(c.Pos())
				allowed[p.Line] = &allowance{
					reason: strings.TrimSpace(strings.TrimPrefix(c.Text, allowDirective)),
					pos:    p.String(),
				}
			}
		}
	}

	// This package declares the bypass names; everything else may not hold them.
	if filepath.Base(filepath.Dir(path)) != "skipguard" {
		ast.Inspect(file, func(n ast.Node) bool {
			var text string
			switch v := n.(type) {
			case *ast.Ident:
				text = v.Name
			case *ast.BasicLit:
				text = v.Value
			default:
				return true
			}
			for _, tok := range bypassTokens {
				if strings.Contains(text, tok) {
					res.findings = append(res.findings, fmt.Sprintf("%s: [no-bypass] test bypass name %q",
						fset.Position(n.Pos()), tok))
				}
			}
			return true
		})
	}

	if isTest {
		for _, group := range file.Comments {
			for _, c := range group.List {
				if c.Pos() > file.Package || !(constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text)) {
					continue
				}
				expr, err := constraint.Parse(c.Text)
				if tag, ok := expr.(*constraint.TagExpr); err != nil || !ok || tag.Tag != "e2e" {
					res.findings = append(res.findings, fset.Position(c.Pos()).String()+
						": [no-build-tag] a test file behind a build constraint other than `e2e` is compiled by no gate and counts as green")
				}
			}
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if isTest && fn.Recv == nil && fn.Name.Name == "TestMain" {
				if pos := fset.Position(fn.Pos()); !suppress(allowed, pos.Line) {
					res.findings = append(res.findings, pos.String()+
						": [no-testmain] TestMain decides whether the tests run at all; remove it, or state why with //skipguard:allow <reason>")
				}
			}
			if fn.Body != nil {
				walkSkips(fset, fn.Body, testingParams(fn.Type), isTest, allowed, res)
			}
			return false
		case *ast.FuncLit:
			walkSkips(fset, fn.Body, testingParams(fn.Type), isTest, allowed, res)
			return false
		}
		return true
	})

	for _, a := range allowed {
		if !a.used {
			res.findings = append(res.findings, a.pos+": [stale-allowance] //skipguard:allow suppresses nothing here")
			continue
		}
		res.allowances = append(res.allowances, a.pos+": "+a.reason)
	}
	return nil
}

// testingParams returns the parameter names bound to *testing.T, *testing.B or testing.TB.
func testingParams(ft *ast.FuncType) map[string]bool {
	out := map[string]bool{}
	if ft == nil || ft.Params == nil {
		return out
	}
	for _, p := range ft.Params.List {
		e := p.Type
		if star, ok := e.(*ast.StarExpr); ok {
			e = star.X
		}
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "testing" || (sel.Sel.Name != "T" && sel.Sel.Name != "B" && sel.Sel.Name != "TB") {
			continue
		}
		for _, n := range p.Names {
			out[n.Name] = true
		}
	}
	return out
}

// condIsShort accepts exactly testing.Short() or an && chain containing it; a
// negation would skip in the lane that must run everything.
func condIsShort(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return condIsShort(v.X)
	case *ast.BinaryExpr:
		return v.Op == token.LAND && (condIsShort(v.X) || condIsShort(v.Y))
	case *ast.CallExpr:
		sel, ok := v.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Short" {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && pkg.Name == "testing"
	}
	return false
}

func walkSkips(fset *token.FileSet, body ast.Node, handles map[string]bool, isTest bool, allowed map[int]*allowance, res *result) {
	report := func(at token.Pos, inShort bool) {
		pos := fset.Position(at)
		switch {
		case inShort:
			res.shortSkips++
		case suppress(allowed, pos.Line):
		default:
			res.findings = append(res.findings, pos.String()+
				": [no-skip] a skipped test reports success without running; fail instead, or guard a slow test with `if testing.Short()`")
		}
	}
	var visit func(node ast.Node, inShort bool)
	visit = func(node ast.Node, inShort bool) {
		switch v := node.(type) {
		case nil:
			return
		case *ast.IfStmt:
			if v.Init != nil {
				visit(v.Init, inShort)
			}
			visit(v.Body, inShort || condIsShort(v.Cond))
			if v.Else != nil {
				visit(v.Else, inShort)
			}
			return
		case *ast.FuncLit:
			walkSkips(fset, v.Body, testingParams(v.Type), isTest, allowed, res)
			return
		case *ast.SelectorExpr:
			// In a test file every Skip selector counts: a call on any receiver, or the method
			// taken as a value and called elsewhere.
			if isTest && isSkipName(v.Sel.Name) {
				report(v.Pos(), inShort)
			}
		case *ast.CallExpr:
			if name, ok := skipCall(v); ok && handles[name] && !isTest {
				report(v.Pos(), inShort)
			}
		}
		for _, child := range children(node) {
			visit(child, inShort)
		}
	}
	visit(body, false)
}

func suppress(allowed map[int]*allowance, line int) bool {
	for _, l := range []int{line, line - 1} {
		if a, ok := allowed[l]; ok && a.reason != "" {
			a.used = true
			return true
		}
	}
	return false
}

func skipCall(call *ast.CallExpr) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	if !isSkipName(sel.Sel.Name) {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	return id.Name, true
}

func isSkipName(name string) bool {
	return name == "Skip" || name == "Skipf" || name == "SkipNow"
}

func children(n ast.Node) []ast.Node {
	var out []ast.Node
	ast.Inspect(n, func(c ast.Node) bool {
		if c == nil || c == n {
			return c == n
		}
		out = append(out, c)
		return false
	})
	return out
}

var (
	goTestCall = regexp.MustCompile(`\bgo\s+test\b`)
	shortFlag  = regexp.MustCompile(`(^|[\s"'=])--?short($|[\s"'\\])`)
)

// scanScripts looks at every non-comment line of the scripts and workflows in dir.
func scanScripts(dir string, res *result) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")) {
			continue
		}
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		res.scripts++
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") || !goTestCall.MatchString(line) {
				continue
			}
			res.goTests++
			if shortFlag.MatchString(line) {
				res.findings = append(res.findings, fmt.Sprintf("%s:%d: [no-short] `go test` gets -short here; tests guarded by testing.Short() would run nowhere", path, i+1))
			}
		}
	}
	return nil
}
