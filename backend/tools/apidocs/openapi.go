package main

import (
	"encoding/json"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// openAPI builds the OpenAPI 3.1 document of the API: one POST operation per unary RPC, with the request and the
// response as the JSON of protojson, and the marks of the rights as extensions.
func openAPI(d *Docs) ([]byte, error) {
	schemas := map[string]any{
		"Error": map[string]any{
			"type":        "object",
			"description": "The answer of every failed call: the gRPC code's name, the reason the UI also gets, an English message, the way forward where there is one and the fields to correct.",
			"required":    []string{"code", "message"},
			"properties": map[string]any{
				"code":        map[string]any{"type": "string", "description": "The name of the gRPC code, for example INVALID_ARGUMENT."},
				"reason":      map[string]any{"type": "string", "description": "A short key in lower case, for example plan_confirmed; empty when the code says it all."},
				"message":     map[string]any{"type": "string", "description": "An English sentence."},
				"next_step":   map[string]any{"type": "string", "description": "What to do instead, where there is a way forward."},
				"fields":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The fields of the request to correct."},
				"retry_after": map[string]any{"type": "integer", "description": "Seconds to wait before the next call, with the code RESOURCE_EXHAUSTED."},
			},
		},
	}
	paths := map[string]any{}
	tags := map[string]string{}
	for _, m := range d.Methods {
		md := d.method(m)
		addSchema(schemas, md.Input())
		addSchema(schemas, md.Output())
		desc := m.Description + "\n\nRights: " + rightsText(m.Rights) + "."
		if m.Feature != "" {
			desc += " Only while the feature " + m.Feature + " is on; otherwise UNIMPLEMENTED."
		}
		op := map[string]any{
			"operationId": m.Service + "_" + m.Name,
			"tags":        []string{m.Service},
			"summary":     m.Summary,
			"description": desc,
			"security":    []any{map[string]any{"bearerKey": []string{}}},
			"requestBody": map[string]any{
				"required": true,
				"content":  map[string]any{"application/json": map[string]any{"schema": ref(md.Input()), "example": withoutKey(m.Example)}},
			},
			"responses": map[string]any{
				"200":     map[string]any{"description": "The response.", "content": map[string]any{"application/json": map[string]any{"schema": ref(md.Output())}}},
				"default": map[string]any{"description": "An error; the HTTP status follows the gRPC code.", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}},
			},
			"x-schulkern-action":       m.Rights.Action,
			"x-schulkern-profiles-row": m.Rights.Row,
			"x-schulkern-roles":        m.Rights.Roles,
			"x-schulkern-read-only":    m.Rights.ReadOnly,
			"x-schulkern-browser-only": m.Rights.BrowserOnly,
			"x-schulkern-step-up":      m.Rights.StepUp,
			"x-schulkern-step-up-when": m.Rights.StepUpWhen,
			"x-schulkern-command":      m.Command,
			"x-schulkern-codes":        m.Codes,
			"x-schulkern-reasons":      m.Reasons,
			"x-schulkern-warnings":     m.WarningCodes,
		}
		if m.Command {
			op["parameters"] = []any{map[string]any{
				"name": "Idempotency-Key", "in": "header", "required": false, "schema": map[string]any{"type": "string", "format": "uuid"},
				"description": "A new UUID per intended change; it may stand in the body as idempotencyKey instead. A key that was already used returns the answer of the first call and changes nothing, even when the body differs; with another method it answers 400 idempotency_key. Make it once per intended change and print it (KEY=$(uuidgen); echo $KEY); On a retry set KEY to the value the first call printed; never run uuidgen again for the same change.",
			}}
		}
		if m.Feature != "" {
			op["x-schulkern-feature"] = m.Feature
		}
		paths[m.Path] = map[string]any{"post": op}
		tags[m.Service] = m.Package
	}
	var tagList []any
	names := make([]string, 0, len(tags))
	for n := range tags {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		tagList = append(tagList, map[string]any{"name": n, "description": "The RPCs of " + tags[n] + "." + n + "."})
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"servers": []any{map[string]any{"url": "/", "description": "The installation that serves this document."}},
		"info": map[string]any{
			"title":       "Schulkern JSON API",
			"version":     "v1",
			"description": "Every unary RPC of Schulkern as POST /api/v1/{package.Service}/{Method} with a personal API key: the request and the response are the JSON of protojson. Generated from the proto comments and from authz; the rights are the ones of the person who owns the key. Read docs/api/README.md for the way to work: read, dry run, write, check.",
		},
		"tags":  tagList,
		"paths": paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{"bearerKey": map[string]any{"type": "http", "scheme": "bearer", "description": "A personal API key (skt_…) of a person, created under Konto › API-Zugang."}},
			"schemas":         schemas,
		},
	}
	return json.MarshalIndent(doc, "", "  ")
}

