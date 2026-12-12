package data

import (
	"cmp"
	"errors"
	"mime"
	"path/filepath"
	"strings"

	"ofam.dev/ochazuke/core"
)

// KindAttachment is anything attached to a record: an image, a file, a piece of
// text, a URL or another record. The record it is attached to points at it
// (target --attached--> attachment), so one attachment can serve many.
const KindAttachment = "attachment"

// RelAttached is the edge from a record to what is attached to it.
const RelAttached = "attached"

// Attachment kinds (attachmentKind).
const (
	AttachmentImage = "image"
	AttachmentFile  = "file"
	AttachmentText  = "text"
	AttachmentURL   = "url"
	AttachmentRef   = "ref"
)

// AttachInput describes one attachment to make and the records to put it on.
type AttachInput struct {
	Targets []core.Ref // the records it is attached to; none leaves it on its own
	Title   string
	Kind    string   // attachmentKind; told from the rest when empty
	Path    string   // a file on disk, or a URL
	Bytes   []byte   // a payload to keep in a managed file, named with Ext
	Ext     string   // extension of the managed file (".png")
	Text    string   // attached text
	Ref     core.Ref // attached record
	Mime    string   // media type, when the caller knows it better than the name tells
	Size    int64
	Source  string
	Tags    []string // tags besides the noun's own rules
}

// AttachmentKindOf tells an image from any other file by its extension.
func AttachmentKindOf(path string) (kind, mimeType string) {
	mimeType, _, _ = strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(path))), ";")
	if strings.HasPrefix(mimeType, "image/") {
		return AttachmentImage, mimeType
	}
	return AttachmentFile, mimeType
}

func (in AttachInput) fields() map[string]any {
	kind, mimeType, size := in.Kind, "", in.Size
	switch {
	case kind == AttachmentURL:
	case in.Path != "":
		var told string
		told, mimeType = AttachmentKindOf(in.Path)
		kind = cmp.Or(kind, told)
	case in.Ref.Kind != "":
		kind = cmp.Or(kind, AttachmentRef)
	default:
		kind, mimeType = cmp.Or(kind, AttachmentText), "text/plain"
	}
	mimeType = cmp.Or(in.Mime, mimeType)
	if in.Kind == "" && strings.HasPrefix(in.Mime, "image/") {
		kind = AttachmentImage
	}
	if len(in.Bytes) > 0 {
		size = int64(len(in.Bytes))
	} else if in.Text != "" {
		size = int64(len(in.Text))
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		switch {
		case kind == AttachmentURL:
			title = in.Path
		case in.Path != "":
			title = filepath.Base(in.Path)
		case in.Ref.Kind != "":
			title = RefText(in.Ref)
		default:
			title = MessageSubjectFromBody(in.Text, kind)
		}
	}
	out := map[string]any{"title": title, "attachmentKind": kind}
	for name, value := range map[string]string{"path": in.Path, "mime": mimeType, "source": in.Source, "content": in.Text} {
		if value != "" {
			out[name] = value
		}
	}
	if size > 0 {
		out["sizeBytes"] = size
	}
	if in.Ref.Kind != "" {
		out["ref"] = in.Ref
	}
	return out
}

// Attach makes an attachment record, tags it by its noun's rules and relates
// each target to it, as one undoable change. A payload is written to a managed
// file first; undoing leaves that file, so a redo still finds it.
func (s *Store) Attach(in AttachInput, actor core.Actor) (*Record, *ChangeSet, error) {
	if len(in.Bytes) == 0 && in.Path == "" && strings.TrimSpace(in.Text) == "" && in.Ref.Kind == "" {
		return nil, nil, errors.New("attach: nothing to attach")
	}
	ref := core.Ref{Kind: KindAttachment, ID: newID()}
	if len(in.Bytes) > 0 {
		path, err := WriteManagedBytes(s.FilesRoot(), CategoryAttachments, ref.ID, in.Title, in.Ext, in.Bytes)
		if err != nil {
			return nil, nil, err
		}
		in.Path = path
	}
	fields := in.fields()
	cs, err := s.write(actor, "attach", "attach "+Text(fields["title"]), 0, false, func(t *txn) error {
		if err := t.createRecord(ref, CreateInput{Kind: KindAttachment, ID: ref.ID, Fields: fields}, actor); err != nil {
			return err
		}
		for _, slug := range SplitTagNames(strings.Join(in.Tags, ",")) {
			if err := t.addTag(ref, slug); err != nil {
				return err
			}
		}
		for _, target := range in.Targets {
			if err := t.apply(FieldChange{Ref: target, Op: OpRelate, New: Relation{From: target, Kind: RelAttached, To: ref}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	rec, err := s.Get(ref)
	return rec, cs, err
}
