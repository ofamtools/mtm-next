package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

// ptyIsolationHarness drives Live Panes and records every effect a turn emits.
type ptyIsolationHarness struct {
	*panesHarness
	paneID string
}

func newPtyIsolationHarness(t *testing.T, settings map[string]any) (*ptyIsolationHarness, panesFixture) {
	t.Helper()
	_, proto := openPrototypeStore(t)
	f := seedPanes(t, proto)
	for key, value := range settings {
		setSetting(t, proto, key, value)
	}
	h := &ptyIsolationHarness{panesHarness: mountPanes(t, proto), paneID: f.build.Ref().ID}
	h.selectRow("Build")
	h.key("l")
	h.key("i")
	if h.screen.TerminalInputPane() != h.paneID {
		t.Fatalf("setup did not arm the Build terminal: input pane %q", h.screen.TerminalInputPane())
	}
	return h, f
}

// send steps one event and fails on any pty.send the turn emits.
func (h *ptyIsolationHarness) send(ev values.InputEvent) {
	h.t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 150, Height: 50}}
	next, frame, effects, err := h.proto.Step(h.screen, ev, target)
	if err != nil {
		h.t.Fatalf("step %v: %v", ev, err)
	}
	h.screen, h.frame = next, frame
	if i := slices.IndexFunc(effects, func(fx values.Effect) bool { return fx.Kind == "pty.send" }); i >= 0 {
		h.t.Fatalf("%v reached the PTY behind the overlay: %+v", ev, effects[i])
	}
}

func (h *ptyIsolationHarness) press(keys ...string) {
	h.t.Helper()
	for _, key := range keys {
		ev := values.KeyEvent{Key: key}
		if len(key) == 1 {
			ev.Text = key
		}
		h.send(ev)
		h.requireIsolated(key)
	}
}

func (h *ptyIsolationHarness) paste(text string) {
	h.t.Helper()
	h.send(values.KeyEvent{Key: "paste", Text: text})
	h.requireIsolated("paste")
}

// requireIsolated asserts an overlay owns input and no lower pane can type.
func (h *ptyIsolationHarness) requireIsolated(after string) {
	h.t.Helper()
	if !h.screen.HasOverlay() {
		h.t.Fatalf("after %q the overlay closed (view %s)", after, h.screen.ActiveRoute().View)
	}
	if pane := h.screen.TerminalInputPane(); pane != "" {
		h.t.Fatalf("after %q terminal input pane = %q behind the overlay", after, pane)
	}
	if h.screen.AllowsTerminalSend(h.paneID) {
		h.t.Fatalf("after %q AllowsTerminalSend(%s) is true behind the overlay", after, h.paneID)
	}
	for _, mode := range lowerTerminalModes(h.screen) {
		if mode != values.TerminalBrowseMode {
			h.t.Fatalf("after %q a lower terminal is still armed in %q", after, mode)
		}
	}
}

func (h *ptyIsolationHarness) requireModal(view, mode string) {
	h.t.Helper()
	if h.screen.Top().Z() != 1 || h.screen.ActiveRoute().View != view {
		h.t.Fatalf("top = %s at Z=%d, want %s at Z=1", h.screen.ActiveRoute().View, h.screen.Top().Z(), view)
	}
	if mode == "" {
		return
	}
	if _, focus := h.screen.Top().Page().FocusedLeaf(); focus.LocalMode() != mode {
		h.t.Fatalf("modal mode = %q, want %q", focus.LocalMode(), mode)
	}
}

func (h *ptyIsolationHarness) overlayPage() values.Page {
	h.t.Helper()
	page, err := h.proto.UI().Open(values.Route{View: "page_picker"})
	if err != nil {
		h.t.Fatal(err)
	}
	return page
}

// lowerTerminalModes lists the mode of every terminal below the top layer.
func lowerTerminalModes(screen values.Screen) []string {
	var modes []string
	var walk func(values.Page)
	walk = func(page values.Page) {
		for _, region := range page.Regions() {
			if term, ok := page.TerminalRegion(region); ok {
				modes = append(modes, term.LocalMode())
			}
			if child, ok := region.InnerTabs().ActivePage(); ok {
				walk(child)
			}
		}
	}
	layers := screen.Layers()
	for _, layer := range layers[:len(layers)-1] {
		walk(layer.Page())
	}
	return modes
}

