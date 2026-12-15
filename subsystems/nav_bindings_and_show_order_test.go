package subsystems_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestActPickerFocusedMotionsAndSegmentedFilter(t *testing.T) {
	_, p := openPrototypeStore(t)
	origin := actPickerOrigin(p,
		mustCreate(t, p.Records(), "task", values.Map{"title": "Before"}),
		mustCreate(t, p.Records(), "task", values.Map{"title": "Middle"}),
		mustCreate(t, p.Records(), "task", values.Map{"title": "After"}),
	)
	writer := p.Catalog().Writer()
	for _, verb := range []string{"task.segmentProbe", "page.segmentProbe"} {
		if _, err := writer.RegisterVerb(values.VerbSpec{
			ID: verb, Description: "Search sentinel",
			ComposedOf: []values.StepSpec{{Verb: "ui.notify", Args: values.Args{"text": verb}}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	origin = vimStep(t, p, origin, "j")
	picker := vimStep(t, p, origin, ";")
	actions := actPickerRegion(t, picker, "actions")
	for _, verb := range []string{
		"list.down", "list.up", "list.top", "list.bottom", "list.halfDown", "list.halfUp",
		"list.nextBlock", "list.prevBlock", "page.focusLeft", "page.focusRight",
	} {
		action := actPickerAction(t, actions, verb)
		if got := action.Field("group").DisplayText(); got != "Motions" {
			t.Errorf("%s group = %q", verb, got)
		}
	}

	// Start filtering from the independently selected noun segment.
	picker = vimStep(t, p, picker, "h", "j", "/")
	picker = prototypeKey(t, p, picker, "paste", "segmentProbe")
	actions = actPickerRegion(t, picker, "actions")
	for _, verb := range []string{"task.segmentProbe", "page.segmentProbe"} {
		actPickerAction(t, actions, verb)
	}
	rows, _ := actPickerProjectedRows(t, p, picker)
	var headings []string
	for _, row := range rows {
		if row.Tone != "accent" {
			continue
		}
		var label string
		if err := json.Unmarshal(row.Cells[0], &label); err != nil {
			t.Fatal(err)
		}
		headings = append(headings, label)
	}
	if !slices.Contains(headings, "task") || !slices.Contains(headings, "page") {
		t.Fatalf("filtered picker headings = %v", headings)
	}
	picker = vimStep(t, p, picker, "ctrl+u", "enter")
	if actPickerHasAction(actPickerRegion(t, picker, "actions"), "page.segmentProbe") {
		t.Fatal("clearing filter did not restore the selected context scope")
	}
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "list.filterSegmentedKeepSections"}), "value", false)
	picker = vimStep(t, p, origin, ";", "/")
	picker = prototypeKey(t, p, picker, "paste", "segmentProbe")
	actions = actPickerRegion(t, picker, "actions")
	actPickerAction(t, actions, "task.segmentProbe")
	if actPickerHasAction(actions, "page.segmentProbe") {
		t.Fatal("filter opt-out searched across context scopes")
	}
}

func TestContextualSettingsFilterKeepsMatchingSections(t *testing.T) {
	_, p := openPrototypeStore(t)
	seedWork(t, p)
	for _, key := range []string{"work.segmentSentinel", "outside.segmentSentinel"} {
		createContextualSetting(t, p, key, "Search sentinel", true)
	}
	screen := openContextualSettings(t, p, "work")
	screen = detailsKey(t, p, screen, "/", "")
	screen = detailsKey(t, p, screen, "paste", "segmentSentinel")
	groups := contextualSettingsGroups(t, screen)
	if got := contextualGroupLabels(groups); !slices.Equal(got, []string{"Context · Work", "All Settings"}) {
		t.Fatalf("filtered settings sections = %v", got)
	}
	for i, key := range []string{"work.segmentSentinel", "outside.segmentSentinel"} {
		if got := settingKeys(groups[i].Items); !slices.Equal(got, []string{key}) {
			t.Fatalf("section %q contains %v, want %q", groups[i].Label, got, key)
		}
	}
	node := tableNode(t, p, screen, collectionRegion(t, screen).ID())
	var headings []string
	for _, row := range collectionTableRows(t, node) {
		if len(row.Cells) == 1 {
			headings = append(headings, row.Cells[0])
		}
	}
	if !slices.Equal(headings, contextualGroupLabels(groups)) {
		t.Fatalf("projected settings headers = %v", headings)
	}
}

func windowOutlineFixture(t *testing.T, p *subsystems.Prototype) (values.Screen, values.Record, values.Record) {
	t.Helper()
	checklist := mustCreate(t, p.Records(), "checklist", values.Map{"title": "Release checklist"})
	parent := mustCreate(t, p.Records(), "checklist_item", values.Map{"title": "Parent item", "parent": checklist.Ref(), "order": 1})
	mustCreate(t, p.Records(), "checklist_item", values.Map{
		"title": "Child item", "parent": checklist.Ref(), "parentItem": parent.Ref(), "order": 2,
	})
	page, err := p.UI().Open(checklist.Route("checklist_items"))
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page), checklist, parent
}

