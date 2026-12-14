package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadTurnSummarySettings(t *testing.T) {
	dir := t.TempDir()
	want := TurnSummarySettings{Enabled: true, Mode: "auto", Harness: "claude-fable", Provider: "openai", TimeoutSeconds: 25}
	if got := LoadTurnSummarySettings(dir); got != want || len(TurnSummarySettingDefaults()) != 8 {
		t.Fatalf("defaults = %+v (%v)", got, TurnSummarySettingDefaults())
	}

	load := func(raw string) TurnSummarySettings {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadTurnSummarySettings(dir)
	}
	got := load(`{
		// Partial overrides leave the default harness.
		"turns.summary.enabled": false,
		"turns.summary.mode": "api",
		"turns.summary.provider": "custom",
		"turns.summary.apiBaseUrl": "http://localhost/v1",
		"turns.summary.model": "summary-model",
		"turns.summary.apiKeyEnv": "SUMMARY_KEY",
		"turns.summary.timeoutSeconds": 500
	}`)
	want = TurnSummarySettings{
		Mode: "api", Harness: "claude-fable", Provider: "custom", APIBaseURL: "http://localhost/v1",
		Model: "summary-model", APIKeyEnv: "SUMMARY_KEY", TimeoutSeconds: 120,
	}
	if got != want {
		t.Fatalf("overrides = %+v, want %+v", got, want)
	}
	got = load(`{"turns.summary.mode":"invalid","turns.summary.provider":"invalid","turns.summary.timeoutSeconds":-2}`)
	if got.Mode != "auto" || got.Provider != "openai" || got.TimeoutSeconds != 1 {
		t.Fatalf("invalid mode/provider and low timeout = %+v", got)
	}
}

func TestTurnSummaryProviderDefaults(t *testing.T) {
	for _, tc := range []struct{ provider, base, key string }{
		{"openai", "https://api.openai.com/v1", "OPENAI_API_KEY"},
		{"anthropic", "https://api.anthropic.com/v1", "ANTHROPIC_API_KEY"},
		{"gemini", "https://generativelanguage.googleapis.com/v1beta", "GEMINI_API_KEY"},
		{"ollama", "http://127.0.0.1:11434/v1", ""},
		{"omniroute", "http://127.0.0.1:20128/v1", "OMNIROUTE_API_KEY"},
		{"custom", "", ""},
	} {
		if base, key := DefaultBaseURL(tc.provider), DefaultAPIKeyEnv(tc.provider); base != tc.base || key != tc.key {
			t.Errorf("%s defaults = %q, %q, want %q, %q", tc.provider, base, key, tc.base, tc.key)
		}
	}
}