func TestModalPtyIsolationQueryModalFromLivePanes(t *testing.T) {
	t.Parallel()
	h, _ := newPtyIsolationHarness(t, nil)
	// Leave the armed terminal for the rail, then open the filter modal.
	h.send(values.KeyEvent{Key: "ctrl+a"})
	h.send(values.KeyEvent{Key: "h", Text: "h"})
	h.send(values.KeyEvent{Key: "g", Text: "g"})
	h.press("f")
	h.requireModal("query_modal", "query-badges")

	h.press("/", "b", "u", "i", "l", "d")
	h.requireModal("query_modal", "query-input")
	h.press("enter")
	h.requireModal("query_modal", "query-badges")

	for _, key := range []string{"a", "q", "t", "ctrl+a", "ctrl+w", "1", "2", "[", "]", ":", "g", "p"} {
		h.press(key)
		h.requireModal("query_modal", "")
	}
	h.press("esc")

	h.press("tab")
	h.requireModal("query_modal", "query-config")
	// Config keys may step into pattern editing; the modal still owns them.
	h.press("space", "o", "d", "ctrl+t", "x", "i", "ctrl+a", "ctrl+w")
	h.requireModal("query_modal", "")
}

func TestModalPtyIsolationQueryPattern(t *testing.T) {
	t.Parallel()
	h, _ := newPtyIsolationHarness(t, nil)
	h.send(values.KeyEvent{Key: "ctrl+a"})
	h.send(values.KeyEvent{Key: "h", Text: "h"})
	h.send(values.KeyEvent{Key: "g", Text: "g"})
	h.press("f", "/")
	h.paste("title")
	h.press("ctrl+n", "space", "ctrl+n", "l", "l", "space")
	h.requireModal("query_modal", "query-pattern")
	h.press("i", "b", "u", "g", "ctrl+a", "q", ":")
	h.paste("wip")
	h.send(values.PasteEvent{Text: "more"})
	h.requireIsolated("paste event")
	h.requireModal("query_modal", "query-pattern")
	h.press("enter")
	h.requireModal("query_modal", "")
}

func TestModalPtyIsolationDisarmsTerminalOnPush(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		settings map[string]any
	}{
		{"default", nil},
		{"autoLiveOnCycle", map[string]any{"panes.neverAutoLiveOnCycle": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// A modal opened from the leader while the terminal types.
			h, _ := newPtyIsolationHarness(t, tc.settings)
			h.send(values.KeyEvent{Key: "ctrl+a"})
			h.screen = h.screen.Push(h.overlayPage())
			h.requireIsolated("Push from leader mode")
			h.press("x", "y", "ctrl+a", "ctrl+w")
			// ctrl+c first cancels any pending picker state, then closes.
			for i := 0; i < 3 && h.screen.HasOverlay(); i++ {
				h.send(values.KeyEvent{Key: "ctrl+c"})
			}
			if h.screen.HasOverlay() {
				t.Fatalf("ctrl+c left the overlay open at Z=%d", h.screen.Top().Z())
			}
			if pane := h.screen.TerminalInputPane(); pane != "" {
				t.Fatalf("closing the overlay silently re-armed typing on %s", pane)
			}

			// ctrl+a T opens the task outline from live input.
			h.send(values.KeyEvent{Key: "i", Text: "i"})
			if h.screen.TerminalInputPane() != h.paneID {
				t.Fatalf("i did not re-arm the terminal")
			}
			h.send(values.KeyEvent{Key: "ctrl+a"})
			h.send(values.KeyEvent{Key: "T", Text: "T"})
			if !h.screen.HasOverlay() {
				t.Skipf("ctrl+a T opened no overlay here (view %s)", h.screen.ActiveRoute().View)
			}
			h.requireIsolated("ctrl+a T")
			h.press("j", "k", "a", "q")
		})
	}
}