func TestCtrlWWindowPrefixLeavesOutlineExpanded(t *testing.T) {
	_, p := openPrototypeStore(t)
	base, _, parent := windowOutlineFixture(t, p)
	outline := collectionRegion(t, base)
	left := base.Top().Page().Regions()[0].ID()
	assertExpanded := func(screen values.Screen) {
		t.Helper()
		region, _ := screen.Top().Page().RegionByID(outline.ID())
		tree, ok := region.Nav().Outline()
		if !ok || !tree.HasChildren(parent.Ref()) || tree.Folded(parent.Ref()) || region.Nav().VisibleItems().Len() != 2 {
			t.Fatalf("window chord changed the expanded outline: %s", screen.FormatSummary())
		}
	}
	assertExpanded(base)
	pending := vimStep(t, p, base, "ctrl+w")
	if pending.Chord().Idle() || pending.Top().Page().FocusID() != outline.ID() {
		t.Fatal("Ctrl+W did not start a chord in the focused outline")
	}
	screen := vimStep(t, p, pending, "h")
	if screen.Top().Page().FocusID() != left {
		t.Fatalf("Ctrl+W h stayed in the outline: %s", screen.FormatSummary())
	}
	assertExpanded(screen)
	for _, step := range []struct{ key, want string }{
		{"l", outline.ID()}, {"left", left}, {"right", outline.ID()},
		{"j", left}, {"k", outline.ID()}, {"w", left}, {"up", outline.ID()}, {"down", left},
	} {
		screen = vimStep(t, p, screen, "ctrl+w", step.key)
		if got := screen.Top().Page().FocusID(); got != step.want {
			t.Fatalf("Ctrl+W %s focused %s, want %s", step.key, got, step.want)
		}
		assertExpanded(screen)
	}
	for _, keys := range [][]string{{"ctrl+w", "q"}, {"ctrl+w", "c"}, {"g", "w"}, {"g", "x"}} {
		withTab := commandCollection(t, p, screen, "app.about", nil)
		closed := vimStep(t, p, withTab, keys...)
		if got := closed.ActiveRoute().View; got != "checklist_items" {
			t.Fatalf("%v leaves active route %s", keys, got)
		}
	}

	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "keys.ctrlWWindowPrefix"}), "value", false)
	withTab := commandCollection(t, p, screen, "app.about", nil)
	closed := vimStep(t, p, withTab, "ctrl+w")
	if !closed.Chord().Idle() || closed.ActiveRoute().View != "checklist_items" {
		t.Fatalf("legacy Ctrl+W close did not fire: %s", closed.FormatSummary())
	}
}

