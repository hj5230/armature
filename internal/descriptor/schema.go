package descriptor

import (
	"google.golang.org/protobuf/reflect/protoreflect"
)

// BuildJSONSchema projects a Protobuf MessageDescriptor into a JSON Schema object
// suitable for MCP tool input validation and interactive RPC forms.
func BuildJSONSchema(md protoreflect.MessageDescriptor) map[string]any {
	return buildMessageSchema(md, 0)
}

func buildMessageSchema(md protoreflect.MessageDescriptor, depth int) map[string]any {
	props := map[string]any{}
	if depth > 4 || md == nil {
		return map[string]any{"type": "object", "properties": props}
	}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		name := f.JSONName()
		if name == "" {
			name = string(f.Name())
		}
		prop := fieldSchema(f, depth)
		if fd := f.ParentFile(); fd != nil {
			if c := cleanComment(fd.SourceLocations().ByDescriptor(f).LeadingComments); c != "" {
				prop["description"] = c
			}
		}
		props[name] = prop
	}
	return map[string]any{
		"type":       "object",
		"properties": props,
	}
}

func fieldSchema(f protoreflect.FieldDescriptor, depth int) map[string]any {
	if f.IsMap() {
		return map[string]any{
			"type":                 "object",
			"additionalProperties": scalarSchema(f.MapValue(), depth+1),
		}
	}
	base := scalarSchema(f, depth+1)
	if f.IsList() {
		return map[string]any{
			"type":  "array",
			"items": base,
		}
	}
	return base
}

func scalarSchema(f protoreflect.FieldDescriptor, depth int) map[string]any {
	switch f.Kind() {
	case protoreflect.BoolKind:
		return map[string]any{"type": "boolean"}
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return map[string]any{"type": "integer"}
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return map[string]any{"type": "number"}
	case protoreflect.EnumKind:
		var vals []string
		ev := f.Enum().Values()
		for i := 0; i < ev.Len(); i++ {
			vals = append(vals, string(ev.Get(i).Name()))
		}
		return map[string]any{"type": "string", "enum": vals}
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return buildMessageSchema(f.Message(), depth)
	default:
		return map[string]any{"type": "string"}
	}
}

// SampleJSON generates a lightweight example JSON object for interactive RPC testing.
func SampleJSON(md protoreflect.MessageDescriptor) map[string]any {
	out := map[string]any{}
	if md == nil {
		return out
	}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		name := f.JSONName()
		if name == "" {
			name = string(f.Name())
		}
		if f.IsList() {
			out[name] = []any{}
			continue
		}
		if f.IsMap() {
			out[name] = map[string]any{}
			continue
		}
		switch f.Kind() {
		case protoreflect.BoolKind:
			out[name] = false
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Uint32Kind,
			protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Uint64Kind,
			protoreflect.FloatKind, protoreflect.DoubleKind:
			out[name] = 0
		case protoreflect.MessageKind:
			out[name] = map[string]any{}
		default:
			out[name] = ""
		}
	}
	return out
}
