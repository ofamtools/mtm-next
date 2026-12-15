package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/panehost"
)

// openCapturePane opens a raw `cat` pane whose input lands in a file.
func openCapturePane(t *testing.T, client *Client, id string) string {
	t.Helper()
	dir := t.TempDir()
	ready, capture := filepath.Join(dir, "ready"), filepath.Join(dir, "capture")
	cmd := "stty raw -echo && touch '" + ready + "' && exec cat > '" + capture + "'"
	if err := client.Open(context.Background(), OpenRequest{ID: id, Cmd: cmd}); err != nil {
		t.Fatalf("open %s: %v", id, err)
	}
	waitFor(t, 3*time.Second, id+" ready", func() bool { _, err := os.Stat(ready); return err == nil })
	return capture
}

func fileText(path string) string {
	raw, _ := os.ReadFile(path)
	return string(raw)
}

func setState(t *testing.T, client *Client, pane, state string) {
	t.Helper()
	if _, err := client.HookEvent(context.Background(), HookEvent{PaneID: pane, Harness: "claude", Kind: HookKindState, State: state}); err != nil {
		t.Fatalf("state %s %s: %v", pane, state, err)
	}
}

func writeWakeTestInput(t *testing.T, client *Client, pane, input string) {
	t.Helper()
	if err := client.Write(context.Background(), pane, []byte(input)); err != nil {
		t.Fatal(err)
	}
}

func notifyWakeTestPane(t *testing.T, client *Client, pane, subject string) {
	t.Helper()
	if err := client.NotifyMail(context.Background(), MailNotice{ToPane: pane, FromPane: "worker", MsgKind: data.MsgKindRequest, Subject: subject}); err != nil {
		t.Fatal(err)
	}
}

func setWakeTestLive(t *testing.T, client *Client, tui, pane string) {
	t.Helper()
	if err := client.SetLiveInput(context.Background(), tui, pane); err != nil {
		t.Fatal(err)
	}
}

func assertWakeHeld(t *testing.T, srv *Server, pane, capture, input string) {
	t.Helper()
	if srv.wakes.held(pane) == 0 {
		t.Fatal("expected a pending wake")
	}
	if input != "" {
		waitFor(t, 3*time.Second, "user input", func() bool { return len(fileText(capture)) >= len(input) })
	}
	if got := fileText(capture); got != input {
		t.Fatalf("held wake capture = %q, want only %q", got, input)
	}
}

func waitForMailboxWake(t *testing.T, capture, subject string) {
	t.Helper()
	waitFor(t, 3*time.Second, "mail wake with Enter", func() bool {
		got := fileText(capture)
		return strings.Contains(got, "[mtm mail]") && strings.Contains(got, subject) && strings.HasSuffix(got, "\r")
	})
}

func TestMailWakeRespectsInputAndResetsQuietTimer(t *testing.T) {
	t.Parallel()
	quiet := 80 * time.Millisecond
	var elapsed atomic.Int64
	base := time.Now()
	srv, client := startTestServer(t, Config{
		Clock: func() time.Time { return base.Add(time.Duration(elapsed.Load())) }, WakeQuietWindow: &quiet,
	})
	for _, tc := range []struct{ name, clear string }{{"interrupt", "\x03"}, {"clear line", "\x15"}} {
		t.Run(tc.name, func(t *testing.T) {
			pane := tc.name
			capture := openCapturePane(t, client, pane)
			setState(t, client, pane, StateDone)
			writeWakeTestInput(t, client, pane, "fix the")
			notifyWakeTestPane(t, client, pane, tc.name)
			elapsed.Add(int64(5 * quiet))
			assertWakeHeld(t, srv, pane, capture, "fix the")
			writeWakeTestInput(t, client, pane, " bug")
			assertWakeHeld(t, srv, pane, capture, "fix the bug")
			writeWakeTestInput(t, client, pane, tc.clear)
			elapsed.Add(int64(quiet / 2))
			writeWakeTestInput(t, client, pane, "\x1b[A") // navigation restarts quiet without adding text
			input := srv.input.pane(pane)
			input.mu.Lock()
			ready, wait := srv.canFlushWake(pane, input)
			input.mu.Unlock()
			if ready || wait != quiet {
				t.Fatalf("after a new key: ready=%t quiet remaining=%s, want %s", ready, wait, quiet)
			}
			assertWakeHeld(t, srv, pane, capture, "fix the bug"+tc.clear+"\x1b[A")
			elapsed.Add(int64(quiet))
			waitForMailboxWake(t, capture, tc.name)
		})
	}
}

func TestMailWakeWaitsForAgentDoneAfterEnter(t *testing.T) {
	t.Parallel()
	quiet := 80 * time.Millisecond
	var elapsed atomic.Int64
	base := time.Now()
	srv, client := startTestServer(t, Config{
		Clock: func() time.Time { return base.Add(time.Duration(elapsed.Load())) }, WakeQuietWindow: &quiet,
	})
	capture := openCapturePane(t, client, "agent")
	setState(t, client, "agent", StateDone)
	writeWakeTestInput(t, client, "agent", "old\rnext")
	notifyWakeTestPane(t, client, "agent", "awaited response")
	assertWakeHeld(t, srv, "agent", capture, "old\rnext")
	writeWakeTestInput(t, client, "agent", "\r")
	setState(t, client, "agent", StateRunning)
	elapsed.Add(int64(quiet))
	assertWakeHeld(t, srv, "agent", capture, "old\rnext\r")
	setState(t, client, "agent", StateDone)
	waitForMailboxWake(t, capture, "awaited response")
}

