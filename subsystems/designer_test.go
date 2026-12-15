package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func designText(t *testing.T, p *subsystems.Prototype, s values.Screen) string {
	t.Helper()
	f, err := p.Rendering().Paint(p.UI().Project(s), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 138, Height: 36}})
	if err != nil {
		t.Fatal(err)
	}
	return f.String()
}

func TestDesignerKeyboardSaveReload(t *testing.T) {
	dir := t.TempDir()
	p, _ := openConfiguredPrototype(t, dir)
	s := pickPrototypePage(t, p, mountPickerOrigin(t, p), "designer")
	if got := designText(t, p, s); !strings.Contains(got, "Auth token refresh") {
		t.Fatal(got)
	}
	// Switch to Templates tab (4), select record.title, edit root, verify live preview updates, and save with ctrl+s.
	s = listKeys(t, p, s, "4")
	s = commandCollection(t, p, s, "designer.select", values.Args{"definition": values.Ref{Kind: "template", ID: "record.title"}})
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "root", "value": `{"leaf":"Edited {{title}}"}`})
	if got := designText(t, p, s); !strings.Contains(got, "Edited Auth") {
		t.Fatal(got)
	}
	s = listKeys(t, p, s, "ctrl+s")
	s = commandCollection(t, p, s, "designer.copy", values.Args{"value": "copy.title"})
	if err := p.Config().Reload(); err != nil {
		t.Fatal(err)
	}
	copy := mustLoad(t, p.Config(), values.Ref{Kind: "template", ID: "copy.title"})
	if !strings.Contains(copy.Field("root").DisplayText(), "Edited") {
		t.Fatal(copy.Raw())
	}

	fresh, _ := openConfiguredPrototype(t, dir)
	if got := mustLoad(t, fresh.Config(), values.Ref{Kind: "template", ID: "record.title"}).Field("root").DisplayText(); !strings.Contains(got, "Edited") {
		t.Fatal(got, designText(t, p, s))
	}
}

func TestDesignerChecklistSandbox(t *testing.T) {
	_, p := openPrototypeStore(t)
	src := pickPrototypePage(t, p, mountPickerOrigin(t, p), "checklists")
	src = fillCanvasInput(t, p, src, "a", "Release checklist")
	live := listKeys(t, p, src, "enter")
	live = fillCanvasInput(t, p, live, "a", "Verify release")
	item, _ := collectionRegion(t, live).Nav().Selected()
	s := listKeys(t, p, src, "D")
	check := func(want string) {
		t.Helper()
		if got := designText(t, p, s); !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
	check("Verify release")
	s = listKeys(t, p, s, "p")
	stage := func(ref values.Ref, field, value string) {
		t.Helper()
		s = commandCollection(t, p, s, "designer.select", values.Args{"definition": ref})
		s = commandCollection(t, p, s, "designer.set", values.Args{"field": field, "value": value})
	}
	stage(item.Ref(), "title", "Draft release")
	check("Draft release")
	tpl := values.Ref{Kind: "template", ID: "checklist.item"}
	stage(tpl, "root", `{"leaf":"Drafted {{title}}"}`)
	check("Drafted Draft release")
	binding := findBinding(t, p.Config(), "checklist.toggleItem")
	stage(binding.Ref(), "keys", `["f11"]`)
	check("f11")
	assertPrototypeFrameText(t, p, s, []string{"Toggle a checklist item"}, nil)
	probe := func() { s = commandCollection(t, p, s, "designer.probe", values.Args{"value": "f11"}) }
	probe()
	check("f11 · checklist.toggleItem")
	check("✓ No conflicts")
	s = listKeys(t, p, s, "d")
	check("binding:")
	check("template:checklist.item")
	check("checklist_item:")
	s = listKeys(t, p, s, "d", "u")
	check(binding.Field("keys").DisplayText())
	probe()
	check("f11 · unbound")
	s = listKeys(t, p, s, "R")
	check("f11")
	probe()
	check("f11 · checklist.toggleItem")
	// x opens the confirm_discard overlay; move to "Discard all drafts" and confirm.
	s = listKeys(t, p, s, "x")
	s = prototypeKey(t, p, s, "down", "")
	s = prototypeKey(t, p, s, "enter", "")
	check("Verify release")
	probe()
	check("f11 · unbound")
	r, err := p.Records().Load(item.Ref())
	if err != nil || r.Title() != "Verify release" || strings.Contains(mustLoad(t, p.Config(), tpl).Field("root").DisplayText(), "Drafted") {
		t.Fatalf("live data changed %v %v", r.Raw(), err)
	}
}

func TestDesignerSaveConflictRetainsDraft(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	ref := values.Ref{Kind: "template", ID: "record.title"}
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{"definition": ref})
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "title", "value": "Working title"})
	mustSet(t, mustLoad(t, p.Config(), ref), "title", "Concurrent title")
	var err error
	s, err = s.RefreshTop()
	if err != nil {
		t.Fatal(err)
	}
	s, _ = collectionEvent(t, p, s, values.CommandEvent{Command: values.Command{Verb: "designer.save"}})
	if len(s.Notifications()) == 0 || !strings.Contains(designText(t, p, s), "Working title") || mustLoad(t, p.Config(), ref).Title() != "Concurrent title" {
		t.Fatal("conflict must preserve both versions", s.Notifications(), designText(t, p, s))
	}
}

