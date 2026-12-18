package promptfeed

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

// pagedEdgeReader simulates the real records engine: SQL-pushed paged Query for
// turns + Relations(ref) for single-call edge lookup without scanning Related(ref, hop).
type pagedEdgeReader struct {
	records       map[values.Ref]values.Record
	byKind        map[string][]values.Record
	edges         map[values.Ref][]values.RelativeRelation
	queryCalls    map[string]int
	relationCalls int
	relatedCalls  int
	loadCalls     int
	lastQueries   map[string]values.QuerySpec
	rev           int64
}

func newPagedEdgeReader() *pagedEdgeReader {
	return &pagedEdgeReader{
		records:     map[values.Ref]values.Record{},
		byKind:      map[string][]values.Record{},
		edges:       map[values.Ref][]values.RelativeRelation{},
		queryCalls:  map[string]int{},
		lastQueries: map[string]values.QuerySpec{},
		rev:         1,
	}
}

func (r *pagedEdgeReader) add(rec values.Record) {
	r.records[rec.Ref()] = rec
	r.byKind[rec.Kind()] = append(r.byKind[rec.Kind()], rec)
}

func (r *pagedEdgeReader) relate(from values.Ref, kind string, to values.Ref) {
	r.edges[from] = append(r.edges[from], values.RelativeRelation{Direction: "outgoing", Kind: kind, Target: to})
	r.edges[to] = append(r.edges[to], values.RelativeRelation{Direction: "incoming", Kind: kind, Target: from})
}

func (r *pagedEdgeReader) Load(ref values.Ref) (values.Record, error) {
	r.loadCalls++
	if rec, ok := r.records[ref]; ok {
		return rec, nil
	}
	return values.Record{}, nil
}

func (r *pagedEdgeReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	r.queryCalls[spec.Kind]++
	r.lastQueries[spec.Kind] = spec
	rows := slices.Clone(r.byKind[spec.Kind])
	if spec.SortBy == "createdAt" {
		slices.SortStableFunc(rows, func(a, b values.Record) int {
			return compareTurnTime(a, b, spec.Desc)
		})
	}
	if spec.Page != nil && spec.Query == "" && len(spec.Where) == 0 {
		total := len(rows)
		start := min(spec.Page.Offset(), total)
		end := min(start+spec.Page.MaxSize(), total)
		return values.NewPagedRecordSet(rows[start:end], r, spec, *spec.Page, total), nil
	}
	return values.NewRecordSet(rows, r), nil
}

func (r *pagedEdgeReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	r.relatedCalls++
	return nil, nil
}

func (r *pagedEdgeReader) Relations(ref values.Ref) ([]values.RelativeRelation, error) {
	r.relationCalls++
	return slices.Clone(r.edges[ref]), nil
}

func (r *pagedEdgeReader) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}

func (r *pagedEdgeReader) Rev() int64 { return r.rev }

