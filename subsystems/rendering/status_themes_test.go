package rendering

import (
	"maps"
	"reflect"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/layout"
	"ofam.dev/ochazuke/ui"
)

type statusThemeSettings values.Map

func (s statusThemeSettings) String(key, fallback string) string {
	return values.Args(s).String(key, fallback)
}
func (s statusThemeSettings) Bool(key string, fallback bool) bool {
	return values.Args(s).Bool(key, fallback)
}
func (s statusThemeSettings) Int(key string, fallback int) int {
	return values.Args(s).Int(key, fallback)
}
func (s statusThemeSettings) Map(key string) values.Map {
	value, _ := s[key].(values.Map)
	return value
}

func TestResolveStatusToneIsPure(t *testing.T) {
	theme := ui.Theme{Roles: map[string]string{"text": "#eeeeee", "info": "#123456", "muted": "#888888", "warning": "#abcdef"},
		Tones: map[string]ui.ToneStyle{"status": {Fg: "muted"}, "status.running": {Fg: "info", Bold: true}}}
	originalTones := maps.Clone(theme.Tones)
	originalRoles := maps.Clone(theme.Roles)
	settings := statusThemeSettings{"status.colors": values.Map{"custom_state": "#fedcba", "running": "warning"}}
	for _, test := range []struct {
		status   string
		settings values.SettingsReader
		want     string
	}{
		{"running", nil, "#123456"},
		{" Running ", settings, "#abcdef"},
		{"custom-state", settings, "#fedcba"},
		{"unknown", settings, "#888888"},
		{"running", statusThemeSettings{"status.colors.enabled": false}, "#eeeeee"},
	} {
		if got := ResolveStatusTone(theme, test.settings, test.status).Fg; got != test.want {
			t.Errorf("%q color=%s want %s", test.status, got, test.want)
		}
	}
	if !reflect.DeepEqual(theme.Tones, originalTones) || !reflect.DeepEqual(theme.Roles, originalRoles) {
		t.Fatal("status resolution mutated the input theme")
	}
	if settings.Map("status.colors")["running"] != "warning" {
		t.Fatal("status resolution mutated the input settings")
	}
}

func TestNestedUnassignedRecordInheritsGlobalTheme(t *testing.T) {
	renderer := New()
	var themes []values.Record
	for name, color := range map[string]string{"default": "#abcdef", "nested": "#123456", "explicit": "#fedcba"} {
		themes = append(themes, values.NewRecord(values.Ref{Kind: "theme", ID: name}, values.Schema{}, values.Map{"name": name, "roles": values.Map{"text": color}}, nil, nil))
	}
	if err := renderer.SetThemes(themes, nil); err != nil {
		t.Fatal(err)
	}
	root := ui.ViewNode{ID: "outer", Kind: ui.KindVStack, Props: map[string]any{"recordTheme": "nested"}, Children: []ui.ViewNode{
		{ID: "outer-text", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "Outer text"}},
		{ID: "inner-text", Kind: ui.KindText, Box: layout.Constraints{FixedH: 1}, Props: map[string]any{"text": "Inner text", "recordTheme": ""}},
	}}
	size := values.Size{Width: 40, Height: 4}
	tree := viewtree.New(root, "", nil, nil, values.NewScreen(values.NewPage(values.PageSpec{ID: "test"}), "", size))
	for _, theme := range []string{"", "explicit"} {
		frame, err := renderer.Paint(tree, values.RenderTarget{Surface: values.SurfaceTerminal, Size: size, Theme: theme})
		if err != nil {
			t.Fatal(err)
		}
		if assertColorWithin(t, frame, "#123456", "outer-text", "Outer text") == 0 {
			t.Fatal("assigned palette missing")
		}
		fallback := "#abcdef"
		if theme != "" {
			fallback = "#fedcba"
		}
		if assertColorWithin(t, frame, fallback, "inner-text", "Inner text") == 0 {
			t.Fatal("global palette fallback missing")
		}
	}
}
