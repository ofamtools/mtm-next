package subsystems

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuickAddModalSubmission(t *testing.T) {
	for _, kind := range []string{"task", "note", "pr", "document"} {
		for _, key := range []string{"enter", "ctrl+s"} {
			t.Run(kind+"/"+key, func(t *testing.T) {
				p, screen := quickAddFixture(t)
				target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
				var err error
				screen, _, _, err = p.Step(screen, values.CommandEvent{Command: values.Command{Verb: "app.quickAdd"}}, target)
				if err != nil {
					t.Fatal(err)
				}
				if screen.Top().Z() != 1 {
					t.Fatal("not an overlay")
				}
				content := "Quick draft"
				if kind == "pr" {
					content = "https://github.com/acme/repo/pull/42"
				}
				screen = screen.UpdateFocusedText(func(input values.TextInput) values.TextInput {
					return input.Insert("/" + kind + " " + content + " #context")
				})
				_, frame, _, err := p.Step(screen, values.KeyEvent{Key: key}, target)
				if err != nil {
					t.Fatal(err)
				}
				set, err := p.Records().Query(values.QuerySpec{Kind: kind, Where: values.Map{"title": content}})
				if err != nil {
					t.Fatal(err)
				}
				if len(set.Items()) != 1 {
					t.Fatalf("no record via %s: %s", key, frame.String())
				}
				tags := set.Items()[0].Related("tag")
				if len(tags.Items()) != 1 {
					t.Fatal("missing tag")
				}
			})
		}
	}
}

func TestQuickAddEscapeAndLiveHeader(t *testing.T) {
	p, screen := quickAddFixture(t)
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
	screen, _, _, err := p.Step(screen, values.CommandEvent{Command: values.Command{Verb: "app.quickAdd"}}, target)
	if err != nil {
		t.Fatal(err)
	}
	screen = screen.UpdateFocusedText(func(input values.TextInput) values.TextInput { return input.Insert("/task Draft #urgent") })
	frame, err := p.Rendering().Paint(p.UI().Project(screen), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), "[task]") || !strings.Contains(frame.String(), "#urgent") {
		t.Fatal(frame.String())
	}
	screen, _, _, err = p.Step(screen, values.KeyEvent{Key: "esc"}, target)
	if err != nil {
		t.Fatal(err)
	}
	if screen.Top().Z() != 0 {
		t.Fatal("escape did not close")
	}
}

func quickAddFixture(t *testing.T) (*Prototype, values.Screen) {
	t.Helper()
	store, err := data.OpenTestDB(filepath.Join(t.TempDir(), "quick-add.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	p := NewPrototype(store, nil)
	page, err := p.UI().Open(values.Route{View: "index", Params: values.Map{"kind": "task"}})
	if err != nil {
		t.Fatal(err)
	}
	return p, p.UI().Mount(page)
}

type quickAddClipboard struct{ text string }

func (c *quickAddClipboard) Copy(text string) error { c.text = text; return nil }
func (c *quickAddClipboard) Read() (string, error)  { return c.text, nil }

func TestLinkActionContracts(t *testing.T) {
	p, screen := quickAddFixture(t)
	// Exercise URL actions with an ordinary URL-bearing noun before W4A adds link.
	rec, err := p.records.Create("pr", values.Map{"title": "Review", "url": "https://github.com/acme/repo/pull/42"})
	if err != nil {
		t.Fatal(err)
	}
	args := values.Args{"ref": rec.Ref()}
	rs := values.NewRunState(screen, nil)
	opened := p.stepLinkOpen(rs, args)
	_, cmd, ok := opened.TakeInvocation()
	if !ok || cmd.Verb != "filesystem.handleFile" || cmd.Args.String("uri", "") != "https://github.com/acme/repo/pull/42" {
		t.Fatalf("wrong handler invocation: %+v", cmd)
	}
	host := &quickAddClipboard{}
	p.clipboard = clipboard.New(host)
	if got := p.stepLinkYank(rs, args); got.Err() != nil {
		t.Fatal(got.Err())
	}
	if host.text != "https://github.com/acme/repo/pull/42" {
		t.Fatal(host.text)
	}
}

func TestQuickAddScopedTask(t *testing.T) {
	p, _ := quickAddFixture(t)
	task, err := p.records.Create("task", values.Map{"title": "Scoped task"})
	if err != nil {
		t.Fatal(err)
	}
	ref := task.Ref()
	page, err := p.UI().Open(values.Route{View: "show", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	rs := p.stepQuickAdd(values.NewRunState(p.UI().Mount(page), nil), nil)
	rs = p.stepQuickAddSubmit(rs, values.Args{"text": "Scoped note"})
	if rs.Err() != nil {
		t.Fatal(rs.Err())
	}
	raw, _ := rs.Value("$prev")
	rec, ok := raw.(values.Record)
	if !ok {
		t.Fatalf("missing result: %#v", raw)
	}
	related := rec.Related("task")
	if rows := related.Items(); len(rows) != 1 || rows[0].Ref() != ref {
		t.Fatalf("wrong scope: %+v", rows)
	}
}