func (d *Docs) method(m Method) protoreflect.MethodDescriptor {
	desc, err := d.files.FindDescriptorByName(protoreflect.FullName(m.Package + "." + m.Service))
	if err != nil {
		panic(err)
	}
	return desc.(protoreflect.ServiceDescriptor).Methods().ByName(protoreflect.Name(m.Name))
}

func rightsText(r Rights) string {
	var parts []string
	if len(r.Roles) > 0 {
		parts = append(parts, "roles "+strings.Join(r.Roles, ", ")+" (row \""+r.Row+"\" of PROFILES §3)")
	} else {
		parts = append(parts, "no role")
	}
	if r.ReadOnly {
		parts = append(parts, "a read-only key may call it")
	}
	if r.BrowserOnly {
		parts = append(parts, "browser only: a key never calls it")
	}
	if r.StepUp {
		parts = append(parts, "asks for a second factor: not through a key")
	}
	return strings.Join(parts, "; ")
}

func schemaName(md protoreflect.MessageDescriptor) string { return string(md.FullName()) }

func ref(md protoreflect.MessageDescriptor) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + schemaName(md)}
}

// addSchema adds a message and the messages it reaches.
func addSchema(schemas map[string]any, md protoreflect.MessageDescriptor) {
	name := schemaName(md)
	if _, ok := schemas[name]; ok {
		return
	}
	if md.FullName() == "google.protobuf.Timestamp" {
		schemas[name] = map[string]any{"type": "string", "format": "date-time", "description": "An instant as RFC 3339."}
		return
	}
	s := map[string]any{"type": "object"}
	if c := leading(md); c != "" {
		s["description"] = c
	}
	schemas[name] = s // before the fields, so a message that reaches itself ends
	props := map[string]any{}
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		p := fieldSchema(schemas, fd)
		if c := leading(fd); c != "" {
			p["description"] = c
		}
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
			p["x-schulkern-oneof"] = string(o.Name())
			text, _ := p["description"].(string)
			p["description"] = strings.TrimSpace(text + " Part of the oneof group " + string(o.Name()) + ": set at most one field of the group.")
		}
		props[fd.JSONName()] = p
	}
	s["properties"] = props
}

func scalarSchema(schemas map[string]any, fd protoreflect.FieldDescriptor) map[string]any {
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return map[string]any{"type": "boolean"}
	case protoreflect.StringKind:
		return map[string]any{"type": "string"}
	case protoreflect.BytesKind:
		return map[string]any{"type": "string", "contentEncoding": "base64"}
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return map[string]any{"type": "integer", "format": "int32"}
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return map[string]any{"type": "integer", "format": "uint32", "minimum": 0}
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return map[string]any{"type": []string{"string", "integer"}, "format": "int64"}
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return map[string]any{"type": []string{"string", "integer"}, "format": "uint64"}
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return map[string]any{"type": "number"}
	case protoreflect.EnumKind:
		var names []string
		for i := range fd.Enum().Values().Len() {
			names = append(names, string(fd.Enum().Values().Get(i).Name()))
		}
		s := map[string]any{"type": "string", "enum": names}
		if c := leading(fd.Enum()); c != "" {
			s["description"] = c
		}
		return s
	case protoreflect.MessageKind, protoreflect.GroupKind:
		addSchema(schemas, fd.Message())
		return ref(fd.Message())
	}
	return map[string]any{}
}

func fieldSchema(schemas map[string]any, fd protoreflect.FieldDescriptor) map[string]any {
	switch {
	case fd.IsMap():
		return map[string]any{"type": "object", "additionalProperties": scalarSchema(schemas, fd.MapValue())}
	case fd.IsList():
		return map[string]any{"type": "array", "items": scalarSchema(schemas, fd)}
	}
	s := scalarSchema(schemas, fd)
	if _, isRef := s["$ref"]; isRef {
		return map[string]any{"$ref": s["$ref"]}
	}
	return s
}
