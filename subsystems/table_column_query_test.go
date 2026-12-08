package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestTableColumnQueryKeysAndProjection(t *testing.T) {
	t.Parallel()
	proto, _ := openConfiguredPrototype(t, "")
	reader := proto.Config().Over(nil)
	schema, _ := reader.Schema("binding")
	makeRow := func(id, noun, state string) values.Record {
		return values.NewRecord(values.Ref{Kind: "binding", ID: id}, schema,
			values.Map{"id": id, "nounKind": noun, "state": state}, nil, nil)
	}
	rows := values.NewRecordSet([]values.Record{
		makeRow("list-binding", "list", "browse"),
		makeRow("page-binding", "page", "normal"),
		makeRow("verb-binding", "verb", "browse"),
		makeRow("empty-binding", "", ""),
	}, nil)
	region := values.NewRegion(values.RegionSpec{
		ID: "sample/table", Kind: values.RegionList, ViewKey: "table",
		Columns: []string{"id", "nounKind", "state"}, Decorators: []string{"flags"},
		ViewParams: values.Map{"multiSelect": true}, Nav: values.NewNav("Bindings", rows),
	})
	screen := proto.UI().Mount(values.NewPage(values.PageSpec{
		ID: "sample", Title: "Sample", Regions: []values.Region{region}, Loader: proto.UI(), Reader: reader,
	}))
	step := func(keys ...string) { screen = listKeys(t, proto, screen, keys...) }
	nav := func() values.Nav { return collectionRegion(t, screen).Nav() }
	assertRows := func(want ...string) {
		t.Helper()
		var got []string
		for _, row := range nav().VisibleItems().Items() {
			got = append(got, row.Ref().ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("visible rows = %v, want %v", got, want)
		}
	}
	assertFocus := func(index int) {
		t.Helper()
		if got := nav().FocusedColumn(); got != index {
			t.Fatalf("column focus = %d, want %d", got, index)
		}
		if got := tableNode(t, proto, screen, region.ID()).props["selectedCol"]; got != index+2 {
			t.Fatalf("selectedCol = %v, want %d including both leading columns", got, index+2)
		}
	}

	step("left")
	assertFocus(0)
	step("right", "right", "right")
	assertFocus(2)
	step("left")
	assertFocus(1)

	step("left", "S", "right", "S")
	if want := []values.SortRule{{Field: "id"}, {Field: "nounKind"}}; !slices.Equal(nav().SortRules(), want) {
		t.Fatalf("first sort cycle = %v, want %v", nav().SortRules(), want)
	}
	step("S")
	if got := nav().SortRules()[1]; got.Field != "nounKind" || !got.Desc {
		t.Fatalf("second sort cycle = %v", got)
	}
	step("S")
	if want := []values.SortRule{{Field: "id"}}; !slices.Equal(nav().SortRules(), want) {
		t.Fatalf("third sort cycle = %v, want %v", nav().SortRules(), want)
	}

	step("f")
	assertRouteLayer(t, screen, "multi_picker", 1)
	step("l", "i")
	if option, _ := nav().Selected(); option.Field("value").DisplayText() != "eq:list" {
		t.Fatalf("li selected %q", option.Title())
	}
	// Bubble Tea can report the printable text alongside the named Space key.
	screen = prototypeKey(t, proto, screen, "space", " ")
	step("ctrl+u", "p", "a")
	if option, _ := nav().Selected(); option.Field("value").DisplayText() != "eq:page" {
		t.Fatalf("pa selected %q", option.Title())
	}
	step("tab")
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen),
		values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 140, Height: 30}})
	if err != nil {
		t.Fatal(err)
	}
	if plain := rendering.StripEscapes(frame.String()); !strings.Contains(plain, "2 selected · type to filter") {
		t.Fatalf("picker did not show both checked options:\n%s", plain)
	}
	// Enter from typing mode locks filter & enters browse mode (never auto-submits); second Enter commits.
	step("enter")
	if got := screen.Top().Page().ID(); got != "multi_picker" {
		t.Fatalf("enter from typing mode closed picker, top = %q", got)
	}
	step("enter")
	assertRows("list-binding", "page-binding")
	if rules := nav().Filter().Rules(); len(rules) != 1 || len(rules[0].Alternatives) != 2 {
		t.Fatalf("expected two alternatives in one rule: %v", rules)
	}

	step("B", "S", "S")
	if !slices.Equal(nav().GroupFields(), []string{"nounKind"}) {
		t.Fatalf("group fields = %v", nav().GroupFields())
	}
	columns := tableNode(t, proto, screen, region.ID()).props["columns"].([]string)
	if got := columns[3]; got != "▸ Noun kind ↓2 ⏷ ⊞" {
		t.Fatalf("focused header = %q", got)
	}
	step("B")
	if len(nav().GroupFields()) != 0 {
		t.Fatalf("group toggle did not remove the focused field: %v", nav().GroupFields())
	}
	step("B", "f", "l", "i", "space", "esc", "esc")
	assertRows("list-binding", "page-binding")
	step("X")
	assertRows("empty-binding", "list-binding", "page-binding", "verb-binding")
	if len(nav().GroupFields()) != 0 || !slices.Equal(nav().SortRules(), []values.SortRule{{Field: "id"}}) {
		t.Fatalf("clear changed unrelated query state: %v %v", nav().GroupFields(), nav().SortRules())
	}

	step("right", "F")
	assertRows("empty-binding")
	step("F")
	assertRows("list-binding", "verb-binding")
	step("F")
	assertRows("page-binding")
	step("F")
	assertRows("empty-binding", "list-binding", "page-binding", "verb-binding")

	// Ctrl+S commits directly from typing mode.
	step("V", "i", "d", "space", "ctrl+s")
	if !slices.Equal(nav().HiddenColumns(), []string{"id"}) {
		t.Fatalf("hidden columns = %v", nav().HiddenColumns())
	}
	assertFocus(1)
	step("g", "R")
	if len(nav().SortRules()) != 0 || len(nav().HiddenColumns()) != 0 {
		t.Fatalf("g R did not reset the query: %v %v", nav().SortRules(), nav().HiddenColumns())
	}
}

func TestTableColumnFilterPresenceAndPattern(t *testing.T) {
	t.Parallel()
	_, proto := openPrototypeStore(t)
	screen := collectionFixture(t, proto)
	step := func(keys ...string) { screen = listKeys(t, proto, screen, keys...) }
	nav := func() values.Nav { return collectionRegion(t, screen).Nav() }
	step("right", "right", "f", "up", "space", "ctrl+s")
	if rules := nav().Filter().Rules(); len(rules) != 1 || !slices.Equal(rules[0].Alternatives, []values.PropertyPredicate{{Op: "empty"}}) {
		t.Fatalf("expected an empty predicate: %v", rules)
	}
	step("f", "space", "down", "space", "ctrl+s")
	if rules := nav().Filter().Rules(); len(rules) != 1 || !slices.Equal(rules[0].Alternatives, []values.PropertyPredicate{{Op: "nonempty"}}) {
		t.Fatalf("expected a nonempty predicate: %v", rules)
	}
	step("X", "f", "e", "a", "ctrl+s")
	assertTitles(t, nav(), "Pear")
	step("f", "ctrl+u", "ctrl+s")
	if nav().Filter().Active() {
		t.Fatal("an empty picker submission did not clear the column")
	}
}
