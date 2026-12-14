package daemon

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

type paneStateFixture struct {
	t      *testing.T
	store  *data.Store
	srv    *Server
	client *Client
}

func newPaneStateFixture(t *testing.T) *paneStateFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv, client := startTestServer(t, Config{Store: store, DisableMCP: true, ApprovalTimeout: 5 * time.Second})
	return &paneStateFixture{t: t, store: store, srv: srv, client: client}
}

func (f *paneStateFixture) pane(id string, fields map[string]any) data.Record {
	f.t.Helper()
	all := map[string]any{"title": id}
	for k, v := range fields {
		all[k] = v
	}
	rec, _, err := f.store.Create(data.CreateInput{Kind: data.KindPane, ID: id, Fields: all}, core.Actor{Kind: "user", ID: "owner"})
	if err != nil {
		f.t.Fatal(err)
	}
	return *rec
}

func (f *paneStateFixture) rec(id string) data.Record {
	f.t.Helper()
	rec, err := f.store.Get(core.Ref{Kind: data.KindPane, ID: id})
	if err != nil {
		f.t.Fatal(err)
	}
	return *rec
}

func (f *paneStateFixture) open(id, cmd string) {
	f.t.Helper()
	if err := f.client.Open(context.Background(), OpenRequest{ID: id, Cmd: cmd, Cols: 40, Rows: 10}); err != nil {
		f.t.Fatalf("open %s: %v", id, err)
	}
}

func (f *paneStateFixture) hook(id, state string) {
	f.t.Helper()
	if _, err := f.client.HookEvent(context.Background(), HookEvent{PaneID: id, Harness: "claude", Kind: HookKindState, State: state}); err != nil {
		f.t.Fatalf("hook %s %s: %v", id, state, err)
	}
}