func TestQueryTurnsFastPathPushdownAndSingleRelationCall(t *testing.T) {
	t.Parallel()

	reader := newPagedEdgeReader()
	pane := makeRecord("pane", "p1", values.Map{"title": "Perf Pane"})
	tag := makeRecord("tag", "tag1", values.Map{"title": "perf"})
	reader.add(pane)
	reader.add(tag)

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const totalTurns = 2500
	for i := 1; i <= totalTurns; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		turn := makeRecord("turn", fmt.Sprintf("t%04d", i), values.Map{
			"title":      fmt.Sprintf("Turn %d", i),
			"prompt":     fmt.Sprintf("Prompt %d", i),
			"response":   "Done",
			"pane":       pane.Ref(),
			"harness":    "claude-fable",
			"turnStatus": "done",
			"startedAt":  ts.Format(time.RFC3339),
			"endedAt":    ts.Add(20 * time.Second).Format(time.RFC3339),
			"createdAt":  ts.Format(time.RFC3339),
		})
		reader.add(turn)
		if i > totalTurns-10 {
			doc := makeRecord("document", fmt.Sprintf("d%04d", i), values.Map{
				"title":     fmt.Sprintf("Doc %d", i),
				"filePath":  fmt.Sprintf("/tmp/d%04d.md", i),
				"createdAt": ts.Add(5 * time.Second).Format(time.RFC3339),
			})
			reader.add(doc)
			reader.relate(doc.Ref(), relSpawnedBy, turn.Ref())
			reader.relate(turn.Ref(), tagKind, tag.Ref())
		}
	}

	svc := NewService(reader)
	page1, err := svc.QueryTurns(QueryFilterSpec{Page: 1, PageSize: 6, DedupeTurns: false})
	if err != nil {
		t.Fatalf("QueryTurns page 1: %v", err)
	}
	if page1.Len() != 6 || page1.TotalItems() != totalTurns {
		t.Fatalf("page1 len=%d total=%d, want 6/%d", page1.Len(), page1.TotalItems(), totalTurns)
	}

	// Verify SQL-pushed paged query on turns.
	turnQ := reader.lastQueries[turnKind]
	if turnQ.Page == nil || turnQ.Page.MaxSize() != 6 || turnQ.SortBy != "createdAt" || !turnQ.Desc {
		t.Fatalf("expected SQL-pushed paged query on turns, got %+v", turnQ)
	}

	// Verify ZERO Related() calls and EXACTLY 1 Relations() call per page turn (6 total).
	if reader.relatedCalls != 0 {
		t.Fatalf("expected 0 Related() calls when Relations() is available, got %d", reader.relatedCalls)
	}
	if reader.relationCalls != 6 {
		t.Fatalf("expected 6 Relations() calls (1 per page turn), got %d", reader.relationCalls)
	}

	// Verify windowed dotIndex issued ONE combined SQL-pushed query across all 6 temporal kinds.
	combinedQ := reader.lastQueries[""]
	if !strings.Contains(combinedQ.Query, temporalDotKindClause) ||
		!strings.Contains(combinedQ.Query, "createdAt>=") ||
		!strings.Contains(combinedQ.Query, "createdAt<=") {
		t.Errorf("dotIndex combined query missing kind+createdAt pushdown: %q", combinedQ.Query)
	}
	if reader.queryCalls[""] != 1 {
		t.Errorf("expected 1 combined dotIndex query, got %d", reader.queryCalls[""])
	}

	// Verify both dots AND tags hydrated from the single Relations() call.
	for _, rec := range page1.Items() {
		if dots := values.RecordTurnDots(rec); len(dots) != 1 {
			t.Errorf("turn %s dots = %d, want 1", rec.Ref().ID, len(dots))
		}
		if tags := values.RecordTurnTags(rec); !slices.Equal(tags, []string{"perf"}) {
			t.Errorf("turn %s tags = %v, want [perf]", rec.Ref().ID, tags)
		}
	}

	// Verify CountTurns hits rev cache with ZERO extra queries!
	queriesBefore := reader.queryCalls[turnKind]
	total, totalPages, pageNum, err := svc.CountTurns(QueryFilterSpec{Page: 1, PageSize: 6, DedupeTurns: false})
	if err != nil {
		t.Fatalf("CountTurns: %v", err)
	}
	if total != totalTurns || totalPages != (totalTurns+5)/6 || pageNum != 1 {
		t.Fatalf("CountTurns = (%d, %d, %d), want (%d, %d, 1)", total, totalPages, pageNum, totalTurns, (totalTurns+5)/6)
	}
	if reader.queryCalls[turnKind] != queriesBefore {
		t.Fatalf("CountTurns issued extra query: before=%d after=%d", queriesBefore, reader.queryCalls[turnKind])
	}
}

func BenchmarkQueryTurnsFastPath2500(b *testing.B) {
	reader := newPagedEdgeReader()
	pane := makeRecord("pane", "p1", values.Map{"title": "Bench Pane"})
	reader.add(pane)
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 2500; i++ {
		ts := base.Add(time.Duration(i) * time.Minute)
		reader.add(makeRecord("turn", fmt.Sprintf("t%04d", i), values.Map{
			"prompt":     fmt.Sprintf("Prompt %d", i),
			"response":   "Done",
			"pane":       pane.Ref(),
			"harness":    "claude-fable",
			"turnStatus": "done",
			"startedAt":  ts.Format(time.RFC3339),
			"endedAt":    ts.Add(15 * time.Second).Format(time.RFC3339),
			"createdAt":  ts.Format(time.RFC3339),
		}))
	}
	svc := NewService(reader)
	spec := QueryFilterSpec{Page: 1, PageSize: 6, DedupeTurns: true}
	b.ResetTimer()
	for range b.N {
		if _, err := svc.QueryTurns(spec); err != nil {
			b.Fatal(err)
		}
		if _, _, _, err := svc.CountTurns(spec); err != nil {
			b.Fatal(err)
		}
	}
}
