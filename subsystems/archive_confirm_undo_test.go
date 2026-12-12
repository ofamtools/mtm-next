package subsystems_test

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestArchiveConfirmationAndUndo(t *testing.T) {
	for _, method := range []string{"confirmed key", "immediate key", "direct verb"} {
		t.Run(method, func(t *testing.T) {
			proto, screen, alpha, beta := archiveFixture(t)
			if !proto.Config().Settings().Bool("record.confirmArchive", false) {
				t.Fatal("archive confirmation must default to enabled")
			}
			if !proto.Config().Settings().Bool("record.confirmUndo", false) {
				t.Fatal("undo confirmation must default to enabled")
			}
			if method == "immediate key" {
				mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "record.confirmArchive"}), "value", false)
				mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "record.confirmUndo"}), "value", false)
			}
			if method == "direct verb" {
				// Exercise the same store action on a live collection, while the
				// key paths above cover the default snapshot collection.
				mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "page", ID: "index"}), "live", true)
				page, err := proto.UI().Open(screen.ActiveRoute())
				if err != nil {
					t.Fatal(err)
				}
				screen = proto.UI().Mount(page)
				screen = commandCollection(t, proto, screen, "record.archive", nil)
			} else {
				screen = listKeys(t, proto, screen, "a")
				if method == "confirmed key" {
					if screen.Top().Z() != 1 || screen.ActiveRoute().View != "modal.picker" {
						t.Fatalf("a did not open the reusable picker: %s Z=%d", screen.ActiveRoute().View, screen.Top().Z())
					}
					assertArchiveState(t, proto, alpha, "active")
					region := collectionRegion(t, screen)
					choices := region.Nav().VisibleItems().Items()
					if len(choices) != 2 || choices[0].Title() != "Cancel" || choices[1].Title() != "Archive" {
						t.Fatalf("confirmation choices = %v", choices)
					}
					if region.Title() != alpha.Title() || choices[1].Field("description").DisplayText() != alpha.Kind() {
						t.Fatalf("confirmation does not identify its subject: title=%q choice=%v", region.Title(), choices[1].Raw())
					}
					// The default choice cancels and returns to the same collection.
					screen = listKeys(t, proto, screen, "enter")
					if screen.Top().Z() != 0 {
						t.Fatal("Cancel did not close confirmation")
					}
					assertArchiveState(t, proto, alpha, "active")
					screen = listKeys(t, proto, screen, "a", "esc")
					assertArchiveState(t, proto, alpha, "active")
					screen = listKeys(t, proto, screen, "a", "j", "enter")
				}
			}
			if screen.Top().Z() != 0 {
				t.Fatal("archive left a confirmation open")
			}
			assertArchiveState(t, proto, alpha, "archived")
			assertArchiveState(t, proto, beta, "active")
			if method != "direct verb" {
				// Snapshot pages retain their rows until explicitly reloaded.
				// Reload only reads; archive remains the latest store mutation.
				var err error
				screen, err = screen.ReloadTop()
				if err != nil {
					t.Fatal(err)
				}
			}
			assertCollectionHas(t, screen, alpha.Ref(), false)
			switch method {
			case "confirmed key":
				screen = listKeys(t, proto, screen, "u")
				if screen.Top().Z() != 1 || screen.ActiveRoute().View != "confirm_undo" {
					t.Fatalf("u did not open confirm_undo overlay: %s Z=%d", screen.ActiveRoute().View, screen.Top().Z())
				}
				assertArchiveState(t, proto, alpha, "archived")
				previewRegion, ok := screen.Top().Page().RegionByID(screen.ActiveRoute().Key() + "/preview")
				if !ok {
					t.Fatal("confirm_undo missing preview region")
				}
				md := previewRegion.Markdown()
				if !strings.Contains(md, "archiveStatus") || !strings.Contains(md, "archived") || !strings.Contains(md, "active") {
					t.Fatalf("confirm_undo preview missing archive diff:\n%s", md)
				}
				// Default choice (Cancel) keeps alpha archived.
				screen = listKeys(t, proto, screen, "enter")
				if screen.Top().Z() != 0 {
					t.Fatal("Cancel did not close confirm_undo")
				}
				assertArchiveState(t, proto, alpha, "archived")
				screen = listKeys(t, proto, screen, "u", "esc")
				if screen.Top().Z() != 0 {
					t.Fatal("Esc did not close confirm_undo")
				}
				assertArchiveState(t, proto, alpha, "archived")
				// Confirming Undo restores alpha.
				screen = listKeys(t, proto, screen, "u", "j", "enter")
			case "immediate key":
				screen = listKeys(t, proto, screen, "u")
			case "direct verb":
				screen, _ = collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{Verb: "records.undo"}})
			}
			if screen.Top().Z() != 0 {
				t.Fatal("undo left confirmation open")
			}
			assertArchiveState(t, proto, alpha, "active")
			assertCollectionHas(t, screen, alpha.Ref(), true)
			if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool {
				return strings.Contains(n.Message, "Undid archive "+alpha.Ref().String())
			}) {
				t.Fatalf("undo status did not identify archive: %+v", screen.Notifications())
			}
		})
	}
}

func TestArchiveConfirmationCapturesSubject(t *testing.T) {
	proto, screen, alpha, beta := archiveFixture(t)
	// Invoke on Beta while Alpha remains selected underneath the picker.
	screen = commandCollection(t, proto, screen, "record.confirmArchive", values.Args{"subject": beta})
	screen = listKeys(t, proto, screen, "j", "enter")
	assertArchiveState(t, proto, alpha, "active")
	assertArchiveState(t, proto, beta, "archived")
}

