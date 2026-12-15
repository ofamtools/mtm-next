package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadJourneySettings(t *testing.T) {
	dir := t.TempDir()
	if !LoadJourneySettings(dir).Capture() || !LoadJourneySettings("").Capture() {
		t.Fatal("capture is on by default")
	}
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"hooks.captureDesignJourneys": false}`, false},
		{`{"hooks.captureDesignJourneys": true}`, true},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LoadJourneySettings(dir).Capture(); got != tc.want {
			t.Fatalf("%s: Capture() = %v, want %v", tc.body, got, tc.want)
		}
	}
}
