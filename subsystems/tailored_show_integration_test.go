package subsystems_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTailoredShowAllTwelveCommonNounsAndOptOut(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)

	// Seed a rich, interconnected graph spanning all 12 common nouns.
	parentTask := mustCreate(t, p.Records(), "task", values.Map{
		"title":      "Platform architecture",
		"workStatus": "active",
		"priority":   "p1",
		"repo":       "ofam/mtm-next",
	})
	task := mustCreate(t, p.Records(), "task", values.Map{
		"title":           "Tailored Show overhaul",
		"parent":          parentTask.Ref(),
		"workStatus":      "active",
		"priority":        "p0",
		"agentStatus":     "working",
		"repo":            "ofam/mtm-next",
		"description":     "## Goals\n\nRender tailored hero bands, card-grids, and Mermaid graphs.",
		"defaultHarness":  "claude-fable",
		"defaultDir":      "/repo/mtm-next",
		"starStatus":      "starred",
		"forAgent":        true,
		"extraUndeclared": "kept visible by Law 1",
	})
	pane := mustCreate(t, p.Records(), "pane", values.Map{
		"title":      "fable-worker",
		"task":       task.Ref(),
		"cwd":        "/repo/mtm-next",
		"runStatus":  "running",
		"harness":    "claude-fable",
		"role":       "worker",
		"command":    "claude --model fable",
		"pid":        4242,
		"pinned":     true,
		"starStatus": "starred",
	})
	lane := mustCreate(t, p.Records(), "lane", values.Map{
		"title":      "Tailored Show lane",
		"task":       task.Ref(),
		"laneStatus": "review",
		"harness":    "claude-fable",
		"agentModel": "fable-5.2",
		"repo":       "ofam/mtm-next",
		"branch":     "feat/tailored-noun-show",
		"summary":    "Integrates W1/W2/W3 into Show, Edit, Settings, Verbs, and Bindings.",
		"starStatus": "starred",
	})
	if _, err := lane.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}
	doc := mustCreate(t, p.Records(), "document", values.Map{
		"title":      "Rich UI Design",
		"task":       task.Ref(),
		"filePath":   "docs/designs/rich-ui-forms-relations-show-design.html",
		"baseDir":    "/repo/mtm-next",
		"summary":    "Unified single-system rich UI architecture.",
		"body":       "# Rich UI\n\nZero hidden fields.",
		"starStatus": "starred",
	})
	note := mustCreate(t, p.Records(), "note", values.Map{
		"title":       "Show visual review",
		"task":        task.Ref(),
		"pane":        pane.Ref(),
		"authorKind":  "agent",
		"authorLabel": "Neon",
		"body":        "Verify every property stays focusable and editable.",
		"filePath":    "subsystems/ui/show_layouts.go",
	})
	question := mustCreate(t, p.Records(), "question", values.Map{
		"prompt":       "Keep Mermaid relation graph enabled by default?",
		"task":         task.Ref(),
		"pane":         pane.Ref(),
		"status":       "open",
		"questionKind": "decision",
		"details":      "Opt-out via show.relationsGraph=false.",
		"answer":       "Yes, default true.",
	})
	turn := mustCreate(t, p.Records(), "turn", values.Map{
		"title":      "Wave B implementation",
		"pane":       pane.Ref(),
		"task":       task.Ref(),
		"lane":       lane.Ref(),
		"turnStatus": "running",
		"harness":    "claude-fable",
		"agentModel": "fable-5.2",
		"sequence":   4,
		"summary":    "Wired declarative Show renderer and opt-out settings.",
		"prompt":     "Implement Wave B.",
		"response":   "All tests green.",
	})
	settingRec := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "cards.style"})
	contextRec := mustCreate(t, p.Records(), "context", values.Map{
		"title":       "Show design doc",
		"task":        task.Ref(),
		"pane":        pane.Ref(),
		"contextKind": "file",
		"source":      "agent",
		"value":       "docs/designs/rich-ui-forms-relations-show-design.html",
		"notes":       "Canonical architecture reference.",
		"official":    true,
		"occurrences": 3,
	})
	prRec := mustCreate(t, p.Records(), "pr", values.Map{
		"title":      "feat(ui): tailored noun Show and Mermaid graph",
		"state":      "open",
		"checks":     "passing",
		"number":     42,
		"owner":      "ofam",
		"repo":       "mtm-next",
		"author":     "agent",
		"headBranch": "feat/tailored-noun-show",
		"baseBranch": "main",
		"url":        "https://github.com/ofam/mtm-next/pull/42",
		"draft":      false,
	})
	if _, err := prRec.Relate("track", task.Ref()); err != nil {
		t.Fatal(err)
	}
	worktree := mustCreate(t, p.Records(), "worktree", values.Map{
		"path":   "/repo/mtm-next/.worktrees/tailored-noun-show",
		"branch": "feat/tailored-noun-show",
		"head":   "0d87bb8",
		"exists": true,
	})
	if _, err := worktree.Relate("track", lane.Ref()); err != nil {
		t.Fatal(err)
	}
	uiPage := mustCreate(t, p.Records(), "ui.page", values.Map{
		"title":    "Wave B Summary",
		"slug":     "wave-b-summary",
		"pageKind": "markdown",
		"pane":     pane.Ref(),
		"task":     task.Ref(),
		"summary":  "Executive summary of Wave B.",
		"markdown": "# Wave B\n\nComplete.",
		"pinned":   true,
	})

	cases := []struct {
		kind          string
		rec           values.Record
		expectIcon    string
		expectGraph   bool
		expectSection string
	}{
		{"task", task, "☐", true, "brief"},
		{"pane", pane, "▣", true, "runtime"},
		{"lane", lane, "≡", true, "summary"},
		{"document", doc, "▤", true, "content"},
		{"note", note, "✎", true, "body"},
		{"question", question, "?", true, "dialogue"},
		{"turn", turn, "◈", true, "transcript"},
		{"setting", settingRec, "⚙", false, "description"},
		{"context", contextRec, "↗", true, "notes"},
		{"pr", prRec, "⇅", true, "details"},
		{"worktree", worktree, "⌘", true, "git"},
		{"ui.page", uiPage, "¶", true, "content"},
	}

	layoutSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "show.layout"})

	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			// 1. Default tailored dossier Show: every property visible, focusable, monotonic keyboard order, and editable.
			mustSet(t, layoutSetting, "value", "dossier")
			page, err := p.UI().Open(tc.rec.Route("show"))
			if err != nil {
				t.Fatalf("open tailored dossier %s: %v", tc.kind, err)
			}
			screen := p.UI().Mount(page)
			node := detailsShowNode(t, p, screen)
			if node.Facts["layout"] != "dossier" {
				t.Fatalf("%s layout = %v, want dossier", tc.kind, node.Facts["layout"])
			}

			// Verify Hero band, noun icon, declared section, embedded relation graph, and zero omitted/duplicate fields.
			var seenFields []string
			seenSet := map[string]bool{}
			var sawHero, sawIcon, sawSection, sawGraph, sawDropdown, sawToggle bool
			var walk func(detailsNode)
			walk = func(n detailsNode) {
				if n.Facts["hero"] == true {
					sawHero = true
				}
				if strings.HasSuffix(n.ID, "/hero/icon") && strings.Contains(asString(n.Props["text"]), tc.expectIcon) {
					sawIcon = true
				}
				if strings.HasSuffix(n.ID, "/section/"+tc.expectSection) {
					sawSection = true
				}
				if n.Facts["embeddedRelationGraph"] == true {
					sawGraph = true
					if mermaid := asString(n.Props["mermaid"]); !strings.HasPrefix(mermaid, "flowchart LR") {
						t.Errorf("%s embedded graph missing Mermaid source: %q", tc.kind, mermaid)
					}
				}
				if name, ok := n.Facts["field"].(string); ok {
					if seenSet[name] {
						t.Errorf("%s duplicate property node %q", tc.kind, name)
					}
					seenSet[name] = true
					seenFields = append(seenFields, name)
					if n.Facts["dropdown"] == true {
						sawDropdown = true
					}
					if n.Facts["toggle"] == true {
						sawToggle = true
					}
				}
				for _, child := range n.Children {
					walk(child)
				}
			}
			walk(node)

			if !sawHero || !sawIcon || !sawSection {
				t.Fatalf("%s missing tailored elements: hero=%v icon(%s)=%v section(%s)=%v",
					tc.kind, sawHero, tc.expectIcon, sawIcon, tc.expectSection, sawSection)
			}
			if tc.expectGraph && !sawGraph {
				t.Fatalf("%s missing embedded Mermaid relation graph", tc.kind)
			}
			if tc.kind != "setting" && tc.kind != "worktree" && !sawToggle {
				t.Fatalf("%s missing toggle pills", tc.kind)
			}
			if tc.kind != "worktree" && !sawDropdown {
				t.Fatalf("%s missing dropdown cue on choice/ref property", tc.kind)
			}

			// Law 1: every single property on the record is present in tailored dossier Show.
			for _, f := range tc.rec.Fields() {
				if !seenSet[f.Name] {
					t.Errorf("%s omitted field %q in tailored dossier Show", tc.kind, f.Name)
				}
			}

			// Keyboard walk monotonically matches visual order top-to-bottom.
			var walked []string
			walkScreen := screen
			for range len(seenFields) {
				projected := detailsShowNode(t, p, walkScreen)
				ft := asString(projected.Props["focusTarget"])
				walked = append(walked, ft[strings.LastIndex(ft, "/")+1:])
				walkScreen = detailsKey(t, p, walkScreen, "down", "")
			}
			start := slices.Index(seenFields, walked[0])
			if start < 0 {
				t.Fatalf("%s starting field %q absent from visual %v", tc.kind, walked[0], seenFields)
			}
			wantWalk := append(slices.Clone(seenFields[start:]), seenFields[:start]...)
			if !slices.Equal(walked, wantWalk) {
				t.Fatalf("%s keyboard order %v != visual Show order %v", tc.kind, walked, wantWalk)
			}

			// Rendered frame paints cleanly without errors and shows expected cues.
			frame, err := p.Rendering().Paint(p.UI().Project(screen), values.RenderTarget{
				Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 60},
			})
			if err != nil {
				t.Fatalf("%s render failed: %v", tc.kind, err)
			}
			plain := frame.String()
			if !strings.Contains(plain, tc.expectIcon) {
				t.Errorf("%s rendered frame missing icon %q:\n%s", tc.kind, tc.expectIcon, plain)
			}
			if tc.kind != "worktree" && !strings.Contains(plain, "▾") {
				t.Errorf("%s rendered frame missing ▾ dropdown cue:\n%s", tc.kind, plain)
			}

			// Prove editing works directly on tailored dossier Show (toggle or text field).
			editFieldName := "starStatus"
			if tc.kind == "setting" {
				editFieldName = "description"
			}
			editScreen := detailsField(t, p, screen, editFieldName)
			editScreen = detailsKey(t, p, editScreen, "e", "")
			if editFieldName == "starStatus" {
				r, _ := editScreen.Top().Page().FocusedRegion()
				updated, _ := r.Selected()
				if updated.Field("starStatus").Value == tc.rec.Field("starStatus").Value {
					t.Errorf("%s starStatus did not toggle in dossier Show", tc.kind)
				}
			} else {
				r, _ := editScreen.Top().Page().FocusedRegion()
				if _, hasInput := r.Input(); !hasInput {
					t.Errorf("%s description did not open inline editor in dossier Show", tc.kind)
				}
			}

			// 2. Opt-out details layout: every property still rendered and editable.
			mustSet(t, layoutSetting, "value", "details")
			detPage, err := p.UI().Open(tc.rec.Route("show"))
			if err != nil {
				t.Fatalf("open details %s: %v", tc.kind, err)
			}
			detScreen := p.UI().Mount(detPage)
			detNode := detailsShowNode(t, p, detScreen)
			if detNode.Facts["layout"] != "details" {
				t.Fatalf("%s opt-out layout = %v, want details", tc.kind, detNode.Facts["layout"])
			}
			detSeen := map[string]bool{}
			var walkDet func(detailsNode)
			walkDet = func(n detailsNode) {
				if name, ok := n.Facts["field"].(string); ok {
					detSeen[name] = true
				}
				for _, child := range n.Children {
					walkDet(child)
				}
			}
			walkDet(detNode)
			for _, f := range tc.rec.Fields() {
				if !detSeen[f.Name] {
					t.Errorf("%s omitted field %q in opt-out details Show", tc.kind, f.Name)
				}
			}
		})
	}
}

