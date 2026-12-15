package subsystems_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/shellio"
	"ofam.dev/mtm-next/subsystems/values"
)

func libraryEvent(t *testing.T, p *subsystems.Prototype, s values.Screen, verb string, args values.Args) values.Screen {
	t.Helper()
	next, _, _, err := p.Step(s, values.CommandEvent{Command: values.Command{Verb: verb, Args: args}},
		values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 40}})
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func libraryFilter(t *testing.T, p *subsystems.Prototype, s values.Screen, query string) values.Screen {
	t.Helper()
	s = listKeys(t, p, s, "/")
	s = prototypeKey(t, p, s, "paste", query)
	return listKeys(t, p, s, "enter")
}

func libraryFromPicker(t *testing.T, p *subsystems.Prototype, s values.Screen) values.Screen {
	t.Helper()
	s = listKeys(t, p, s, "g", "p")
	s = libraryFilter(t, p, s, "Knowledge Base")
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "library", 0)
	return s
}

func TestLibraryPagesGlyphs(t *testing.T) {
	p, held := clipboardPrototype(t)
	origin := mountPickerOrigin(t, p)
	palette := prototypeKey(t, p, origin, ":", "")
	if !slices.ContainsFunc(paletteRegion(t, palette).Nav().Items().Items(), func(row values.Record) bool {
		return row.Title() == "app.openLibrary"
	}) {
		t.Fatal("Palette omitted the Knowledge Base command")
	}
	s := libraryFromPicker(t, p, origin)
	assertTitles(t, collectionRegion(t, s).Nav(), "Glyphs", "Colors & HTML Color Codes", "Man Pages", "CLI Commands", "Skills & AI Tools", "Harnesses", "Models", "Noun Explorer & Graph Insights")
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "library_glyphs", 0)
	nav := collectionRegion(t, s).Nav()
	if len(nav.Groups()) < 10 || nav.Items().Len() < 1400 {
		t.Fatalf("glyph catalog has %d groups and %d rows", len(nav.Groups()), nav.Items().Len())
	}
	s = libraryFilter(t, p, s, "U+2192")
	nav = collectionRegion(t, s).Nav()
	assertTitles(t, nav, "RIGHTWARDS ARROW")
	row, _ := nav.Selected()
	if row.Field("category").DisplayText() != "Arrows" || !strings.Contains(row.Field("tags").DisplayText(), "direction") {
		t.Fatalf("glyph metadata: %v", row.Raw())
	}
	s = listKeys(t, p, s, "y")
	if got := held.text; got != "→" {
		t.Fatalf("glyph yank = %q", got)
	}
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "details_modal", 1)
}

