package subsystems_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/terminal"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestPanePIDPersistsOnLaunchAndAttach(t *testing.T) {
	socket := startTerminalDaemon(t)
	_, proto := openPrototypeStore(t)
	launcher := terminal.NewPaneLauncher(socket).WithPaneRecords(proto.Records().Reader())
	term := terminal.New(terminal.NewDaemonClient(socket), terminal.WithPaneRecords(proto.Records().Reader()))
	screen := paneProcessScreen(t, proto, "pane")
	_, effects := collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{
		Verb: "terminal.spawn", Args: values.Args{"title": "Shell", "command": []string{"/bin/cat"}},
	}})
	index := slices.IndexFunc(effects, func(effect values.Effect) bool { return effect.Kind == "pty.spawn" })
	if index < 0 {
		t.Fatalf("terminal.spawn effects = %v", effects)
	}
	args := values.Args(effects[index].Payload)
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": args.String("title", "")})
	launch := (terminal.PaneLaunch{ID: pane.Ref().ID}).WithCommand(args.Strings("command"))
	if err := launcher.Launch(launch); err != nil {
		t.Fatal(err)
	}
	status, err := term.Status(pane.Ref().ID)
	if err != nil || status.PID <= 0 {
		t.Fatalf("launch status = %+v, %v", status, err)
	}
	pid := strconv.Itoa(status.PID)
	if got := paneProcessField(t, proto, pane.Ref(), "pid"); got != pid {
		t.Fatalf("launched pane PID = %q, want %q", got, pid)
	}
	unchanged := proto.Records().Reader().Rev()
	if err := launcher.Launch(launch); err != nil {
		t.Fatal(err)
	}
	if got := proto.Records().Reader().Rev(); got != unchanged {
		t.Fatalf("launch with existing PID %s changed revision %d to %d", pid, unchanged, got)
	}
	if _, err := term.Attach(pane.Ref().ID, values.Size{}); err != nil {
		t.Fatal(err)
	}
	if got := proto.Records().Reader().Rev(); got != unchanged {
		t.Fatalf("reattaching with PID %s changed revision %d to %d", pid, unchanged, got)
	}
	if _, err := pane.Set("pid", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := term.Attach(pane.Ref().ID, values.Size{}); err != nil {
		t.Fatal(err)
	}
	set, err := proto.Records().Query(values.QuerySpec{Kind: "pane"})
	if err != nil {
		t.Fatal(err)
	}
	if match, found := set.Where("pid", status.PID).First(); !found || match.Ref() != pane.Ref() {
		t.Fatalf("attached pane PID = %q, want filterable PID %s", paneProcessField(t, proto, pane.Ref(), "pid"), pid)
	}
	daemonOnly := terminal.PaneLaunch{ID: "daemon-only"}
	if err := launcher.Launch(daemonOnly.WithCommand([]string{"/bin/cat"})); err != nil {
		t.Fatal(err)
	}
	if _, err := term.Attach(daemonOnly.ID, values.Size{}); err != nil {
		t.Fatalf("attach without a local record: %v", err)
	}
}

type paneProcessStatusClient struct {
	terminal.Client
	status    terminal.PaneStatus
	found     bool
	statusErr error
	closeErr  error
	closed    *[]string
}

func (c paneProcessStatusClient) Status(string) (terminal.PaneStatus, bool, error) {
	return c.status, c.found, c.statusErr
}

func (c paneProcessStatusClient) Close(id string) error {
	if c.closed != nil {
		*c.closed = append(*c.closed, id)
	}
	return c.closeErr
}

