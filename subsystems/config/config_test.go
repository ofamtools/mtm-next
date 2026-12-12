package config_test

import (
	"slices"
	"sync"
	"testing"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestFocusColorSetting(t *testing.T) {
	cfg := loadConfig(t, t.TempDir())
	ref := values.Ref{Kind: "setting", ID: "focus.color"}
	record, err := cfg.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Settings().String(ref.ID, ""); got != "theme" {
		t.Errorf("default focus color = %q, want theme", got)
	}
	want := []string{"theme", "amber", "cyan", "magenta", "green", "coral", "violet"}
	got := values.Args(record.Raw()).Strings("options")
	if record.Field("options").Kind != values.FieldList || !slices.Equal(got, want) {
		t.Fatalf("focus color options = %v, want list %v", got, want)
	}
	if _, err := record.Set("value", "cyan"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Settings().String(ref.ID, ""); got != "cyan" {
		t.Errorf("reloaded focus color = %q, want cyan", got)
	}
}

func TestEmbeddedConfigCopiesNestedProperties(t *testing.T) {
	t.Parallel()
	cfg := loadConfig(t, "")
	ref := values.Ref{Kind: "page", ID: "index"}
	decorators := func(cfg *config.Config) []any {
		t.Helper()
		page, err := cfg.Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		regions := page.Raw()["regions"].([]any)
		return regions[0].(values.Map)["decorators"].([]any)
	}

	decorators(cfg)[0] = "changed"
	assertDefault := func(cfg *config.Config) {
		t.Helper()
		if got := decorators(cfg)[0]; got != "flag_gutter" {
			t.Fatalf("embedded index decorator = %q, want flag_gutter", got)
		}
	}
	assertDefault(loadConfig(t, ""))
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	assertDefault(cfg)
}

func TestReloadKeepsSubscriberSnapshotAcrossKinds(t *testing.T) {
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}

	var calls []string
	log := func(name string) func(config.Change) {
		return func(change config.Change) {
			calls = append(calls, name+":"+change.Kind())
		}
	}
	registered := false
	cfg.OnReload(func(change config.Change) {
		calls = append(calls, "first:"+change.Kind())
		if !registered {
			cfg.OnReload(log("late"))
			registered = true
		}
	})
	cfg.OnReload(log("second"))

	assertReload := func(names ...string) {
		t.Helper()
		calls = nil
		if err := cfg.Reload(); err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, kind := range cfg.Kinds() {
			for _, name := range names {
				want = append(want, name+":"+kind)
			}
		}
		if !slices.Equal(calls, want) {
			t.Errorf("calls = %v, want %v", calls, want)
		}
	}
	assertReload("first", "second")
	assertReload("first", "second", "late")
}

func TestCachedEmbeddedDefaultsIsolationAndRace(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cfg, err := config.New("")
			if err != nil {
				t.Errorf("config.New: %v", err)
				return
			}
			pres := cfg.Presentation("task")
			if pres == nil || pres.Card.Color != "noun.task" {
				t.Errorf("task presentation = %+v", pres)
				return
			}
			pres.Card.Color = "mutated"
			if fresh := cfg.Presentation("task"); fresh == nil || fresh.Card.Color != "noun.task" {
				t.Errorf("presentation mutation leaked: %+v", fresh)
			}
			if idx%2 == 0 {
				if _, err := cfg.Create("noun", values.Map{
					"kind":  "custom_iso",
					"title": "Custom Iso",
					"presentation": values.Map{
						"card": values.Map{"icon": "✦", "color": "208"},
					},
				}); err != nil {
					t.Errorf("create custom noun: %v", err)
				}
			}
		}(i)
	}
	wg.Wait()

	clean, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	if clean.Presentation("custom_iso") != nil {
		t.Fatal("custom noun presentation leaked across config instances")
	}
}