func (f *paneStateFixture) waitRunStatus(id, want string) data.Record {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := f.rec(id)
		if rec.Text("runStatus") == want {
			return rec
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("pane %s runStatus = %q, want %q", id, rec.Text("runStatus"), want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (f *paneStateFixture) isLive(id string) bool {
	f.srv.mu.Lock()
	defer f.srv.mu.Unlock()
	return f.srv.panes[id] != nil
}

// Hook states and pending approvals are written to pane.runStatus; an
// unchanged state, an archived pane and an ended pane are never written.
func TestPaneHookStatePersistsWithoutNoOpWrites(t *testing.T) {
	t.Parallel()
	f := newPaneStateFixture(t)
	ctx := context.Background()
	f.pane("p1", map[string]any{"runStatus": "running"})

	f.hook("p1", StateIdle)
	if got := f.rec("p1").Text("runStatus"); got != StateIdle {
		t.Fatalf("after idle hook runStatus = %q", got)
	}
	rev := f.rec("p1").ChangeSetNumber
	f.srv.persistPaneState("p1")
	f.srv.persistPaneState("unknown-pane")
	if got := f.rec("p1").ChangeSetNumber; got != rev {
		t.Fatalf("unchanged state wrote the record: revision %d -> %d", rev, got)
	}

	f.hook("p1", StateRunning)
	res := make(chan string, 1)
	go func() {
		r, err := f.client.HookEvent(ctx, HookEvent{PaneID: "p1", Kind: HookKindApproval, RequestID: "apr-1", Tool: "Bash"})
		if err != nil {
			res <- err.Error()
			return
		}
		res <- r.Decision
	}()
	f.waitRunStatus("p1", StateNeedsYou)
	if err := f.client.ResolveApproval(ctx, "apr-1", DecisionAllow, ""); err != nil {
		t.Fatal(err)
	}
	if got := <-res; got != DecisionAllow {
		t.Fatalf("approval decision = %q", got)
	}
	f.waitRunStatus("p1", StateRunning)

	f.pane("gone", map[string]any{"runStatus": "dead"})
	f.hook("gone", StateIdle)
	if got := f.rec("gone").Text("runStatus"); got != "dead" {
		t.Fatalf("ended pane runStatus = %q, want dead", got)
	}
	arch := f.pane("arch", map[string]any{"runStatus": "running"})
	if _, _, err := f.store.Archive(arch.Ref(), daemonActor); err != nil {
		t.Fatal(err)
	}
	f.hook("arch", StateIdle)
	if got := f.rec("arch").Text("runStatus"); got != "running" {
		t.Fatalf("archived pane runStatus = %q, want it untouched by a hook", got)
	}
}

func TestPaneCloseMarksDead(t *testing.T) {
	t.Parallel()
	f := newPaneStateFixture(t)
	f.pane("p1", map[string]any{"runStatus": "running"})
	f.open("p1", "exec cat")
	panes, err := f.client.List(context.Background())
	if err != nil || len(panes) != 1 || panes[0].PID <= 0 {
		t.Fatalf("launched pane metadata = %+v, %v", panes, err)
	}
	if got, want := f.rec("p1").Text("pid"), strconv.Itoa(panes[0].PID); got != want {
		t.Fatalf("launched pane PID = %q, want %q", got, want)
	}
	f.hook("p1", StateIdle)
	if err := f.client.Close(context.Background(), "p1"); err != nil {
		t.Fatal(err)
	}
	if got := f.rec("p1").Text("runStatus"); got != "dead" {
		t.Fatalf("closed pane runStatus = %q, want dead", got)
	}
	if got := f.rec("p1").Text("pid"); got != "0" {
		t.Fatalf("closed pane pid = %q, want 0", got)
	}
	if st := f.srv.telemetry.effectiveState("p1"); st != "" {
		t.Fatalf("closed pane kept telemetry state %q", st)
	}
	f.pane("not-held", map[string]any{"runStatus": "running", "pid": 42})
	if err := f.client.Close(context.Background(), "not-held"); err == nil {
		t.Fatal("closing a daemon-unheld pane succeeded")
	}
	if rec := f.rec("not-held"); rec.Text("runStatus") != "running" || rec.Text("pid") != "42" {
		t.Fatalf("failed close mutated pane: %+v", rec.Fields)
	}
}

// A pane whose process exits is marked dead with its exit code, and a pane
// opened again leaves "dead" so its agent state is tracked again.
func TestPaneProcessExitMarksDeadAndReopenTracksAgain(t *testing.T) {
	t.Parallel()
	f := newPaneStateFixture(t)
	f.pane("p1", map[string]any{"runStatus": "running"})
	f.open("p1", "exit 3")
	rec := f.waitRunStatus("p1", "dead")
	if code := data.Text(rec.Fields["exitCode"]); code != "3" {
		t.Fatalf("exitCode = %q, want 3", code)
	}
	if err := f.client.Close(context.Background(), "p1"); err != nil {
		t.Fatal(err)
	}
	f.open("p1", "exec cat")
	if got := f.rec("p1").Text("runStatus"); got != "unknown" {
		t.Fatalf("reopened pane runStatus = %q, want unknown", got)
	}
	f.hook("p1", StateIdle)
	if got := f.rec("p1").Text("runStatus"); got != StateIdle {
		t.Fatalf("reopened pane hook state = %q, want idle", got)
	}
}

// Archiving a record leaves its process alone. Reconciliation still
// corrects drift in the running state of an active pane.
func TestReconcilePaneStatesPreservesArchivedProcess(t *testing.T) {
	t.Parallel()
	f := newPaneStateFixture(t)
	liveArch := f.pane("live-arch", map[string]any{"runStatus": "running"})
	f.open("live-arch", "exec cat")
	f.hook("live-arch", StateRunning)
	ghost := f.pane("ghost", map[string]any{"runStatus": "running"})
	for _, rec := range []data.Record{liveArch, ghost} {
		if _, _, err := f.store.Archive(rec.Ref(), daemonActor); err != nil {
			t.Fatal(err)
		}
	}
	f.pane("drift", map[string]any{"runStatus": "running"})
	f.open("drift", "exec cat")
	f.hook("drift", StateDone)
	if _, _, err := f.store.Patch(data.PatchInput{Ref: core.Ref{Kind: data.KindPane, ID: "drift"}, Fields: map[string]any{"runStatus": "running"}}, daemonActor); err != nil {
		t.Fatal(err)
	}
	f.pane("shell", map[string]any{"runStatus": "unknown"})
	f.open("shell", "exec cat")

	f.srv.afterSchedulerTick(context.Background(), time.Now())

	if frame, ok := f.srv.host.Snapshot("live-arch"); !f.isLive("live-arch") || !ok || frame.Exited {
		t.Fatal("reconcile stopped the archived pane's live process")
	}
	for id, want := range map[string]string{"live-arch": "running", "ghost": "running", "drift": StateDone, "shell": "unknown"} {
		if got := f.rec(id).Text("runStatus"); got != want {
			t.Errorf("pane %s runStatus = %q, want %q", id, got, want)
		}
	}
	if !f.isLive("drift") || !f.isLive("shell") {
		t.Fatal("reconcile closed an active pane")
	}
}

// bootReconcileFixture seeds pane records in a store, then starts a daemon
// over it the way a boot after a machine restart finds them.
type bootReconcileFixture struct {
	*paneStateFixture
	probed []int
}

// processTable is the fake OS process list: PID to executable name.
type processTable map[int]string

func seedBootReconcile(t *testing.T, processes processTable, seed func(f *paneStateFixture)) *bootReconcileFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	boot := &bootReconcileFixture{paneStateFixture: &paneStateFixture{t: t, store: store}}
	seed(boot.paneStateFixture)
	boot.srv, boot.client = startTestServer(t, Config{
		Store: store, DisableMCP: true, ConfigDir: t.TempDir(),
		ProcessProbe: func(pid int) (string, string, bool) {
			boot.probed = append(boot.probed, pid)
			comm, exists := processes[pid]
			return comm, comm, exists
		},
	})
	return boot
}

func TestFreshBootMarksStalePanesDead(t *testing.T) {
	t.Parallel()
	liveLooking := []string{"running", "idle", "done", "needs_you", "waiting", "busy", "starting", "active"}
	settled := []string{"", "dead", "exited", "stopped", "closed", "unknown"}
	f := seedBootReconcile(t, processTable{7: "zsh", 8: "fish", 9: "codex"}, func(f *paneStateFixture) {
		for _, status := range liveLooking {
			f.pane("stale-"+status, map[string]any{"runStatus": status})
		}
		for _, status := range settled {
			f.pane("settled-"+status, map[string]any{"runStatus": status, "pid": 5})
		}
		f.pane("dead-pid", map[string]any{"runStatus": "running", "pid": 5, "command": "zsh"})
		f.pane("reused-pid", map[string]any{"runStatus": "idle", "pid": 8, "command": "codex"})
		f.pane("external", map[string]any{"runStatus": "running", "pid": 7, "command": "/bin/zsh -i"})
		f.pane("external-harness", map[string]any{"runStatus": "done", "pid": 9, "harness": "codex"})
		arch := f.pane("archived", map[string]any{"runStatus": "running"})
		archPID := f.pane("archived-pid", map[string]any{"runStatus": "running", "pid": 5})
		for _, rec := range []data.Record{arch, archPID} {
			if _, _, err := f.store.Archive(rec.Ref(), daemonActor); err != nil {
				t.Fatal(err)
			}
		}
	})

	for _, status := range liveLooking {
		if rec := f.rec("stale-" + status); rec.Text("runStatus") != "dead" || rec.Text("pid") != "" {
			t.Errorf("PID-less %s pane = runStatus %q pid %q, want dead with no pid", status, rec.Text("runStatus"), rec.Text("pid"))
		}
	}
	for _, status := range settled {
		if rec := f.rec("settled-" + status); rec.Text("runStatus") != status || rec.Text("pid") != "5" {
			t.Errorf("settled %q pane = runStatus %q pid %q, want it untouched", status, rec.Text("runStatus"), rec.Text("pid"))
		}
	}
	for _, id := range []string{"dead-pid", "reused-pid"} {
		if rec := f.rec(id); rec.Text("runStatus") != "dead" || rec.Text("pid") != "0" {
			t.Errorf("%s = runStatus %q pid %q, want dead with pid 0", id, rec.Text("runStatus"), rec.Text("pid"))
		}
	}
	for id, want := range map[string][2]string{
		"external": {"running", "7"}, "external-harness": {"done", "9"},
		"archived": {"running", ""}, "archived-pid": {"running", "5"},
	} {
		if rec := f.rec(id); rec.Text("runStatus") != want[0] || rec.Text("pid") != want[1] {
			t.Errorf("%s = runStatus %q pid %q, want %q pid %q", id, rec.Text("runStatus"), rec.Text("pid"), want[0], want[1])
		}
	}
	slices.Sort(f.probed)
	if want := []int{5, 7, 8, 9}; !slices.Equal(f.probed, want) {
		t.Errorf("probed PIDs = %v, want only the live-looking active records' %v", f.probed, want)
	}
}

// An upgraded daemon adopts its predecessor's sessions: nothing it finds in
// the store is a leftover of a lost daemon, so nothing is marked dead.
func TestHandoffBootPreservesPanes(t *testing.T) {
	t.Parallel()
	f := newPaneStateFixture(t)
	f.pane("held", map[string]any{"runStatus": "running"})
	f.open("held", "exec cat")
	f.hook("held", StateRunning)
	f.pane("unheld", map[string]any{"runStatus": "idle"})
	f.pane("unheld-pid", map[string]any{"runStatus": "running", "pid": 5, "command": "zsh"})

	handoffPath, keep, paneCount, err := f.srv.ExportHandoff()
	if err != nil || paneCount != 1 {
		t.Fatalf("ExportHandoff = %d panes, %v", paneCount, err)
	}
	t.Cleanup(func() {
		for _, file := range keep {
			_ = file.Close()
		}
	})
	// The predecessor stops accepting, as it does just before it execs.
	_ = f.srv.unixLn.Close()

	probed := false
	next, err := New(Config{
		SocketPath: f.srv.SocketPath(), Store: f.store, DisableMCP: true, SchedulerInterval: -1,
		HandoffPath: handoffPath,
		ProcessProbe: func(int) (string, string, bool) {
			probed = true
			return "", "", false
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Start(context.Background()); err != nil {
		t.Fatalf("handoff Start: %v", err)
	}
	t.Cleanup(func() { _ = next.Shutdown(context.Background()) })

	if next.generation != 2 {
		t.Fatalf("generation = %d, want the handoff's 2", next.generation)
	}
	if exited, _, ok := next.host.ExitStatus("held"); !ok || exited {
		t.Fatalf("adopted pane: held %t, exited %t", ok, exited)
	}
	for id, want := range map[string][2]string{
		"held": {"running", f.rec("held").Text("pid")}, "unheld": {"idle", ""}, "unheld-pid": {"running", "5"},
	} {
		if rec := f.rec(id); rec.Text("runStatus") != want[0] || rec.Text("pid") != want[1] {
			t.Errorf("%s = runStatus %q pid %q, want %q pid %q", id, rec.Text("runStatus"), rec.Text("pid"), want[0], want[1])
		}
	}
	if probed {
		t.Error("a handoff boot probed recorded PIDs")
	}
}

func TestSchedulerTickMarksDeadUnheldPane(t *testing.T) {
	t.Parallel()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	alive := processTable{201: "codex"}
	srv, client := startTestServer(t, Config{
		Store: store, DisableMCP: true, ConfigDir: t.TempDir(), SchedulerInterval: -1,
		ProcessProbe: func(pid int) (string, string, bool) {
			comm, ok := alive[pid]
			return comm, comm, ok
		},
	})
	f := &paneStateFixture{t: t, store: store, srv: srv, client: client}
	f.pane("live-ext", map[string]any{"runStatus": "running", "pid": 201, "command": "codex exec work"})
	f.pane("dead-ext", map[string]any{"runStatus": "running", "pid": 202, "command": "claude -p task"})
	f.pane("spawning", map[string]any{"runStatus": "running", "command": "codex exec fresh"})

	f.srv.afterSchedulerTick(context.Background(), time.Now())

	if got := f.rec("live-ext"); got.Text("runStatus") != "running" || got.Text("pid") != "201" {
		t.Fatalf("live-ext mutated: status=%q pid=%q", got.Text("runStatus"), got.Text("pid"))
	}
	if got := f.rec("dead-ext"); got.Text("runStatus") != "dead" || got.Text("pid") != "0" {
		t.Fatalf("dead-ext = status=%q pid=%q, want dead/0", got.Text("runStatus"), got.Text("pid"))
	}
	if got := f.rec("spawning"); got.Text("runStatus") != "running" {
		t.Fatalf("fresh PID-less spawning pane marked %q within grace window", got.Text("runStatus"))
	}
}