func TestPaneLivenessFallsBackToVerifiedPID(t *testing.T) {
	t.Setenv("MTM_CONFIG_DIR", t.TempDir())
	offline := errors.New("daemon unreachable")
	for _, tc := range []struct {
		name        string
		client      paneProcessStatusClient
		pid         int
		command     string
		harness     string
		runningComm string
		exists      bool
		wantLive    bool
		wantKnown   bool
		wantProbe   bool
	}{
		{name: "unheld, matching PID", pid: 42, command: "zsh", runningComm: "-zsh", exists: true, wantLive: true, wantKnown: true, wantProbe: true},
		{name: "offline, matching PID", client: paneProcessStatusClient{statusErr: offline}, pid: 42, command: "/bin/zsh -i", runningComm: "zsh", exists: true, wantLive: true, wantKnown: true, wantProbe: true},
		{name: "configured harness alias", pid: 42, harness: "codex-sol", runningComm: "codex", exists: true, wantLive: true, wantKnown: true, wantProbe: true},
		{name: "unheld, reused PID", pid: 42, command: "codex", runningComm: "fish", exists: true, wantKnown: true, wantProbe: true},
		{name: "offline, dead PID", client: paneProcessStatusClient{statusErr: offline}, pid: 42, command: "zsh", wantKnown: true, wantProbe: true},
		{name: "no recorded identity", pid: 42, exists: true, wantLive: true, wantKnown: true, wantProbe: true},
		{name: "daemon exited is authoritative", client: paneProcessStatusClient{found: true}, pid: 42, exists: true, wantKnown: true},
		{name: "daemon running is authoritative", client: paneProcessStatusClient{found: true, status: terminal.PaneStatus{Running: true}}, pid: 42, wantLive: true, wantKnown: true},
		{name: "legacy record without PID (host reachable, absent)", wantKnown: true},
		{name: "legacy record without PID (host offline)", client: paneProcessStatusClient{statusErr: offline}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probeCalls := 0
			term := terminal.New(tc.client, terminal.WithProcessProbe(func(pid int) (string, string, bool) {
				probeCalls++
				if pid != tc.pid {
					t.Errorf("probed PID %d, want %d", pid, tc.pid)
				}
				return tc.runningComm, tc.runningComm, tc.exists
			}))
			proto := subsystems.NewPrototype(openTestStore(t, "pane-liveness.db"), nil, subsystems.WithPaneHost(term))
			pane := createPortalRecord(t, proto, "pane", values.Map{
				"title": "PID test", "pid": tc.pid, "command": tc.command, "harness": tc.harness, "runStatus": "running",
			})
			if live, known := proto.PaneLive(pane.Ref().ID); live != tc.wantLive || known != tc.wantKnown {
				t.Fatalf("PaneLive = (%t, %t), want (%t, %t)", live, known, tc.wantLive, tc.wantKnown)
			}
			screen := paneProcessScreen(t, proto, "pane")
			_ = proto.Actions().Evaluate(values.KeyEvent{Key: "j", Text: "j"}, screen)
			if (probeCalls == 1) != tc.wantProbe {
				t.Fatalf("probe calls after liveness poll and unrelated key = %d, want probe %t", probeCalls, tc.wantProbe)
			}
			want := "record.confirmArchive"
			if tc.wantLive || !tc.wantKnown {
				want = "pane.confirmArchiveLive"
			}
			ev := proto.Actions().Evaluate(values.KeyEvent{Key: "a", Text: "a"}, screen)
			if command, ok := ev.Command(); !ok || command.Verb != want {
				t.Fatalf("a dispatched %+v, want %s", command, want)
			}
		})
	}
}

// A persisted hook status is not proof of life after a daemon outage.
func TestPanesRailDropsUnverifiedPanes(t *testing.T) {
	socket := startTerminalDaemon(t)
	for _, tc := range []struct {
		name, socket string
		known        bool
	}{
		{"reachable daemon holding no panes", socket, true},
		{"unreachable daemon", socket + ".gone", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := terminal.New(terminal.NewDaemonClient(tc.socket))
			proto := subsystems.NewPrototype(openTestStore(t, "stale-rail.db"), nil, subsystems.WithPaneHost(term))
			for status, count := range map[string]int{"idle": 24, "running": 2, "done": 2} {
				for i := range count {
					createPortalRecord(t, proto, "pane", values.Map{"title": status + strconv.Itoa(i), "runStatus": status})
				}
			}
			rev := proto.Records().Reader().Rev()
			h := mountPanes(t, proto)
			if labels := h.groupLabels(); !slices.Equal(labels, []string{"Everywhere"}) {
				t.Fatalf("unverified panes in live rail: %v", labels)
			}
			rows := h.collectionList("Panes").Nav().VisibleItems().Items()
			if len(rows) != 28 {
				t.Fatalf("Everywhere contains %d panes, want 28", len(rows))
			}
			for _, row := range rows {
				if live, known := proto.PaneLive(row.Ref().ID); live || known != tc.known {
					t.Fatalf("PaneLive = (%t, %t), want (false, %t)", live, known, tc.known)
				}
			}
			if proto.Records().Reader().Rev() != rev {
				t.Fatal("observing pane liveness changed the store")
			}
		})
	}
}

