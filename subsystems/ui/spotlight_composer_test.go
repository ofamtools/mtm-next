package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

func TestSpotlightComposerProjection(t *testing.T) {
	const refID = "deadc0de1122"
	cfg := values.ComposerConfig{Modes: []values.ComposerMode{
		{ID: "first", Label: "First", SubmitVerb: "sample.first", Fields: []values.ComposerField{
			{Name: "ref", Label: "Owner", Type: "ref"},
			{Name: "enabled", Label: "Enabled", Type: "bool", Slot: values.ComposerSlot{Col: 1}},
			{Name: "title", Label: "Title", Type: "string", Slot: values.ComposerSlot{Col: 2}},
			{Name: "directory", Label: "Directory", Type: "path", Slot: values.ComposerSlot{Row: 1}},
			{Name: "kind", Label: "Kind", Type: "enum", Enum: []string{"One", "Two"}, Slot: values.ComposerSlot{Row: 1, Col: 1}},
			{Name: "tags", Label: "Tags", Type: "multi", Enum: []string{"Fast", "Careful"}, Slot: values.ComposerSlot{Row: 1, Col: 2}},
			{Name: "notes", Label: "Notes", Type: "markdown", Slot: values.ComposerSlot{Row: 2, Span: 3}},
		}},
		{ID: "second", Label: "Second", SubmitVerb: "sample.second"},
	}}
	c := values.NewSpotlightComposer(cfg, values.Map{"ref": refID}, values.Map{"ref": "Ada"})
	c = c.WithChoices("ref", []values.CompletionChoice{{Value: refID, Label: "Ada"}})
	for _, size := range []values.Size{{Width: 120, Height: 36}, {Width: 80, Height: 26}} {
		t.Run(fmt.Sprintf("%dx%d", size.Width, size.Height), func(t *testing.T) {
			project := func(c values.SpotlightComposer) (ochazukeui.ViewNode, string) {
				t.Helper()
				region := values.NewRegion(values.RegionSpec{ID: "composer", Kind: values.RegionDetail, ViewKey: "spotlight-composer"}).WithComposer(c)
				page := values.NewPage(values.PageSpec{ID: "compose", Title: "Compose", Regions: []values.Region{region}, OverlayWidthPct: 88, OverlayHeightPct: 84})
				screen := values.NewScreen(values.NewPage(values.PageSpec{ID: "home"}), "", size).Push(page)
				tree := NewProjector(NewViewRegistry(nil), nil).Project(screen)
				return tree.Root(), tree.FocusID()
			}
			frame := func(root ochazukeui.ViewNode, focus string) string {
				image, _ := ochazukeui.Render(root, ochazukeui.Theme{}, focus, size.Width, size.Height)
				return image.ANSI
			}
			root, focus := project(c)
			modeImage := frame(root, focus)
			if !strings.Contains(modeImage, "● First") || !strings.Contains(modeImage, "○ Second") {
				t.Fatalf("mode chooser missing mode pills\n%s", modeImage)
			}
			composer := c.SelectMode(0).SelectField("enabled").CommitFieldValue(false, "")
			pick, pickFocus := project(composer)
			edit, editFocus := project(composer.SelectField("notes"))
			pickImage := frame(pick, pickFocus)
			next, nextFocus := project(composer)
			if again := frame(next, nextFocus); again != pickImage {
				t.Fatal("projection is nondeterministic")
			}
			if strings.Contains(pickImage, refID) || !strings.Contains(pickImage, "Ada (default)") || !strings.Contains(pickImage, "Launch (ctrl+s)") {
				t.Fatalf("field picker displays incorrect values or footer\n%s", pickImage)
			}
			id := values.RegionNodeID(1, "composer") + "/view"
			slot, ok := findNode(pick, id+"/slots/ref")
			if !ok || len(slot.Actions) != 1 || slot.Actions[0].Command != "composer.pickField" || slot.Actions[0].Args["field"] != "ref" {
				t.Fatalf("slot lacks its pick-field action: %+v", slot)
			}
			_, pickGeometry := ochazukeui.Render(pick, ochazukeui.Theme{}, pickFocus, size.Width, size.Height)
			_, editGeometry := ochazukeui.Render(edit, ochazukeui.Theme{}, editFocus, size.Width, size.Height)
			if got := pickGeometry.Rects["z1"]; got.W != size.Width*88/100 || got.H != size.Height*84/100 {
				t.Fatalf("overlay geometry = %+v", got)
			}
			pickSlot, editSlot := pickGeometry.Rects[id+"/slots/notes"], editGeometry.Rects[id+"/slots/notes"]
			if pickSlot.H != 2 || pickSlot != editSlot {
				t.Fatalf("fixed slot moved while switching editors: %+v vs %+v", pickSlot, editSlot)
			}
			if a, b := pickGeometry.Rects[id+"/slots/enabled"], pickGeometry.Rects[id+"/slots/kind"]; a.X != b.X || a.W != b.W || a.H != 2 {
				t.Fatalf("slot column did not stay aligned: %+v vs %+v", a, b)
			}
			third := pickGeometry.Rects[id+"/slots/title"]
			if third.X+third.W != pickSlot.X+pickSlot.W {
				t.Fatalf("third column and full-width slot end at different edges: %+v vs %+v", third, pickSlot)
			}
			input, ok := findNode(edit, editFocus)
			if !ok || input.Props["multiline"] != true {
				t.Fatalf("markdown editor does not own focus or allow line breaks: %+v", input)
			}
		})
	}
}

func TestOverlayPageSizingFromConfig(t *testing.T) {
	var cfg values.PageConfig
	if err := json.Unmarshal([]byte(`{"id":"overlay","presentation":"overlay","overlayWidthPct":88,"overlayHeightPct":84}`), &cfg); err != nil {
		t.Fatal(err)
	}
	assembler := PageAssembler{config: cfg, route: values.Route{View: "overlay"}}
	page := values.NewPage(assembler.pageSpec(nil))
	if page.OverlayWidthPct() != 88 || page.OverlayHeightPct() != 84 {
		t.Fatalf("page lost overlay sizing: %d×%d", page.OverlayWidthPct(), page.OverlayHeightPct())
	}
	defaults := &settingsSnapshot{modalFixedSize: true, modalWidthPct: 70, modalHeightPct: 64}
	widthOnly := values.NewPage(values.PageSpec{OverlayWidthPct: 88})
	props := pageOverlayProps(widthOnly, defaults)
	if props["widthPct"] != 88 || props["heightPct"] != 64 {
		t.Fatalf("per-axis override discarded inherited height: %v", props)
	}
}