func TestShowRelationsGraphOptOutAndDepth(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)

	root := mustCreate(t, p.Records(), "task", values.Map{"title": "Root Epic", "workStatus": "active"})
	child := mustCreate(t, p.Records(), "task", values.Map{"title": "Child Feature", "parent": root.Ref(), "workStatus": "active"})
	pane := mustCreate(t, p.Records(), "pane", values.Map{"title": "Feature Worker", "task": child.Ref(), "runStatus": "running"})
	if _, err := child.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}

	openAndCheck := func() (hasGraph bool, hasCompact bool, mermaid string) {
		t.Helper()
		page, err := p.UI().Open(child.Route("show"))
		if err != nil {
			t.Fatal(err)
		}
		node := detailsShowNode(t, p, p.UI().Mount(page))
		var walk func(detailsNode)
		walk = func(n detailsNode) {
			if n.Facts["embeddedRelationGraph"] == true {
				hasGraph = true
				mermaid = asString(n.Props["mermaid"])
			}
			if n.Facts["sectionKind"] == "relations-compact" {
				hasCompact = true
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(node)
		return hasGraph, hasCompact, mermaid
	}

	// Default show.relationsGraph=true embeds the Mermaid graph with linked records.
	hasGraph, hasCompact, mermaid := openAndCheck()
	if !hasGraph || hasCompact {
		t.Fatalf("default show.relationsGraph=true: hasGraph=%v hasCompact=%v", hasGraph, hasCompact)
	}
	if !strings.Contains(mermaid, "Root Epic") || !strings.Contains(mermaid, "Feature Worker") {
		t.Fatalf("embedded Mermaid graph missing linked records:\n%s", mermaid)
	}

	// Opt-out show.relationsGraph=false replaces the graph with compact relation chips.
	graphSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "show.relationsGraph"})
	mustSet(t, graphSetting, "value", false)
	hasGraph, hasCompact, _ = openAndCheck()
	if hasGraph {
		t.Fatal("show.relationsGraph=false still embedded relation-graph node")
	}
	if !hasCompact {
		t.Fatal("show.relationsGraph=false did not render compact relation chips fallback")
	}

	// Standalone relation_graph route works end-to-end and respects show.relationsDepth.
	mustSet(t, graphSetting, "value", true)
	depthSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "show.relationsDepth"})
	mustSet(t, depthSetting, "value", 3)
	rgPage, err := p.UI().Open(child.Route("relation_graph"))
	if err != nil {
		t.Fatalf("open relation_graph route: %v", err)
	}
	rgTree := p.UI().Project(p.UI().Mount(rgPage))
	foundDepth := false
	for _, n := range rgTree.Nodes() {
		if n.Facts["view"] == "relation-graph" && n.Facts["maxDepth"] == 3 {
			foundDepth = true
		}
	}
	if !foundDepth {
		t.Fatal("standalone relation_graph route did not respect show.relationsDepth=3")
	}
}