func TestLivePaneArchiveChoices(t *testing.T) {
	for _, choice := range []struct {
		name     string
		steps    []string
		archived bool
		closed   bool
	}{
		{name: "cancel", steps: []string{"enter"}},
		{name: "archive and close", steps: []string{"j", "enter"}, archived: true, closed: true},
		{name: "archive and keep running", steps: []string{"j", "j", "enter"}, archived: true},
	} {
		t.Run(choice.name, func(t *testing.T) {
			socket := startTerminalDaemon(t)
			term := terminal.New(terminal.NewDaemonClient(socket), terminal.WithProcessProbe(func(int) (string, string, bool) {
				t.Error("a daemon-owned process should not use the PID probe")
				return "", "", false
			}))
			proto := subsystems.NewPrototype(openTestStore(t, "archive-pane.db"), nil, subsystems.WithPaneHost(term))
			pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell", "runStatus": "running"})
			launcher := terminal.NewPaneLauncher(socket).WithPaneRecords(proto.Records().Reader())
			if err := launcher.Launch((terminal.PaneLaunch{ID: pane.Ref().ID}).WithCommand([]string{"/bin/cat"})); err != nil {
				t.Fatal(err)
			}

			screen := listKeys(t, proto, paneProcessScreen(t, proto, "pane"), "a")
			assertPaneArchiveChoices(t, screen, []string{"Cancel", "Archive & kill process", "Archive (keep running)"})
			screen = listKeys(t, proto, screen, choice.steps...)
			state := "active"
			if choice.archived {
				state = "archived"
			}
			assertArchiveState(t, proto, pane, state)
			status, err := term.Status(pane.Ref().ID)
			if choice.closed {
				if !errors.Is(err, terminal.ErrNoPane) {
					t.Fatalf("closed pane status = %+v, %v", status, err)
				}
				if got := paneProcessField(t, proto, pane.Ref(), "runStatus"); got != "dead" {
					t.Errorf("closed pane runStatus = %q", got)
				}
				if got := paneProcessField(t, proto, pane.Ref(), "pid"); got != "0" {
					t.Errorf("closed pane pid = %q", got)
				}
				if !slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool { return toast.Message == "Closed pane Shell" }) {
					t.Errorf("close notifications = %v", screen.Notifications())
				}
			} else if err != nil || !status.Running {
				t.Fatalf("pane process did not stay running: %+v, %v", status, err)
			}
			if choice.archived && !choice.closed {
				listKeys(t, proto, screen, "u", "j", "enter")
				assertArchiveState(t, proto, pane, "active")
				if status, err := term.Status(pane.Ref().ID); err != nil || !status.Running {
					t.Fatalf("undo changed process state: %+v, %v", status, err)
				}
			}
		})
	}
}

func TestPaneArchiveAndCloseUsesTheCapturedSubject(t *testing.T) {
	var closed []string
	term := terminal.New(paneProcessStatusClient{
		status: terminal.PaneStatus{Running: true}, found: true, closed: &closed,
	})
	proto := subsystems.NewPrototype(openTestStore(t, "archive-subject.db"), nil, subsystems.WithPaneHost(term))
	selected := createPortalRecord(t, proto, "pane", values.Map{"title": "Selected"})
	screen := paneProcessScreen(t, proto, "pane")
	target := createPortalRecord(t, proto, "pane", values.Map{"title": "Captured"})
	screen = commandCollection(t, proto, screen, "pane.confirmArchiveLive", values.Args{"subject": target})
	listKeys(t, proto, screen, "j", "enter")
	if !slices.Equal(closed, []string{target.Ref().ID}) {
		t.Fatalf("closed panes = %v, want only %s", closed, target.Ref())
	}
	assertArchiveState(t, proto, target, "archived")
	assertArchiveState(t, proto, selected, "active")
}

