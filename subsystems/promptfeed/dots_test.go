package promptfeed

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/subsystems/values"
)

type stubReader struct {
	records     map[values.Ref]values.Record
	byKind      map[string][]values.Record
	related     map[values.Ref]map[string][]values.Record
	relatedHits map[values.Ref]int
	loadHits    map[values.Ref]int
	queryHits   map[string]int
	lastQueries map[string]values.QuerySpec
	rev         int64
}

func newStubReader() *stubReader {
	return &stubReader{
		records:     map[values.Ref]values.Record{},
		byKind:      map[string][]values.Record{},
		related:     map[values.Ref]map[string][]values.Record{},
		relatedHits: map[values.Ref]int{},
		loadHits:    map[values.Ref]int{},
		queryHits:   map[string]int{},
		lastQueries: map[string]values.QuerySpec{},
		rev:         1,
	}
}

func (r *stubReader) add(rec values.Record) {
	r.records[rec.Ref()] = rec
	r.byKind[rec.Kind()] = append(r.byKind[rec.Kind()], rec)
}

func (r *stubReader) link(from values.Ref, hop string, rec values.Record) {
	if r.related[from] == nil {
		r.related[from] = map[string][]values.Record{}
	}
	r.related[from][hop] = append(r.related[from][hop], rec)
}

func (r *stubReader) Load(ref values.Ref) (values.Record, error) {
	r.loadHits[ref]++
	if rec, ok := r.records[ref]; ok {
		return rec, nil
	}
	return values.Record{}, nil
}

func (r *stubReader) Query(spec values.QuerySpec) (values.RecordSet, error) {
	r.queryHits[spec.Kind]++
	r.lastQueries[spec.Kind] = spec
	return values.NewRecordSet(r.byKind[spec.Kind], r), nil
}

func (r *stubReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	r.relatedHits[from]++
	return slices.Clone(r.related[from][targetKind]), nil
}

func (r *stubReader) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}

func (r *stubReader) Rev() int64 { return r.rev }

func makeRecord(kind, id string, fields values.Map) values.Record {
	return values.NewRecord(values.Ref{Kind: kind, ID: id}, values.Schema{Kind: kind}, fields, nil, nil)
}

