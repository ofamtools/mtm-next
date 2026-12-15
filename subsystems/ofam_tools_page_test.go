package subsystems_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/extensions"
	"ofam.dev/mtm-next/subsystems/values"
)

func ofamFixture(t *testing.T, installer func(context.Context, string, string) (extensions.InstallResult, error)) (*subsystems.Prototype, values.Screen, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "o-installed"), nil, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "o-extra"), nil, 0755); err != nil {
		t.Fatal(err)
	}
	store, err := data.OpenTestDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil, subsystems.WithExtensionOptions(extensions.Options{
		SearchDirs: []string{dir}, DisablePATH: true, BinDir: dir, Installer: installer,
		Catalog: []extensions.CatalogEntry{
			{Name: "o-available", Package: "ofam.dev/o-available/cmd/o-available@v1.2.3", Summary: "Available fixture", Category: "optional"},
			{Name: "o-installed", Package: "ofam.dev/o-installed@latest", Summary: "Installed fixture", Category: "core"},
		},
	}))
	page, err := proto.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	screen := listKeys(t, proto, proto.UI().Mount(page), "g", "E")
	if screen.ActiveRoute().View != "ofam" {
		t.Fatalf("g E route %s", screen.ActiveRoute().View)
	}
	return proto, screen, dir
}

func TestOFAMPageCatalogFiltersInstallAndRefresh(t *testing.T) {
	var calls []string
	proto, screen, dir := ofamFixture(t, func(_ context.Context, pkg, binDir string) (extensions.InstallResult, error) {
		calls = append(calls, pkg)
		return extensions.InstallResult{Attempts: 1}, os.WriteFile(filepath.Join(binDir, "o-available"), nil, 0755)
	})
	region := collectionRegion(t, screen)
	if region.Nav().VisibleItems().Len() != 3 {
		t.Fatalf("rows %d", region.Nav().VisibleItems().Len())
	}
	for _, rec := range region.Nav().VisibleItems().Items() {
		want := "installed"
		if rec.Field("name").DisplayText() == "o-available" {
			want = "available"
		}
		if got := rec.Field("installStatus").DisplayText(); got != want {
			t.Fatalf("%s status %s", rec.Ref().String(), got)
		}
	}
	frame, err := proto.Rendering().Paint(proto.UI().Project(screen), values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 180, Height: 50}})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"o-available", "o-installed", "o-extra", "available", "installed"} {
		if !strings.Contains(frame.String(), text) {
			t.Fatalf("missing %s\n%s", text, frame.String())
		}
	}

	// The follower uses Show and projects every declared and storage property.
	detail, ok := screen.Top().Page().RegionByID(screen.Top().Page().ID() + "/detail")
	if !ok || detail.ViewKey() != "show" {
		t.Fatalf("missing Show follower: found=%v, key=%q", ok, detail.ViewKey())
	}
	selectedAtStart, _ := region.Selected()
	var shown []string
	for _, node := range proto.UI().Project(screen).Nodes() {
		if strings.Contains(node.ID, "detail") {
			if fields, ok := node.Props["fieldNames"].([]string); ok {
				shown = fields
			}
		}
	}
	for _, field := range selectedAtStart.DetailFields() {
		if !slices.Contains(shown, field.Name) {
			t.Errorf("Show omitted %s among %v", field.Name, shown)
		}
	}
	picker := listKeys(t, proto, screen, "g", "p")
	if !slices.ContainsFunc(collectionRegion(t, picker).Nav().Items().Items(), func(r values.Record) bool { return r.Ref() == (values.Ref{Kind: "page", ID: "ofam"}) }) {
		t.Fatal("page picker omitted ofam")
	}
	palette := prototypeKey(t, proto, screen, ":", "")
	if !slices.ContainsFunc(paletteRegion(t, palette).Nav().Items().Items(), func(r values.Record) bool { return r.Title() == "app.openOfam" }) {
		t.Fatal("palette omitted app.openOfam")
	}
	// The query editor uses the ordinary schema choice property.
	for _, status := range []string{"available", "installed"} {
		screen = listKeys(t, proto, screen, "g", "F", "g", "f")
		screen = selectQueryBadge(t, proto, screen, "f", "installStatus")
		screen = listKeys(t, proto, screen, "space")
		screen = toggleQueryChoiceOption(t, proto, screen, "installStatus", status)
		screen = listKeys(t, proto, screen, "enter")
		items := collectionRegion(t, screen).Nav().VisibleItems()
		count := 1
		if status == "installed" {
			count = 2
		}
		if items.Len() != count {
			t.Fatalf("query for %s returned %d rows", status, items.Len())
		}
		for _, rec := range items.Items() {
			if rec.Field("installStatus").DisplayText() != status {
				t.Fatal("wrong filtered status")
			}
		}
		set, err := proto.Extensions().OFAMReader().Query(values.QuerySpec{Kind: extensions.ToolKind, Query: "installStatus:" + status})
		if err != nil || set.Len() != count {
			t.Fatalf("query installStatus:%s %d %v", status, set.Len(), err)
		}
	}
	screen = listKeys(t, proto, screen, "g", "F", "g", "g")
	selected, _ := collectionRegion(t, screen).Selected()
	if selected.Field("name").DisplayText() != "o-available" {
		t.Fatal("wrong selected tool")
	}
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 180, Height: 50}}
	next, _, effects, err := proto.Step(screen, values.KeyEvent{Key: "I"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatal("install blocked UI step")
	}
	var install *values.Effect
	for i := range effects {
		if effects[i].Kind == "ofam.install" {
			install = &effects[i]
		}
	}
	if install == nil || install.Ref != selected.Ref() {
		t.Fatalf("install effect %+v", effects)
	}
	completion := proto.InstallOFAM(context.Background(), install.Ref)
	screen, _, _, err = proto.Step(next, completion, target)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"ofam.dev/o-available/cmd/o-available@v1.2.3"}) {
		t.Fatalf("packages %v", calls)
	}
	refreshed, err := proto.Extensions().OFAMReader().Load(selected.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Field("installStatus").DisplayText() != "installed" || refreshed.Field("binary").DisplayText() != filepath.Join(dir, "o-available") {
		t.Fatalf("refreshed %v", refreshed.Raw())
	}

	displayed, _ := collectionRegion(t, screen).Selected()
	if displayed.Ref() != selected.Ref() || displayed.Field("installStatus").DisplayText() != "installed" || displayed.Field("binary").DisplayText() != filepath.Join(dir, "o-available") {
		t.Fatalf("stale displayed row %v", displayed.Raw())
	}
	if !slices.ContainsFunc(screen.Notifications(), func(toast values.Toast) bool {
		return toast.Message == "Installed o-available" && toast.Tone == "success"
	}) {
		t.Fatalf("notifications %+v", screen.Notifications())
	}
	if err := os.Remove(filepath.Join(dir, "o-available")); err != nil {
		t.Fatal(err)
	}
	screen = listKeys(t, proto, screen, "r")
	rec, _ := collectionRegion(t, screen).Selected()
	if rec.Field("installStatus").DisplayText() != "available" || rec.Field("binary").DisplayText() != "" {
		t.Fatalf("refresh %v", rec.Raw())
	}
	// Catalog metadata is an ordinary persisted editable property.
	if _, err := refreshed.Set("package", "example.org/custom/tool@latest"); err != nil {
		t.Fatal(err)
	}
	if err := proto.Extensions().DiscoverOFAM(); err != nil {
		t.Fatal(err)
	}
	edited, _ := proto.Extensions().OFAMReader().Load(selected.Ref())
	if edited.Field("package").DisplayText() != "example.org/custom/tool@latest" {
		t.Fatal("refresh overwrote edited metadata")
	}
}

