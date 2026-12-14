package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
)

func newTurnSummaryTestServer(t *testing.T, cfg Config, settings string) *Server {
	t.Helper()
	t.Setenv(EnvDisableTitleSummarizer, "1")
	cfg.ConfigDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(cfg.ConfigDir, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := data.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg.Store = store
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.turnSummarizer.Wait)
	return s
}

func createTurnSummaryTestRecord(t *testing.T, s *Server, kind string, fields map[string]any) *data.Record {
	t.Helper()
	rec, _, err := s.cfg.Store.Create(data.CreateInput{Kind: kind, Fields: fields}, core.Actor{Kind: "user", ID: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestEndTurnSummarizesInBackground(t *testing.T) {
	started, release := make(chan string, 1), make(chan struct{})
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	s := newTurnSummaryTestServer(t, Config{
		Clock: func() time.Time { return now },
		TurnSummaryRunner: func(ctx context.Context, _ config.TurnSummarySettings, prompt string) (string, string, string, error) {
			started <- prompt
			select {
			case <-release:
			case <-ctx.Done():
				return "", "", "", ctx.Err()
			}
			return "```json\n{\"summary\":\"Implemented live panes\",\"topic\":\"Live Panes\",\"topics\":[\"Live Panes\",\"Daemon\"]}\n```", "test-provider", "test-model", nil
		},
	}, "{}")
	defer close(release)
	pane := createTurnSummaryTestRecord(t, s, data.KindPane, map[string]any{"title": "Worker"})
	createTurnSummaryTestRecord(t, s, data.KindTurn, map[string]any{"title": "Earlier", "pane": pane.Ref(), "topic": "Live Panes"})

	s.beginTurn(HookEvent{PaneID: pane.ID, Prompt: "Implement daemon settings"})
	id := s.ActiveTurn(pane.ID)
	s.endTurn(HookEvent{PaneID: pane.ID, State: StateDone, FinalResponse: "Implementation complete"})
	select {
	case prompt := <-started:
		for _, text := range []string{`"existingTopics":["Live Panes"]`, "Implement daemon settings", "Implementation complete"} {
			if !strings.Contains(prompt, text) {
				t.Errorf("missing %q in runner prompt: %s", text, prompt)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("background runner did not start")
	}
	if s.turnSummarizer.NoteTurnDone(id) {
		t.Error("queued a duplicate summary")
	}
	release <- struct{}{}
	s.turnSummarizer.Wait()

	rec, err := s.cfg.Store.Get(core.Ref{Kind: data.KindTurn, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	want := TurnSummaryResult{"Implemented live panes", "Live Panes", []string{"Live Panes", "Daemon"}, "test-provider", "test-model"}
	if got := savedTurnSummary(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}
	if rec.Text("turnStatus") != "done" || rec.Text("summarizedAt") != now.Format(time.RFC3339) {
		t.Fatalf("finished turn = %+v", rec.Fields)
	}
}

func TestTurnSummaryFallbackAndOptOut(t *testing.T) {
	for _, tc := range []struct {
		name, settings string
		wantCalls      int
	}{
		{"runner failure", "{}", 1},
		{"deterministic mode", `{"turns.summary.mode":"deterministic"}`, 0},
		{"disabled", `{"turns.summary.enabled":false}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := newTurnSummaryTestServer(t, Config{
				TurnSummaryRunner: func(context.Context, config.TurnSummarySettings, string) (string, string, string, error) {
					calls++
					return "", "", "", errors.New("inference unavailable")
				},
			}, tc.settings)
			pane := createTurnSummaryTestRecord(t, s, data.KindPane, map[string]any{"title": "Worker"})
			createTurnSummaryTestRecord(t, s, data.KindTurn, map[string]any{"title": "Prior", "pane": pane.Ref(), "topic": "Daemon"})
			rec := createTurnSummaryTestRecord(t, s, data.KindTurn, map[string]any{
				"title": "Follow-up", "pane": pane.Ref(), "prompt": "Fix daemon retries", "response": "Retries now work",
				"summary": "Owner-written note",
			})
			if queued := s.turnSummarizer.NoteTurnDone(rec.ID); queued != (tc.name != "disabled") {
				t.Fatalf("queued = %v", queued)
			}
			s.turnSummarizer.Wait()
			if tc.name == "disabled" {
				saved, err := s.cfg.Store.Get(rec.Ref())
				if err != nil || saved.Text("summarizedAt") != "" {
					t.Fatalf("disabled worker changed turn: %+v, %v", saved, err)
				}
			}
			got, err := s.turnSummarizer.SummarizeTurn(context.Background(), rec.ID, false)
			if err != nil || got.Summary != "Owner-written note" || got.Topic != "Daemon" || got.Provider != "deterministic" {
				t.Fatalf("fallback = %+v, %v", got, err)
			}
			if calls != tc.wantCalls {
				t.Fatalf("runner calls = %d, want %d", calls, tc.wantCalls)
			}
			got, err = s.turnSummarizer.SummarizeTurn(context.Background(), rec.ID, true)
			if err != nil || got.Summary != "Retries now work" {
				t.Fatalf("forced update = %+v, %v", got, err)
			}
		})
	}
}

func TestTurnSummaryPreservesEditedSummary(t *testing.T) {
	s := newTurnSummaryTestServer(t, Config{}, `{"turns.summary.mode":"deterministic"}`)
	rec := createTurnSummaryTestRecord(t, s, data.KindTurn, map[string]any{"title": "Test", "response": "Initial answer"})
	ctx := context.Background()
	if _, err := s.turnSummarizer.SummarizeTurn(ctx, rec.ID, false); err != nil {
		t.Fatal(err)
	}
	edit := func(fields map[string]any) {
		t.Helper()
		if _, _, err := s.cfg.Store.Patch(data.PatchInput{Ref: rec.Ref(), Fields: fields}, core.Actor{Kind: "user", ID: "owner"}); err != nil {
			t.Fatal(err)
		}
	}
	edit(map[string]any{"topic": nil, "response": "Changed answer"})
	got, err := s.turnSummarizer.SummarizeTurn(ctx, rec.ID, false)
	if err != nil || got.Summary != "Changed answer" {
		t.Fatalf("generated summary refresh = %+v, %v", got, err)
	}
	edit(map[string]any{"topic": nil, "summary": "Owner edit"})
	got, err = s.turnSummarizer.SummarizeTurn(ctx, rec.ID, false)
	if err != nil || got.Summary != "Owner edit" || got.Topic == "" {
		t.Fatalf("owner edit = %+v, %v", got, err)
	}
}

func TestTurnSummaryAPIWires(t *testing.T) {
	for _, tc := range []struct {
		provider, path, authHeader, auth, textField string
		response                                    string
	}{
		{"openai", "/chat/completions", "Authorization", "Bearer test-key", "messages", `{"choices":[{"message":{"content":%q}}]}`},
		{"anthropic", "/messages", "x-api-key", "test-key", "messages", `{"content":[{"type":"text","text":%q}]}`},
		{"gemini", "/models/test-model:generateContent", "x-goog-api-key", "test-key", "contents", `{"candidates":[{"content":{"parts":[{"text":%q}]}}]}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			t.Setenv("MTM_TEST_SUMMARY_KEY", "test-key")
			prompt := buildTurnSummaryPrompt("Fix graph", "Fixed", []string{"Graph"})
			reply := `{"summary":"Graph fixed","topic":"Graph","topics":["Graph"]}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path || r.URL.RawQuery != "" ||
					r.Header.Get(tc.authHeader) != tc.auth || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("unexpected request: %s %s, auth = %q", r.Method, r.URL, r.Header.Get(tc.authHeader))
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				switch tc.provider {
				case "anthropic":
					if body["max_tokens"] != float64(300) || r.Header.Get("anthropic-version") != "2023-06-01" {
						t.Errorf("Anthropic headers/limits = %v / %v", r.Header, body)
					}
				case "openai":
					if body["temperature"] != 0.2 {
						t.Errorf("temperature = %v", body["temperature"])
					}
				}
				var want any = []any{map[string]any{"role": "user", "content": prompt}}
				if tc.provider == "gemini" {
					want = []any{map[string]any{"parts": []any{map[string]any{"text": prompt}}}}
				} else if body["model"] != "test-model" {
					t.Errorf("model = %v", body["model"])
				}
				if !reflect.DeepEqual(body[tc.textField], want) || !strings.Contains(prompt, `"existingTopics":["Graph"]`) {
					t.Errorf("%s = %#v", tc.textField, body[tc.textField])
				}
				_, _ = fmt.Fprintf(w, tc.response, reply)
			}))
			defer server.Close()

			cfg := config.TurnSummarySettings{
				Provider: tc.provider, APIBaseURL: server.URL, APIKeyEnv: "MTM_TEST_SUMMARY_KEY", Model: "test-model", TimeoutSeconds: 2,
			}
			raw, provider, model, err := runAPITurnSummary(context.Background(), cfg, prompt)
			got, ok := parseTurnSummaryJSON(raw, TurnSummaryResult{})
			if err != nil || !ok || got.Summary != "Graph fixed" || got.Topic != "Graph" || provider != tc.provider || model != cfg.Model {
				t.Fatalf("reply = %q, %q, %q, %v", raw, provider, model, err)
			}
		})
	}
}

func TestTurnSummaryHarnessCommand(t *testing.T) {
	t.Setenv("MTM_PANE_ID", "pane-secret")
	t.Setenv(EnvTurnSummarizerCmd, `test -z "$MTM_PANE_ID" && cat`)
	cfg := config.DefaultTurnSummarySettings()
	raw, provider, _, err := runHarnessTurnSummary(context.Background(), "", cfg, "prompt from stdin")
	if err != nil || raw != "prompt from stdin" || provider != cfg.Harness {
		t.Fatalf("script override = %q, %q, %v", raw, provider, err)
	}

	t.Setenv(EnvTurnSummarizerCmd, "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "harnesses.json"), []byte(`{
		"harnesses":{"test":{"name":"test","command":["printf","%s ","--model=old"],"headless":["--model","another"],"modelFlag":"--model"}}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Harness, cfg.Model = "test", "fresh"
	argv, _, model, err := turnSummaryHarnessCommand(dir, cfg)
	want := []string{"printf", "%s ", "--model", "fresh"}
	if err != nil || !reflect.DeepEqual(argv, want) || model != "fresh" {
		t.Fatalf("headless argv = %q, model = %q, error = %v", argv, model, err)
	}
}
