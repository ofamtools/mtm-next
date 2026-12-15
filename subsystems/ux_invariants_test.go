package subsystems

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

var (
	uxGateANSIStripRe    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	uxGateChoiceIDLeakRe = regexp.MustCompile(`\bchoice:\d+\b`)
	uxGateMoreOverflowRe = regexp.MustCompile(`\+\d+\s+more\b`)
)

func newUXGateProto(t *testing.T) *Prototype {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "ux_gates.db"))
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewPrototype(store, nil)
}

func uxGateSetSetting(t *testing.T, p *Prototype, key string, value any) {
	t.Helper()
	rec, err := p.Config().Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		t.Fatalf("load setting %q: %v", key, err)
	}
	if _, err := rec.Set("value", value); err != nil {
		t.Fatalf("set setting %q = %v: %v", key, value, err)
	}
}

func uxGateSplitRatio(t *testing.T, p *Prototype, view string) float64 {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: view})
	if err != nil {
		t.Fatalf("open %q: %v", view, err)
	}
	screen := p.UI().Mount(page)
	tree := p.UI().Project(screen)
	for _, node := range tree.Nodes() {
		if node.ID == "z0/regions" && node.Kind == "split" {
			return node.Ratio
		}
	}
	t.Fatalf("page %q did not project a root split node z0/regions", view)
	return 0
}

// TestUXGate_ZeroChoiceIDLeakInViewActions opens a page with node actions,
// runs stepNodeActions, and verifies zero synthetic "choice:0"/"choice:1" IDs
// leak into the View actions picker rows or rendered output.
func TestUXGate_ZeroChoiceIDLeakInViewActions(t *testing.T) {
	p := newUXGateProto(t)

	page, err := p.UI().Open(values.Route{
		View:   "pipeline_workspace",
		Params: values.Map{"screen": "runs"},
	})
	if err != nil {
		t.Fatalf("open pipeline_workspace: %v", err)
	}
	screen := p.UI().Mount(page)
	tree := p.UI().Project(screen)

	nodeID := tree.FocusID()
	if len(tree.ActionsAt(nodeID)) < 2 {
		nodeID = tree.Root().ID
	}
	actions := tree.ActionsAt(nodeID)
	if len(actions) < 2 {
		t.Fatalf("expected >= 2 node actions on pipeline_workspace, got %d", len(actions))
	}

	next := p.stepNodeActions(values.NewRunState(screen, nil), values.Args{"node": nodeID})
	if next.Err() != nil {
		t.Fatalf("stepNodeActions failed: %v", next.Err())
	}
	if len(next.Screen().Layers()) <= len(screen.Layers()) {
		t.Fatalf("stepNodeActions did not push the View actions picker modal (layers %d -> %d)", len(screen.Layers()), len(next.Screen().Layers()))
	}

	pickerRegion, ok := next.Screen().Top().Page().FocusedRegion()
	if !ok {
		t.Fatalf("View actions modal has no focused region")
	}
	items := pickerRegion.Nav().Items().Items()
	if len(items) < 2 {
		t.Fatalf("View actions picker has %d rows, want >= 2", len(items))
	}
	for i, row := range items {
		desc := row.Field("description").DisplayText()
		if uxGateChoiceIDLeakRe.MatchString(desc) {
			t.Errorf("picker row %d (%q) leaked synthetic choice ID in description: %q", i, row.Title(), desc)
		}
	}

	frame, err := p.Rendering().Paint(p.UI().Project(next.Screen()), values.RenderTarget{
		Surface: values.SurfaceText,
		Size:    values.Size{Width: 120, Height: 30},
	})
	if err != nil {
		t.Fatalf("paint View actions picker: %v", err)
	}
	rendered := uxGateANSIStripRe.ReplaceAllString(frame.String(), "")
	if match := uxGateChoiceIDLeakRe.FindString(rendered); match != "" {
		t.Errorf("View actions picker rendered synthetic choice ID %q:\n%s", match, rendered)
	}
}

