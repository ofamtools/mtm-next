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
	titles := []string{"Ship the picker", "Sprint List", "Sprint Board", "Sprint Board", "Matomeru"}
	labels := []string{"Task", "List", "Page", "Screen", "App"}
	if len(rows) != len(titles) {
		t.Fatalf("context chain has %d rows, wanted %d", len(rows), len(titles))
	}
	for i, row := range rows {
		display := row.Field("subject").DisplayText()
		if row.Title() != titles[i] || !strings.HasPrefix(display, labels[i]) ||
			strings.ContainsAny(display, "≡▤") ||
			strings.Contains(display, record.Ref().ID) || strings.Contains(display, "private-") {
			t.Fatalf("context row %d displays %q, want clean left-aligned %q prefix without jagged icons", i, display, labels[i])
		}
	}
	var split, chips bool
	for _, node := range p.UI().Project(screen).Nodes() {
		if node.ID == "z1/regions" {
			split = node.Kind == "split" && node.Ratio == .35 && len(node.Children) == 2
		}
		if node.ID == "z1/act_picker/actions/view" {
			chips = actPickerLeadingBadge(t, node.Props["rows"])
		}
	}
	if !split || !chips {
		t.Fatalf("expected 35/65 split and padded leading badge, split=%t badge=%t", split, chips)
	}
	assertActPickerBadges(t, actions)
	star := actPickerAction(t, actions, "record.star")
	screen = vimStep(t, p, screen, star.Field("badge").DisplayText())
	saved, err := p.Records().Reader().Load(record.Ref())
	if err != nil || saved.Field("starStatus").DisplayText() != "starred" || screen.Top().Z() != 0 {
		t.Fatalf("record star did not fire and close the picker: %v, %s", err, screen.FormatSummary())
	}
}

func actPickerLeadingBadge(t *testing.T, props any) bool {
	t.Helper()
	data, err := json.Marshal(props)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Cells []json.RawMessage }
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) == 0 || len(rows[0].Cells) == 0 {
		t.Fatalf("decode picker rows: %s, %v", data, err)
	}
	var runs []struct{ Kind, Text string }
	return json.Unmarshal(rows[0].Cells[0], &runs) == nil && len(runs) == 1 && runs[0].Kind == "badge" &&
		runs[0].Text == " "+strings.TrimSpace(runs[0].Text)+" " && !strings.ContainsAny(runs[0].Text, "[]")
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
	screen = vimStep(t, p, screen, "shift+tab", "k", "k", "l")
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
	if screen.ActiveRoute().View != "arguments" || screen.Top().Z() != 1 {
		t.Fatalf("argument overlay did not replace the picker: %s", screen.FormatSummary())
	}
	screen = vimStep(t, p, screen, "enter")
	screen = prototypeKey(t, p, screen, "paste", "title")
	screen = vimStep(t, p, screen, "enter", "j", "enter")
	screen = prototypeKey(t, p, screen, "paste", "Picker verified")
	screen = vimStep(t, p, screen, "enter", "j", "enter")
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

func TestActPickerDeduplicatesDuplicateRecordActions(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	record := actPickerTask(t, p)
	screen := vimStep(t, p, actPickerOrigin(p, record), ";")
	actions := actPickerRegion(t, screen, "actions")

	if !actPickerHasAction(actions, "record.archive") || actPickerHasAction(actions, "task.archive") {
		t.Fatal("expected single canonical record.archive without duplicate task.archive")
	}
	if !actPickerHasAction(actions, "record.cycle") || actPickerHasAction(actions, "record.prop.cycle") {
		t.Fatal("expected single canonical record.cycle without duplicate record.prop.cycle")
	}
	if !actPickerHasAction(actions, "record.set") || actPickerHasAction(actions, "record.prop.set") {
		t.Fatal("expected single canonical record.set without duplicate record.prop.set")
	}

	seen := map[string]string{}
	for _, row := range actions.Nav().Items().Items() {
		key := strings.ToLower(strings.TrimSpace(row.Title())) + "|" + strings.ToLower(strings.TrimSpace(row.Field("description").DisplayText()))
		verb := row.Field("verb").DisplayText()
		if prev, dup := seen[key]; dup {
			t.Fatalf("duplicate action rows on task subject: %s and %s (%q)", prev, verb, key)
		}
		seen[key] = verb
	}
}

