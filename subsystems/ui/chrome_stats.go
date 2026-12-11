package ui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/layout"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// System stats chrome: a pure projection of the Screen's latest
// values.SystemStats sample. It reads no OS state; cmd/mtm-next samples the
// host off the UI thread and carries each sample on the Screen.

// Stat tones: normal use draws in the default text tone.
const (
	statToneNormal  = "normal"
	statToneWarning = "warning"
	statToneError   = "error"
)

// statsTones resolves the configured warning and error thresholds.
type statsTones struct{ warn, err float64 }

func (p *Projector) statsTones() statsTones {
	return statsTones{
		warn: float64(p.settings.Int("chrome.systemStatsWarnPct", 80)),
		err:  float64(p.settings.Int("chrome.systemStatsErrorPct", 92)),
	}
}

// tone names the semantic tone for a percent of use.
func (t statsTones) tone(pct float64) string {
	switch {
	case pct > t.err:
		return statToneError
	case pct > t.warn:
		return statToneWarning
	}
	return statToneNormal
}

// SystemStatsRuns projects stats into inline runs such as
// "CPU 14% · RAM 18.4/32G · DISK 9.9/460G free"; unknown parts are left out.
func SystemStatsRuns(stats values.SystemStats, warnPct, errorPct int) []ochazukeui.InlineRun {
	return statsTones{warn: float64(warnPct), err: float64(errorPct)}.runs(stats)
}

func (t statsTones) runs(stats values.SystemStats) []ochazukeui.InlineRun {
	var runs []ochazukeui.InlineRun
	add := func(label, value, tone string) {
		if len(runs) > 0 {
			runs = append(runs, ochazukeui.InlineRun{Text: " · ", Tone: "muted"})
		}
		if tone == statToneNormal {
			tone = ""
		}
		runs = append(runs, ochazukeui.InlineRun{Text: label + " ", Tone: "muted"}, ochazukeui.InlineRun{Text: value, Tone: tone})
	}
	if stats.KnownCPU() {
		add("CPU", strconv.Itoa(int(stats.CPUPercent()+0.5))+"%", t.tone(stats.CPUPercent()))
	}
	if stats.KnownMemory() {
		add("RAM", FormatBytes(stats.MemUsed(), false)+"/"+FormatBytes(stats.MemTotal(), true), t.tone(stats.MemPercent()))
	}
	if stats.KnownDisk() {
		add("DISK", FormatBytes(stats.DiskFree(), false)+"/"+FormatBytes(stats.DiskTotal(), true)+" free", t.tone(stats.DiskUsedPercent()))
	}
	return runs
}

// FormatBytes renders a byte count in binary units (as df -h and Activity
// Monitor do): one decimal below 100, whole numbers above, and the unit
// letter only when unit is true ("18.4", "32G", "1.8T").
func FormatBytes(n uint64, unit bool) string {
	v, suffix := float64(n)/(1<<30), "G"
	if v >= 1000 {
		v, suffix = v/1024, "T"
	}
	var s string
	if v >= 100 {
		s = strconv.FormatFloat(v, 'f', 0, 64)
	} else {
		s = strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
	}
	if unit || suffix == "T" {
		s += suffix
	}
	return s
}

// systemStatsNode is the right-hand chrome cell, or false when the setting
// chrome.showSystemStats is off or no sample has arrived yet.
func (p *Projector) systemStatsNode(screen values.Screen) (ochazukeui.ViewNode, bool) {
	stats := screen.SystemStats()
	if !p.settings.Bool("chrome.showSystemStats", true) || !stats.Sampled() {
		return ochazukeui.ViewNode{}, false
	}
	tones := p.statsTones()
	runs := tones.runs(stats)
	width := 0
	for _, r := range runs {
		width += utf8.RuneCountInString(r.Text)
	}
	return ochazukeui.ViewNode{
		ID: "chrome/system-stats", Kind: ochazukeui.KindText, Box: layout.Constraints{FixedW: width, FixedH: 1},
		Props: map[string]any{"runs": runs},
		Facts: map[string]any{
			"cpuPercent": stats.CPUPercent(), "cpuTone": tones.tone(stats.CPUPercent()),
			"memUsed": stats.MemUsed(), "memTotal": stats.MemTotal(), "memTone": tones.tone(stats.MemPercent()),
			"diskFree": stats.DiskFree(), "diskTotal": stats.DiskTotal(), "diskPath": stats.DiskPath(),
			"diskTone": tones.tone(stats.DiskUsedPercent()),
		},
	}, true
}

// chromeRow places the system stats to the right of the top tab strip.
func (p *Projector) chromeRow(screen values.Screen, tabs ochazukeui.ViewNode) ochazukeui.ViewNode {
	stats, ok := p.systemStatsNode(screen)
	if !ok {
		return tabs
	}
	tabs.Box = layout.Constraints{FixedH: 1, Flex: 1}
	return ochazukeui.ViewNode{
		ID: "chrome", Kind: ochazukeui.KindHStack, Gap: 2, Box: layout.Constraints{FixedH: 1},
		Children: []ochazukeui.ViewNode{tabs, stats},
	}
}
