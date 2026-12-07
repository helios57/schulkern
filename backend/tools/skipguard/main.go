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
//	             testing.TB. In a _test.go file the rule covers every .Skip,
//	             .Skipf and .SkipNow selector, whatever its receiver and whether
//	             it is called or only named (a wrapper, a struct field, a method
//	             value). There is one exception, fixed here and not open to a
//	             free-text reason: the skip in internal/testfx/testfx.go behind
//	             `//skipguard:allow no-database` (the declared absence of
//	             PostgreSQL, AGENTS.md §3). The gates always have PostgreSQL, and
//	             ci/go-test-report.mjs fails on any test that did skip.
//	no-allowance any other //skipguard:allow comment.
//	no-testmain  no TestMain: it decides whether m.Run() is called at all, so a
//	             package's tests can pass without running.
//	no-build-tag no build constraint in a _test.go file other than `e2e` under
//	             cmd/schulkern-e2e (the test build's tag, which the gates always
//	             set), and no _test.go file name with a GOOS or GOARCH suffix
//	             (x_windows_test.go): a test the gates never compile counts as
//	             green.
//	no-e2e-tag   no build constraint that names the tag `e2e` (also `!e2e`)
//	             outside cmd/schulkern-e2e: the Go tests run with the tag, the
//	             release is built without it, so such a file would be tested in
//	             one form and shipped in the other.
//	no-bypass    none of the bypass names (ForceLogin, SkipMFA) as an identifier
//	             or inside a string literal. Comments may name them.
//
// Usage: go run ./tools/skipguard [root ...]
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
	"sort"
	"strings"
)

const (
	allowDirective = "//skipguard:allow"
	// The one allowance: this exact comment in this file.
	allowedReason = "no-database"
	allowedFile   = "/internal/testfx/testfx.go"
	// The directory of the test build, the only place of the build tag e2e.
	e2eDir = "/cmd/schulkern-e2e/"
)

var bypassTokens = []string{"ForceLogin", "SkipMFA"}

type result struct {
	findings   []string
	allowances []string
	goFiles    int
}

func main() {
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
	fmt.Printf("skipguard: ok (%d Go files, %d allowance: the declared absence of PostgreSQL in internal/testfx)\n",
		res.goFiles, len(res.allowances))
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
	pos  string
	used bool
}

// The GOOS and GOARCH values the go command knows (go/build/syslist.go): a file
// named x_<os>.go, x_<arch>.go or x_<os>_<arch>.go is compiled only there.
var goosOrGoarch = map[string]bool{}

func init() {
	for _, name := range strings.Fields("aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd openbsd plan9 solaris wasip1 windows zos " +
		"386 amd64 amd64p32 arm armbe arm64 arm64be loong64 mips mipsle mips64 mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv riscv64 s390 s390x sparc sparc64 wasm") {
		goosOrGoarch[name] = true
	}
}

// platformSuffix returns the GOOS or GOARCH suffix of a _test.go file name, or "".
func platformSuffix(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), "_test.go")
	parts := strings.Split(name, "_")
	if last := parts[len(parts)-1]; len(parts) > 1 && goosOrGoarch[last] {
		return last
	}
	return ""
}

// namesTag reports whether a build constraint mentions tag, negated or not.
func namesTag(expr constraint.Expr, tag string) bool {
	switch v := expr.(type) {
	case *constraint.TagExpr:
		return v.Tag == tag
	case *constraint.NotExpr:
		return namesTag(v.X, tag)
	case *constraint.AndExpr:
		return namesTag(v.X, tag) || namesTag(v.Y, tag)
	case *constraint.OrExpr:
		return namesTag(v.X, tag) || namesTag(v.Y, tag)
	}
	return false
}

func scanFile(fset *token.FileSet, path string, res *result) error {
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	res.goFiles++
	isTest := strings.HasSuffix(path, "_test.go")
	slashed := "/" + filepath.ToSlash(path)
	inE2E := strings.Contains(slashed, e2eDir)

	allowed := map[int]*allowance{}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if !strings.HasPrefix(c.Text, allowDirective) {
				continue
			}
			p := fset.Position(c.Pos())
			if c.Text != allowDirective+" "+allowedReason || !strings.HasSuffix(slashed, allowedFile) {
				res.findings = append(res.findings, p.String()+
					": [no-allowance] //skipguard:allow is accepted in one place only, internal/testfx/testfx.go, as `//skipguard:allow "+allowedReason+"`")
				continue
			}
			allowed[p.Line] = &allowance{pos: p.String()}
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

	if suffix := platformSuffix(path); isTest && suffix != "" {
		res.findings = append(res.findings, path+
			":1:1: [no-build-tag] the file name ends in _"+suffix+"_test.go, so the tests compile only there; the gates would count them as green")
	}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if c.Pos() > file.Package || !(constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text)) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			tag, plain := expr.(*constraint.TagExpr)
			isE2E := err == nil && plain && tag.Tag == "e2e"
			pos := fset.Position(c.Pos()).String()
			switch {
			case isE2E && inE2E:
			case err == nil && namesTag(expr, "e2e"):
				res.findings = append(res.findings, pos+
					": [no-e2e-tag] the build tag e2e belongs to cmd/schulkern-e2e only (and there only as `//go:build e2e`): "+
					"the tests run with the tag, the release is built without it")
			case isTest:
				res.findings = append(res.findings, pos+
					": [no-build-tag] a test file behind a build constraint other than `e2e` is compiled by no gate and counts as green")
			}
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if isTest && fn.Recv == nil && fn.Name.Name == "TestMain" {
				res.findings = append(res.findings, fset.Position(fn.Pos()).String()+
					": [no-testmain] TestMain decides whether the tests run at all; remove it")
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
			res.findings = append(res.findings, a.pos+": [no-allowance] //skipguard:allow suppresses nothing here")
			continue
		}
		res.allowances = append(res.allowances, a.pos+": "+allowedReason)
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

func walkSkips(fset *token.FileSet, body ast.Node, handles map[string]bool, isTest bool, allowed map[int]*allowance, res *result) {
	report := func(at token.Pos) {
		pos := fset.Position(at)
		if suppress(allowed, pos.Line) {
			return
		}
		res.findings = append(res.findings, pos.String()+
			": [no-skip] a skipped test reports success without running; let it fail instead")
	}
	var visit func(node ast.Node)
	visit = func(node ast.Node) {
		switch v := node.(type) {
		case nil:
			return
		case *ast.FuncLit:
			walkSkips(fset, v.Body, testingParams(v.Type), isTest, allowed, res)
			return
		case *ast.SelectorExpr:
			// In a test file every Skip selector counts: a call on any receiver, or the method
			// taken as a value and called elsewhere.
			if isTest && isSkipName(v.Sel.Name) {
				report(v.Pos())
			}
		case *ast.CallExpr:
			if name, ok := skipCall(v); ok && handles[name] && !isTest {
				report(v.Pos())
			}
		}
		for _, child := range children(node) {
			visit(child)
		}
	}
	visit(body)
}

func suppress(allowed map[int]*allowance, line int) bool {
	for _, l := range []int{line, line - 1} {
		if a, ok := allowed[l]; ok {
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
