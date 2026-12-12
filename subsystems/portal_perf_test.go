package subsystems_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// Count all graph entry points, including reads made through returned records.
type portalGraphCounter struct {
	values.GraphReader
	loads, queries, related, batches int
}

func (c *portalGraphCounter) Load(ref values.Ref) (values.Record, error) {
	c.loads++
	rec, err := c.GraphReader.Load(ref)
	return rec.WithReader(c), err
}
func (c *portalGraphCounter) Query(spec values.QuerySpec) (values.RecordSet, error) {
	c.queries++
	set, err := c.GraphReader.Query(spec)
	return set.WithReader(c), err
}
func (c *portalGraphCounter) Related(ref values.Ref, hop string) ([]values.Record, error) {
	c.related++
	rows, err := c.GraphReader.Related(ref, hop)
	for i := range rows {
		rows[i] = rows[i].WithReader(c)
	}
	return rows, err
}
func (c *portalGraphCounter) RelatedBatch(refs []values.Ref, hops []string) (map[values.Ref]map[string][]values.Record, error) {
	c.batches++
	return values.ReadRelatedBatch(c.GraphReader, refs, hops)
}
func (c *portalGraphCounter) reads() int { return c.loads + c.queries + c.related + c.batches }
func (c *portalGraphCounter) reset()     { c.loads, c.queries, c.related, c.batches = 0, 0, 0, 0 }

type portalReloadCounter struct {
	page  values.Page
	calls int
}

func (c *portalReloadCounter) Open(values.Route) (values.Page, error) {
	c.calls++
	return c.page, nil
}

func TestPortalPassiveNavigationDoesNotReload(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	for _, route := range []values.Route{{View: "portal"}, {View: "outline", Params: values.Map{"kind": "task"}}} {
		t.Run(route.View, func(t *testing.T) {
			original, err := f.proto.UI().Open(route)
			if err != nil {
				t.Fatal(err)
			}
			counter := &portalGraphCounter{GraphReader: original.Reader()}
			reloads := &portalReloadCounter{}
			// Retain the real configured page's regions and reader, instrumenting
			// the live refresh boundary and every graph read it can perform.
			page := values.NewPage(values.PageSpec{ID: original.ID(), Title: original.Title(), Live: true,
				Route: route, Record: original.Record(), Regions: original.Regions(), FocusID: original.FocusID(),
				Reader: counter, Loader: reloads, Settings: original.Settings()})
			reloads.page = page
			screen := f.proto.UI().Mount(page)
			runtime := f.proto.UI().Runtime()
			rev := counter.Rev()
			counter.reset()
			for _, key := range []string{"j", "j", "k", "j", "k"} {
				eval := f.proto.Actions().Evaluate(values.KeyEvent{Key: key}, screen)
				if !eval.Ready() {
					t.Fatalf("%s not ready", key)
				}
				screen = f.proto.Actions().Execute(eval).Screen()
				runtime.Sync(screen)
				screen, err = screen.RefreshTop()
				if err != nil {
					t.Fatal(err)
				}
			}
			screen = screen.UpdateFocusedRegion(func(r values.Region) values.Region {
				return r.WithInput(values.NewTextInput("perf-input", "Edit", "", "insert", nil, nil))
			})
			for _, text := range []string{"a", "b", "c"} {
				screen = screen.UpdateFocusedText(func(input values.TextInput) values.TextInput { return input.Insert(text) })
				runtime.Sync(screen)
				screen, err = screen.RefreshTop()
				if err != nil {
					t.Fatal(err)
				}
			}
			if counter.Rev() != rev || reloads.calls != 0 || counter.reads() != 0 {
				t.Fatalf("passive input: revision %d -> %d, reloads=%d graph reads=%d", rev, counter.Rev(), reloads.calls, counter.reads())
			}
			// An explicit runtime edit still publishes exactly one mutation.
			live, err := runtime.Load(screen.Ref())
			if err != nil {
				t.Fatal(err)
			}
			before := runtime.Rev()
			if _, err := live.Set("title", "Edited screen"); err != nil {
				t.Fatal(err)
			}
			if runtime.Rev() != before+1 {
				t.Fatalf("mutation revision %d -> %d", before, runtime.Rev())
			}
		})
	}
}

