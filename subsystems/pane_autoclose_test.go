package subsystems_test

import (
	"fmt"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPaneAutoCloseOnTerminalFrame(t *testing.T) {
	for _, tc := range []struct {
		name    string
		optOut  bool
		missing bool
	}{
		{name: "stopped frame"},
		{name: "daemon released the session", missing: true},
		{name: "opted out", optOut: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proto, pane, screen := mountPaneAutoCloseTabs(t, tc.optOut)
			id := pane.Ref().ID
			size := values.Size{Width: 80, Height: 24}
			buffer := values.NewTerminalBuffer(id, nil, nil, nil, size)
			screen, _ = stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(buffer.WithStatus("Shell", true, "", "")))
			stopped := buffer.WithStatus("Shell", false, "", "")
			if tc.missing {
				stopped = values.NewTerminalBuffer(id, nil, nil, nil, values.Size{}).
					WithStatus("", false, "", fmt.Sprintf("%v: %s", terminal.ErrNoPane, id))
			}
			next, effects := stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(stopped))
			checkPaneAutoCloseTabs(t, next, effects, id, !tc.optOut)
		})
	}
}

func TestPaneAutoCloseOnRecordRefresh(t *testing.T) {
	for _, tc := range []struct {
		name   string
		field  string
		value  string
		optOut bool
	}{
		{name: "dead", field: "runStatus", value: "dead"},
		{name: "legacy exited", field: "runStatus", value: "exited"},
		{name: "archived", field: "archiveStatus", value: "archived"},
		{name: "opted out", field: "archiveStatus", value: "archived", optOut: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proto, pane, screen := mountPaneAutoCloseTabs(t, tc.optOut)
			// The standalone terminal is inactive and no terminal frame was
			// received. A refresh should still prune it and the Portal tab.
			screen = screen.PrevTab()
			mustSet(t, pane, tc.field, tc.value)
			next, effects := stepPaneAutoClose(t, proto, screen, values.LayoutEvent{})
			checkPaneAutoCloseTabs(t, next, effects, pane.Ref().ID, !tc.optOut)
		})
	}
}

func TestPaneAutoCloseIgnoresUnconfirmedStoppedFrames(t *testing.T) {
	proto, pane, screen := mountPaneAutoCloseTabs(t, false)
	id := pane.Ref().ID
	blank := values.NewTerminalBuffer(id, nil, nil, nil, values.Size{})
	screen, effects := stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(blank))
	checkPaneAutoCloseTabs(t, screen, effects, id, false)

	screen, _ = stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(blank.WithStatus("Shell", true, "", "")))
	next, effects := stepPaneAutoClose(t, proto, screen,
		values.NewTerminalFrameEvent(blank.WithStatus("", false, "", "terminal: status: connection refused")))
	checkPaneAutoCloseTabs(t, next, effects, id, false)
}

func mountPaneAutoCloseTabs(t *testing.T, optOut bool) (*subsystems.Prototype, values.Record, values.Screen) {
	t.Helper()
	_, proto := openPrototypeStore(t)
	if optOut {
		setting := mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "pane.autoCloseOnExit"})
		mustSet(t, setting, "value", false)
	}
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell", "runStatus": "running"})
	portal, err := proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := proto.UI().Open(pane.Route("terminal"))
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(portal).OpenTargetTab("portal/focus", terminal).OpenTab(terminal)
	return proto, pane, screen
}

func stepPaneAutoClose(t *testing.T, proto *subsystems.Prototype, screen values.Screen, event values.InputEvent) (values.Screen, []values.Effect) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}
	next, _, effects, err := proto.Step(screen, event, target)
	if err != nil {
		t.Fatal(err)
	}
	return next, effects
}

func checkPaneAutoCloseTabs(t *testing.T, screen values.Screen, effects []values.Effect, paneID string, closed bool) {
	t.Helper()
	outer, inner := 2, 2
	wantDetach := 0
	if closed {
		outer, inner = 1, 1
		wantDetach = 1
	}
	if screen.Tabs().Len() != outer {
		t.Fatalf("outer tabs=%d, want %d", screen.Tabs().Len(), outer)
	}
	focus, _ := screen.Tabs().Pages()[0].RegionByID("portal/focus")
	if focus.InnerTabs().Len() != inner {
		t.Fatalf("Portal tabs=%d, want %d", focus.InnerTabs().Len(), inner)
	}
	if closed && (screen.ActiveRoute().View != "portal" || focus.InnerTabs().Active() != 0) {
		t.Fatal("closing the terminal did not return focus to Portal Home")
	}
	detach := 0
	for _, effect := range effects {
		if effect.Kind == "pty.detach" && effect.PaneID == paneID {
			detach++
		}
	}
	if detach != wantDetach {
		t.Fatalf("detach effects=%d, want %d: %+v", detach, wantDetach, effects)
	}
	notified := false
	for _, toast := range screen.Notifications() {
		if strings.Contains(toast.Message, "Pane exited — closed") && toast.Tone == "muted" {
			notified = true
		}
	}
	if notified != closed {
		t.Fatalf("exit toast present=%t, want %t", notified, closed)
	}
}

func TestAlreadyDeadPaneAutoClosesOnFirstMissingFrame(t *testing.T) {
	proto, pane, screen := mountPaneAutoCloseTabs(t, false)
	id := pane.Ref().ID
	// First frame reports the daemon already released the pane (no prior running frame).
	missing := values.NewTerminalBuffer(id, nil, nil, nil, values.Size{}).WithExited(true)
	next, effects := stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(missing))
	checkPaneAutoCloseTabs(t, next, effects, id, true)
}

func TestExitedPaneDropsInputModeSoNSpawnsShell(t *testing.T) {
	proto, pane, screen := mountPaneAutoCloseTabs(t, true)
	id := pane.Ref().ID
	// Enter terminal input mode while live, then receive an exited frame.
	live := values.NewTerminalBuffer(id, nil, nil, nil, values.Size{Width: 80, Height: 24}).WithStatus("Shell", true, "", "")
	screen, _ = stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(live))
	screen, _ = stepPaneAutoClose(t, proto, screen, values.KeyEvent{Key: "i", Text: "i"})
	if screen.TerminalInputPane() != id {
		t.Fatalf("TerminalInputPane = %q, want %q", screen.TerminalInputPane(), id)
	}
	dead := values.NewTerminalBuffer(id, nil, nil, nil, values.Size{}).WithExited(true)
	screen, _ = stepPaneAutoClose(t, proto, screen, values.NewTerminalFrameEvent(dead))
	if screen.TerminalInputPane() != "" {
		t.Fatalf("dead pane remained in TerminalInputPane=%q", screen.TerminalInputPane())
	}
	// Pressing i on an exited pane must not re-trap in input mode.
	screen, _ = stepPaneAutoClose(t, proto, screen, values.KeyEvent{Key: "i", Text: "i"})
	if screen.TerminalInputPane() != "" {
		t.Fatalf("i re-entered input mode on dead pane: %q", screen.TerminalInputPane())
	}
	// Pressing n immediately spawns a new shell instead of sending 'n' to the dead PTY.
	_, effects := stepPaneAutoClose(t, proto, screen, values.KeyEvent{Key: "n", Text: "n"})
	spawned := false
	for _, effect := range effects {
		if effect.Kind == "pty.spawn" {
			spawned = true
		}
		if effect.Kind == "pty.send" {
			t.Fatalf("n forwarded keystroke to dead pane: %+v", effects)
		}
	}
	if !spawned {
		t.Fatalf("n on dead pane did not emit pty.spawn: %+v", effects)
	}
}
