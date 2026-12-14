package subsystems_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func mountRegionRoute(t *testing.T, p *subsystems.Prototype, route values.Route) values.Screen {
	t.Helper()
	page, err := p.UI().Open(route)
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func wantScopeTarget(t *testing.T, screen values.Screen, index int, label string, owner values.Ref) {
	t.Helper()
	region := collectionRegion(t, screen)
	target, ok := region.ActiveScopeTarget()
	if !ok || region.ScopeIndex() != index || target.Label != label || target.RecordRef != owner {
		t.Fatalf("scope %s, index %d, target %+v (present %t); want %d, %q, %v", region.ScopeID(), region.ScopeIndex(), target, ok, index, label, owner)
	}
	if !owner.IsZero() {
		wantSelected(t, screen, owner)
	}
}

func TestChecklistRegionLinkMotionAndPicker(t *testing.T) {
	_, p := openPrototypeStore(t)
	a := mustCreate(t, p.Records(), "checklist", values.Map{"title": "Checklist A"})
	b := mustCreate(t, p.Records(), "checklist", values.Map{"title": "Checklist B"})
	c := mustCreate(t, p.Records(), "checklist", values.Map{"title": "Checklist C"})
	first := mustCreate(t, p.Records(), "checklist_item", values.Map{
		"parent": a.Ref(), "order": 1, "title": fmt.Sprintf("[Sub-checklist](%s) and [Docs](https://example.com)", b.Ref()),
	})
	second := mustCreate(t, p.Records(), "checklist_item", values.Map{"parent": a.Ref(), "order": 2, "title": "No links"})
	third := mustCreate(t, p.Records(), "checklist_item", values.Map{"parent": a.Ref(), "order": 3, "title": "[[" + c.Ref().String() + "]]"})
	base := mountRegionRoute(t, p, a.Route("checklist_items"))
	wantSelected(t, base, first.Ref())

	screen := listKeys(t, p, base, "g", "z")
	wantScopeTarget(t, screen, 1, "Sub-checklist", first.Ref())
	screen = listKeys(t, p, screen, "j")
	wantScopeTarget(t, screen, 2, "Docs", first.Ref())
	mustSet(t, second, "notes", "Edited while links are active")
	screen, _ = collectionEvent(t, p, screen, values.LayoutEvent{})
	wantScopeTarget(t, screen, 2, "Docs", first.Ref())
	screen = listKeys(t, p, screen, "j")
	wantScopeTarget(t, screen, 3, c.Ref().String(), third.Ref())
	screen = listKeys(t, p, screen, "G")
	wantScopeTarget(t, screen, 3, c.Ref().String(), third.Ref())
	screen = listKeys(t, p, screen, "k")
	wantScopeTarget(t, screen, 2, "Docs", first.Ref())
	screen = listKeys(t, p, screen, "k")
	wantScopeTarget(t, screen, 1, "Sub-checklist", first.Ref())
	followed := listKeys(t, p, screen, "enter")
	assertRouteLayer(t, followed, b.Route("checklist_items").Key(), 0)

	picker := listKeys(t, p, base, "g", "Z")
	assertViewLayer(t, picker, "modal.picker", 1)
	rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
	if len(rows) != 2 || rows[0].Title() != "Checklist items" || rows[1].Title() != "Links" ||
		!strings.Contains(rows[1].Field("description").DisplayText(), "Links (3)") {
		t.Fatalf("scope picker rows = %v", rows)
	}
	// The picker owns Enter even when the origin is already on a link.
	picker = listKeys(t, p, screen, "g", "Z", "down")
	assertViewLayer(t, picker, "modal.picker", 1)
	picked := listKeys(t, p, picker, "enter")
	assertRouteLayer(t, picked, a.Route("checklist_items").Key(), 0)
	wantScopeTarget(t, picked, 1, "Sub-checklist", first.Ref())
	picked = listKeys(t, p, picked, "G", "g", "z")
	if region := collectionRegion(t, picked); region.ScopeID() != "items" || region.HasActiveScope() {
		t.Fatalf("return to default scope: %s", region.ScopeID())
	}
	wantSelected(t, picked, third.Ref())
}

func TestRegionViewCycleAndPicker(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "One task"})
	checklist := mustCreate(t, p.Records(), "checklist", values.Map{"title": "One checklist"})
	mustCreate(t, p.Records(), "checklist_item", values.Map{"parent": checklist.Ref(), "title": "One item"})
	document := mustCreate(t, p.Records(), "document", values.Map{"title": "One document", "body": "# Heading"})
	for _, tc := range []struct {
		name string
		base values.Screen
	}{
		{"checklist", mountRegionRoute(t, p, checklist.Route("checklist_items"))},
		{"list", taskIndexScreen(t, p)},
		{"detail", mountRegionRoute(t, p, task.Route("show"))},
		{"markdown", mountRegionRoute(t, p, document.Route("markdown"))},
		{"stored markdown", mountRegionRoute(t, p, document.Route("document"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			region := collectionRegion(t, tc.base)
			views := region.AvailableViews()
			current := slices.Index(views, region.ViewKey())
			if len(views) < 2 || current < 0 {
				t.Fatalf("available views %v, current %q", views, region.ViewKey())
			}
			cycled := listKeys(t, p, tc.base, "v")
			if got, want := collectionRegion(t, cycled).ViewKey(), views[(current+1)%len(views)]; got != want {
				t.Fatalf("v selected %q, want %q", got, want)
			}
			picker := listKeys(t, p, cycled, "g", "V")
			assertViewLayer(t, picker, "modal.picker", 1)
			rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
			var marked string
			for _, row := range rows {
				if row.Field("badge").DisplayText() == "current" {
					marked = row.Ref().ID
				}
			}
			if want := collectionRegion(t, cycled).ViewKey(); marked != want {
				t.Fatalf("picker marks %q, want %q", marked, want)
			}
			want, ok := collectionRegion(t, picker).Selected()
			if !ok {
				t.Fatal("no view highlighted in picker")
			}
			chosen := listKeys(t, p, picker, "enter")
			assertRouteLayer(t, chosen, tc.base.ActiveRoute().Key(), 0)
			if got := collectionRegion(t, chosen).ViewKey(); got != want.Ref().ID {
				t.Fatalf("picked %q, got %q", want.Ref().ID, got)
			}
		})
	}
}

