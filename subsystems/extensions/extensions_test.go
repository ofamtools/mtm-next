package extensions_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeExec(t *testing.T, dir, name, script string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadBundlesDirReadsManifestAndConfigFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	extDir := filepath.Join(root, "o-deploy")
	writeFile(t, filepath.Join(extDir, "extension.json"), `{
	  "name": "o-deploy",
	  "summary": "Deployment dashboards",
	  "version": "1.2.3",
	  "capabilities": ["pages", "nouns"],
	  "commands": ["status", "promote"],
	  "pages": [{"id": "deploy_inline", "title": "Inline Deploy", "regions": [{"kind": "markdown", "viewKey": "markdown"}]}]
	}`)
	writeFile(t, filepath.Join(extDir, "pages", "deploy_board.json"), `{
	  "title": "Deploy Board",
	  "regions": [{"id": "list", "kind": "list", "viewKey": "table", "source": {"from": "query", "kind": "deploy"}}]
	}`)
	writeFile(t, filepath.Join(extDir, "nouns", "deploy.json"), `{
	  "title": "Deployment",
	  "plural": "Deployments",
	  "summaryField": "release",
	  "fields": [{"name": "release", "type": "string"}]
	}`)
	writeFile(t, filepath.Join(extDir, "verbs.json"), `[{"id": "deploy.open", "composedOf": [{"verb": "route.open", "args": {"view": "deploy_board"}}]}]`)
	writeFile(t, filepath.Join(extDir, "bindings.json"), `[{"nounKind": "app", "keys": ["g", "d"], "verb": "deploy.open"}]`)
	writeFile(t, filepath.Join(extDir, "routes.json"), `[{"path": "deploy/show", "subjectKind": "deploy", "pageTemplate": "deploy_board", "isDefault": true}]`)
	writeFile(t, filepath.Join(extDir, "settings.json"), `[{"key": "deploy.env", "value": "prod"}]`)
	writeFile(t, filepath.Join(extDir, "themes.json"), `[{"name": "deploy_dark", "mode": "dark"}]`)

	bundles, err := extensions.LoadBundlesDir(root)
	if err != nil {
		t.Fatalf("LoadBundlesDir: %v", err)
	}
	if len(bundles) != 1 {
		t.Fatalf("got %d bundles, want 1", len(bundles))
	}
	b := bundles[0]
	if b.Name != "o-deploy" || b.Version != "1.2.3" || b.Summary != "Deployment dashboards" {
		t.Fatalf("bundle metadata = %+v", b)
	}
	recs := b.Contribution.Records
	if len(recs["page"]) != 2 {
		t.Fatalf("pages = %d, want 2: %+v", len(recs["page"]), recs["page"])
	}
	if recs["page"][0]["id"] != "deploy_board" || recs["page"][1]["id"] != "deploy_inline" {
		t.Errorf("page ids = %v, %v", recs["page"][0]["id"], recs["page"][1]["id"])
	}
	if len(recs["noun"]) != 1 || recs["noun"][0]["kind"] != "deploy" {
		t.Errorf("nouns = %+v", recs["noun"])
	}
	for _, kind := range []string{"verb", "binding", "route", "setting", "theme"} {
		if len(recs[kind]) != 1 {
			t.Errorf("%s count = %d, want 1", kind, len(recs[kind]))
		}
	}
}

