package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestRichFilterOperatorsQueryModal(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	for _, row := range []values.Map{
		{"title": "Draft v0.4.0", "occurrences": 2},
		{"title": "v0.3.1", "occurrences": 5},
		{"title": "v0.3.2", "occurrences": 10},
		{"title": "v0.4.0", "occurrences": 12},
		{"title": "Archived v0.3.0", "occurrences": 6, "archiveStatus": "archived"},
	} {
		if _, err := proto.Records().Create("task", row); err != nil {
			t.Fatal(err)
		}
	}
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "tasks.defaultView"}), "value", "table")
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"}), "value", "inline")
	origin := openQueryCollection(t, proto, values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title"}}, "")
	origin = commandCollection(t, proto, origin, "app.openTasks", nil)

	for _, tc := range []struct {
		field, operator, hint, operand, label, key string
		want                                       []string
	}{
		{"occurrences", ">", "value", "5", "occurrences>5", "ctrl+t", []string{"v0.3.2", "v0.4.0"}},
		{"occurrences", "between", "min..max", "5..10", "occurrences 5..10", "space", []string{"v0.3.1", "v0.3.2"}},
		{"occurrences", "in", "a, b, c", "(2, 12)", "occurrences in (2,12)", "space", []string{"Draft v0.4.0", "v0.4.0"}},
		{"occurrences", "not in", "a, b, c", "5, 10", "occurrences not in (5,10)", "space", []string{"Draft v0.4.0", "v0.4.0"}},
		{"title", "like", "%pattern%", "v0.3.%", "title like v0.3.%", "space", []string{"v0.3.1", "v0.3.2"}},
		{"title", "substring", "Pattern", "not_like(%draft%)", "title not like %draft%", "space", []string{"v0.3.1", "v0.3.2", "v0.4.0"}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			screen := listKeys(t, proto, origin, "g", "f")
			screen = selectQueryBadge(t, proto, screen, "f", tc.field)
			screen = listKeys(t, proto, screen, "space", "ctrl+n", "l", "l", "l")
			operators := []string{"substring", "fuzzy", "regex", "like", "not like", "=", "!=", ">", ">=", "<", "<=", "between", "in", "not in"}
			for _, want := range operators[:slices.Index(operators, tc.operator)+1] {
				draft := queryDraftAt(t, screen)
				row, slot := draft.ConfigIndex()
				config := draft.Configuration()[row]
				if config.Field != tc.field || slot != 3 || config.PerRow() != 5 || config.Options[3].Label != want {
					t.Fatalf("operator %q is missing from slot 3 of %+v at (%d, %d)", want, config, row, slot)
				}
				if want != tc.operator {
					screen = listKeys(t, proto, screen, tc.key)
				}
			}
			screen = listKeys(t, proto, screen, "h", "space")
			draft := queryDraftAt(t, screen)
			if !draft.EditingPattern() || draft.PatternPlaceholder() != tc.hint {
				t.Fatalf("pattern input editing=%v, hint=%q", draft.EditingPattern(), draft.PatternPlaceholder())
			}
			if tc.operator != "substring" {
				projected := proto.UI().Project(screen)
				found := false
				for _, node := range projected.Nodes() {
					if node.ID == projected.FocusID() && node.Props["text"] == "[ Pattern: "+tc.hint+"▏ ]" {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("operator placeholder %q did not render in the input pill", tc.hint)
				}
			}
			screen = prototypeKey(t, proto, screen, "paste", tc.operand)
			screen = listKeys(t, proto, screen, "enter", "enter")
			if screen.Top().Z() != 0 {
				t.Fatal("query modal did not close on apply")
			}
			assertTitles(t, collectionRegion(t, screen).Nav(), tc.want...)
			target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 180, Height: 40}}
			frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
			if err != nil {
				t.Fatal(err)
			}
			plain := rendering.StripEscapes(frame.String())
			if !strings.Contains(plain, "["+tc.label+"]") || !strings.Contains(plain, "#f: Filter (archiveStatus, "+tc.label+")") {
				t.Fatalf("missing operator in header or chips:\n%s", plain)
			}

			screen = listKeys(t, proto, screen, "g", "F")
			nav := collectionRegion(t, screen).Nav()
			assertTitles(t, nav, "Draft v0.4.0", "v0.3.1", "v0.3.2", "v0.4.0")
			if !hasOnlyArchiveDefault(nav, "active") {
				t.Fatalf("clear did not restore the archive default: %+v", nav.Filter().Rules())
			}
		})
	}
}
