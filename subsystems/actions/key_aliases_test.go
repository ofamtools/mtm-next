package actions_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/values"
)

type aliasSettings map[string]any

func (aliasSettings) Bool(_ string, fallback bool) bool       { return fallback }
func (aliasSettings) String(_ string, fallback string) string { return fallback }
func (aliasSettings) Int(_ string, fallback int) int          { return fallback }
func (s aliasSettings) Map(key string) values.Map {
	if key != actions.KeyAliasesSetting {
		return nil
	}
	return values.Map(s)
}

var vimAliases = aliasSettings{"left": "h", "down": "j", "up": "k", "right": "l", "pgdown": "ctrl+f", "pgup": "ctrl+b"}

func aliasRules() []values.BindingRule {
	return []values.BindingRule{
		bind("list", "", "list.down", "j"),
		bind("list", "", "list.up", "k"),
		bind("list", "", "list.left", "h"),
		bind("list", "", "list.right", "l"),
		bind("list", "", "list.pageDown", "ctrl+f"),
		bind("list", "", "list.pageUp", "ctrl+b"),
		bind("list", "", "list.bottom", "g", "j"),
		bind("list", "", "list.nextPage", "right"),
		{NounKind: "text", Mode: "insert", Class: "printable", Verb: "text.insert"},
		bind("text", "insert", "text.charBack", "left"),
		{NounKind: "list", Mode: "picker", Class: "graphic", Verb: "picker.search", Capture: true},
		{NounKind: "terminal", Mode: "terminal-leader", Keys: []string{"h"}, Verb: "terminal.focusLeft"},
	}
}

func aliasEngine() *actions.Actions {
	step := func(rs values.RunState, _ values.Args) values.RunState { return rs }
	globals := map[string]actions.StepFunc{}
	for _, verb := range []string{"list.left", "list.right", "list.pageDown", "list.pageUp", "list.nextPage", "picker.search", "terminal.focusLeft", "text.charBack"} {
		globals[verb] = step
	}
	return actions.New(catalogOf(nil, aliasRules()...), nil, globals)
}

func aliasScreen(p values.Page, settings values.SettingsReader) values.Screen {
	return screenOf(p.WithSettings(settings))
}

func TestKeyAliasFallsBackToTargetBinding(t *testing.T) {
	eng := aliasEngine()
	screen := aliasScreen(withCursor(listPage("alias", 4), 1), vimAliases)
	for alias, verb := range map[string]string{"down": "list.down", "up": "list.up", "left": "list.left", "pgdown": "list.pageDown", "pgup": "list.pageUp"} {
		mustCommand(t, eng.Evaluate(key(alias), screen), verb)
	}
	// An explicit binding on the pressed key wins over its alias.
	mustCommand(t, eng.Evaluate(key("right"), screen), "list.nextPage")
	// A chord continues through an alias: g down is g j.
	pending := eng.Evaluate(key("g"), screen)
	if pending.Outcome() != values.OutcomePending {
		t.Fatalf("g = %v", pending.Outcome())
	}
	done := eng.Evaluate(key("down"), pending.Screen())
	mustCommand(t, done, "list.bottom")
	if !done.Screen().Chord().Idle() {
		t.Fatal("aliased chord left the chord pending")
	}
}

func TestKeyAliasStartsChordAndGuardsCycles(t *testing.T) {
	eng := aliasEngine()
	screen := aliasScreen(listPage("alias", 4), aliasSettings{"x": "g", "a": "b", "b": "a", "c": "c", "y": "z", "z": "j"})
	pending := eng.Evaluate(key("x"), screen)
	if pending.Outcome() != values.OutcomePending {
		t.Fatalf("aliased prefix = %v", pending.Outcome())
	}
	mustCommand(t, eng.Evaluate(key("j"), pending.Screen()), "list.bottom")
	mustCommand(t, eng.Evaluate(key("y"), screen), "list.down")
	for _, k := range []string{"a", "b", "c"} {
		if ev := eng.Evaluate(key(k), screen); ev.Ready() {
			t.Fatalf("cyclic alias %q matched", k)
		}
	}
}

func TestKeyAliasNeverTypesOrSearches(t *testing.T) {
	eng := aliasEngine()
	insert := aliasScreen(withFilterInput(listPage("alias", 4)), vimAliases)
	mustCommand(t, eng.Evaluate(key("left"), insert), "text.charBack")
	for _, k := range []string{"up", "down", "pgdown", "pgup"} {
		if cmd, _ := eng.Evaluate(key(k), insert).Command(); cmd.Verb == "text.insert" {
			t.Fatalf("%s typed into the input", k)
		}
	}
	region := values.NewRegion(values.RegionSpec{ID: "pick", Kind: values.RegionList, Mode: "picker", Nav: values.NewNav("Tasks", tasks(3))})
	picker := aliasScreen(values.NewPage(values.PageSpec{ID: "pick", Regions: []values.Region{region}}), vimAliases)
	mustCommand(t, eng.Evaluate(values.KeyEvent{Key: "h", Text: "h"}, picker), "picker.search")
	if ev := eng.Evaluate(key("left"), picker); ev.Ready() {
		t.Fatal("left searched the picker")
	}
}

func TestKeyAliasTerminalPassThroughAndLeader(t *testing.T) {
	eng := aliasEngine()
	region := values.NewRegion(values.RegionSpec{ID: "t.pty", Kind: values.RegionTerminal, PaneID: "p1"})
	page := values.NewPage(values.PageSpec{ID: "t", Regions: []values.Region{region}})
	live := aliasScreen(page, vimAliases).EnterFocusedTerminal("p1")
	for _, k := range []string{"left", "down", "up", "right", "pgdown", "pgup"} {
		if ev := eng.Evaluate(key(k), live); !ev.PassThrough() {
			t.Fatalf("%s in live terminal = %v, want PassThrough", k, ev.Outcome())
		}
	}
	leader := eng.Execute(eng.Evaluate(values.CommandEvent{Command: values.Command{Verb: "terminal.leader"}}, live))
	if leader.Failed() {
		t.Fatalf("enter leader mode: %v", leader.State().Err())
	}
	mustCommand(t, eng.Evaluate(key("left"), leader.Screen()), "terminal.focusLeft")
}

func TestKeyAliasOptOutAndAbsentSettings(t *testing.T) {
	eng := aliasEngine()
	for name, settings := range map[string]values.SettingsReader{"empty": aliasSettings{}, "absent": nil} {
		if ev := eng.Evaluate(key("down"), aliasScreen(listPage("alias", 4), settings)); ev.Ready() {
			t.Fatalf("%s settings aliased down", name)
		}
	}
}
