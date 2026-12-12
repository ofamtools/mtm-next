package config_test

import (
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestCompositionOverridesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := loadConfig(t, dir)
	for kind, id := range map[string]string{"template": "record.title", "view": "record.summary", "view.scope": "tasks", "page": "task-summary"} {
		ref := values.Ref{Kind: kind, ID: id}
		rec, err := cfg.Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = rec.Set("title", "Override"); err != nil {
			t.Fatal(err)
		}
		fresh, err := loadConfig(t, dir).Load(ref)
		if err != nil || fresh.Title() != "Override" {
			t.Fatalf("%s: %q %v", ref, fresh.Title(), err)
		}
	}
}
