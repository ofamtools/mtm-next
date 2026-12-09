package subsystems_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

func writeExtFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeMockExtBinary(t *testing.T, dir, name, script string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func seedDeployExtensionBundle(t *testing.T, cfgDir string) string {
	t.Helper()
	extDir := filepath.Join(cfgDir, "extensions", "o-deploy")
	writeExtFile(t, filepath.Join(extDir, "extension.json"), `{
  "name": "o-deploy",
  "summary": "Release and deployment dashboards",
  "version": "1.2.0",
  "capabilities": ["pages", "nouns", "verbs"],
  "commands": ["status", "promote"]
}`)
	writeExtFile(t, filepath.Join(extDir, "nouns", "deploy.json"), `{
  "kind": "deploy",
  "title": "Deployment",
  "plural": "Deployments",
  "icon": "▲",
  "summaryField": "release",
  "defaultColumns": ["release", "env", "status"],
  "fields": [
    {"name": "release", "type": "string", "label": "Release"},
    {"name": "env", "type": "string", "label": "Environment", "enum": ["staging", "prod"]},
    {"name": "status", "type": "string", "label": "Status", "enum": ["pending", "live"], "default": "pending"}
  ]
}`)
	boardPath := filepath.Join(extDir, "pages", "deploy_board.json")
	writeExtFile(t, boardPath, `{
  "id": "deploy_board",
  "title": "Deployments",
  "openWith": "deploy.open",
  "description": "Live releases contributed by o-deploy",
  "regions": [
    {
      "id": "deployments",
      "title": "Deployments",
      "kind": "list",
      "viewKey": "table",
      "source": {"from": "query", "kind": "deploy"}
    },
    {
      "id": "detail",
      "title": "Release Details",
      "kind": "detail",
      "viewKey": "show",
      "follows": "deployments"
    }
  ]
}`)
	writeExtFile(t, filepath.Join(extDir, "verbs.json"), `[
  {"id": "deploy.open", "description": "Open Deployments", "composedOf": [{"verb": "route.open", "args": {"view": "deploy_board"}}]}
]`)
	writeExtFile(t, filepath.Join(extDir, "bindings.json"), `[
  {"nounKind": "app", "keys": ["g", "d"], "verb": "deploy.open", "hint": "deployments"}
]`)
	return boardPath
}

func TestExtensionBundleDirContributesDeclarativePageAndNoun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seedDeployExtensionBundle(t, dir)

	proto, _ := openConfiguredPrototype(t, dir)

	// 1. Extension record is synced into the record store.
	extSet, err := proto.Records().Query(values.QuerySpec{Kind: "extension", Where: values.Map{"name": "o-deploy"}})
	if err != nil || extSet.Len() != 1 {
		t.Fatalf("extension query = %d (%v), want 1", extSet.Len(), err)
	}
	extRec, _ := extSet.First()
	if got := extRec.Field("runStatus").DisplayText(); got != extensions.StatusHealthy {
		t.Fatalf("o-deploy runStatus = %q, want healthy", got)
	}
	if got := extRec.Field("version").DisplayText(); got != "1.2.0" {
		t.Fatalf("o-deploy version = %q, want 1.2.0", got)
	}

	// 2. Contributed noun schema works in records and Explorer.
	deploy, err := proto.Records().Create("deploy", values.Map{"release": "v2.4.0", "env": "prod"})
	if err != nil {
		t.Fatalf("create extension noun record: %v", err)
	}
	if got := deploy.Field("status").DisplayText(); got != "pending" {
		t.Fatalf("deploy default status = %q, want pending", got)
	}

	origin := mountPickerOrigin(t, proto)
	explorer := commandCollection(t, proto, origin, "app.openExplorer", nil)
	if !slices.ContainsFunc(collectionRegion(t, explorer).Nav().Items().Items(), func(rec values.Record) bool {
		return rec.NamedKind() == "deploy"
	}) {
		t.Fatal("Explorer missing extension-contributed noun deploy")
	}

	// 3. Extension page appears in g p Page Picker with its real shortcut badge.
	picker := listKeys(t, proto, origin, "g", "p")
	assertRouteLayer(t, picker, "page_picker", 1)
	if !slices.ContainsFunc(collectionRegion(t, picker).Nav().VisibleItems().Items(), func(r values.Record) bool {
		return r.Ref() == (values.Ref{Kind: "page", ID: "deploy_board"})
	}) {
		t.Fatal("g p Page Picker missing page:deploy_board")
	}
	filtered := listKeys(t, proto, picker, "/")
	filtered = prototypeKey(t, proto, filtered, "paste", "deploy_board")
	pickerTable := tableNode(t, proto, filtered, collectionRegion(t, filtered).ID())
	refs, _ := pickerTable.props["rowRefs"].([]string)
	rows := collectionTableRows(t, pickerTable)
	idx := slices.Index(refs, "page:deploy_board")
	if idx < 0 {
		t.Fatalf("filtered Page Picker missing page:deploy_board in %v", refs)
	}
	if len(rows[idx].Cells) < 3 || rows[idx].Cells[2] != "g d" {
		t.Fatalf("page:deploy_board picker row = %v, want shortcut badge g d", rows[idx].Cells)
	}

	// 4. Opening via route.open and via extension's g d shortcut renders in TUI.
	opened := listKeys(t, proto, origin, "g", "d")
	assertRouteLayer(t, opened, "deploy_board", 0)
	if len(opened.Top().Page().Regions()) != 2 {
		t.Fatalf("deploy_board regions = %d, want 2", len(opened.Top().Page().Regions()))
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 36}}
	frame, err := proto.Rendering().Paint(proto.UI().Project(opened), target)
	if err != nil {
		t.Fatalf("paint deploy_board: %v", err)
	}
	rendered := frame.String()
	if !strings.Contains(rendered, "Deployments") || !strings.Contains(rendered, "v2.4.0") {
		t.Fatalf("rendered deploy_board missing expected content:\n%s", rendered)
	}

	// 5. Extension page is an ordinary config record inspectable in Configs.
	mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "deploy_board"})
}

