package values

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
)

// SynthesizeParamSchema converts a verb's []ParamSpec into a universal values.Schema.
func SynthesizeParamSchema(verb string, params []ParamSpec) Schema {
	fields := make([]Field, 0, len(params))
	for _, param := range params {
		fields = append(fields, fieldFromParamSpec(param))
	}
	return Schema{
		Kind:   "command.args",
		Title:  verb,
		Plural: "Arguments",
		Fields: fields,
	}
}

func fieldFromParamSpec(param ParamSpec) Field {
	label := HumanizeLabel(param.Name)
	if param.Required {
		label += " *"
	}
	f := Field{Name: param.Name, Label: label, Kind: FieldText}
	if len(param.Enum) > 0 {
		f.Kind = FieldChoice
		f.Choices = make([]ChoiceOption, 0, len(param.Enum))
		for _, opt := range param.Enum {
			f.Choices = append(f.Choices, ChoiceOption{Value: opt, Label: opt})
		}
		return f
	}
	if refKind, ok := strings.CutPrefix(param.Type, "ref:"); ok && refKind != "" {
		f.Kind = FieldRef
		f.RefKind = refKind
		return f
	}
	switch param.Type {
	case "bool":
		f.Kind = FieldBool
	case "int", "float", "number":
		f.Kind = FieldNumber
	case "ref":
		f.Kind = FieldRef
	case "object":
		f.Kind = FieldObject
	case "list":
		f.Kind = FieldList
	case "enum":
		f.Kind = FieldChoice
	default:
		f.Kind = FieldText
	}
	return f
}

// SynthesizeParamRecord builds an editable ephemeral Record backed by an in-memory writer.
func SynthesizeParamRecord(verb string, params []ParamSpec, existing Args) Record {
	return SynthesizeParamRecordWithReader(verb, params, existing, nil)
}

// SynthesizeParamRecordWithReader builds an editable ephemeral Record wired to reader for ref pickers.
func SynthesizeParamRecordWithReader(verb string, params []ParamSpec, existing Args, reader GraphReader) Record {
	schema := SynthesizeParamSchema(verb, params)
	if reader != nil {
		for i := range schema.Fields {
			if schema.Fields[i].Kind == FieldRef && schema.Fields[i].RefKind == "" {
				if _, ok := reader.Schema(schema.Fields[i].Name); ok {
					schema.Fields[i].RefKind = schema.Fields[i].Name
				}
			}
		}
	}
	raw := Map{}
	touched := map[string]bool{}
	for _, param := range params {
		if val, ok := existing[param.Name]; ok && val != nil {
			raw[param.Name] = copyJSONValue(val)
			touched[param.Name] = true
			continue
		}
		switch fieldFromParamSpec(param).Kind {
		case FieldBool:
			raw[param.Name] = false
		case FieldObject:
			raw[param.Name] = Map{}
		case FieldList:
			raw[param.Name] = []any{}
		default:
			raw[param.Name] = ""
		}
	}
	ref := Ref{Kind: "command.args", ID: verb}
	writer := &paramRecordWriter{schema: schema, values: raw, touched: touched, reader: reader}
	return NewRecord(ref, schema, raw, reader, writer)
}

type paramRecordWriter struct {
	schema  Schema
	values  Map
	touched map[string]bool
	reader  GraphReader
	rev     int64
}

func (w *paramRecordWriter) Patch(ref Ref, fields Map) (SaveResult, error) {
	changed := make([]string, 0, len(fields))
	for k, v := range fields {
		w.values[k] = copyJSONValue(v)
		w.touched[k] = true
		changed = append(changed, k)
	}
	w.rev++
	rec := NewRecord(ref, w.schema, w.values, w.reader, w)
	return NewSaveResult(rec, w.rev, changed).WithScreenChange(func(s Screen) Screen {
		return refreshStructuredRoute(s, ref, rec)
	}), nil
}

func (w *paramRecordWriter) Relate(string, Ref, Ref) (SaveResult, error) {
	return SaveResult{}, fmt.Errorf("command arguments do not support relations")
}

