package subsystems_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestPanesChromeSideTerminal(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{"rail", "workspace", "terminal leader"} {
		t.Run(entry, func(t *testing.T) {
			_, proto := openPrototypeStore(t)
			fixture := seedPanes(t, proto)
			cwd := filepath.Join(t.TempDir(), "project")
			mustSet(t, fixture.build, "cwd", cwd)
			task, _ := fixture.build.Field("task").AsRef()
			h := mountPanes(t, proto)
			h.selectRow("Build")
			if entry != "rail" {
				h.key("l")
			}
			key := "alt+t"
			if entry == "terminal leader" {
				h.key("i")
				h.key("ctrl+a")
				key = "t"
			}
			host := workspaceRegion(t, h.focusPage(), "workspace")
			next, effects := collectionEvent(t, proto, h.screen, values.KeyEvent{Key: key, Text: key})
			h.screen = next
			spawn := slices.IndexFunc(effects, func(effect values.Effect) bool { return effect.Kind == "pty.spawn" })
			if spawn < 0 {
				_, leaf := h.screen.Top().Page().FocusedLeaf()
				t.Fatalf("%s did not launch from %s/%s: %v, facts %v, notifications %v",
					key, leaf.ID(), leaf.LocalMode(), effects, h.screen.BindingFacts(), h.screen.Notifications())
			}
			args := values.Args(effects[spawn].Payload)
			want := map[string]string{
				"tabTarget": host.ID(), "cwd": cwd, "project": fixture.alpha.Ref().String(), "task": task.String(),
				"role": "side-term", "parentPane": fixture.build.Ref().String(),
			}
			for name, expected := range want {
				if got := args.String(name, ""); got != expected {
					t.Errorf("launch %s = %q, want %q", name, got, expected)
				}
			}
			origin := args.String("originFocus", "")
			if origin == "" {
				t.Fatal("launch did not capture the original focus")
			}
			outcome := func(ref values.Ref, detail string) values.TerminalSpawnEvent {
				return values.NewTerminalSpawnEvent(ref, detail).WithTabTarget(host.ID()).WithOriginFocus(origin)
			}
			h.step(outcome(values.Ref{}, "shell could not start"))
			if got := workspaceRegion(t, h.focusPage(), "workspace").InnerTabs().Len(); got != 7 {
				t.Fatalf("failed launch changed the tab bar to %d tabs", got)
			}
			shell := createPortalRecord(t, proto, "pane", values.Map{
				"title": "Side terminal", "cwd": cwd, "parentPane": fixture.build.Ref(), "project": fixture.alpha.Ref(),
				"task": task, "runStatus": "running", "role": "side-term",
			})
			h.step(outcome(shell.Ref(), ""))
			tabs := func() values.TabBar { return workspaceRegion(t, h.focusPage(), "workspace").InnerTabs() }
			active, _ := tabs().ActivePage()
			if h.screen.Tabs().Len() != 1 || h.region("focus").InnerTabs().Len() != 1 || tabs().Len() != 8 ||
				active.Route().Ref == nil || *active.Route().Ref != shell.Ref() || h.screen.TerminalInputPane() != shell.Ref().ID {
				t.Fatalf("shell did not open as the active workspace tab: %s, mode pane %q", active.Route().Key(), h.screen.TerminalInputPane())
			}
			h.key("ctrl+a")
			h.key("d")
			h.key(")")
			if active, _ = tabs().ActivePage(); tabs().Active() != 0 || active.Route().Ref == nil || *active.Route().Ref != fixture.build.Ref() {
				t.Fatalf("next tab = %s, want original live terminal", active.Route().Key())
			}
			h.key("(")
			active, _ = tabs().ActivePage()
			if active.Route().Ref == nil || *active.Route().Ref != shell.Ref() || h.screen.TerminalInputPane() != "" {
				t.Fatalf("previous tab = %s, typing pane %q", active.Route().Key(), h.screen.TerminalInputPane())
			}

			// A graph refresh retains runtime tabs alongside configured tabs.
			mustSet(t, fixture.build, "title", "Build updated")
			h.step(values.LayoutEvent{})
			if got := tabs().Len(); got != 8 {
				t.Fatalf("workspace refresh retained %d tabs, want 8", got)
			}
		})
	}
}

func TestPanesChromeDetachRestoresInnerTabs(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	seedPanes(t, proto)
	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("l")
	host := func() values.Region { return workspaceRegion(t, h.focusPage(), "workspace") }
	for _, key := range []string{"d", "esc", "terminal.exitInput"} {
		t.Run(key, func(t *testing.T) {
			h.key("i")
			if h.screen.TerminalInputPane() == "" {
				t.Fatal("Live tab did not enter terminal input")
			}
			if key == "terminal.exitInput" {
				h.step(values.CommandEvent{Command: values.Command{Verb: key, Args: values.Args{"returnToTabRegion": true}}})
			} else {
				h.key("ctrl+a")
				h.key(key)
			}
			if h.screen.TerminalInputPane() != "" {
				t.Fatal("detach left the live screen in terminal input")
			}
			h.key(")")
			if got := host().InnerTabs().Active(); got != 1 {
				t.Fatalf("next after detach selected %d, want Recent", got)
			}
			h.key("(")
			if got := host().InnerTabs().Active(); got != 0 {
				t.Fatalf("previous after detach selected %d, want Live", got)
			}
		})
	}
}

