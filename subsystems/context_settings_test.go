package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestContextSettingsScopesAndLiveEdits(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, t.TempDir())
	addContextSetting(t, proto, "probe.view", "table")
	addContextSetting(t, proto, "probe.style", "sheet")
	addContextSetting(t, proto, "probe.page", "index")
	addContextSetting(t, proto, "task.context-probe")
	addContextSetting(t, proto, "probe.mode", "browse")
	addContextSetting(t, proto, "probe.unrelated", "terminal")
	addContextSetting(t, proto, "probe.global", "global")
	page, err := proto.UI().Open(values.Route{View: "index"})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := page.FocusedRegion()
	selected, _ := list.Selected()

	screen := openContextSettings(t, proto, proto.UI().Mount(page))
	if got := screen.Top().Page().Title(); got != "Settings · Index (table · sheet)" {
		t.Fatalf("context settings title = %q", got)
	}
	rows := contextSettingKeys(screen)
	wantProbes := []string{"probe.style", "probe.view", "probe.page", "task.context-probe", "probe.mode"}
	var probes []string
	for _, key := range rows {
		if strings.HasPrefix(key, "probe.") || key == "task.context-probe" {
			probes = append(probes, key)
		}
	}
	if !slices.Equal(probes, wantProbes) {
		t.Fatalf("ranked context settings = %v, want %v", probes, wantProbes)
	}
	if !slices.Contains(rows, "table.queryHeader") || !slices.Contains(rows, "index.splitDetail") {
		t.Fatalf("Index context omitted built-in view or page settings: %v", rows)
	}

	screen = selectContextSetting(t, proto, screen, "index.splitDetail")
	screen = prototypeKey(t, proto, screen, "enter", "")
	editor, _ := screen.Top().Page().FocusedRegion()
	setting, _ := editor.Selected()
	if editor.Kind() != values.RegionForm || setting.Fields()[editor.FormField()].Name != "value" {
		t.Fatalf("Enter did not focus the setting's value editor: %s field %d", editor.ID(), editor.FormField())
	}

	screen = prototypeKey(t, proto, screen, "space", "")
	layers := screen.Layers()
	if len(layers) != 2 || len(layers[0].Page().Regions()) != 2 {
		t.Fatalf("the live split setting did not update the background Index: %s", screen.FormatSummary())
	}
	list, _ = layers[0].Page().FocusedRegion()
	after, _ := list.Selected()
	if after.Ref() != selected.Ref() {
		t.Fatalf("live Index reload changed selection from %s to %s", selected.Ref(), after.Ref())
	}
	ref := values.Ref{Kind: "setting", ID: "index.splitDetail"}
	if got := mustLoad(t, proto.Config(), ref).Field("value").Value; got != true {
		t.Fatalf("toggled config value = %v, want true", got)
	}
	modalList := screen.Top().Page().Regions()[0]
	setting, _ = modalList.Selected()
	if setting.Ref() != ref || setting.Field("value").Value != true {
		t.Fatalf("settings table did not redraw the saved value: %s %+v", setting.Ref(), setting.Raw())
	}
	for _, frame := range proto.UI().Project(screen).ContextChain() {
		if frame.Subject != nil && frame.Subject.ID == page.ID() {
			t.Fatal("settings overlay exposed its background page as a responder")
		}
	}
}

func TestContextSettingsEmptySourceAndGlobalFallback(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	addContextSetting(t, proto, "probe.message", "message")
	addContextSetting(t, proto, "probe.global", "global")
	addContextSetting(t, proto, "probe.other", "show")
	page, err := proto.UI().Open(values.Route{View: "inbox"})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := page.FocusedRegion()
	if !list.Nav().Items().Empty() {
		t.Fatal("Inbox fixture must have no selected message")
	}
	screen := openContextSettings(t, proto, proto.UI().Mount(page))
	if got := contextSettingKeys(screen); !slices.Contains(got, "probe.message") || slices.Contains(got, "probe.global") {
		t.Fatalf("empty Inbox context settings = %v", got)
	}

	page = values.NewPage(values.PageSpec{ID: "neutral", Title: "Neutral"})
	screen = openContextSettings(t, proto, proto.UI().Mount(page))
	if got := contextSettingKeys(screen); !slices.Contains(got, "probe.global") ||
		slices.Contains(got, "probe.message") || slices.Contains(got, "probe.other") {
		t.Fatalf("global fallback settings = %v", got)
	}
}

func addContextSetting(t *testing.T, p *subsystems.Prototype, key string, scopes ...string) {
	t.Helper()
	if _, err := p.Config().Create("setting", values.Map{"key": key, "value": true, "scopes": scopes}); err != nil {
		t.Fatalf("create setting %s: %v", key, err)
	}
}

func openContextSettings(t *testing.T, p *subsystems.Prototype, screen values.Screen) values.Screen {
	t.Helper()
	next := listKeys(t, p, screen, "g", ",")
	if next.Top().Z() != screen.Top().Z()+1 || next.Top().Page().Route().View != "context_settings_modal" {
		t.Fatalf("g , failed to open the shared context settings modal: %s", next.FormatSummary())
	}
	return next
}

func contextSettingKeys(screen values.Screen) []string {
	list := screen.Top().Page().Regions()[0]
	var keys []string
	for _, row := range list.Nav().Items().Items() {
		keys = append(keys, row.Ref().ID)
	}
	return keys
}

func selectContextSetting(t *testing.T, p *subsystems.Prototype, screen values.Screen, key string) values.Screen {
	t.Helper()
	for range contextSettingKeys(screen) {
		list, _ := screen.Top().Page().FocusedRegion()
		if selected, ok := list.Selected(); ok && selected.Ref().ID == key {
			return screen
		}
		screen = prototypeKey(t, p, screen, "j", "")
	}
	t.Fatalf("could not select %q in context settings", key)
	return screen
}