func TestProbedExtensionBinaryContributesInlineAndExternalPages(t *testing.T) {
	t.Parallel()
	cfgDir := t.TempDir()
	binDir := t.TempDir()

	writeExtFile(t, filepath.Join(binDir, "share", "pages", "metrics_notes.json"), `{
  "id": "metrics_notes",
  "title": "Metrics Notes",
  "description": "External page from pagesDir",
  "regions": [
    {"id": "notes", "title": "Notes", "kind": "list", "viewKey": "table", "source": {"from": "query", "kind": "note"}}
  ]
}`)

	writeMockExtBinary(t, binDir, "o-metrics", `
case "$1" in
  --version) echo "1.4.0" ;;
  capabilities)
    cat <<'EOF'
{
  "name": "o-metrics",
  "summary": "Service latency and SLO panels",
  "version": "1.4.0",
  "capabilities": ["pages", "verbs"],
  "commands": ["snapshot", "tail"],
  "pagesDir": "share/pages",
  "pages": [
    {
      "id": "metrics_board",
      "title": "Metrics Board",
      "description": "Inline multi-region cards page from o-metrics",
      "regions": [
        {"id": "tasks", "title": "Tasks", "kind": "list", "viewKey": "cards", "source": {"from": "query", "kind": "task"}},
        {"id": "inspect", "title": "Details", "kind": "detail", "viewKey": "show", "follows": "tasks"}
      ]
    }
  ],
  "verbs": [
    {"id": "metrics.open", "description": "Open Metrics Board", "composedOf": [{"verb": "route.open", "args": {"view": "metrics_board"}}]}
  ],
  "bindings": [
    {"nounKind": "app", "keys": ["g", "m"], "verb": "metrics.open", "hint": "metrics"}
  ]
}
EOF
    ;;
esac
`)

	writeMockExtBinary(t, binDir, "o-hung", `sleep 30`)

	store := openTestStore(t, "mtm.db")
	cfg, err := config.New(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewConfiguredPrototype(store, nil, cfg, subsystems.WithExtensionOptions(extensions.Options{
		Tools:        []string{"o-metrics", "o-hung", "o-missing"},
		SearchDirs:   []string{binDir},
		DisablePATH:  true,
		ProbeTimeout: 500 * time.Millisecond,
	}))
	seedPrototypeGraph(t, proto)

	// Headless default does not probe external binaries until DiscoverExtensions or extension.refresh runs.
	if _, ok, _ := proto.Config().Pages().PageConfig("metrics_board"); ok {
		t.Fatal("metrics_board should not be probed before DiscoverExtensions when extensions.probeTools=false")
	}

	results, err := proto.DiscoverExtensions(context.Background())
	if err != nil {
		t.Fatalf("DiscoverExtensions: %v", err)
	}
	var sawMetrics, sawHung bool
	for _, r := range results {
		switch r.Name {
		case "o-metrics":
			sawMetrics = r.Status == extensions.StatusHealthy && r.Version == "1.4.0"
		case "o-hung":
			sawHung = r.Status == extensions.StatusOffline && r.Err != nil
		}
	}
	if !sawMetrics || !sawHung {
		t.Fatalf("unexpected discovery results: %+v", results)
	}

	// Verify synced extension record in data.Store.
	extSet, err := proto.Records().Query(values.QuerySpec{Kind: "extension", Where: values.Map{"name": "o-metrics"}})
	if err != nil || extSet.Len() != 1 {
		t.Fatalf("o-metrics extension record query = %d (%v)", extSet.Len(), err)
	}
	extRec, _ := extSet.First()
	if got := extRec.Field("summary").DisplayText(); got != "Service latency and SLO panels" {
		t.Fatalf("o-metrics summary = %q", got)
	}

	// Both inline page and pagesDir page appear in g p Page Picker and open via route.open.
	origin := mountPickerOrigin(t, proto)
	picker := listKeys(t, proto, origin, "g", "p")
	pickerRows := collectionRegion(t, picker).Nav().VisibleItems().Items()
	for _, id := range []string{"metrics_board", "metrics_notes"} {
		if !slices.ContainsFunc(pickerRows, func(r values.Record) bool {
			return r.Ref() == (values.Ref{Kind: "page", ID: id})
		}) {
			t.Errorf("Page Picker missing probed extension page:%s", id)
		}
	}

	// Open metrics_board via route.open command event and verify rendered TUI output.
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 36}}
	opened, frame, _, err := proto.Step(origin, values.CommandEvent{
		Command: values.Command{Verb: "route.open", Args: values.Args{"view": "metrics_board"}},
	}, target)
	if err != nil {
		t.Fatalf("route.open metrics_board: %v", err)
	}
	assertRouteLayer(t, opened, "metrics_board", 0)
	if !strings.Contains(frame.String(), "Metrics Board") {
		t.Fatalf("rendered metrics_board missing title:\n%s", frame.String())
	}

	// Verify extension.refresh verb runs cleanly through the action loop.
	refreshed, _, _, err := proto.Step(opened, values.CommandEvent{
		Command: values.Command{Verb: "extension.refresh"},
	}, target)
	if err != nil {
		t.Fatalf("extension.refresh: %v", err)
	}
	if !slices.ContainsFunc(refreshed.Notifications(), func(n values.Toast) bool {
		return strings.Contains(n.Message, "Extensions refreshed")
	}) {
		t.Fatalf("expected refresh toast, got %+v", refreshed.Notifications())
	}
}