func TestPortalTurnNavBatchQueryBound(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	page, err := f.proto.UI().Open(values.Route{View: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	counter := &portalGraphCounter{GraphReader: page.Reader()}
	loader := ui.NewConfigured(counter, page.Settings(), f.proto.Config().Pages())
	var counts []int
	for _, total := range []int{15, 45} {
		for len(f.turns) < total {
			i := len(f.turns)
			turn := createPortalRecord(t, f.proto, "turn", values.Map{"title": fmt.Sprintf("Turn %d", i), "pane": f.pane.Ref()})
			doc := createPortalRecord(t, f.proto, "document", values.Map{"title": fmt.Sprintf("Doc %d", i)})
			lane := createPortalRecord(t, f.proto, "lane", values.Map{"title": fmt.Sprintf("Lane %d", i)})
			for _, rec := range []values.Record{doc, lane} {
				if _, err := turn.Relate("artifact", rec.Ref()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := lane.Relate("created", doc.Ref()); err != nil {
				t.Fatal(err)
			}
			f.turns = append(f.turns, turn)
		}
		counter.reset()
		opened, err := loader.Open(values.Route{View: "portal"})
		if err != nil {
			t.Fatal(err)
		}
		nav := opened.Regions()[0].Nav()
		if len(nav.Groups()) != total-2 {
			t.Fatalf("groups=%d, want %d", len(nav.Groups()), total-2)
		}
		counts = append(counts, counter.reads())
		t.Logf("%d turns, 8 configured artifact types: %d graph reads (%d batches, %d single related)", total, counter.reads(), counter.batches, counter.related)
		if counter.reads() >= 30 || counter.batches == 0 {
			t.Fatalf("unbounded graph reads: %d", counter.reads())
		}
	}
	if counts[1] != counts[0] {
		t.Fatalf("reads grew with turns: %v", counts)
	}
}

func TestPortalRelatedBatchMatchesOrdinaryWalk(t *testing.T) {
	t.Parallel()
	f := seedTurnNav(t)
	parent := f.turns[0]
	// Incoming declared refs, kind-named extra refs, named outgoing fields,
	// reverse edges, self edges, missing targets and archived records.
	doc := createPortalRecord(t, f.proto, "document", values.Map{"title": "Extra ref", "turn": parent.Ref()})
	if _, err := doc.Archive(); err != nil {
		t.Fatal(err)
	}
	if _, err := parent.Set("named", doc.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Relate("reverse", parent.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, err := parent.Relate("self", parent.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, err := parent.Relate("missing", values.Ref{Kind: "document", ID: "absent"}); err != nil {
		t.Fatal(err)
	}
	reader := f.proto.Records().Reader()
	refs := append(portalRefs(f.turns), portalRefs(f.items)...)
	hops := []string{"document", "question", "ui.page", "lane", "context", "turn", "artifact", "named", "reverse", "self", "missing"}
	batch, err := values.ReadRelatedBatch(reader, refs, hops)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		for _, hop := range hops {
			want, err := reader.Related(ref, hop)
			if err != nil {
				t.Fatal(err)
			}
			got := batch[ref][hop]
			if !slices.Equal(portalRefs(got), portalRefs(want)) {
				t.Fatalf("%s/%s: got %v want %v", ref, hop, portalRefs(got), portalRefs(want))
			}
			for i := range want {
				if !reflect.DeepEqual(got[i].Raw(), want[i].Raw()) {
					t.Fatalf("%s/%s: values differ for %s", ref, hop, got[i].Ref())
				}
			}
		}
	}
}
