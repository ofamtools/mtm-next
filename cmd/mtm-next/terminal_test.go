package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

type terminalTestClient struct {
	size      values.Size
	writes    []string
	resizeErr error
}

type terminalLaunchProbe struct {
	spec terminal.PaneLaunch
}

func (p *terminalLaunchProbe) Launch(spec terminal.PaneLaunch) error {
	p.spec = spec
	return nil
}

func TestTerminalSpawnerPersistsScopeOnThePane(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "mtm.db")
	store, err := records.OpenStore(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	recs := records.New(store)
	project, err := recs.Create("project", values.Map{"title": "Project"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := recs.Create("task", values.Map{"title": "Task"})
	if err != nil {
		t.Fatal(err)
	}
	launcher := &terminalLaunchProbe{}
	spawner := terminalSpawner{db: db, launcher: launcher, creator: recs.Creator()}
	ref, err := spawner.Spawn(values.Args{"project": project.Ref(), "task": task.Ref(), "cwd": dir})
	if err != nil {
		t.Fatal(err)
	}
	pane, err := recs.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []values.Ref{project.Ref(), task.Ref()} {
		if got, ok := pane.Field(want.Kind).AsRef(); !ok || got != want {
			t.Errorf("persisted pane %s = %s, want %s", want.Kind, got, want)
		}
		related := pane.Related(want.Kind).Items()
		if len(related) != 1 || related[0].Ref() != want {
			t.Errorf("pane related %s = %v, want %s", want.Kind, related, want)
		}
	}
	if spec := launcher.spec; spec.ID != ref.ID || spec.Cwd != dir || spec.Env["MTM_TASK_ID"] != task.Ref().ID {
		t.Errorf("spawn did not forward the pane ID, cwd and task ID: %+v", spec)
	}
}

func (c *terminalTestClient) Snapshot(id string) (terminal.ScreenBuffer, bool, error) {
	return terminal.NewScreenBuffer(terminal.ScreenSpec{
		PaneID: id, Lines: []string{"shell> "}, Size: c.size,
		Cursor: terminal.Cursor{X: 7, Y: 0, Visible: true},
	}), true, nil
}

func (c *terminalTestClient) Write(_ string, data []byte) error {
	c.writes = append(c.writes, string(data))
	return nil
}

func (c *terminalTestClient) Resize(_ string, size values.Size) error {
	if c.resizeErr != nil {
		return c.resizeErr
	}
	c.size = size
	return nil
}

func (c *terminalTestClient) Status(id string) (terminal.PaneStatus, bool, error) {
	return terminal.PaneStatus{PaneID: id, Size: c.size, Running: true}, true, nil
}

func TestTerminalHostOrdersEffectsAndRejectsStaleFrames(t *testing.T) {
	t.Setenv("MTM_ATTACHMENTS_DIR", t.TempDir())
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	client := &terminalTestClient{}
	peer := terminal.New(client)
	terminal.Register("", peer)
	t.Cleanup(func() { terminal.Remove("") })

	proto := subsystems.NewPrototype(store, nil)
	pane, err := proto.Records().Create("pane", values.Map{"title": "Shell"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(pane.Route("terminal"))
	if err != nil {
		t.Fatal(err)
	}
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 100, Height: 24}}
	m, err := mountModel(proto, page, target, "test")
	if err != nil {
		t.Fatal(err)
	}
	type liveReport struct{ client, pane string }
	var liveReports []liveReport
	m.terminal.live = newTerminalLiveInput(func(_ context.Context, client, pane string) error {
		liveReports = append(liveReports, liveReport{client, pane})
		return nil
	})
	init := m.Init()
	if init == nil {
		t.Fatal("mounted terminal did not schedule its initial attach")
	}
	first, attach := m.Update(init())
	m = first.(model)
	if attach == nil {
		t.Fatal("initial attach command is missing")
	}

	// Keep the attach command pending while the host receives a resize,
	// starts input, and receives paste followed by enter.
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: 90, Height: 31},
		tea.KeyPressMsg{Code: 'i', Text: "i"},
		tea.PasteMsg{Content: "λ paste"},
		tea.KeyPressMsg{Code: '\r'},
	} {
		next, cmd := m.Update(msg)
		if cmd != nil {
			t.Fatalf("effect or poll raced the pending attach on %T", msg)
		}
		m = next.(model)
	}
	if len(liveReports) != 0 {
		t.Fatal("model update called the daemon synchronously")
	}
	for _, kind := range []string{"pty.attach", "pty.resize", terminalLiveInputEffect, "pty.send", "pty.send"} {
		if attach == nil {
			t.Fatalf("%s command is missing", kind)
		}
		result := attach().(terminalEffectMsg)
		if result.err != nil || result.effect.Kind != kind {
			t.Fatalf("effect = %s (%v), want %s", result.effect.Kind, result.err, kind)
		}
		m.terminal.completeEffect(result)
		attach = m.terminal.effectCmd()
	}
	if attach != nil {
		t.Fatal("terminal host queued an extra effect")
	}
	mounts := m.screen.MountedResources()
	if len(mounts) != 1 || client.size != (values.Size{Width: mounts[0].Width, Height: mounts[0].Height}) {
		t.Fatalf("daemon size %v does not match mounted terminal %v", client.size, mounts)
	}
	if want := []string{"λ paste", "\r"}; !slices.Equal(client.writes, want) {
		t.Fatalf("PTY writes = %q, want %q", client.writes, want)
	}

	if tick := m.terminal.tickCmd(m.screen); tick == nil || m.terminal.tickDelay != 40*time.Millisecond {
		t.Fatalf("input polling delay = %v", m.terminal.tickDelay)
	}
	read := m.terminal.readFrames(terminalTickMsg{id: m.terminal.tickID}, m.screen)
	if read == nil {
		t.Fatal("eligible input terminal did not schedule its frame read")
	}
	stale := read().(terminalFrameMsg)
	next, resize := m.Update(tea.WindowSizeMsg{Width: 89, Height: 31})
	next, _ = next.Update(stale)
	if _, ok := next.(model).screen.TerminalBuffer(pane.Ref().ID); ok || next.View().Cursor != nil {
		t.Fatal("host applied a frame from before the resize")
	}
	if strings.HasPrefix(next.(model).lastEvt, "err:") {
		t.Fatal(next.(model).lastEvt)
	}

	client.resizeErr = errors.New("daemon unavailable")
	if resize == nil {
		t.Fatal("resize after starting a frame read is missing")
	}
	failure := resize().(terminalEffectMsg)
	if failure.err == nil {
		t.Fatal("expected temporary resize failure")
	}
	m = next.(model)
	m.terminal.completeEffect(failure)
	client.resizeErr = nil
	// Advance the retry clock without sleeping. A running frame allows
	// the desired geometry to be applied after the daemon recovers.
	m.terminal.retryGeometry(stale.buffers[0], time.Now().Add(2*time.Second))
	retry := m.terminal.effectCmd()
	if retry == nil {
		t.Fatal("live frame did not trigger the pending resize retry")
	}
	result := retry().(terminalEffectMsg)
	mounts = m.screen.MountedResources()
	if result.err != nil || client.size != (values.Size{Width: mounts[0].Width, Height: mounts[0].Height}) {
		t.Fatalf("recovered daemon size = %v, mounts %v, error %v", client.size, mounts, result.err)
	}
	m.terminal.completeEffect(result)
	next, _ = m.Update(terminalFrameMsg{
		generation: m.terminal.generation,
		buffers:    []values.TerminalBuffer{peer.Frame(pane.Ref().ID)},
	})
	m = next.(model)
	viewport, ok := m.frame.Layout().InnerRectOf(m.frame.FocusID())
	if cursor := m.View().Cursor; !ok || cursor == nil || cursor.X != viewport.X+7 || cursor.Y != viewport.Y {
		t.Fatalf("input cursor = %+v, want pane offset in %+v", cursor, viewport)
	}
	for _, key := range []string{"ctrl+a", "esc"} {
		next, _ = m.step(values.KeyEvent{Key: key}, key)
		m = next.(model)
	}
	if cursor := m.View().Cursor; cursor != nil {
		t.Fatalf("browse mode showed cursor %+v", cursor)
	}
	// The leader chord leaves the live claim in place. Only escaping it to
	// browse queues the release. Run the scheduled command off Update.
	if len(liveReports) != 1 || liveReports[0] != (liveReport{m.terminal.live.clientID, pane.Ref().ID}) {
		t.Fatalf("live reports before release = %v", liveReports)
	}
	queued := m.terminal.queue
	if !m.terminal.running || len(queued) != 0 {
		t.Fatalf("expected one scheduled release, with no queued repeats: %v", queued)
	}
	m.terminal.cancelTick()
}

