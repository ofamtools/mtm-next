package subsystems_test

import (
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/rendering"
	"ofam.dev/mtm-next/subsystems/values"
)

func typeBufferFixture(t *testing.T, mode string, auto bool, local string) (*subsystems.Prototype, values.Screen) {
	t.Helper()
	_, proto := openPrototypeStore(t)
	items := values.NewRecordSet([]values.Record{testCollectionRecord("1", "λApple", "", ""), testCollectionRecord("2", "λApricot", "", ""), testCollectionRecord("3", "Pear", "", "")}, nil)
	view := "picker"
	if local == "browse" {
		view = "table"
	}
	region := values.NewRegion(values.RegionSpec{ID: "buffer/list", Kind: values.RegionList, Mode: local, BaseMode: "browse", ViewKey: view, Nav: values.NewNav("Options", items)})
	page := values.NewPage(values.PageSpec{ID: "buffer", Title: "Buffer", Regions: []values.Region{region}, Settings: values.Args{"list.typeBuffer.mode": mode, "list.typeBuffer.autoReplayBindings": auto, "picker.hintKeys": false}, Loader: proto.UI()})
	return proto, proto.UI().Mount(page)
}

func bufferRegion(screen values.Screen) values.Region {
	_, region := screen.Top().Page().FocusedLeaf()
	return region
}

func TestTypeBufferFirstKeyAndFilter(t *testing.T) {
	for _, local := range []string{"browse", "picker", "open-page", "theme-picker", "choose-command", "help", "hints-picker", "multi-select"} {
		t.Run(local, func(t *testing.T) {
			proto, screen := typeBufferFixture(t, "buffer", false, local)
			screen = listKeys(t, proto, screen, "λ", "a")
			r := bufferRegion(screen)
			if _, input := r.Input(); input || r.TypeBuffer() != "λa" || r.Facts()["hasTypeBuffer"] != true {
				t.Fatalf("buffer=%q input=%v facts=%v", r.TypeBuffer(), input, r.Facts())
			}
			target := values.RenderTarget{Surface: values.SurfaceTerminal, Size: values.Size{Width: 120, Height: 30}}
			frame, err := proto.Rendering().Paint(proto.UI().Project(screen), target)
			if err != nil {
				t.Fatal(err)
			}
			if text := rendering.StripEscapes(frame.String()); !strings.Contains(text, "Keys: [λa]") || !strings.Contains(text, "replay bindings") {
				t.Fatalf("buffer chrome missing:\n%s", text)
			}
			screen = listKeys(t, proto, screen, "/")
			r = bufferRegion(screen)
			input, open := r.Input()
			if !open || input.Value() != "λa" || r.TypeBuffer() != "" || r.Nav().VisibleItems().Len() != 2 {
				t.Fatalf("filter=%q open=%v buffer=%q rows=%d", input.Value(), open, r.TypeBuffer(), r.Nav().VisibleItems().Len())
			}
			screen = listKeys(t, proto, screen, "p")
			r = bufferRegion(screen)
			input, open = r.Input()
			if !open || input.Value() != "λap" || r.TypeBuffer() != "" {
				t.Fatalf("typing after transfer: input=%q open=%v buffer=%q", input.Value(), open, r.TypeBuffer())
			}
		})
	}
}

func TestTypeBufferReplayControls(t *testing.T) {
	for _, control := range []string{"enter", "esc", "ctrl+["} {
		t.Run(control, func(t *testing.T) {
			proto, screen := typeBufferFixture(t, "buffer", false, "multi-select")
			screen = listKeys(t, proto, screen, "j", "j")
			if got := bufferRegion(screen).TypeBuffer(); got != "jj" {
				t.Fatalf("buffer=%q", got)
			}
			screen = listKeys(t, proto, screen, control)
			r := bufferRegion(screen)
			if r.TypeBuffer() != "" || r.Nav().Window().Cursor != 2 {
				t.Fatalf("buffer=%q cursor=%d", r.TypeBuffer(), r.Nav().Window().Cursor)
			}
			if _, open := r.Input(); open {
				t.Fatal("replay opened filter")
			}
			screen = listKeys(t, proto, screen, "z", control)
			if bufferRegion(screen).TypeBuffer() != "" {
				t.Fatal("unmatched replay rebuffered")
			}
		})
	}
}

