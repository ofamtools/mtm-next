package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

// Every overlay closes on ctrl+w, g w, g x and esc, with one tab or many.
func TestOverlayClosesOnWindowCloseKeys(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountPickerOrigin(t, proto)
	second, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	multi := origin.OpenTab(second)
	opens := map[string][]string{
		"page_picker":  {"g", "p"},
		"palette":      {":"},
		"confirm_quit": {"ctrl+q"},
	}
	closes := [][]string{{"ctrl+w"}, {"g", "w"}, {"g", "x"}, {"esc"}}
	for name, open := range opens {
		for label, base := range map[string]values.Screen{"one-tab": origin, "many-tabs": multi} {
			for _, keys := range closes {
				screen := listKeys(t, proto, base, open...)
				if screen.Top().Z() != 1 {
					t.Fatalf("%s/%s: open %v left Z=%d", name, label, open, screen.Top().Z())
				}
				screen = listKeys(t, proto, screen, keys...)
				if screen.Top().Z() != 0 || len(screen.Tabs().Pages()) != len(base.Tabs().Pages()) {
					t.Errorf("%s/%s: %v left Z=%d tabs=%d", name, label, keys, screen.Top().Z(), len(screen.Tabs().Pages()))
				}
			}
		}
	}
}

// With no overlay, ctrl+w closes the active tab; a single tab is left alone.
func TestWindowCloseKeysOnBase(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountPickerOrigin(t, proto)
	second, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	multi := origin.OpenTab(second)
	if got := len(listKeys(t, proto, multi, "ctrl+w").Tabs().Pages()); got != 1 {
		t.Errorf("ctrl+w on two tabs left %d", got)
	}
	if got := len(listKeys(t, proto, origin, "ctrl+w", "g", "w", "g", "x").Tabs().Pages()); got != 1 {
		t.Errorf("single tab changed: %d", got)
	}
}

// Text insert keeps ctrl+w as kill-word, never closing the modal.
func TestInsertKeepsCtrlWKillWord(t *testing.T) {
	t.Parallel()
	proto, _, alpha, _ := modalLockTasksFixture(t)
	screen := openEditField(t, proto, alpha, "title")
	ev := proto.Actions().Evaluate(values.KeyEvent{Key: "ctrl+w"}, screen)
	cmd, ok := ev.Command()
	if !ok || cmd.Verb != "text.killWordBack" {
		t.Fatalf("ctrl+w in insert = %+v", cmd)
	}
}

// The quit confirmation lists panes that are still running.
func TestConfirmQuitShowsRunningPanes(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	createPortalRecord(t, proto, "pane", values.Map{"title": "Build shell", "runStatus": "running"})
	createPortalRecord(t, proto, "pane", values.Map{"title": "Finished shell", "runStatus": "dead"})
	screen := listKeys(t, proto, mountPickerOrigin(t, proto), "ctrl+q")
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	_, frame, _, err := proto.Step(screen, values.LayoutEvent{}, target)
	if err != nil {
		t.Fatal(err)
	}
	text := frame.String()
	overlay := text[strings.Index(text, "Quit Matomeru?"):]
	if !strings.Contains(overlay, "Build shell") || strings.Contains(overlay, "Finished shell") {
		t.Fatalf("quit page does not list exactly the running panes:\n%s", text)
	}
	// Quit stays one keypress away: the choices keep focus.
	if got := screen.Top().Page().FocusedPath()[0].NounKind(); got != "verb" {
		t.Errorf("focus starts on %s, want the quit choices", got)
	}
}

// Inside an inner-tabs region ctrl+w still closes the inner tab.
func TestInnerTabsKeepCtrlWClosingInnerTab(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	active := seedPortalPane(t, proto, "active")
	scratch := createPortalRecord(t, proto, "pane", values.Map{"title": "Scratch terminal", "runStatus": "idle"})
	h := mountPortalV2(t, proto)
	h.keys("tab", "+")
	h.screen = choosePropertyRow(t, proto, h.screen, scratch.Title())
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(2, scratch.Title(), scratch.Ref())
	tabs := len(h.screen.Tabs().Pages())
	h.key("ctrl+w")
	h.step(values.LayoutEvent{})
	h.wantInnerTabs(1, active.pane.Title(), active.pane.Ref())
	if len(h.screen.Tabs().Pages()) != tabs {
		t.Errorf("ctrl+w closed a screen tab: %d -> %d", tabs, len(h.screen.Tabs().Pages()))
	}
}

