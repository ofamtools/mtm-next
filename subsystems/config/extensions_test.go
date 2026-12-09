package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestExtensionBundlePrecedenceAndOptOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// Extension bundle contributes a page, noun, verb, binding, route, setting, and theme.
	writeConfig(t, dir, "extensions/o-deploy/extension.json", `{
	  "name": "o-deploy",
	  "summary": "Deployment dashboards"
	}`)
	writeConfig(t, dir, "extensions/o-deploy/pages/deploy_board.json", `{
	  "id": "deploy_board",
	  "title": "Extension Deploy Board",
	  "description": "From extension bundle",
	  "regions": [{"id": "list", "kind": "list", "viewKey": "table", "source": {"from": "query", "kind": "deploy"}}]
	}`)
	writeConfig(t, dir, "extensions/o-deploy/nouns/deploy.json", `{
	  "kind": "deploy",
	  "title": "Deployment",
	  "plural": "Deployments",
	  "fields": [{"name": "release", "type": "string"}]
	}`)
	writeConfig(t, dir, "extensions/o-deploy/verbs.json", `[
	  {"id": "deploy.open", "composedOf": [{"verb": "route.open", "args": {"view": "deploy_board"}}]}
	]`)
	writeConfig(t, dir, "extensions/o-deploy/bindings.json", `[
	  {"nounKind": "app", "keys": ["g", "d"], "verb": "deploy.open", "hint": "deploy"}
	]`)

	cfg := loadConfig(t, dir)

	// Probed contribution layers beneath extension bundle dir, and user overrides win over both.
	probed := values.ConfigContribution{
		Name: "o-deploy",
		Records: map[string][]values.Map{
			"page": {
				{
					"id":          "deploy_board",
					"title":       "Probed Deploy Board",
					"description": "From probed binary",
					"regions":     []any{values.Map{"id": "list", "kind": "markdown", "viewKey": "markdown"}},
				},
				{
					"id":      "deploy_metrics",
					"title":   "Probed Metrics",
					"regions": []any{values.Map{"id": "body", "kind": "markdown", "viewKey": "markdown"}},
				},
			},
		},
	}
	if err := cfg.SetContributions([]values.ConfigContribution{probed}); err != nil {
		t.Fatalf("SetContributions: %v", err)
	}

	board, ok, err := cfg.Pages().PageConfig("deploy_board")
	if err != nil || !ok || board.Title != "Extension Deploy Board" {
		t.Fatalf("deploy_board = %+v (ok=%v err=%v), want bundle dir over probed", board, ok, err)
	}
	metrics, ok, err := cfg.Pages().PageConfig("deploy_metrics")
	if err != nil || !ok || metrics.Title != "Probed Metrics" {
		t.Fatalf("deploy_metrics = %+v (ok=%v err=%v), want probed page", metrics, ok, err)
	}

	// User edits the extension page through Record.Set: writes user override without touching extension file.
	rec, err := cfg.Load(values.Ref{Kind: "page", ID: "deploy_board"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Set("title", "User Deploy Board"); err != nil {
		t.Fatal(err)
	}
	if !cfg.HasOverride("page", "deploy_board") {
		t.Fatal("expected user override for page:deploy_board")
	}
	extRaw, err := os.ReadFile(filepath.Join(dir, "extensions", "o-deploy", "pages", "deploy_board.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(extRaw) == "" || string(extRaw) == "User Deploy Board" {
		t.Fatalf("extension file unexpectedly altered: %s", extRaw)
	}
	board, ok, err = cfg.Pages().PageConfig("deploy_board")
	if err != nil || !ok || board.Title != "User Deploy Board" || len(board.Regions) != 1 {
		t.Fatalf("overridden deploy_board = %+v (ok=%v err=%v)", board, ok, err)
	}

	// Removing the user override restores the extension page on reload.
	if err := os.Remove(filepath.Join(dir, "pages", "deploy_board.json")); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	board, ok, err = cfg.Pages().PageConfig("deploy_board")
	if err != nil || !ok || board.Title != "Extension Deploy Board" {
		t.Fatalf("restored deploy_board = %+v (ok=%v err=%v)", board, ok, err)
	}

	// Setting extensions.enabled=false disables both bundle dir and probed contributions live.
	enabledSetting, err := cfg.Load(values.Ref{Kind: "setting", ID: "extensions.enabled"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enabledSetting.Set("value", false); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := cfg.Pages().PageConfig("deploy_board"); ok {
		t.Error("deploy_board still loaded with extensions.enabled=false")
	}
	if _, ok, _ := cfg.Pages().PageConfig("deploy_metrics"); ok {
		t.Error("deploy_metrics still loaded with extensions.enabled=false")
	}

	// Re-enabling restores both immediately.
	enabledSetting, err = cfg.Load(values.Ref{Kind: "setting", ID: "extensions.enabled"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enabledSetting.Set("value", true); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := cfg.Pages().PageConfig("deploy_board"); !ok {
		t.Error("deploy_board did not reappear when extensions.enabled=true")
	}
	if _, ok, _ := cfg.Pages().PageConfig("deploy_metrics"); !ok {
		t.Error("deploy_metrics did not reappear when extensions.enabled=true")
	}

	// Verify in-memory config preserves overrides when SetContributions is called.
	memCfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	if err := memCfg.SetContributions([]values.ConfigContribution{probed}); err != nil {
		t.Fatal(err)
	}
	memPage, err := memCfg.Load(values.Ref{Kind: "page", ID: "deploy_metrics"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memPage.Set("title", "Custom Memory Metrics"); err != nil {
		t.Fatal(err)
	}
	if err := memCfg.SetContributions([]values.ConfigContribution{probed}); err != nil {
		t.Fatal(err)
	}
	gotMem, ok, err := memCfg.Pages().PageConfig("deploy_metrics")
	if err != nil || !ok || gotMem.Title != "Custom Memory Metrics" {
		t.Fatalf("in-memory override lost across SetContributions: %+v (%v)", gotMem, err)
	}
}
