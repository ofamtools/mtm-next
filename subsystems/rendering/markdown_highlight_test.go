package rendering

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/mtm-next/subsystems/viewtree"
	"ofam.dev/ochazuke/ui"
)

func TestMarkdownScopeHighlightsAnExactOccurrence(t *testing.T) {
	for _, link := range []struct {
		name, source, shown string
	}{
		{"markdown", "[same](checklist:a)", "same"},
		{"wiki", "[[checklist:a|same]]", "[[checklist:a|same]]"},
		{"bare", "checklist:a", "checklist:a"},
		{"URL", "https://example.test", "https://example.test"},
	} {
		t.Run(link.name, func(t *testing.T) {
			source := "λ " + link.source + " then " + link.source
			root := markdownScrollRoot(t, source, 0)
			body := &root.Children[0].Children[0]
			start := strings.LastIndex(source, link.source)
			body.Props["highlightSpan"] = values.Map{"line": 0, "startCol": start, "endCol": start + len(link.source)}
			tree := viewtree.New(root, "viewport", nil, nil, values.Screen{})
			engine := newEngine()
			terminal := paint(t, engine, tree, values.SurfaceTerminal).String()
			theme := ResolveTheme("ochazuke-light")
			selected := rgbSGR(t, "48", theme.Color(theme.Tones["selected"].Bg))
			first, last := strings.Index(terminal, link.shown), strings.LastIndex(terminal, link.shown)
			if strings.ContainsRune(terminal, '\x1f') {
				t.Fatalf("private painter marker reached the terminal frame: %q", terminal)
			}
			if first < 0 || first == last {
				t.Fatalf("both links must remain visible in %q", terminal)
			}
			if strings.Contains(terminal[:first], selected) || !strings.Contains(terminal[first:last], selected) {
				t.Fatalf("only the second link should carry %q in %q", selected, terminal)
			}
			if got := ui.ExportMarkdown(tree.Root()); got != source+"\n" {
				t.Fatalf("export = %q, want source %q", got, source)
			}
			text := paint(t, engine, tree, values.SurfaceText).String()
			if strings.TrimSpace(text) != "λ "+link.shown+" then "+link.shown {
				t.Fatalf("plain text = %q", text)
			}
		})
	}
}

func TestMarkdownScopeRevealsWrappedTarget(t *testing.T) {
	source := strings.Repeat("long words ", 30) + "[link](https://example.test)"
	root := markdownScrollRoot(t, source, 0)
	root.Children[0].Children[0].Props["highlightSpan"] = values.Map{
		"line": 0, "startCol": strings.IndexByte(source, '['), "endCol": len(source),
	}
	tree := viewtree.New(root, "viewport", nil, nil, values.Screen{})
	frame, err := newEngine().Paint(tree, values.RenderTarget{
		Surface: values.SurfaceText, Size: values.Size{Width: 24, Height: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if geometry, ok := frame.Layout().ScrollOf("viewport"); !ok || geometry.Offset == 0 || !strings.Contains(frame.String(), "link") {
		t.Fatalf("target stayed outside viewport (geometry %+v): %q", geometry, frame.String())
	}
}
