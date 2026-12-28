package offerings

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every way to announce a change of an offering judges the decisions about it at its end (covers.Finish): the commands do it in Service.command, and whatever
// reaches changed or announce without it is listed here with who does it. A new one is red until somebody has looked at it.
func TestFollowed_everyWay(t *testing.T) {
	want := map[string]string{
		"(Handover).HandOver":    "Handover.End, after its last unit",
		"(Service).replayCancel": "itself, as its last step",
		"ImportDraft":            "a new draft, about which nobody decided",
		"(Service).RemoveCopy":   "drafts alone, about which nobody decided",
	}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string][]string{} // by function: whom it calls outside of a command
	inside := map[string]bool{}    // whom a command calls
	names := map[string]string{}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := parser.ParseFile(token.NewFileSet(), f.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range src.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := fn.Name.Name
			names[key] = key
			if fn.Recv != nil {
				of := fn.Recv.List[0].Type
				if star, ok := of.(*ast.StarExpr); ok {
					of = star.X
				}
				names[key] = "(" + of.(*ast.Ident).Name + ")." + key
			}
			var in *ast.CallExpr // the command being read
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				called := ""
				switch x := call.Fun.(type) {
				case *ast.Ident:
					called = x.Name
				case *ast.SelectorExpr:
					if of, ok := x.X.(*ast.Ident); !ok || !slices.ContainsFunc(src.Imports, func(i *ast.ImportSpec) bool { return strings.HasSuffix(strings.Trim(i.Path.Value, `"`), "/"+of.Name) }) {
						called = x.Sel.Name
					}
				}
				switch {
				case called == "command":
					in = call
				case in != nil && call.Pos() < in.End():
					inside[called] = true // followed by the finish of the command
				default:
					calls[key] = append(calls[key], called)
				}
				return true
			})
		}
	}
	reaches := map[string]bool{"changed": true, "announce": true}
	for again := true; again; {
		again = false
		for fn, list := range calls {
			if !reaches[fn] && slices.ContainsFunc(list, func(x string) bool { return reaches[x] }) {
				reaches[fn], again = true, true
			}
		}
	}
	// The ways in are those that nothing else here calls.
	got := map[string]string{}
	for fn := range reaches {
		inner := inside[fn]
		for by, list := range calls {
			inner = inner || by != fn && slices.Contains(list, fn)
		}
		if !inner || ast.IsExported(fn) {
			got[names[fn]] = want[names[fn]]
		}
	}
	if a, b := slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)); !slices.Equal(a, b) {
		t.Errorf("ways to announce a change of an offering outside a command: %q, known are %q; a new one must end with finish or covers.Finish", a, b)
	}
}
