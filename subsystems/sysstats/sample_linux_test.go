//go:build linux

package sysstats

import "testing"

func TestParseProcStat(t *testing.T) {
	ticks, err := parseProcStat([]byte("cpu  10 2 8 70 5 1 1 3 9 9\ncpu0 1 1 1 1 1 1 1 1\n"))
	if err != nil || ticks.Total != 100 || ticks.Busy != 25 {
		t.Fatalf("ticks = %+v, %v", ticks, err)
	}
}

func TestParseMeminfo(t *testing.T) {
	used, total, err := parseMeminfo([]byte("MemTotal:  1000 kB\nMemFree: 100 kB\nMemAvailable:  400 kB\n"))
	if err != nil || total != 1000*1024 || used != 600*1024 {
		t.Fatalf("used=%d total=%d err=%v", used, total, err)
	}
}
