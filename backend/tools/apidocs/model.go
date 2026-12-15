package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// Rights is what the documentation says about who may call an RPC. It comes from authz, never from a comment.
type Rights struct {
	// Action is the authz action the RPC asks for; Row the row of PROFILES §3 it stands for.
	Action string   `json:"action"`
	Row    string   `json:"row"`
	Roles  []string `json:"roles"`
	// ReadOnly: a key of the mode "read only" may call it. BrowserOnly: a key never calls it. StepUp: it asks for a
	// second factor not older than ten minutes, which a key does not have.
	ReadOnly    bool `json:"readOnly"`
	BrowserOnly bool `json:"browserOnly"`
	StepUp      bool `json:"stepUp"`
}

// RightsFunc returns the rights of an RPC by its full method name ("/schulkern.core.v1.X/Y"); false: no rule.
type RightsFunc func(fullMethod string) (Rights, bool)

// Field is a field of a request or a response as the documentation lists it.
type Field struct {
	Name        string   `json:"name"`
	JSON        string   `json:"json"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Values      []string `json:"values,omitempty"`
}

// Method is one RPC of the API.
type Method struct {
	Service     string   `json:"service"`
	Package     string   `json:"package"`
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Feature     string   `json:"feature,omitempty"`
	Summary     string   `json:"summary"`
	Description string   `json:"description"`
	Command     bool     `json:"command"`
	Overridable bool     `json:"overridable"`
	Warnings    bool     `json:"warnings"`
	Rights      Rights   `json:"rights"`
	Codes       []string `json:"codes"`
	Reasons     []string `json:"reasons"`
	Request     Message  `json:"request"`
	Response    Message  `json:"response"`
	Example     any      `json:"example"`
	Curl        string   `json:"curl"`
}

// Message is the top level of a request or a response.
type Message struct {
	Name        string  `json:"name"`
	FullName    string  `json:"fullName"`
	Description string  `json:"description"`
	Fields      []Field `json:"fields"`
}

// Docs is everything the generator knows.
type Docs struct {
	Methods []Method
	// registry holds the descriptors (for the OpenAPI schemas).
	files *protoregistry.Files
	// streams are the RPCs left out because they stream.
	streams []string
}

var codeNames = []string{
	"UNKNOWN", "INVALID_ARGUMENT", "DEADLINE_EXCEEDED", "NOT_FOUND", "ALREADY_EXISTS", "PERMISSION_DENIED",
	"RESOURCE_EXHAUSTED", "FAILED_PRECONDITION", "ABORTED", "OUT_OF_RANGE", "UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE",
	"DATA_LOSS", "UNAUTHENTICATED",
}

var (
	codeRE   = regexp.MustCompile(`\b(` + strings.Join(codeNames, "|") + `)\b`)
	reasonRE = regexp.MustCompile(`"([a-z][a-z0-9_]*(?::[a-z0-9<>]+)?)"`)
)

// clean joins the lines of a comment into one paragraph text.
func clean(c string) string { return strings.Join(strings.Fields(c), " ") }

// summaryOf is the first sentence of a comment.
func summaryOf(s string) string {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '.' && s[i+1] == ' ' {
			return s[:i+1]
		}
	}
	return s
}

func codesOf(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range codeRE.FindAllString(s, -1) {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func reasonsOf(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, m := range reasonRE.FindAllStringSubmatch(s, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// internalRE matches a parenthetical that only points into the project's own documents (the slice that built it, a
// requirement, a journey step, an ADR): it helps the developers and tells a reader of the API nothing.
var internalRE = regexp.MustCompile(`\s*\([^()]*\b(?:slice \d|UJ-\d|REQ-[A-Z]|ADR-\d)[^()]*\)`)

// leading is the comment above a descriptor as one paragraph, without the pointers into the project's documents.
func leading(d protoreflect.Descriptor) string {
	c := clean(d.ParentFile().SourceLocations().ByDescriptor(d).LeadingComments)
	c = strings.TrimSpace(internalRE.ReplaceAllString(c, ""))
	// A comment that starts with the slice that built it ("Slice 2D.5 (UJ-17.S57): the school admin ...").
	if lead := leadRE.FindString(c); lead != "" {
		c = strings.TrimSpace(c[len(lead):])
		if c != "" {
			c = strings.ToUpper(c[:1]) + c[1:]
		}
	}
	return c
}

// leadRE is the pointer at the start of a comment: the slice and what it cites, then a colon.
var leadRE = regexp.MustCompile(`^Slice \d+[A-Z]?\.\d+(?: \([^()]*\))?:\s*`)

// typeName is the type of a field as the documentation shows it.
func typeName(fd protoreflect.FieldDescriptor) string {
	if fd.IsMap() {
		return "map<" + typeName(fd.MapKey()) + ", " + typeName(fd.MapValue()) + ">"
	}
	var t string
	switch fd.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		if fd.Message().FullName() == "google.protobuf.Timestamp" {
			t = "timestamp"
		} else {
			t = string(fd.Message().Name())
		}
	case protoreflect.EnumKind:
		t = string(fd.Enum().Name())
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		t = fd.Kind().String() + " (as a string)"
	case protoreflect.BytesKind:
		t = "bytes (base64)"
	default:
		t = fd.Kind().String()
	}
	if fd.IsList() {
		t += "[]"
	}
	return t
}

func enumValues(fd protoreflect.FieldDescriptor) []string {
	if fd.Kind() != protoreflect.EnumKind {
		return nil
	}
	var out []string
	for i := range fd.Enum().Values().Len() {
		out = append(out, string(fd.Enum().Values().Get(i).Name()))
	}
	return out
}

func messageOf(md protoreflect.MessageDescriptor) Message {
	m := Message{Name: string(md.Name()), FullName: string(md.FullName()), Description: leading(md), Fields: []Field{}}
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		m.Fields = append(m.Fields, Field{Name: string(fd.Name()), JSON: fd.JSONName(), Type: typeName(fd), Description: leading(fd), Values: enumValues(fd)})
	}
	return m
}

// featureOf is the feature a package belongs to: the packages of the core are always on.
func featureOf(pkg string) string {
	parts := strings.Split(pkg, ".")
	if len(parts) < 2 {
		return ""
	}
	switch parts[1] {
	case "core", "account", "common", "events":
		return ""
	}
	return parts[1]
}

// build reads the registry: one Method per unary RPC, sorted by path. A streaming RPC is not in the API.
func build(files *protoregistry.Files, rights RightsFunc, curlHost string) (*Docs, []string, error) {
	d := &Docs{files: files}
	var problems []string
	files.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		for i := range fd.Services().Len() {
			sd := fd.Services().Get(i)
			for j := range sd.Methods().Len() {
				md := sd.Methods().Get(j)
				full := "/" + string(sd.FullName()) + "/" + string(md.Name())
				if md.IsStreamingClient() || md.IsStreamingServer() {
					d.streams = append(d.streams, full)
					continue
				}
				r, ok := rights(full)
				if !ok {
					problems = append(problems, full+": no authz rule (authz.rpcRules)")
					continue
				}
				if r.Roles == nil {
					r.Roles = []string{}
				}
				desc := leading(md)
				if desc == "" {
					problems = append(problems, full+": no comment")
				}
				m := Method{
					Service: string(sd.Name()), Package: string(fd.Package()), Name: string(md.Name()),
					Path: "/api/v1/" + string(sd.FullName()) + "/" + string(md.Name()), Feature: featureOf(string(fd.Package())),
					Summary: summaryOf(desc), Description: desc, Rights: r, Codes: codesOf(desc), Reasons: reasonsOf(desc),
					Request: messageOf(md.Input()), Response: messageOf(md.Output()),
				}
				if m.Codes == nil {
					m.Codes = []string{}
				}
				m.Command = md.Input().Fields().ByName("idempotency_key") != nil
				m.Overridable = md.Input().Fields().ByName("override_reason") != nil
				m.Warnings = md.Output().Fields().ByName("warnings") != nil
				m.Example = exampleOf(md.Input(), 0)
				m.Curl = curlOf(m, curlHost)
				d.Methods = append(d.Methods, m)
			}
		}
		return true
	})
	sort.Slice(d.Methods, func(i, j int) bool { return d.Methods[i].Path < d.Methods[j].Path })
	sort.Strings(d.streams)
	sort.Strings(problems)
	return d, problems, nil
}

func (m Method) FullMethod() string {
	return "/" + m.Package + "." + m.Service + "/" + m.Name
}

func curlOf(m Method, host string) string {
	body, _ := compact(m.Example)
	return fmt.Sprintf("curl -X POST \\\n  -H \"Authorization: Bearer $SCHULKERN_KEY\" \\\n  -H \"Content-Type: application/json\" \\\n  -d '%s' \\\n  %s%s", body, host, m.Path)
}
