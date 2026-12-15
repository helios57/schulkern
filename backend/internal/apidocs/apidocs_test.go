package apidocs_test

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/helios57/schulkern/backend/internal/apidocs"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	_ "github.com/helios57/schulkern/backend/internal/gen/schulkern/events/v1"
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
	if err := json.Unmarshal(apidocs.OpenAPI, &doc); err != nil {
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
	_ = json.Unmarshal(apidocs.OpenAPI, &whole)
	refs(whole)
	// Every RPC with a rule is in the document, but the stream.
	for _, m := range authz.RPCs() {
		path := "/api/v1/" + strings.TrimPrefix(m, "/")
		if m == "/schulkern.events.v1.EventService/Subscribe" {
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
	if err := json.Unmarshal(apidocs.Methods, &data); err != nil {
		t.Fatal(err)
	}
	var doc document
	_ = json.Unmarshal(apidocs.OpenAPI, &doc)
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
	guide := string(apidocs.LLMS)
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
	if err := json.Unmarshal(apidocs.Methods, &data); err != nil {
		t.Fatal(err)
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if k == "overrideReason" || k == "sendRequest" || strings.HasPrefix(k, "confirm") || k == "approve" || k == "accept" || k == "unlock" || k == "done" || k == "all" || k == "trial" {
					t.Errorf("%s: the example carries %s", path, k)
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
		if m.Command && (!strings.HasPrefix(m.Curl, "KEY=$(uuidgen)") || !strings.Contains(m.Curl, `-H "Idempotency-Key: $KEY"`)) {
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

// Every example decodes into its request type as protojson reads it: a oneof with two members, an unknown field or a
// wrong kind of value is a mistake of the generator (and would fail a tool that copies the example).
func TestExamples_decodeIntoTheirRequests(t *testing.T) {
	var data struct {
		Methods []struct {
			Package string `json:"package"`
			Service string `json:"service"`
			Name    string `json:"name"`
			Example any    `json:"example"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(apidocs.Methods, &data); err != nil {
		t.Fatal(err)
	}
	decoded := 0
	for _, m := range data.Methods {
		sd, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(m.Package + "." + m.Service))
		if err != nil {
			t.Fatalf("%s.%s: %v", m.Package, m.Service, err)
		}
		md := sd.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(m.Name))
		mt, err := protoregistry.GlobalTypes.FindMessageByName(md.Input().FullName())
		if err != nil {
			t.Fatalf("%s: %v", md.Input().FullName(), err)
		}
		body, _ := json.Marshal(m.Example)
		if err := protojson.Unmarshal(body, mt.New().Interface()); err != nil {
			t.Errorf("%s/%s: the example does not decode: %v\n%s", m.Service, m.Name, err, body)
		}
		decoded++
	}
	if decoded < 100 {
		t.Errorf("only %d examples decoded", decoded)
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
	if err := json.Unmarshal(apidocs.Methods, &data); err != nil {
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