func TestDiscoverProbesInlineAndPagesDirAndHandlesTimeouts(t *testing.T) {
	t.Parallel()
	binDir := t.TempDir()
	pagesDir := filepath.Join(binDir, "share", "pages")
	writeFile(t, filepath.Join(pagesDir, "metrics_external.json"), `{
	  "id": "metrics_external",
	  "title": "External Metrics",
	  "regions": [{"id": "body", "kind": "markdown", "viewKey": "markdown"}]
	}`)

	writeExec(t, binDir, "o-metrics", `
case "$1" in
  --version) echo "0.4.0" ;;
  capabilities)
    cat <<'EOF'
{
  "name": "o-metrics",
  "summary": "Latency and SLO dashboards",
  "version": "0.4.1",
  "capabilities": ["pages", "verbs"],
  "commands": ["snapshot"],
  "pagesDir": "share/pages",
  "pages": [
    {"id": "metrics_inline", "title": "Inline Metrics", "regions": [{"id": "main", "kind": "markdown", "viewKey": "markdown"}]}
  ],
  "verbs": [
    {"id": "metrics.open", "composedOf": [{"verb": "route.open", "args": {"view": "metrics_inline"}}]}
  ]
}
EOF
    ;;
esac
`)

	writeExec(t, binDir, "o-stuck", `sleep 30`)

	mem := newMemoryStore()
	mgr := extensions.New(extensions.Options{
		Tools:        []string{"o-metrics", "o-stuck", "o-missing"},
		SearchDirs:   []string{binDir},
		DisablePATH:  true,
		ProbeTimeout: 1500 * time.Millisecond,
	}, mem, mem, mem)

	results, err := mgr.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover error = %v", err)
	}
	byName := map[string]extensions.Result{}
	for _, r := range results {
		byName[r.Name] = r
	}

	m := byName["o-metrics"]
	if m.Status != extensions.StatusHealthy || m.Version != "0.4.1" || m.Summary != "Latency and SLO dashboards" {
		t.Fatalf("o-metrics = %+v", m)
	}
	if len(m.Contribution.Records["page"]) != 2 {
		t.Fatalf("o-metrics pages = %+v, want 2", m.Contribution.Records["page"])
	}
	if m.Record == nil || !m.Changed {
		t.Fatalf("expected created extension record for o-metrics, got %+v", m)
	}

	stuck := byName["o-stuck"]
	if stuck.Status != extensions.StatusOffline || stuck.Err == nil || !strings.Contains(stuck.Err.Error(), "no answer") {
		t.Fatalf("o-stuck = %+v, want offline timeout", stuck)
	}

	missing := byName["o-missing"]
	if missing.Status != extensions.StatusOffline || missing.Record != nil {
		t.Fatalf("o-missing should stay offline with no record, got %+v", missing)
	}

	// Second Discover with no changes is idempotent (Changed == false).
	again, err := mgr.Discover(context.Background())
	if err != nil {
		t.Fatalf("second Discover: %v", err)
	}
	for _, r := range again {
		if r.Name == "o-metrics" && r.Changed {
			t.Fatalf("second Discover unnecessarily patched unchanged extension record")
		}
	}
	if len(mgr.ProbedContributions()) != 1 {
		t.Fatalf("ProbedContributions len = %d, want 1", len(mgr.ProbedContributions()))
	}
}

type memoryStore struct {
	next int
	recs map[values.Ref]values.Map
}

func newMemoryStore() *memoryStore {
	return &memoryStore{recs: map[values.Ref]values.Map{}}
}

func (m *memoryStore) Load(ref values.Ref) (values.Record, error) {
	raw, ok := m.recs[ref]
	if !ok {
		return values.Record{}, fmt.Errorf("not found: %s", ref)
	}
	return values.NewRecord(ref, values.Schema{Kind: ref.Kind}, values.CopyJSONMap(raw), m, m), nil
}

func (m *memoryStore) Query(spec values.QuerySpec) (values.RecordSet, error) {
	var out []values.Record
	for ref, raw := range m.recs {
		if spec.Kind != "" && ref.Kind != spec.Kind {
			continue
		}
		out = append(out, values.NewRecord(ref, values.Schema{Kind: ref.Kind}, values.CopyJSONMap(raw), m, m))
	}
	slices.SortFunc(out, func(a, b values.Record) int { return strings.Compare(a.Ref().ID, b.Ref().ID) })
	return values.NewRecordSet(out, m), nil
}

func (m *memoryStore) Related(values.Ref, string) ([]values.Record, error) { return nil, nil }
func (m *memoryStore) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}
func (m *memoryStore) Rev() int64 { return int64(m.next) }

func (m *memoryStore) Create(kind string, fields values.Map) (values.Record, error) {
	m.next++
	ref := values.Ref{Kind: kind, ID: fmt.Sprintf("%s-%d", kind, m.next)}
	m.recs[ref] = values.CopyJSONMap(fields)
	return m.Load(ref)
}

func (m *memoryStore) Patch(ref values.Ref, fields values.Map) (values.SaveResult, error) {
	cur := values.CopyJSONMap(m.recs[ref])
	for k, v := range fields {
		cur[k] = v
	}
	m.recs[ref] = cur
	m.next++
	rec, _ := m.Load(ref)
	return values.NewSaveResult(rec, int64(m.next), nil), nil
}

func (m *memoryStore) Relate(string, values.Ref, values.Ref) (values.SaveResult, error) {
	return values.SaveResult{}, nil
}
func (m *memoryStore) Unrelate(string, values.Ref, values.Ref) (values.SaveResult, error) {
	return values.SaveResult{}, nil
}
func (m *memoryStore) Archive(values.Ref) (values.SaveResult, error) { return values.SaveResult{}, nil }
func (m *memoryStore) Restore(values.Ref) (values.SaveResult, error) { return values.SaveResult{}, nil }