func TestLibraryPagesColors(t *testing.T) {
	p, held := clipboardPrototype(t)
	s := libraryFromPicker(t, p, mountPickerOrigin(t, p))
	s = listKeys(t, p, s, "j", "enter")
	assertViewLayer(t, s, "library_colors", 0)
	if got := collectionRegion(t, s).Nav().Items().Len(); got != 148 {
		t.Fatalf("CSS catalog rows = %d", got)
	}
	s = libraryFilter(t, p, s, "#F0F8FF")
	assertTitles(t, collectionRegion(t, s).Nav(), "aliceblue")
	unfocused := listKeys(t, p, s, "tab")
	_, frame, _, err := p.Step(unfocused, values.CommandEvent{}, values.RenderTarget{
		Surface: values.SurfaceTerminal, Size: values.Size{Width: 130, Height: 40},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frame.String(), "48;2;240;248;255") {
		t.Fatal("aliceblue grid tile did not render with its 24-bit background color")
	}
	s = listKeys(t, p, s, "y")
	if got := held.text; got != "#F0F8FF" {
		t.Fatalf("hex yank = %q", got)
	}
	s = listKeys(t, p, s, "tab")
	if nav := collectionRegion(t, s).Nav(); nav.Title() != "Active theme tokens" || nav.Items().Len() == 0 {
		t.Fatalf("active theme token mappings missing: %s (%d)", nav.Title(), nav.Items().Len())
	}
}

func TestLibraryPagesManual(t *testing.T) {
	held := &heldClipboard{}
	var calls []string
	root := t.TempDir()
	t.Setenv("MANPATH", root)
	for _, section := range []string{"1", "3", "3tcl"} {
		dir := filepath.Join(root, "man"+section[:1])
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "printf."+section), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	runner := shellio.RunnerFunc(func(_ context.Context, req shellio.Request) shellio.Result {
		invocation := strings.Join(req.Argv, " ")
		calls = append(calls, invocation)
		switch invocation {
		case "manpath":
			return shellio.Result{Stdout: root}
		case "man -k .":
			return shellio.Result{Stdout: "printf(3) - formatted output conversion\nprintf(1) - format and print data\n"}
		case "man -k format":
			return shellio.Result{Stdout: "printf(3) - formatted output conversion\nprintf(1) - format and print data\n"}
		case "env MANPAGER=cat PAGER=cat MANWIDTH=100 man " + filepath.Join(root, "man1", "printf.1"):
			return shellio.Result{Stdout: "PRINTF(1)\n  format and print data\n"}
		case "env MANPAGER=cat PAGER=cat MANWIDTH=100 man " + filepath.Join(root, "man3", "printf.3"):
			return shellio.Result{Stdout: "PRINTF(3)\n  formatted output conversion\n"}
		case "env MANPAGER=cat PAGER=cat MANWIDTH=100 man 3 printf":
			return shellio.Result{Stdout: "PRINTF(3)\n\n  formatted output conversion\n"}
		case "col -bx":
			return shellio.Result{Stdout: req.Stdin}
		default:
			t.Fatalf("unexpected man runner request: %+v", req)
			return shellio.Result{}
		}
	})
	p := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithClipboardHost(held), subsystems.WithShellRunner(runner))
	origin := mountPickerOrigin(t, p)
	if len(calls) != 0 {
		t.Fatalf("manual discovery ran at startup: %v", calls)
	}
	s := libraryFromPicker(t, p, origin)
	s = listKeys(t, p, s, "j", "j", "enter")
	assertViewLayer(t, s, "library_man", 0)
	nav := collectionRegion(t, s).Nav()
	if row, _ := nav.Selected(); nav.Items().Len() != 1 || row.VariantCount() != 3 || row.Field("variantSources").DisplayText() != "1, 3, 3tcl" {
		t.Fatalf("index projection: %v", row.Raw())
	}
	if len(calls) != 2 {
		t.Fatalf("initial discovery: %v", calls)
	}
	s = libraryEvent(t, p, s, "library.man.openIndex", nil)
	if len(calls) != 2 {
		t.Fatalf("cached index re-scanned: %v", calls)
	}
	s = listKeys(t, p, s, "R")
	if len(calls) != 4 {
		t.Fatalf("refresh calls: %v", calls)
	}
	s = listKeys(t, p, s, "alt+d")
	assertViewLayer(t, s, "modal.picker", 1)
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "modal.picker", 1)
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "crossref", 1)
	assertVariantDiff(t, s, "PRINTF(1)", "PRINTF(3)")
	s = listKeys(t, p, s, "esc")
	live := listKeys(t, p, s, "/")
	live = prototypeKey(t, p, live, "paste", "no-such-manual")
	if live.Top().Z() != 0 || !collectionRegion(t, live).Nav().VisibleItems().Empty() {
		t.Fatal("slash did not filter the installed-manual index inline")
	}
	s = listKeys(t, p, live, "esc", "g", "/")
	s = prototypeKey(t, p, s, "paste", "format")
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "library_man", 0)
	assertTitles(t, collectionRegion(t, s).Nav(), "printf(3)")
	s = listKeys(t, p, s, "enter")
	assertViewLayer(t, s, "library_man_reader", 0)
	if got := collectionRegion(t, s).Markdown(); got != "PRINTF(3)\n\n  formatted output conversion" {
		t.Fatalf("manual text = %q", got)
	}
	s = libraryFilter(t, p, s, "conversion")
	if got := collectionRegion(t, s).ViewParams()["highlight"]; got != "conversion" {
		t.Fatalf("manual search highlight = %v", got)
	}
	s = listKeys(t, p, s, "y")
	if held.text != "PRINTF(3)\n\n  formatted output conversion" || len(calls) != 11 {
		t.Fatalf("manual yank = %q, process calls = %v", held.text, calls)
	}
}

