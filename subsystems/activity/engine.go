package activity

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ofam.dev/mtm-next/ext/transcripts"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	maxRemembered = 20000           // events kept by id
	recentTurns   = 20              // turns the plain activity.event list covers
	probeEvery    = 2 * time.Second // how often growing logs are looked at
)

// engine answers activity.event records. Events are told from their turn each
// time they are asked for; those told before are kept by id, so a write that
// looks one up needs no query of its own.
type engine struct {
	reader  values.GraphReader
	changes ChangeSource
	logs    *transcripts.Reader

	mu     sync.Mutex
	events map[string]values.Record
	live   map[string]int64 // logs of running turns, by the size last seen

	revision  atomic.Int64
	nextProbe atomic.Int64
}

func newEngine(reader values.GraphReader, changes ChangeSource) *engine {
	return &engine{
		reader: reader, changes: changes, logs: transcripts.NewReader(),
		events: map[string]values.Record{}, live: map[string]int64{},
	}
}

// ListsBy names the filters that pick which events are read.
func (e *engine) ListsBy() []string { return []string{"turn"} }

// Query lists the events of one turn, or those of the latest turns with the
// latest destructive changes.
func (e *engine) Query(spec values.QuerySpec) (values.RecordSet, error) {
	if spec.Kind != Kind {
		return values.RecordSet{}, nil
	}
	if turn, ok := refValue(spec.Where["turn"]); ok {
		rows, err := e.Related(turn, Kind)
		return spec.SelectRecords(rows, e.reader), err
	}
	turns, err := e.reader.Query(values.QuerySpec{Kind: "turn", SortBy: "createdAt", Desc: true, Limit: recentTurns})
	if err != nil {
		return values.RecordSet{}, err
	}
	var rows []values.Record
	for _, turn := range turns.Items() {
		rows = append(rows, e.turnEvents(turn)...)
	}
	milestones, err := e.milestones(values.Ref{}, recentTurns)
	if err != nil {
		return values.RecordSet{}, err
	}
	return spec.SelectRecords(append(rows, milestones...), e.reader), nil
}

func refValue(value any) (values.Ref, bool) {
	switch v := value.(type) {
	case values.Ref:
		return v, !v.IsZero()
	case string:
		kind, id, ok := strings.Cut(v, ":")
		if !ok {
			return values.Ref{Kind: "turn", ID: v}, v != ""
		}
		return values.Ref{Kind: kind, ID: id}, id != ""
	}
	return values.Ref{}, false
}

// Load reads one event by id: "<turn>/<n>", "<turn>/reply" or "change/<n>".
func (e *engine) Load(ref values.Ref) (values.Record, error) {
	e.mu.Lock()
	known, ok := e.events[ref.ID]
	e.mu.Unlock()
	if ok {
		return known, nil
	}
	turn, _, ok := strings.Cut(ref.ID, "/")
	if ok && turn != changePrefix {
		if _, err := e.Related(values.Ref{Kind: "turn", ID: turn}, Kind); err != nil {
			return values.Record{}, err
		}
	} else if ok {
		if _, err := e.milestone(ref.ID); err != nil {
			return values.Record{}, err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if known, ok = e.events[ref.ID]; ok {
		return known, nil
	}
	return values.Record{}, fmt.Errorf("activity: no event %q", ref.ID)
}

// Related answers the events of a turn.
func (e *engine) Related(from values.Ref, kind string) ([]values.Record, error) {
	if from.Kind != "turn" || kind != Kind {
		return nil, nil
	}
	turn, err := e.reader.Load(from)
	if err != nil {
		return nil, err
	}
	return e.turnEvents(turn), nil
}

// Schema declares nothing: the noun file holds the fields, and the store
// answers with them when its source has none to add.
func (e *engine) Schema(string) (values.Schema, bool) { return values.Schema{}, false }

// Rev grows when the log of a running turn that was read has grown since.
func (e *engine) Rev() int64 {
	now, next := time.Now().UnixNano(), e.nextProbe.Load()
	if now < next || !e.nextProbe.CompareAndSwap(next, now+int64(probeEvery)) {
		return e.revision.Load()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for path, seen := range e.live {
		info, err := os.Stat(path)
		if err != nil || info.Size() != seen {
			delete(e.live, path) // Reading the turn again watches it again.
			e.revision.Add(1)
		}
	}
	return e.revision.Load()
}

// turnEvents reads a turn's events. A turn whose log is gone still has the
// reply the store keeps.
func (e *engine) turnEvents(turn values.Record) []values.Record {
	span := newTurnSpan(turn)
	var entries []transcripts.Entry
	if path := e.logPath(turn); path != "" && !span.start.IsZero() {
		if span.end.IsZero() {
			e.watch(path)
		}
		start, end := span.window()
		entries, _ = e.logs.Between(path, start, end)
	}
	told := span.Events(entries)
	out := make([]values.Record, len(told))
	for i, event := range told {
		out[i] = event.Record()
	}
	e.remember(out)
	return out
}

func (e *engine) watch(path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.live[path] = info.Size()
}

func (e *engine) remember(rows []values.Record) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.events)+len(rows) > maxRemembered {
		clear(e.events)
	}
	for _, rec := range rows {
		e.events[rec.Ref().ID] = rec
	}
}

// logPath finds the log of the turn's session. A pane names the log of its
// current session; the logs of its earlier ones lie beside it.
func (e *engine) logPath(turn values.Record) string {
	pane, ok := turn.Field("pane").AsRef()
	if !ok || pane.IsZero() {
		return ""
	}
	rec, err := e.reader.Load(pane)
	if err != nil {
		return ""
	}
	path, session := rec.Field("transcriptPath").DisplayText(), turn.Field("sessionId").DisplayText()
	if path == "" || session == "" || strings.Contains(path, session) {
		return path
	}
	if current := rec.Field("sessionId").DisplayText(); session == current {
		return path
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return ""
	}
	i := slices.IndexFunc(files, func(file os.DirEntry) bool {
		return !file.IsDir() && strings.HasSuffix(file.Name(), session+".jsonl")
	})
	if i < 0 {
		return ""
	}
	return filepath.Join(filepath.Dir(path), files[i].Name())
}