func TestDotsForTurnClassificationAndDeduplication(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	hostPane := makeRecord("pane", "p-host", values.Map{"title": "Host Pane"})
	turn := makeRecord("turn", "t1", values.Map{
		"title":      "Build prompt feed",
		"pane":       hostPane.Ref(),
		"turnStatus": "done",
	})
	reader.add(hostPane)
	reader.add(turn)

	subRun := makeRecord("run", "r-sub", values.Map{"runKind": "subagent", "title": "Worker A"})
	cmdRun := makeRecord("run", "r-cmd", values.Map{"runKind": "command", "title": "go test"})
	childPane := makeRecord("pane", "p-child", values.Map{"title": "Subagent Pane"})
	childTurn := makeRecord("turn", "t-child", values.Map{"title": "Child Turn"})
	doc := makeRecord("document", "d1", values.Map{"title": "Architecture Report", "filePath": "/tmp/report.md"})
	page := makeRecord("ui.page", "pg1", values.Map{"title": "Review Page", "slug": "review"})
	linkPR := makeRecord("context", "c-pr", values.Map{"contextKind": "pr", "title": "PR #42", "value": "https://github.com/ofam/mtm/pull/42"})
	htmlFile := makeRecord("context", "c-html", values.Map{"contextKind": "html", "title": "Design Preview", "value": "/tmp/design.html"})
	plainCode := makeRecord("context", "c-code", values.Map{"contextKind": "code", "title": "snippet.go", "value": "/tmp/snippet.go"})
	delivCode := makeRecord("context", "c-deliv", values.Map{"contextKind": "code", "title": "Exported Script", "value": "/tmp/export.sh", "deliverable": true})
	dec := makeRecord("decision", "dec1", values.Map{"prompt": "Ship v1 now?"})
	qa := makeRecord("question", "q1", values.Map{"prompt": "How do dots work?"})
	archivedDoc := makeRecord("document", "d-arch", values.Map{"title": "Old Doc", "archiveStatus": "archived"})

	for _, rec := range []values.Record{
		subRun, cmdRun, childPane, childTurn, doc, page, linkPR, htmlFile, plainCode, delivCode, dec, qa, archivedDoc,
	} {
		reader.add(rec)
		reader.link(turn.Ref(), "spawnedBy", rec)
	}
	// Duplicate links via empty hop + host pane + self turn must be deduplicated/excluded.
	reader.link(turn.Ref(), "", hostPane)
	reader.link(turn.Ref(), "", turn)
	reader.link(turn.Ref(), "", doc)
	reader.link(turn.Ref(), "question", qa)

	svc := NewService(reader)
	dots, err := svc.DotsForTurn(turn.Ref())
	if err != nil {
		t.Fatalf("DotsForTurn: %v", err)
	}

	byRef := map[values.Ref]values.TurnDot{}
	for _, d := range dots {
		if _, dup := byRef[d.Ref]; dup {
			t.Fatalf("duplicate dot for ref %s", d.Ref)
		}
		byRef[d.Ref] = d
	}

	if len(dots) != 10 {
		t.Fatalf("expected 10 dots, got %d: %+v", len(dots), dots)
	}
	if _, ok := byRef[cmdRun.Ref()]; ok {
		t.Error("non-subagent command run should not produce a dot")
	}
	if _, ok := byRef[hostPane.Ref()]; ok {
		t.Error("turn host pane should not produce a subagent dot")
	}
	if _, ok := byRef[turn.Ref()]; ok {
		t.Error("turn itself should not produce a dot")
	}
	if _, ok := byRef[plainCode.Ref()]; ok {
		t.Error("plain code context without deliverable flag should be excluded")
	}
	if _, ok := byRef[archivedDoc.Ref()]; ok {
		t.Error("archived document should be excluded")
	}

	check := func(ref values.Ref, kind, icon, tone, path, url string, actions []string) {
		t.Helper()
		got, ok := byRef[ref]
		if !ok {
			t.Fatalf("missing dot for %s", ref)
		}
		if got.DotKind != kind || got.Icon != icon || got.Tone != tone {
			t.Errorf("%s: got (%q, %q, %q), want (%q, %q, %q)", ref, got.DotKind, got.Icon, got.Tone, kind, icon, tone)
		}
		if got.Path != path {
			t.Errorf("%s: Path = %q, want %q", ref, got.Path, path)
		}
		if got.URL != url {
			t.Errorf("%s: URL = %q, want %q", ref, got.URL, url)
		}
		if !slices.Equal(got.Actions, actions) {
			t.Errorf("%s: Actions = %v, want %v", ref, got.Actions, actions)
		}
	}

	check(subRun.Ref(), values.DotKindSubagent, "◆", "accent", "", "", []string{"dot.open", "dot.copyTarget"})
	check(childPane.Ref(), values.DotKindSubagent, "◆", "accent", "", "", []string{"dot.open", "dot.copyTarget"})
	check(childTurn.Ref(), values.DotKindSubagent, "◆", "accent", "", "", []string{"dot.open", "dot.copyTarget"})
	check(doc.Ref(), values.DotKindDocument, "D", "success", "/tmp/report.md", "", []string{"dot.open", "dot.reveal", "dot.copyTarget"})
	check(page.Ref(), values.DotKindPage, "◫", "title", "", "", []string{"dot.open", "dot.copyTarget"})
	check(linkPR.Ref(), values.DotKindLink, "↗", "info", "", "https://github.com/ofam/mtm/pull/42", []string{"dot.openBrowser", "dot.copyTarget"})
	check(htmlFile.Ref(), values.DotKindFile, "◉", "warning", "/tmp/design.html", "", []string{"dot.open", "dot.reveal", "dot.copyTarget"})
	check(delivCode.Ref(), values.DotKindFile, "◉", "warning", "/tmp/export.sh", "", []string{"dot.open", "dot.reveal", "dot.copyTarget"})
	check(dec.Ref(), values.DotKindDecision, "Q", "warning", "", "", []string{"dot.open", "dot.copyTarget"})
	check(qa.Ref(), values.DotKindQA, "?", "info", "", "", []string{"dot.open", "dot.copyTarget"})
}

