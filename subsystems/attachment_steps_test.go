package subsystems_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

// mediaClipboard is a system clipboard that can also hold a file or an image.
type mediaClipboard struct {
	heldClipboard
	file  string
	image []byte
}

func (m *mediaClipboard) File() string { return m.file }
func (m *mediaClipboard) Image() ([]byte, string) {
	if m.image == nil {
		return nil, ""
	}
	return m.image, ".png"
}

func attachmentPrototype(t *testing.T) (*subsystems.Prototype, *mediaClipboard) {
	t.Helper()
	held := &mediaClipboard{}
	store := openTestStore(t, "mtm.db")
	store.SetFilesRoot(t.TempDir())
	p := subsystems.NewPrototype(store, nil, subsystems.WithClipboardHost(held))
	clipSet(t, p, "attachments.dir", t.TempDir())
	return p, held
}

func attachedTo(t *testing.T, p *subsystems.Prototype, at values.Ref) []values.Record {
	t.Helper()
	var out []values.Record
	for _, ref := range clipRelated(t, p, at, "attached") {
		rec, err := p.Records().Load(ref)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, rec)
	}
	return out
}

func found(t *testing.T, p *subsystems.Prototype, kind, search string) []values.Ref {
	t.Helper()
	set, err := p.Records().Query(values.QuerySpec{Kind: kind, Query: search})
	if err != nil {
		t.Fatal(err)
	}
	var out []values.Ref
	for _, rec := range set.Items() {
		out = append(out, rec.Ref())
	}
	return out
}

