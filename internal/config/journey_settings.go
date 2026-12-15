package config

import (
	"os"
	"path/filepath"
	"strings"

	oconfig "ofam.dev/ochazuke/config"
)

// Design-journey capture settings, read from settings.json like every other
// setting.
const (
	// SetHooksCaptureDesignJourneys turns design-journey capture on agent
	// Stop and SessionEnd hooks on or off.
	SetHooksCaptureDesignJourneys = "hooks.captureDesignJourneys"

	DefaultHooksCaptureDesignJourneys = true
)

// JourneySettings are the resolved design-journey capture settings.
type JourneySettings struct {
	capture bool
}

// Capture reports whether agent stops save design journeys; false writes
// nothing.
func (s JourneySettings) Capture() bool { return s.capture }

// JourneySettingDefaults are the capture keys and defaults.
func JourneySettingDefaults() map[string]any {
	return map[string]any{SetHooksCaptureDesignJourneys: DefaultHooksCaptureDesignJourneys}
}

// LoadJourneySettings reads configDir's settings.json. A missing, empty or
// unreadable file gives the defaults.
func LoadJourneySettings(configDir string) JourneySettings {
	out := JourneySettings{capture: DefaultHooksCaptureDesignJourneys}
	if strings.TrimSpace(configDir) == "" {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(configDir, settingsFileName))
	if err != nil {
		return out
	}
	s, err := oconfig.LoadSettings(raw, JourneySettingDefaults())
	if err != nil {
		return out
	}
	out.capture = s.Bool(SetHooksCaptureDesignJourneys, out.capture)
	return out
}