func TestStudioNewCopyDraftPromoteSaveAllAndRedo(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	origin := values.Ref{Kind: "template", ID: "record.title"}
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{"definition": origin})

	// Stage a working copy via designer.copyDraft and edit it; live origin stays untouched.
	s = commandCollection(t, p, s, "designer.copyDraft", nil)
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "title", "value": "Promoted Copy Title"})
	if live := mustLoad(t, p.Config(), origin); live.Title() == "Promoted Copy Title" {
		t.Fatal("working copy mutated live origin before promote")
	}

	// Undo then Redo restores the staged title.
	s = commandCollection(t, p, s, "designer.undo", nil)
	if strings.Contains(designText(t, p, s), "Promoted Copy Title") {
		t.Fatal("undo did not revert title")
	}
	s = commandCollection(t, p, s, "designer.redo", nil)
	if !strings.Contains(designText(t, p, s), "Promoted Copy Title") {
		t.Fatal("redo did not restore title")
	}

	// Explicitly promote working copy to replace live origin.
	s = commandCollection(t, p, s, "designer.promote", nil)
	if live := mustLoad(t, p.Config(), origin); live.Title() != "Promoted Copy Title" {
		t.Fatalf("live origin title = %q, want Promoted Copy Title", live.Title())
	}

	// Stage a brand-new template with designer.new and commit via designer.saveAll.
	s = commandCollection(t, p, s, "designer.new", values.Args{"kind": "template", "id": "studio.brand.new", "title": "Brand New Tpl"})
	if _, err := p.Config().Load(values.Ref{Kind: "template", ID: "studio.brand.new"}); err == nil {
		t.Fatal("designer.new wrote directly to live config")
	}
	s = commandCollection(t, p, s, "designer.saveAll", nil)
	saved := mustLoad(t, p.Config(), values.Ref{Kind: "template", ID: "studio.brand.new"})
	if saved.Title() != "Brand New Tpl" {
		t.Fatalf("saved new template title = %q", saved.Title())
	}
}

func TestStudioVerbBuilderStaticChecksAndDryRunTrace(t *testing.T) {
	p, tasks := openConfiguredPrototype(t, t.TempDir())
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{"ref": tasks[0].Ref()})

	// Stage a composed verb with one live step and one skipped conditional step.
	s = commandCollection(t, p, s, "designer.new", values.Args{
		"kind": "verb",
		"id":   "task.quickTriage",
		"fields": values.Map{
			"nounKind":    "task",
			"description": "Star task and optionally archive",
			"composedOf": []any{
				values.Map{"verb": "record.prop.set", "args": values.Map{"field": "workStatus", "value": "done"}},
				values.Map{"verb": "record.archive", "when": "settings.dryRunArchiveGuard == true"},
			},
		},
	})
	s = commandCollection(t, p, s, "designer.testVerb", nil)
	out := designText(t, p, s)
	for _, want := range []string{"task.quickTriage", "Composed Pipeline", "Static Checks", "Dry-Run Trace", "✓ ran", "⊘ skipped"} {
		if !strings.Contains(out, want) {
			t.Fatalf("verb preview missing %q:\n%s", want, out)
		}
	}
	// Verify dry-run had ZERO side effects on the live task.
	liveTask, err := p.Records().Load(tasks[0].Ref())
	if err != nil {
		t.Fatal(err)
	}
	if liveTask.Field("workStatus").DisplayText() == "done" {
		t.Fatalf("dry-run mutated live task: %v", liveTask.Raw())
	}

	// Stage a verb with static errors (unknown verb + invalid when) and verify static checks flag both.
	s = commandCollection(t, p, s, "designer.new", values.Args{
		"kind": "verb",
		"id":   "task.broken",
		"fields": values.Map{
			"nounKind": "task",
			"composedOf": []any{
				values.Map{"verb": "no.such.verb", "when": "bad guard tokens here"},
			},
		},
	})
	brokenOut := designText(t, p, s)
	if !strings.Contains(brokenOut, "unknown verb") || !strings.Contains(brokenOut, "invalid when") {
		t.Fatalf("static checks missed errors:\n%s", brokenOut)
	}
}