func TestPanesChromeSideTerminalKeepsOriginWhileAnotherWorkspaceIsFocused(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	fixture := seedPanes(t, proto)
	h := mountPanes(t, proto)
	h.selectRow("Build")
	h.key("enter")
	h.key("l")
	build := workspaceRegion(t, h.focusPage(), "workspace")
	h.key("2")
	launched, effects := collectionEvent(t, proto, h.screen, values.KeyEvent{Key: "alt+t"})
	h.screen = launched
	index := slices.IndexFunc(effects, func(effect values.Effect) bool { return effect.Kind == "pty.spawn" })
	if index < 0 {
		_, leaf := h.screen.Top().Page().FocusedLeaf()
		t.Fatalf("side terminal launch missing from %s/%s: %v, facts %v, notifications %v",
			leaf.ID(), leaf.LocalMode(), effects, h.screen.BindingFacts(), h.screen.Notifications())
	}
	args := values.Args(effects[index].Payload)
	h.screen = h.screen.FocusRegion(h.region("nav").ID())
	h.selectRow("Review")
	h.key("l")
	review := workspaceRegion(t, h.focusPage(), "workspace")
	if build.ID() == review.ID() || args.String("tabTarget", "") != build.ID() {
		t.Fatalf("launch did not capture a pane-qualified workspace: Build %q Review %q payload %v", build.ID(), review.ID(), args)
	}
	shell := createPortalRecord(t, proto, "pane", values.Map{"title": "Side terminal", "parentPane": fixture.build.Ref(), "runStatus": "running"})
	h.step(values.NewTerminalSpawnEvent(shell.Ref(), "").WithTabTarget(build.ID()).WithOriginFocus(args.String("originFocus", "")))
	if active := h.focusPage().Route().Ref; active == nil || *active != fixture.review.Ref() || h.screen.TerminalInputPane() != "" {
		t.Fatalf("late launch changed the active workspace to %v / input %q", active, h.screen.TerminalInputPane())
	}
	for _, page := range h.region("focus").InnerTabs().Pages() {
		if ref := page.Route().Ref; ref != nil && *ref == fixture.build.Ref() {
			tabs := workspaceRegion(t, page, "workspace").InnerTabs()
			child := tabs.Pages()[tabs.Len()-1]
			if tabs.Len() != 8 || tabs.Active() != 1 || child.Route().Ref == nil || *child.Route().Ref != shell.Ref() {
				t.Fatalf("origin workspace did not retain Recent beside the new shell: active %d tabs %d last %s", tabs.Active(), tabs.Len(), child.Route().Key())
			}
			return
		}
	}
	t.Fatal("the origin workspace disappeared")
}

func TestPanesChromeSideTerminalLeaderRequiresWorkspace(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	fixture := seedPanes(t, proto)
	page, err := proto.UI().Open(fixture.build.Route("terminal"))
	if err != nil {
		t.Fatal(err)
	}
	h := &panesHarness{t: t, proto: proto, screen: proto.UI().Mount(page)}
	h.step(values.LayoutEvent{})
	h.key("i")
	h.key("ctrl+a")
	if h.screen.TerminalInputPane() != fixture.build.Ref().ID {
		t.Fatal("standalone terminal did not enter leader mode")
	}
	next, effects := collectionEvent(t, proto, h.screen, values.KeyEvent{Key: "t", Text: "t"})
	_, leaf := next.Top().Page().FocusedLeaf()
	if leaf.LocalMode() != values.TerminalLeaderMode ||
		slices.ContainsFunc(effects, func(effect values.Effect) bool { return effect.Kind == "pty.spawn" }) {
		t.Fatalf("standalone terminal leader handled side terminal: mode %q effects %v", leaf.LocalMode(), effects)
	}
}

