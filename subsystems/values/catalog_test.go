package values

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestVerbSpecExpandCallArguments(t *testing.T) {
	spec := VerbSpec{
		Params: []ParamSpec{{Name: "note"}},
		ComposedOf: []StepSpec{{Verb: "record.prop.set", Args: Args{
			"prop":       "$args.prop",
			"value":      nil,
			"note":       ".note",
			"subject":    "$subject",
			"undeclared": ".literal",
		}}},
	}
	args := Args{"prop": "tweakedFields", "value": "ignored", "note": "reset", "other": true}
	got := spec.Expand(args)[0].Args
	want := Args{
		"prop": "tweakedFields", "value": nil, "note": "reset",
		"subject": "$subject", "undeclared": ".literal", "other": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expanded args = %#v, want %#v", got, want)
	}
	missing := spec.Expand(nil)[0].Args
	if prop, ok := missing["prop"]; !ok || prop != nil {
		t.Errorf("missing prop expanded to %#v, want nil", prop)
	}
}

func TestVerbSpecExpandNestedCallArguments(t *testing.T) {
	record := NewRecord(Ref{Kind: "ui.tweak", ID: "active"}, Schema{}, Map{"rules": []string{"rule"}}, nil, nil)
	spec := VerbSpec{ComposedOf: []StepSpec{{Verb: "example.apply", Args: Args{
		"defaults": Map{"name": "$args.name", "rules": "$args.tweak.rules"},
		"options":  []any{"$args.config.enabled", Args{"from": "$step.result", "to": "$args.missing"}},
		"target":   "$args.record",
		"rules":    "$args.record.rules",
	}}}}
	var args Args
	if err := json.Unmarshal([]byte(`{"name":"example","config":{"enabled":true},"tweak":{"rules":["rule"]}}`), &args); err != nil {
		t.Fatal(err)
	}
	args["record"] = record
	got := spec.Expand(args)[0].Args
	wantDefaults := Map{"name": "example", "rules": []any{"rule"}}
	if !reflect.DeepEqual(got["defaults"], wantDefaults) {
		t.Errorf("defaults = %#v, want %#v", got["defaults"], wantDefaults)
	}
	wantOptions := []any{true, Args{"from": "$step.result", "to": nil}}
	if !reflect.DeepEqual(got["options"], wantOptions) {
		t.Errorf("options = %#v, want %#v", got["options"], wantOptions)
	}
	if target, ok := got.Ref("target"); !ok || target != record.Ref() {
		t.Errorf("target = %v, want %s", target, record.Ref())
	}
	if !reflect.DeepEqual(got["rules"], []string{"rule"}) {
		t.Errorf("record rules = %#v, want [rule]", got["rules"])
	}
	if name := spec.ComposedOf[0].Args["defaults"].(Map)["name"]; name != "$args.name" {
		t.Errorf("catalog step was modified: name = %v", name)
	}
}