func TestRecordsUndoEmptyHistory(t *testing.T) {
	_, proto := openPrototypeStore(t)
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, proto, proto.UI().Mount(page), "u")
	if !slices.ContainsFunc(screen.Notifications(), func(n values.Toast) bool { return n.Message == "Nothing to undo" }) {
		t.Fatalf("empty undo status = %+v", screen.Notifications())
	}
}

func TestRecordUndoPreservesEditingAndPickerBindings(t *testing.T) {
	proto, origin, alpha, _ := modalLockTasksFixture(t)
	edit := openEditField(t, proto, alpha, "title")
	paint := commandCollection(t, proto, origin, "paint.open", nil)
	for _, tc := range []struct {
		name   string
		screen values.Screen
		verb   string
	}{
		{"insert", edit, "text.insert"},
		{"normal", listKeys(t, proto, edit, "esc"), "text.undo"},
		{"paint", paint, "paint.undo"},
		{"paint-text", listKeys(t, proto, paint, "i"), "paint.typeChar"},
		{"query-pattern", listKeys(t, proto, origin, "g", "f", "/"), "query.edit"},
		{"picker-filter", listKeys(t, proto, origin, "g", "p", "/"), "text.insert"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := proto.Actions().Evaluate(values.KeyEvent{Key: "u", Text: "u"}, tc.screen)
			cmd, ok := ev.Command()
			if !ok || cmd.Verb != tc.verb {
				t.Fatalf("u = %+v, want %s", cmd, tc.verb)
			}
		})
	}
	t.Run("query-badges", func(t *testing.T) {
		badges := listKeys(t, proto, origin, "g", "f")
		if ev := proto.Actions().Evaluate(values.KeyEvent{Key: "u", Text: "u"}, badges); ev.Ready() {
			if cmd, ok := ev.Command(); ok && (cmd.Verb == "records.undo" || cmd.Verb == "records.confirmUndo") {
				t.Fatalf("query-badges u reached %s", cmd.Verb)
			}
		}
	})
	pane, err := proto.Records().Create("pane", values.Map{"title": "Undo isolation terminal"})
	if err != nil {
		t.Fatal(err)
	}
	ref := pane.Ref()
	page, err := proto.UI().Open(values.Route{View: "terminal", Ref: &ref, Params: values.Map{"mode": values.TerminalInputMode}})
	if err != nil {
		t.Fatal(err)
	}
	terminal := proto.UI().Mount(page)
	if ev := proto.Actions().Evaluate(values.KeyEvent{Key: "u", Text: "u"}, terminal); !ev.PassThrough() {
		t.Fatalf("terminal u = %s, want pass-through", ev.Outcome())
	}
	leader := listKeys(t, proto, terminal, "ctrl+a")
	if ev := proto.Actions().Evaluate(values.KeyEvent{Key: "u", Text: "u"}, leader); ev.Ready() {
		if cmd, ok := ev.Command(); ok && (cmd.Verb == "records.undo" || cmd.Verb == "records.confirmUndo") {
			t.Fatalf("terminal-leader u reached %s", cmd.Verb)
		}
	}
	// Every excluded editing scope remains explicit in both undo binding records.
	seenVerbs := map[string]bool{}
	for _, rule := range proto.Catalog().ForNoun("screen").BindingRules() {
		if rule.Verb != "records.undo" && rule.Verb != "records.confirmUndo" {
			continue
		}
		seenVerbs[rule.Verb] = true
		for _, mode := range []string{"normal", "paint", "insert", "query-input", "query-pattern", "query-badges", "query-config", "paint-text", "terminal", "terminal-leader", "picker", "relation-graph"} {
			if !slices.Contains(rule.ExceptModes, mode) {
				t.Errorf("%s missing exclusion for %s", rule.Verb, mode)
			}
		}
	}
	for _, verb := range []string{"records.confirmUndo", "records.undo"} {
		if !seenVerbs[verb] {
			t.Errorf("missing screen binding rule for %s", verb)
		}
	}
}

func assertArchiveState(t *testing.T, proto *subsystems.Prototype, rec values.Record, want string) {
	t.Helper()
	loaded, err := proto.Records().Load(rec.Ref())
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Field("archiveStatus").DisplayText()
	if got != want {
		t.Fatalf("%s archiveStatus=%q, want %q", rec.Ref(), got, want)
	}
}

func assertCollectionHas(t *testing.T, screen values.Screen, ref values.Ref, want bool) {
	t.Helper()
	rows := collectionRegion(t, screen).Nav().VisibleItems().Items()
	if got := slices.ContainsFunc(rows, func(r values.Record) bool { return r.Ref() == ref }); got != want {
		t.Fatalf("collection contains %s = %t, want %t", ref, got, want)
	}
}

func archiveFixture(t *testing.T) (*subsystems.Prototype, values.Screen, values.Record, values.Record) {
	t.Helper()
	proto, _, alpha, beta := modalLockTasksFixture(t)
	page, err := proto.UI().Open(values.Route{View: "index", SetSpec: &values.QuerySpec{Kind: "task", SortBy: "title", Where: values.Map{"archiveStatus": "active"}}})
	if err != nil {
		t.Fatal(err)
	}
	screen := proto.UI().Mount(page).UpdateFocusedRegion(func(region values.Region) values.Region {
		return region.AcceptFilter("archiveStatus:active")
	})
	return proto, screen, alpha, beta
}
