package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func queryDraftAt(t *testing.T, screen values.Screen) values.QueryDraft {
	t.Helper()
	_, region := screen.Top().Page().FocusedLeaf()
	draft, ok := region.Query()
	if screen.Top().Z() != 1 || !ok {
		t.Fatalf("expected a Z=1 query editor, got %s; toasts: %+v", screen.FormatSummary(), screen.Notifications())
	}
	return draft
}

func TestQueryOverlaySwitchesModesAndAppliesTogether(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := listKeys(t, proto, collectionFixture(t, proto), "g", "f")
	if draft := queryDraftAt(t, screen); draft.Mode() != values.QueryFilter || draft.Zone() != values.QueryInput {
		t.Fatal("g f did not focus the filter input")
	}
	screen = prototypeKey(t, proto, screen, "paste", "#f:ttl,gr")
	if draft := queryDraftAt(t, screen); draft.Terms() != "ttl,gr" || len(draft.Badges()) != 2 {
		t.Fatalf("draft did not resolve fuzzy terms: %s, %+v", draft.Terms(), draft.Badges())
	}
	tree := proto.UI().Project(screen)
	if !strings.HasPrefix(tree.FocusID(), "z1/") || !strings.HasSuffix(tree.FocusID(), "/input") {
		t.Fatalf("query focus escaped overlay: %s", tree.FocusID())
	}
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n")
	if draft := queryDraftAt(t, screen); !draft.PatternFocused() {
		t.Fatal("Ctrl+N did not advance from badges to field configuration")
	}
	screen = prototypeKey(t, proto, screen, "paste", "a")
	screen = listKeys(t, proto, screen, "ctrl+k")
	if draft := queryDraftAt(t, screen); draft.Zone() != values.QueryInput || draft.Terms() != "" {
		t.Fatal("Ctrl+K did not commit the mode and refocus the input")
	}
	screen = prototypeKey(t, proto, screen, "paste", "#s:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#g:group")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#v:status")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")
	nav := collectionRegion(t, screen).Nav()
	if screen.Top().Z() != 0 || nav.GroupField() != "group" || !nav.SortDesc() ||
		!slices.Equal(nav.HiddenColumns(), []string{"status"}) {
		t.Fatalf("query was not applied together: %+v", nav)
	}
	assertTitles(t, nav, "Yam", "Pear", "Apple")
	screen = listKeys(t, proto, screen, "g", "v", "ctrl+n", "space", "esc")
	if got := collectionRegion(t, screen).Nav().HiddenColumns(); !slices.Equal(got, []string{"status"}) {
		t.Fatalf("Escape committed visibility: %v", got)
	}
	screen = listKeys(t, proto, screen, "g", "F")
	if collectionRegion(t, screen).Nav().Filter().Active() {
		t.Fatal("g F did not clear the modal filter")
	}
}

func TestMainTableRendersLiveInlineQueryHeaderAndHonorsSetting(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	screen := collectionFixture(t, proto)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 30}}

	renderPlain := func(s values.Screen) string {
		t.Helper()
		frame, err := proto.Rendering().Paint(proto.UI().Project(s), target)
		if err != nil {
			t.Fatal(err)
		}
		return rendering.StripEscapes(frame.String())
	}

	idle := renderPlain(screen)
	for _, want := range []string{"#f: Filter (none)", "#s: Sort (none)", "#g: Group (none)", "#v: Show/Hide (all)", "[g f/s/b/v]"} {
		if !strings.Contains(idle, want) {
			t.Errorf("idle main table missing %q:\n%s", want, idle)
		}
	}

	screen = listKeys(t, proto, screen, "g", "f")
	screen = prototypeKey(t, proto, screen, "paste", "#f:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n")
	screen = prototypeKey(t, proto, screen, "paste", "a")
	screen = listKeys(t, proto, screen, "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#s:title")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+n", "d", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#g:group")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "ctrl+k")
	screen = prototypeKey(t, proto, screen, "paste", "#v:status")
	screen = listKeys(t, proto, screen, "ctrl+n", "space", "enter")

	active := renderPlain(screen)
	for _, want := range []string{"#f: Filter (title)", "#s: Sort (↓ title)", "#g: Group (group)", "#v: Show/Hide (status hidden)", "[g f/s/b/v]"} {
		if !strings.Contains(active, want) {
			t.Errorf("active main table missing %q:\n%s", want, active)
		}
	}

	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"})
	mustSet(t, setting, "value", "hidden")
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	hidden := renderPlain(screen)
	if strings.Contains(hidden, "#f: Filter") || strings.Contains(hidden, "[g f/s/b/v]") {
		t.Errorf("table.queryHeader=hidden did not suppress inline header:\n%s", hidden)
	}
}