func TestLivePaneArchiveWithConfirmationDisabled(t *testing.T) {
	probe := paneProcessStatusClient{status: terminal.PaneStatus{Running: true}, found: true}
	proto := subsystems.NewPrototype(openTestStore(t, "archive-no-confirm.db"), nil, subsystems.WithPaneHost(terminal.New(probe)))
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell", "runStatus": "running"})
	setSetting(t, proto, "record.confirmArchive", false)
	screen := listKeys(t, proto, paneProcessScreen(t, proto, "pane"), "a")
	if screen.Top().Z() != 0 {
		t.Fatal("disabled archive confirmation opened an overlay")
	}
	assertArchiveState(t, proto, pane, "archived")
	if got := paneProcessField(t, proto, pane.Ref(), "runStatus"); got != "running" {
		t.Fatalf("archive by itself changed the pane process state to %q", got)
	}
}

func TestPaneArchiveUsesOrdinaryConfirmationForDeadPaneAndTask(t *testing.T) {
	for _, kind := range []string{"pane", "task"} {
		t.Run(kind, func(t *testing.T) {
			proto := subsystems.NewPrototype(openTestStore(t, "archive-record.db"), nil)
			fields := values.Map{"title": "Ordinary record"}
			if kind == "pane" {
				fields["runStatus"] = "dead"
			}
			createPortalRecord(t, proto, kind, fields)
			screen := paneProcessScreen(t, proto, kind)
			if kind == "pane" {
				screen = commandCollection(t, proto, screen, "query.preset.toggle", values.Args{"id": "hide-defunct-panes"})
			}
			screen = listKeys(t, proto, screen, "a")
			assertPaneArchiveChoices(t, screen, []string{"Cancel", "Archive"})
		})
	}
}

func TestPaneArchiveStopsWhenCloseFails(t *testing.T) {
	closeErr := errors.New("close RPC failed")
	term := terminal.New(paneProcessStatusClient{
		status: terminal.PaneStatus{Running: true}, found: true, closeErr: closeErr,
	})
	proto := subsystems.NewPrototype(openTestStore(t, "close-error.db"), nil, subsystems.WithPaneHost(term))
	pane := createPortalRecord(t, proto, "pane", values.Map{"title": "Shell", "runStatus": "running", "pid": 42})
	screen := listKeys(t, proto, paneProcessScreen(t, proto, "pane"), "a", "j")
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	next, _, _, err := proto.Step(screen, values.KeyEvent{Key: "enter"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(next.Notifications(), func(toast values.Toast) bool {
		return strings.Contains(toast.Message, closeErr.Error())
	}) {
		t.Fatalf("close failure was not reported: %v", next.Notifications())
	}
	assertArchiveState(t, proto, pane, "active")
	if got := paneProcessField(t, proto, pane.Ref(), "pid"); got != "42" {
		t.Fatalf("failed close changed PID to %q", got)
	}
}

func paneProcessScreen(t *testing.T, proto *subsystems.Prototype, kind string) values.Screen {
	t.Helper()
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": kind}})
	if err != nil {
		t.Fatal(err)
	}
	return proto.UI().Mount(page)
}

func paneProcessField(t *testing.T, proto *subsystems.Prototype, ref values.Ref, field string) string {
	t.Helper()
	rec, err := proto.Records().Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Field(field).DisplayText()
}

func assertPaneArchiveChoices(t *testing.T, screen values.Screen, want []string) {
	t.Helper()
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "modal.picker" {
		t.Fatalf("archive confirmation opened %s at Z=%d", screen.ActiveRoute().View, screen.Top().Z())
	}
	var titles []string
	for _, choice := range collectionRegion(t, screen).Nav().VisibleItems().Items() {
		titles = append(titles, choice.Title())
	}
	if !slices.Equal(titles, want) {
		t.Fatalf("archive choices = %v, want %v", titles, want)
	}
}