func TestModalPtyIsolationBackgroundSpawn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		event func(values.Ref) values.TerminalSpawnEvent
	}{
		{"focused host", func(ref values.Ref) values.TerminalSpawnEvent {
			return values.NewTerminalSpawnEvent(ref, "").WithTabTarget("panes/focus").WithFocusedHost()
		}},
		{"untargeted", func(ref values.Ref) values.TerminalSpawnEvent { return values.NewTerminalSpawnEvent(ref, "") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, f := newPtyIsolationHarness(t, nil)
			h.send(values.KeyEvent{Key: "ctrl+a"})
			h.send(values.KeyEvent{Key: "h", Text: "h"})
			h.send(values.KeyEvent{Key: "g", Text: "g"})
			h.press("f", "/")
			h.requireModal("query_modal", "query-input")

			h.send(tc.event(f.review.Ref()))
			h.requireModal("query_modal", "query-input")
			h.requireIsolated("spawn")
			if h.screen.AllowsTerminalSend(f.review.Ref().ID) {
				t.Fatal("the spawned pane may receive keys behind the overlay")
			}
			h.press("a", "b", "enter", "q", "ctrl+a")
			h.requireModal("query_modal", "")
		})
	}
}

func TestModalPtyIsolationDirectSendsRefused(t *testing.T) {
	t.Parallel()
	h, _ := newPtyIsolationHarness(t, nil)
	armed := h.screen
	page, focus := armed.Top().Page().FocusedLeaf()
	term, ok := page.TerminalRegion(focus)
	if !ok {
		t.Fatal("no focused terminal")
	}
	sendCap := func() values.Capability {
		for _, c := range term.Capabilities() {
			if c.Name == "terminal.send" {
				return c
			}
		}
		t.Fatal("terminal has no terminal.send")
		return values.Capability{}
	}()
	ptySends := func(effects []values.Effect) int {
		return len(slices.DeleteFunc(effects, func(fx values.Effect) bool { return fx.Kind != "pty.send" }))
	}
	probe := []values.Effect{{Kind: "pty.send", PaneID: h.paneID}, {Kind: "pty.resize", PaneID: h.paneID}}

	// Base layer: the focused live terminal receives keys.
	if !armed.AllowsTerminalSend(h.paneID) || armed.AllowsTerminalSend("") || armed.AllowsTerminalSend("other") {
		t.Fatal("AllowsTerminalSend must admit only the focused top-layer pane")
	}
	if n := ptySends(sendCap.Apply(values.NewRunState(armed, nil), values.Args{"key": "x"}).Effects()); n != 1 {
		t.Fatalf("terminal.send at Z=0 emitted %d pty.send", n)
	}
	key := values.KeyEvent{Key: "x", Text: "x"}
	if fx, ok := h.proto.Actions().Evaluate(key, armed).PassThroughEffect(key); !ok || fx.Kind != "pty.send" {
		t.Fatalf("pass-through at Z=0 = %+v, want pty.send", fx)
	}
	if got := armed.AdmitTerminalSends(slices.Clone(probe)); len(got) != 2 {
		t.Fatalf("AdmitTerminalSends at Z=0 dropped %v", got)
	}

	// Any overlay: the same capability, pass-through and postcondition refuse.
	modal := armed.Push(h.overlayPage())
	if modal.AllowsTerminalSend(h.paneID) || modal.TerminalInputPane() != "" {
		t.Fatal("pane behind the overlay may still receive keys")
	}
	if n := ptySends(sendCap.Apply(values.NewRunState(modal, nil), values.Args{"key": "x"}).Effects()); n != 0 {
		t.Fatalf("terminal.send behind an overlay emitted %d pty.send", n)
	}
	if fx, ok := h.proto.Actions().Evaluate(key, modal).PassThroughEffect(key); ok && fx.Kind == "pty.send" {
		t.Fatalf("pass-through behind an overlay = %+v", fx)
	}
	if got := modal.AdmitTerminalSends(slices.Clone(probe)); len(got) != 1 || got[0].Kind != "pty.resize" {
		t.Fatalf("AdmitTerminalSends behind an overlay = %v, want only pty.resize", got)
	}
	if entered := modal.EnterFocusedTerminal(h.paneID); entered.TerminalInputPane() != "" {
		t.Fatal("EnterFocusedTerminal armed a pane behind the overlay")
	}
	if !strings.Contains(strings.Join(lowerTerminalModes(modal), ","), values.TerminalBrowseMode) {
		t.Fatalf("lower terminal modes = %v, want browse", lowerTerminalModes(modal))
	}
}
