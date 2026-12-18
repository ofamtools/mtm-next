package subsystems_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/promptfeed"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

// countingPerfReader wraps a real SQLite GraphReader to record exact query and
// relation call counts while forwarding Relations() so real fast paths fire.
type countingPerfReader struct {
	inner         values.GraphReader
	queryByKind   map[string]int
	relatedCalls  int
	relationCalls int
	loadCalls     int
}

func newCountingPerfReader(inner values.GraphReader) *countingPerfReader {
	return &countingPerfReader{inner: inner, queryByKind: map[string]int{}}
}

func (c *countingPerfReader) reset() {
	c.queryByKind = map[string]int{}
	c.relatedCalls = 0
	c.relationCalls = 0
	c.loadCalls = 0
}

func (c *countingPerfReader) totalQueries() int {
	n := 0
	for _, v := range c.queryByKind {
		n += v
	}
	return n
}

func (c *countingPerfReader) Load(ref values.Ref) (values.Record, error) {
	c.loadCalls++
	return c.inner.Load(ref)
}

func (c *countingPerfReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	c.queryByKind[spec.Kind]++
	return c.inner.Query(spec)
}

func (c *countingPerfReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	c.relatedCalls++
	return c.inner.Related(from, targetKind)
}

func (c *countingPerfReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	c.relationCalls++
	if rr, ok := c.inner.(interface {
		Relations(values.Ref) ([]values.RelativeRelation, error)
	}); ok {
		return rr.Relations(ref)
	}
	return nil, nil
}

func (c *countingPerfReader) Schema(kind string) (values.Schema, bool) {
	return c.inner.Schema(kind)
}

func (c *countingPerfReader) Rev() int64 { return c.inner.Rev() }

