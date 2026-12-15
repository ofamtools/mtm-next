// Package transcripts reads the session logs agent harnesses write (JSON
// Lines) as one list of entries. Claude, Codex, Antigravity and OMP each
// write their own shapes; a line is recognised by its shape, so a pane needs
// no harness name to be read.
package transcripts

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"
)

// Entry kinds.
const (
	Prompt    = "prompt"    // text the agent was sent
	Reasoning = "reasoning" // the agent's thinking, where the harness writes it in the clear
	Tool      = "tool"      // a tool call
	Message   = "message"   // text the agent wrote
)

// Entry is one thing that happened in a session.
type Entry struct {
	At   time.Time
	Kind string
	Tool string
	Text string
}

const (
	maxText     = 4096 // runes kept of one entry
	maxSessions = 16   // logs kept parsed
)

type session struct {
	size    int64 // bytes parsed, up to the end of a line
	entries []Entry
	used    int64
}

// Reader keeps the logs it has parsed, so reading one again costs only the
// lines written since.
type Reader struct {
	mu       sync.Mutex
	clock    int64
	sessions map[string]*session
}

// NewReader returns a reader with nothing parsed.
func NewReader() *Reader { return &Reader{sessions: map[string]*session{}} }

// Between returns the entries of the log at path from start up to end, in
// file order. A zero end reads to the end of the log.
func (r *Reader) Between(path string, start, end time.Time) ([]Entry, error) {
	all, err := r.read(path)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, entry := range all {
		if !entry.At.Before(start) && (end.IsZero() || !entry.At.After(end)) {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (r *Reader) read(path string) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("transcripts: %s is not a regular file", path)
	}
	r.clock++
	known := r.sessions[path]
	if known == nil || info.Size() < known.size {
		known = &session{} // A log that shrank was written anew.
	}
	known.used = r.clock
	if info.Size() > known.size {
		if err := known.extend(path); err != nil {
			return nil, err
		}
	}
	r.sessions[path] = known
	r.evict()
	return slices.Clip(known.entries), nil
}

func (s *session) extend(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Seek(s.size, io.SeekStart); err != nil {
		return err
	}
	lines := bufio.NewReaderSize(file, 1<<16)
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil // A line still being written is read next time.
		}
		if err != nil {
			return err
		}
		s.size += int64(len(line))
		s.entries = append(s.entries, parseLine(bytes.TrimSpace(line))...)
	}
}

func (r *Reader) evict() {
	for len(r.sessions) > maxSessions {
		var oldest string
		for path, known := range r.sessions {
			if oldest == "" || known.used < r.sessions[oldest].used {
				oldest = path
			}
		}
		delete(r.sessions, oldest)
	}
}