func TestStudioBindingRebindConflictAndToggleUnbind(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	binding := findBinding(t, p.Config(), "list.down")
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{"definition": binding.Ref()})

	// Rebind to reserved key "[" -> immediate conflict analysis flags reserved key.
	s = commandCollection(t, p, s, "designer.rebind", values.Args{"value": "["})
	if out := designText(t, p, s); !strings.Contains(out, "reserved") {
		t.Fatalf("expected reserved conflict in preview:\n%s", out)
	}

	// Rebind to free key "f11" -> conflict clears.
	s = commandCollection(t, p, s, "designer.rebind", values.Args{"value": "f11"})
	if out := designText(t, p, s); !strings.Contains(out, "✓ No conflicts") {
		t.Fatalf("expected clean conflict card after rebind to f11:\n%s", out)
	}

	// Toggle unbind marks rule unbound in sandbox without modifying live config.
	s = commandCollection(t, p, s, "designer.toggleUnbind", nil)
	if out := designText(t, p, s); !strings.Contains(out, "unbound") {
		t.Fatalf("expected unbound status in preview:\n%s", out)
	}
	if live := mustLoad(t, p.Config(), binding.Ref()); live.Field("unbind").DisplayText() == "true" {
		t.Fatal("sandbox toggleUnbind mutated live config")
	}
}

func TestStudioNounBuilderLiveTableAndShowPreview(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", nil)

	// Stage a brand-new noun with 0 records; Noun Preview auto-synthesizes 2 sample records.
	s = commandCollection(t, p, s, "designer.new", values.Args{
		"kind":  "noun",
		"id":    "widget",
		"title": "Widget",
		"fields": values.Map{
			"plural":         "Widgets",
			"defaultColumns": []string{"title", "tier"},
			"fields": []any{
				values.Map{"name": "title", "label": "Title", "kind": "text"},
				values.Map{"name": "tier", "label": "Tier", "kind": "choice", "choices": []any{"starter", "enterprise"}},
			},
		},
	})
	out := designText(t, p, s)
	for _, want := range []string{"Sample Widget 1", "Sample Widget 2", "starter"} {
		if !strings.Contains(out, want) {
			t.Fatalf("noun live preview missing %q:\n%s", want, out)
		}
	}
	// Brand-new noun must NOT have been persisted yet.
	if _, err := p.Config().Load(values.Ref{Kind: "noun", ID: "widget"}); err == nil {
		t.Fatal("staged noun leaked into live config")
	}
}

