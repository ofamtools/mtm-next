package ui

import (
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

const gib = 1 << 30

func sampleStats() values.SystemStats {
	return values.SystemStats{}.
		WithCPU(14.2).
		WithMemory(gb(18.4), 32*gib).
		WithDisk("/Users/me", gb(9.9), 460*gib).
		At(time.Unix(1, 0))
}

func runsText(runs []ochazukeui.InlineRun) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func TestSystemStatsChromeSetting(t *testing.T) {
	_, views, loader, _ := setup(t)
	page, err := loader.Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := loader.Mount(page).WithSystemStats(sampleStats())
	for _, show := range []bool{true, false} {
		tree := NewProjector(views, mapSettings{"chrome.showSystemStats": show}).Project(screen)
		node, found := findNode(tree.Root(), "chrome/system-stats")
		if found != show {
			t.Fatalf("chrome.showSystemStats=%t: stats node present=%t", show, found)
		}
		if _, ok := findNode(tree.Root(), "tabs"); !ok {
			t.Fatalf("chrome.showSystemStats=%t: tab strip missing", show)
		}
		if !show {
			continue
		}
		got := runsText(node.Props["runs"].([]ochazukeui.InlineRun))
		if want := "CPU 14% · RAM 18.4/32G · DISK 9.9/460G free"; got != want {
			t.Errorf("stats text = %q, want %q", got, want)
		}
		if node.Box.FixedW != len([]rune(got)) {
			t.Errorf("stats width = %d, want %d", node.Box.FixedW, len([]rune(got)))
		}
		if node.Facts["diskTone"] != statToneError || node.Facts["cpuTone"] != statToneNormal || node.Facts["memTone"] != statToneNormal {
			t.Errorf("tones = %v", node.Facts)
		}
	}
	// No sample yet: the chrome stays the plain tab strip.
	tree := NewProjector(views, nil).Project(loader.Mount(page))
	if _, found := findNode(tree.Root(), "chrome/system-stats"); found {
		t.Error("unsampled screen drew system stats")
	}
}

func TestSystemStatsTones(t *testing.T) {
	stats := values.SystemStats{}.WithCPU(85).WithMemory(95, 100).WithDisk("/", 50, 100)
	var tones []string
	for _, r := range SystemStatsRuns(stats, 80, 92) {
		if r.Tone != "muted" {
			tones = append(tones, r.Tone)
		}
	}
	if strings.Join(tones, ",") != "warning,error," {
		t.Errorf("value tones = %q, want warning,error,normal(\"\")", tones)
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		n    uint64
		unit bool
		want string
	}{
		{32 * gib, true, "32G"},
		{gb(18.44), false, "18.4"},
		{460 * gib, true, "460G"},
		{gb(142.6), false, "143"},
		{1800 * gib, true, "1.8T"},
		{0, false, "0"},
	}
	for _, c := range cases {
		if got := FormatBytes(c.n, c.unit); got != c.want {
			t.Errorf("FormatBytes(%d, %t) = %q, want %q", c.n, c.unit, got, c.want)
		}
	}
}

func gb(v float64) uint64 { return uint64(v * gib) }
