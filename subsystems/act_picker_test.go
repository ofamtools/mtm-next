package subsystems_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func actPickerOrigin(p *subsystems.Prototype, records ...values.Record) values.Screen {
	region := values.NewRegion(values.RegionSpec{
		ID: "private-region-id", Kind: values.RegionList, ViewKey: "table", Title: "Sprint List",
		Nav: values.NewNav("Sprint List", values.NewRecordSet(records, nil)),
	})
	return p.UI().Mount(values.NewPage(values.PageSpec{
		ID: "private-page-id", Title: "Sprint Board", Regions: []values.Region{region},
	}))
}

func actPickerTask(t *testing.T, p *subsystems.Prototype) values.Record {
	t.Helper()
	record, err := p.Records().Create("task", values.Map{"title": "Ship the picker"})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func actPickerRegion(t *testing.T, screen values.Screen, name string) values.Region {
	t.Helper()
	region, ok := screen.Top().Page().RegionByID("act_picker/" + name)
	if !ok {
		t.Fatalf("no picker region %q in %s", name, screen.FormatSummary())
	}
	return region
}

func actPickerAction(t *testing.T, region values.Region, verb string) values.Record {
	t.Helper()
	for _, row := range region.Nav().VisibleItems().Items() {
		if row.Field("verb").DisplayText() == verb {
			return row
		}
	}
	t.Fatalf("no visible %q action", verb)
	return values.Record{}
}

func actPickerHasAction(region values.Region, verb string) bool {
	return slices.ContainsFunc(region.Nav().VisibleItems().Items(), func(row values.Record) bool {
		return row.Field("verb").DisplayText() == verb
	})
}

func assertActPickerBadges(t *testing.T, region values.Region) {
	t.Helper()
	seen := make(map[string]bool)
	for _, row := range region.Nav().VisibleItems().Items() {
		badge := row.Field("badge").DisplayText()
		if badge == "" || strings.ContainsAny(badge, "hljk/[] \t\r\n\x1b") || seen[badge] {
			t.Fatalf("forbidden or duplicate badge %q on %s", badge, row.Title())
		}
		for prior := range seen {
			if strings.HasPrefix(badge, prior) || strings.HasPrefix(prior, badge) {
				t.Fatalf("badges %q and %q share a prefix", badge, prior)
			}
		}
		seen[badge] = true
	}
}

func TestActPickerOverlayAndInstantAction(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	record := actPickerTask(t, p)
	origin := actPickerOrigin(p, record)
	screen := vimStep(t, p, origin, ";")
	if screen.Top().Z() != 1 || screen.ActiveRoute().View != "act_picker" {
		t.Fatalf("semicolon did not open the overlay: %s", screen.FormatSummary())
	}
	context := actPickerRegion(t, screen, "context")
	actions := actPickerRegion(t, screen, "actions")
	if context.LocalMode() != "act-context" || actions.LocalMode() != "act-actions" || screen.Top().Page().FocusID() != actions.ID() {
		t.Fatal("picker regions or initial focus differ from the configured modes")
	}
	rows := context.Nav().Items().Items()
	titles := []string{"Ship the picker", "Task", "Sprint List", "Sprint Board", "Sprint Board", "Matomeru"}
	labels := []string{"Task", "Noun", "Region", "Page", "Screen", "App"}
	if len(rows) != len(titles) {
		t.Fatalf("context chain has %d rows, wanted %d", len(rows), len(titles))
	}
	for i, row := range rows {
		display := row.Field("subject").DisplayText()
		if row.Title() != titles[i] || !strings.Contains(display, labels[i]) ||
			strings.Contains(display, record.Ref().ID) || strings.Contains(display, "private-") {
			t.Fatalf("context row %d displays %q", i, display)
		}
	}
	var split, chips bool
	for _, node := range p.UI().Project(screen).Nodes() {
		if node.ID == "z1/regions" {
			split = node.Kind == "split" && node.Ratio == .2 && len(node.Children) == 2
		}
		if node.ID == "z1/act_picker/actions/view" {
			chips = actPickerLeadingHint(t, node.Props["rows"])
		}
	}
	if !split || !chips {
		t.Fatalf("expected 20/80 split and a leading hint, split=%t hint=%t", split, chips)
	}
	assertActPickerBadges(t, actions)
	star := actPickerAction(t, actions, "record.star")
	screen = vimStep(t, p, screen, star.Field("badge").DisplayText())
	saved, err := p.Records().Reader().Load(record.Ref())
	if err != nil || saved.Field("starStatus").DisplayText() != "starred" || screen.Top().Z() != 0 {
		t.Fatalf("record star did not fire and close the picker: %v, %s", err, screen.FormatSummary())
	}
}

func actPickerLeadingHint(t *testing.T, props any) bool {
	t.Helper()
	data, err := json.Marshal(props)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Tone  string
		Cells []json.RawMessage
	}
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) < 2 || len(rows[0].Cells) == 0 || len(rows[1].Cells) == 0 {
		t.Fatalf("decode picker rows: %s, %v", data, err)
	}
	if rows[0].Tone != "accent" {
		t.Fatalf("first picker row is not a group header: %+v", rows[0])
	}
	var runs []struct{ Kind, Text string }
	return json.Unmarshal(rows[1].Cells[0], &runs) == nil && len(runs) == 1 &&
		strings.HasPrefix(runs[0].Text, "[") && strings.HasSuffix(runs[0].Text, "]")
}

