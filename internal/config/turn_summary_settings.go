package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	oconfig "ofam.dev/ochazuke/config"
)

const (
	SetTurnSummaryEnabled        = "turns.summary.enabled"
	SetTurnSummaryMode           = "turns.summary.mode"
	SetTurnSummaryHarness        = "turns.summary.harness"
	SetTurnSummaryProvider       = "turns.summary.provider"
	SetTurnSummaryAPIBaseURL     = "turns.summary.apiBaseUrl"
	SetTurnSummaryModel          = "turns.summary.model"
	SetTurnSummaryAPIKeyEnv      = "turns.summary.apiKeyEnv"
	SetTurnSummaryTimeoutSeconds = "turns.summary.timeoutSeconds"
)

// TurnSummarySettings are the resolved turn summarization and tagging settings.
type TurnSummarySettings struct {
	Enabled        bool
	Mode           string
	Harness        string
	Provider       string
	APIBaseURL     string
	Model          string
	APIKeyEnv      string
	TimeoutSeconds int
}

func DefaultTurnSummarySettings() TurnSummarySettings {
	return TurnSummarySettings{
		Enabled: true, Mode: "auto", Harness: "claude-fable", Provider: "openai", TimeoutSeconds: 25,
	}
}

func TurnSummarySettingDefaults() map[string]any {
	d := DefaultTurnSummarySettings()
	return map[string]any{
		SetTurnSummaryEnabled: d.Enabled, SetTurnSummaryMode: d.Mode,
		SetTurnSummaryHarness: d.Harness, SetTurnSummaryProvider: d.Provider,
		SetTurnSummaryAPIBaseURL: d.APIBaseURL, SetTurnSummaryModel: d.Model,
		SetTurnSummaryAPIKeyEnv: d.APIKeyEnv, SetTurnSummaryTimeoutSeconds: d.TimeoutSeconds,
	}
}

// LoadTurnSummarySettings reads settings.json, using defaults for missing values.
func LoadTurnSummarySettings(configDir string) TurnSummarySettings {
	out := DefaultTurnSummarySettings()
	if strings.TrimSpace(configDir) == "" {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(configDir, settingsFileName))
	if err != nil {
		return out
	}
	s, err := oconfig.LoadSettings(raw, TurnSummarySettingDefaults())
	if err != nil {
		return out
	}
	out.Enabled = s.Bool(SetTurnSummaryEnabled, out.Enabled)
	if mode := strings.TrimSpace(s.String(SetTurnSummaryMode, out.Mode)); slices.Contains([]string{"auto", "harness", "api", "deterministic"}, mode) {
		out.Mode = mode
	}
	if h := strings.TrimSpace(s.String(SetTurnSummaryHarness, out.Harness)); h != "" {
		out.Harness = h
	}
	if provider := strings.TrimSpace(s.String(SetTurnSummaryProvider, out.Provider)); provider == "custom" || DefaultBaseURL(provider) != "" {
		out.Provider = provider
	}
	out.APIBaseURL = strings.TrimSpace(s.String(SetTurnSummaryAPIBaseURL, out.APIBaseURL))
	out.Model = strings.TrimSpace(s.String(SetTurnSummaryModel, out.Model))
	out.APIKeyEnv = strings.TrimSpace(s.String(SetTurnSummaryAPIKeyEnv, out.APIKeyEnv))
	out.TimeoutSeconds = min(120, max(1, s.Int(SetTurnSummaryTimeoutSeconds, out.TimeoutSeconds)))
	return out
}

var turnSummaryEndpoints = map[string]struct{ baseURL, keyEnv string }{
	"openai":    {"https://api.openai.com/v1", "OPENAI_API_KEY"},
	"anthropic": {"https://api.anthropic.com/v1", "ANTHROPIC_API_KEY"},
	"gemini":    {"https://generativelanguage.googleapis.com/v1beta", "GEMINI_API_KEY"},
	"ollama":    {"http://127.0.0.1:11434/v1", ""},
	"omniroute": {"http://127.0.0.1:20128/v1", "OMNIROUTE_API_KEY"},
}

func DefaultBaseURL(provider string) string   { return turnSummaryEndpoints[provider].baseURL }
func DefaultAPIKeyEnv(provider string) string { return turnSummaryEndpoints[provider].keyEnv }
