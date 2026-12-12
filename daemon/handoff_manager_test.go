package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

type fakeHandoffRunner struct {
	mu   sync.Mutex
	reqs []panehost.HandoffRequest
}

func (f *fakeHandoffRunner) Summarize(_ context.Context, req panehost.HandoffRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	return "# Handoff v" + string(rune('0'+len(f.reqs))) + "\n\nNext steps: ship it.", nil
}

func (f *fakeHandoffRunner) calls() []panehost.HandoffRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]panehost.HandoffRequest(nil), f.reqs...)
}

type handoffTestFixture struct {
	store      *data.Store
	mgr        *HandoffManager
	runner     *fakeHandoffRunner
	pane       *data.Record
	transcript string
	now        time.Time
	settings   config.HandoffSettings
}

func newHandoffTestFixture(t *testing.T) *handoffTestFixture {
	t.Helper()
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	dir := t.TempDir()
	f := &handoffTestFixture{
		store:      store,
		runner:     &fakeHandoffRunner{},
		transcript: filepath.Join(dir, "session.jsonl"),
		now:        time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		settings:   config.HandoffSettings{Auto: true, Harness: "claude-fable", EveryTurns: 3, OnBudgetWarn: true},
	}
	f.appendTranscript(t, "user: build the rotate verb\n")
	f.pane, _, err = store.Create(data.CreateInput{Kind: data.KindPane, Fields: map[string]any{
		"title": "Rotate work", "harness": "claude", "cwd": "/tmp/rotate-repo", "transcriptPath": f.transcript,
	}}, core.Actor{Kind: "agent", ID: "coord"})
	if err != nil {
		t.Fatal(err)
	}
	f.mgr = NewHandoffManager(store)
	f.mgr.Runner = f.runner
	f.mgr.Dir = filepath.Join(dir, "handoffs")
	f.mgr.Clock = func() time.Time { return f.now }
	f.mgr.Settings = func() config.HandoffSettings { return f.settings }
	return f
}

func (f *handoffTestFixture) appendTranscript(t *testing.T, text string) {
	t.Helper()
	file, err := os.OpenFile(f.transcript, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestHandoffCadenceSummarizesOnlyTheTranscriptDelta(t *testing.T) {
	t.Parallel()
	f := newHandoffTestFixture(t)
	var _ panehost.HandoffRefresher = f.mgr
	h := f.mgr
	id := f.pane.ID

	// agent.handoffEveryTurns = 3: the third finished turn starts a refresh.
	if h.NoteTurn(id) || h.NoteTurn(id) {
		t.Fatal("a refresh started before the turn cadence was reached")
	}
	if !h.NoteTurn(id) {
		t.Fatal("the third turn did not start a refresh")
	}
	h.Wait()
	if n := len(f.runner.calls()); n != 1 {
		t.Fatalf("summarizer ran %d times, want 1", n)
	}

	// Inside the debounce window nothing runs, however many turns finish.
	f.appendTranscript(t, "assistant: verbs are registered\n")
	for range 6 {
		h.NoteTurn(id)
	}
	h.Wait()
	if n := len(f.runner.calls()); n != 1 {
		t.Fatalf("summarizer ran %d times inside the debounce window, want 1", n)
	}

	// After it, a budget warning refreshes at once: only the new transcript
	// goes in, with the previous handoff.
	f.now = f.now.Add(DefaultHandoffDebounce + time.Second)
	if !h.NoteBudgetWarn(id) {
		t.Fatal("budget warning did not start a refresh")
	}
	h.Wait()
	calls := f.runner.calls()
	if len(calls) != 2 {
		t.Fatalf("summarizer ran %d times, want 2", len(calls))
	}
	second := calls[1]
	if strings.Contains(second.Delta, "build the rotate verb") || !strings.Contains(second.Delta, "verbs are registered") || !strings.Contains(second.Previous, "Handoff v1") {
		t.Fatalf("second request: delta %q previous %q", second.Delta, second.Previous)
	}

	// Nothing new in the transcript: a due refresh does not call the model.
	f.now = f.now.Add(DefaultHandoffDebounce + time.Second)
	h.NoteBudgetWarn(id)
	h.Wait()
	if n := len(f.runner.calls()); n != 2 {
		t.Fatalf("summarizer ran %d times with an unchanged transcript, want 2", n)
	}
}

func TestAutoHandoffOffNeverSummarizesInTheBackground(t *testing.T) {
	t.Parallel()
	f := newHandoffTestFixture(t)
	f.settings.Auto = false
	h := f.mgr

	for range 10 {
		if h.NoteTurn(f.pane.ID) {
			t.Fatal("a turn started a refresh with agent.autoHandoff off")
		}
	}
	if h.NoteBudgetWarn(f.pane.ID) {
		t.Fatal("a budget warning started a refresh with agent.autoHandoff off")
	}
	h.Wait()
	if n := len(f.runner.calls()); n != 0 {
		t.Fatalf("summarizer ran %d times with agent.autoHandoff off", n)
	}
	if _, has := f.store.PaneHandoffDocument(f.pane.Ref()); has {
		t.Fatal("a handoff document was created with agent.autoHandoff off")
	}
}
