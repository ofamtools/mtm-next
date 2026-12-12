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
	s = listKeys(t, p, s, "v", "v", "v")
	s = listKeys(t, p, s, "enter", "j", "j", "l", "e")
	s = listKeys(t, p, s, "ctrl+u")
	s = prototypeKey(t, p, s, "paste", "Edited {{title}}")
	s = listKeys(t, p, s, "enter")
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
	s = listKeys(t, p, s, "h")
	check("› f11 · checklist.toggleItem")
	probe := func() { s = commandCollection(t, p, s, "designer.probe", values.Args{"value": "f11"}) }
	probe()
	check("f11 · checklist.toggleItem")
	s = listKeys(t, p, s, "d")
	check("binding:")
	check("template:checklist.item")
	check("checklist_item:")
	s = listKeys(t, p, s, "d", "u")
	check("› " + binding.Field("keys").DisplayText() + " · checklist.toggleItem")
	probe()
	check("f11 · unbound")
	s = listKeys(t, p, s, "R")
	check("› f11 · checklist.toggleItem")
	probe()
	check("f11 · checklist.toggleItem")
	s = listKeys(t, p, s, "x")
	check("› " + binding.Field("keys").DisplayText() + " · checklist.toggleItem")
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
