//go:build darwin

package sysstats

import "testing"

func TestActivityMonitorMemoryUsed(t *testing.T) {
	vm := vmStatistics64{internalPageCount: 1000, purgeableCount: 100, wireCount: 300, compressorPageCount: 50, freeCount: 9999}
	if got := vm.usedPages(); got != 1250 {
		t.Fatalf("used pages = %d, want internal-purgeable+wired+compressed = 1250", got)
	}
}