func TestMailWakeLiveModeClaims(t *testing.T) {
	t.Parallel()
	quiet := 80 * time.Millisecond
	var elapsed atomic.Int64
	base := time.Now()
	srv, client := startTestServer(t, Config{
		Clock: func() time.Time { return base.Add(time.Duration(elapsed.Load())) }, WakeQuietWindow: &quiet,
	})
	capture := openCapturePane(t, client, "live")
	other := openCapturePane(t, client, "other")
	setState(t, client, "live", StateDone)
	setState(t, client, "other", StateDone)
	setWakeTestLive(t, client, "tui1", "live")
	setWakeTestLive(t, client, "tui2", "live")
	notifyWakeTestPane(t, client, "live", "before any key")
	assertWakeHeld(t, srv, "live", capture, "")
	elapsed.Add(int64(5 * quiet))
	srv.flushWake("live")
	assertWakeHeld(t, srv, "live", capture, "")
	setWakeTestLive(t, client, "tui1", "other")
	assertWakeHeld(t, srv, "live", capture, "")
	writeWakeTestInput(t, client, "live", "\x15")
	assertWakeHeld(t, srv, "live", capture, "\x15")
	setWakeTestLive(t, client, "tui2", "")
	if held := srv.wakes.held("live"); held != 0 {
		t.Fatalf("last LIVE client left with an empty prompt, but %d wakes remain held", held)
	}
	waitForMailboxWake(t, capture, "before any key")

	writeWakeTestInput(t, client, "other", "unfinished")
	notifyWakeTestPane(t, client, "other", "after pending text")
	setWakeTestLive(t, client, "tui1", "")
	elapsed.Add(int64(time.Minute))
	assertWakeHeld(t, srv, "other", other, "unfinished")
	// An app may submit its prompt without a keyboard Enter. A completed
	// turn clears the guard, while a delayed event from before the write can't.
	srv.finishInputTurn(AgentDoneEvent{PaneID: "other", At: base.Add(-time.Second)})
	assertWakeHeld(t, srv, "other", other, "unfinished")
	setState(t, client, "other", StateRunning)
	setState(t, client, "other", StateDone)
	waitForMailboxWake(t, other, "after pending text")
}

func TestMailWakeGuardsMultilineInputWithLiveHoldDisabled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	settings := []byte("{\"mail.wakeHoldInLiveMode\":false,\"mail.wakeQuietSeconds\":4,\"mail.wakeGuardUnsubmittedInput\":true}")
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	const quiet = 4 * time.Second
	var elapsed atomic.Int64
	base := time.Now()
	srv, client := startTestServer(t, Config{
		ConfigDir: dir, Clock: func() time.Time { return base.Add(time.Duration(elapsed.Load())) },
	})
	for _, pane := range []string{"submit", "agent done"} {
		t.Run(pane, func(t *testing.T) {
			capture := openCapturePane(t, client, pane)
			setState(t, client, pane, StateDone)
			setWakeTestLive(t, client, "tui", pane)
			prompt := "first line"
			writeWakeTestInput(t, client, pane, prompt)
			notifyWakeTestPane(t, client, pane, "after multiline")
			for _, newline := range []string{"\x1b[13;2u", "\n", "\x1b\r"} {
				writeWakeTestInput(t, client, pane, newline)
				prompt += newline
				elapsed.Add(int64(2 * quiet))
				srv.flushWake(pane)
				assertWakeHeld(t, srv, pane, capture, prompt)
			}

			if pane == "submit" {
				writeWakeTestInput(t, client, pane, "\r")
				assertWakeHeld(t, srv, pane, capture, prompt+"\r")
				elapsed.Add(int64(quiet - time.Second))
				srv.flushWake(pane)
				assertWakeHeld(t, srv, pane, capture, prompt+"\r")
				elapsed.Add(int64(time.Second))
				srv.flushWake(pane)
			} else {
				setState(t, client, pane, StateRunning)
				setState(t, client, pane, StateDone)
			}
			waitForMailboxWake(t, capture, "after multiline")
		})
	}
}

func TestMailWakePassesFocusAndBackgroundInput(t *testing.T) {
	t.Parallel()
	srv, client := startTestServer(t, Config{})
	capture := openCapturePane(t, client, "background")
	setState(t, client, "background", StateDone)
	writeWakeTestInput(t, client, "background", "\x1b[I\x1b[O\x1b[<65;1;2M")
	notifyWakeTestPane(t, client, "background", "immediate background wake")
	waitForMailboxWake(t, capture, "immediate background wake")
	if held := srv.wakes.held("background"); held != 0 {
		t.Fatalf("background wake left %d pending notices", held)
	}
}

