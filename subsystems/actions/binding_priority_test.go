package actions_test

import (
	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/values"
	"testing"
)

func TestBindingPriority(t *testing.T) {
	for _, priority := range []int{0, 10} {
		exact := bind("list", "", "list.down", "j")
		exact.Capture = true
		capture := values.BindingRule{NounKind: "list", Class: "graphic", Verb: "picker.search", Capture: true, Priority: priority, When: "!event.bindingReplay"}
		engine := actions.New(catalogOf(nil, exact, capture), nil, nil)
		screen := screenOf(listPage("priority", 3))
		want := "list.down"
		if priority > 0 {
			want = "picker.search"
		}
		mustCommand(t, engine.Evaluate(key("j"), screen), want)
		mustCommand(t, engine.Evaluate(values.KeyEvent{Key: "j", BindingReplay: true}, screen), "list.down")
	}
}

func TestBindingPriorityFallbackPreservesAncestorKeys(t *testing.T) {
	fallback := values.BindingRule{NounKind: "list", Class: "graphic", Verb: "picker.search", Priority: -1}
	exact := bind("page", "", "page.close", "T")
	chord := bind("page", "", "page.close", "g", "B")
	engine := actions.New(catalogOf(nil, fallback, exact, chord), nil, nil)
	screen := screenOf(listPage("priority", 3))
	mustCommand(t, engine.Evaluate(key("T"), screen), "page.close")
	prefix := engine.Evaluate(key("g"), screen)
	if prefix.Outcome() != values.OutcomePending {
		t.Fatalf("ancestor chord prefix=%v", prefix.Outcome())
	}
	mustCommand(t, engine.Evaluate(key("B"), prefix.Screen()), "page.close")
	mustCommand(t, engine.Evaluate(key("λ"), screen), "picker.search")
}
