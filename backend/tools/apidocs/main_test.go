package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func miniRights(full string) (Rights, bool) {
	switch full {
	case "/schulkern.mini.v1.MiniService/AddStudent":
		return Rights{Action: "mini.write", Row: "People list", Roles: []string{"SECRETARY", "SCHOOL_ADMIN"}}, true
	case "/schulkern.mini.v1.MiniService/ListStudents":
		return Rights{Action: "mini.read", Row: "People list", Roles: []string{"SECRETARY"}, ReadOnly: true, StepUp: true}, true
	}
	return Rights{}, false
}

func loadMini(t *testing.T) *protoregistry.Files {
	t.Helper()
	raw, err := os.ReadFile("testdata/mini.binpb")
	if err != nil {
		t.Fatal(err)
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	files, err := protodesc.NewFiles(&set)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("%s differs from the generator's output (go test ./tools/apidocs -update rewrites it):\n%s", name, got)
	}
}

// A small proto (a service, a command with fields of every kind, a read, a stream, an enum): the golden files hold what
// the generator writes, the comments as the purpose, the rights as given, the marks and the example.
func TestGenerator_goldenFiles(t *testing.T) {
	docs, problems, err := build(loadMini(t), miniRights, "$URL")
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if len(docs.Methods) != 2 || len(docs.streams) != 1 || docs.streams[0] != "/schulkern.mini.v1.MiniService/Watch" {
		t.Fatalf("methods %d, streams %v: the stream is left out and the two unary RPCs stay", len(docs.Methods), docs.streams)
	}
	add := docs.Methods[0]
	if !add.Command || !add.Overridable || !add.Warnings || add.Feature != "mini" {
		t.Errorf("AddStudent marks: %+v", add)
	}
	if strings.Contains(add.Description, "slice 0.0") || strings.Contains(add.Description, "UJ-00") {
		t.Errorf("the pointers into the project's documents stay out: %q", add.Description)
	}
	if got := strings.Join(add.Codes, ","); got != "INVALID_ARGUMENT,ALREADY_EXISTS" {
		t.Errorf("codes = %s", got)
	}
	if got := strings.Join(add.Reasons, ","); got != "name,twin" {
		t.Errorf("reasons = %s", got)
	}
	api, err := openAPI(docs)
	if err != nil {
		t.Fatal(err)
	}
	methods, err := json.MarshalIndent(map[string]any{"version": 1, "methods": docs.Methods}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "mini.openapi.json", append(api, '\n'))
	golden(t, "mini.methods.json", append(methods, '\n'))
	golden(t, "mini.llms.txt", llmsText(docs))
}

// An RPC without a rule or a comment, an RPC whose comment names no error code, and a stale or wrong entry of the list
// all fail the generator: nothing is written for an incomplete API.
func TestGenerator_problems(t *testing.T) {
	_, problems, err := build(loadMini(t), func(full string) (Rights, bool) {
		if strings.HasSuffix(full, "AddStudent") {
			return Rights{}, false
		}
		return miniRights(full)
	}, "$URL")
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "AddStudent: no authz rule") {
		t.Errorf("problems = %v", problems)
	}
	docs, _, _ := build(loadMini(t), miniRights, "$URL")
	got := errorProblems(docs, map[string]bool{})
	if len(got) != 1 || !strings.Contains(got[0], "ListStudents: the comment names no error code") {
		t.Errorf("a comment without a code: %v", got)
	}
	ok := map[string]bool{"/schulkern.mini.v1.MiniService/ListStudents": true}
	if got := errorProblems(docs, ok); len(got) != 0 {
		t.Errorf("a listed read is fine: %v", got)
	}
	bad := map[string]bool{"/schulkern.mini.v1.MiniService/ListStudents": true, "/schulkern.mini.v1.MiniService/AddStudent": true, "/x.Y/Z": true}
	got = errorProblems(docs, bad)
	if len(got) != 2 || !strings.Contains(strings.Join(got, "\n"), "AddStudent: the comment names an error code but the RPC is on") || !strings.Contains(strings.Join(got, "\n"), "/x.Y/Z: on ci/apidocs-no-errors.txt but no RPC") {
		t.Errorf("stale entries: %v", got)
	}
}

func TestRun_writesTheThreeFiles(t *testing.T) {
	// The mini RPCs have no rule in authz, so run() reports them: nothing is written.
	out := t.TempDir()
	err := run("testdata/mini.binpb", out, "")
	if err == nil || !strings.Contains(err.Error(), "no authz rule") {
		t.Fatalf("run = %v", err)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("an incomplete API writes nothing: %v", entries)
	}
	if err := run("testdata/missing.binpb", out, ""); err == nil {
		t.Error("a missing image fails")
	}
}

func TestSummaryAndLists(t *testing.T) {
	if got := summaryOf("One. Two."); got != "One." {
		t.Errorf("summary = %q", got)
	}
	if got := summaryOf("No stop"); got != "No stop" {
		t.Errorf("summary = %q", got)
	}
	if got := readListFile(t, "# c\n\n/a.B/C\n"); !got["/a.B/C"] || len(got) != 1 {
		t.Errorf("list = %v", got)
	}
}

func readListFile(t *testing.T, body string) map[string]bool {
	t.Helper()
	p := filepath.Join(t.TempDir(), "list.txt")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readList(p)
	if err != nil {
		t.Fatal(err)
	}
	if empty, _ := readList(""); len(empty) != 0 {
		t.Error("no file, no list")
	}
	if _, err := readList(filepath.Join(t.TempDir(), "none.txt")); err == nil {
		t.Error("a missing list fails")
	}
	return got
}