func TestMarkdownRegionScopes(t *testing.T) {
	_, p := openPrototypeStore(t)
	checklist := mustCreate(t, p.Records(), "checklist", values.Map{"title": "Linked checklist"})
	body := fmt.Sprintf("# First\n\n[Checklist](%s) and [Docs](https://example.com)\n\n## Second\n\n- [ ] Review\n- [x] Check", checklist.Ref())
	document := mustCreate(t, p.Records(), "document", values.Map{"title": "Document", "body": body})
	base := mountRegionRoute(t, p, document.Route("markdown"))
	screen := listKeys(t, p, base, "g", "z")
	if region := collectionRegion(t, screen); region.ScopeID() != "headings" || region.ScopeIndex() != 1 {
		t.Fatalf("heading snap: %s %d", region.ScopeID(), region.ScopeIndex())
	}
	screen = listKeys(t, p, screen, "j")
	if target, ok := collectionRegion(t, screen).ActiveScopeTarget(); !ok || target.Line != 4 {
		t.Fatalf("j did not jump to second heading: %+v (present %t)", target, ok)
	}
	screen = listKeys(t, p, screen, "k", "g", "z")
	wantScopeTarget(t, screen, 1, "Checklist", values.Ref{})
	screen = listKeys(t, p, screen, "j")
	wantScopeTarget(t, screen, 2, "Docs", values.Ref{})
	screen = listKeys(t, p, screen, "g", "g")
	wantScopeTarget(t, screen, 1, "Checklist", values.Ref{})
	followed := listKeys(t, p, screen, "enter")
	assertRouteLayer(t, followed, checklist.Route("checklist_items").Key(), 0)

	picker := listKeys(t, p, base, "g", "Z")
	assertViewLayer(t, picker, "modal.picker", 1)
	rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
	var labels []string
	for _, row := range rows {
		labels = append(labels, row.Title())
	}
	if want := []string{"Lines", "Headings", "Links", "Blocks", "Tasks"}; !slices.Equal(labels, want) {
		t.Fatalf("scope picker = %v; want %v", labels, want)
	}
	taskScope := listKeys(t, p, picker, "down", "down", "down", "down", "enter")
	assertRouteLayer(t, taskScope, base.ActiveRoute().Key(), 0)
	if region := collectionRegion(t, taskScope); region.ScopeID() != "tasks" || region.ScopeIndex() != 1 {
		t.Fatalf("task scope snap: %s %d", region.ScopeID(), region.ScopeIndex())
	}
	atLine := listKeys(t, p, taskScope, "enter")
	if got := collectionRegion(t, atLine).ScopeID(); got != "lines" {
		t.Fatalf("task Enter kept %s scope", got)
	}

	stored := mountRegionRoute(t, p, document.Route("document"))
	stored = listKeys(t, p, stored, "g", "z", "g", "z")
	wantScopeTarget(t, stored, 1, "Checklist", values.Ref{})
}

