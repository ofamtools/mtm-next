package config_test

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestSwatchCompactModeSetting(t *testing.T) {
	cfg := loadConfig(t, "")
	key := "ui.swatchStripCompactMode"
	if got := cfg.Settings().String(key, ""); got != "runs" {
		t.Fatalf("default = %q", got)
	}
	rec, err := cfg.Load(values.Ref{Kind: "setting", ID: key})
	if err != nil {
		t.Fatal(err)
	}
	if got := values.Args(rec.Raw()).Strings("options"); !slices.Equal(got, []string{"runs", "middle", "none"}) {
		t.Fatalf("options = %v", got)
	}
}
