package values

import (
	"fmt"
	"strings"
	"testing"
)

// workDotsGraph is a task with lanes in every laneStatus the lane schema
// declares: 2 done, 1 running, 1 review, 4 planned. Lanes carry a stage,
// an attempt and line counts for the distinct and parts modes.
func workDotsGraph(t *testing.T) (Record, *testRelationGraphReader) {
	t.Helper()
	g := newTestRelationGraphReader()
	lane := g.schemas["lane"]
	for i, field := range lane.Fields {
		if field.Name == "laneStatus" {
			lane.Fields[i].Choices = []ChoiceOption{
				{Value: "planned", Icon: "○", Tone: "state.planned"},
				{Value: "running", Icon: "▶", Tone: "state.working"},
				{Value: "review", Icon: "◉", Tone: "state.review"},
				{Value: "merged", Icon: "✓", Tone: "state.done.dim", Ends: true},
				{Value: "done", Icon: "✓", Tone: "state.done.dim", Ends: true},
				{Value: "cancelled", Icon: "✕", Tone: "state.cancelled", Ends: true},
			}
		}
	}
	g.schemas["lane"] = lane
	task := g.add("task", "t1", Map{"title": "Refactor pane chrome"})
	lanes := []Map{
		{"laneStatus": "planned", "stage": "plan", "attempt": 1, "added": 10, "removed": 1},
		{"laneStatus": "running", "stage": "build", "attempt": 2, "added": 200, "removed": 230},
		{"laneStatus": "done", "stage": "plan", "attempt": 2, "added": 13, "removed": 3},
		{"laneStatus": "planned", "stage": "test", "attempt": 1},
		{"laneStatus": "review", "stage": "build", "attempt": 1},
		{"laneStatus": "merged", "stage": "ship", "attempt": 1},
		{"laneStatus": "planned", "stage": "docs", "attempt": 1},
		{"laneStatus": "planned", "stage": "docs", "attempt": 3},
	}
	for i, raw := range lanes {
		raw["createdAt"] = fmt.Sprintf("2026-12-15T10:0%d:00Z", i)
		g.link(task.Ref(), "lane", g.add("lane", fmt.Sprintf("l%d", i), raw).Ref())
	}
	return task, g
}

func projectWorkDots(t *testing.T, task Record, column OutlineGutterColumn) string {
	t.Helper()
	cells, err := Outline{}.ProjectGutters([]Record{task}, []OutlineGutterColumn{column})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, run := range cells[task.Ref()][0] {
		b.WriteString(run.Label)
	}
	return b.String()
}

func TestWorkDotsPresentations(t *testing.T) {
	task, _ := workDotsGraph(t)
	lanes := []OutlineGutterSource{{Path: []string{"lane"}, Field: "laneStatus"}}
	off := false
	tests := []struct {
		name   string
		column OutlineGutterColumn
		want   string
	}{
		{"first", OutlineGutterColumn{Sources: lanes}, "planned"},
		{"count", OutlineGutterColumn{CountPrefix: "#", Sources: lanes}, "#8"},
		{"dots graph order", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentDots}, Sources: lanes}, "○▶✓○◉✓○○"},
		{"dots progress capped", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentDots, Order: WorkDotsOrderProgress, Max: 6}, Sources: lanes}, "✓✓◉▶○○ +2"},
		{"dots custom overflow", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentDots, Order: WorkDotsOrderProgress, Max: 3, Overflow: "N more"}, Sources: lanes}, "✓✓◉ 5 more"},
		{"dots by property", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentDots, Order: "attempt"}, Sources: lanes}, "○○◉✓○▶✓○"},
		{"dots latest per stage", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentDots, DistinctBy: "stage", LatestBy: "attempt"}, Sources: lanes}, "✓▶○✓○"},
		{"dots map overrides schema", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentDots, Max: 2}, Sources: []OutlineGutterSource{{Path: []string{"lane"}, Field: "laneStatus", Map: map[string]ChoiceOption{"planned": {Label: "·"}}}}}, "·▶ +6"},
		{"parts", OutlineGutterColumn{WorkDots: WorkDots{Present: GutterPresentParts, Parts: []WorkDotsPart{
			{Field: "attempt", Aggregate: "max", Prefix: "×"},
			{Field: "missing", HideZero: true},
			{Field: "added", Prefix: "+"},
			{Field: "removed", Prefix: "/−", Attach: true},
		}}, Sources: lanes}, "×3 +223/−234"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := projectWorkDots(t, task, tt.column); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
	if column := (OutlineGutterColumn{Enabled: &off}); column.On() {
		t.Fatal("enabled false must turn the column off")
	}
}