func TestHydrateTurnPopulatesPaneTitleAndDots(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	pane := makeRecord("pane", "p1", values.Map{"title": "Backend Worker"})
	turn := makeRecord("turn", "t1", values.Map{"title": "Implement API", "pane": pane.Ref()})
	doc := makeRecord("document", "d1", values.Map{
		"title":    "API Spec",
		"filePath": "/docs/api.md",
		"summary":  "Endpoints and schemas for the new API.",
	})
	tagUrgent := makeRecord("tag", "tag-1", values.Map{"title": "Urgent"})
	tagBackend := makeRecord("tag", "tag-2", values.Map{"name": "Backend"})
	reader.add(pane)
	reader.add(turn)
	reader.add(doc)
	reader.add(tagUrgent)
	reader.add(tagBackend)
	reader.link(turn.Ref(), "", doc)
	reader.link(turn.Ref(), "tag", tagUrgent)
	reader.link(turn.Ref(), "tag", tagBackend)

	svc := NewService(reader)
	hydrated := svc.HydrateTurn(turn)

	if got := hydrated.Field(values.TurnPaneTitleField).DisplayText(); got != "Backend Worker" {
		t.Fatalf("paneTitle = %q, want Backend Worker", got)
	}
	dots := values.RecordTurnDots(hydrated)
	if len(dots) != 1 || dots[0].DotKind != values.DotKindDocument || dots[0].Title != "API Spec" {
		t.Fatalf("unexpected hydrated dots: %+v", dots)
	}
	if dots[0].Preview != "Endpoints and schemas for the new API." {
		t.Fatalf("dot Preview = %q, want summary snippet", dots[0].Preview)
	}
	dotRec := values.DotToRecord(dots[0])
	if got := dotRec.Field("preview").DisplayText(); got != dots[0].Preview {
		t.Fatalf("DotToRecord preview = %q, want %q", got, dots[0].Preview)
	}
	tags := values.RecordTurnTags(hydrated)
	if !slices.Equal(tags, []string{"Backend", "Urgent"}) {
		t.Fatalf("turnTags = %v, want [Backend Urgent]", tags)
	}
}

type strictTargetKindReader struct {
	*stubReader
}

func (r *strictTargetKindReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	if targetKind == "spawnedBy" {
		return nil, errors.New("unknown kind: spawnedBy")
	}
	return r.stubReader.Related(from, targetKind)
}