func TestStudioPanelSwitchScrollAndToggleCatalog(t *testing.T) {
	p, _ := openConfiguredPrototype(t, t.TempDir())
	tplRef := values.Ref{Kind: "template", ID: "record.title"}
	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{"definition": tplRef})
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "title", "value": "Panel Check Title"})

	// Switch to diff panel -> unified diff markers present.
	s = commandCollection(t, p, s, "designer.panel", values.Args{"panel": "diff"})
	if out := designText(t, p, s); !strings.Contains(out, "--- a/template:record.title") || !strings.Contains(out, "Panel Check Title") {
		t.Fatalf("diff panel output:\n%s", out)
	}

	// Switch to code panel -> lossless Raw() JSON present.
	s = commandCollection(t, p, s, "designer.panel", values.Args{"panel": "code"})
	if out := designText(t, p, s); !strings.Contains(out, `"id": "record.title"`) || !strings.Contains(out, `"Panel Check Title"`) {
		t.Fatalf("code panel output:\n%s", out)
	}

	// Scroll preview and toggle catalog cleanly without errors.
	s = commandCollection(t, p, s, "designer.scrollPreview", values.Args{"delta": 2})
	s = commandCollection(t, p, s, "designer.toggleCatalog", nil)
	s = commandCollection(t, p, s, "designer.panel", values.Args{"panel": "show"})
	if len(s.Notifications()) > 0 {
		t.Fatalf("unexpected error toasts: %+v", s.Notifications())
	}
}

func TestStudioNativeThreePaneLayoutAndPreviewView(t *testing.T) {
	p, tasks := openConfiguredPrototype(t, t.TempDir())
	// Create a synthetic 3-pane Studio page matching Wave 2C's studio-preview + show/edit/diff/code contract.
	if _, err := p.Config().Create("page", values.Map{
		"id":    "studio_native_test",
		"title": "Studio Native",
		"focus": "inspector",
		"regions": []any{
			values.Map{"id": "catalog", "title": "Catalog", "kind": "list", "viewKey": "table", "source": values.Map{"from": "query", "kind": "template"}},
			values.Map{"id": "inspector", "title": "Inspector", "kind": "detail", "viewKey": "show", "follows": "catalog"},
			values.Map{"id": "preview", "title": "Preview", "kind": "detail", "viewKey": "studio-preview", "focusable": false},
		},
	}); err != nil {
		t.Fatal(err)
	}

	s := commandCollection(t, p, mountPickerOrigin(t, p), "designer.open", values.Args{
		"view":       "studio_native_test",
		"ref":        tasks[0].Ref(),
		"definition": values.Ref{Kind: "template", ID: "record.title"},
	})
	// Preview region uses studio-preview and renders live ribbon + previewNode.
	out := designText(t, p, s)
	if !strings.Contains(out, "Live") || !strings.Contains(out, "Auth token refresh") {
		t.Fatalf("studio-preview missing live ribbon or sample:\n%s", out)
	}

	// Switch native Inspector panel across show -> edit -> diff -> code and verify viewKey updates.
	s = commandCollection(t, p, s, "designer.set", values.Args{"field": "title", "value": "Native Studio Title"})
	for _, want := range []string{"edit", "diff", "code", "show"} {
		s = commandCollection(t, p, s, "designer.panel", values.Args{"panel": want})
		insp, ok := s.Top().Page().RegionByID("studio_native_test/inspector")
		if !ok {
			t.Fatal("missing native inspector region")
		}
		if insp.ViewKey() != want {
			t.Fatalf("inspector viewKey = %q, want %q", insp.ViewKey(), want)
		}
		rendered := designText(t, p, s)
		if want == "diff" && !strings.Contains(rendered, "Native Studio Title") {
			t.Fatalf("native diff panel missing change:\n%s", rendered)
		}
		if want == "code" && !strings.Contains(rendered, `"id": "record.title"`) {
			t.Fatalf("native code panel missing lossless Raw JSON:\n%s", rendered)
		}
	}

	// Verify studio-preview renders structured Verb Dry-Run cards natively.
	s = commandCollection(t, p, s, "designer.new", values.Args{
		"kind": "verb",
		"id":   "task.nativeDryRun",
		"fields": values.Map{
			"nounKind": "task",
			"composedOf": []any{
				values.Map{"verb": "record.prop.set", "args": values.Map{"field": "workStatus", "value": "done"}},
			},
		},
	})
	s = commandCollection(t, p, s, "designer.testVerb", nil)
	s = commandCollection(t, p, s, "designer.scrollPreview", values.Args{"delta": 12})
	tallFrame, err := p.Rendering().Paint(p.UI().Project(s), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 138, Height: 72}})
	if err != nil {
		t.Fatal(err)
	}
	if out := tallFrame.String(); !strings.Contains(out, "Dry-Run Trace") || !strings.Contains(out, "✓ ran") {
		t.Fatalf("native studio-preview missing Verb dry-run trace:\n%s", out)
	}
}
