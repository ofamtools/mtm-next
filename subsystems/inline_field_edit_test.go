package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestFieldEditingHappensInPlaceNeverTopOfRegion(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	task := mustCreate(t, proto.Records(), "task", values.Map{
		"title":       "Original Title",
		"description": "Original body",
		"workStatus":  "open",
	})

	// 1. Edit form: editing title updates the active form field in place with zero top /input sibling.
	t.Run("edit-form", func(t *testing.T) {
		page, err := proto.UI().Open(values.Route{View: "edit", Ref: ptrRef(task.Ref())})
		if err != nil {
			t.Fatal(err)
		}
		screen := proto.UI().Mount(page)
		regionID := screen.Top().Page().FocusID()
		// Focus title field and enter edit mode.
		for range 12 {
			r, _ := screen.Top().Page().FocusedRegion()
			rec, _ := r.Selected()
			if fields := rec.Fields(); r.FormField() < len(fields) && fields[r.FormField()].Name == "title" {
				break
			}
			screen = listKeys(t, proto, screen, "j")
		}
		screen = listKeys(t, proto, screen, "enter")
		screen = prototypeKey(t, proto, screen, "paste", " + Live")

		tree := proto.UI().Project(screen)
		topInputID := "z0/" + regionID + "/input"
		var foundForm bool
		var formProps, formFacts map[string]any
		for _, n := range tree.Nodes() {
			if n.ID == topInputID {
				t.Fatalf("unexpected floating top-of-region input node %s on Edit form", topInputID)
			}
			if n.Kind == "form" && strings.HasSuffix(n.ID, regionID+"/view") {
				foundForm, formProps, formFacts = true, n.Props, n.Facts
			}
		}
		if !foundForm {
			t.Fatalf("missing KindForm node for region %s", regionID)
		}
		if formProps["editing"] != true {
			t.Fatalf("form missing editing=true: %+v", formProps)
		}
		if formFacts["inlineInput"] != true {
			t.Fatalf("form missing inlineInput=true: %+v", formFacts)
		}
		vals, _ := formProps["values"].(map[string]any)
		if got := vals["title"]; got != "Original Title + Live" {
			t.Fatalf("in-place form value = %q, want %q", got, "Original Title + Live")
		}

		// Enter saves cleanly and exits inline editing.
		saved := listKeys(t, proto, screen, "enter")
		reloaded := loadPrototypeRecord(t, proto, task.Ref())
		if got := reloaded.Field("title").DisplayText(); got != "Original Title + Live" {
			t.Fatalf("saved title = %q, want %q", got, "Original Title + Live")
		}
		if _, has := collectionRegion(t, saved).Input(); has {
			t.Fatalf("input remained open after Enter save")
		}
	})

	// 2. Show page across ALL 5 layouts: editing renders KindInput inside the focused property row.
	for _, layoutName := range []string{"dossier", "details", "classic", "ledger", "stacked"} {
		t.Run("show-"+layoutName, func(t *testing.T) {
			mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "show.layout"}), "value", layoutName)
			page, err := proto.UI().Open(values.Route{View: "show", Ref: ptrRef(task.Ref())})
			if err != nil {
				t.Fatal(err)
			}
			screen := listKeys(t, proto, proto.UI().Mount(page), "g", "g")
			regionID := screen.Top().Page().FocusID()
			// Focus description field.
			for range 20 {
				r, _ := screen.Top().Page().FocusedRegion()
				rec, _ := r.Selected()
				if fields := rec.DetailFields(); r.FormField() < len(fields) && fields[r.FormField()].Name == "description" {
					break
				}
				screen = listKeys(t, proto, screen, "j")
			}
			screen = listKeys(t, proto, screen, "e")
			screen = prototypeKey(t, proto, screen, "paste", " edited")

			tree := proto.UI().Project(screen)
			topInputID := "z0/" + regionID + "/input"
			wantFieldInputSuffix := "/description/input"
			var foundFieldInput bool
			var inputProps map[string]any
			for _, n := range tree.Nodes() {
				if n.ID == topInputID {
					t.Fatalf("layout=%s: unexpected floating top-of-region input node %s on Show", layoutName, topInputID)
				}
				if n.Kind == "input" && strings.HasSuffix(n.ID, wantFieldInputSuffix) {
					foundFieldInput, inputProps = true, n.Props
				}
			}
			if !foundFieldInput {
				t.Fatalf("layout=%s: missing in-place KindInput ending with %s", layoutName, wantFieldInputSuffix)
			}
			if !strings.HasSuffix(tree.FocusID(), wantFieldInputSuffix) {
				t.Fatalf("layout=%s: focusID = %q, want suffix %q", layoutName, tree.FocusID(), wantFieldInputSuffix)
			}
			if got, _ := inputProps["value"].(string); !strings.Contains(got, "edited") {
				t.Fatalf("layout=%s: in-place input value = %q, want edited text", layoutName, got)
			}
		})
	}
}

func ptrRef(r values.Ref) *values.Ref { return &r }

func TestScreenCloseTabClosesWindowAndPreservesLastTab(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	page, err := proto.UI().Open(proto.TasksRoute())
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page)
	if len(screen.Tabs().Pages()) != 1 {
		t.Fatalf("initial tabs = %d, want 1", len(screen.Tabs().Pages()))
	}

	// Open two more tabs: Explorer and About.
	screen = commandCollection(t, proto, screen, "app.openExplorer", nil)
	screen = commandCollection(t, proto, screen, "app.about", nil)
	if got := len(screen.Tabs().Pages()); got != 3 {
		t.Fatalf("tabs after opening 2 windows = %d, want 3", got)
	}
	if screen.ActiveRoute().View != "about" {
		t.Fatalf("active view = %q, want about", screen.ActiveRoute().View)
	}

	// ctrl+w q closes About and focuses Explorer.
	screen = listKeys(t, proto, screen, "ctrl+w", "q")
	if got := len(screen.Tabs().Pages()); got != 2 || screen.ActiveRoute().View != "explorer" {
		t.Fatalf("after ctrl+w q: tabs=%d view=%q, want 2 explorer", got, screen.ActiveRoute().View)
	}

	// g x closes Explorer and focuses Tasks.
	screen = listKeys(t, proto, screen, "g", "x")
	if got := len(screen.Tabs().Pages()); got != 1 || screen.ActiveRoute().Key() != proto.TasksRoute().Key() {
		t.Fatalf("after g x: tabs=%d route=%q, want 1 %s", got, screen.ActiveRoute().Key(), proto.TasksRoute().Key())
	}

	// Closing the last remaining window is a safe no-op.
	screen = listKeys(t, proto, screen, "ctrl+w", "q")
	if got := len(screen.Tabs().Pages()); got != 1 {
		t.Fatalf("closing last tab changed tab count to %d, want 1", got)
	}
}