func TestDotsForTurnRelatedEmptyTargetKindDiscovery(t *testing.T) {
	t.Parallel()

	base := newStubReader()
	hostPane := makeRecord("pane", "p-host", values.Map{"title": "Host Pane"})
	turn := makeRecord("turn", "t1", values.Map{"title": "Ship release", "pane": hostPane.Ref()})
	base.add(hostPane)
	base.add(turn)

	subRun := makeRecord("run", "r-sub", values.Map{
		"runKind": "subagent",
		"title":   "Reviewer",
		"summary": "Audited diff cleanly",
	})
	doc := makeRecord("document", "d1", values.Map{
		"title":    "Release Notes",
		"filePath": "/tmp/notes.md",
		"body":     "Line 1\n\nLine 2 with details",
	})
	page := makeRecord("ui.page", "pg1", values.Map{
		"title":   "Status Board",
		"summary": "Live release dashboard",
	})
	link := makeRecord("context", "c-url", values.Map{
		"contextKind": "url",
		"title":       "Build Log",
		"value":       "https://ci.example.com/builds/7",
	})
	dec := makeRecord("decision", "dec1", values.Map{
		"prompt":  "Promote canary?",
		"details": "All smoke tests green",
	})
	qa := makeRecord("question", "q1", values.Map{
		"prompt": "Which commit?",
		"answer": "Commit abc1234",
	})

	// Link ONLY via empty targetKind "" (simulating GraphReader.Related(from, "") returning all related records).
	for _, rec := range []values.Record{hostPane, turn, subRun, doc, page, link, dec, qa} {
		base.add(rec)
		base.link(turn.Ref(), "", rec)
	}

	svc := NewService(&strictTargetKindReader{stubReader: base})
	dots, err := svc.DotsForTurn(turn.Ref())
	if err != nil {
		t.Fatalf("DotsForTurn: %v", err)
	}
	if len(dots) != 6 {
		t.Fatalf("expected 6 dots from Related(turnRef, \"\"), got %d: %+v", len(dots), dots)
	}
	wantOrder := []string{
		values.DotKindSubagent,
		values.DotKindDocument,
		values.DotKindPage,
		values.DotKindLink,
		values.DotKindDecision,
		values.DotKindQA,
	}
	for i, want := range wantOrder {
		if dots[i].DotKind != want {
			t.Errorf("dots[%d].DotKind = %q, want %q", i, dots[i].DotKind, want)
		}
	}
	if dots[0].Preview != "Audited diff cleanly" {
		t.Errorf("subagent preview = %q", dots[0].Preview)
	}
	if dots[1].Preview != "Line 1 Line 2 with details" {
		t.Errorf("document preview = %q", dots[1].Preview)
	}
	if dots[2].Preview != "Live release dashboard" {
		t.Errorf("page preview = %q", dots[2].Preview)
	}
	if dots[3].Preview != "https://ci.example.com/builds/7" {
		t.Errorf("link preview = %q", dots[3].Preview)
	}
	if dots[4].Preview != "All smoke tests green" {
		t.Errorf("decision preview = %q", dots[4].Preview)
	}
	if dots[5].Preview != "Commit abc1234" {
		t.Errorf("qa preview = %q", dots[5].Preview)
	}
}

