package subsystems_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/serving"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPaneSpawnSubpane(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		noInherit  bool
		caller     string
		args       values.Map
		wantParent string
		wantKind   string
	}{
		{name: "caller", caller: "caller", args: values.Map{"onDone": values.Map{"notifyPane": "other"}}, wantParent: "caller", wantKind: "subagent"},
		{name: "top level", caller: "caller", args: values.Map{"topLevel": true, "parentPane": "other"}},
		{name: "disabled", caller: "caller", noInherit: true},
		{name: "explicit overrides", caller: "caller", args: values.Map{"parentPane": "pane:other", "paneKind": "custom"}, wantParent: "other", wantKind: "custom"},
		{name: "explicit ref", caller: "caller", args: values.Map{"parentPane": values.Ref{Kind: "pane", ID: "other"}}, wantParent: "other", wantKind: "subagent"},
		{name: "callback fallback", args: values.Map{"onDone": values.Map{"notifyPane": "other"}}, wantParent: "other", wantKind: "subagent"},
		{name: "kind without inheritance", caller: "caller", noInherit: true, args: values.Map{"paneKind": "custom"}, wantKind: "custom"},
		{name: "self parent", caller: "spawned"},
		{name: "no parent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proto := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithPaneControl(&fakePaneControl{}))
			for _, id := range []string{"caller", "other"} {
				if _, err := proto.Records().CreateWithOptions(records.CreateSpec{
					Kind: "pane", ID: id, Fields: values.Map{"title": id, "runStatus": "running"},
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.noInherit {
				setSetting(t, proto, "panes.spawnInheritsParent", false)
			}
			args := values.Map{"id": "spawned"}
			for key, value := range tc.args {
				args[key] = value
			}
			callMCPVerb(t, proto, serving.CallContext{PaneID: tc.caller}, "pane.spawn", args)
			ref := values.Ref{Kind: "pane", ID: "spawned"}
			pane := mustLoadRecord(t, proto, ref)
			parentField := pane.Field("parentPane")
			if parent, ok := parentField.AsRef(); tc.wantParent == "" {
				if !parentField.IsZero() {
					t.Fatalf("parentPane = %v, want unset", parentField)
				}
			} else if !ok || parent != (values.Ref{Kind: "pane", ID: tc.wantParent}) {
				t.Fatalf("parentPane = %v, want pane:%s", parentField, tc.wantParent)
			}
			if got := pane.Field("paneKind").DisplayText(); got != tc.wantKind {
				t.Fatalf("paneKind = %q, want %q", got, tc.wantKind)
			}

			rail := openQueryCollection(t, proto, values.Route{View: "panes"}, "panes/nav")
			subpanes := openQueryCollection(t, proto, values.Route{
				View: "panes_collection", Params: values.Map{"children": true},
			}, "")
			hasPane := func(screen values.Screen) bool {
				rows := collectionRegion(t, screen).Nav().VisibleItems().Items()
				return slices.ContainsFunc(rows, func(row values.Record) bool { return row.Ref() == ref })
			}
			wantSubpane := tc.wantParent != ""
			if hasPane(rail) != !wantSubpane || hasPane(subpanes) != wantSubpane {
				t.Fatalf("spawned pane visibility: Live Panes = %t, Subpanes = %t, want %t and %t",
					hasPane(rail), hasPane(subpanes), !wantSubpane, wantSubpane)
			}
		})
	}
}
