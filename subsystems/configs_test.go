package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func hasSchemaField(schema values.Schema, name string) (values.Field, bool) {
	for _, f := range schema.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return values.Field{}, false
}

// TestConfigNounSchemaHotReload proves that editing an existing noun's fields,
// choices, or default columns hot-reloads immediately into the live records
// schema registry without a restart.
func TestConfigNounSchemaHotReload(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())

	// 1. Edit an existing built-in noun ("task") to add a new choice field and column.
	taskNoun := mustLoad(t, proto.Config(), values.Ref{Kind: "noun", ID: "task"})
	existingFields, _ := taskNoun.Raw()["fields"].([]any)
	updatedFields := append(slices.Clone(existingFields), map[string]any{
		"name":    "severity",
		"kind":    "choice",
		"choices": []any{"low", "medium", "high"},
	})
	taskNoun = mustSet(t, taskNoun, "fields", updatedFields)
	mustSet(t, taskNoun, "defaultColumns", []any{"title", "workStatus", "severity"})

	taskSchema, ok := proto.Records().Reader().Schema("task")
	if !ok {
		t.Fatal("task schema missing from live records reader")
	}
	sev, found := hasSchemaField(taskSchema, "severity")
	if !found {
		t.Fatalf("edited built-in noun field 'severity' did not hot-reload into live schema: %+v", taskSchema.Fields)
	}
	if sev.Kind != values.FieldChoice || len(sev.Choices) != 3 {
		t.Errorf("severity field = %+v, want choice with 3 options", sev)
	}
	if !slices.Contains(taskSchema.DefaultColumns, "severity") {
		t.Errorf("task DefaultColumns = %v, want 'severity' included", taskSchema.DefaultColumns)
	}

	// 2. Create a custom noun, then edit it to add a second field live.
	gadget, err := proto.Config().Create("noun", values.Map{
		"kind":   "gadget",
		"title":  "Gadget",
		"plural": "Gadgets",
		"fields": []any{
			map[string]any{"name": "title", "type": "string"},
		},
	})
	if err != nil {
		t.Fatalf("create custom noun gadget: %v", err)
	}
	if s, ok := proto.Records().Reader().Schema("gadget"); !ok {
		t.Fatal("custom noun gadget not registered in live records reader")
	} else if _, found := hasSchemaField(s, "weight"); found {
		t.Fatal("unexpected field 'weight' before edit")
	}

	mustSet(t, gadget, "fields", []any{
		map[string]any{"name": "title", "type": "string"},
		map[string]any{"name": "weight", "kind": "number"},
	})
	gadgetSchema, ok := proto.Records().Reader().Schema("gadget")
	if !ok {
		t.Fatal("custom noun gadget missing after edit")
	}
	weight, found := hasSchemaField(gadgetSchema, "weight")
	if !found {
		t.Fatalf("edited custom noun field 'weight' did not hot-reload: %+v", gadgetSchema.Fields)
	}
	if weight.Kind != values.FieldNumber {
		t.Errorf("weight.Kind = %q, want %q", weight.Kind, values.FieldNumber)
	}
}
