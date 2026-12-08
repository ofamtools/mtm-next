package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func tableColumnTitles(table tableView) []string {
	switch columns := table.props["columns"].(type) {
	case []string:
		return columns
	case []map[string]any:
		out := make([]string, len(columns))
		for i, column := range columns {
			out[i], _ = column["title"].(string)
		}
		return out
	}
	return nil
}

func TestTableCellInteractionsWithQueryHeaderHidden(t *testing.T) {
	t.Parallel()
	store, proto := openPrototypeStore(t)
	tasks, _, _ := seedPrototypeGraph(t, proto)
	store.Registry().Register(data.Schema{
		Kind: "table-sample", Title: "Table sample", Plural: "Table samples", SummaryField: "title",
		DefaultColumns: []string{"title", "description", "status", "priority", "order", "paused", "task", "notes"},
		Fields: []data.FieldSpec{
			{Name: "title", Type: "string"},
			{Name: "description", Type: "string"},
			{Name: "status", Type: "enum", Enum: []string{"pending", "running", "completed"}},
			{Name: "priority", Type: "int"},
			{Name: "order", Type: "int"},
			{Name: "paused", Type: "bool"},
			{Name: "task", Type: "ref", RefKinds: []string{"task"}},
			{Name: "notes", Type: "string"},
		},
	})
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"}), "value", "hidden")
	queue, err := proto.Records().Create("table-sample", values.Map{
		"title": "Review queue", "status": "pending", "priority": 4, "paused": false,
		"description": strings.Repeat("Long description ", 12),
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "table-sample"}})
	if err != nil {
		t.Fatal(err)
	}
	regionID := page.Regions()[0].ID()
	screen := proto.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 64, Height: 22}}
	step := func(key, input string) (values.Frame, []values.Effect) {
		t.Helper()
		next, frame, effects, err := proto.Step(screen, values.KeyEvent{Key: key, Text: input}, target)
		if err != nil {
			t.Fatalf("step %q: %v", key, err)
		}
		screen = next
		return frame, effects
	}
	press := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			step(key, "")
		}
	}
	current := func() values.Region {
		t.Helper()
		region, ok := screen.Top().Page().RegionByID(regionID)
		if !ok {
			t.Fatal("queue table is missing")
		}
		return region
	}
	assertValue := func(name, want string) {
		t.Helper()
		rec, ok := current().Selected()
		if !ok || rec.Ref() != queue.Ref() || rec.Field(name).DisplayText() != want {
			t.Fatalf("selected queue %s = %q, want %q", name, rec.Field(name).DisplayText(), want)
		}
	}
	assertValue("title", "Review queue")
	frame, _ := step("", "")
	table := tableNode(t, proto, screen, regionID)
	columns, ok := table.props["columns"].([]map[string]any)
	if !ok || len(columns) != 8 || table.props["selectedCol"] != 0 || table.facts["tableFocusMode"] != "cell" {
		t.Fatalf("default table props = %v, facts = %v", table.props, table.facts)
	}
	for _, column := range columns {
		if width, _ := column["width"].(int); width < 8 || width > 42 {
			t.Fatalf("column lost readable width: %v", column)
		}
	}
	if columns[1]["width"] != 42 {
		t.Fatalf("wide text column width = %v, want 42", columns[1]["width"])
	}
	plain := rendering.StripEscapes(frame.String())
	if !slices.ContainsFunc(strings.Split(plain, "\n"), func(line string) bool {
		return strings.Contains(line, "CELL") && strings.Contains(line, " ▸")
	}) {
		t.Fatalf("table missing mode or overflow marker:\n%s", plain)
	}

	_, effects := step("y", "y")
	if !slices.ContainsFunc(effects, func(effect values.Effect) bool {
		return effect.Kind == values.EffectClipboardCopy && effect.Payload["text"] == "Review queue"
	}) || !slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool {
		return toast.Message == "Copied Title"
	}) {
		t.Fatalf("copy = %v, %v", effects, screen.Notifications())
	}

	press("enter")
	if input, ok := current().Input(); !ok || input.Value() != "Review queue" || screen.Top().Z() != 0 {
		t.Fatalf("Enter did not start the table's scalar editor: %s", screen.FormatSummary())
	}
	press("ctrl+u")
	step("paste", "Updated queue")
	press("enter")
	assertValue("title", "Updated queue")

	press("l", "right")
	if region := current(); region.Nav().FocusedColumn() != 2 {
		t.Fatalf("l then right focused column %d, want 2, notices %v", region.Nav().FocusedColumn(), screen.Notifications())
	}
	press("enter")
	if screen.Top().Z() != 1 {
		rec, _ := current().Selected()
		t.Fatalf("Enter on status left the table active: field=%+v notices=%v", rec.Field("status"), screen.Notifications())
	}
	assertRouteLayer(t, screen, "modal.picker", 1)
	press("j", "enter")
	assertValue("status", "running")
	press("space")
	assertRouteLayer(t, screen, "modal.picker", 1)
	press("j", "enter")
	assertValue("status", "completed")
	press("l", "e", "ctrl+u")
	step("paste", "17")
	press("enter")
	assertValue("priority", "17")

	press("l", "right", "space")
	assertValue("paused", "true")
	press("enter")
	assertValue("paused", "false")
	if nav := current().Nav(); nav.FocusedColumn() != 5 || nav.ColOffset() == 0 {
		t.Fatalf("moving to Paused did not pan: focus=%d offset=%d", nav.FocusedColumn(), nav.ColOffset())
	}

	press("l", "enter")
	assertRouteLayer(t, screen, "ref_picker:task", 1)
	press("enter")
	chosen, _ := current().Selected()
	ref, ok := chosen.Field("task").AsRef()
	if !ok || !slices.ContainsFunc(tasks, func(task values.Record) bool { return task.Ref() == ref }) {
		t.Fatalf("empty reference was not assigned by picker: %s", ref)
	}
	press("e")
	assertRouteLayer(t, screen, "ref_picker:task", 1)
	press("j", "enter")
	chosen, _ = current().Selected()
	reassigned, ok := chosen.Field("task").AsRef()
	if !ok || reassigned == ref {
		t.Fatalf("reference picker did not reassign the cell: %s", reassigned)
	}
	press("enter")
	if route := screen.Top().Page().Route(); route.Ref == nil || *route.Ref != reassigned {
		t.Fatalf("Enter did not follow the reference: %s", route.Key())
	}
}