func TestActPickerDeduplicatesActionAndDescription(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	record := actPickerTask(t, p)
	writer := p.Catalog().Writer()
	if _, err := writer.RegisterVerb(values.VerbSpec{
		ID:          "task.sameHintDesc",
		Description: "Run custom check",
		ComposedOf:  []values.StepSpec{{Verb: "ui.notify", Args: values.Args{"text": "ok"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Bind(values.BindingRule{NounKind: "task", Keys: []string{"y"}, Verb: "task.sameHintDesc"}); err != nil {
		t.Fatal(err)
	}

	screen := vimStep(t, p, actPickerOrigin(p, record), ";")
	actions := actPickerRegion(t, screen, "actions")

	for _, row := range actions.Nav().Items().Items() {
		title := strings.TrimSpace(row.Title())
		desc := strings.TrimSpace(row.Field("description").DisplayText())
		if title == "" {
			t.Errorf("action %s has empty title", row.Field("verb").DisplayText())
		}
		if desc != "" && strings.EqualFold(strings.TrimRight(title, "."), strings.TrimRight(desc, ".")) {
			t.Errorf("action %s repeats identical title and description: %q", row.Field("verb").DisplayText(), title)
		}
	}

	openLane := actPickerAction(t, actions, "task.openLane")
	if got := openLane.Title(); got != "open linked lane" {
		t.Errorf("task.openLane title = %q, want %q", got, "open linked lane")
	}
	if got := openLane.Field("description").DisplayText(); got == "" || strings.EqualFold(got, openLane.Title()) {
		t.Errorf("task.openLane description = %q, want distinct verb description", got)
	}

	pin := actPickerAction(t, actions, "record.pin")
	if got := pin.Title(); got != "toggle pin" {
		t.Errorf("record.pin title = %q, want %q", got, "toggle pin")
	}

	openRoute := actPickerAction(t, actions, "route.open")
	if got := openRoute.Title(); got != "open route" && got != "open" {
		t.Errorf("route.open title = %q, want concise binding hint", got)
	}

	details := actPickerAction(t, actions, "ui.openDetails")
	if got := details.Title(); got != "details" {
		t.Errorf("ui.openDetails title = %q, want %q", got, "details")
	}

	same := actPickerAction(t, actions, "task.sameHintDesc")
	if got := same.Field("description").DisplayText(); got != "" {
		t.Errorf("task.sameHintDesc description = %q, want blank when identical to title %q", got, same.Title())
	}
}

func TestIndexSortNotShadowedAndPageDescriptionsHumanized(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	for _, kind := range []string{"question", "ui.page", "lane", "context", "note", "document"} {
		t.Run("sort_"+kind, func(t *testing.T) {
			if _, err := p.Records().Create(kind, values.Map{"title": "Alpha " + kind, "prompt": "Alpha"}); err != nil {
				t.Fatal(err)
			}
			if _, err := p.Records().Create(kind, values.Map{"title": "Beta " + kind, "prompt": "Beta"}); err != nil {
				t.Fatal(err)
			}
			page, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": kind}})
			if err != nil {
				t.Fatal(err)
			}
			screen := p.UI().Mount(page)
			sorted := vimStep(t, p, screen, "S")
			if sorted.ActiveRoute().View != "index" {
				t.Fatalf("S on %s index left index view and opened %+v", kind, sorted.ActiveRoute())
			}
			region, _ := sorted.Top().Page().FocusedRegion()
			if len(region.Nav().SortRules()) == 0 {
				t.Fatalf("S on %s index did not apply column sort", kind)
			}
		})
	}

	for id, want := range map[string]string{
		"code": "Syntax-highlighted source file viewer.",
		"text": "Plain text file viewer.",
	} {
		rec, err := p.Config().Load(values.Ref{Kind: "page", ID: id})
		if err != nil {
			t.Fatalf("load page:%s: %v", id, err)
		}
		if got := rec.Field("description").DisplayText(); got != want {
			t.Errorf("page:%s description = %q, want %q", id, got, want)
		}
	}
}

func TestHelpHumanizesScopeLabels(t *testing.T) {
	t.Parallel()
	_, p := openPrototypeStore(t)
	cases := []struct {
		kind      string
		wantScope string
	}{
		{"checklist_item", "Checklist Item"},
		{"review_entry", "Review Entry"},
		{"ui.page", "Page"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			rec := values.NewRecord(values.Ref{Kind: tc.kind, ID: "sample"}, values.Schema{Kind: tc.kind}, values.Map{"title": "Sample"}, nil, nil)
			help := vimStep(t, p, actPickerOrigin(p, rec), "?")
			region, _ := help.Top().Page().FocusedRegion()
			var scopes []string
			for _, row := range region.Nav().Items().Items() {
				scopes = append(scopes, row.Field("scope").DisplayText())
			}
			for _, want := range []string{tc.wantScope, "List", "Page", "Screen", "App"} {
				if !slices.Contains(scopes, want) {
					t.Errorf("help for %s missing humanized scope %q in %v", tc.kind, want, scopes)
				}
			}
			for _, raw := range []string{tc.kind, "list", "ui.page", "app"} {
				if slices.Contains(scopes, raw) {
					t.Errorf("help for %s leaked raw scope %q", tc.kind, raw)
				}
			}
		})
	}
}