func TestSettingScopePalettesStructuredObjectEditorAndOptOut(t *testing.T) {
	t.Parallel()
	h := newConfigEditorHarness(t)
	ref := values.Ref{Kind: "setting", ID: "theme.scopePalettes"}
	h.selectRecord(ref)

	// Default buildEdit shows human summary cue instead of raw "{}".
	var valCue any
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if node.Kind == "form" && strings.HasSuffix(node.ID, "configs/editor/view") {
			valCue = node.Props["values"].(map[string]any)["value"]
			break
		}
	}
	if s, ok := valCue.(string); !ok || !strings.Contains(s, "(empty object) ▸") {
		t.Fatalf("empty object field cue = %#v, want '(empty object) ▸  (Enter to edit)'", valCue)
	}

	// 1. Pressing Enter opens object_editor modal; add a key natively with 'a' without raw JSON.
	h.edit("value")
	h.assertView("object_editor", 1)
	h.key("a")
	h.text("noun:task")
	h.key("enter")
	h.text("nord")
	h.key("enter")
	h.key("esc")
	h.assertView("configs", 0)
	h.assertSaved(ref, "value", values.Map{"noun:task": "nord"})

	// Verify updated summary cue shows "{1 key} ▸".
	for _, node := range h.proto.UI().Project(h.screen).Nodes() {
		if node.Kind == "form" && strings.HasSuffix(node.ID, "configs/editor/view") {
			valCue = node.Props["values"].(map[string]any)["value"]
			break
		}
	}
	if s, ok := valCue.(string); !ok || !strings.Contains(s, "{1 key} ▸") {
		t.Fatalf("1-key object field cue = %#v, want '{1 key} ▸  (Enter to edit)'", valCue)
	}

	// 2. Edit existing key natively via Enter inside object_editor.
	h.edit("value")
	h.assertView("object_editor", 1)
	h.key("enter")
	h.key("ctrl+u")
	h.text("dracula")
	h.key("enter")
	// 3. J raw JSON fallback inside object_editor also works.
	h.key("J")
	h.key("ctrl+u")
	h.text(`{"noun:task":"dracula","page:portal":"gruvbox"}`)
	h.key("enter")
	h.key("esc")
	h.assertView("configs", 0)
	h.assertSaved(ref, "value", values.Map{"noun:task": "dracula", "page:portal": "gruvbox"})

	// 4. Opt-out form.structuredJsonEditor=false falls back to direct raw TextInput.
	structuredSetting := mustLoad(t, h.proto.Config(), values.Ref{Kind: "setting", ID: "form.structuredJsonEditor"})
	mustSet(t, structuredSetting, "value", false)
	h.selectRecord(ref)
	h.editText("value", `{"noun:task":"tokyo-night"}`)
	h.assertView("configs", 0)
	h.assertSaved(ref, "value", values.Map{"noun:task": "tokyo-night"})
}

