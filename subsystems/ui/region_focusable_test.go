package ui

import (
	"encoding/json"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

type staticPageSource map[string]values.PageConfig

func (s staticPageSource) PageConfig(id string) (values.PageConfig, bool, error) {
	cfg, ok := s[id]
	return cfg, ok, nil
}

func TestConfigLoaderRespectsRegionFocusable(t *testing.T) {
	t.Parallel()

	raw := `{
		"id": "builder_studio",
		"title": "Builder Studio",
		"focus": "preview",
		"regions": [
			{"id": "preview", "title": "Preview", "kind": "detail", "focusable": false},
			{"id": "catalog", "title": "Catalog", "kind": "list", "source": {"from": "items", "items": [{"id": "a", "title": "Alpha"}]}},
			{"id": "inspector", "title": "Inspector", "kind": "detail"}
		]
	}`
	var cfg values.PageConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal PageConfig: %v", err)
	}
	if cfg.Regions[0].Focusable == nil || *cfg.Regions[0].Focusable {
		t.Fatalf("preview Focusable = %v, want false", cfg.Regions[0].Focusable)
	}
	if cfg.Regions[1].Focusable != nil {
		t.Fatalf("catalog Focusable = %v, want nil (default true)", cfg.Regions[1].Focusable)
	}

	g, views, _, _ := setup(t)
	loader := NewConfigLoader(g, nil, views, staticPageSource{"builder_studio": cfg})

	for _, mode := range []string{"assemble", "shell"} {
		t.Run(mode, func(t *testing.T) {
			var (
				page values.Page
				err  error
			)
			if mode == "shell" {
				page, err = loader.OpenShell(values.Route{View: "builder_studio"})
			} else {
				page, err = loader.Open(values.Route{View: "builder_studio"})
			}
			if err != nil {
				t.Fatalf("open (%s): %v", mode, err)
			}
			preview, ok := page.RegionByID("builder_studio/preview")
			if !ok || preview.Focusable() {
				t.Fatalf("preview region ok=%v focusable=%v, want ok=true focusable=false", ok, preview.Focusable())
			}
			catalog, ok := page.RegionByID("builder_studio/catalog")
			if !ok || !catalog.Focusable() {
				t.Fatalf("catalog region ok=%v focusable=%v, want ok=true focusable=true", ok, catalog.Focusable())
			}
			// Initial focus skipped non-focusable "preview" even though config.Focus named it.
			if got := page.FocusID(); got != "builder_studio/catalog" {
				t.Fatalf("initial FocusID = %q, want builder_studio/catalog", got)
			}
			// Tab cycles strictly catalog <-> inspector, never preview.
			next := page.FocusNextRegion()
			if got := next.FocusID(); got != "builder_studio/inspector" {
				t.Fatalf("after tab: FocusID = %q, want builder_studio/inspector", got)
			}
			wrapped := next.FocusNextRegion()
			if got := wrapped.FocusID(); got != "builder_studio/catalog" {
				t.Fatalf("after 2nd tab: FocusID = %q, want builder_studio/catalog", got)
			}
		})
	}
}
