package actions_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestBindingResolvesAtomicCapabilityOnAnotherResponder(t *testing.T) {
	left := values.NewRegion(values.RegionSpec{ID: "left", Kind: values.RegionList, Nav: values.NewNav("Left", tasks(1))})
	right := values.NewRegion(values.RegionSpec{ID: "right", Kind: values.RegionList, Nav: values.NewNav("Right", tasks(1))})
	page := values.NewPage(values.PageSpec{ID: "example", Regions: []values.Region{left, right}})
	engine := actions.New(catalogOf(nil,
		bind("list", "", "page.focusNext", "x"),
		bind("list", "", "missing.action", "y"),
	), nil, nil)
	screen := screenOf(page)
	evaluation := engine.Evaluate(key("x"), screen)
	command := mustCommand(t, evaluation, "page.focusNext")
	if command.Owner != page.Ref() {
		t.Fatalf("command owner %v, want actual page owner %v", command.Owner, page.Ref())
	}
	run := engine.Execute(evaluation)
	if run.Err() != nil {
		t.Fatal(run.Err())
	}
	if got := run.Screen().Top().Page().FocusID(); got != right.ID() {
		t.Fatalf("focus %s, want %s", got, right.ID())
	}
	if missing := engine.Evaluate(key("y"), screen); missing.Ready() {
		t.Fatal("unavailable capability became executable")
	}
}

func TestCrossResponderBindingKeepsOverlayCapabilityOwner(t *testing.T) {
	base := listPage("base", 2)
	first := values.NewRegion(values.RegionSpec{ID: "modal.first", Kind: values.RegionList, Nav: values.NewNav("First", tasks(1))})
	second := values.NewRegion(values.RegionSpec{ID: "modal.second", Kind: values.RegionList, Nav: values.NewNav("Second", tasks(1))})
	modal := values.NewPage(values.PageSpec{ID: "modal", Regions: []values.Region{first, second}})
	engine := actions.New(catalogOf(nil, bind("list", "", "page.focusNext", "x")), nil, nil)
	screen := screenOf(base).Push(modal)
	evaluation := engine.Evaluate(key("x"), screen)
	command := mustCommand(t, evaluation, "page.focusNext")
	if command.Owner != modal.Ref() {
		t.Fatalf("owner %v, want nearest modal page %v", command.Owner, modal.Ref())
	}
	for _, responder := range evaluation.Chain().Path() {
		if responder.Ref() == base.Ref() || responder.Ref() == base.Regions()[0].Ref() {
			t.Fatalf("background responder escaped overlay boundary: %v", responder.Ref())
		}
	}
	run := engine.Execute(evaluation)
	if run.Err() != nil {
		t.Fatal(run.Err())
	}
	if run.Screen().Top().Page().FocusID() != second.ID() {
		t.Fatal("overlay action did not move focus within overlay")
	}
	if run.Screen().Layers()[0].Page().FocusID() != screen.Layers()[0].Page().FocusID() {
		t.Fatal("overlay action changed background page")
	}
}
