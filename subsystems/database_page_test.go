package subsystems_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

func databasePageFixture(t *testing.T) (*subsystems.Prototype, values.Screen, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".local", "share", "matomeru")
	source, target := filepath.Join(dir, "a source.db"), filepath.Join(dir, "b target.db")
	store, err := data.OpenTestDB(source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := data.WriteTemplateDB(target); err != nil {
		t.Fatal(err)
	}
	proto := subsystems.NewPrototype(store, nil, subsystems.WithDatabasePath(source))
	page, err := proto.UI().Open(values.Route{View: "databases"})
	if err != nil {
		t.Fatal(err)
	}
	return proto, proto.UI().Mount(page), source, target
}

func TestDatabasesStandardPagePropertiesAndRegistry(t *testing.T) {
	proto, screen, source, target := databasePageFixture(t)
	selected, ok := collectionRegion(t, screen).Selected()
	if !ok || selected.Field("path").DisplayText() != source {
		t.Fatalf("selected database = %v", selected.Raw())
	}
	if active, _ := selected.Field("active").AsBool(); !active {
		t.Fatalf("active database = %v", selected.Raw())
	}
	if _, err := selected.Set("name", "My active database"); err != nil {
		t.Fatal(err)
	}
	refreshed := mustLoadRecord(t, proto, selected.Ref())
	if got := refreshed.Field("name").DisplayText(); got != "My active database" {
		t.Fatalf("edited database name = %q", got)
	}
	reopened, err := data.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	restarted := subsystems.NewPrototype(reopened, nil, subsystems.WithDatabasePath(source))
	if got := mustLoadRecord(t, restarted, selected.Ref()).Field("name").DisplayText(); got != "My active database" {
		t.Fatalf("edited database name after reopen = %q", got)
	}

	saved, err := proto.Records().Create("database", values.Map{"name": "Registered target", "path": target})
	if err != nil {
		t.Fatal(err)
	}
	all, err := proto.Records().Query(values.QuerySpec{Kind: "database"})
	if err != nil {
		t.Fatal(err)
	}
	matches := all.Where("path", target)
	match, _ := matches.First()
	if matches.Len() != 1 || match.Ref() != saved.Ref() || match.Field("name").DisplayText() != "Registered target" {
		t.Fatalf("registered target changed or duplicated: %v", matches.Items())
	}

	var showFields []string
	for _, node := range proto.UI().Project(screen).Nodes() {
		if strings.Contains(node.ID, "detail") {
			if fields, ok := node.Props["fieldNames"].([]string); ok {
				showFields = fields
			}
		}
	}
	for _, field := range selected.DetailFields() {
		if !slices.Contains(showFields, field.Name) {
			t.Errorf("Show omitted %s from %v", field.Name, showFields)
		}
	}
	picker := listKeys(t, proto, screen, "g", "p")
	pageRef := values.Ref{Kind: "page", ID: "databases"}
	if !slices.ContainsFunc(collectionRegion(t, picker).Nav().Items().Items(), func(r values.Record) bool { return r.Ref() == pageRef }) {
		t.Fatal("page picker omitted Databases")
	}
	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "db.databasesPage"}), "value", false)
	picker = listKeys(t, proto, screen, "g", "p")
	if slices.ContainsFunc(collectionRegion(t, picker).Nav().Items().Items(), func(r values.Record) bool { return r.Ref() == pageRef }) {
		t.Fatal("page picker ignored the Databases opt-out")
	}
}

func TestDatabasesRefreshPeerChangesAndBackups(t *testing.T) {
	proto, screen, _, target := databasePageFixture(t)
	peer, err := data.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	if _, err := records.New(peer).Create("task", values.Map{"title": "Peer only"}); err != nil {
		t.Fatal(err)
	}
	backup := target + ".bak-test"
	if err := data.WriteTemplateDB(backup); err != nil {
		t.Fatal(err)
	}

	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		items := collectionRegion(t, screen).Nav().Items()
		db, _ := items.Where("path", target).First()
		if db.Field("recordCount").DisplayText() == "1" && items.Where("path", backup).Len() == 1 {
			return
		}
		select {
		case <-tick.C:
			screen, _ = collectionEvent(t, proto, screen, values.CommandEvent{Command: values.Command{Verb: "app.clearToasts"}})
		case <-deadline.C:
			t.Fatalf("live page did not refresh its peer and backup: %v", items.Items())
		}
	}
}

