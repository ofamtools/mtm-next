package values

import "time"

// SystemStats is one immutable sample of host CPU, memory and disk usage.
// The sysstats subsystem fills it off the UI thread; the UI projects it with
// zero OS calls. A part that was never measured reports Known* false.
type SystemStats struct {
	cpuPercent float64
	cpuKnown   bool
	memUsed    uint64
	memTotal   uint64
	diskFree   uint64
	diskTotal  uint64
	diskPath   string
	sampledAt  time.Time
}

// WithCPU returns the sample carrying a CPU busy percentage clamped to [0, 100].
func (s SystemStats) WithCPU(percent float64) SystemStats {
	s.cpuPercent, s.cpuKnown = min(100, max(0, percent)), true
	return s
}

// WithMemory returns the sample carrying used and total physical memory in bytes.
func (s SystemStats) WithMemory(used, total uint64) SystemStats {
	s.memUsed, s.memTotal = min(used, total), total
	return s
}

// WithDisk returns the sample carrying free and total bytes of the volume at path.
func (s SystemStats) WithDisk(path string, free, total uint64) SystemStats {
	s.diskPath, s.diskFree, s.diskTotal = path, min(free, total), total
	return s
}

// At returns the sample stamped with the time it was taken.
func (s SystemStats) At(t time.Time) SystemStats { s.sampledAt = t; return s }

func (s SystemStats) CPUPercent() float64  { return s.cpuPercent }
func (s SystemStats) KnownCPU() bool       { return s.cpuKnown }
func (s SystemStats) MemUsed() uint64      { return s.memUsed }
func (s SystemStats) MemTotal() uint64     { return s.memTotal }
func (s SystemStats) KnownMemory() bool    { return s.memTotal > 0 }
func (s SystemStats) DiskFree() uint64     { return s.diskFree }
func (s SystemStats) DiskTotal() uint64    { return s.diskTotal }
func (s SystemStats) DiskPath() string     { return s.diskPath }
func (s SystemStats) KnownDisk() bool      { return s.diskTotal > 0 }
func (s SystemStats) SampledAt() time.Time { return s.sampledAt }

// Sampled reports whether any part of the sample was measured.
func (s SystemStats) Sampled() bool { return s.KnownCPU() || s.KnownMemory() || s.KnownDisk() }

// MemPercent is the share of physical memory in use, 0 when unknown.
func (s SystemStats) MemPercent() float64 { return percentOf(s.memUsed, s.memTotal) }

// DiskUsedPercent is the share of the volume in use, 0 when unknown.
func (s SystemStats) DiskUsedPercent() float64 {
	return percentOf(s.diskTotal-s.diskFree, s.diskTotal)
}

func percentOf(part, whole uint64) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole) * 100
}

// SystemStats returns the latest host sample carried by the screen.
func (s Screen) SystemStats() SystemStats { return s.systemStats }

// WithSystemStats returns the screen carrying stats as its latest host sample.
func (s Screen) WithSystemStats(stats SystemStats) Screen { s.systemStats = stats; return s }
