package subsystems

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
)

// preparePaste captures a host paste once. The regular paste binding or
// terminal input sink still handles delivery, including after chord replay.
func (t *TurnCoordinator) preparePaste(ev values.PasteEvent) values.KeyEvent {
	key := values.KeyEvent{Key: "paste", Text: ev.Text}
	ref, err := t.proto.capturePaste(t.screen, ev.Text)
	if err != nil {
		t.screen = t.screen.Notify(values.Toast{Message: "Paste attachment: " + err.Error(), Tone: "error"})
	} else if ref != "" {
		key.Text = ref
	}
	return key
}

func (p *Prototype) capturePaste(screen values.Screen, text string) (string, error) {
	capture := p.settings.Bool("attachments.captureGlobalPaste", true)
	asRef := p.settings.Bool("attachments.pasteAsRefInInputs", true) && pasteEditsText(screen)
	if !capture && !asRef {
		return "", nil
	}
	media := p.clipboard.PasteMedia(text)
	hasMedia := media.File != "" || len(media.Image) != 0
	asRef = asRef && (hasMedia || strings.ContainsAny(text, "\r\n") ||
		len(text) > p.settings.Int("attachments.inlineMaxBytes", 256))
	if (!capture && !asRef) || (!hasMedia && text == "") {
		return "", nil
	}

	item, err := p.managedPasteAttachment(media, text)
	if err != nil {
		return "", err
	}
	item.Source = "paste"
	rec, err := p.records.Attach(item, pasteAttachmentTargets(screen), "")
	if err != nil || !asRef {
		return "", err
	}
	return "@" + rec.Field("absPath").DisplayText(), nil
}

func pasteEditsText(screen values.Screen) bool {
	_, region := screen.Top().Page().FocusedLeaf()
	if input, ok := region.Input(); ok {
		return input.Mode() == "insert"
	}
	query, ok := region.Query()
	return ok && (query.Zone() == values.QueryInput || query.EditingPattern())
}

func (p *Prototype) managedPasteAttachment(media clipboard.Media, text string) (data.AttachInput, error) {
	item, err := pasteAttachment(media, text)
	if err == nil && item.Bytes != nil {
		item.Directory, err = p.attachmentsDir()
	}
	return item, err
}

func pasteAttachment(media clipboard.Media, text string) (data.AttachInput, error) {
	switch {
	case media.File != "":
		info, err := os.Stat(media.File)
		if err != nil {
			return data.AttachInput{}, err
		}
		item := fileItemFromInfo(media.File, info)
		if info.Mode().IsRegular() {
			item.Bytes, err = os.ReadFile(media.File)
			if err != nil {
				return data.AttachInput{}, err
			}
			item.Ext = filepath.Ext(media.File)
			item.Title = filepath.Base(media.File)
			item.Kind, item.Mime = data.AttachmentKindOf(media.File)
		}
		return item, nil

	case len(media.Image) != 0:
		return data.AttachInput{Title: "Clipboard image", Kind: data.AttachmentImage, Bytes: media.Image, Ext: media.Ext}, nil

	default:
		return data.AttachInput{
			Title: data.MessageSubjectFromBody(text, "text"),
			Kind:  data.AttachmentText, Text: text, Mime: "text/plain", Bytes: []byte(text), Ext: ".txt",
		}, nil
	}
}

func pasteAttachmentTargets(screen values.Screen) []values.Ref {
	if id := screen.TerminalInputPane(); id != "" {
		return []values.Ref{{Kind: "pane", ID: id}}
	}
	layers := screen.Layers()
	for i := len(layers) - 1; i >= 0; i-- {
		page := layers[i].Page()
		for _, responder := range page.FocusedPath() {
			switch subject := responder.(type) {
			case values.Record:
				if ref := subject.Ref(); !ref.IsZero() {
					return []values.Ref{ref}
				}
			case values.Page:
				if ref := subject.Record().Ref(); !ref.IsZero() {
					return []values.Ref{ref}
				}
			}
		}
		if ref, ok := routePaneAttachmentTarget(page.Route()); ok {
			return []values.Ref{ref}
		}
	}
	return nil
}

func routePaneAttachmentTarget(route values.Route) (values.Ref, bool) {
	args := values.Args(route.Params)
	for _, key := range []string{"paneID", "targetPane"} {
		if raw := strings.TrimSpace(args.String(key, "")); raw != "" {
			if ref, ok := values.ParseRef(raw); ok && !ref.IsZero() {
				return ref, true
			}
			return values.Ref{Kind: data.KindPane, ID: strings.TrimPrefix(raw, data.KindPane+":")}, true
		}
	}
	return values.Ref{}, false
}

func (p *Prototype) attachmentsDir() (string, error) {
	for _, dir := range []string{os.Getenv("MTM_ATTACHMENTS_DIR"), p.settings.String("attachments.dir", "")} {
		if dir = typedHome(dir); dir != "" {
			return dir, nil
		}
	}
	root := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		root = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(root, "matomeru", "attachments"), nil
}
