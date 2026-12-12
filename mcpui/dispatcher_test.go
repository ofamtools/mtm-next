package mcpui

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

func TestEveryToolRowHasAdapter(t *testing.T) {
	t.Parallel()

	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	box := NewToolbox(store, nil)
	d := box.dispatcher()
	if len(d.defs) == 0 {
		t.Fatal("tools.json catalog is empty")
	}
	seenNames := make(map[string]bool, len(d.defs))
	for _, def := range d.defs {
		if def.Name == "" {
			t.Error("tools.json contains an entry with empty name")
		}
		if seenNames[def.Name] {
			t.Errorf("duplicate tool name %q in tools.json", def.Name)
		}
		seenNames[def.Name] = true
		if def.Adapter == "" {
			t.Errorf("tool %q has empty adapter key", def.Name)
			continue
		}
		if _, ok := d.adapters[def.Adapter]; !ok {
			t.Errorf("tool %q references unregistered adapter %q", def.Name, def.Adapter)
		}
	}
}

func TestEveryRegisteredAdapterReachable(t *testing.T) {
	t.Parallel()

	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	box := NewToolbox(store, nil)
	d := box.dispatcher()
	referenced := make(map[string]bool, len(d.defs))
	for _, def := range d.defs {
		referenced[def.Adapter] = true
	}
	for adapter := range d.adapters {
		if !referenced[adapter] {
			t.Errorf("registered adapter %q is not referenced by any tool in tools.json", adapter)
		}
	}
}

func TestDispatcherRejectsSpoofedWithField(t *testing.T) {
	t.Parallel()

	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	box := NewToolbox(store, nil)
	_, err = box.Call(context.Background(), core.Actor{Kind: "agent", ID: "test"}, ToolPropToggle,
		json.RawMessage(`{"kind":"task","id":"missing","op":"set"}`))
	if err == nil || !strings.Contains(err.Error(), `unknown field "op"`) {
		t.Fatalf("expected unknown field error for spoofed with key, got %v", err)
	}
}

func TestDispatcherHydratesDynamicChoices(t *testing.T) {
	t.Parallel()

	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	schema, ok := store.Registry().Get(data.KindLane)
	if !ok {
		t.Fatal("lane schema missing")
	}
	col, ok := schema.StatusColumn("laneStatus")
	if !ok {
		t.Fatal("laneStatus column missing")
	}
	want := col.Names()

	box := NewToolbox(store, nil)
	for _, spec := range box.ToolSpecs() {
		if spec.Name != ToolLaneStart && spec.Name != ToolLaneUpdate {
			continue
		}
		props, _ := spec.InputSchema["properties"].(map[string]any)
		statusProp, _ := props["status"].(map[string]any)
		rawEnum, _ := statusProp["enum"].([]string)
		if !slices.Equal(rawEnum, want) {
			t.Fatalf("%s status enum = %v, want %v", spec.Name, rawEnum, want)
		}
	}
}