func TestTypeBufferEditAndOptOut(t *testing.T) {
	proto, screen := typeBufferFixture(t, "buffer", false, "picker")
	screen = listKeys(t, proto, screen, "a", "界", "backspace")
	if got := bufferRegion(screen).TypeBuffer(); got != "a" {
		t.Fatalf("pop=%q", got)
	}
	screen = listKeys(t, proto, screen, "backspace")
	if bufferRegion(screen).Facts()["hasTypeBuffer"] != false {
		t.Fatal("last pop retained buffer")
	}
	screen = listKeys(t, proto, screen, "a", "ctrl+u")
	if bufferRegion(screen).TypeBuffer() != "" {
		t.Fatal("clear retained buffer")
	}
	for _, mode := range []string{"instant-filter", "off"} {
		t.Run(mode, func(t *testing.T) {
			proto, screen := typeBufferFixture(t, mode, false, "picker")
			screen = listKeys(t, proto, screen, "a")
			r := bufferRegion(screen)
			input, open := r.Input()
			if r.TypeBuffer() != "" || open != (mode == "instant-filter") {
				t.Fatalf("mode=%s input=%v buffer=%q", mode, open, r.TypeBuffer())
			}
			if open && input.Value() != "a" {
				t.Fatalf("filter=%q", input.Value())
			}
			if mode == "off" {
				screen = listKeys(t, proto, screen, "/")
				if _, open := bufferRegion(screen).Input(); !open {
					t.Fatal("off disabled explicit filter")
				}
			}
		})
	}
}

func TestTypeBufferAutoReplay(t *testing.T) {
	for _, auto := range []bool{false, true} {
		for _, sequence := range []string{"jj", "gg", "jk", "jz"} {
			t.Run(sequence+map[bool]string{true: "/auto", false: "/manual"}[auto], func(t *testing.T) {
				proto, screen := typeBufferFixture(t, "buffer", auto, "multi-select")
				screen = screen.UpdateRegion(bufferRegion(screen).ID(), func(r values.Region) values.Region {
					return r.Move(values.Motion{Direction: values.DirDown, Unit: values.UnitItem})
				})
				for _, char := range sequence {
					screen = listKeys(t, proto, screen, string(char))
				}
				r := bufferRegion(screen)
				replay := auto && sequence != "jz"
				if (r.TypeBuffer() == "") != replay || !replay && r.TypeBuffer() != sequence {
					t.Fatalf("sequence=%s auto=%v buffer=%q", sequence, auto, r.TypeBuffer())
				}
				if replay && sequence == "gg" && r.Nav().Window().Cursor != 0 {
					t.Fatal("gg did not replay chord")
				}
				if replay && sequence == "jj" && r.Nav().Window().Cursor != 2 {
					t.Fatal("jj did not replay motions")
				}
			})
		}
	}
}

func TestTypeBufferSwitchesChordPreservesLiteralInput(t *testing.T) {
	proto, screen := typeBufferFixture(t, "buffer", false, "multi-select")
	explicit := listKeys(t, proto, screen, "g", "e")
	assertViewLayer(t, explicit, "modal.picker", 1)
	if mode := collectionRegion(t, explicit).LocalMode(); mode != "view-switches" {
		t.Fatalf("g e opened %q, want Switches", mode)
	}

	for _, letter := range []string{"g", "p", "x"} {
		buffered := listKeys(t, proto, screen, "g", letter)
		if got := bufferRegion(buffered).TypeBuffer(); got != "g"+letter || buffered.Top().Z() != 0 {
			t.Errorf("g %s did not preserve literal input: buffer=%q, Z=%d", letter, got, buffered.Top().Z())
		}
	}
}