func TestPanesChromeHeaderAcrossTabsAndOptOut(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	project := createPortalRecord(t, proto, "project", values.Map{"title": "Project owner"})
	task := createPortalRecord(t, proto, "task", values.Map{"title": "Task owner", "project": project.Ref()})
	pane := createPortalRecord(t, proto, "pane", values.Map{
		"title": "Build agent", "cwd": filepath.Join(home, "proj", "example"), "runStatus": "running",
		"task": task.Ref(), "project": project.Ref(), "harness": "codex", "model": "Astra",
		"thinking": "high", "mode": "workspace", "fast": true,
	})
	running := createPortalRecord(t, proto, "lane", values.Map{"title": "A running lane", "laneStatus": "running", "task": task.Ref()})
	if _, err := running.Relate("claim", pane.Ref()); err != nil {
		t.Fatal(err)
	}
	createPortalRecord(t, proto, "lane", values.Map{"title": "B done lane", "laneStatus": "done", "task": task.Ref()})
	h := mountPanes(t, proto)
	h.selectRow(pane.Title())
	h.key("l")
	labels := []string{"● Live", "Recent", "Turn Summaries", "Subagents & Jobs", "Artifacts", "Context"}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 150, Height: 50}, Theme: "default"}
	theme := proto.Rendering().Resolve(target.Theme)
	wantActive := chromeColor(t, "48", theme.Tone("badge.accent").Bg)
	wantInactive := chromeColor(t, "48", theme.Tone("badge.off").Bg)
	for i, title := range labels {
		h.key(fmt.Sprint(i + 1))
		_, frame, _, err := proto.Step(h.screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		host := workspaceRegion(t, h.focusPage(), "workspace")
		strip, identity, badges, laneRows := chromeFrameLines(t, frame, host.ID(), 2)
		activeBadge := regexp.MustCompile("\x1b\\[[0-9;]*" + wantActive + "(;[0-9]+)*m " + regexp.QuoteMeta(title) + " ")
		if !activeBadge.MatchString(strip) {
			t.Errorf("tab %q lacks the active background %q: %q", title, wantActive, strip)
		}
		if !strings.Contains(strip, wantInactive) {
			t.Errorf("tab strip lacks the inactive background %q: %q", wantInactive, strip)
		}
		for _, text := range []string{"Build agent", "~/proj/example"} {
			if !strings.Contains(identity, text) || strings.Count(identity, text) != 1 {
				t.Errorf("tab %q identity row should show %q once: %q", title, text, identity)
			}
		}
		if strings.Contains(identity, " ▶ ") || !strings.Contains(laneRows[0], " ▶ ") ||
			!strings.Contains(laneRows[0], running.Title()) || !strings.Contains(laneRows[1], "B done lane") {
			t.Errorf("tab %q should render each lane swatch beside its root title: %q / %q", title, identity, laneRows)
		}
		wantRunningBg := chromeColor(t, "48", theme.Tone("info").Fg)
		wantDoneBg := chromeColor(t, "48", theme.Tone("success").Fg)
		wantGlyphFg := chromeColor(t, "38", theme.Tone("swatch.glyph").Fg)
		for name, code := range map[string]string{"running bg": wantRunningBg, "done bg": wantDoneBg, "dark glyph fg": wantGlyphFg} {
			if !strings.Contains(strings.Join(laneRows, "\n"), code) {
				t.Errorf("tab %q lane swatch missing %s %q: %q", title, name, code, laneRows)
			}
		}
		for _, text := range []string{"codex", "Astra", "Thinking high", "Mode workspace", "Fast true", "running"} {
			if !strings.Contains(badges, text) {
				t.Errorf("tab %q badge row missing %q: %q", title, text, badges)
			}
		}
	}

	setSetting(t, proto, "panes.badgeTabStyle", false)
	h.key("1")
	if text := h.frame.String(); !strings.Contains(text, "[● Live *]") || !strings.Contains(text, "Thinking high") {
		t.Fatalf("plain tabs or independent header missing after badge opt-out:\n%s", text)
	}
	setSetting(t, proto, "panes.showWorkspaceHeader", false)
	setSetting(t, proto, "panes.badgeTabStyle", true)
	h.step(values.LayoutEvent{})
	if text := h.frame.String(); strings.Contains(text, "Thinking high") || strings.Contains(text, "[● Live *]") || !strings.Contains(text, "Turn Summaries") {
		t.Fatalf("header opt-out or independent badge tabs failed:\n%s", text)
	}
}

func chromeColor(t *testing.T, channel, color string) string {
	t.Helper()
	var r, g, b uint8
	if _, err := fmt.Sscanf(color, "#%02x%02x%02x", &r, &g, &b); err != nil {
		t.Fatalf("invalid theme color %q: %v", color, err)
	}
	return fmt.Sprintf("%s;2;%d;%d;%d", channel, r, g, b)
}

func chromeFrameLines(t *testing.T, frame values.Frame, hostID string, laneLines int) (string, string, string, []string) {
	t.Helper()
	rects := frame.Layout().Rects()
	suffix := func(part string) values.Rect {
		for id, rect := range rects {
			if strings.HasSuffix(id, hostID+part) {
				return rect
			}
		}
		t.Fatalf("rendered frame has no node with suffix %s", hostID+part)
		return values.Rect{}
	}
	tab := suffix("/inner-tabs")
	header := suffix("/tab-header")
	content := suffix("/content-frame")
	if tab.H != 1 || header.Y != tab.Y+1 || header.H != 2+laneLines || content.Y != header.Y+header.H {
		t.Fatalf("chrome geometry: strip %+v header %+v frame %+v", tab, header, content)
	}
	lines := frame.Lines()
	return lines[tab.Y], lines[header.Y], lines[header.Y+1], lines[header.Y+2 : header.Y+header.H]
}
