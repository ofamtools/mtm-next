package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

// TestSystemStatsSamplePaintsChrome feeds one sample through the Bubble Tea
// loop and checks the painted frame shows it beside the tab strip.
func TestSystemStatsSamplePaintsChrome(t *testing.T) {
	store, err := records.OpenStore(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := newModel(subsystems.NewConfiguredPrototype(store, nil, cfg), "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.frame.String(), "CPU ") {
		t.Fatal("chrome drew stats before any sample arrived")
	}
	const gib = 1 << 30
	stats := values.SystemStats{}.WithCPU(14).WithMemory(18*gib, 32*gib).WithDisk("/", 10*gib, 460*gib).At(time.Now())
	next, _ := m.Update(systemStatsMsg{stats: stats})
	m = next.(model)
	top := ansiSGR.ReplaceAllString(strings.SplitN(m.frame.String(), "\n", 2)[0], "")
	if !strings.Contains(top, "CPU 14% · RAM 18/32G · DISK 10/460G free") {
		t.Fatalf("top chrome line = %q", top)
	}
}

func TestStatsInterval(t *testing.T) {
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}
	if got := statsInterval(cfg.Settings()); got != 2*time.Second {
		t.Errorf("default interval = %v, want 2s", got)
	}
	if got := statsInterval(nil); got != 2*time.Second {
		t.Errorf("nil settings interval = %v, want 2s", got)
	}
}

var ansiSGR = regexp.MustCompile("\x1b\\[[0-9;]*m")