func (w *paramRecordWriter) Unrelate(string, Ref, Ref) (SaveResult, error) {
	return SaveResult{}, fmt.Errorf("command arguments do not support relations")
}

func (w *paramRecordWriter) Archive(Ref) (SaveResult, error) {
	return SaveResult{}, fmt.Errorf("command arguments cannot be archived")
}

func (w *paramRecordWriter) Restore(Ref) (SaveResult, error) {
	return SaveResult{}, fmt.Errorf("command arguments cannot be restored")
}

// ExtractParamArgs reads typed argument values from a synthesized Record,
// preserving existing base args and omitting untouched empty optional values.
func ExtractParamArgs(rec Record, params []ParamSpec, base Args) (Args, error) {
	out := make(Args, len(base)+len(params))
	maps.Copy(out, base)
	raw := rec.Raw()
	var touched map[string]bool
	if pw, ok := rec.writer.(*paramRecordWriter); ok {
		touched = pw.touched
	}
	for _, param := range params {
		val, exists := raw[param.Name]
		if !exists || val == nil {
			continue
		}
		_, inBase := base[param.Name]
		wasTouched := touched == nil || touched[param.Name]
		if !wasTouched && !inBase {
			continue
		}
		coerced, include, err := coerceFormParamValue(param, val, inBase)
		if err != nil {
			return nil, err
		}
		if include {
			out[param.Name] = coerced
		}
	}
	return out, nil
}

func coerceFormParamValue(param ParamSpec, val any, inBase bool) (any, bool, error) {
	switch {
	case param.Type == "bool":
		b, ok := val.(bool)
		if !ok {
			parsed, err := strconv.ParseBool(strings.TrimSpace(fmt.Sprint(val)))
			if err != nil {
				return nil, false, fmt.Errorf("invalid bool for %s: %v", param.Name, val)
			}
			return parsed, true, nil
		}
		return b, true, nil
	case param.Type == "int":
		switch n := val.(type) {
		case int:
			return n, true, nil
		case int64:
			return int(n), true, nil
		case float64:
			return int(n), true, nil
		case string:
			trimmed := strings.TrimSpace(n)
			if trimmed == "" && !inBase {
				return nil, false, nil
			}
			parsed, err := strconv.Atoi(trimmed)
			if err != nil {
				return nil, false, fmt.Errorf("invalid int for %s: %q", param.Name, n)
			}
			return parsed, true, nil
		}
	case param.Type == "float" || param.Type == "number":
		switch n := val.(type) {
		case float64:
			return n, true, nil
		case int:
			return float64(n), true, nil
		case string:
			trimmed := strings.TrimSpace(n)
			if trimmed == "" && !inBase {
				return nil, false, nil
			}
			parsed, err := strconv.ParseFloat(trimmed, 64)
			if err != nil {
				return nil, false, fmt.Errorf("invalid number for %s: %q", param.Name, n)
			}
			return parsed, true, nil
		}
	case param.Type == "ref" || strings.HasPrefix(param.Type, "ref:"):
		switch r := val.(type) {
		case Ref:
			if r.IsZero() && !inBase {
				return nil, false, nil
			}
			return r, true, nil
		case string:
			trimmed := strings.TrimSpace(r)
			if trimmed == "" && !inBase {
				return nil, false, nil
			}
			ref, ok := ParseRef(trimmed)
			if !ok {
				return nil, false, fmt.Errorf("invalid ref for %s: %q (expected kind:id)", param.Name, r)
			}
			return ref, true, nil
		}
	case param.Type == "object":
		m := NormalizeObjectValue(val)
		if len(m) == 0 && !inBase && !param.Required {
			return m, true, nil
		}
		return m, true, nil
	case param.Type == "list":
		return NormalizeListValue(val), true, nil
	case param.Type == "any":
		if s, ok := val.(string); ok {
			if strings.TrimSpace(s) == "" && !inBase {
				return nil, false, nil
			}
			return parseStructuredScalar(s), true, nil
		}
		return val, true, nil
	default:
		if s, ok := val.(string); ok {
			if strings.TrimSpace(s) == "" && !inBase {
				return nil, false, nil
			}
			return s, true, nil
		}
		return val, true, nil
	}
	return val, true, nil
}
