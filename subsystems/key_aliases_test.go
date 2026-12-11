package subsystems_test

import (
	"reflect"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

var defaultKeyAliases = [][2]string{{"left", "h"}, {"down", "j"}, {"up", "k"}, {"right", "l"}, {"pgdown", "ctrl+f"}, {"pgup", "ctrl+b"}}

func aliasKey(key string) values.KeyEvent {
	ev := values.KeyEvent{Key: key}
	if len(key) == 1 {
		ev.Text = key
	}
	return ev
}

// sameAsTarget requires alias to evaluate exactly as target does on screen.
func sameAsTarget(t *testing.T, p *subsystems.Prototype, screen values.Screen, where, alias, target string) {
	t.Helper()
	got, want := p.Actions().Evaluate(aliasKey(alias), screen), p.Actions().Evaluate(aliasKey(target), screen)
	gotCmd, _ := got.Command()
	wantCmd, _ := want.Command()
	if got.Outcome() != want.Outcome() || gotCmd.Verb != wantCmd.Verb || gotCmd.Owner != wantCmd.Owner || !reflect.DeepEqual(gotCmd.Args, wantCmd.Args) {
		t.Errorf("%s: %s = %v %s %v, %s = %v %s %v", where, alias, got.Outcome(), gotCmd.Verb, gotCmd.Args, target, want.Outcome(), wantCmd.Verb, wantCmd.Args)
	}
}

func setKeyAliases(t *testing.T, p *subsystems.Prototype, aliases map[string]any) {
	t.Helper()
	mustSet(t, mustLoad(t, p.Config(), values.Ref{Kind: "setting", ID: "keys.aliases"}), "value", aliases)
}

func aliasListScreen(p *subsystems.Prototype, mode string) values.Screen {
	spec := values.RegionSpec{ID: "rows", Kind: values.RegionList, ViewKey: "table", Nav: values.NewNav("Rows", vimRows("Alpha", "Beta", "Gamma"))}
	if mode != "" {
		spec.Mode, spec.BaseMode, spec.ViewKey = mode, "browse", "picker"
	}
	return p.UI().Mount(values.NewPage(values.PageSpec{ID: "alias", Regions: []values.Region{values.NewRegion(spec)}}))
}

func TestKeyAliasesMatchVimKeysEverywhere(t *testing.T) {
	p, _, _, show := detailsFixture(t)
	modalProto, modal := detailsFocusModal(t)
	pickerHintsSetting(t, p, true)
	pickerHintsSetting(t, modalProto, true)
	screens := map[string]values.Screen{
		"browse list":  aliasListScreen(p, ""),
		"picker":       aliasListScreen(p, "picker"),
		"details show": show,
		"graph":        detailsKey(t, p, detailsKey(t, p, show, "g", "g"), "G", "G"),
	}
	for where, screen := range screens {
		for _, pair := range defaultKeyAliases {
			sameAsTarget(t, p, screen, where, pair[0], pair[1])
			pending := p.Actions().Evaluate(aliasKey("g"), screen)
			if pending.Outcome() == values.OutcomePending {
				sameAsTarget(t, p, pending.Screen(), where+" after g", pair[0], pair[1])
			}
		}
	}
	for _, pair := range defaultKeyAliases {
		sameAsTarget(t, modalProto, modal, "details modal", pair[0], pair[1])
	}
	list := screens["browse list"]
	for key, verb := range map[string]string{"left": "page.focusLeft", "down": "list.down", "right": "page.focusRight", "pgdown": "list.pageDown", "pgup": "list.pageUp"} {
		if cmd, ok := p.Actions().Evaluate(aliasKey(key), list).Command(); !ok || cmd.Verb != verb {
			t.Errorf("%s ran %q, want %s", key, cmd.Verb, verb)
		}
	}
}

func TestKeyAliasesKeepInsertEditingAndTerminalInput(t *testing.T) {
	_, p := openPrototypeStore(t)
	page := aliasListScreen(p, "").Top().Page()
	insert := p.UI().Mount(page.UpdateRegion("rows", values.Region.OpenFilter))
	insert = vimStep(t, p, insert, "a", "b")
	for key, verb := range map[string]string{"left": "text.charBack", "right": "text.charForward", "up": "text.historyPrev", "down": "text.historyNext"} {
		if cmd, ok := p.Actions().Evaluate(aliasKey(key), insert).Command(); !ok || cmd.Verb != verb {
			t.Errorf("insert %s ran %q, want %s", key, cmd.Verb, verb)
		}
	}
	typed := vimStep(t, p, insert, "left", "right", "up", "down", "pgdown", "pgup")
	region, _ := typed.Top().Page().FocusedRegion()
	if input, ok := region.Input(); !ok || input.Value() != "ab" {
		t.Fatalf("aliased keys changed the input to %q", input.Value())
	}

	pane, err := p.Records().Create("pane", values.Map{"title": "Agent pane"})
	if err != nil {
		t.Fatal(err)
	}
	paneRef := pane.Ref()
	open := func(mode string) values.Screen {
		termPage, err := p.UI().Open(values.Route{View: "terminal", Ref: &paneRef, Params: values.Map{"mode": mode}})
		if err != nil {
			t.Fatal(err)
		}
		return p.UI().Mount(termPage)
	}
	for _, pair := range defaultKeyAliases {
		if ev := p.Actions().Evaluate(aliasKey(pair[0]), open(values.TerminalInputMode)); !ev.PassThrough() {
			t.Errorf("live terminal %s = %v, want PassThrough", pair[0], ev.Outcome())
		}
		sameAsTarget(t, p, open(values.TerminalLeaderMode), "terminal leader", pair[0], pair[1])
	}
	if cmd, ok := p.Actions().Evaluate(aliasKey("left"), open(values.TerminalLeaderMode)).Command(); !ok || cmd.Verb != "terminal.focusLeft" {
		t.Errorf("leader left ran %q", cmd.Verb)
	}
}

func TestKeyAliasesSettingIsLive(t *testing.T) {
	_, p := openPrototypeStore(t)
	verb := func(key string) string {
		cmd, _ := p.Actions().Evaluate(aliasKey(key), aliasListScreen(p, "")).Command()
		return cmd.Verb
	}
	if got := verb("pgdown"); got != "list.pageDown" {
		t.Fatalf("default pgdown ran %q", got)
	}
	setKeyAliases(t, p, map[string]any{})
	if got := verb("pgdown"); got != "" {
		t.Fatalf("opted-out pgdown ran %q", got)
	}
	setKeyAliases(t, p, map[string]any{"f5": "j"})
	if got := verb("f5"); got != "list.down" {
		t.Fatalf("custom alias ran %q", got)
	}
}
