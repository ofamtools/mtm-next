package subsystems_test

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestBindingDiagnosticsLiveDraftAcrossEditors(t *testing.T) {
	for _, surface := range []string{"configs", "studio"} {
		for _, conflict := range []string{"collision", "shadow"} {
			for _, enabled := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/enabled=%t", surface, conflict, enabled), func(t *testing.T) {
					h := newConfigEditorHarness(t)
					setting, err := h.proto.Config().Load(values.Ref{Kind: "setting", ID: "bindings.liveConflictPreview"})
					if err == nil {
						_, err = setting.Set("value", enabled)
					} else {
						_, err = h.proto.Config().Create("setting", values.Map{"key": "bindings.liveConflictPreview", "value": enabled})
					}
					if err != nil {
						t.Fatal(err)
					}
					ref := values.Ref{Kind: "binding", ID: "diagnostic-draft"}
					_, err = h.proto.Config().Create(ref.Kind, values.Map{"id": ref.ID, "nounKind": "list", "mode": "diagnostic-mode", "keys": []string{"diagnostic-free"}, "verb": "list.down"})
					if err != nil {
						t.Fatal(err)
					}
					_, err = h.proto.Config().Create("binding", values.Map{"id": "diagnostic-peer", "nounKind": "list", "mode": "diagnostic-mode", "keys": []string{"f23"}, "verb": "list.up", "capture": conflict == "shadow", "when": ""})
					if err != nil {
						t.Fatal(err)
					}
					if surface == "configs" {
						h.step(values.CommandEvent{Command: values.Command{Verb: "route.open", Args: values.Args{"view": "configs"}}})
						h.selectRecord(ref)
					} else {
						h.step(values.CommandEvent{Command: values.Command{Verb: "designer.open", Args: values.Args{"definition": ref}}})
						h.key("tab")
					}
					_, region := h.screen.Top().Page().FocusedLeaf()
					if region.Kind() != values.RegionForm && region.Kind() != values.RegionDetail {
						t.Fatalf("expected inspector, got %s %s", region.ID(), region.Kind())
					}
					if got := diagnosticText(h); enabled && !strings.Contains(got, "✓ No conflicts") {
						t.Fatalf("initial diagnostics: %s", got)
					}
					for i := 0; i < 100; i++ {
						_, region = h.screen.Top().Page().FocusedLeaf()
						rec, _ := region.ActiveDetailRecord()
						fields := rec.Fields()
						if region.Kind() != values.RegionForm {
							fields = rec.DetailFields()
						}
						if fields[region.FormField()].Name == "keys" {
							break
						}
						h.step(values.CommandEvent{Command: values.Command{Verb: "form.nextField"}})
					}
					h.step(values.CommandEvent{Command: values.Command{Verb: "form.editField"}})
					h.key("ctrl+u")
					h.text(`["f23"]`)
					got := diagnosticText(h)
					if !enabled {
						if got != "" {
							t.Fatalf("disabled diagnostics visible: %s", got)
						}
					} else {
						want := "✕ Exact collision with diagnostic-peer"
						if conflict == "shadow" {
							want = "⚠ Shadowed by diagnostic-peer"
						}
						if !strings.Contains(got, want) {
							t.Fatalf("draft diagnostic missing %q: %s", want, got)
						}
						for _, detail := range []string{"id=diagnostic-peer", "mode=diagnostic-mode", "nounKind=list", "keys=f23", "verb=list.up", "when="} {
							if !strings.Contains(got, detail) {
								t.Errorf("missing peer detail %q: %s", detail, got)
							}
						}
					}
					live, err := h.proto.Config().Load(ref)
					if err != nil {
						t.Fatal(err)
					}
					if live.Field("keys").DisplayText() != "diagnostic-free" {
						t.Fatalf("draft was persisted: %v", live.Raw())
					}
					h.key("ctrl+u")
					h.text(`["diagnostic-free"]`)
					if got := diagnosticText(h); enabled && !strings.Contains(got, "✓ No conflicts") {
						t.Fatalf("changed draft did not clear conflict: %s", got)
					}
				})
			}
		}
	}
}

func diagnosticText(h *configEditorHarness) string {
	var lines []string
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if strings.Contains(node.ID, "/diagnostic/") {
			if text, ok := node.Props["text"].(string); ok {
				lines = append(lines, text)
			}
		}
	}
	return strings.Join(lines, "\n")
}

func TestBindingDiagnosticsUnsavedScopeAndPolicyFields(t *testing.T) {
	for _, test := range []struct{ field, text, want string }{
		{"mode", "another-mode", "✓ No conflicts"},
		{"exceptModes", `["diagnostic-mode"]`, "✓ No conflicts"},
		{"when", "!facts.ready", "✓ No conflicts"},
		{"capture", "true", "⚠ Shadows diagnostic-peer"},
		{"unbind", "true", "⊘ unbound"},
	} {
		t.Run(test.field, func(t *testing.T) {
			h := newConfigEditorHarness(t)
			ref := values.Ref{Kind: "binding", ID: "diagnostic-draft"}
			original := values.Map{"id": ref.ID, "nounKind": "list", "mode": "diagnostic-mode", "keys": []string{"f23"}, "verb": "list.down", "when": "facts.ready", "capture": false, "unbind": false, "exceptModes": []string{}}
			if _, err := h.proto.Config().Create(ref.Kind, original); err != nil {
				t.Fatal(err)
			}
			if _, err := h.proto.Config().Create("binding", values.Map{"id": "diagnostic-peer", "nounKind": "list", "mode": "diagnostic-mode", "keys": []string{"f23"}, "verb": "list.up", "when": "facts.ready"}); err != nil {
				t.Fatal(err)
			}
			h.selectRecord(ref)
			for i := 0; i < len(h.record().Fields()); i++ {
				if h.record().Fields()[h.region().FormField()].Name == test.field {
					break
				}
				h.step(values.CommandEvent{Command: values.Command{Verb: "form.nextField"}})
			}
			h.step(values.CommandEvent{Command: values.Command{Verb: "form.editText"}})
			h.key("ctrl+u")
			h.text(test.text)
			if got := diagnosticText(h); !strings.Contains(got, test.want) {
				t.Fatalf("unsaved %s: want %q, got %s", test.field, test.want, got)
			}
			live, err := h.proto.Config().Load(ref)
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(live.Raw()[test.field]) != fmt.Sprint(original[test.field]) {
				t.Fatalf("unsaved %s persisted: %v", test.field, live.Raw())
			}
		})
	}
}