// TestUXGate_NoGiantInlineEnumWallOnShow opens Show on a pipeline record whose
// recordKind enum has ~110 noun kinds and verifies Kind renders cleanly in a
// single-line dropdown ("▾ pipeline") instead of a multi-line wall of radio
// dots ("○") with overflow counters ("+48 more").
func TestUXGate_NoGiantInlineEnumWallOnShow(t *testing.T) {
	p := newUXGateProto(t)

	rec, err := p.Records().Create("pipeline", values.Map{
		"title": "Release Delivery Pipeline",
		"slug":  "release-delivery",
	})
	if err != nil {
		t.Fatalf("create pipeline record: %v", err)
	}
	ref := rec.Ref()
	page, err := p.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatalf("open show for pipeline: %v", err)
	}
	screen := p.UI().Mount(page)
	tree := p.UI().Project(screen)

	var kindRowID string
	var kindRowHeight int
	var kindRowTexts []string
	for _, node := range tree.Nodes() {
		if field, _ := node.Facts["field"].(string); field == "recordKind" {
			kindRowID = node.ID
			kindRowHeight = node.Box.FixedH
			break
		}
	}
	if kindRowID == "" {
		t.Fatalf("Show view for pipeline record did not project a recordKind property row")
	}
	if kindRowHeight > 1 {
		t.Errorf("recordKind row FixedH = %d, want 1 (compact single-line dropdown, never a multi-line enum wall)", kindRowHeight)
	}

	for _, node := range tree.Nodes() {
		if node.ID == kindRowID || strings.HasPrefix(node.ID, kindRowID+"/") {
			if txt, ok := node.Props["text"].(string); ok && txt != "" {
				kindRowTexts = append(kindRowTexts, txt)
			}
		}
	}
	combined := strings.Join(kindRowTexts, " ")
	if !strings.Contains(combined, "▾") || !strings.Contains(combined, "pipeline") {
		t.Errorf("recordKind row text = %q, want compact dropdown containing %q and %q", combined, "▾", "pipeline")
	}
	if strings.Contains(combined, "○") {
		t.Errorf("recordKind row rendered inline radio dots %q:\n%s", "○", combined)
	}
	if match := uxGateMoreOverflowRe.FindString(combined); match != "" {
		t.Errorf("recordKind row rendered multi-line overflow wall %q:\n%s", match, combined)
	}

	frame, err := p.Rendering().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceText,
		Size:    values.Size{Width: 100, Height: 44},
	})
	if err != nil {
		t.Fatalf("paint Show view: %v", err)
	}
	rendered := uxGateANSIStripRe.ReplaceAllString(frame.String(), "")
	if match := uxGateMoreOverflowRe.FindString(rendered); match != "" {
		t.Errorf("Show frame rendered giant inline enum overflow wall (%q):\n%s", match, rendered)
	}
}

