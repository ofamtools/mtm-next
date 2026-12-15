package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestUnifiedFilterPatternAndQueryControls(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	filtering := listKeys(t, proto, origin, "/")
	region := collectionRegion(t, filtering)
	input, ok := region.Input()
	if !ok || !input.IsUnifiedFilter() || filtering.Top().Z() != 0 {
		t.Fatalf("slash did not open the region's filter input: %s", filtering.FormatSummary())
	}
	for _, hint := range []string{"tab", "alt+s", "alt+o", "alt+g", "alt+v", "alt+f"} {
		if !strings.Contains(input.ActionHint(), hint) {
			t.Errorf("filter hint %q is missing %q", input.ActionHint(), hint)
		}
	}

	filtering = prototypeKey(t, proto, filtering, "paste", "Beta")
	assertTitles(t, collectionRegion(t, filtering).Nav(), "Beta Backup")
	committed := listKeys(t, proto, filtering, "enter")
	assertTitles(t, collectionRegion(t, committed).Nav(), "Beta Backup")
	if _, active := collectionRegion(t, committed).Input(); active {
		t.Fatal("Enter left the input active")
	}
	cancelled := listKeys(t, proto, committed, "/", "ctrl+u")
	cancelled = prototypeKey(t, proto, cancelled, "paste", "Alpha")
	assertTitles(t, collectionRegion(t, cancelled).Nav(), "Alpha Target")
	cancelled = listKeys(t, proto, cancelled, "esc")
	assertTitles(t, collectionRegion(t, cancelled).Nav(), "Beta Backup")
	if _, active := collectionRegion(t, cancelled).Input(); active {
		t.Fatal("Escape left the input active")
	}

	for _, control := range []struct {
		key  string
		mode values.QueryMode
	}{
		{"alt+o", values.QuerySort},
		{"alt+g", values.QueryGroup},
		{"alt+v", values.QueryShow},
		{"alt+f", values.QueryFilter},
	} {
		t.Run(control.key, func(t *testing.T) {
			query := listKeys(t, proto, filtering, control.key)
			if query.Top().Z() != 1 || query.ActiveRoute().View != "query_modal" || queryDraftAt(t, query).Mode() != control.mode {
				t.Fatalf("query control %s did not open mode %s: %s", control.key, control.mode, query.FormatSummary())
			}
			back := listKeys(t, proto, query, "esc")
			assertTitles(t, collectionRegion(t, back).Nav(), "Beta Backup")
		})
	}
}

func TestUnifiedFilterPickerSwitchesAndCancel(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	picker := listKeys(t, proto, origin, "g", "p")
	assertViewLayer(t, picker, "page_picker", 1)
	filtering := listKeys(t, proto, picker, "/")
	filtering = prototypeKey(t, proto, filtering, "paste", "portal")
	for _, key := range []string{"tab", "alt+s"} {
		switches := listKeys(t, proto, filtering, key)
		assertViewLayer(t, switches, "modal.picker", 2)
		if mode := collectionRegion(t, switches).LocalMode(); mode != "view-switches" {
			t.Fatalf("%s focused %q, want Switches", key, mode)
		}
		back := listKeys(t, proto, switches, "esc")
		assertViewLayer(t, back, "page_picker", 1)
		if got := collectionRegion(t, back).Nav().Filter().Query; got != "portal" {
			t.Errorf("closing Switches retained filter %q, want portal", got)
		}
	}
	cancelled := listKeys(t, proto, filtering, "esc")
	assertViewLayer(t, cancelled, "page_picker", 1)
	region := collectionRegion(t, cancelled)
	if _, active := region.Input(); active || region.Nav().Filter().Query != "" {
		t.Fatal("Escape did not cancel the picker query without closing the picker")
	}
}

func TestUnifiedFilterLegacyOptOut(t *testing.T) {
	t.Parallel()
	proto, origin, _, _ := modalLockTasksFixture(t)
	setSetting(t, proto, "filter.unifiedMode", false)
	query := listKeys(t, proto, origin, "/")
	assertViewLayer(t, query, "query_modal", 1)
	picker := listKeys(t, proto, origin, "g", "p", "/")
	assertViewLayer(t, picker, "page_picker", 1)
	input, ok := collectionRegion(t, picker).Input()
	if !ok || input.IsUnifiedFilter() || input.ActionHint() != "" {
		t.Fatalf("legacy picker did not open its bare inline filter: %s", picker.FormatSummary())
	}
	picker = prototypeKey(t, proto, picker, "paste", "portal")
	picker = listKeys(t, proto, picker, "esc")
	if _, active := collectionRegion(t, picker).Input(); active || collectionRegion(t, picker).Nav().Filter().Query != "portal" {
		t.Fatal("legacy picker Escape did not commit its filter")
	}
}
