package main

import (
	"bytes"
	"encoding/json"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// An example request is built from the fields with data of the Spiel-Schule (synthetic: personas and example
// addresses only), so a reader sees the shape of a call.

type kv struct {
	Key string
	Val any
}

// object is a JSON object that keeps the order of its fields.
type object []kv

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := compact(e.Key)
		v, err := compact(e.Val)
		if err != nil {
			return nil, err
		}
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func compact(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

const (
	sampleID   = "0f8fad5b-d9cb-469f-a165-1a2b3c4d5e6f"
	sampleKey  = "<new UUID per change>"
	sampleDate = "2027-01-11"
)

// sampleString is the value of a string field by its name.
func sampleString(name string) string {
	switch {
	case name == "idempotency_key":
		return sampleKey
	case name == "id" || name == "ids" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids"):
		return sampleID
	case name == "first_name":
		return "Mia"
	case name == "last_name":
		return "Beispiel"
	case name == "locale" || name == "language":
		return "de-CH"
	case strings.Contains(name, "email"):
		return "mia.beispiel@example.ch"
	case strings.Contains(name, "reason") || name == "message" || name == "comment" || name == "note":
		return "<free text from the person>"
	case strings.Contains(name, "date") || name == "from" || name == "until" || name == "day":
		return sampleDate
	case name == "start" || name == "end" || strings.HasSuffix(name, "_start") || strings.HasSuffix(name, "_end") || strings.HasSuffix(name, "_time"):
		return "08:00"
	case strings.HasSuffix(name, "postal_code"):
		return "1234"
	case strings.HasSuffix(name, "country_code"):
		return "CH"
	case strings.HasSuffix(name, "town"):
		return "Beispielstadt"
	case strings.HasSuffix(name, "street"):
		return "Beispielweg"
	case strings.HasSuffix(name, "building_number"):
		return "1"
	case name == "query" || name == "search":
		return "Beispiel"
	case name == "class_name" || name == "class":
		return "3./4. Klasse"
	case strings.Contains(name, "name") || name == "title" || name == "label":
		return "Beispiel"
	case name == "phone" || strings.Contains(name, "phone"):
		return "+41 79 000 00 00"
	}
	return "Beispiel"
}

// exampleOf is the example message; nested messages go two levels deep, then the field is left out.
func exampleOf(md protoreflect.MessageDescriptor, depth int) any {
	out := object{}
	oneofSet := map[string]bool{}
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		if skipInExample(string(fd.Name())) {
			continue
		}
		// Of a oneof only its first member is filled: two members would be refused as a request.
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
			if oneofSet[string(o.Name())] {
				continue
			}
			oneofSet[string(o.Name())] = true
		}
		v, ok := exampleField(fd, depth)
		if ok {
			out = append(out, kv{fd.JSONName(), v})
		}
	}
	return out
}

func exampleField(fd protoreflect.FieldDescriptor, depth int) (any, bool) {
	if fd.IsMap() {
		return object{{"key", "value"}}, true
	}
	v, ok := exampleScalar(fd, depth)
	if !ok {
		return nil, false
	}
	if fd.IsList() {
		return []any{v}, true
	}
	return v, true
}

func exampleScalar(fd protoreflect.FieldDescriptor, depth int) (any, bool) {
	switch fd.Kind() {
	case protoreflect.StringKind:
		return sampleString(string(fd.Name())), true
	case protoreflect.BoolKind:
		// Only a preview is switched on: it writes nothing; every other switch stays off.
		return string(fd.Name()) == "preview", true
	case protoreflect.BytesKind:
		return "", true
	case protoreflect.DoubleKind, protoreflect.FloatKind:
		return 1.5, true
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "1", true
	case protoreflect.EnumKind:
		vals := fd.Enum().Values()
		if vals.Len() > 1 {
			return string(vals.Get(1).Name()), true
		}
		return string(vals.Get(0).Name()), true
	case protoreflect.MessageKind, protoreflect.GroupKind:
		if fd.Message().FullName() == "google.protobuf.Timestamp" {
			return sampleDate + "T08:00:00+01:00", true
		}
		if fd.Message().FullName() == "schulkern.common.v1.LocalDate" {
			if strings.Contains(string(fd.Name()), "birth") {
				return object{{"year", 2016}, {"month", 5}, {"day", 12}}, true
			}
			return object{{"year", 2027}, {"month", 1}, {"day", 11}}, true
		}
		if depth >= 2 {
			return nil, false
		}
		return exampleOf(fd.Message(), depth+1), true
	}
	if string(fd.Name()) == "grade" {
		return 3, true
	}
	return 1, true
}

// skipInExample reports the fields an example never fills: the override of a warning, the request to its owner and the
// confirmations of a hard stop, and the switches that approve, accept, unlock, mark or mark everything are decisions of
// a person, never a default to copy.
func skipInExample(name string) bool {
	switch name {
	case "override_reason", "send_request",
		// A bool that decides a request or changes what is stored when set: never switched on by default.
		"approve", "accept", "unlock", "done", "all", "trial":
		return true
	}
	return strings.HasPrefix(name, "confirm")
}
