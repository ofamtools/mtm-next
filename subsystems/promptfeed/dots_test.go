package promptfeed

import (
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
)

type stubReader struct {
	records     map[values.Ref]values.Record
	byKind      map[string][]values.Record
	related     map[values.Ref]map[string][]values.Record
	relatedHits map[values.Ref]int
	loadHits    map[values.Ref]int
}

func newStubReader() *stubReader {
	return &stubReader{
		records:     map[values.Ref]values.Record{},
		byKind:      map[string][]values.Record{},
		related:     map[values.Ref]map[string][]values.Record{},
		relatedHits: map[values.Ref]int{},
		loadHits:    map[values.Ref]int{},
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
	return values.NewRecordSet(r.byKind[spec.Kind], r), nil
}

func (r *stubReader) Related(from values.Ref, targetKind string) ([]values.Record, error) {
	r.relatedHits[from]++
	return slices.Clone(r.related[from][targetKind]), nil
}

func (r *stubReader) Schema(kind string) (values.Schema, bool) {
	return values.Schema{Kind: kind}, true
}

func (r *stubReader) Rev() int64 { return 1 }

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
	check(doc.Ref(), values.DotKindDocument, "▤", "success", "/tmp/report.md", "", []string{"dot.open", "dot.reveal", "dot.copyTarget"})
	check(page.Ref(), values.DotKindPage, "◫", "title", "", "", []string{"dot.open", "dot.copyTarget"})
	check(linkPR.Ref(), values.DotKindLink, "↗", "info", "", "https://github.com/ofam/mtm/pull/42", []string{"dot.openBrowser", "dot.copyTarget"})
	check(htmlFile.Ref(), values.DotKindFile, "◉", "warning", "/tmp/design.html", "", []string{"dot.open", "dot.reveal", "dot.copyTarget"})
	check(delivCode.Ref(), values.DotKindFile, "◉", "warning", "/tmp/export.sh", "", []string{"dot.open", "dot.reveal", "dot.copyTarget"})
	check(dec.Ref(), values.DotKindDecision, "◇", "warning", "", "", []string{"dot.open", "dot.copyTarget"})
	check(qa.Ref(), values.DotKindQA, "?", "info", "", "", []string{"dot.open", "dot.copyTarget"})
}

func TestHydrateTurnPopulatesPaneTitleAndDots(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	pane := makeRecord("pane", "p1", values.Map{"title": "Backend Worker"})
	turn := makeRecord("turn", "t1", values.Map{"title": "Implement API", "pane": pane.Ref()})
	doc := makeRecord("document", "d1", values.Map{"title": "API Spec", "filePath": "/docs/api.md"})
	reader.add(pane)
	reader.add(turn)
	reader.add(doc)
	reader.link(turn.Ref(), "spawnedBy", doc)

	svc := NewService(reader)
	hydrated := svc.HydrateTurn(turn)

	if got := hydrated.Field(values.TurnPaneTitleField).DisplayText(); got != "Backend Worker" {
		t.Fatalf("paneTitle = %q, want Backend Worker", got)
	}
	dots := values.RecordTurnDots(hydrated)
	if len(dots) != 1 || dots[0].DotKind != values.DotKindDocument || dots[0].Title != "API Spec" {
		t.Fatalf("unexpected hydrated dots: %+v", dots)
	}
}