func TestClipboardAttachesToTheFocusedRecord(t *testing.T) {
	t.Parallel()
	p, held := attachmentPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	lane := clipCreate(t, p, "lane", values.Map{"title": "Referred"})
	pdf := filepath.Join(t.TempDir(), "spec.pdf")
	notes := filepath.Join(filepath.Dir(pdf), "notes.md")
	for _, path := range []string{pdf, notes} {
		if err := os.WriteFile(path, []byte("body"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	screen := clipShow(t, p, task)
	for _, tc := range []struct {
		name, kind string
		hold       mediaClipboard
		tags       []string
	}{
		{"image", "image", mediaClipboard{image: []byte("\x89PNG\r\n\x1a\npixels")}, []string{"image", "png"}},
		{"finder file", "file", mediaClipboard{file: pdf, image: []byte("icon")}, []string{"file", "pdf"}},
		{"path", "file", mediaClipboard{heldClipboard: heldClipboard{text: "'" + notes + "'"}}, []string{"file", "markdown", "md"}},
		{"url", "url", mediaClipboard{heldClipboard: heldClipboard{text: "https://example.com/a"}}, []string{"url"}},
		{"text", "text", mediaClipboard{heldClipboard: heldClipboard{text: "two\nlines"}}, []string{"text"}},
		{"record", "ref", mediaClipboard{heldClipboard: heldClipboard{text: lane.Ref().String()}}, []string{"ref"}},
	} {
		before := len(attachedTo(t, p, task.Ref()))
		*held = tc.hold
		after := vimStep(t, p, screen, "alt+a")
		rows := attachedTo(t, p, task.Ref())
		if len(rows) != before+1 {
			t.Fatalf("%s: %d attachments: %v", tc.name, len(rows), after.Notifications())
		}
		made := rows[len(rows)-1]
		if got := made.Field("attachmentKind").DisplayText(); got != tc.kind || made.Field("source").DisplayText() != "clipboard" {
			t.Errorf("%s: attached a %s from %s", tc.name, got, made.Field("source").DisplayText())
		}
		for _, tag := range append(tc.tags, "attachment", "clipboard") {
			if got := found(t, p, "attachment", "#"+tag); !slices.Contains(got, made.Ref()) {
				t.Errorf("%s: #%s does not find it: %v", tc.name, tag, got)
			}
		}
		if tc.kind == "image" {
			if body, err := os.ReadFile(made.Field("path").DisplayText()); err != nil || string(body) != string(tc.hold.image) {
				t.Errorf("the image was not kept in a file: %q %v", body, err)
			}
		}
	}
	if got := found(t, p, "attachment", "#image"); len(got) != 1 {
		t.Errorf("#image finds %v", got)
	}
	if got := found(t, p, "attachment", "#png #clipboard"); len(got) != 1 {
		t.Errorf("#png #clipboard finds %v", got)
	}

	typing := vimStep(t, p, clipOutline(t, p, task), "o")
	_, region := typing.Top().Page().FocusedLeaf()
	if _, ok := region.Input(); !ok {
		t.Fatal("o opened no text input")
	}
	before := len(attachedTo(t, p, task.Ref()))
	if vimStep(t, p, typing, "alt+a"); len(attachedTo(t, p, task.Ref())) != before+1 {
		t.Error("alt+a does not attach while typing")
	}

	last := len(attachedTo(t, p, task.Ref()))
	clipRun(t, p, screen, "records.undo", nil)
	if got := len(attachedTo(t, p, task.Ref())); got != last-1 || len(clipAll(t, p, "attachment")) != last-1 {
		t.Errorf("one undo left %d attachments on the task", got)
	}
}

func TestClipsAndPastesAreTagged(t *testing.T) {
	t.Parallel()
	p, _ := clipboardPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	clipRun(t, p, clipShow(t, p, task), "clipboard.push", values.Args{"text": "https://example.com/b"})
	for _, search := range []string{"#clip", "#clipboard", "#url", "#owner"} {
		if got := found(t, p, "clip", search); len(got) != 1 {
			t.Errorf("%s finds %v", search, got)
		}
	}
	clipRun(t, p, clipShow(t, p, task), "paste.after", values.Args{"text": "https://example.com/x"})
	clipRun(t, p, clipShow(t, p, task), "paste.after", values.Args{"text": "a\nb"})
	if got := found(t, p, "context", "#paste #url"); len(got) != 1 {
		t.Errorf("pasted context: %v", got)
	}
	if got := found(t, p, "note", "#paste #text"); len(got) != 1 {
		t.Errorf("pasted note: %v", got)
	}
}

func TestAttachmentListActsOnItsRecord(t *testing.T) {
	t.Parallel()
	p, held := attachmentPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	base := clipShow(t, p, task)
	held.text = "first"
	list := vimStep(t, p, vimStep(t, p, base, "g", "a"), "alt+a")
	if list.ActiveRoute().View != "attachments" || list.Top().Z() != 1 {
		t.Fatalf("g a opened %q", list.ActiveRoute().View)
	}
	rows := attachedTo(t, p, task.Ref())
	if len(rows) != 1 {
		t.Fatalf("alt+a in the empty list attached %v: %v", rows, list.Notifications())
	}
	list = selectRow(t, p, list, "title", "first")

	vimStep(t, p, list, "y")
	if held.text != "first" {
		t.Errorf("y copied %q", held.text)
	}
	file := filepath.Join(t.TempDir(), "a.go")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	prompt := vimStep(t, p, list, "g", "@")
	prompt = prototypeKey(t, p, prompt, "paste", file)
	list = vimStep(t, p, prompt, "enter")
	if rows = attachedTo(t, p, task.Ref()); len(rows) != 2 || list.ActiveRoute().View != "attachments" {
		t.Fatalf("g @ attached %v, on %q: %v", rows, list.ActiveRoute().View, list.Notifications())
	}
	if got := found(t, p, "attachment", "#picker #code"); len(got) != 1 {
		t.Errorf("#picker #code finds %v", got)
	}
	list = selectRow(t, p, list, "title", "a.go")
	vimStep(t, p, list, "y")
	if held.text != file {
		t.Errorf("y copied %q, want the path", held.text)
	}

	picker := vimStep(t, p, list, "t")
	picker = prototypeKey(t, p, picker, "paste", "Design Docs")
	list = vimStep(t, p, picker, "/", "enter", "enter")
	if got := found(t, p, "attachment", "#design-docs"); len(got) != 1 {
		t.Fatalf("the typed tag finds %v: %v", got, list.Notifications())
	}

	opened := vimStep(t, p, selectRow(t, p, vimStep(t, p, list, "up"), "title", "first"), "o")
	if opened.Top().Z() != 0 || opened.ActiveRoute().Ref == nil || opened.ActiveRoute().Ref.Kind != "attachment" {
		t.Errorf("o opened %v at z%d", opened.ActiveRoute(), opened.Top().Z())
	}

	list = vimStep(t, p, selectRow(t, p, vimStep(t, p, list, "up"), "title", "first"), "x")
	if rows = attachedTo(t, p, task.Ref()); len(rows) != 1 || rows[0].Title() != "a.go" || len(clipAll(t, p, "attachment")) != 2 {
		t.Fatalf("x left %v", rows)
	}
	vimStep(t, p, selectRow(t, p, list, "title", "a.go"), "X")
	if rows = attachedTo(t, p, task.Ref()); len(rows) != 0 || len(clipAll(t, p, "attachment")) != 1 {
		t.Fatalf("X left %v", rows)
	}
}

func TestTagsToggleOnARecord(t *testing.T) {
	t.Parallel()
	p, _ := attachmentPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	screen := clipShow(t, p, task)
	tags := func() string {
		var out []string
		for _, ref := range clipRelated(t, p, task.Ref(), "tag") {
			out = append(out, ref.ID)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	clipRun(t, p, screen, "record.tag", values.Args{"tag": "#P0, Big Thing"})
	clipRun(t, p, screen, "record.tag", values.Args{"tag": "p0"})
	if got := tags(); got != "big-thing p0" || len(clipAll(t, p, "tag")) != 2 {
		t.Fatalf("tags = %q", got)
	}
	clipRun(t, p, screen, "record.tag.toggle", values.Args{"tag": "p0,later"})
	if got := tags(); got != "big-thing later" {
		t.Fatalf("toggled to %q", got)
	}
	picker := vimStep(t, p, screen, "g", "#")
	vimStep(t, p, selectRow(t, p, vimStep(t, p, picker, "esc"), "title", "later"), "space", "enter")
	if got := tags(); got != "big-thing" {
		t.Fatalf("unchecked to %q", got)
	}
	clipRun(t, p, screen, "record.untag", values.Args{"tag": "big thing"})
	if got := tags(); got != "" {
		t.Fatalf("untagged to %q", got)
	}
}

func TestComposerAttachmentsAreRecords(t *testing.T) {
	t.Parallel()
	p, held := attachmentPrototype(t)
	draft := clipCreate(t, p, "capture", values.Map{"title": "Draft", "body": "Look at this"})
	ref := draft.Ref()
	page, err := p.UI().Open(values.Route{View: "classic_composer", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	held.image = []byte("\x89PNG\r\n\x1a\npixels")
	screen := clipRun(t, p, p.UI().Mount(page), "composer.attach.clipboard", nil)
	file := filepath.Join(t.TempDir(), "log.json")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	screen = clipRun(t, p, screen, "composer.attach.file", values.Args{"path": file})
	if got := found(t, p, "attachment", "#composer #clipboard #png"); len(got) != 1 {
		t.Errorf("the pasted image: %v: %v", got, screen.Notifications())
	}
	if got := found(t, p, "attachment", "#composer #json"); len(got) != 1 {
		t.Errorf("the picked file: %v", got)
	}
	for _, region := range screen.Top().Page().Regions() {
		if got := region.Nav().Items().Len(); strings.HasSuffix(region.ID(), "composer.attachments") && got != 2 {
			t.Errorf("the composer lists %d attachments", got)
		}
	}
	clipRun(t, p, screen, "composer.attach.remove", nil)
	if rows := attachedTo(t, p, ref); len(rows) != 1 || rows[0].Field("attachmentKind").DisplayText() != "image" {
		t.Errorf("remove left %v", rows)
	}
}

func TestSettingsTakeAttachmentsAndTags(t *testing.T) {
	t.Parallel()
	p, held := attachmentPrototype(t)
	setting, err := p.Config().Load(values.Ref{Kind: "setting", ID: "show.layout"})
	if err != nil {
		t.Fatal(err)
	}
	held.text = "why"
	screen := vimStep(t, p, clipShow(t, p, setting), "alt+a")
	screen = clipRun(t, p, screen, "record.tag", values.Args{"tag": "look"})
	list := vimStep(t, p, screen, "g", "a")
	_, region := list.Top().Page().FocusedLeaf()
	if row, ok := region.Selected(); !ok || row.Title() != "why" {
		t.Fatalf("the setting lists %v: %v", row.Ref(), list.Notifications())
	}
}

func TestAttachmentSettings(t *testing.T) {
	t.Parallel()
	p, held := attachmentPrototype(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Target"})
	held.text = "x"
	screen := vimStep(t, p, clipShow(t, p, task), "alt+a")
	counted := func(screen values.Screen) bool {
		target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 100, Height: 30}}
		_, frame, _, err := p.Step(screen, values.LayoutEvent{}, target)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(frame.String(), "⎘ 1 attachment")
	}
	if !counted(screen) {
		t.Error("Show does not count the attachment")
	}
	clipSet(t, p, "ui.attachmentCount", false)
	if counted(clipShow(t, p, task)) {
		t.Error("ui.attachmentCount off still counts")
	}
	clipSet(t, p, "keys.attachments", false)
	if next := vimStep(t, p, screen, "alt+a", "g", "a"); len(attachedTo(t, p, task.Ref())) != 1 || next.Top().Z() != 0 {
		t.Error("keys.attachments off still binds the keys")
	}
}
