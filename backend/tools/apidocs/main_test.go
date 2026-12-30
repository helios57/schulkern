package main

import (
	"encoding/json"
	"flag"
	"os"
	"os/exec"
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

func TestRun_writesTheThreeFilesOrNothing(t *testing.T) {
	// The mini RPCs have no rule in authz, so run() with the real rules reports them: nothing is written.
	out := t.TempDir()
	err := run("testdata/mini.binpb", out, "", authzRights)
	if err == nil || !strings.Contains(err.Error(), "no authz rule") {
		t.Fatalf("run = %v", err)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("an incomplete API writes nothing: %v", entries)
	}
	if err := run("testdata/missing.binpb", out, "", miniRights); err == nil {
		t.Error("a missing image fails")
	}
	if err := run("testdata/mini.binpb", out, "testdata/none.txt", miniRights); err == nil {
		t.Error("a missing list fails")
	}
	bad := filepath.Join(t.TempDir(), "bad.binpb")
	if err := os.WriteFile(bad, []byte("not a descriptor set \xff"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(bad, out, "", miniRights); err == nil {
		t.Error("an image that is none fails")
	}
	// With the rules and the list of the mini proto the three files are written.
	list := filepath.Join(t.TempDir(), "list.txt")
	if err := os.WriteFile(list, []byte("/schulkern.mini.v1.MiniService/ListStudents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run("testdata/mini.binpb", out, list, miniRights); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"openapi.json", "methods.json", "llms.txt"} {
		if b, err := os.ReadFile(filepath.Join(out, name)); err != nil || len(b) == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The rights of the real rules: a rule gives the action, the row, the roles and the marks; no rule, no rights.
func TestAuthzRights(t *testing.T) {
	r, ok := authzRights("/schulkern.core.v1.MasterDataService/SetRoles")
	if !ok || r.Action == "" || r.Row == "" || !r.StepUp || r.ReadOnly || r.BrowserOnly || len(r.Roles) != 2 {
		t.Errorf("SetRoles: %+v %v", r, ok)
	}
	if r, ok := authzRights("/schulkern.core.v1.MasterDataService/ListPeople"); !ok || !r.ReadOnly {
		t.Errorf("ListPeople: %+v %v", r, ok)
	}
	if _, ok := authzRights("/nothing.V1/Here"); ok {
		t.Error("an RPC without a rule has no rights")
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

func TestSamplesAndMarks(t *testing.T) {
	for name, want := range map[string]string{
		"idempotency_key": sampleKey, "student_id": sampleID, "id": sampleID, "first_name": "Mia", "last_name": "Beispiel",
		"locale": "de-CH", "contact_email": "mia.beispiel@example.ch", "override_reason": "<free text from the person>",
		"start_date": sampleDate, "query": "Beispiel", "class_name": "3./4. Klasse", "title": "Beispiel",
		"mobile_phone": "+41 79 000 00 00", "other": "Beispiel",
	} {
		if got := sampleString(name); got != want {
			t.Errorf("sampleString(%q) = %q, want %q", name, got, want)
		}
	}
	if got := marksOf(Rights{BrowserOnly: true, Roles: []string{"A"}}); got != " [browser only]" {
		t.Errorf("marks = %q", got)
	}
	if got := marksOf(Rights{Roles: make([]string, roleCount), StepUp: true, ReadOnly: true}); got != " [read only; step-up; every role]" {
		t.Errorf("marks = %q", got)
	}
	if got := marksOf(Rights{}); got != "" {
		t.Errorf("marks = %q", got)
	}
	if got := oneLine(strings.Repeat("a b\n", 100)); len(got) != 220 || strings.Contains(got, "\n") {
		t.Errorf("oneLine = %d", len(got))
	}
	if featureOf("schulkern.epochs.v1") != "epochs" || featureOf("schulkern.core.v1") != "" || featureOf("x") != "" {
		t.Error("featureOf")
	}
	if rightsText(Rights{}) != "no role" || !strings.Contains(rightsText(Rights{Roles: []string{"A"}, Row: "r", ReadOnly: true, BrowserOnly: true, StepUp: true}), "browser only") {
		t.Error("rightsText")
	}
}

// CANCELLED is a state of an offering as well as a gRPC code; only the codes the comment names with the others count.
func TestCodesIgnoreTheCancelledState(t *testing.T) {
	if got := codesOf("The offering becomes CANCELLED and NOT_FOUND follows."); len(got) != 1 || got[0] != "NOT_FOUND" {
		t.Errorf("codes = %v", got)
	}
}

func TestLeadRE(t *testing.T) {
	for in, want := range map[string]string{"Slice 2D.5 (UJ-17.S57, E37): the school admin enrols.": "the school admin enrols.", "Slice 1A.2: x": "x", "Slices are fine": ""} {
		if got := leadRE.FindString(in); (want == "") != (got == "") || (want != "" && in[len(got):] != want) {
			t.Errorf("leadRE(%q) = %q", in, got)
		}
	}
}

func TestStripPointers(t *testing.T) {
	for in, want := range map[string]string{
		"A real rule (a real rule; slice 2D.5, UJ-14.E4) stays.":         "A real rule (a real rule) stays.",
		"Adds a student (slice 1A.2; UJ-17.S57, S66, E37; REQ-X-Y-001).": "Adds a student.",
		"Moves it (board Planner, slice 2D.9) at once.":                  "Moves it (board Planner) at once.",
		"No pointer (the school admin) here.":                            "No pointer (the school admin) here.",
		"Two (ADR-27) and (UJ-11.S22, E23) go.":                          "Two and go.",
	} {
		if got := stripPointers(in); got != want {
			t.Errorf("stripPointers(%q) = %q, want %q", in, got, want)
		}
	}
}

// An example never fills the decisions of a person, switches a preview on and leaves the key to the header of the curl.
func TestExamples_noDecisionsNoFixedKey(t *testing.T) {
	for _, name := range []string{"override_reason"} {
		if !skipInExample(name) {
			t.Errorf("%s is left out of an example", name)
		}
	}
	if skipInExample("send_request") || skipInExample("reason") || skipInExample("preview") {
		t.Error("only the reason of an override is left out: the switches are placeholders of a template")
	}
	docs, _, err := build(loadMini(t), miniRights, "$URL")
	if err != nil {
		t.Fatal(err)
	}
	add := docs.Methods[0]
	body, _ := compact(add.Example)
	if strings.Contains(body, "overrideReason") || !strings.Contains(body, `"idempotencyKey":"<new UUID per change>"`) {
		t.Errorf("example = %s", body)
	}
	if !strings.HasPrefix(add.Curl, `KEY=$(uuidgen); echo "Idempotency-Key: $KEY"`) || !strings.Contains(add.Curl, `-H "Idempotency-Key: $KEY"`) || strings.Contains(add.Curl, "idempotencyKey") || strings.Contains(add.Curl, "new UUID") {
		t.Errorf("curl = %s", add.Curl)
	}
	if strings.Contains(docs.Methods[1].Curl, "Idempotency-Key") {
		t.Error("a read has no key")
	}
}

func TestOneLineCutsOnARune(t *testing.T) {
	if got := oneLine(strings.Repeat("ü", 300)); len([]rune(got)) != 220 || !strings.HasSuffix(got, "...") {
		t.Errorf("oneLine = %d runes", len([]rune(got)))
	}
}

// A curl pastes into a shell: every line but the last ends with a backslash, and no line break is the two characters
// backslash and n.
func TestCurl_hasRealLineBreaks(t *testing.T) {
	docs, _, err := build(loadMini(t), miniRights, "$URL")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range docs.Methods {
		if strings.Contains(m.Curl, backslash+"n") {
			t.Errorf("%s: the curl holds a backslash and an n: %q", m.Name, m.Curl)
		}
		lines := strings.Split(m.Curl, "\n")
		if len(lines) < 2 {
			t.Errorf("%s: the curl is one line: %q", m.Name, m.Curl)
		}
		for _, l := range lines[:len(lines)-1] {
			if strings.HasPrefix(l, "KEY=") { // the key is made on a line of its own
				continue
			}
			if !strings.HasSuffix(l, " "+backslash) {
				t.Errorf("%s: the line %q does not end with a backslash", m.Name, l)
			}
		}
	}
}

func TestReasonsAndWarningsComeApart(t *testing.T) {
	r, w := reasonsOf(`FAILED_PRECONDITION "STEP_UP_REQUIRED"; "type_in_use:<label>:<n>" and "plan_confirmed"; the warning "CLASH" and "RULE_GRADE"`)
	if strings.Join(r, ",") != "step_up_required,type_in_use:<label>:<n>,plan_confirmed" || strings.Join(w, ",") != "CLASH,RULE_GRADE" {
		t.Errorf("reasons %v, warnings %v", r, w)
	}
}

func TestStripPointers_bareSliceIds(t *testing.T) {
	for in, want := range map[string]string{
		"Reads it (2D.12) at once.":                 "Reads it at once.",
		"Reads it (slice 1A.10/1B.3/2A.7) at once.": "Reads it at once.",
		"Reads it (the office, 2D.2) at once.":      "Reads it (the office) at once.",
		"Lists 12.5 hours (not 2D) here.":           "Lists 12.5 hours (not 2D) here.",
	} {
		if got := stripPointers(in); got != want {
			t.Errorf("stripPointers(%q) = %q, want %q", in, got, want)
		}
	}
}

// A single quote in a body is closed, written escaped and opened again, so the curl parses and sends the body as it is.
func TestCurl_escapesSingleQuotes(t *testing.T) {
	m := Method{Path: "/api/v1/x.Y/Z", Command: true, Example: object{{"note", "it's here"}, {"idempotencyKey", sampleKey}}}
	curl := curlOf(m, "$URL")
	if !strings.Contains(curl, `"note":"it'`+backslash+`''s here"`) || strings.Contains(curl, "idempotencyKey") {
		t.Errorf("curl = %s", curl)
	}
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(curl + string(rune(10)))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("sh -n: %v %s", err, out)
	}
}