func TestWorkDotsTones(t *testing.T) {
	task, _ := workDotsGraph(t)
	cells, err := Outline{}.ProjectGutters([]Record{task}, []OutlineGutterColumn{{
		WorkDots: WorkDots{Present: GutterPresentDots, Order: WorkDotsOrderProgress, Max: 4},
		Sources:  []OutlineGutterSource{{Path: []string{"lane"}, Field: "laneStatus"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var tones []string
	for _, run := range cells[task.Ref()][0] {
		tones = append(tones, run.Tone)
	}
	want := "state.done.dim state.done.dim state.review state.working muted"
	if got := strings.Join(tones, " "); got != want {
		t.Fatalf("tones %q, want %q", got, want)
	}
}

// countingBatchReader counts graph reads: batched related reads and single
// Related calls.
type countingBatchReader struct {
	*testRelationGraphReader
	batches, singles int
}

func (r *countingBatchReader) Related(from Ref, kind string) ([]Record, error) {
	r.singles++
	return r.testRelationGraphReader.Related(from, kind)
}

func (r *countingBatchReader) RelatedBatch(from []Ref, hops []string) (map[Ref]map[string][]Record, error) {
	r.batches++
	out := make(map[Ref]map[string][]Record, len(from))
	for _, ref := range from {
		out[ref] = map[string][]Record{}
		for _, hop := range hops {
			out[ref][hop], _ = r.testRelationGraphReader.Related(ref, hop)
		}
	}
	return out, nil
}

// Work dots read every visible row's lanes in one batched read per paint:
// the number of graph reads does not grow with the number of rows.
func TestWorkDotsBatchReadsIndependentOfRowCount(t *testing.T) {
	column := OutlineGutterColumn{
		WorkDots: WorkDots{Present: GutterPresentDots, Order: WorkDotsOrderProgress},
		Sources:  []OutlineGutterSource{{Path: []string{"lane"}, Field: "laneStatus"}},
	}
	reads := func(rowCount int) (int, int) {
		base := newTestRelationGraphReader()
		reader := &countingBatchReader{testRelationGraphReader: base}
		var rows []Record
		for i := range rowCount {
			ref := Ref{Kind: "task", ID: fmt.Sprintf("t%d", i)}
			base.records[ref] = NewRecord(ref, base.schemas["task"], Map{"title": ref.ID}, reader, nil)
			rows = append(rows, base.records[ref])
			for j := range 3 {
				lane := Ref{Kind: "lane", ID: fmt.Sprintf("l%d-%d", i, j)}
				base.records[lane] = NewRecord(lane, base.schemas["lane"], Map{"laneStatus": "running"}, reader, nil)
				base.link(ref, "lane", lane)
			}
		}
		if _, err := (Outline{}).ProjectGutters(rows, []OutlineGutterColumn{column}); err != nil {
			t.Fatal(err)
		}
		return reader.batches, reader.singles
	}
	oneBatches, oneSingles := reads(1)
	manyBatches, manySingles := reads(50)
	if oneBatches != 1 || manyBatches != oneBatches || manySingles != oneSingles {
		t.Fatalf("graph reads grow with rows: 1 row = %d batches/%d singles, 50 rows = %d batches/%d singles", oneBatches, oneSingles, manyBatches, manySingles)
	}
}

// A run with 7 stages, a step that ran twice (failed, then done) and one
// running step draws its stage strip in the run's own stage order, two
// cells per dot, with pending dots for the stages no step has reached.
func TestWorkDotsUniverseStrip(t *testing.T) {
	g := newTestRelationGraphReader()
	g.schemas["run"] = Schema{Kind: "run", Title: "Run", Fields: []Field{{Name: "title", Kind: FieldText}}}
	g.schemas["step"] = Schema{Kind: "step", Title: "Step", Fields: []Field{
		{Name: "stageSlug", Kind: FieldText},
		{Name: "stepStatus", Kind: FieldChoice, Choices: []ChoiceOption{
			{Value: "pending", Icon: "○", Tone: "state.planned"},
			{Value: "running", Icon: "▶", Tone: "state.working"},
			{Value: "failed", Icon: "✕", Tone: "state.failed"},
			{Value: "done", Icon: "✓", Tone: "state.done", Ends: true},
		}},
	}}
	run := g.add("run", "r1", Map{"title": "Ship", "stageSlugs": []any{"plan", "build", "test", "review", "qa", "merge", "release"}})
	steps := []Map{
		{"stageSlug": "build", "stepStatus": "failed", "attempt": 1},
		{"stageSlug": "plan", "stepStatus": "done", "attempt": 1},
		{"stageSlug": "build", "stepStatus": "done", "attempt": 2},
		{"stageSlug": "test", "stepStatus": "running", "attempt": 1},
	}
	for i, raw := range steps {
		g.link(run.Ref(), "step", g.add("step", fmt.Sprintf("s%d", i), raw).Ref())
	}
	strip := WorkDots{Present: GutterPresentDots, DistinctBy: "stageSlug", LatestBy: "attempt",
		UniverseField: "stageSlugs", Pending: &ChoiceOption{Label: "○", Tone: "muted"}, CellWidth: 2}
	column := OutlineGutterColumn{WorkDots: strip, Sources: []OutlineGutterSource{{Path: []string{"step"}, Field: "stepStatus"}}}
	if got, want := projectWorkDots(t, run, column), "✓✓ ✓✓ ▶▶ ○○ ○○ ○○ ○○"; got != want {
		t.Fatalf("strip %q, want %q", got, want)
	}
	cells, _ := Outline{}.ProjectGutters([]Record{run}, []OutlineGutterColumn{column})
	var tones []string
	for _, run := range cells[run.Ref()][0] {
		tones = append(tones, run.Tone)
	}
	if got, want := strings.Join(tones, " "), "state.done state.done state.working muted muted muted muted"; got != want {
		t.Fatalf("tones %q, want %q", got, want)
	}
	column.CellWidth, column.Pending = 0, nil
	if got, want := projectWorkDots(t, run, column), "✓✓▶○○○○"; got != want {
		t.Fatalf("default cell %q, want %q", got, want)
	}
}

func TestWorkDotsCompositeAndWildcardArtifacts(t *testing.T) {
	g := newTestRelationGraphReader()
	g.schemas["note"] = Schema{Kind: "note", Title: "Note", Fields: []Field{
		{Name: "archiveStatus", Kind: FieldText},
		{Name: "authorKind", Kind: FieldText},
		{Name: "readAt", Kind: FieldText},
	}}
	g.schemas["document"] = Schema{Kind: "document", Title: "Document", Fields: []Field{
		{Name: "archiveStatus", Kind: FieldText},
	}}
	g.schemas["link"] = Schema{Kind: "link", Title: "Link", Fields: []Field{
		{Name: "archiveStatus", Kind: FieldText},
	}}
	unreadTask := g.add("task", "t-unread", Map{"title": "Has unread"})
	readTask := g.add("task", "t-read", Map{"title": "All read"})
	emptyTask := g.add("task", "t-empty", Map{"title": "No notes"})

	g.link(unreadTask.Ref(), "note", g.add("note", "n1", Map{"archiveStatus": "active", "authorKind": "agent", "readAt": ""}).Ref())
	g.link(unreadTask.Ref(), "note", g.add("note", "n2", Map{"archiveStatus": "active", "authorKind": "owner", "readAt": ""}).Ref())
	g.link(readTask.Ref(), "note", g.add("note", "n3", Map{"archiveStatus": "active", "authorKind": "agent", "readAt": "2026-12-16T00:00:00Z"}).Ref())
	g.link(unreadTask.Ref(), "document", g.add("document", "d1", Map{"archiveStatus": "active"}).Ref())
	g.link(unreadTask.Ref(), "link", g.add("link", "l1", Map{"archiveStatus": "active"}).Ref())

	compositeCol := OutlineGutterColumn{
		Width:    4,
		WorkDots: WorkDots{Present: GutterPresentComposite},
		Sources: []OutlineGutterSource{
			{
				Path: []string{"note"},
				Where: []PropertyPredicate{
					{Field: "archiveStatus", Op: "eq", Value: "active"},
					{Field: "authorKind", Op: "eq", Value: "agent"},
					{Field: "readAt", Op: "empty"},
				},
				WhenAny: &ChoiceOption{Label: "●", Tone: "warning"},
			},
			{
				Path:        []string{"note"},
				Where:       []PropertyPredicate{{Field: "archiveStatus", Op: "eq", Value: "active"}},
				CountPrefix: "↩",
				Tone:        "accent",
			},
		},
	}
	dotsCol := OutlineGutterColumn{
		Width:    6,
		WorkDots: WorkDots{Present: GutterPresentDots, Max: 6, Order: WorkDotsOrderProgress},
		Sources: []OutlineGutterSource{
			{Path: []string{"document"}, Where: []PropertyPredicate{{Field: "archiveStatus", Op: "eq", Value: "active"}}, Map: map[string]ChoiceOption{"*": {Label: "◆", Tone: "info"}}},
			{Path: []string{"link"}, Where: []PropertyPredicate{{Field: "archiveStatus", Op: "eq", Value: "active"}}, Map: map[string]ChoiceOption{"*": {Label: "•", Tone: "accent"}}},
		},
	}

	projected, err := Outline{}.ProjectGutters([]Record{unreadTask, readTask, emptyTask}, []OutlineGutterColumn{compositeCol, dotsCol})
	if err != nil {
		t.Fatal(err)
	}
	unreadRuns := projected[unreadTask.Ref()][0]
	if len(unreadRuns) != 2 || unreadRuns[0] != (ChoiceOption{Label: "●", Tone: "warning"}) || unreadRuns[1] != (ChoiceOption{Label: "↩2", Tone: "accent"}) {
		t.Fatalf("unread composite runs = %+v", unreadRuns)
	}
	readRuns := projected[readTask.Ref()][0]
	if len(readRuns) != 1 || readRuns[0] != (ChoiceOption{Label: "↩1", Tone: "accent"}) {
		t.Fatalf("read composite runs = %+v", readRuns)
	}
	if emptyRuns := projected[emptyTask.Ref()][0]; len(emptyRuns) != 0 {
		t.Fatalf("empty composite runs = %+v, want empty", emptyRuns)
	}
	artifactRuns := projected[unreadTask.Ref()][1]
	if len(artifactRuns) != 2 || artifactRuns[0].Label != "◆" || artifactRuns[0].Tone != "info" || artifactRuns[1].Label != "•" || artifactRuns[1].Tone != "accent" {
		t.Fatalf("wildcard artifact dots = %+v", artifactRuns)
	}
}
