package subsystems_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

func anytimeAttachments(t *testing.T) (*subsystems.Prototype, *mediaClipboard, string) {
	t.Helper()
	t.Setenv("MTM_ATTACHMENTS_DIR", "")
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	p, held := attachmentPrototype(t)
	clipSet(t, p, "attachments.dir", "")
	return p, held, filepath.Join(root, "matomeru", "attachments")
}

func hostAttachmentPaste(t *testing.T, p *subsystems.Prototype, screen values.Screen, text string) (values.Screen, []values.Effect) {
	t.Helper()
	target := values.RenderTarget{Surface: values.SurfaceText, Size: values.Size{Width: 120, Height: 30}}
	next, _, effects, err := p.Step(screen, values.PasteEvent{Text: text}, target)
	if err != nil {
		t.Fatal(err)
	}
	return next, effects
}

func checkAttachmentPayload(t *testing.T, rec values.Record, dir, kind, contents string) string {
	t.Helper()
	path := rec.Field("absPath").DisplayText()
	if !filepath.IsAbs(path) || filepath.Dir(path) != dir ||
		rec.Field("attachmentType").DisplayText() != kind ||
		rec.Field("attachmentKind").DisplayText() != kind {
		t.Fatalf("attachment path=%q kind=%q type=%q, want a canonical %s file in %s",
			path, rec.Field("attachmentKind").DisplayText(), rec.Field("attachmentType").DisplayText(), kind, dir)
	}
	legacyPath := path
	if kind == "text" {
		legacyPath = ""
	}
	if got := rec.Field("path").DisplayText(); got != legacyPath {
		t.Fatalf("legacy path=%q, want %q", got, legacyPath)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != contents {
		t.Fatalf("payload=%q (%v), want %q", got, err, contents)
	}
	return path
}

func TestAnytimeAttachmentsBrowse(t *testing.T) {
	p, held, dir := anytimeAttachments(t)
	task := clipCreate(t, p, "task", values.Map{"title": "The capture target"})
	screen := clipShow(t, p, task)
	text := "raw text\r\nwith Unicode λ\t "
	image := "\x89PNG\r\n\x1a\nclipboard image"
	held.image = []byte(image)
	held.text = "unrelated clipboard text"
	screen, _ = hostAttachmentPaste(t, p, screen, text)
	screen, _ = hostAttachmentPaste(t, p, screen, "")
	rows := attachedTo(t, p, task.Ref())
	if len(rows) != 2 {
		t.Fatalf("got %d attachment links, toasts: %v", len(rows), screen.Notifications())
	}
	for _, rec := range rows {
		switch kind := rec.Field("attachmentType").DisplayText(); kind {
		case "text":
			checkAttachmentPayload(t, rec, dir, "text", text)
			if rec.Field("content").DisplayText() != text {
				t.Fatalf("text property did not preserve original bytes")
			}
		case "image":
			checkAttachmentPayload(t, rec, dir, "image", image)
		default:
			t.Fatalf("unexpected attachment type %q", kind)
		}
		if rec.Field("source").DisplayText() != "paste" {
			t.Fatalf("unexpected source %q", rec.Field("source").DisplayText())
		}
	}
	if rows[0].Field("attachmentType").DisplayText() == rows[1].Field("attachmentType").DisplayText() {
		t.Fatal("expected one text and one image attachment")
	}
}

func TestAnytimeAttachmentsTerminal(t *testing.T) {
	p, _, dir := anytimeAttachments(t)
	pane := clipCreate(t, p, "pane", values.Map{"title": "Shell"})
	page, err := p.UI().Open(pane.Route("terminal"))
	if err != nil {
		t.Fatal(err)
	}
	screen := vimStep(t, p, p.UI().Mount(page), "i")
	if screen.TerminalInputPane() != pane.Ref().ID {
		t.Fatal("terminal did not enter live input mode")
	}
	paste := func(screen values.Screen, text string) values.Screen {
		t.Helper()
		next, effects := hostAttachmentPaste(t, p, screen, text)
		sends := 0
		for _, effect := range effects {
			if effect.Kind != "pty.send" {
				continue
			}
			sends++
			if effect.PaneID != pane.Ref().ID || effect.Key.Key != "paste" || effect.Key.Text != text {
				t.Fatalf("pty.send = %+v, want original bytes %q", effect, text)
			}
		}
		if sends != 1 {
			t.Fatalf("got %d PTY sends, effects: %v", sends, effects)
		}
		return next
	}
	text := "echo λ\r\n\tother command\n"
	screen = paste(screen, text)
	rows := attachedTo(t, p, pane.Ref())
	if len(rows) != 1 {
		t.Fatalf("got %d pane attachments", len(rows))
	}
	checkAttachmentPayload(t, rows[0], dir, "text", text)

	t.Setenv("MTM_ATTACHMENTS_DIR", rows[0].Field("absPath").DisplayText())
	screen = paste(screen, "capture fails\n")
	if notes := screen.Notifications(); len(notes) == 0 || !strings.Contains(notes[len(notes)-1].Message, "Paste attachment:") {
		t.Fatalf("expected a storage error, got %v", screen.Notifications())
	}
	clipSet(t, p, "attachments.captureGlobalPaste", false)
	paste(screen, "capture disabled\n")
	if got := len(attachedTo(t, p, pane.Ref())); got != 1 {
		t.Fatalf("got %d attachments after failed and disabled captures", got)
	}
}

func TestAnytimeAttachmentsExplicitClipboard(t *testing.T) {
	p, held, _ := anytimeAttachments(t)
	setDir, envDir := t.TempDir(), t.TempDir()
	clipSet(t, p, "attachments.dir", setDir)
	task := clipCreate(t, p, "task", values.Map{"title": "Clipboard target"})
	screen := clipShow(t, p, task)
	held.image = []byte("clipboard pixels")
	screen = vimStep(t, p, screen, "alt+a")
	held.image = nil
	held.text = "explicit clipboard text"
	t.Setenv("MTM_ATTACHMENTS_DIR", envDir)
	screen = vimStep(t, p, screen, "alt+a")
	rows := attachedTo(t, p, task.Ref())
	if len(rows) != 2 {
		t.Fatalf("got %d clipboard attachments: %v", len(rows), screen.Notifications())
	}
	for _, rec := range rows {
		kind := rec.Field("attachmentType").DisplayText()
		dir, content := envDir, held.text
		if kind == "image" {
			dir, content = setDir, "clipboard pixels"
		}
		canonical, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		checkAttachmentPayload(t, rec, canonical, kind, content)
	}
}

func TestAnytimeAttachmentsInput(t *testing.T) {
	p, held, dir := anytimeAttachments(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Editable record"})
	show := clipShow(t, p, task)
	makeInput := func() values.Screen {
		return show.UpdateFocusedRegion(func(region values.Region) values.Region {
			return region.WithInput(values.NewTextInput(region.ID()+"/input", "Field", "", "insert", nil, nil))
		})
	}
	inputValue := func(screen values.Screen) string {
		t.Helper()
		_, region := screen.Top().Page().FocusedLeaf()
		input, ok := region.Input()
		if !ok {
			t.Fatalf("expected focused input, toasts: %v", screen.Notifications())
		}
		return input.Value()
	}
	assertPaste := func(text, kind, content, wantInline string) {
		t.Helper()
		prior := len(clipAll(t, p, "attachment"))
		next, _ := hostAttachmentPaste(t, p, makeInput(), text)
		newRecords := clipAll(t, p, "attachment")
		if len(newRecords) != prior+1 {
			t.Fatalf("got %d new attachments, toasts: %v", len(newRecords)-prior, next.Notifications())
		}
		want := wantInline
		path := checkAttachmentPayload(t, newRecords[prior], dir, kind, content)
		if wantInline == "" {
			want = "@" + path
		}
		if got := inputValue(next); got != want {
			t.Fatalf("input=%q, want %q", got, want)
		}
	}
	assertPaste("tiny", "text", "tiny", "tiny")
	assertPaste("two\nlines", "text", "two\nlines", "")
	held.image = []byte("image bytes")
	assertPaste("", "image", "image bytes", "")
	held.image = nil

	file := filepath.Join(t.TempDir(), "copied.txt")
	if err := os.WriteFile(file, []byte("file bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	held.file = file
	held.text = file
	assertPaste(file, "file", "file bytes", "")
	held.file = ""
	held.text = ""

	clipSet(t, p, "attachments.inlineMaxBytes", 4)
	assertPaste("λλ", "text", "λλ", "λλ")
	assertPaste("λλλ", "text", "λλλ", "")
	clipSet(t, p, "attachments.captureGlobalPaste", false)
	assertPaste("two\nlines with input capture enabled", "text", "two\nlines with input capture enabled", "")
	before := len(clipAll(t, p, "attachment"))
	screen, _ := hostAttachmentPaste(t, p, show, "browse capture off")
	if len(clipAll(t, p, "attachment")) != before {
		t.Fatalf("browse paste captured despite opt-out: %v", screen.Notifications())
	}
	clipSet(t, p, "attachments.pasteAsRefInInputs", false)
	next, _ := hostAttachmentPaste(t, p, makeInput(), "two\nlines")
	if value := inputValue(next); value != "two\nlines" || len(clipAll(t, p, "attachment")) != before {
		t.Fatalf("with both switches off, input=%q, records=%d", value, len(clipAll(t, p, "attachment")))
	}
	clipSet(t, p, "attachments.captureGlobalPaste", true)
	assertPaste("two\nlines", "text", "two\nlines", "two\nlines")
}

func TestAnytimeAttachmentsQueryAndForm(t *testing.T) {
	p, _, dir := anytimeAttachments(t)
	task := clipCreate(t, p, "task", values.Map{"title": "Editable"})
	ref := task.Ref()
	edit, err := p.UI().Open(values.Route{View: "edit", Ref: &ref})
	if err != nil {
		t.Fatal(err)
	}
	form := clipRun(t, p, p.UI().Mount(edit), "form.editField", nil)
	_, focused := form.Top().Page().FocusedLeaf()
	before, ok := focused.Input()
	if !ok {
		t.Fatalf("expected text field editor: %v", form.Notifications())
	}
	form, _ = hostAttachmentPaste(t, p, form, "one\ntwo")
	rows := attachedTo(t, p, ref)
	if len(rows) != 1 {
		t.Fatalf("got %d form attachments: %v", len(rows), form.Notifications())
	}
	path := checkAttachmentPayload(t, rows[0], dir, "text", "one\ntwo")
	_, focused = form.Top().Page().FocusedLeaf()
	input, ok := focused.Input()
	if !ok || input.Value() != before.Value()+"@"+path {
		t.Fatalf("form input=%q, want reference to %s", input.Value(), path)
	}

	clipSet(t, p, "query.showInputBar", true)
	query := listKeys(t, p, collectionFixture(t, p), "g", "f")
	query, _ = hostAttachmentPaste(t, p, query, "three\nfour")
	for _, rec := range clipAll(t, p, "attachment") {
		if rec.Field("content").DisplayText() == "three\nfour" {
			path = checkAttachmentPayload(t, rec, dir, "text", "three\nfour")
			if got := queryDraftAt(t, query).Terms(); got != "@"+path {
				t.Fatalf("query terms %q, want @%s", got, path)
			}
			return
		}
	}
	t.Fatalf("query attachment missing: %v", query.Notifications())
}