func TestTypeBufferRuntimePropertyAndOverlay(t *testing.T) {
	proto, screen := typeBufferFixture(t, "buffer", false, "picker")
	parent := screen.Top().Page()
	screen = screen.Push(values.NewPage(values.PageSpec{ID: "overlay", Regions: []values.Region{values.NewRegion(values.RegionSpec{ID: "overlay/list", Kind: values.RegionList, Mode: "picker", BaseMode: "browse", ViewKey: "picker", Nav: bufferRegion(screen).Nav()})}, Settings: parent.Settings(), Loader: proto.UI()}))

	pending := listKeys(t, proto, screen, "g")
	if pending.Chord().Idle() {
		t.Fatal("g did not offer overlay chord continuations")
	}
	timedOut, _ := collectionEvent(t, proto, pending, values.TimeoutEvent{Token: pending.Chord().Token()})
	if got := bufferRegion(timedOut).TypeBuffer(); got != "g" {
		t.Fatalf("chord timeout buffered %q, want g", got)
	}
	if broken := listKeys(t, proto, pending, "x"); bufferRegion(broken).TypeBuffer() != "gx" {
		t.Fatalf("broken chord buffered %q, want gx", bufferRegion(broken).TypeBuffer())
	}

	screen = listKeys(t, proto, screen, "a", "j")
	r := bufferRegion(screen)
	if r.TypeBuffer() != "aj" || r.Nav().Window().Cursor != 0 {
		t.Fatalf("overlay buffer=%q cursor=%d", r.TypeBuffer(), r.Nav().Window().Cursor)
	}
	for _, subject := range screen.RuntimeSubjects() {
		if subject.Ref() == r.Ref() {
			if subject.Properties()["typeBuffer"] != "aj" {
				t.Fatal("runtime buffer not inspectable")
			}
			screen = subject.Apply(screen, values.Map{"typeBuffer": "jj"})
		}
	}
	screen = listKeys(t, proto, screen, "esc")
	if screen.Top().Page().ID() != "overlay" || bufferRegion(screen).Nav().Window().Cursor != 2 {
		t.Fatal("buffer escape closed modal or failed to replay")
	}
	if parent.Regions()[0].TypeBuffer() != "" {
		t.Fatal("overlay mutated parent")
	}
}

func TestTypeBufferNestedFocusedRegion(t *testing.T) {
	proto, screen := typeBufferFixture(t, "off", false, "picker")
	leaf := screen.Top().Page().WithSettings(values.Args{"list.typeBuffer.mode": "buffer", "picker.hintKeys": false})
	host := values.NewRegion(values.RegionSpec{ID: "host", Kind: values.RegionDetail, InnerTabs: true}).WithInnerTabs(values.NewTabBar([]values.Page{leaf}, 0))
	screen = proto.UI().Mount(values.NewPage(values.PageSpec{ID: "outer", Regions: []values.Region{host}, Settings: values.Args{"list.typeBuffer.mode": "off"}, Loader: proto.UI()}))
	screen = listKeys(t, proto, screen, "a")
	if bufferRegion(screen).TypeBuffer() != "a" {
		t.Fatal("nested region did not use leaf settings")
	}
	screen = listKeys(t, proto, screen, "/")
	if input, ok := bufferRegion(screen).Input(); !ok || input.Value() != "a" {
		t.Fatal("nested buffer did not become filter")
	}
}

func TestTypeBufferAutoReplayOnlyAfterAppend(t *testing.T) {
	proto, screen := typeBufferFixture(t, "buffer", true, "picker")
	screen = screen.UpdateRegion(bufferRegion(screen).ID(), func(r values.Region) values.Region {
		return r.PushTypeBuffer(values.KeyEvent{Key: "j", Text: "j"}).PushTypeBuffer(values.KeyEvent{Key: "j", Text: "j"})
	})
	screen = listKeys(t, proto, screen, "down")
	r := bufferRegion(screen)
	if r.TypeBuffer() != "jj" || r.Nav().Window().Cursor != 1 {
		t.Fatalf("unrelated key replayed buffer: buffer=%q cursor=%d", r.TypeBuffer(), r.Nav().Window().Cursor)
	}
}