func TestActPickerScopeAndReadOnlyAvailability(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	writable := actPickerTask(t, p)
	verb := "task.renameForReview"
	writer := p.Catalog().Writer()
	if _, err := writer.RegisterVerb(values.VerbSpec{ID: verb, ComposedOf: []values.StepSpec{
		{Verb: "record.set", Args: values.Args{"field": "title", "value": "Reviewed"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Bind(values.BindingRule{NounKind: "task", Keys: []string{"y"}, Verb: verb}); err != nil {
		t.Fatal(err)
	}
	origin := actPickerOrigin(p, writable, writable)
	screen := vimStep(t, p, origin, ";")
	actPickerAction(t, actPickerRegion(t, screen, "actions"), verb)
	screen = vimStep(t, p, screen, "h", "j")
	if screen.Top().Page().FocusID() != "act_picker/context" {
		t.Fatal("h/j did not keep focus in the context pane")
	}
	nounActions := actPickerRegion(t, screen, "actions")
	for _, want := range []string{"route.open", "records.create", "crossref.pick", "ui.openDetails"} {
		actPickerAction(t, nounActions, want)
	}
	screen = vimStep(t, p, screen, "j")
	regionActions := actPickerRegion(t, screen, "actions")
	actPickerAction(t, regionActions, "list.down")
	if actPickerHasAction(regionActions, "record.star") {
		t.Fatal("record actions leaked into the region")
	}
	screen = vimStep(t, p, screen, "down", "tab")
	actPickerAction(t, actPickerRegion(t, screen, "actions"), "page.focusNext")
	if screen.Top().Page().FocusID() != "act_picker/actions" {
		t.Fatal("Tab did not focus actions")
	}
	screen = vimStep(t, p, screen, "shift+tab", "k", "k", "k", "l")
	actPickerAction(t, actPickerRegion(t, screen, "actions"), "record.star")

	readOnly := values.NewRecord(values.Ref{Kind: "task", ID: "private-record-id"}, writable.Schema(), values.Map{"title": "Archived report"}, nil, nil)
	screen = vimStep(t, p, actPickerOrigin(p, readOnly), ";")
	actions := actPickerRegion(t, screen, "actions")
	for _, mutation := range []string{verb, "record.star", "record.set", "record.pin", "record.archive", "task.archive"} {
		if actPickerHasAction(actions, mutation) {
			t.Errorf("read-only task advertises %s", mutation)
		}
	}
	actPickerAction(t, actions, "task.openLane")
}

func TestActPickerFilterAndArguments(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	record := actPickerTask(t, p)
	screen := vimStep(t, p, actPickerOrigin(p, record), ";", "h", "/")
	actions := actPickerRegion(t, screen, "actions")
	if _, ok := actions.Input(); !ok || screen.Top().Page().FocusID() != actions.ID() {
		t.Fatal("slash from the left pane did not start filtering actions")
	}
	screen = vimStep(t, p, screen, "r", "e", "c", "o", "r", "d")
	before := actPickerRegion(t, screen, "actions").Nav().Window().Cursor
	screen = vimStep(t, p, screen, "ctrl+n")
	after := actPickerRegion(t, screen, "actions").Nav().Window().Cursor
	if after != before+1 {
		t.Fatalf("Ctrl+N cursor %d, wanted %d", after, before+1)
	}
	screen = vimStep(t, p, screen, "ctrl+p", "enter")
	actions = actPickerRegion(t, screen, "actions")
	if _, ok := actions.Input(); ok || screen.Top().Z() != 1 || actions.Nav().Filter().Query != "record" ||
		actions.Nav().Window().Cursor != before || actions.Nav().VisibleItems().Len() >= actions.Nav().Items().Len() {
		t.Fatal("Enter did not lock the filter without submitting or Ctrl+P did not move the cursor")
	}
	set := actPickerAction(t, actions, "record.set")
	screen = vimStep(t, p, screen, set.Field("badge").DisplayText())
	if screen.ActiveRoute().View != "typed_arguments" || screen.Top().Z() != 1 {
		t.Fatalf("argument overlay did not replace the picker: %s", screen.FormatSummary())
	}
	screen = editTypedPaletteText(t, p, vimStep(t, p, screen, "down"), "title")
	screen = editTypedPaletteText(t, p, vimStep(t, p, screen, "down"), "Picker verified")
	screen = vimStep(t, p, screen, "enter")
	saved, err := p.Records().Reader().Load(record.Ref())
	if err != nil || saved.Title() != "Picker verified" || screen.Top().Z() != 0 {
		t.Fatalf("arguments did not invoke the original record: %v, %s", err, screen.FormatSummary())
	}
	screen = vimStep(t, p, screen, ";", "/", "x", "esc", "esc", "esc")
	if screen.Top().Z() != 0 {
		t.Fatal("Esc did not close the picker after cancelling the filter")
	}
}

func TestActPickerOverflowAndEnter(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	writer := p.Catalog().Writer()
	for i := range 90 {
		verb := fmt.Sprintf("task.action%d", i)
		if _, err := writer.RegisterVerb(values.VerbSpec{ID: verb, ComposedOf: []values.StepSpec{
			{Verb: "ui.notify", Args: values.Args{"text": verb}},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Bind(values.BindingRule{NounKind: "task", Keys: []string{"z", fmt.Sprint(i)}, Verb: verb}); err != nil {
			t.Fatal(err)
		}
	}
	screen := vimStep(t, p, actPickerOrigin(p, actPickerTask(t, p)), ";")
	actions := actPickerRegion(t, screen, "actions")
	assertActPickerBadges(t, actions)
	choiceIndex := slices.IndexFunc(actions.Nav().Items().Items(), func(row values.Record) bool {
		return len(row.Field("badge").DisplayText()) > 1
	})
	choice, ok := actions.Nav().Items().At(choiceIndex)
	if !ok {
		t.Fatal("overflow actions have no longer badges")
	}
	keys := (values.Args{"keys": choice.Field("badgeKeys").Value}).Strings("keys")
	pending := vimStep(t, p, screen, keys[0])
	if pending.Chord().Idle() || pending.Top().Z() != 1 {
		t.Fatal("long badge fired before the full chord")
	}
	if closed := vimStep(t, p, pending, "esc"); closed.Top().Z() != 0 || !closed.Chord().Idle() {
		t.Fatal("Esc did not close the picker during a pending badge")
	}
	executed := vimStep(t, p, pending, keys[1:]...)
	want := choice.Field("verb").DisplayText()
	if executed.Top().Z() != 0 || !slices.ContainsFunc(executed.Notifications(), func(toast values.Toast) bool { return toast.Message == want }) {
		t.Fatalf("full badge did not run %s", want)
	}
	screen = vimStep(t, p, screen, "/", "t", "a", "s", "k", ".", "a", "c", "t", "i", "o", "n", "8", "9", "enter")
	filtered := actPickerRegion(t, screen, "actions")
	row, _ := filtered.Selected()
	screen = vimStep(t, p, screen, "enter")
	if screen.Top().Z() != 0 || !slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool { return toast.Message == "task.action89" }) {
		t.Fatalf("Enter did not run the highlighted filtered action: filter=%q visible=%d selected=%s notifications=%v",
			filtered.Nav().Filter().Query, filtered.Nav().VisibleItems().Len(), row.Title(), screen.Notifications())
	}
}

func TestActPickerSettings(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	record := actPickerTask(t, p)
	for key, value := range map[string]any{"actPicker.navWidth": 27, "actPicker.enabled": false} {
		setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: key})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := setting.Set("value", value); err != nil {
			t.Fatal(err)
		}
	}
	ref := record.Ref()
	page, err := p.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	base := p.UI().Mount(page)
	if screen := vimStep(t, p, base, ";"); screen.Top().Z() != 0 {
		t.Fatal("disabled semicolon binding opened the picker")
	}
	if screen := vimStep(t, p, base, ":"); screen.ActiveRoute().View != "palette" {
		t.Fatal("Command Palette binding changed")
	}
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "actPicker.enabled"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setting.Set("value", true); err != nil {
		t.Fatal(err)
	}
	screen := vimStep(t, p, base, ";")
	for _, node := range p.UI().Project(screen).Nodes() {
		if node.ID == "z1/regions" && node.Ratio == .27 {
			return
		}
	}
	t.Fatal("Act Picker ignored the configured navigation width")
}

func actPickerGroupLabels(region values.Region) []string {
	groups := region.Nav().Groups()
	labels := make([]string, 0, len(groups))
	for _, g := range groups {
		if !g.Items.Empty() {
			labels = append(labels, g.Label)
		}
	}
	return labels
}

func actPickerProjectedRows(t *testing.T, p *subsystems.Prototype, screen values.Screen) (rows []struct {
	Tone  string
	Cells []json.RawMessage
}, selected int) {
	t.Helper()
	for _, node := range p.UI().Project(screen).Nodes() {
		if node.ID != "z1/act_picker/actions/view" {
			continue
		}
		data, err := json.Marshal(node.Props["rows"])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatal(err)
		}
		selected, _ = node.Props["selected"].(int)
		return rows, selected
	}
	t.Fatal("no projected act_picker actions view")
	return nil, 0
}

func TestActPickerNounKindActions(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	record := actPickerTask(t, p)
	origin := actPickerOrigin(p, record)

	openNounSection := func(base values.Screen) values.Screen {
		t.Helper()
		screen := vimStep(t, p, base, ";", "h", "j", "l")
		ctx := actPickerRegion(t, screen, "context")
		sel, ok := ctx.Selected()
		if !ok || sel.Field("noun").DisplayText() != "Noun" || sel.Title() != "Task" {
			t.Fatalf("expected Noun · Task selected, got %+v", sel.Raw())
		}
		return screen
	}

	// 1. route.open opens the noun's index page.
	screen := openNounSection(origin)
	openIdx := actPickerAction(t, actPickerRegion(t, screen, "actions"), "route.open")
	opened := vimStep(t, p, screen, openIdx.Field("badge").DisplayText())
	if opened.Top().Z() != 0 || opened.ActiveRoute().View != "index" ||
		opened.ActiveRoute().SetSpec == nil || opened.ActiveRoute().SetSpec.Kind != "task" {
		t.Fatalf("Noun · Task route.open opened %+v", opened.ActiveRoute())
	}

	// 2. records.create creates a new task record.
	beforeSet, err := p.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	screen = openNounSection(origin)
	createAct := actPickerAction(t, actPickerRegion(t, screen, "actions"), "records.create")
	afterCreate := vimStep(t, p, screen, createAct.Field("badge").DisplayText())
	afterSet, err := p.Records().Query(values.QuerySpec{Kind: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if afterCreate.Top().Z() != 0 || afterSet.Len() != beforeSet.Len()+1 {
		t.Fatalf("Noun · Task records.create did not create a task: before=%d after=%d screen=%s",
			beforeSet.Len(), afterSet.Len(), afterCreate.FormatSummary())
	}

	// 3. crossref.pick opens schema comparison picker for noun:task.
	screen = openNounSection(origin)
	compareAct := actPickerAction(t, actPickerRegion(t, screen, "actions"), "crossref.pick")
	comparing := vimStep(t, p, screen, compareAct.Field("badge").DisplayText())
	if comparing.Top().Z() != 1 || comparing.ActiveRoute().View != "modal.picker" ||
		comparing.Top().Page().Title() != "Compare Task with" {
		t.Fatalf("Noun · Task crossref.pick opened %s (%s)", comparing.ActiveRoute().View, comparing.Top().Page().Title())
	}

	// 4. ui.openDetails opens details_modal with noun:task at the top.
	screen = openNounSection(origin)
	detailsAct := actPickerAction(t, actPickerRegion(t, screen, "actions"), "ui.openDetails")
	details := vimStep(t, p, screen, detailsAct.Field("badge").DisplayText())
	if details.Top().Z() != 1 || details.ActiveRoute().View != "details_modal" {
		t.Fatalf("Noun · Task ui.openDetails opened %s", details.FormatSummary())
	}
	detailsCtx, _ := details.Top().Page().FocusedRegion()
	firstSubject, ok := detailsCtx.Selected()
	if !ok || firstSubject.Ref() != (values.Ref{Kind: "noun", ID: "task"}) {
		t.Fatalf("details_modal first subject = %s, want noun:task", firstSubject.Ref())
	}

	// 5. Focusing a noun record directly (Explorer) must not duplicate Noun · Noun.
	explorerPage, err := p.UI().Open(values.Route{View: "explorer", Params: values.Map{"kinds": []string{"task", "lane"}}})
	if err != nil {
		t.Fatal(err)
	}
	explorerPicker := vimStep(t, p, p.UI().Mount(explorerPage), ";")
	nounCount := 0
	for _, row := range actPickerRegion(t, explorerPicker, "context").Nav().Items().Items() {
		if row.Field("noun").DisplayText() == "Noun" {
			nounCount++
		}
	}
	if nounCount != 1 {
		t.Fatalf("Explorer context chain duplicated Noun responder: count=%d", nounCount)
	}
}

func TestActPickerTerminalAndPaneLevels(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	pickerHintsSetting(t, p, true)
	pane, err := p.Records().Create("pane", values.Map{"title": "Agent pane"})
	if err != nil {
		t.Fatal(err)
	}
	paneRef := pane.Ref()
	termPage, err := p.UI().Open(values.Route{View: "terminal", Ref: &paneRef})
	if err != nil {
		t.Fatal(err)
	}
	termScreen := listKeys(t, p, p.UI().Mount(termPage), "i")

	// In live terminal input mode (passThroughKeys == true), ordinary keys pass through,
	// while Ctrl+A enters terminal-leader and `;` opens the Act Picker.
	if ev := p.Actions().Evaluate(values.KeyEvent{Key: ";"}, termScreen); !ev.PassThrough() {
		t.Fatalf("semicolon in live terminal input mode evaluated to %v, want PassThrough", ev.Outcome())
	}
	leader := vimStep(t, p, termScreen, "ctrl+a")
	picker := vimStep(t, p, leader, ";")
	if picker.Top().Z() != 1 || picker.ActiveRoute().View != "act_picker" {
		t.Fatalf("ctrl+a ; from terminal did not open Act Picker: %s", picker.FormatSummary())
	}

	ctxRows := actPickerRegion(t, picker, "context").Nav().Items().Items()
	wantLabels := []string{"Terminal", "Pane", "Noun", "Page", "Screen", "App"}
	if len(ctxRows) != len(wantLabels) {
		t.Fatalf("terminal context chain has %d rows, wanted %d", len(ctxRows), len(wantLabels))
	}
	for i, want := range wantLabels {
		if got := ctxRows[i].Field("noun").DisplayText(); got != want {
			t.Errorf("terminal context row %d noun = %q, want %q (subject=%q)", i, got, want, ctxRows[i].Field("subject").DisplayText())
		}
	}
	if got := ctxRows[0].Field("subject").DisplayText(); !strings.Contains(got, "Terminal") || strings.Contains(got, "Region") {
		t.Fatalf("terminal responder mislabeled: %q", got)
	}
	if got := ctxRows[2].Field("subject").DisplayText(); !strings.Contains(got, "Noun · Pane") {
		t.Fatalf("pane noun responder mislabeled: %q", got)
	}

	// Terminal responder (depth 0) exposes terminal.* actions first.
	termActions := actPickerRegion(t, picker, "actions")
	assertActPickerBadges(t, termActions)
	actPickerAction(t, termActions, "terminal.exitInput")
	actPickerAction(t, termActions, "terminal.zoom")
	if groups := actPickerGroupLabels(termActions); len(groups) == 0 || groups[0] != "terminal" {
		t.Fatalf("terminal action groups = %v, want terminal first", groups)
	}

	// Pane responder (depth 1) exposes pane-level bindings (terminal.open, terminal.zoom, route.open edit/show, record.star).
	panePicker := vimStep(t, p, picker, "h", "j", "l")
	paneActions := actPickerRegion(t, panePicker, "actions")
	assertActPickerBadges(t, paneActions)
	for _, verb := range []string{"pane.archive", "terminal.open", "terminal.zoom", "record.star", "route.open", "ui.openDetails"} {
		actPickerAction(t, paneActions, verb)
	}
	var hasEdit, hasShow bool
	for _, row := range paneActions.Nav().VisibleItems().Items() {
		if row.Field("verb").DisplayText() == "route.open" {
			switch row.Title() {
			case "edit properties":
				hasEdit = true
			case "show properties":
				hasShow = true
			}
		}
	}
	if !hasEdit || !hasShow {
		t.Fatalf("pane route.open bindings missing edit=%t show=%t", hasEdit, hasShow)
	}
	// Execute record.star on Pane from inside Act Picker opened via terminal-leader.
	star := actPickerAction(t, paneActions, "record.star")
	starred := vimStep(t, p, panePicker, star.Field("badge").DisplayText())
	savedPane, err := p.Records().Reader().Load(paneRef)
	if err != nil || savedPane.Field("starStatus").DisplayText() != "starred" || starred.Top().Z() != 0 {
		t.Fatalf("pane record.star failed from terminal Act Picker: err=%v star=%q screen=%s",
			err, savedPane.Field("starStatus").DisplayText(), starred.FormatSummary())
	}

	// Noun · Pane responder (depth 2) exposes noun-level actions.
	nounPanePicker := vimStep(t, p, picker, "h", "j", "j", "l")
	nounPaneActions := actPickerRegion(t, nounPanePicker, "actions")
	for _, verb := range []string{"route.open", "records.create", "crossref.pick", "ui.openDetails"} {
		actPickerAction(t, nounPaneActions, verb)
	}

	// Direct command invocation while terminal is in pass-through input mode STILL populates the full chain.
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}
	directPicker, _, _, err := p.Step(termScreen, values.CommandEvent{Command: values.Command{Verb: "app.actPicker"}}, target)
	if err != nil || directPicker.Top().Z() != 1 {
		t.Fatalf("direct app.actPicker from pass-through terminal failed: err=%v screen=%s", err, directPicker.FormatSummary())
	}
	directPanePicker := vimStep(t, p, directPicker, "h", "j", "l")
	actPickerAction(t, actPickerRegion(t, directPanePicker, "actions"), "terminal.open")
	actPickerAction(t, actPickerRegion(t, directPanePicker, "actions"), "record.star")
}

func TestActPickerPrefixGroupsAndSpecificityOrdering(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	record := actPickerTask(t, p)
	origin := actPickerOrigin(p, record)
	screen := vimStep(t, p, origin, ";")

	// 1. The record's actions include the focused chain's Motions group.
	taskActions := actPickerRegion(t, screen, "actions")
	wantTaskGroups := []string{"task", "Motions", "attachment", "conversation", "graph", "paste", "pipeline", "tag", "yank", "record", "route", "ui"}
	if got := actPickerGroupLabels(taskActions); !slices.Equal(got, wantTaskGroups) {
		t.Fatalf("Task prefix groups = %v, want %v", got, wantTaskGroups)
	}

	// 2. Noun · Task responder: noun (exact) -> attachment, crossref, graph, paste, tag, yank (domain) -> record, records (container/record) -> route, ui (generic).
	nounScreen := vimStep(t, p, screen, "h", "j", "l")
	wantNounGroups := []string{"noun", "attachment", "crossref", "graph", "paste", "tag", "yank", "record", "records", "route", "ui"}
	if got := actPickerGroupLabels(actPickerRegion(t, nounScreen, "actions")); !slices.Equal(got, wantNounGroups) {
		t.Fatalf("Noun prefix groups = %v, want %v", got, wantNounGroups)
	}

	// 3. List Region responder: list (exact) -> crossref, table (domain) -> query (container).
	regionScreen := vimStep(t, p, nounScreen, "h", "j", "l")
	regionGroups := actPickerGroupLabels(actPickerRegion(t, regionScreen, "actions"))
	if len(regionGroups) < 3 || regionGroups[0] != "list" ||
		slices.Index(regionGroups, "crossref") > slices.Index(regionGroups, "query") ||
		slices.Index(regionGroups, "table") > slices.Index(regionGroups, "query") {
		t.Fatalf("Region prefix groups not ordered specific->generic: %v", regionGroups)
	}

	// 4. App responder: app (exact), app-bound domain verbs, then route (generic).
	appScreen := vimStep(t, p, regionScreen, "h", "j", "j", "j", "l")
	wantAppGroups := []string{"app", "binding", "checklist", "clipboard", "outline", "paste", "reflist", "terminal", "route"}
	if got := actPickerGroupLabels(actPickerRegion(t, appScreen, "actions")); !slices.Equal(got, wantAppGroups) {
		t.Fatalf("App prefix groups = %v, want %v", got, wantAppGroups)
	}

	// 5. Projected table renders visible accent group headers and skips them during cursor navigation.
	// The picker draws only the rows its measured viewport holds, so the
	// header count is taken on a screen tall enough for every group.
	tall, _, _, err := p.Step(screen, values.LayoutEvent{}, values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 80, Height: 160}})
	if err != nil {
		t.Fatal(err)
	}
	projRows, selIdx := actPickerProjectedRows(t, p, tall)
	if projRows[0].Tone != "accent" || selIdx != 1 || projRows[selIdx].Tone == "accent" {
		t.Fatalf("initial projection did not place accent header at 0 and selection at 1: tone0=%q sel=%d", projRows[0].Tone, selIdx)
	}
	var headerCount int
	for _, r := range projRows {
		if r.Tone == "accent" {
			headerCount++
		}
	}
	if headerCount != len(wantTaskGroups) {
		t.Fatalf("rendered %d group headers, want %d", headerCount, len(wantTaskGroups))
	}
	// Moving down past the last item in "task" skips the next group header cleanly.
	taskCount := taskActions.Nav().Groups()[0].Items.Len()
	moved := screen
	for range taskCount {
		moved = vimStep(t, p, moved, "j")
	}
	movedRows, movedSel := actPickerProjectedRows(t, p, moved)
	if movedSel >= len(movedRows) || movedRows[movedSel].Tone == "accent" {
		t.Fatalf("cursor landed on a group header at projected index %d", movedSel)
	}
	if chosen, ok := actPickerRegion(t, moved, "actions").Selected(); !ok || chosen.Field("group").DisplayText() != wantTaskGroups[1] {
		t.Fatalf("cursor after crossing first group = %+v, want %s group", chosen.Raw(), wantTaskGroups[1])
	}

	// 6. Filtering with `/` preserves matching group headers, drops non-matching ones, and keeps cursor on action rows.
	filtered := vimStep(t, p, screen, "/")
	filtered = prototypeKey(t, p, filtered, "paste", "group:record")
	filtered = vimStep(t, p, filtered, "enter")
	filteredActions := actPickerRegion(t, filtered, "actions")
	if got := actPickerGroupLabels(filteredActions); !slices.Equal(got, []string{"record"}) {
		t.Fatalf("filtered prefix groups = %v, want [record]", got)
	}
	fRows, fSel := actPickerProjectedRows(t, p, filtered)
	if len(fRows) < 2 || fRows[0].Tone != "accent" || fSel != 1 || fRows[fSel].Tone == "accent" {
		t.Fatalf("filtered projection broke group headers or cursor: len=%d tone0=%q sel=%d", len(fRows), fRows[0].Tone, fSel)
	}
	if movedFiltered := vimStep(t, p, filtered, "j"); movedFiltered.Top().Z() == 1 {
		mfRows, mfSel := actPickerProjectedRows(t, p, movedFiltered)
		if mfSel != 2 || mfRows[mfSel].Tone == "accent" {
			t.Fatalf("filtered cursor did not advance cleanly to next action: sel=%d", mfSel)
		}
	}

	// 7. Full render paints visible group headers cleanly without error.
	frame, err := p.Rendering().Paint(p.UI().Project(tall), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 110, Height: 160}})
	if err != nil {
		t.Fatal(err)
	}
	for _, header := range wantTaskGroups {
		if !strings.Contains(frame.String(), header) {
			t.Errorf("rendered Act Picker missing group header %q:\n%s", header, frame.String())
		}
	}
}