func TestDotsForTurnExplicitTurnFieldAndTemporalPaneFallback(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	paneA := makeRecord("pane", "pA", values.Map{"title": "Pane A"})
	paneB := makeRecord("pane", "pB", values.Map{"title": "Pane B"})
	reader.add(paneA)
	reader.add(paneB)

	// Completed turn: 10:00:00Z .. 10:01:00Z -> window [09:59:58Z, 10:01:15Z].
	doneTurn := makeRecord("turn", "t-done", values.Map{
		"title":      "Historical Turn",
		"pane":       paneA.Ref(),
		"turnStatus": "done",
		"startedAt":  "2026-12-18T10:00:00Z",
		"endedAt":    "2026-12-18T10:01:00Z",
	})
	// Running turn: started 10:10:00Z, no endedAt -> window [10:09:58Z, now+15s].
	runningTurn := makeRecord("turn", "t-run", values.Map{
		"title":      "Active Turn",
		"pane":       paneA.Ref(),
		"turnStatus": "running",
		"startedAt":  "2026-12-18T10:10:00Z",
	})
	reader.add(doneTurn)
	reader.add(runningTurn)

	// Explicit fields["turn"] map ref (outside window timestamp to prove explicit match wins).
	explicitRun := makeRecord("run", "r-explicit", values.Map{
		"runKind":   "subagent",
		"title":     "Explicit Worker",
		"turn":      values.Map{"kind": "turn", "id": "t-done"},
		"createdAt": "2026-12-18T08:00:00Z",
	})
	// Temporal fallback items on paneA without fields["turn"] inside doneTurn's window.
	inWindowQA := makeRecord("question", "q-win", values.Map{
		"prompt":    "Historical Q&A",
		"answer":    "Found via pane window",
		"pane":      paneA.Ref(),
		"createdAt": "2026-12-18T10:01:10Z", // +10s after endedAt (inside +15s slack)
	})
	inWindowDoc := makeRecord("document", "d-win", values.Map{
		"title":     "Historical Report",
		"filePath":  "/tmp/hist.md",
		"pane":      paneA.Ref(),
		"createdAt": "2026-12-18T09:59:59Z", // -1s before startedAt (inside -2s slack)
	})
	inWindowCtx := makeRecord("context", "c-win", values.Map{
		"contextKind": "html",
		"title":       "Mockup HTML",
		"value":       "/tmp/mock.html",
		"pane":        paneA.Ref(),
		"createdAt":   "2026-12-18T10:00:30Z",
	})
	// Must NOT leak into doneTurn:
	tooEarlyDoc := makeRecord("document", "d-early", values.Map{
		"title":     "Too Early",
		"pane":      paneA.Ref(),
		"createdAt": "2026-12-18T09:59:57Z",
	})
	tooLateDoc := makeRecord("document", "d-late", values.Map{
		"title":     "Too Late",
		"pane":      paneA.Ref(),
		"createdAt": "2026-12-18T10:01:16Z",
	})
	otherPaneDoc := makeRecord("document", "d-other-pane", values.Map{
		"title":     "Other Pane Doc",
		"pane":      paneB.Ref(),
		"createdAt": "2026-12-18T10:00:30Z",
	})
	otherTurnDoc := makeRecord("document", "d-other-turn", values.Map{
		"title":     "Other Turn Doc",
		"pane":      paneA.Ref(),
		"turn":      values.Ref{Kind: "turn", ID: "t-other"},
		"createdAt": "2026-12-18T10:00:30Z",
	})
	plainCode := makeRecord("context", "c-code-win", values.Map{
		"contextKind": "code",
		"title":       "internal.go",
		"value":       "/tmp/internal.go",
		"pane":        paneA.Ref(),
		"createdAt":   "2026-12-18T10:00:30Z",
	})
	archivedInWin := makeRecord("document", "d-arch-win", values.Map{
		"title":         "Archived Doc",
		"pane":          paneA.Ref(),
		"archiveStatus": "archived",
		"createdAt":     "2026-12-18T10:00:30Z",
	})
	// Running turn window item (created at 10:12:00Z, now = 10:15:00Z).
	runningQA := makeRecord("question", "q-running", values.Map{
		"prompt":    "Running Q&A",
		"pane":      paneA.Ref(),
		"createdAt": "2026-12-18T10:12:00Z",
	})

	for _, rec := range []values.Record{
		explicitRun, inWindowQA, inWindowDoc, inWindowCtx,
		tooEarlyDoc, tooLateDoc, otherPaneDoc, otherTurnDoc,
		plainCode, archivedInWin, runningQA,
	} {
		reader.add(rec)
	}

	fixedNow := time.Date(2026, 12, 18, 10, 15, 0, 0, time.UTC)
	svc := NewService(reader).withClock(func() time.Time { return fixedNow })

	doneDots, err := svc.DotsForTurn(doneTurn.Ref())
	if err != nil {
		t.Fatalf("DotsForTurn(done): %v", err)
	}
	var gotDone []values.Ref
	for _, d := range doneDots {
		gotDone = append(gotDone, d.Ref)
	}
	wantDone := []values.Ref{explicitRun.Ref(), inWindowDoc.Ref(), inWindowCtx.Ref(), inWindowQA.Ref()}
	if !slices.Equal(gotDone, wantDone) {
		t.Fatalf("done turn dots = %v, want %v", gotDone, wantDone)
	}

	runDots, err := svc.DotsForTurn(runningTurn.Ref())
	if err != nil {
		t.Fatalf("DotsForTurn(running): %v", err)
	}
	if len(runDots) != 1 || runDots[0].Ref != runningQA.Ref() {
		t.Fatalf("running turn dots = %+v, want only %s", runDots, runningQA.Ref())
	}

	// Verify long previews truncate cleanly to <= 140 runes with ellipsis.
	longText := strings.Repeat("word ", 50)
	if preview := dotPreview(dotPreviewMaxRunes, longText); len([]rune(preview)) != dotPreviewMaxRunes || !strings.HasSuffix(preview, "…") {
		t.Fatalf("dotPreview truncation failed: len=%d preview=%q", len([]rune(preview)), preview)
	}
}
