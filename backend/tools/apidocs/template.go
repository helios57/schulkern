package main

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// The example of a command is a template, not a call: copied literally it is refused and changes nothing. Every ID is
// a placeholder ("<id from a List... answer>", no UUID, so a service that parses it answers 400 and one that looks it up 404; either way nothing changes), every switch except preview asks the
// person ("<true or false: ask the person>", which protojson does not read as a bool), free text, numbers, times and
// enums are placeholders too, and what changes or removes data when it is set (replace_*, personal_for_*, a list that is
// saved whole) is left out. A reader replaces each placeholder with a value she has checked.

const (
	idPlaceholder   = "<id from a List... answer>"
	boolPlaceholder = "<true or false: ask the person>"
	// numberPlaceholder is a number a person confirms.
	numberPlaceholder = "<number: ask the person>"
	textPlaceholder   = "<free text from the person>"
)

func idLike(name string) bool {
	return name == "id" || name == "ids" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids")
}

// wholeWords say that a list is saved whole: what is missing from it is removed.
func savedWhole(text string) bool {
	t := strings.ToLower(text)
	return strings.Contains(t, "saved whole") || strings.Contains(t, "whole list") || strings.Contains(t, "missing from the list")
}

// templateOf is the template of a request and the notes a reader needs with it.
func templateOf(md protoreflect.MessageDescriptor, desc string) (object, []string) {
	var notes []string
	out := templateMessage(md, 0)
	if savedWhole(desc) {
		notes = append(notes, "A list of this call is saved whole: read the current list first, because what is missing from the list is removed.")
	}
	if hasMessage(md, "GuardianFlags", 0) {
		notes = append(notes, "Read the current flags first: all six are replaced, so a flag left out is switched off.")
	}
	return out, notes
}

func hasMessage(md protoreflect.MessageDescriptor, name string, depth int) bool {
	if depth > 2 {
		return false
	}
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		if fd.Message() != nil && !fd.IsMap() {
			if string(fd.Message().Name()) == name || hasMessage(fd.Message(), name, depth+1) {
				return true
			}
		}
	}
	return false
}

func templateMessage(md protoreflect.MessageDescriptor, depth int) object {
	out := object{}
	oneofSet := map[string]bool{}
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		name := string(fd.Name())
		if skipInExample(name) || strings.HasPrefix(name, "replace_") || strings.HasPrefix(name, "personal_for_") {
			continue
		}
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
			if oneofSet[string(o.Name())] {
				continue
			}
			oneofSet[string(o.Name())] = true
		}
		if fd.IsList() && fd.Message() != nil && (savedWhole(leading(fd)) || savedWhole(leading(md))) {
			continue
		}
		v, ok := templateField(fd, depth)
		if ok {
			out = append(out, kv{fd.JSONName(), v})
		}
	}
	return out
}

func templateField(fd protoreflect.FieldDescriptor, depth int) (any, bool) {
	if fd.IsMap() {
		v, ok := templateScalar(fd.MapValue(), depth)
		if !ok {
			return nil, false
		}
		return object{{"<key>", v}}, true
	}
	v, ok := templateScalar(fd, depth)
	if !ok {
		return nil, false
	}
	if fd.IsList() {
		return []any{v}, true
	}
	return v, true
}

func templateScalar(fd protoreflect.FieldDescriptor, depth int) (any, bool) {
	name := string(fd.Name())
	switch fd.Kind() {
	case protoreflect.StringKind:
		switch {
		case name == "idempotency_key":
			return sampleKey, true
		case idLike(name):
			return idPlaceholder, true
		case strings.Contains(name, "reason") || name == "message" || name == "comment" || name == "note":
			return textPlaceholder, true
		case strings.Contains(name, "email"):
			return "<email address>", true
		case name == "locale" || name == "language":
			return "<language: de-CH, fr-CH, it-CH or en>", true
		}
		return "<" + strings.ReplaceAll(name, "_", " ") + ">", true
	case protoreflect.BoolKind:
		if name == "preview" {
			return true, true // a preview writes nothing
		}
		return boolPlaceholder, true
	case protoreflect.BytesKind:
		return "<base64>", true
	case protoreflect.EnumKind:
		var values []string
		for i := range fd.Enum().Values().Len() {
			if v := fd.Enum().Values().Get(i); v.Number() != 0 {
				values = append(values, string(v.Name()))
			}
		}
		return fmt.Sprintf("<one of: %s>", strings.Join(values, ", ")), true
	case protoreflect.MessageKind, protoreflect.GroupKind:
		if fd.Message().FullName() == "google.protobuf.Timestamp" {
			return "<time, RFC 3339>", true
		}
		if depth >= 2 {
			return nil, false
		}
		return templateMessage(fd.Message(), depth+1), true
	}
	if strings.HasPrefix(string(fd.Name()), "confirm") {
		return numberPlaceholder, true // what a person confirms, she was told
	}
	return "<number>", true // every number: a count, a grade, a day, an amount
}