func TestCardsStyleTailoredAndOptOutsInCollections(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)

	mustCreate(t, p.Records(), "task", values.Map{
		"title":       "Tailored card integration",
		"workStatus":  "active",
		"priority":    "p1",
		"repo":        "ofam/mtm-next",
		"description": "Verifies cards.style=tailored and opt-outs to classic, compact, and editorial.",
		"starStatus":  "starred",
	})

	openRich := func() (values.Screen, string, string) {
		t.Helper()
		page, err := p.UI().Open(values.Route{View: "rich", Params: values.Map{"kind": "task"}})
		if err != nil {
			t.Fatal(err)
		}
		screen := p.UI().Mount(page)
		tree := p.UI().Project(screen)
		var cardStyle, cardKind string
		for _, n := range tree.Nodes() {
			if strings.HasSuffix(n.ID, "/cards/0") {
				cardKind = n.Kind
				if cs, ok := n.Facts["cardStyle"].(string); ok {
					cardStyle = cs
				}
			}
		}
		frame, err := p.Rendering().Paint(tree, values.RenderTarget{
			Surface: values.SurfaceText, Size: values.Size{Width: 110, Height: 24},
		})
		if err != nil {
			t.Fatal(err)
		}
		return screen, cardKind + ":" + cardStyle, frame.String()
	}

	// Default cards.style="tailored".
	_, shape, plain := openRich()
	if shape != "card:tailored" {
		t.Fatalf("default cards.style shape = %q, want card:tailored", shape)
	}
	for _, want := range []string{"☐ Task", "active", "p1", "Tailored card integration"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("tailored collection card missing %q:\n%s", want, plain)
		}
	}

	styleSetting := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "cards.style"})
	for _, tc := range []struct {
		style     string
		wantShape string
	}{
		{"compact", "text:"},
		{"editorial", "card:"},
		{"classic", "card:"},
	} {
		mustSet(t, styleSetting, "value", tc.style)
		_, gotShape, _ := openRich()
		if gotShape != tc.wantShape {
			t.Fatalf("cards.style=%q produced shape %q, want %q", tc.style, gotShape, tc.wantShape)
		}
	}

	// Verify all 5 new opt-out settings exist in Config defaults with expected values.
	wantDefaults := map[string]any{
		"form.structuredJsonEditor": true,
		"palette.structuredArgs":    true,
		"show.relationsGraph":       true,
		"show.relationsDepth":       2,
		"cards.style":               "classic", // last mutated above
	}
	for key, want := range wantDefaults {
		rec := mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: key})
		got := rec.Field("value").Value
		// JSON ints load as int or float64 depending on store path; normalize numeric comparison.
		if f, ok := got.(float64); ok {
			got = int(f)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("setting %s = %#v, want %#v", key, got, want)
		}
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

var _ *subsystems.Prototype
