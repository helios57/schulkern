package apidocs_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/care/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/meals/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/schedules/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

// The generated files (slice 1D.21; REQ-TECH-RPC-015): the OpenAPI document is valid OpenAPI 3.1 in structure and names
// every RPC of the API; the data of the page and the guide agree with it. The drift check of ci/gates.sh holds the
// files equal to what the generator writes from the proto.

type op struct {
	OperationID string `json:"operationId"`
	Summary     string `json:"summary"`
	RequestBody struct {
		Content map[string]struct {
			Schema map[string]any `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Description string `json:"description"`
	} `json:"responses"`
	Security []map[string][]string `json:"security"`
	Roles    []string              `json:"x-schulkern-roles"`
}

type document struct {
	OpenAPI string `json:"openapi"`
	Info    struct{ Title, Version string }
	Paths   map[string]map[string]op `json:"paths"`
	Comps   struct {
		Schemes map[string]map[string]any `json:"securitySchemes"`
		Schemas map[string]map[string]any `json:"schemas"`
	} `json:"components"`
}

func TestOpenAPI_isValidAndNamesEveryRPC(t *testing.T) {
	var doc document
	if err := json.Unmarshal(apidocs.OpenAPI.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.1.0" || doc.Info.Title == "" || doc.Info.Version == "" || len(doc.Paths) == 0 {
		t.Fatalf("the header of the document: %+v", doc)
	}
	if doc.Comps.Schemes["bearerKey"]["scheme"] != "bearer" {
		t.Error("the bearer scheme is missing")
	}
	// Every $ref points at a schema the document holds.
	var refs func(v any)
	refs = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if r, ok := x["$ref"].(string); ok {
				name, found := strings.CutPrefix(r, "#/components/schemas/")
				if !found || doc.Comps.Schemas[name] == nil {
					t.Errorf("$ref %q points nowhere", r)
				}
			}
			for _, e := range x {
				refs(e)
			}
		case []any:
			for _, e := range x {
				refs(e)
			}
		}
	}
	for path, item := range doc.Paths {
		post, ok := item["post"]
		if !ok || len(item) != 1 {
			t.Errorf("%s: exactly one POST operation expected: %v", path, item)
			continue
		}
		if !strings.HasPrefix(path, "/api/v1/") || post.OperationID == "" || post.Summary == "" {
			t.Errorf("%s: path, operationId or summary missing", path)
		}
		if post.RequestBody.Content["application/json"].Schema == nil || post.Responses["200"].Description == "" || post.Responses["default"].Description == "" {
			t.Errorf("%s: request body or responses missing", path)
		}
		if len(post.Security) != 1 {
			t.Errorf("%s: security missing", path)
		}
	}
	var whole map[string]any
	_ = json.Unmarshal(apidocs.OpenAPI.Bytes(), &whole)
	refs(whole)
	// Every RPC with a rule is in the document, but the streams.
	streams := []string{"/schulkern.events.v1.EventService/Subscribe", "/schulkern.epochs.v1.SurveyService/ExportSurveyResults",
		"/schulkern.core.v1.ContactListService/GetPhoneList", "/schulkern.core.v1.ContactListService/ExportPhoneList",
		"/schulkern.core.v1.ContactListService/GetClassList", "/schulkern.core.v1.ContactListService/ExportClassListPdf",
		"/schulkern.core.v1.ContactListService/GetCoachList", "/schulkern.core.v1.ContactListService/ExportCoachListPdf",
		"/schulkern.core.v1.SchoolDatesService/ExportDateLetterPdf", "/schulkern.core.v1.FamilyFormService/PrintFamilyForm", "/schulkern.core.v1.PermissionService/ExportAllowed", "/schulkern.epochs.v1.PlanOverviewService/GetPlanOverview", "/schulkern.epochs.v1.PlanOverviewService/ExportWeekPlans",
		"/schulkern.weekplans.v1.WeekPlanService/PrintWeekPlans", "/schulkern.weekplans.v1.WeekPlanService/ExportWeekPlans",
		"/schulkern.health.v1.EmergencyListService/GetEmergencyList", "/schulkern.health.v1.EmergencyListService/PrintEmergencyList",
		"/schulkern.safety.v1.AttendanceService/ExportAttendanceWeek", "/schulkern.meals.v1.LunchListService/ExportLunchWeek",
		"/schulkern.health.v1.DiagnosisService/ListDiagnoses", "/schulkern.health.v1.DiagnosisService/PrintDiagnoses", "/schulkern.health.v1.DiagnosisService/OpenDiagnosisDocument",
		"/schulkern.core.v1.DocumentService/ListDocumentStates", "/schulkern.core.v1.DocumentService/OpenDocument", "/schulkern.core.v1.DocumentService/OpenDocumentLetter", "/schulkern.core.v1.LetterService/OpenLetter", "/schulkern.core.v1.CommuneService/OpenConfirmations",
		"/schulkern.core.v1.ChildListService/ReadChildList", "/schulkern.core.v1.ChildListService/PrintChildList"}
	for _, m := range authz.RPCs() {
		path := "/api/v1/" + strings.TrimPrefix(m, "/")
		if slices.Contains(streams, m) {
			if _, ok := doc.Paths[path]; ok {
				t.Errorf("%s streams and is not in the API", m)
			}
			continue
		}
		if _, ok := doc.Paths[path]; !ok {
			t.Errorf("%s is not in openapi.json", m)
		}
	}
	// The marks come from authz.
	create := doc.Paths["/api/v1/schulkern.core.v1.MasterDataService/CreateStudent"]["post"]
	if !slices.Equal(create.Roles, []string{"SECRETARY", "SCHOOL_ADMIN"}) {
		t.Errorf("CreateStudent roles: %v", create.Roles)
	}
}

func TestMethodsAndGuide_agreeWithTheDocument(t *testing.T) {
	var data struct {
		Version int `json:"version"`
		Methods []struct {
			Service string `json:"service"`
			Name    string `json:"name"`
			Path    string `json:"path"`
			Rights  struct {
				Row         string   `json:"row"`
				Roles       []string `json:"roles"`
				ReadOnly    bool     `json:"readOnly"`
				BrowserOnly bool     `json:"browserOnly"`
				StepUp      bool     `json:"stepUp"`
			} `json:"rights"`
			Description string `json:"description"`
			Curl        string `json:"curl"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(apidocs.Methods.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	var doc document
	_ = json.Unmarshal(apidocs.OpenAPI.Bytes(), &doc)
	if data.Version != 1 || len(data.Methods) != len(doc.Paths) {
		t.Fatalf("methods.json holds %d methods (version %d), openapi.json %d", len(data.Methods), data.Version, len(doc.Paths))
	}
	found := map[string]bool{}
	for _, m := range data.Methods {
		found[m.Service+"/"+m.Name] = true
		if _, ok := doc.Paths[m.Path]; !ok || m.Rights.Row == "" || m.Description == "" || !strings.Contains(m.Curl, m.Path) {
			t.Errorf("%s: path, row, description or curl is missing", m.Path)
		}
	}
	// What the story names.
	for _, want := range []string{"MasterDataService/CreateStudent", "SettingsService/SetSubjectColour", "MasterDataService/SetRoles"} {
		if !found[want] {
			t.Errorf("%s is not documented", want)
		}
	}
	for _, m := range data.Methods {
		switch m.Service + "/" + m.Name {
		case "SettingsService/SetSubjectColour":
			if !slices.Equal(m.Rights.Roles, []string{"SCHOOL_ADMIN"}) {
				t.Errorf("SetSubjectColour roles: %v", m.Rights.Roles)
			}
		case "MasterDataService/SetRoles":
			if !m.Rights.StepUp {
				t.Error("SetRoles is a step-up")
			}
		case "MasterDataService/ListPeople":
			if !m.Rights.ReadOnly {
				t.Error("ListPeople only reads")
			}
		case "AccountService/CreateApiKey":
			if !m.Rights.BrowserOnly {
				t.Error("CreateApiKey stays in the browser")
			}
		}
	}
	guide := string(apidocs.LLMS.Bytes())
	for _, want := range []string{"# Schulkern JSON API", "Authorization: Bearer", "/api/v1/openapi.json", "need a session or a key", "read only", "browser only", "step-up", "MasterDataService/CreateStudent"} {
		if !strings.Contains(guide, want) {
			t.Errorf("llms.txt lacks %q", want)
		}
	}
}

// No example of the documentation carries a decision of a person (override_reason, send_request, confirm...), a fixed
// idempotency key, or a curl with the key in its body.
func TestExamples_carryNoDecisionsAndNoFixedKey(t *testing.T) {
	var data struct {
		Methods []struct {
			Path    string         `json:"path"`
			Example map[string]any `json:"example"`
			Curl    string         `json:"curl"`
			Command bool           `json:"command"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(apidocs.Methods.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if k == "overrideReason" {
					t.Errorf("%s: the example carries %s", path, k)
				}
				// A decision is a placeholder of a person, never a value to copy.
				if (k == "sendRequest" || strings.HasPrefix(k, "confirm") || k == "approve" || k == "accept" || k == "unlock" || k == "done" || k == "all" || k == "trial") && e != "<true or false: ask the person>" && e != "<number: ask the person>" {
					t.Errorf("%s: the example sets %s to %v", path, k, e)
				}
				if k == "idempotencyKey" && e != "<new UUID per change>" {
					t.Errorf("%s: a fixed idempotency key %v", path, e)
				}
				walk(path, e)
			}
		case []any:
			for _, e := range x {
				walk(path, e)
			}
		}
	}
	for _, m := range data.Methods {
		walk(m.Path, m.Example)
		if m.Command && (!strings.HasPrefix(m.Curl, `KEY=$(uuidgen); echo "Idempotency-Key: $KEY"`) || !strings.Contains(m.Curl, `-H "Idempotency-Key: $KEY"`)) {
			t.Errorf("%s: the curl makes no key once and sends it in the header", m.Path)
		}
		if !m.Command && strings.Contains(m.Curl, "uuidgen") {
			t.Errorf("%s: a read needs no key", m.Path)
		}
		if strings.Contains(m.Curl, "idempotencyKey") {
			t.Errorf("%s: the curl holds the key in its body", m.Path)
		}
	}
}

// A read keeps an example that works as it stands (neutral filters); the example of a command is a template: copied
// literally it is refused (a placeholder that protojson does not read, or an ID that is no UUID, which the server
// answers with 400) and changes nothing; with each placeholder replaced by a valid dummy value it decodes into the
// request type as protojson reads it (a oneof with two members, an unknown field or a wrong kind of value is a mistake of
// the generator); and no bool of the request is left out silently.
type methodData struct {
	Package  string         `json:"package"`
	Service  string         `json:"service"`
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	Example  map[string]any `json:"example"`
	Template bool           `json:"template"`
	Command  bool           `json:"command"`
	Rights   struct {
		BrowserOnly bool `json:"browserOnly"`
	} `json:"rights"`
}

func methodsOf(t *testing.T) []methodData {
	t.Helper()
	var data struct {
		Methods []methodData `json:"methods"`
	}
	if err := json.Unmarshal(apidocs.Methods.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	return data.Methods
}

func inputOf(t *testing.T, m methodData) (protoreflect.MessageDescriptor, protoreflect.MessageType) {
	t.Helper()
	sd, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(m.Package + "." + m.Service))
	if err != nil {
		t.Fatalf("%s.%s: %v", m.Package, m.Service, err)
	}
	md := sd.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(m.Name)).Input()
	mt, err := protoregistry.GlobalTypes.FindMessageByName(md.FullName())
	if err != nil {
		t.Fatal(err)
	}
	return md, mt
}

// fill replaces every placeholder (a string that starts with "<") of the JSON of a message by a valid dummy value.
func fill(md protoreflect.MessageDescriptor, v map[string]any) {
	for k, e := range v {
		fd := md.Fields().ByJSONName(k)
		if fd == nil {
			continue
		}
		v[k] = fillField(fd, e)
	}
}

func fillField(fd protoreflect.FieldDescriptor, e any) any {
	switch x := e.(type) {
	case []any:
		for i := range x {
			x[i] = fillValue(fd, x[i])
		}
		return x
	case map[string]any:
		if fd.IsMap() {
			out := map[string]any{}
			for k, mv := range x {
				out["key"] = fillValue(fd.MapValue(), mv)
				_ = k
			}
			return out
		}
		fill(fd.Message(), x)
		return x
	}
	return fillValue(fd, e)
}

func fillValue(fd protoreflect.FieldDescriptor, e any) any {
	switch x := e.(type) {
	case map[string]any:
		fill(fd.Message(), x)
		return x
	case string:
		if !strings.HasPrefix(x, "<") {
			return x
		}
		switch fd.Kind() {
		case protoreflect.BoolKind:
			return true
		case protoreflect.EnumKind:
			return string(fd.Enum().Values().Get(1).Name())
		case protoreflect.MessageKind, protoreflect.GroupKind:
			if fd.Message().FullName() == "google.protobuf.Timestamp" {
				return "2027-01-11T08:00:00Z"
			}
			return map[string]any{}
		case protoreflect.BytesKind:
			return ""
		case protoreflect.StringKind:
			if strings.HasPrefix(x, "<id from") || strings.HasPrefix(x, "<new UUID") {
				return "0f8fad5b-d9cb-469f-a165-1a2b3c4d5e6f"
			}
			return "text"
		}
		return 1
	}
	return e
}

func TestExamples_readsWorkTemplatesAreRefused(t *testing.T) {
	decoded := 0
	for _, m := range methodsOf(t) {
		md, mt := inputOf(t, m)
		raw := plainJSON(m.Example)
		err := protojson.Unmarshal(raw, mt.New().Interface())
		if !m.Template {
			if err != nil {
				t.Errorf("%s/%s: the example of a read does not decode: %v\n%s", m.Service, m.Name, err, raw)
			}
			continue
		}
		// (1) Copied literally a command is refused: protojson does not read it, or it names an ID that is no UUID, or it
		// stays in the browser (a key never calls it). DryRunRoster carries files: its placeholders are no CSV and its
		// parser refuses them; SaveTimetableSettings refuses a name with an angle bracket.
		refused := err != nil || strings.Contains(string(raw), "<id from") || m.Rights.BrowserOnly || m.Name == "DryRunRoster" || m.Name == "SaveTimetableSettings"
		if !refused {
			t.Errorf("%s/%s: the template would run as it stands: %s", m.Service, m.Name, raw)
		}
		// (2) With the placeholders replaced it decodes into the request type.
		var generic map[string]any
		_ = json.Unmarshal(raw, &generic)
		fill(md, generic)
		filled, _ := json.Marshal(generic)
		if err := protojson.Unmarshal(filled, mt.New().Interface()); err != nil {
			t.Errorf("%s/%s: the filled template does not decode: %v\n%s", m.Service, m.Name, err, filled)
		}
		// (3) Every bool of the request, but the ones of a oneof, appears: the preview as true, every other as a placeholder.
		for i := range md.Fields().Len() {
			fd := md.Fields().Get(i)
			if fd.Kind() != protoreflect.BoolKind || fd.IsList() || fd.ContainingOneof() != nil && !fd.ContainingOneof().IsSynthetic() {
				continue
			}
			got, ok := m.Example[fd.JSONName()]
			switch {
			case !ok:
				t.Errorf("%s/%s: the bool %s is left out silently", m.Service, m.Name, fd.Name())
			case fd.Name() == "preview" && got != true:
				t.Errorf("%s/%s: preview is %v", m.Service, m.Name, got)
			case fd.Name() != "preview" && got != "<true or false: ask the person>":
				t.Errorf("%s/%s: the bool %s is %v, not the placeholder", m.Service, m.Name, fd.Name(), got)
			}
		}
		decoded++
	}
	if decoded < 60 {
		t.Errorf("only %d templates checked", decoded)
	}
}

// Every curl is code that is copied and run: it parses as a shell script (sh -n runs nothing), also with a single
// quote in the body, and it holds no quote that would end the body early.
func TestCurls_parseAsShell(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Fatalf("no sh to check the curls with: %v", err)
	}
	var data struct {
		Methods []struct {
			Path string `json:"path"`
			Curl string `json:"curl"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(apidocs.Methods.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	for _, m := range data.Methods {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(m.Curl + string(rune(10)))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: the curl does not parse: %v %s %s", m.Path, err, out, m.Curl)
		}
		if strings.Count(m.Curl, "-d '") != 1 {
			t.Errorf("%s: one -d body expected", m.Path)
		}
	}
}

// plainJSON is the JSON of a value with < and > as they are (the placeholders are read as text).
func plainJSON(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return b.Bytes()
}

// The client sends a call again when its connection was full (core/rpc/call-queue.ts, issue #383). A command without an idempotency key
// could then run twice, so the client lists those commands and never repeats them: a new one without a key belongs on that list.
func TestCallQueue_repeatsNoCommandWithoutAKey(t *testing.T) {
	source, err := os.ReadFile("../../../frontend/src/app/core/rpc/call-queue.ts")
	if err != nil {
		t.Fatal(err)
	}
	reads := regexp.MustCompile(`READS = /(.+)/;`).FindSubmatch(source)
	once := regexp.MustCompile(`(?s)ONCE =.*?\((.+?)\)`).FindSubmatch(source)
	if reads == nil || once == nil {
		t.Fatal("the lists of the client were not found")
	}
	read := regexp.MustCompile(string(reads[1]))
	want := map[string]bool{}
	protoregistry.GlobalFiles.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(f.Path(), "schulkern/") {
			return true
		}
		for i := range f.Services().Len() {
			methods := f.Services().Get(i).Methods()
			for j := range methods.Len() {
				m := methods.Get(j)
				if name := string(m.Name()); !m.IsStreamingServer() && !read.MatchString(name) && m.Input().Fields().ByName("idempotency_key") == nil {
					want[name] = true
				}
			}
		}
		return true
	})
	got := map[string]bool{}
	for _, name := range strings.Split(string(once[1]), "|") {
		got[name] = true
	}
	if len(want) == 0 || !maps.Equal(got, want) {
		t.Errorf("the client never repeats %v; without a key are %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}
