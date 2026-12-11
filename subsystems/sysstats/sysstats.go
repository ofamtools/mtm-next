// Package sysstats samples host CPU, memory and disk usage straight from the
// kernel (Mach on Darwin, /proc on Linux, statfs everywhere) with zero
// subprocesses. The Sysstats entry point keeps the prior CPU tick counters so each Sample
// reports the busy share since the last one.
package sysstats

import (
	"os"
	"sync"
	"syscall"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// CPUTicks is one reading of the cumulative CPU time counters, in ticks.
type CPUTicks struct {
	Busy  uint64
	Total uint64
}

// BusyPercentSince is the busy share of the ticks elapsed since prior.
// It is 0 when no tick elapsed or the counters went backwards.
func (t CPUTicks) BusyPercentSince(prior CPUTicks) float64 {
	if t.Total <= prior.Total || t.Busy < prior.Busy {
		return 0
	}
	busy := float64(t.Busy - prior.Busy)
	return min(100, busy/float64(t.Total-prior.Total)*100)
}

// Sysstats is the subsystem entry point: it reads the host and remembers the
// prior CPU ticks between samples.
type Sysstats struct {
	engine *engine
}

// engine owns the sampling state behind the entry point.
type engine struct {
	mu        sync.Mutex
	prior     CPUTicks
	primed    bool
	diskPaths []string
	now       func() time.Time
}

// New returns a Sysstats measuring the disk volume holding $HOME, falling back
// to the macOS Data volume and then the root volume.
func New() *Sysstats {
	return &Sysstats{engine: &engine{diskPaths: DiskPaths(), now: time.Now}}
}

// DiskPaths lists the paths whose volume reports disk free and total, in order.
func DiskPaths() []string {
	var paths []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, home)
	}
	return append(paths, "/System/Volumes/Data", "/")
}

// Prime records the current CPU ticks so the next Sample measures a fresh interval.
func (s *Sysstats) Prime() { s.engine.prime() }

// Sample reads CPU, memory and disk. A part the host cannot report stays
// unknown on the returned value; Sample never fails as a whole.
func (s *Sysstats) Sample() values.SystemStats { return s.engine.sample() }

func (e *engine) prime() {
	if ticks, err := readCPUTicks(); err == nil {
		e.mu.Lock()
		e.prior, e.primed = ticks, true
		e.mu.Unlock()
	}
}

// cpuSince swaps in ticks as the new prior and returns the previous one
// (zero, meaning since boot, when never primed).
func (e *engine) cpuSince(ticks CPUTicks) CPUTicks {
	e.mu.Lock()
	defer e.mu.Unlock()
	prior := e.prior
	if !e.primed {
		prior = CPUTicks{}
	}
	e.prior, e.primed = ticks, true
	return prior
}

func (e *engine) sample() values.SystemStats {
	stats := values.SystemStats{}.At(e.now())
	if ticks, err := readCPUTicks(); err == nil {
		stats = stats.WithCPU(ticks.BusyPercentSince(e.cpuSince(ticks)))
	}
	if used, total, err := readMemory(); err == nil && total > 0 {
		stats = stats.WithMemory(used, total)
	}
	if path, free, total, err := Disk(e.diskPaths); err == nil {
		stats = stats.WithDisk(path, free, total)
	}
	return stats
}

// Disk returns free (available to the user) and total bytes of the first
// path in paths whose volume statfs can read.
func Disk(paths []string) (path string, free, total uint64, err error) {
	err = syscall.ENOENT
	for _, p := range paths {
		if free, total, err = volumeBytes(p); err != nil || total == 0 {
			continue
		}
		return p, free, total, nil
	}
	if err == nil {
		err = syscall.ENOENT
	}
	return "", 0, 0, err
}

// Run samples every interval on its own goroutine and delivers each sample
// to emit until stop closes. The first sample arrives after a short priming
// interval so its CPU share is current rather than an average since boot.
func (s *Sysstats) Run(interval time.Duration, stop <-chan struct{}, emit func(values.SystemStats)) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	go func() {
		s.Prime()
		first := time.NewTimer(min(interval, 500*time.Millisecond))
		defer first.Stop()
		select {
		case <-stop:
			return
		case <-first.C:
			emit(s.Sample())
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				emit(s.Sample())
			}
		}
	}()
}