func TestTableFocusCycleAndFitSetting(t *testing.T) {
	t.Parallel()
	proto, tasks := openConfiguredPrototype(t, "")
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.queryHeader"}), "value", "modal")
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task"}})
	if err != nil {
		t.Fatal(err)
	}
	id := page.Regions()[0].ID()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 45, Height: 24}}
	screen := proto.UI().Mount(page)
	press := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			next, _, _, err := proto.Step(screen, values.KeyEvent{Key: key}, target)
			if err != nil {
				t.Fatalf("step %q: %v", key, err)
			}
			screen = next
		}
	}
	press("m", "right")
	nav := collectionRegion(t, screen).Nav()
	if nav.TableFocusMode() != "row" || nav.FocusedColumn() != 0 || nav.ColOffset() != 1 {
		t.Fatalf("row mode should pan without moving column focus: %+v", nav)
	}
	if _, ok := tableNode(t, proto, screen, id).props["selectedCol"]; ok {
		t.Fatal("row mode must highlight the whole row")
	}
	rowScreen := screen
	press("enter")
	if ref := screen.Top().Page().Route().Ref; ref == nil || !slices.ContainsFunc(tasks, func(task values.Record) bool { return task.Ref() == *ref }) {
		t.Fatalf("row Enter did not open the record: %s", screen.ActiveRoute().Key())
	}

	screen = rowScreen
	press("m", "enter")
	nav = collectionRegion(t, screen).Nav()
	table := tableNode(t, proto, screen, id)
	column, ok := table.props["selectedCol"].(int)
	if !ok || nav.TableFocusMode() != "column" || len(nav.SortRules()) != 1 {
		t.Fatalf("column Enter did not sort the focused column: mode=%s sort=%v", nav.TableFocusMode(), nav.SortRules())
	}
	if got := table.props["columns"].([]map[string]any)[column]["headerTone"]; got != "accent" {
		t.Fatalf("column header tone = %v", got)
	}
	for _, row := range collectionTableRows(t, table) {
		if row.CellTones[column] != "accent" {
			t.Fatalf("column tone missing from row: %+v", row)
		}
	}
	press("m", "j", "k")
	if got := collectionRegion(t, screen).Nav().TableFocusMode(); got != "cell" {
		t.Fatalf("third m returned to %q", got)
	}
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.overflow"}), "value", "fit")
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "table.focusMode"}), "value", "row")
	screen = proto.UI().Mount(page)
	press("left")
	table = tableNode(t, proto, screen, id)
	if cols, ok := table.props["columns"].([]string); !ok || len(cols) >= 6 || table.facts["tableFocusMode"] != "row" {
		t.Fatalf("settings did not opt out of scroll and default cell mode: %v %v", table.props["columns"], table.facts)
	}
	press("m")
	table = tableNode(t, proto, screen, id)
	fitted := table.props["columns"].([]map[string]any)
	if len(fitted) >= 6 || fitted[table.props["selectedCol"].(int)]["headerTone"] != "accent" {
		t.Fatalf("fit should keep compact columns and mark the focused header: %v", fitted)
	}
}