func TestTerminalLiveInputReportsSwitchAndExit(t *testing.T) {
	type liveReport struct{ client, pane string }
	var reports []liveReport
	live := newTerminalLiveInput(func(_ context.Context, client, pane string) error {
		reports = append(reports, liveReport{client, pane})
		return nil
	})
	host := terminalHost{ctx: context.Background(), live: live}
	a := values.NewRegion(values.RegionSpec{ID: "a", PaneID: "pane-a", Kind: values.RegionTerminal})
	b := values.NewRegion(values.RegionSpec{ID: "b", PaneID: "pane-b", Kind: values.RegionTerminal})
	page := values.NewPage(values.PageSpec{FocusID: "a", Regions: []values.Region{a, b}})
	screen := values.NewScreen(page, "", values.Size{})
	aLive := screen.EnterFocusedTerminal("pane-a")
	bLive := aLive.FocusRegion("b").EnterFocusedTerminal("pane-b")
	for _, next := range []values.Screen{screen, aLive, aLive, bLive, screen, bLive} {
		host.reportLiveInput(next, false)
		if cmd := host.effectCmd(); cmd != nil {
			result := cmd().(terminalEffectMsg)
			if result.err != nil {
				t.Fatal(result.err)
			}
			host.completeEffect(result)
		}
	}
	live.close()
	want := []liveReport{{live.clientID, "pane-a"}, {live.clientID, "pane-b"}, {live.clientID, ""}, {live.clientID, "pane-b"}, {live.clientID, ""}}
	if !slices.Equal(reports, want) {
		t.Fatalf("live input reports = %v, want %v", reports, want)
	}
}