func TestUserOverrideBeatsExtensionPageWithoutMutatingExtension(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	extBoardPath := seedDeployExtensionBundle(t, dir)
	origBytes, err := os.ReadFile(extBoardPath)
	if err != nil {
		t.Fatal(err)
	}

	proto, _ := openConfiguredPrototype(t, dir)

	// User edits the extension page through the universal Config Record.Set pipeline.
	pageRec := mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "deploy_board"})
	mustSet(t, pageRec, "title", "Custom Deploy View")

	page, err := proto.UI().Open(values.Route{View: "deploy_board"})
	if err != nil {
		t.Fatalf("open overridden deploy_board: %v", err)
	}
	if page.Title() != "Custom Deploy View" || len(page.Regions()) != 2 {
		t.Fatalf("overridden page = %q with %d regions", page.Title(), len(page.Regions()))
	}

	// Extension file on disk must remain byte-for-byte unchanged.
	afterBytes, err := os.ReadFile(extBoardPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterBytes) != string(origBytes) {
		t.Fatalf("user edit mutated extension bundle file")
	}

	// User override file lives in <configDir>/pages/deploy_board.json; deleting it restores extension default.
	overridePath := filepath.Join(dir, "pages", "deploy_board.json")
	if err := os.Remove(overridePath); err != nil {
		t.Fatalf("remove user override %s: %v", overridePath, err)
	}
	if err := proto.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	restored, err := proto.UI().Open(values.Route{View: "deploy_board"})
	if err != nil || restored.Title() != "Deployments" {
		t.Fatalf("restored page = %q (%v), want Deployments", restored.Title(), err)
	}
}

func TestExtensionsEnabledOptOutHidesAndRestoresExtensionPages(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seedDeployExtensionBundle(t, dir)
	proto, _ := openConfiguredPrototype(t, dir)

	if _, err := proto.UI().Open(values.Route{View: "deploy_board"}); err != nil {
		t.Fatalf("expected deploy_board open when extensions.enabled=true: %v", err)
	}

	// Disable extensions via the universal setting record.
	setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "extensions.enabled"})
	mustSet(t, setting, "value", false)

	if _, err := proto.UI().Open(values.Route{View: "deploy_board"}); err == nil {
		t.Fatal("deploy_board opened while extensions.enabled=false")
	}
	if slices.Contains(boundKeys(proto.Catalog().ForNoun("app").Bindings("normal")), "g d->deploy.open") {
		t.Fatal("extension binding g d remained bound after extensions.enabled=false")
	}

	// Re-enable extensions and confirm page and keybinding return live.
	setting = mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "extensions.enabled"})
	mustSet(t, setting, "value", true)

	if _, err := proto.UI().Open(values.Route{View: "deploy_board"}); err != nil {
		t.Fatalf("deploy_board did not recover after re-enabling: %v", err)
	}
	if !slices.Contains(boundKeys(proto.Catalog().ForNoun("app").Bindings("normal")), "g d->deploy.open") {
		t.Fatal("extension binding g d did not rebind after extensions.enabled=true")
	}
}