func TestChecklistContextIncludesOwningRecordAndTemplate(t *testing.T) {
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	base, checklist, item := windowOutlineFixture(t, p)
	contextRefs := projectedContextRefs(p, base)
	for _, want := range []values.Ref{item.Ref(), checklist.Ref(), {Kind: "template", ID: "checklist.item"}} {
		if !contextRefs[want] {
			t.Errorf("projected ContextChain missing %s", want)
		}
	}

	screen := vimStep(t, p, base, ";")
	context := actPickerRegion(t, screen, "context")
	for _, want := range []values.Ref{item.Ref(), checklist.Ref(), {Kind: "template", ID: "checklist.item"}} {
		if !slices.ContainsFunc(context.Nav().Items().Items(), func(record values.Record) bool {
			ref, _ := record.Field("ref").AsRef()
			return ref == want
		}) {
			t.Errorf("picker ContextChain missing %s", want)
		}
	}
	screen = vimStep(t, p, screen, "h")
	for range context.Nav().Items().Len() {
		row, _ := actPickerRegion(t, screen, "context").Selected()
		ref, _ := row.Field("ref").AsRef()
		if ref == checklist.Ref() {
			break
		}
		screen = vimStep(t, p, screen, "j")
	}
	screen = vimStep(t, p, screen, "l")
	action := actPickerAction(t, actPickerRegion(t, screen, "actions"), "record.star")
	keys := values.Args(action.Raw()).Strings("badgeKeys")
	screen = vimStep(t, p, screen, keys...)
	if screen.Top().Z() != 0 {
		t.Fatal("choosing a checklist action did not close the picker")
	}
	saved := loadPrototypeRecord(t, p, checklist.Ref())
	if got := saved.Field("starStatus").DisplayText(); got != "starred" {
		t.Fatalf("owning checklist starStatus = %s", got)
	}

	writer := p.Catalog().Writer()
	template := values.Ref{Kind: "template", ID: "checklist.item"}
	const verb = "template.contextProbe"
	if _, err := writer.RegisterVerb(values.VerbSpec{
		ID: verb, ComposedOf: []values.StepSpec{{Verb: "ui.notify", Args: values.Args{"text": "$subject.id"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Bind(values.BindingRule{NounKind: "template", Keys: []string{"z", "?"}, Verb: verb}); err != nil {
		t.Fatal(err)
	}
	screen = vimStep(t, p, base, ";", "h")
	for range actPickerRegion(t, screen, "context").Nav().Items().Len() {
		row, _ := actPickerRegion(t, screen, "context").Selected()
		ref, _ := row.Field("ref").AsRef()
		if ref == template {
			break
		}
		screen = vimStep(t, p, screen, "j")
	}
	screen = vimStep(t, p, screen, "l")
	action = actPickerAction(t, actPickerRegion(t, screen, "actions"), verb)
	if got := action.Field("keys").DisplayText(); got != "z ?" {
		t.Fatalf("template binding keys = %q", got)
	}
	screen = vimStep(t, p, screen, values.Args(action.Raw()).Strings("badgeKeys")...)
	if !slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool { return toast.Message == template.ID }) {
		t.Fatalf("template action was not invoked against %s: %v", template, screen.Notifications())
	}
}

func TestContextChainIncludesConfiguredViewScope(t *testing.T) {
	_, p := openPrototypeStore(t)
	mustCreate(t, p.Records(), "task", values.Map{"title": "Queue item"})
	create := func(t *testing.T, kind string, props values.Map) values.Ref {
		t.Helper()
		record, err := p.Config().Create(kind, props)
		if err != nil {
			t.Fatal(err)
		}
		return record.Ref()
	}
	scope := create(t, "view.scope", values.Map{
		"id": "queue.source", "title": "Queue source", "source": values.Map{"from": "query", "kind": "task"},
	})
	visible := create(t, "template", values.Map{"id": "queue.visible", "root": values.Map{"leaf": "Visible"}})
	untaken := create(t, "template", values.Map{"id": "queue.untaken", "root": values.Map{"leaf": "Untaken"}})
	composition := create(t, "template", values.Map{"id": "queue.layout", "root": values.Map{
		"stack": []values.Map{{"repeat": "items", "body": values.Map{
			"when": "title", "body": values.Map{"templateRef": visible.ID}, "else": values.Map{"templateRef": untaken.ID},
		}}},
	}})
	view := create(t, "view", values.Map{"id": "queue.presentation", "templateRef": composition.ID})
	for _, tc := range []struct {
		name string
		view values.Ref
		want []values.Ref
	}{
		{name: "scope without a template", want: []values.Ref{scope}},
		{name: "scope with an active nested template", view: view, want: []values.Ref{scope, view, composition, visible}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := values.Map{"id": "queue", "kind": "list", "viewKey": "table", "scopeRef": scope.String()}
			if !tc.view.IsZero() {
				config["viewRef"] = tc.view.String()
			}
			ref := create(t, "page", values.Map{
				"id": "scoped_queue_" + tc.view.ID, "title": "Scoped queue", "regions": []values.Map{config},
			})
			page, err := p.UI().Open(values.Route{View: ref.ID})
			if err != nil {
				t.Fatal(err)
			}
			screen := p.UI().Mount(page)
			contextRefs := projectedContextRefs(p, screen)
			screen = vimStep(t, p, screen, ";")
			rows := actPickerRegion(t, screen, "context").Nav().Items().Items()
			hasRow := func(want values.Ref) bool {
				return slices.ContainsFunc(rows, func(row values.Record) bool {
					ref, _ := row.Field("ref").AsRef()
					return ref == want
				})
			}
			for _, want := range tc.want {
				if !contextRefs[want] || !hasRow(want) {
					t.Errorf("%s missing from ContextChain or Act Picker", want)
				}
			}
			if contextRefs[untaken] || hasRow(untaken) {
				t.Errorf("untaken template branch %s is in the active context", untaken)
			}
		})
	}
}

func projectedContextRefs(p *subsystems.Prototype, screen values.Screen) map[values.Ref]bool {
	refs := make(map[values.Ref]bool)
	for _, frame := range p.UI().Project(screen).ContextChain() {
		if frame.Subject != nil && frame.Scope == frame.Subject.Kind {
			refs[values.Ref{Kind: frame.Subject.Kind, ID: frame.Subject.ID}] = true
		}
	}
	return refs
}

func TestShowMotionsFollowVisualPropertyRows(t *testing.T) {
	p, record, _, mounted := detailsFixture(t)
	for _, geometry := range []string{"dossier", "details", "classic", "ledger", "stacked"} {
		t.Run(geometry, func(t *testing.T) {
			mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "show.layout"}), "value", geometry)
			screen := vimStep(t, p, mounted, "g", "g")
			screen, frame, _, err := p.Step(screen, values.LayoutEvent{}, values.RenderTarget{
				Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 100},
			})
			if err != nil {
				t.Fatal(err)
			}
			tree := p.UI().Project(screen)
			var visual []string
			var prior values.Rect
			for _, node := range tree.Nodes() {
				if name, isProperty := node.Facts["field"].(string); isProperty && node.Focusable {
					rect, ok := frame.Layout().RectOf(node.ID)
					if !ok || rect.Y < prior.Y || rect.Y == prior.Y && rect.X < prior.X {
						t.Fatalf("property %s is not in visual row order: %v after %v", name, rect, prior)
					}
					prior = rect
					visual = append(visual, name)
				}
			}
			fields := record.DetailFields()
			if len(visual) != len(fields) {
				t.Fatalf("projected %d properties, record has %d", len(visual), len(fields))
			}
			if geometry == "dossier" && visual[0] == fields[0].Name {
				t.Fatalf("fixture does not expose a visual order different from canonical order: %v", visual)
			}
			assertFocused := func(s values.Screen, want string) {
				t.Helper()
				if focus := p.UI().Project(s).FocusID(); !strings.HasSuffix(focus, "/"+want) {
					t.Fatalf("focus = %s, want property %q (order %v)", focus, want, visual)
				}
			}
			for i, property := range visual {
				if i > 0 {
					screen = vimStep(t, p, screen, "j")
				}
				assertFocused(screen, property)
			}
			assertFocused(vimStep(t, p, screen, "j"), visual[len(visual)-1])
			screen = vimStep(t, p, screen, "g", "g", "G")
			assertFocused(screen, visual[len(visual)-1])
			assertFocused(vimStep(t, p, screen, "k"), visual[len(visual)-2])
		})
	}
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "show.visualPropertyMotions"}), "value", false)
	screen := vimStep(t, p, mounted, "g", "g", "j")
	if got := collectionRegion(t, screen).FormField(); got != 1 {
		t.Fatalf("visual-order opt-out follows index %d, want canonical index 1", got)
	}
}

func TestShowFilteredPropertyMotionsKeepCanonicalFocus(t *testing.T) {
	p, record, _, screen := detailsFixture(t)
	fields := record.DetailFields()
	screen = detailsField(t, p, screen, "description")
	setSetting(t, p, "show.hideEmpty", true)
	setSetting(t, p, "show.visualPropertyMotions", false)

	var visible []int
	for i, field := range fields {
		if !field.IsEmptyValue() {
			visible = append(visible, i)
		}
	}
	for _, step := range []struct {
		keys []string
		want int
	}{
		{[]string{"g", "g"}, visible[0]},
		{[]string{"j"}, visible[1]},
		{[]string{"G"}, visible[len(visible)-1]},
		{[]string{"k"}, visible[len(visible)-2]},
	} {
		screen = vimStep(t, p, screen, step.keys...)
		if got := collectionRegion(t, screen).FormField(); got != step.want {
			t.Fatalf("keys %v selected canonical property index %d, want %d", step.keys, got, step.want)
		}
		if focus := p.UI().Project(screen).FocusID(); !strings.HasSuffix(focus, "/"+fields[step.want].Name) {
			t.Fatalf("keys %v rendered focus %q, want %q", step.keys, focus, fields[step.want].Name)
		}
	}
}
