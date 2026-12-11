package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func relationCommand(t *testing.T, p *subsystems.Prototype, screen values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	next, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}}, target)
	if err != nil {
		t.Fatalf("%s: %v", verb, err)
	}
	return next
}

func reload(t *testing.T, p *subsystems.Prototype, rec values.Record) values.Record {
	t.Helper()
	fresh, err := p.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}

func wantToast(t *testing.T, screen values.Screen, want string) {
	t.Helper()
	for _, toast := range screen.Notifications() {
		if toast.Message == want {
			return
		}
	}
	t.Fatalf("toasts = %+v, want %q", screen.Notifications(), want)
}

func taskIndexScreen(t *testing.T, p *subsystems.Prototype) values.Screen {
	t.Helper()
	page, err := p.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}})
	if err != nil {
		t.Fatal(err)
	}
	return p.UI().Mount(page)
}

func TestRecordRelateUnrelateAndToggle(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Relate source"})
	note := mustCreate(t, p.Records(), "note", values.Map{"title": "Relate target"})
	screen := taskIndexScreen(t, p)

	screen = relationCommand(t, p, screen, "record.relate", values.Args{"from": task.Ref(), "to": note.Ref()})
	wantRelated(t, reload(t, p, task), "related", note)
	wantToast(t, screen, "Related "+task.Ref().String()+" —[related]→ "+note.Ref().String())
	if screen.StoreRev() != p.Records().Reader().Rev() {
		t.Fatalf("screen not refreshed: rev %d, store %d", screen.StoreRev(), p.Records().Reader().Rev())
	}

	screen = relationCommand(t, p, screen, "record.unrelate", values.Args{"from": task.Ref(), "to": note.Ref()})
	wantRelated(t, reload(t, p, task), "related")
	wantToast(t, screen, "Unrelated "+task.Ref().String()+" —[related]→ "+note.Ref().String())

	for _, step := range []struct {
		state string
		on    bool
	}{{"on", true}, {"on", true}, {"off", false}, {"toggle", true}, {"toggle", false}} {
		screen = relationCommand(t, p, screen, "record.relation.toggle", values.Args{
			"from": task.Ref(), "to": note.Ref(), "relation": "about", "state": step.state,
		})
		if step.on {
			wantRelated(t, reload(t, p, task), "about", note)
		} else {
			wantRelated(t, reload(t, p, task), "about")
		}
	}
}

func TestPressRRelatesThroughRecordAndKindPickers(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Pick source"})
	screen := taskIndexScreen(t, p)

	picker := listKeys(t, p, screen, "R")
	assertRouteLayer(t, picker, "crossref_picker", 1)

	// Switch the noun list to noun and pick the noun:pane record.
	picker = listKeys(t, p, picker, "shift+tab", "/")
	picker = prototypeKey(t, p, picker, "paste", "noun:noun")
	picker = listKeys(t, p, picker, "enter", "tab", "/")
	picker = prototypeKey(t, p, picker, "paste", "noun:pane")
	picker = listKeys(t, p, picker, "enter")
	selected, ok := collectionRegion(t, picker).Selected()
	if !ok || selected.Ref() != (values.Ref{Kind: "noun", ID: "pane"}) {
		t.Fatalf("record picker selected %v, want noun:pane", selected.Ref())
	}

	kinds := listKeys(t, p, picker, "enter")
	assertRouteLayer(t, kinds, "modal.picker", 1)
	if title := kinds.Top().Page().Title(); !strings.Contains(title, "Relation kind: "+task.Ref().String()+" → noun:pane") {
		t.Fatalf("kind picker title = %q", title)
	}
	if first, ok := collectionRegion(t, kinds).Selected(); !ok || first.Ref().ID != "related" {
		t.Fatalf("kind picker starts on %v, want related", first.Ref())
	}

	done := listKeys(t, p, kinds, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	edges, err := reload(t, p, task).Relations()
	if err != nil || len(edges) != 1 || edges[0].Kind != "related" || edges[0].Target != (values.Ref{Kind: "noun", ID: "pane"}) {
		t.Fatalf("task edges = %+v, %v; want related noun:pane", edges, err)
	}
}

func TestPressRCustomRelationKind(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Custom source"})
	other := mustCreate(t, p.Records(), "task", values.Map{"title": "Custom target"})
	screen := taskIndexScreen(t, p)

	picker := listKeys(t, p, screen, "R", "/")
	picker = prototypeKey(t, p, picker, "paste", "Custom target")
	kinds := listKeys(t, p, picker, "enter", "enter", "G", "enter")
	typed := prototypeKey(t, p, kinds, "paste", "mentors")
	done := listKeys(t, p, typed, "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "mentors", other)
}

func TestRelateDefaultKindSkipsKindPicker(t *testing.T) {
	_, p := openPrototypeStore(t)
	task := mustCreate(t, p.Records(), "task", values.Map{"title": "Fast source"})
	other := mustCreate(t, p.Records(), "task", values.Map{"title": "Fast target"})
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "relate.defaultKind"}), "value", "related")
	screen := taskIndexScreen(t, p)

	picker := listKeys(t, p, screen, "R", "/")
	picker = prototypeKey(t, p, picker, "paste", "Fast target")
	done := listKeys(t, p, picker, "enter", "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, task), "related", other)
}

func TestRelationGraphRRelatesFocusedNode(t *testing.T) {
	p, task, lane, _, _ := seedRelationGraphFixture(t)
	target := mustCreate(t, p.Records(), "note", values.Map{"title": "Graph relate target"})
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "relate.defaultKind"}), "value", "related")
	page, err := p.UI().Open(values.Route{View: "relation_graph", Ref: &[]values.Ref{task.Ref()}[0]})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, p, p.UI().Mount(page), "l")

	picker := listKeys(t, p, screen, "R")
	assertRouteLayer(t, picker, "crossref_picker", 1)
	picker = listKeys(t, p, picker, "shift+tab", "/")
	picker = prototypeKey(t, p, picker, "paste", "noun:note")
	picker = listKeys(t, p, picker, "enter", "tab", "/")
	picker = prototypeKey(t, p, picker, "paste", "Graph relate target")
	done := listKeys(t, p, picker, "enter", "enter")
	assertRouteLayer(t, done, screen.ActiveRoute().Key(), 0)
	wantRelated(t, reload(t, p, lane), "related", target)
	wantRelated(t, reload(t, p, task), "related")
}
