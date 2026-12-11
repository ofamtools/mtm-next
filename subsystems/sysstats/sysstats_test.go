package sysstats

import (
	"runtime"
	"syscall"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

func TestBusyPercentSince(t *testing.T) {
	cases := []struct {
		prior, now CPUTicks
		want       float64
	}{
		{CPUTicks{Busy: 100, Total: 1000}, CPUTicks{Busy: 150, Total: 1100}, 50},
		{CPUTicks{Busy: 100, Total: 1000}, CPUTicks{Busy: 100, Total: 1000}, 0},
		{CPUTicks{Busy: 500, Total: 1000}, CPUTicks{Busy: 400, Total: 1200}, 0},
		{CPUTicks{}, CPUTicks{Busy: 25, Total: 100}, 25},
	}
	for _, c := range cases {
		if got := c.now.BusyPercentSince(c.prior); got != c.want {
			t.Errorf("%+v since %+v = %v, want %v", c.now, c.prior, got, c.want)
		}
	}
}

func TestDiskFallsBackPastMissingPaths(t *testing.T) {
	path, free, total, err := Disk([]string{"/definitely/not/here", "/"})
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("statfs is darwin/linux only")
	}
	if err != nil || path != "/" || total == 0 || free > total {
		t.Fatalf("Disk = %q %d/%d %v", path, free, total, err)
	}
	if _, _, _, err := Disk([]string{"/definitely/not/here"}); err == nil {
		t.Fatal("Disk with no readable path must fail")
	}
}

// TestLiveSampleAccuracy reads the real host and checks every part against
// its invariants and, for disk, against an independent statfs of the same path.
func TestLiveSampleAccuracy(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("live sampling is darwin/linux only")
	}
	s := New()
	s.Prime()
	time.Sleep(150 * time.Millisecond)
	start := time.Now()
	stats := s.Sample()
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Errorf("Sample took %v; want a kernel-call-only read", took)
	}
	if !stats.KnownCPU() || stats.CPUPercent() < 0 || stats.CPUPercent() > 100 {
		t.Errorf("cpu = %v known=%v, want within [0,100]", stats.CPUPercent(), stats.KnownCPU())
	}
	if !stats.KnownMemory() || stats.MemUsed() == 0 || stats.MemUsed() > stats.MemTotal() {
		t.Errorf("memory = %d/%d, want 0 < used <= total", stats.MemUsed(), stats.MemTotal())
	}
	if stats.MemTotal() < 256<<20 {
		t.Errorf("memory total %d is implausibly small", stats.MemTotal())
	}
	if !stats.KnownDisk() || stats.DiskFree() > stats.DiskTotal() {
		t.Fatalf("disk = %d/%d at %q, want 0 <= free <= total", stats.DiskFree(), stats.DiskTotal(), stats.DiskPath())
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs(stats.DiskPath(), &fs); err != nil {
		t.Fatal(err)
	}
	wantTotal := uint64(fs.Blocks) * uint64(fs.Bsize)
	wantFree := uint64(fs.Bavail) * uint64(fs.Bsize)
	if stats.DiskTotal() != wantTotal {
		t.Errorf("disk total = %d, statfs(%s) = %d", stats.DiskTotal(), stats.DiskPath(), wantTotal)
	}
	// Free space moves while tests run; allow 1 GiB of drift.
	if diff := int64(stats.DiskFree()) - int64(wantFree); diff > 1<<30 || diff < -(1<<30) {
		t.Errorf("disk free = %d, statfs(%s) = %d", stats.DiskFree(), stats.DiskPath(), wantFree)
	}
	if paths := DiskPaths(); stats.DiskPath() != paths[0] {
		t.Errorf("disk path = %q, want $HOME volume %q first", stats.DiskPath(), paths[0])
	}
}

func TestRunEmitsUntilStopped(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("live sampling is darwin/linux only")
	}
	got := make(chan values.SystemStats, 4)
	stop := make(chan struct{})
	New().Run(20*time.Millisecond, stop, func(s values.SystemStats) {
		select {
		case got <- s:
		default:
		}
	})
	defer close(stop)
	for range 2 {
		select {
		case s := <-got:
			if !s.Sampled() || s.SampledAt().IsZero() {
				t.Fatalf("emitted an unsampled value %+v", s)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no sample within 2s")
		}
	}
}
