package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/journey"
	"ofam.dev/ochazuke/core"
)

var journeyOwner = core.Actor{Kind: "user", ID: "owner"}

// quietSettings turns off the background work a Stop starts besides capture.
const quietSettings = `{"turns.summary.enabled": false, "agent.autoHandoff": false}`

// writeClaudeTranscript writes user turns as a Claude transcript.
func writeClaudeTranscript(t *testing.T, path string, turns ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, text := range turns {
		line, _ := json.Marshal(map[string]any{
			"type": "user", "timestamp": time.Date(2026, 12, 15, 10, i, 0, 0, time.UTC).Format(time.RFC3339),
			"message": map[string]any{"role": "user", "content": text},
		})
		b.Write(line)
		b.WriteString("\n")
		b.WriteString(`{"type":"assistant","message":{"role":"assistant","content":"actually pivot"}}` + "\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

var journeyTurns = []string{
	"Actually, let's rethink the modal primitive.",
	"Not what I meant: one renderer, it should always compose.",
	"plain words with no marker",
	"Scrap that; zero exceptions is a hard rule. Key sk-ant-AAAABBBBCCCCDDDDEEEE stays out.",
}

func newJourneyTestServer(t *testing.T, settings string) *Server {
	t.Helper()
	s := newTurnSummaryTestServer(t, Config{}, settings)
	t.Cleanup(s.journeys.Wait)
	s.journeys.debounce = 20 * time.Millisecond
	return s
}

func journeyDocs(t *testing.T, s *Server) []data.Record {
	t.Helper()
	docs, err := s.cfg.Store.RelatedRecords(core.Ref{Kind: data.KindTag, ID: journey.Tag}, data.RelTag, data.Incoming)
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

func TestJourneyCaptureOneDocumentPerSession(t *testing.T) {
	s := newJourneyTestServer(t, quietSettings)
	store := s.cfg.Store
	project := createTurnSummaryTestRecord(t, s, data.KindTask, map[string]any{"title": "Matomeru"})
	task := createTurnSummaryTestRecord(t, s, data.KindTask, map[string]any{"title": "Capture", "parent": project.Ref()})
	// A nested task: the project is its root; the pane also names a project.
	sub := createTurnSummaryTestRecord(t, s, data.KindTask, map[string]any{"title": "Capture hook", "parent": task.Ref()})
	other := createTurnSummaryTestRecord(t, s, data.KindTask, map[string]any{"title": "Hub"})
	pane := createTurnSummaryTestRecord(t, s, data.KindPane, map[string]any{"title": "Worker", "task": sub.Ref(), "project": other.Ref()})
	lane := createTurnSummaryTestRecord(t, s, data.KindLane, map[string]any{"title": "Capture lane", "laneStatus": "running"})
	// Worktree sessions are captured too.
	path := filepath.Join(t.TempDir(), ".worktrees", "lane", "sess-1.jsonl")
	writeClaudeTranscript(t, path, journeyTurns...)
	payload := map[string]any{"session_id": "sess-1", "transcript_path": path}
	send := func(state, event string) {
		t.Helper()
		p := map[string]any{"hook_event_name": event, "transcript_path": path}
		if event != "SessionEnd" {
			p["session_id"] = "sess-1" // SessionEnd comes without it: same document
		}
		r, _ := s.handleRequest(Request{Op: OpHookEvent, PaneID: pane.ID, Harness: "claude", Kind: HookKindState, State: state, Payload: p})
		if !r.OK {
			t.Fatalf("hook %s failed: %+v", event, r)
		}
	}
	r, _ := s.handleRequest(Request{Op: OpHookEvent, PaneID: pane.ID, Harness: "claude", Kind: HookKindState, State: StateRunning, Prompt: "rethink the modal", Payload: payload})
	if !r.OK {
		t.Fatal(r)
	}
	turnID := s.ActiveTurn(pane.ID)
	send(StateDone, "Stop")
	send(StateDone, "Stop")
	send(StateIdle, "SessionEnd")
	s.journeys.Wait()

	docs := journeyDocs(t, s)
	if len(docs) != 1 {
		t.Fatalf("journey documents = %d, want 1", len(docs))
	}
	doc := docs[0]
	if doc.Kind != data.KindDocument || doc.ID != journey.DocumentID(journey.ShapeClaude, transcriptIdentity(path)) {
		t.Fatalf("document = %s:%s", doc.Kind, doc.ID)
	}
	body := doc.Text("body")
	for _, turn := range journeyTurns {
		if want := strings.SplitN(turn, " Key", 2)[0]; !strings.Contains(body, want) {
			t.Errorf("body lacks turn %q", want)
		}
	}
	if strings.Contains(body, "sk-ant-") || !strings.Contains(doc.Text("title"), "Design journey: ") {
		t.Errorf("title %q, body:\n%s", doc.Text("title"), body)
	}
	if ref, ok := doc.RefField("task"); !ok || ref != sub.Ref() {
		t.Errorf("task = %v", ref)
	}
	related := func(from core.Ref, kind string) bool {
		recs, _ := store.RelatedRecords(from, kind, data.Outgoing)
		for _, rec := range recs {
			if rec.Ref() == doc.Ref() {
				return true
			}
		}
		return false
	}
	for name, ok := range map[string]bool{
		"pane created":      related(pane.Ref(), data.RelCreated),
		"no lane yet":       !related(lane.Ref(), data.RelCreated),
		"project related":   related(project.Ref(), data.RelRelated),
		"pane project":      related(other.Ref(), data.RelRelated),
		"subtask unrelated": !related(sub.Ref(), data.RelRelated),
		"spawned by turn":   turnID != "" && hasRelation(t, store, doc.Ref(), data.RelSpawnedBy, core.Ref{Kind: data.KindTurn, ID: turnID}),
		"task not related":  !related(task.Ref(), data.RelRelated),
	} {
		if !ok {
			t.Errorf("%s: missing", name)
		}
	}

	// The owner edits the body, a lane claims the pane, the session grows.
	if _, _, err := store.Patch(data.PatchInput{Ref: doc.Ref(), Fields: map[string]any{"body": "my notes"}}, journeyOwner); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Relate(data.RelateInput{From: lane.Ref(), Kind: data.RelClaim, To: pane.Ref()}, journeyOwner); err != nil {
		t.Fatal(err)
	}
	writeClaudeTranscript(t, path, append(journeyTurns, "Instead of tabs, compose presets.")...)
	send(StateDone, "Stop")
	s.journeys.Wait()
	got, err := store.Get(doc.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if got.Text("body") != "my notes" || got.Text("summary") == doc.Text("summary") {
		t.Fatalf("after owner edit: body %q, summary %q -> %q", got.Text("body"), doc.Text("summary"), got.Text("summary"))
	}
	if !related(lane.Ref(), data.RelCreated) || !related(pane.Ref(), data.RelCreated) {
		t.Fatal("links of a later Stop are missing")
	}

	// A deleted document is not made again.
	if _, err := store.Delete(doc.Ref(), journeyOwner); err != nil {
		t.Fatal(err)
	}
	send(StateIdle, "SessionEnd")
	s.journeys.Wait()
	if _, err := store.Get(doc.Ref()); err == nil {
		t.Fatal("deleted journey document came back")
	}
}

func hasRelation(t *testing.T, store *data.Store, from core.Ref, kind string, to core.Ref) bool {
	t.Helper()
	rels, err := store.Related(from, kind, data.Outgoing)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if rel.To == to {
			return true
		}
	}
	return false
}

func TestJourneyCaptureConcurrentDeliveries(t *testing.T) {
	s := newJourneyTestServer(t, quietSettings)
	s.journeys.debounce = 0
	path := filepath.Join(t.TempDir(), "sess-2.jsonl")
	writeClaudeTranscript(t, path, journeyTurns...)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			payload := map[string]any{"hook_event_name": "SessionEnd", "transcript_path": path}
			if i%2 == 0 {
				payload["session_id"] = "sess-2" // with and without: one document
			}
			s.journeys.Note(HookEvent{Harness: "claude", Kind: HookKindState, State: StateIdle, Payload: payload})
		})
		wg.Go(func() {
			if err := s.journeys.capture(captureRequest{harness: "claude", shape: journey.ShapeClaude, transcript: path, final: true}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	s.journeys.Wait()
	if docs := journeyDocs(t, s); len(docs) != 1 {
		t.Fatalf("journey documents = %d, want 1", len(docs))
	}
}

func TestJourneyCaptureFlushesOnShutdown(t *testing.T) {
	s := newJourneyTestServer(t, quietSettings)
	s.journeys.debounce = time.Hour
	path := filepath.Join(t.TempDir(), "sess-3.jsonl")
	writeClaudeTranscript(t, path, journeyTurns...)
	if !s.journeys.Note(HookEvent{Harness: "claude", Kind: HookKindState, State: StateDone,
		Payload: map[string]any{"hook_event_name": "Stop", "session_id": "sess-3", "transcript_path": path}}) {
		t.Fatal("Stop not scheduled")
	}
	s.journeys.stop()
	s.journeys.Wait()
	if docs := journeyDocs(t, s); len(docs) != 1 {
		t.Fatalf("journey documents after shutdown = %d, want 1", len(docs))
	}
	if s.journeys.Note(HookEvent{Harness: "claude", Kind: HookKindState, State: StateDone,
		Payload: map[string]any{"hook_event_name": "Stop", "session_id": "sess-3", "transcript_path": path}}) {
		t.Fatal("a stopped capture took a request")
	}
}

func TestJourneyCaptureWritesNothing(t *testing.T) {
	dir := t.TempDir()
	twoSignals := filepath.Join(dir, "two.jsonl")
	writeClaudeTranscript(t, twoSignals, journeyTurns[0], journeyTurns[1], journeyTurns[2])
	enough := filepath.Join(dir, "enough.jsonl")
	writeClaudeTranscript(t, enough, journeyTurns...)
	stop := func(path string) HookEvent {
		return HookEvent{Harness: "claude", Kind: HookKindState, State: StateDone,
			Payload: map[string]any{"hook_event_name": "Stop", "session_id": filepath.Base(path), "transcript_path": path}}
	}
	for name, tc := range map[string]struct {
		settings string
		ev       HookEvent
	}{
		"setting off":      {`{"turns.summary.enabled": false, "agent.autoHandoff": false, "hooks.captureDesignJourneys": false}`, stop(enough)},
		"two signal turns": {quietSettings, stop(twoSignals)},
		"no transcript":    {quietSettings, stop(filepath.Join(dir, "missing.jsonl"))},
	} {
		t.Run(name, func(t *testing.T) {
			s := newJourneyTestServer(t, tc.settings)
			s.journeys.Note(tc.ev)
			s.journeys.Wait()
			if docs := journeyDocs(t, s); len(docs) != 0 {
				t.Fatalf("journey documents = %d, want 0", len(docs))
			}
		})
	}
}

func TestCaptureRequestFrom(t *testing.T) {
	base := func() HookEvent {
		return HookEvent{PaneID: "p", Harness: "claude", Kind: HookKindState, State: StateDone,
			Payload: map[string]any{"hook_event_name": "Stop", "session_id": "s"}}
	}
	if req, ok := captureRequestFrom(base()); !ok || req.Final() || req.Key() != "claude\nsession:s" {
		t.Fatalf("Stop = %+v, %v", req, ok)
	}
	end := base()
	end.State, end.Payload["hook_event_name"] = StateIdle, "SessionEnd"
	if req, ok := captureRequestFrom(end); !ok || !req.Final() {
		t.Fatalf("SessionEnd = %+v, %v", req, ok)
	}
	for name, mutate := range map[string]func(*HookEvent){
		"interrupt": func(ev *HookEvent) { ev.State, ev.Payload["hook_event_name"] = StateIdle, "Interrupt" },
		"subagent":  func(ev *HookEvent) { ev.SubagentID = "helper" },
		"tool":      func(ev *HookEvent) { ev.Tool = "Bash" },
		"running":   func(ev *HookEvent) { ev.State, ev.Payload["hook_event_name"] = StateRunning, "UserPromptSubmit" },
		"gemini":    func(ev *HookEvent) { ev.Harness = "gemini" },
	} {
		ev := base()
		mutate(&ev)
		if _, ok := captureRequestFrom(ev); ok {
			t.Errorf("%s: captured", name)
		}
	}
}