func TestRegionNavigationSettings(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			_, p := openPrototypeStore(t)
			mustCreate(t, p.Records(), "task", values.Map{"title": "Task · [Docs](https://example.com)"})
			for _, setting := range []string{"region.universalViews", "region.universalScopes", "region.showScopeBadge"} {
				setSetting(t, p, setting, enabled)
			}
			base := taskIndexScreen(t, p)
			region := collectionRegion(t, base)
			if got := len(region.AvailableViews()) > 1; got != enabled {
				t.Errorf("has multiple views = %t, want %t", got, enabled)
			}
			if got := len(region.AvailableScopes()) > 1; got != enabled {
				t.Errorf("has multiple scopes = %t, want %t", got, enabled)
			}
			document := mustCreate(t, p.Records(), "document", values.Map{"title": "Document", "body": "[Docs](https://example.com)"})
			explicit := mountRegionRoute(t, p, document.Route("markdown"))
			explicit = listKeys(t, p, explicit, "g", "z", "g", "z")
			wantScopeTarget(t, explicit, 1, "Docs", values.Ref{})
			const badge = "Links 1/1"
			if enabled {
				assertPrototypeFrameText(t, p, explicit, []string{badge}, nil)
			} else {
				assertPrototypeFrameText(t, p, explicit, nil, []string{badge})
			}
		})
	}
}