func TestMailWakeSettingsOptOuts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srv, client := startTestServer(t, Config{ConfigDir: dir})
	for _, tc := range []struct {
		pane, settings, input string
		live                  bool
	}{
		{pane: "quiet-off", settings: `{"mail.wakeQuietSeconds":0}`, input: "finish\x04"},
		{pane: "hold-off", settings: `{"mail.wakeHoldInLiveMode":false}`, live: true},
		{pane: "guard-off", settings: `{"mail.wakeGuardUnsubmittedInput":false,"mail.wakeQuietSeconds":0}`, input: "unfinished"},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		capture := openCapturePane(t, client, tc.pane)
		setState(t, client, tc.pane, StateDone)
		if tc.live {
			setWakeTestLive(t, client, "tui", tc.pane)
		}
		writeWakeTestInput(t, client, tc.pane, tc.input)
		notifyWakeTestPane(t, client, tc.pane, tc.pane)
		waitForMailboxWake(t, capture, tc.pane)
		if held := srv.wakes.held(tc.pane); held != 0 {
			t.Fatalf("%s left %d pending notices", tc.pane, held)
		}
	}
}

func TestMailInputTracksPasteAndIgnoresEscapeSequences(t *testing.T) {
	var input paneInput
	if active := input.line.Record([]byte("\x1b[1;5A\x1bOB\x1bOP")); !active || input.line.Unsubmitted() {
		t.Fatalf("arrow and function keys: active=%t, unsubmitted=%t", active, input.line.Unsubmitted())
	}
	if active := input.line.Record([]byte("\x1b[200~λ\n\x1b[201~")); !active || !input.line.Unsubmitted() {
		t.Fatalf("multiline paste: active=%t, unsubmitted=%t", active, input.line.Unsubmitted())
	}
	if active := input.line.Record([]byte("\x04\x1b[O")); !active || input.line.Unsubmitted() {
		t.Fatalf("Ctrl+D clears pending text: active=%t, unsubmitted=%t", active, input.line.Unsubmitted())
	}
}

func TestMailWakeHeldUntilRecipientIdleAndNotifyPaneMails(t *testing.T) {
	t.Parallel()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv, client := startTestServer(t, Config{Store: store, DisableMCP: true})
	l, stop := srv.callbacks.listen("orch")
	defer stop()
	capture := openCapturePane(t, client, "orch")
	ctx := context.Background()

	// A busy recipient gets the mail.received event but no keystrokes.
	setState(t, client, "orch", StateRunning)
	msg, err := store.SendMessage(data.MessageInput{From: "w0", To: "orch", Kind: data.MsgKindRequest, Subject: "look at this"}, daemonActor)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.NotifyMail(ctx, panehost.NoticeFromMessage(*msg)); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-l.ch:
		if ev.Event != EventMailReceived || ev.MessageID != msg.ID || ev.FromPane != "w0" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no mail.received event")
	}
	time.Sleep(100 * time.Millisecond)
	if got := fileText(capture); got != "" {
		t.Fatalf("wake typed into an active turn: %q", got)
	}

	// Its agent.done releases the held wake.
	setState(t, client, "orch", StateDone)
	waitFor(t, 3*time.Second, "wake paste", func() bool { return strings.Contains(fileText(capture), "look at this") })

	// notifyPane: the worker's agent.done becomes a mailbox report and, the
	// recipient being idle, an immediate wake.
	if err := NewClientPaneRuntime(srv.SocketPath(), "").(panehost.PaneCallbackRuntime).RegisterOnDone(ctx, "w1", panehost.PaneOnDone{NotifyPane: "orch"}); err != nil {
		t.Fatal(err)
	}
	setState(t, client, "w1", StateRunning)
	setState(t, client, "w1", StateDone)
	waitFor(t, 3*time.Second, "notifyPane wake", func() bool { return strings.Contains(fileText(capture), "agent.done w1") })
	inbox, err := store.Inbox(data.InboxQuery{Pane: "orch"})
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 2 || inbox[1].Text("msgKind") != data.MsgKindReport {
		t.Fatalf("inbox = %+v", inbox)
	}
	if from, _ := inbox[1].RefField("fromPane"); from.ID != "w1" {
		t.Fatalf("report from = %v", from)
	}
}

func TestHookRuleOnMatchesEventLists(t *testing.T) {
	t.Parallel()
	cases := []struct {
		on, event string
		want      bool
	}{
		{"", EventAgentDone, true},
		{"", EventAgentNeedsInput, false},
		{"*", EventMailReceived, true},
		{OnDoneNotifyEvents, EventAgentBlocked, true},
		{OnDoneNotifyEvents, EventMailReceived, false},
	}
	for _, c := range cases {
		r := HookRule{ID: "r", On: c.on, Run: HookRun{NotifyPane: "x"}}
		if got := r.Matches(AgentDoneEvent{Event: c.event}); got != c.want {
			t.Errorf("On %q event %q = %v, want %v", c.on, c.event, got, c.want)
		}
	}
}