func TestOFAMInstallFailureAndBindings(t *testing.T) {
	proto, screen, _ := ofamFixture(t, func(context.Context, string, string) (extensions.InstallResult, error) {
		return extensions.InstallResult{}, errors.New("test download failure")
	})
	selected, _ := collectionRegion(t, screen).Selected()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	screen, _, _, err := proto.Step(screen, proto.InstallOFAM(context.Background(), selected.Ref()), target)
	if err != nil {
		t.Fatal(err)
	}
	if len(screen.Notifications()) == 0 || screen.Notifications()[0].Tone != "error" || !strings.Contains(screen.Notifications()[0].Message, "test download failure") {
		t.Fatalf("toasts %+v", screen.Notifications())
	}
	rec, _ := proto.Extensions().OFAMReader().Load(selected.Ref())
	if rec.Field("installStatus").DisplayText() != "available" {
		t.Fatal("failed install changed status")
	}
	for _, binding := range []struct {
		keys []string
		verb string
	}{{[]string{"g", "E"}, "app.openOfam"}, {[]string{"I"}, "ofam.install"}, {[]string{"r"}, "ofam.refresh"}} {
		active := proto.Actions().Evaluate(values.KeyEvent{Key: binding.keys[0]}, screen)
		if len(binding.keys) == 2 {
			active = proto.Actions().Evaluate(values.KeyEvent{Key: binding.keys[1]}, active.Screen())
		}
		cmd, ready := active.Command()
		if !ready || cmd.Verb != binding.verb {
			t.Fatalf("binding %v did not resolve", binding.keys)
		}
	}
}