func TestTerminalPaneControlSpawnInjectsTaskEnvAndResolvesModel(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.EnsureSeedRecords(records.DefaultActor); err != nil {
		t.Fatal(err)
	}
	cfgDir := t.TempDir()
	harnessesJSON := `{"default":"claude-fable","harnesses":{"claude-opus":{"command":["claude","--model","opus","--dangerously-skip-permissions"],"promptMode":"positional"}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "harnesses.json"), []byte(harnessesJSON), 0600); err != nil {
		t.Fatal(err)
	}
	launcher := &terminalLaunchProbe{}
	client := &terminalTestClient{}
	ctrl := &terminalPaneControl{
		term:      terminal.New(client),
		launcher:  launcher,
		store:     store,
		configDir: cfgDir,
	}
	outcome, err := ctrl.SpawnPane(context.Background(), subsystems.PaneSpawnRequest{
		PaneID:  "pane-1",
		Harness: "claude-opus",
		Model:   "claude-opus-5-5",
		TaskID:  "task-42",
		Cwd:     cfgDir,
		Prompt:  "fix the outline bug",
	})
	if err != nil {
		t.Fatalf("SpawnPane: %v", err)
	}
	if launcher.spec.Env[panehost.EnvPaneID] != "pane-1" || launcher.spec.Env[panehost.EnvTaskID] != "task-42" {
		t.Fatalf("spawn env missing MTM_PANE_ID/MTM_TASK_ID: %+v", launcher.spec.Env)
	}
	if !strings.Contains(outcome.Command, "--model opus") || strings.Contains(outcome.Command, "Claude Opus 5.5") {
		t.Fatalf("resolved command = %q, want --model opus without display name", outcome.Command)
	}
	if !strings.Contains(outcome.Command, "fix the outline bug") {
		t.Fatalf("resolved command omitted prompt: %q", outcome.Command)
	}
	if len(client.writes) != 0 {
		t.Fatalf("positional prompt should not duplicate stdin writes: %+v", client.writes)
	}
}

func TestTerminalPaneControlSendPaneUsesPromptDelivery(t *testing.T) {
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cfgDir := t.TempDir()
	harnessesJSON := `{"harnesses":{"claude-opus":{"command":["claude"],"submitDelayMs":1}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "harnesses.json"), []byte(harnessesJSON), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(data.CreateInput{Kind: data.KindPane, ID: "agent-1", Fields: map[string]any{"harness": "claude-opus"}}, records.DefaultActor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(data.CreateInput{Kind: data.KindPane, ID: "shell-1", Fields: map[string]any{"harness": "zsh"}}, records.DefaultActor); err != nil {
		t.Fatal(err)
	}

	client := &terminalTestClient{}
	ctrl := &terminalPaneControl{term: terminal.New(client), store: store, configDir: cfgDir}

	if _, err := ctrl.SendPane(context.Background(), "agent-1", "hello\nworld", true); err != nil {
		t.Fatalf("SendPane(agent): %v", err)
	}
	wantAgent := []string{"\x1b[200~hello\nworld\x1b[201~", "\r"}
	if !slices.Equal(client.writes, wantAgent) {
		t.Fatalf("agent SendPane writes = %q, want %q (paste frame + separate Enter)", client.writes, wantAgent)
	}

	client.writes = nil
	if _, err := ctrl.SendPane(context.Background(), "shell-1", "ls", true); err != nil {
		t.Fatalf("SendPane(shell): %v", err)
	}
	wantShell := []string{"ls\r"}
	if !slices.Equal(client.writes, wantShell) {
		t.Fatalf("shell SendPane writes = %q, want %q", client.writes, wantShell)
	}

	client.writes = nil
	if _, err := ctrl.SendPane(context.Background(), "agent-1", "\x03", false); err != nil {
		t.Fatalf("SendPane(raw): %v", err)
	}
	if !slices.Equal(client.writes, []string{"\x03"}) {
		t.Fatalf("raw SendPane writes = %q, want %q", client.writes, []string{"\x03"})
	}
}
