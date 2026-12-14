package config_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestModeReferenceDiscoveryLiveAndEditable(t *testing.T) {
	cfg := loadConfig(t, t.TempDir())
	for _, name := range []string{"browse", "insert", "studio-inspector", "config-edit"} {
		if _, err := cfg.Load(values.Ref{Kind: "mode", ID: name}); err != nil {
			t.Fatal(err)
		}
	}
	binding, err := cfg.Create("binding", values.Map{"id": "discovery-fixture", "nounKind": "list", "mode": "extension-main", "exceptModes": []string{"extension-excluded"}, "keys": []string{"z"}, "verb": "list.down"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := cfg.Create("page", values.Map{"id": "discovery-page", "regions": []any{values.Map{"id": "r", "kind": "list", "mode": "extension-main", "baseMode": "extension-base", "baseModes": []string{"extension-extra"}, "itemMode": "extension-item"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"extension-main", "extension-excluded", "extension-base", "extension-extra", "extension-item"} {
		if _, err := cfg.Load(values.Ref{Kind: "mode", ID: name}); err != nil {
			t.Fatal(err)
		}
	}
	main, err := cfg.Load(values.Ref{Kind: "mode", ID: "extension-main"})
	if err != nil {
		t.Fatal(err)
	}
	if main.Field("bindingCount").DisplayText() != "1" || main.Field("baseMode").DisplayText() != "extension-base" || !slices.Contains(values.Args(main.Raw()).Strings("pages"), page.Ref().ID) {
		t.Fatalf("mode aggregates: %#v", main.Raw())
	}
	for _, prop := range []string{"id", "name", "baseMode", "bindingCount", "pages", "description", "createdAt", "updatedAt"} {
		if _, ok := main.Schema().FieldDef(prop); !ok {
			t.Fatalf("mode property %s missing", prop)
		}
	}
	if _, err := main.Set("description", "Owner notes"); err != nil {
		t.Fatal(err)
	}
	second, err := cfg.Create("binding", values.Map{"id": "discovery-second", "mode": "extension-main", "verb": "list.up", "keys": []string{"y"}})
	if err != nil {
		t.Fatal(err)
	}
	main, err = cfg.Load(main.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if main.Field("bindingCount").DisplayText() != "2" {
		t.Fatalf("unrelated edit froze binding count: %#v", main.Raw())
	}
	if _, err := second.Set("mode", "another-mode"); err != nil {
		t.Fatal(err)
	}
	main, err = cfg.Load(main.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if main.Field("bindingCount").DisplayText() != "1" {
		t.Fatalf("removed source did not refresh count: %#v", main.Raw())
	}
	if _, err := main.Patch(values.Map{"name": "Owner label", "bindingCount": 42, "description": "Owner notes"}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	main, err = cfg.Load(main.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if main.Title() != "Owner label" || main.Field("bindingCount").DisplayText() != "42" {
		t.Fatalf("ordinary overrides lost: %#v", main.Raw())
	}
	if _, err := binding.Patch(values.Map{"mode": "replacement", "exceptModes": []string{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Load(values.Ref{Kind: "mode", ID: "replacement"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Load(values.Ref{Kind: "mode", ID: "extension-excluded"}); err == nil {
		t.Fatal("removed unedited reference retained a stale mode")
	}
	if _, err := main.Set("id", "renamed-mode"); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Load(values.Ref{Kind: "mode", ID: "renamed-mode"}); err != nil {
		t.Fatal(err)
	}
}

func TestReferenceDiscoveryIsNounConfigured(t *testing.T) {
	cfg := loadConfig(t, "")
	noun, err := cfg.Load(values.Ref{Kind: "noun", ID: "template"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noun.Set("referenceDiscovery", values.Map{"labelField": "name", "properties": []any{values.Map{"name": "references", "operation": "count"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Create("view", values.Map{"id": "discovery-view", "templateRef": "my-live-template"}); err != nil {
		t.Fatal(err)
	}
	theme, err := cfg.Load(values.Ref{Kind: "template", ID: "my-live-template"})
	if err != nil {
		t.Fatal(err)
	}
	if theme.Field("name").DisplayText() != "my-live-template" || theme.Field("references").DisplayText() != "1" {
		t.Fatalf("generic discovery: %#v", theme.Raw())
	}
	if _, err := theme.Set("description", "Editable discovered template"); err != nil {
		t.Fatal(err)
	}
	modeNoun, err := cfg.Load(values.Ref{Kind: "noun", ID: "mode"})
	if err != nil {
		t.Fatal(err)
	}
	if modeNoun.Field("referenceDiscovery").Value == nil {
		t.Fatal("discovery declaration not inspectable")
	}
	if _, err := modeNoun.Set("referenceDiscovery", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Load(values.Ref{Kind: "mode", ID: "browse"}); err == nil {
		t.Fatal("editing discovery declaration did not update live records")
	}
}

func TestBindingReferenceSchema(t *testing.T) {
	cfg := loadConfig(t, "")
	set, err := cfg.Query(values.QuerySpec{Kind: "binding", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	binding := set.Items()[0]
	for name, kind := range map[string]string{"mode": "mode", "exceptModes": "mode", "nounKind": "noun", "verb": "verb", "ifSetting": "setting"} {
		field, ok := binding.Schema().FieldDef(name)
		if !ok || field.RefKind != kind || len(field.Choices) != 0 {
			t.Fatalf("%s schema = %#v", name, field)
		}
		want := values.FieldRef
		if name == "exceptModes" {
			want = values.FieldMulti
		}
		if field.Kind != want {
			t.Fatalf("%s kind = %s", name, field.Kind)
		}
	}
	if binding.Field("keys").ItemKind != "keystroke" {
		t.Fatal("keys do not declare keystroke items")
	}
	if binding.Field("args").KeyChoicesFrom != "verb.params" {
		t.Fatal("verb argument source lost")
	}
}

func TestModeDiscoveryTracksExtensionContributions(t *testing.T) {
	cfg := loadConfig(t, "")
	contribution := values.ConfigContribution{Name: "mode-extension", Records: map[string][]values.Map{
		"binding": {{"id": "extension-binding", "mode": "contributed-binding-mode", "keys": []string{"f24"}, "verb": "app.help"}},
		"page":    {{"id": "extension-page", "regions": []any{values.Map{"id": "body", "kind": "list", "mode": "contributed-page-mode"}}}},
		"mode":    {{"id": "contributed-registry-mode", "name": "Registry mode", "baseMode": "contributed-base-mode"}},
	}}
	if err := cfg.SetContributions([]values.ConfigContribution{contribution}); err != nil {
		t.Fatal(err)
	}
	names := []string{"contributed-binding-mode", "contributed-page-mode", "contributed-registry-mode", "contributed-base-mode"}
	for _, name := range names {
		if _, err := cfg.Load(values.Ref{Kind: "mode", ID: name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := cfg.SetContributions(nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if _, err := cfg.Load(values.Ref{Kind: "mode", ID: name}); err == nil {
			t.Fatalf("removed contribution mode %s remained", name)
		}
	}
}