func TestPromptFeedRealSQLitePerformance(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "prompt-feed-perf.db")
	store, err := data.Open(dbPath)
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	recs := records.New(store)
	const (
		numPanes    = 8
		numTurns    = 1500
		numCmdRuns  = 1500
		numDocs     = 120
		numQAs      = 100
		numContexts = 80
	)

	paneRefs := make([]values.Ref, numPanes)
	harnesses := []string{"claude-fable", "claude-opus", "codex-sol", "antigravity"}
	for i := range numPanes {
		p, err := recs.Create(data.KindPane, values.Map{
			"title":   fmt.Sprintf("Worker Pane %d", i+1),
			"harness": harnesses[i%len(harnesses)],
		})
		if err != nil {
			t.Fatalf("create pane %d: %v", i, err)
		}
		paneRefs[i] = p.Ref()
	}

	tagUrgent, err := recs.Create("tag", values.Map{"title": "urgent"})
	if err != nil {
		t.Fatalf("create tag: %v", err)
	}

	base := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	var latestTurn values.Record
	for i := 1; i <= numTurns; i++ {
		ts := base.Add(time.Duration(i) * 20 * time.Minute)
		paneRef := paneRefs[i%numPanes]
		status := "done"
		if i%7 == 0 {
			status = "interrupted"
		}
		prompt := fmt.Sprintf("Task prompt #%04d across workspace", i)
		if i == numTurns-1 {
			prompt = "Unique performance needle prompt"
		}
		rec, err := recs.Create(data.KindTurn, values.Map{
			"title":      prompt,
			"prompt":     prompt,
			"response":   fmt.Sprintf("Completed work for turn #%04d cleanly.", i),
			"pane":       paneRef,
			"harness":    harnesses[i%len(harnesses)],
			"turnStatus": status,
			"startedAt":  ts.Format(time.RFC3339),
			"endedAt":    ts.Add(2 * time.Minute).Format(time.RFC3339),
			"createdAt":  ts.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("create turn %d: %v", i, err)
		}
		if i == numTurns {
			latestTurn = rec
			if _, err := rec.Relate("tag", tagUrgent.Ref()); err != nil {
				t.Fatalf("relate tag: %v", err)
			}
		}
	}

	// Seed 1,500 non-subagent command runs spread across the timeline (must NOT slow down Page 1).
	for i := 1; i <= numCmdRuns; i++ {
		ts := base.Add(time.Duration(i) * 20 * time.Minute)
		if _, err := recs.Create(data.KindRun, values.Map{
			"title":     fmt.Sprintf("go test #%d", i),
			"runKind":   "command",
			"command":   "go test ./...",
			"pane":      paneRefs[i%numPanes],
			"createdAt": ts.Format(time.RFC3339),
		}); err != nil {
			t.Fatalf("create run %d: %v", i, err)
		}
	}

	// Seed 300 docs/questions/context deliverables across the timeline + attach 2 to latestTurn.
	for i := 1; i <= numDocs; i++ {
		ts := base.Add(time.Duration(i*12) * 20 * time.Minute)
		doc, err := recs.Create(data.KindDocument, values.Map{
			"title":     fmt.Sprintf("Report %03d", i),
			"filePath":  fmt.Sprintf("/tmp/report-%03d.md", i),
			"pane":      paneRefs[i%numPanes],
			"createdAt": ts.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("create doc %d: %v", i, err)
		}
		if i == numDocs {
			if _, err := doc.Relate(data.RelSpawnedBy, latestTurn.Ref()); err != nil {
				t.Fatalf("relate doc: %v", err)
			}
		}
	}
	for i := 1; i <= numQAs; i++ {
		ts := base.Add(time.Duration(i*15) * 20 * time.Minute)
		if _, err := recs.Create(data.KindQuestion, values.Map{
			"prompt":    fmt.Sprintf("Historical Q %03d", i),
			"answer":    "Answered",
			"pane":      paneRefs[i%numPanes],
			"createdAt": ts.Format(time.RFC3339),
		}); err != nil {
			t.Fatalf("create question %d: %v", i, err)
		}
	}
	for i := 1; i <= numContexts; i++ {
		ts := base.Add(time.Duration(i*18) * 20 * time.Minute)
		ctx, err := recs.Create(data.KindContext, values.Map{
			"title":       fmt.Sprintf("PR #%d", i),
			"contextKind": "pr",
			"value":       fmt.Sprintf("https://example.com/pr/%d", i),
			"pane":        paneRefs[i%numPanes],
			"createdAt":   ts.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("create context %d: %v", i, err)
		}
		if i == numContexts {
			if _, err := ctx.Relate(data.RelSpawnedBy, latestTurn.Ref()); err != nil {
				t.Fatalf("relate context: %v", err)
			}
		}
	}

	spy := newCountingPerfReader(recs.Reader())
	svc := promptfeed.New(spy)

	// 1. Cold Page 1 load (QueryTurns + CountTurns).
	spy.reset()
	specP1 := promptfeed.QueryFilterSpec{Page: 1, PageSize: 6, DedupeTurns: true}
	t0 := time.Now()
	p1, err := svc.QueryTurns(specP1)
	if err != nil {
		t.Fatalf("cold page 1 QueryTurns: %v", err)
	}
	p1Dur := time.Since(t0)

	tCount0 := time.Now()
	totalItems, totalPages, pageNum, err := svc.CountTurns(specP1)
	if err != nil {
		t.Fatalf("warm page 1 CountTurns: %v", err)
	}
	countDur := time.Since(tCount0)
	coldTotalDur := p1Dur + countDur

	t.Logf("COLD Page 1 (1500 turns + 1500 runs + 300 deliverables): QueryTurns=%v CountTurns=%v total=%v | queries=%d related=%d relations=%d loads=%d | pageLen=%d totalItems=%d",
		p1Dur, countDur, coldTotalDur, spy.totalQueries(), spy.relatedCalls, spy.relationCalls, spy.loadCalls, p1.Len(), totalItems)

	if p1.Len() != 6 || totalItems != numTurns || totalPages < 200 || pageNum != 1 {
		t.Fatalf("unexpected page 1 result: len=%d total=%d pages=%d page=%d", p1.Len(), totalItems, totalPages, pageNum)
	}
	if dots := values.RecordTurnDots(p1.Items()[0]); len(dots) < 2 {
		t.Fatalf("latestTurn expected >= 2 attached dots (doc + PR), got %d: %+v", len(dots), dots)
	}
	if spy.relatedCalls != 0 {
		t.Errorf("expected 0 Related() calls (using Relations() fast path), got %d", spy.relatedCalls)
	}
	if coldTotalDur > 200*time.Millisecond {
		t.Errorf("cold Page 1 load took %v, want < 200ms", coldTotalDur)
	}
	if countDur > 5*time.Millisecond {
		t.Errorf("warm CountTurns took %v, want < 5ms", countDur)
	}

	// 2. Warm Page 2 load (QueryTurns + CountTurns).
	spy.reset()
	specP2 := promptfeed.QueryFilterSpec{Page: 2, PageSize: 6, DedupeTurns: true}
	t2 := time.Now()
	p2, err := svc.QueryTurns(specP2)
	if err != nil {
		t.Fatalf("warm page 2 QueryTurns: %v", err)
	}
	p2Dur := time.Since(t2)
	t2Count := time.Now()
	_, _, _, err = svc.CountTurns(specP2)
	if err != nil {
		t.Fatalf("warm page 2 CountTurns: %v", err)
	}
	p2CountDur := time.Since(t2Count)
	t.Logf("WARM Page 2: QueryTurns=%v CountTurns=%v | queries=%d related=%d relations=%d loads=%d | pageLen=%d",
		p2Dur, p2CountDur, spy.totalQueries(), spy.relatedCalls, spy.relationCalls, spy.loadCalls, p2.Len())
	if p2.Len() != 6 {
		t.Fatalf("page 2 len = %d, want 6", p2.Len())
	}
	if p2CountDur > 5*time.Millisecond {
		t.Errorf("warm page 2 CountTurns took %v, want < 5ms", p2CountDur)
	}

	// 3. Filtered queries: pane (SQL indexed pushdown), date range (SQL created_at pushdown), status, search, tag.
	for _, tc := range []struct {
		name    string
		spec    promptfeed.QueryFilterSpec
		wantMin int
	}{
		{"filter-pane", promptfeed.QueryFilterSpec{Panes: []string{paneRefs[0].ID}, Page: 1, PageSize: 6, DedupeTurns: true}, 100},
		{"filter-date", promptfeed.QueryFilterSpec{FromDate: "2026-12-08", ToDate: "2026-12-09", Page: 1, PageSize: 6, DedupeTurns: true}, 50},
		{"filter-status", promptfeed.QueryFilterSpec{Statuses: []string{"interrupted"}, Page: 1, PageSize: 6, DedupeTurns: true}, 100},
		{"filter-search", promptfeed.QueryFilterSpec{Search: "performance needle", Page: 1, PageSize: 6, DedupeTurns: true}, 1},
		{"filter-tag", promptfeed.QueryFilterSpec{Tags: []string{"urgent"}, Page: 1, PageSize: 6, DedupeTurns: true}, 1},
	} {
		spy.reset()
		start := time.Now()
		res, err := svc.QueryTurns(tc.spec)
		if err != nil {
			t.Fatalf("%s QueryTurns: %v", tc.name, err)
		}
		dur := time.Since(start)
		cStart := time.Now()
		cnt, _, _, err := svc.CountTurns(tc.spec)
		if err != nil {
			t.Fatalf("%s CountTurns: %v", tc.name, err)
		}
		cDur := time.Since(cStart)
		t.Logf("%-14s QueryTurns=%v CountTurns=%v | queries=%d related=%d relations=%d | matched=%d",
			tc.name, dur, cDur, spy.totalQueries(), spy.relatedCalls, spy.relationCalls, cnt)
		if res.TotalItems() < tc.wantMin || cnt != res.TotalItems() {
			t.Errorf("%s matched=%d count=%d, want >= %d", tc.name, res.TotalItems(), cnt, tc.wantMin)
		}
		if cDur > 5*time.Millisecond {
			t.Errorf("%s warm CountTurns took %v, want < 5ms", tc.name, cDur)
		}
	}

	// 4. Full Prototype openPromptFeed timing on the same 3,300+ record SQLite DB.
	proto := subsystems.NewPrototype(store, nil)
	startOpen := time.Now()
	page, err := proto.UI().Open(values.Route{View: "prompt_feed"})
	if err != nil {
		t.Fatalf("open prompt_feed: %v", err)
	}
	openDur := time.Since(startOpen)
	t.Logf("FULL Prototype UI().Open(prompt_feed) on 3,300+ record DB: %v (regions=%d)", openDur, len(page.Regions()))
}