// TestUXGate_AllStandalonePagesOpenWithoutRecordError verifies every embedded
// non-classic_ page that declares CanOpenStandalone() == true opens cleanly
// without "needs a record" errors.
func TestUXGate_AllStandalonePagesOpenWithoutRecordError(t *testing.T) {
	p := newUXGateProto(t)
	verbs := knownWorkspaceVerbs(p)

	entries, err := fs.ReadDir(ui.PageFiles(), ".")
	if err != nil {
		t.Fatalf("read embedded pages: %v", err)
	}

	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	checked := 0
	for _, name := range names {
		raw, err := fs.ReadFile(ui.PageFiles(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var cfg values.PageConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatalf("unmarshal %s: %v", name, err)
		}
		if strings.HasPrefix(cfg.ID, "classic_") || !cfg.CanOpenStandalone() {
			continue
		}

		// Pages that declare openWith specifically to prepare a subject record
		// (e.g. paint, skill_runner, terminal) enter through their openWith verb.
		if cfg.OpenWith != "" && uxGateHasUnfollowedRecordRegion(cfg) {
			if !verbs[cfg.OpenWith] {
				t.Errorf("standalone page %q relies on unregistered openWith verb %q", cfg.ID, cfg.OpenWith)
			}
			checked++
			continue
		}

		_, openErr := p.UI().Open(values.Route{View: cfg.ID})
		if openErr != nil {
			if strings.Contains(openErr.Error(), "unknown collection projection") {
				continue
			}
			if strings.Contains(openErr.Error(), "needs a record") {
				t.Errorf("standalone page %q failed with record error: %v", cfg.ID, openErr)
			} else {
				t.Errorf("standalone page %q failed UI().Open: %v", cfg.ID, openErr)
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("expected embedded standalone pages to check, got 0")
	}
}

func uxGateHasUnfollowedRecordRegion(cfg values.PageConfig) bool {
	route := cfg.ApplyRouteDefaults(values.Route{})
	for _, rc := range cfg.Regions {
		if rc.Follows == "" && rc.Source.ForRoute(route).From == values.SourceRecord {
			return true
		}
	}
	return false
}

// TestUXGate_SplitRatioNeverHijacksNavPages verifies that 2-pane Live-Nav pages
// (pipelines and panes) keep their left nav rail width <= 40% even when
// index.listWidth is configured to 55.
func TestUXGate_SplitRatioNeverHijacksNavPages(t *testing.T) {
	p := newUXGateProto(t)
	uxGateSetSetting(t, p, "index.listWidth", 55)

	for _, view := range []string{"pipelines", "panes"} {
		ratio := uxGateSplitRatio(t, p, view)
		if ratio <= 0 || ratio > 0.40 {
			t.Errorf("page %q left nav split ratio = %.2f with index.listWidth=55, want in (0, 0.40]", view, ratio)
		}
	}
}

// TestUXGate_PipelineScreenRecordRowsSupportRecordSet verifies that record-backed
// rows on Pipelines screens carry their real underlying Ref (never fake
// pipeline.screen:* refs) and execute record.set cleanly without "unavailable".
func TestUXGate_PipelineScreenRecordRowsSupportRecordSet(t *testing.T) {
	p := newUXGateProto(t)
	steps := p.globalSteps()
	rs := values.NewRunState(values.Screen{}, nil)
	if next := steps["pipeline.presets.seed"](rs, values.Args{}); next.Err() != nil {
		t.Fatalf("seed presets: %v", next.Err())
	}
	if _, err := p.Records().Create("concept", values.Map{"title": "New pipeline idea", "conceptStatus": "idea"}); err != nil {
		t.Fatalf("create concept: %v", err)
	}
	for _, tc := range []struct {
		screen   string
		wantKind string
	}{
		{"kits", "pipeline.config"},
		{"ideas", "concept"},
		{"pipelines", "pipeline"},
		{"phases", "pipeline.phase"},
		{"agents", "agent.profile"},
		{"contexts", "context.preset"},
	} {
		set, err := p.projectPipelineScreen(values.Route{Params: values.Map{"screen": tc.screen}}, values.Record{})
		if err != nil {
			t.Fatalf("screen %q error: %v", tc.screen, err)
		}
		var found values.Record
		for _, rec := range set.Items() {
			if rec.Kind() == tc.wantKind {
				found = rec
				break
			}
		}
		if found.Ref().IsZero() {
			t.Fatalf("screen %q had no row backed by real %q Ref", tc.screen, tc.wantKind)
		}
		next := p.stepRecordSet(rs, values.Args{"record": found, "field": "starStatus", "value": "starred"})
		if next.Err() != nil {
			t.Fatalf("screen %q record.set on %s failed: %v", tc.screen, found.Ref(), next.Err())
		}
		reloaded, err := p.reader.Load(found.Ref())
		if err != nil {
			t.Fatalf("reload %s: %v", found.Ref(), err)
		}
		if got := reloaded.Field("starStatus").DisplayText(); got != "starred" {
			t.Fatalf("screen %q %s starStatus = %q, want starred", tc.screen, found.Ref(), got)
		}
	}
}
