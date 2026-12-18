package webproto

import (
	"fmt"
	"slices"
	"sync"
)

type traceLog struct {
	mu      sync.RWMutex
	limit   int
	seq     int
	entries []TraceEntry
}

func newTraceLog(limit int) *traceLog {
	if limit <= 0 {
		limit = 64
	}
	return &traceLog{
		limit:   limit,
		entries: make([]TraceEntry, 0, limit),
	}
}

func (l *traceLog) record(method, path string, status int, durationMs int64, detail string) TraceEntry {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.seq++
	entry := TraceEntry{
		ID:        fmt.Sprintf("tr-%04d", l.seq),
		Timestamp: nowUTC(),
		Method:    method,
		Path:      path,
		Status:    status,
		Duration:  durationMs,
		Detail:    detail,
	}
	l.entries = append(l.entries, entry)
	if len(l.entries) > l.limit {
		l.entries = slices.Clone(l.entries[len(l.entries)-l.limit:])
	}
	return entry
}

func (l *traceLog) snapshot() []TraceEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.entries)
}
