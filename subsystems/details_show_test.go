package subsystems_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

type detailsNode struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Title    string         `json:"title"`
	Facts    map[string]any `json:"facts"`
	Props    map[string]any `json:"props"`
	Children []detailsNode  `json:"children"`
}

func detailsFixture(t *testing.T) (*subsystems.Prototype, values.Record, values.Record, values.Screen) {
	t.Helper()
	_, p := openPrototypeStore(t)
	linked, err := p.Records().Create("task", values.Map{"title": "Linked human title"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := p.Records().Create("task", values.Map{"title": "Inspected human title", "parent": linked.Ref(), "live": true,
		"description": "# Project notes\n\nA readable Markdown body.", "repo": "ofam/mtm",
		"extraDetail": "An undeclared property"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := p.UI().Open(rec.Route("show"))
	if err != nil {
		t.Fatal(err)
	}
	return p, rec, linked, p.UI().Mount(page)
}
func detailsKey(t *testing.T, p *subsystems.Prototype, s values.Screen, key, text string) values.Screen {
	t.Helper()
	next, _, _, err := p.Step(s, values.KeyEvent{Key: key, Text: text}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 70}})
	if err != nil {
		t.Fatal(err)
	}
	for _, toast := range next.Notifications() {
		if toast.Tone == "error" {
			t.Fatalf("key %q: %s", key, toast.Message)
		}
	}
	return next
}
func detailsField(t *testing.T, p *subsystems.Prototype, s values.Screen, name string) values.Screen {
	t.Helper()
	r, _ := s.Top().Page().FocusedRegion()
	rec, _ := r.Selected()
	for range len(rec.DetailFields()) + 1 {
		r, _ = s.Top().Page().FocusedRegion()
		if rec.DetailFields()[r.FormField()].Name == name {
			return s
		}
		s = detailsKey(t, p, s, "down", "")
	}
	t.Fatalf("property %s not reachable", name)
	return s
}
func detailsShowNode(t *testing.T, p *subsystems.Prototype, s values.Screen) detailsNode {
	t.Helper()
	layer := fmt.Sprintf("z%d/", s.Top().Z())
	for _, node := range p.UI().Project(s).Nodes() {
		if _, ok := node.Facts["layout"]; ok && node.Props["fieldNames"] != nil && strings.HasPrefix(node.ID, layer) {
			raw, err := json.Marshal(node)
			if err != nil {
				t.Fatal(err)
			}
			var projected detailsNode
			if err := json.Unmarshal(raw, &projected); err != nil {
				t.Fatal(err)
			}
			return projected
		}
	}
	t.Fatal("no reusable Show node")
	return detailsNode{}
}
func TestDetailsShowInspectorOrdering(t *testing.T) {
	p, rec, linked, _ := detailsFixture(t)
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "show.layout"})
	if err != nil {
		t.Fatal(err)
	}
	if setting.Field("value").Value != "dossier" {
		t.Fatal("dossier is not default")
	}
	t.Run("details", func(t *testing.T) {
		geometry := "details"
		if _, err := setting.Set("value", geometry); err != nil {
			t.Fatal(err)
		}
		page, err := p.UI().Open(rec.Route("show"))
		if err != nil {
			t.Fatal(err)
		}
		s := p.UI().Mount(page)
		node := detailsShowNode(t, p, s)
		if node.Facts["layout"] != geometry {
			t.Fatalf("opted-in layout = %v", node.Facts)
		}
		if node.Title != rec.Title() || strings.Contains(node.Title, rec.Ref().ID) {
			t.Fatalf("raw ID in heading: %s", node.Title)
		}
		var fields []string
		var sections []string
		chips := 0
		var walk func(detailsNode)
		walk = func(n detailsNode) {
			if name, ok := n.Facts["field"].(string); ok {
				fields = append(fields, name)
				if n.Facts["toggle"] == true {
					chips++
					text, _ := n.Props["text"].(string)
					if strings.ContainsAny(text, "[]") || !strings.HasPrefix(text, " ") || !strings.HasSuffix(text, " ") {
						t.Fatalf("unclean chip %q", text)
					}
					if name == "live" && n.Facts["active"] != true {
						t.Fatal("boolean chip not active")
					}
					if name == "starStatus" && n.Facts["active"] != false {
						t.Fatal("star chip not neutral")
					}
				}
				if name == "parent" {
					if len(n.Children) < 2 || n.Children[1].Props["text"] != "↗ "+linked.Title() {
						t.Fatalf("reference is not a human title: %+v", n)
					}
				}
			}
			if strings.Contains(n.ID, "/section/") {
				sections = append(sections, fmt.Sprint(n.Props["text"]))
			}
			for _, child := range n.Children {
				walk(child)
			}
		}
		walk(node)
		if chips < 2 {
			t.Fatal("missing chips")
		}
		for _, f := range rec.Fields() {
			if !slices.Contains(fields, f.Name) {
				t.Fatalf("omitted %s", f.Name)
			}
		}
		if !slices.Equal(sections, []string{"Core Fields", "References & Links", "Metadata", "Unset fields"}) {
			t.Fatalf("sections %v", sections)
		}
		for i, f := range rec.DetailFields() {
			if i < chips && !f.IsToggle() {
				t.Fatal("chips are not first")
			}
		}
		if _, err := p.Rendering().Paint(p.UI().Project(s), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 90}}); err != nil {
			t.Fatal(err)
		}
	})
}
func TestDetailsShowEditAndWalk(t *testing.T) {
	p, rec, linked, s := detailsFixture(t)
	s = detailsField(t, p, s, "starStatus")
	s = detailsKey(t, p, s, "enter", "")
	saved, err := p.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if saved.Field("starStatus").Value != "starred" {
		t.Fatal("chip did not toggle")
	}
	s = detailsField(t, p, s, "parent")
	r, _ := s.Top().Page().FocusedRegion()
	field := r.FormField()
	s = detailsKey(t, p, s, "enter", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ := r.Selected()
	if selected.Ref() != linked.Ref() || !slices.Equal(r.DetailTrail(), []string{rec.Title(), linked.Title()}) {
		t.Fatalf("walk: %s, %v", selected.Ref(), r.DetailTrail())
	}
	s = detailsKey(t, p, s, "backspace", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ = r.Selected()
	if selected.Ref() != rec.Ref() || r.FormField() != field {
		t.Fatal("back did not restore record and cursor")
	}
	s = detailsField(t, p, s, "id")
	s = detailsKey(t, p, s, "e", "")
	s = detailsKey(t, p, s, "ctrl+u", "")
	s = detailsKey(t, p, s, "paste", "renamed-details-record")
	s = detailsKey(t, p, s, "enter", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ = r.Selected()
	if selected.Ref().ID != "renamed-details-record" {
		t.Fatalf("metadata ID not editable: %s", selected.Ref())
	}
}
func TestDetailsModalRuntimePeerAndContext(t *testing.T) {
	p, rec, _, s := detailsFixture(t)
	origin := s
	subjects := origin.ResponderPath(nil)
	s = detailsKey(t, p, s, "g", "")
	s = detailsKey(t, p, s, "i", "")
	if s.Top().Z() != 1 || s.Top().Page().Route().View != "details_modal" {
		t.Fatal("g i did not open JSON overlay")
	}
	page := s.Top().Page()
	left, _ := page.FocusedRegion()
	if !strings.HasSuffix(left.ID(), "/context") {
		t.Fatal("focus did not start left")
	}
	rows := left.Nav().Items().Items()
	if len(rows) != len(subjects) {
		t.Fatalf("%d context rows for %d subjects", len(rows), len(subjects))
	}
	right, _ := page.RegionByID(page.ID() + "/details")
	selected, _ := right.Selected()
	if selected.Ref() != rows[0].Ref() || right.ViewKey() != "show" {
		t.Fatal("right is not reusable Show following context")
	}
	show := detailsShowNode(t, p, s)
	if show.Facts["layout"] != "details" {
		t.Fatalf("g i must pin Details over the current Show setting, got %v", show.Facts)
	}
	if names, ok := show.Props["fieldNames"].([]any); !ok || len(names) != len(selected.Fields()) {
		t.Fatalf("inspector properties do not cover the selected record: %v", show.Props["fieldNames"])
	}
	split := false
	for _, n := range p.UI().Project(s).Nodes() {
		if n.Kind == "split" && n.Ratio == .35 {
			split = true
		}
	}
	if !split {
		t.Fatal("35/65 split missing")
	}
	seen := map[string]bool{}
	for i, row := range rows {
		if row.Title() == "" || strings.Contains(row.Title(), row.Ref().ID) {
			t.Fatalf("context label leaks ID: %s", row.Title())
		}
		// Every context subject is an actual writable record through the page reader.
		live, err := page.Reader().Load(row.Ref())
		if err != nil {
			t.Fatal(err)
		}
		title := "Edited " + row.Kind()
		saved, err := live.Set("title", title)
		if err != nil {
			t.Fatalf("%s: %v", row.Ref(), err)
		}
		s = saved.ApplyScreen(s)
		p.UI().Runtime().Sync(s)
		fresh, err := page.Reader().Load(row.Ref())
		if err != nil || fresh.Title() != title {
			t.Fatalf("not live: %s %v", row.Ref(), err)
		}
		seen[row.Kind()] = true
		if i < len(rows)-1 {
			s = detailsKey(t, p, s, "down", "")
		}
		right, _ = s.Top().Page().RegionByID(page.ID() + "/details")
		chosen, _ := right.Selected()
		if i < len(rows)-1 && chosen.Ref() != rows[i+1].Ref() {
			t.Fatal("context selection did not update Show")
		}
	}
	for _, kind := range []string{"region", "ui.page", "screen", "app", rec.Kind()} {
		if !seen[kind] {
			t.Errorf("missing %s", kind)
		}
	}
	s = detailsKey(t, p, s, "esc", "")
	if s.Top().Z() != 0 {
		t.Fatal("overlay did not close")
	}
	if s.Title() != "Edited screen" || s.ApplicationTitle() != "Edited app" {
		t.Fatal("runtime edits did not survive modal close")
	}
	r, _ := s.Top().Page().FocusedRegion()
	if r.Title() != "Edited region" {
		t.Fatalf("region edit not applied: %s", r.Title())
	}
	// Native runtime state, not just descriptive fields, changes through Record.Set.
	runtime, err := s.Top().Page().Reader().Load(s.Ref())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := runtime.Set("width", 111)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ApplyScreen(s).Size().Width != 111 || p.UI().Runtime().Screen().Size().Width != 111 {
		t.Fatal("screen width did not change live")
	}
}

func TestDetailsFollowerWalkAndRuntimeIdentity(t *testing.T) {
	p, rec, linked, s := detailsFixture(t)
	s = detailsKey(t, p, s, "g", "")
	s = detailsKey(t, p, s, "i", "")
	page := s.Top().Page()
	left, _ := page.FocusedRegion()
	// The Show region is first in its own context path; select the stored record.
	for _, row := range left.Nav().Items().Items() {
		if row.Ref() == rec.Ref() {
			break
		}
		s = detailsKey(t, p, s, "down", "")
	}
	s = detailsKey(t, p, s, "tab", "")
	r, _ := s.Top().Page().FocusedRegion()
	if r.ViewKey() != "show" {
		t.Fatal("Tab did not enter shared Show panel")
	}
	s = detailsField(t, p, s, "parent")
	s = detailsKey(t, p, s, "enter", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ := r.Selected()
	if selected.Ref() != linked.Ref() {
		t.Fatal("following Show did not walk")
	}
	// Editing while drilled in changes the reader revision; it must keep the trail.
	s = detailsField(t, p, s, "starStatus")
	s = detailsKey(t, p, s, "enter", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ = r.Selected()
	if selected.Ref() != linked.Ref() || len(r.DetailTrail()) != 2 {
		t.Fatal("revision refresh lost reference trail")
	}
	s = detailsKey(t, p, s, "backspace", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ = r.Selected()
	if selected.Ref() != rec.Ref() {
		t.Fatal("follower back lost initial subject")
	}
	// The ordinary record pipeline edits the identity of a live region as well.
	peer := p.UI().Runtime()
	ref := r.Ref()
	live, err := page.Reader().Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := live.Set("id", "renamed-details-region")
	if err != nil {
		t.Fatal(err)
	}
	s = saved.ApplyScreen(s)
	peer.Sync(s)
	r, _ = s.Top().Page().FocusedRegion()
	if r.ID() != "renamed-details-region" {
		t.Fatal("live identity did not re-key focus")
	}
	if _, err := page.Reader().Load(saved.Record().Ref()); err != nil {
		t.Fatal(err)
	}
	old := s
	live = saved.Record()
	saved, err = live.Set("custom", values.Map{"nested": values.Map{"label": "original"}})
	if err != nil {
		t.Fatal(err)
	}
	props := saved.Record().Raw()
	props["custom"].(map[string]any)["nested"].(map[string]any)["label"] = "mutated"
	fresh, err := page.Reader().Load(live.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Raw()["custom"].(map[string]any)["nested"].(map[string]any)["label"] != "original" {
		t.Fatal("live runtime exposed mutable property state")
	}
	if old.Top().Page().FocusID() != s.Top().Page().FocusID() {
		t.Fatal("save mutated prior screen")
	}
}

func TestDetailsReusableInAuthoredSplit(t *testing.T) {
	p, rec, linked, _ := detailsFixture(t)
	_, err := p.Config().Create("page", values.Map{
		"id": "authored-details", "title": "Authored split",
		"regions": []any{
			values.Map{"id": "subjects", "title": "Subjects", "kind": "list", "viewKey": "table", "columns": []any{"title"}, "source": values.Map{"from": "query", "kind": "task"}},
			values.Map{"id": "preview", "title": "Details", "kind": "detail", "viewKey": "show", "follows": "subjects", "source": values.Map{"from": "record"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := p.UI().Open(values.Route{View: "authored-details"})
	if err != nil {
		t.Fatal(err)
	}
	s := p.UI().Mount(page)
	for range 2 {
		r, _ := s.Top().Page().FocusedRegion()
		selected, _ := r.Selected()
		if selected.Ref() == rec.Ref() {
			break
		}
		s = detailsKey(t, p, s, "down", "")
	}
	s = detailsKey(t, p, s, "tab", "")
	s = detailsField(t, p, s, "parent")
	s = detailsKey(t, p, s, "enter", "")
	r, _ := s.Top().Page().FocusedRegion()
	selected, _ := r.Selected()
	if selected.Ref() != linked.Ref() {
		t.Fatal("authored Show region needs feature-specific mode or page")
	}
	s = detailsKey(t, p, s, "backspace", "")
	r, _ = s.Top().Page().FocusedRegion()
	selected, _ = r.Selected()
	if selected.Ref() != rec.Ref() {
		t.Fatal("authored split lost its subject")
	}
	// The runtime peer is queryable through the same reader, with ordinary filters and pagination.
	rows, err := page.Reader().Query(values.QuerySpec{Kind: "screen", Where: values.Map{"id": "root"}, Page: values.NewPagination(1, 1)})
	if err != nil || rows.Len() != 1 || rows.TotalItems() != 1 {
		t.Fatalf("runtime query: %d %v", rows.Len(), err)
	}
}

func TestDetailsMetadataScrollsIntoView(t *testing.T) {
	p, rec, _, s := detailsFixture(t)
	s = detailsField(t, p, s, "id")
	_, frame, _, err := p.Step(s, values.KeyEvent{}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 85, Height: 14}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), rec.Ref().ID) {
		t.Fatalf("focused Metadata ID scrolled out of view:\n%s", frame.String())
	}
}

func TestDetailsKeyboardWalkMatchesVisualOrderMonotonically(t *testing.T) {
	p, _, _, s := detailsFixture(t)
	node := detailsShowNode(t, p, s)
	var visual []string
	var walk func(detailsNode)
	walk = func(n detailsNode) {
		if name, ok := n.Facts["field"].(string); ok {
			visual = append(visual, name)
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(node)

	var walked []string
	for range len(visual) {
		projected := detailsShowNode(t, p, s)
		focusTarget, _ := projected.Props["focusTarget"].(string)
		idx := strings.LastIndex(focusTarget, "/")
		if idx < 0 {
			t.Fatalf("unexpected focusTarget %q", focusTarget)
		}
		walked = append(walked, focusTarget[idx+1:])
		s = detailsKey(t, p, s, "down", "")
	}
	start := slices.Index(visual, walked[0])
	if start < 0 {
		t.Fatalf("current field %s is absent from %v", walked[0], visual)
	}
	want := append(slices.Clone(visual[start:]), visual[:start]...)
	if !slices.Equal(walked, want) {
		t.Fatalf("keyboard j/down order %v != visual Show order %v", walked, want)
	}
}

func TestRecordRedesignPropertyFocusAndEdit(t *testing.T) {
	for _, geometry := range []string{"dossier", "grid", "strip"} {
		t.Run(geometry, func(t *testing.T) {
			p, rec, _, _ := detailsFixture(t)
			setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "show.layout"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := setting.Set("value", geometry); err != nil {
				t.Fatal(err)
			}
			page, err := p.UI().Open(rec.Route("show"))
			if err != nil {
				t.Fatal(err)
			}
			s := p.UI().Mount(page)
			moveKey := "down"
			if geometry == "strip" {
				moveKey = "right"
			}
			visited := make(map[string]bool)
			for range len(rec.Fields()) {
				region, _ := s.Top().Page().FocusedRegion()
				selected, _ := region.Selected()
				f := selected.DetailFields()[region.FormField()]
				if visited[f.Name] {
					t.Fatalf("%s visited twice before all properties got focus", f.Name)
				}
				visited[f.Name] = true
				node := detailsShowNode(t, p, s)
				if node.Facts["layout"] != geometry || !focusedDetailsProperty(node, f.Name) {
					t.Fatalf("%s is not rendered as the focused property in %s", f.Name, geometry)
				}

				s = detailsKey(t, p, s, "e", "")
				focus, _ := s.Top().Page().FocusedRegion()
				input, hasInput := focus.Input()
				switch {
				case f.IsToggle():
					saved, err := p.Records().Load(rec.Ref())
					if err != nil {
						t.Fatal(err)
					}
					if got, want := saved.Field(f.Name).Value, f.ToggleValue(); got != want {
						t.Fatalf("%s toggle = %v, want %v", f.Name, got, want)
					}
				case hasInput:
					if input.Label() != f.DisplayLabel() {
						t.Fatalf("%s opened editor for %s", f.Name, input.Label())
					}
					s = detailsKey(t, p, s, "esc", "")
					focus, _ = s.Top().Page().FocusedRegion()
					if _, stillOpen := focus.Input(); stillOpen {
						s = detailsKey(t, p, s, "esc", "")
						focus, _ = s.Top().Page().FocusedRegion()
						if _, stillOpen := focus.Input(); stillOpen {
							t.Fatalf("%s editor did not dismiss", f.Name)
						}
					}
				case s.Top().Z() == 1:
					s = detailsKey(t, p, s, "esc", "")
				default:
					t.Fatalf("%s did not open an editor", f.Name)
				}
				s = detailsKey(t, p, s, moveKey, "")
			}
			if len(visited) != len(rec.Fields()) {
				t.Fatalf("only edited %d of %d properties", len(visited), len(rec.Fields()))
			}
		})
	}
}

func focusedDetailsProperty(node detailsNode, name string) bool {
	if node.Facts["field"] == name && node.Facts["selected"] == true {
		return true
	}
	return slices.ContainsFunc(node.Children, func(child detailsNode) bool {
		return focusedDetailsProperty(child, name)
	})
}