func TestLibraryPagesCLI(t *testing.T) {
	held := &heldClipboard{}
	var calls []string
	runner := shellio.RunnerFunc(func(_ context.Context, req shellio.Request) shellio.Result {
		invocation := strings.Join(req.Argv, " ")
		calls = append(calls, invocation)
		switch invocation {
		case "mtm-next --help":
			return shellio.Result{Stdout: "Usage: mtm-next [OPTIONS]\nCommands:\n  daemon   Manage the daemon\nOptions:\n  --demo   Open isolated data\n"}
		case "mtm-next daemon --help":
			return shellio.Result{Stdout: `{"subcommands":[{"name":"start","description":"Start the daemon"}],"options":[{"name":"--socket","description":"Socket path"}],"arguments":[{"name":"<path>","description":"Path to configuration"}]}`}
		case "widget --help":
			return shellio.Result{Stderr: "Usage: widget <file>\nOptions:\n  -q, --quiet   Silence output\n"}
		default:
			t.Fatalf("unexpected CLI runner request: %+v", req)
			return shellio.Result{}
		}
	})
	p := subsystems.NewPrototype(openTestStore(t, "mtm.db"), nil, subsystems.WithClipboardHost(held), subsystems.WithShellRunner(runner))
	s := libraryFromPicker(t, p, mountPickerOrigin(t, p))
	s = listKeys(t, p, s, "j", "j", "j", "enter")
	assertViewLayer(t, s, "library_cli", 0)
	if len(calls) != 0 {
		t.Fatalf("opening the shelf ran commands: %v", calls)
	}
	s = listKeys(t, p, s, "enter")
	assertTitles(t, collectionRegion(t, s).Nav(), "mtm-next", "daemon", "--demo")
	s = listKeys(t, p, s, "j", "enter")
	assertTitles(t, collectionRegion(t, s).Nav(), "mtm-next daemon", "start", "--socket", "<path>")
	s = listKeys(t, p, s, "j", "j", "y")
	if held.text != "mtm-next daemon --socket" {
		t.Fatalf("command template yank = %q", held.text)
	}
	s = listKeys(t, p, s, "o")
	s = prototypeKey(t, p, s, "paste", "widget")
	s = listKeys(t, p, s, "enter")
	assertTitles(t, collectionRegion(t, s).Nav(), "widget", "<file>", "-q, --quiet")
	if len(calls) != 3 {
		t.Fatalf("CLI process calls = %v", calls)
	}
}

func TestLibraryPagesOptOut(t *testing.T) {
	p, _ := clipboardPrototype(t)
	clipSet(t, p, "library.enabled", false)
	s := mountPickerOrigin(t, p)
	picker := listKeys(t, p, s, "g", "p")
	rows := collectionRegion(t, picker).Nav().Items().Items()
	if slices.ContainsFunc(rows, func(record values.Record) bool {
		return strings.HasPrefix(record.Ref().ID, "library")
	}) {
		t.Fatal("page picker offered library pages while opted out")
	}
	s = libraryEvent(t, p, s, "app.openLibrary", nil)
	assertViewLayer(t, s, "portal", 0)
	mustLoad(t, p.Config(), values.Ref{Kind: "page", ID: "library"})
}