func TestAgentProfilesPageCreateEditAndFocusViews(t *testing.T) {
	_, p := openPrototypeStore(t)
	base := mountRegionRoute(t, p, values.Route{View: "agent_profiles"})
	base = commandCollection(t, p, base, "records.create", values.Args{"kind": "agent.profile", "fields": values.Map{"name": "Review profile", "role": "review", "harness": "codex", "model": "model-x", "reasoningLevel": "high", "systemPrompt": "Review carefully", "notes": "Before"}})
	refreshed, err := base.RefreshTop()
	if err != nil {
		t.Fatal(err)
	}
	base = refreshed
	profileSet, err := p.Records().Query(values.QuerySpec{Kind: "agent.profile", Where: values.Map{"name": "Review profile"}})
	if err != nil {
		t.Fatal(err)
	}
	profile, ok := profileSet.First()
	if !ok {
		t.Fatal("universal records.create did not create profile")
	}
	if len(profile.Schema().Relations) == 0 {
		t.Fatal("stored relation schema was not projected")
	}
	// Select the created profile through the ordinary list cursor, then follow it.
	regions := base.Top().Page().Regions()
	if len(regions) != 2 {
		t.Fatalf("regions: %d", len(regions))
	}
	list := regions[0]
	for i := 0; i < list.Nav().VisibleItems().Len(); i++ {
		selected, ok := list.Selected()
		if ok && selected.Ref() == profile.Ref() {
			break
		}
		list = list.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
	}
	base = base.UpdateRegion(list.ID(), func(values.Region) values.Region { return list })
	base, _ = base.RefreshTop()
	// The profile follower uses the same editable Show surface.
	detail := base.FocusRegion(regions[1].ID())
	follower := collectionRegion(t, detail)
	followed, ok := follower.Selected()
	if !ok || followed.Ref() != profile.Ref() {
		t.Fatalf("follower selected %s, want %s", followed.Ref(), profile.Ref())
	}
	region := collectionRegion(t, detail)
	if !slices.Contains(region.AvailableViews(), "show.work") {
		t.Fatalf("profile focus views: %v", region.AvailableViews())
	}
	detail = detail.UpdateRegion(region.ID(), func(r values.Region) values.Region { return r.SetViewKey("show.work") })
	detail, _ = detail.RefreshTop()
	tree := p.UI().Project(detail)
	var fields []string
	for _, node := range tree.Nodes() {
		if name, ok := node.Facts["field"].(string); ok {
			fields = append(fields, name)
		}
	}
	for _, field := range profile.DetailFields() {
		if !slices.Contains(fields, field.Name) {
			t.Fatalf("focus omits %s", field.Name)
		}
	}
	// Navigate the visual focus order to a known text property and submit its editor.
	for i := 0; i < len(profile.DetailFields()); i++ {
		region = collectionRegion(t, detail)
		selected, _ := region.Selected()
		if selected.DetailFields()[region.FormField()].Name == "notes" {
			break
		}
		detail = commandCollection(t, p, detail, "form.nextField", nil)
	}
	region = collectionRegion(t, detail)
	selected, _ := region.Selected()
	if name := selected.DetailFields()[region.FormField()].Name; name != "notes" {
		t.Fatalf("visual property motion stopped at %s", name)
	}
	edited := commandCollection(t, p, detail, "form.editText", nil)
	_, active := edited.Top().Page().FocusedLeaf()
	input, ok := active.Input()
	if !ok || input.Value() != "Before" {
		t.Fatalf("wrong editor target: %q", input.Value())
	}
	edited = listKeys(t, p, edited, "ctrl+u")
	edited = prototypeKey(t, p, edited, "paste", "After")
	detail = listKeys(t, p, edited, "enter")
	current, err := p.Records().Load(profile.Ref())
	if err != nil || current.Field("notes").DisplayText() != "After" {
		t.Fatalf("in-place edit did not persist: %v %v", current.Raw(), err)
	}
	picker := listKeys(t, p, detail, "g", "V")
	rows := collectionRegion(t, picker).Nav().VisibleItems().Items()
	var found bool
	for _, row := range rows {
		if row.Ref().ID == "show" && row.Title() != "Overview" {
			t.Fatalf("overview label: %s", row.Title())
		}
		if row.Ref().ID == "show.work" {
			found = true
			if row.Title() != "Work & Agents" || row.Field("description").IsZero() || row.Field("badge").DisplayText() != "current" {
				t.Fatalf("focus choice: %v", row.Raw())
			}
		}
	}
	if !found {
		t.Fatal("focus missing from view picker")
	}
	setSetting(t, p, "show.focusViews", false)
	detail, err = detail.ReloadTop()
	if err != nil {
		t.Fatal(err)
	}
	if views := collectionRegion(t, detail).AvailableViews(); !slices.Equal(views, []string{"show", "cards"}) {
		t.Fatalf("live opt-out: %v", views)
	}
	setSetting(t, p, "ui.showViewSwitcherDropdown", false)
	tree = p.UI().Project(detail)
	for _, node := range tree.Nodes() {
		if node.Props["viewSwitcherDropdown"] == true {
			t.Fatal("dropdown opt-out still shown")
		}
	}
	detail = listKeys(t, p, detail, "v")
	if collectionRegion(t, detail).ViewKey() != "cards" {
		t.Fatal("dropdown opt-out broke cycling")
	}
}