// Overlays that close themselves through the shared close path leave the base
// tabs alone, even when several tabs are open.
func TestSelfClosingOverlaysKeepBaseTabs(t *testing.T) {
	t.Parallel()
	proto, origin, alpha, _ := modalLockTasksFixture(t)
	second, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	multi := origin.OpenTab(second)
	cases := map[string]func() (values.Screen, []string){
		"query apply": func() (values.Screen, []string) {
			return listKeys(t, proto, multi, "g", "f"), []string{"paste:title", "enter", "space", "enter"}
		},
		"field picker select": func() (values.Screen, []string) {
			edit := openEditField(t, proto, alpha, "workStatus")
			return edit.OpenTab(second), []string{"enter", "enter"}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			screen, keys := setup()
			tabs := len(screen.Tabs().Pages())
			for _, key := range keys {
				if text, ok := strings.CutPrefix(key, "paste:"); ok {
					screen = prototypeKey(t, proto, screen, "paste", text)
					continue
				}
				screen = listKeys(t, proto, screen, key)
			}
			if screen.Top().Z() != 0 {
				t.Errorf("overlay still open: Z=%d", screen.Top().Z())
			}
			if got := len(screen.Tabs().Pages()); got != tabs {
				t.Errorf("base tabs %d -> %d", tabs, got)
			}
		})
	}
}

// esc and ctrl+c never close a base tab; ctrl+c still clears a pending chord.
func TestCancelKeysLeaveBaseTabsAlone(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountPickerOrigin(t, proto)
	second, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	multi := origin.OpenTab(second)
	want := len(multi.Tabs().Pages())
	if got := len(listKeys(t, proto, multi, "esc").Tabs().Pages()); got != want {
		t.Errorf("esc with no overlay left %d tabs, want %d", got, want)
	}
	pending := listKeys(t, proto, multi, "g")
	if pending.Chord().Idle() {
		t.Fatal("g did not start a chord")
	}
	cleared := listKeys(t, proto, pending, "ctrl+c")
	if !cleared.Chord().Idle() || len(cleared.Tabs().Pages()) != want {
		t.Errorf("ctrl+c: chord idle=%v tabs=%d, want idle and %d", cleared.Chord().Idle(), len(cleared.Tabs().Pages()), want)
	}
}

// esc and ctrl+c close an open overlay; ctrl+c also clears a pending chord.
func TestCancelKeysCloseOverlay(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountPickerOrigin(t, proto)
	for _, key := range []string{"esc", "ctrl+c"} {
		screen := listKeys(t, proto, origin, ":")
		if screen.Top().Z() != 1 {
			t.Fatalf("palette left Z=%d", screen.Top().Z())
		}
		if got := listKeys(t, proto, screen, key).Top().Z(); got != 0 {
			t.Errorf("%s left Z=%d", key, got)
		}
	}
	quit := listKeys(t, proto, origin, "ctrl+q", "g")
	if quit.Chord().Idle() {
		t.Fatal("g did not start a chord in the modal")
	}
	cleared := listKeys(t, proto, quit, "ctrl+c")
	if !cleared.Chord().Idle() || cleared.Top().Z() != 1 {
		t.Errorf("ctrl+c mid-chord in modal: Z=%d idle=%v, want chord cleared and modal open", cleared.Top().Z(), cleared.Chord().Idle())
	}
}

// Choosing a command with no overlay open never closes a base tab.
func TestChooseOnBaseKeepsTabs(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	origin := mountPickerOrigin(t, proto)
	second, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	multi := origin.OpenTab(second)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	next, _, _, _ := proto.Step(multi, values.CommandEvent{Command: values.Command{Verb: "ui.commands.choose"}}, target)
	if got := len(next.Tabs().Pages()); got != len(multi.Tabs().Pages()) {
		t.Errorf("choose on base left %d tabs", got)
	}
}
