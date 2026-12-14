package subsystems

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/aitools"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func TestRegionScopeFollowUsesConfiguredFileHandler(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "notes.md")
	if err := os.WriteFile(path, []byte("Local content"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := data.OpenTestDB(filepath.Join(home, "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg, err := config.New("")
	if err != nil {
		t.Fatal(err)
	}

	var opened []string
	tools := aitools.New(aitools.Options{Home: home, GOOS: "darwin", ExecRunner: integrationHandler(func(argv []string) error {
		opened = append(opened, argv[len(argv)-1])
		return nil
	})})
	p := newConfiguredPrototype(store, nil, cfg, tools)
	document, err := p.Records().Create("document", values.Map{
		"title": "Links", "body": "[Web](https://example.com) [Local](~/notes.md)",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := p.UI().Open(document.Route("markdown"))
	if err != nil {
		t.Fatal(err)
	}
	screen := p.UI().Mount(page)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}}
	for _, key := range []string{"g", "z", "g", "z", "enter", "j", "enter"} {
		screen, _, _, err = p.Step(screen, values.KeyEvent{Key: key, Text: key}, target)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	if want := []string{"https://example.com"}; !slices.Equal(opened, want) {
		t.Fatalf("handler targets = %v, want %v", opened, want)
	}
	route := screen.ActiveRoute()
	if route.View != "markdown" || route.Ref == nil || route.Ref.ID != path || route.Params["markdown"] != "Local content" {
		t.Fatalf("local handler opened %+v, want a Markdown view of %s", route, path)
	}
}