func TestDatabaseStartupUsesOrdinaryPickerAndRespectsOptOut(t *testing.T) {
	proto, screen, source, target := databasePageFixture(t)
	prompt, err := proto.OpenDatabaseStartupPrompt(screen, source, target, true)
	if err != nil {
		t.Fatal(err)
	}
	assertViewLayer(t, prompt, "db_startup_prompt", 1)
	rows := collectionRegion(t, prompt).Nav().Items().Items()
	if len(rows) != 5 {
		t.Fatalf("startup choices = %d", len(rows))
	}
	prompt = listKeys(t, proto, prompt, "down", "down", "down", "down")
	closed, effects := collectionEvent(t, proto, prompt, values.KeyEvent{Key: "enter"})
	assertViewLayer(t, closed, "databases", 0)
	assertDatabaseCommand(t, effects, []string{"o-sqlite", "diff", source, target, "--tui"})

	mustSet(t, mustLoad(t, proto.Config(), values.Ref{Kind: "setting", ID: "db.startupPrompt"}), "value", false)
	optOut, err := proto.OpenDatabaseStartupPrompt(screen, source, target, true)
	if err != nil {
		t.Fatal(err)
	}
	assertViewLayer(t, optOut, "databases", 0)
}

func TestDatabasesBindingsDispatchSwitchAndSQLiteArgv(t *testing.T) {
	proto, screen, source, target := databasePageFixture(t)
	_, effects := collectionEvent(t, proto, screen, values.KeyEvent{Key: "o", Text: "o"})
	assertDatabaseCommand(t, effects, []string{"o-sqlite", source})

	picker := listKeys(t, proto, screen, "d")
	assertViewLayer(t, picker, "modal.picker", 1)
	_, effects = collectionEvent(t, proto, picker, values.KeyEvent{Key: "enter"})
	assertDatabaseCommand(t, effects, []string{"o-sqlite", "diff", source, target, "--tui"})

	for _, test := range []struct {
		key            string
		persist        bool
		additionalKeys []string
	}{
		{key: "enter"},
		{key: "s", persist: true, additionalKeys: []string{"down"}},
	} {
		picker = listKeys(t, proto, screen, test.key)
		assertViewLayer(t, picker, "modal.picker", 1)
		picker = listKeys(t, proto, picker, test.additionalKeys...)
		_, effects = collectionEvent(t, proto, picker, values.KeyEvent{Key: "enter"})
		got := databaseEffect(t, effects, subsystems.EffectDatabaseSwitch)
		if got.String("path", "") != source || got.Bool("persist", false) != test.persist {
			t.Fatalf("%s switch arguments = %+v", test.key, got)
		}
	}

	_, effects = collectionEvent(t, proto, screen, values.KeyEvent{Key: "e", Text: "e"})
	got := databaseEffect(t, effects, subsystems.EffectDatabaseSwitch)
	if got.String("route", "") != "explorer" || got.String("path", "") != source {
		t.Fatalf("Explorer switch arguments = %+v", got)
	}
}

func TestDatabasesMergeBindingPreviewsBeforeApplying(t *testing.T) {
	proto, screen, source, target := databasePageFixture(t)
	if _, err := proto.Records().Create("task", values.Map{"title": "Pending source task"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	picker := listKeys(t, proto, screen, "m")
	assertViewLayer(t, picker, "modal.picker", 1)
	operation := listKeys(t, proto, picker, "enter")
	assertViewLayer(t, operation, "modal.picker", 1)
	preview := listKeys(t, proto, operation, "down", "enter")
	assertViewLayer(t, preview, "db_sync_preview", 1)
	after, err := os.ReadFile(target)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("preview changed destination: %v", err)
	}
	apply, effects := collectionEvent(t, proto, preview, values.KeyEvent{Key: "down"})
	if slices.ContainsFunc(effects, func(effect values.Effect) bool { return effect.Kind == subsystems.EffectDatabaseCutover }) {
		t.Fatal("preview navigation applied cutover")
	}
	_, effects = collectionEvent(t, proto, apply, values.KeyEvent{Key: "enter"})
	got := databaseEffect(t, effects, subsystems.EffectDatabaseCutover)
	if got.String("source", "") != source || got.String("target", "") != target {
		t.Fatalf("cutover arguments = %+v", got)
	}
}

func assertDatabaseCommand(t *testing.T, effects []values.Effect, want []string) {
	t.Helper()
	got := databaseEffect(t, effects, "pty.spawn").Strings("command")
	if !slices.Equal(got, want) {
		t.Fatalf("spawn command = %q, want %q", got, want)
	}
}

func databaseEffect(t *testing.T, effects []values.Effect, kind string) values.Args {
	t.Helper()
	for _, effect := range effects {
		if effect.Kind == kind {
			return values.Args(effect.Payload)
		}
	}
	t.Fatalf("no %s effect among %+v", kind, effects)
	return nil
}
