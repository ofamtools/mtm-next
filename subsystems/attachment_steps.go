package subsystems

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

const (
	attachmentsPage  = "attachments"
	attachPromptPage = "arguments"
)

// Where an attachment came from (its source, and one of its tags).
const (
	attachedFromClipboard = "clipboard"
	attachedFromPicker    = "picker"
	attachedByAgent       = "agent"
)

func (p *Prototype) registerAttachmentSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["attachment.fromClipboard"] = p.stepAttachClipboard
	steps["attachment.fromFile"] = p.stepAttachFile
	steps["attachment.create"] = p.stepAttachCreate
	steps["attachment.list"] = p.stepAttachmentList
	steps["attachment.open"] = p.stepAttachmentOpen
	steps["attachment.remove"] = p.stepAttachmentRemove
}

// attach puts each item on the targets of args and reports it.
// When focused in a TextInput with no selected record target, it still stores
// the attachment (linking to any route targetPane/paneID if present) and
// inserts its @path reference into the focused input.
func (p *Prototype) attach(rs values.RunState, args values.Args, source string, items ...data.AttachInput) values.RunState {
	_, focusedRegion := rs.Screen().Top().Page().FocusedLeaf()
	_, inTextInput := focusedRegion.Input()
	targets, err := actionTargets(rs, args)
	if err != nil {
		if !inTextInput {
			return rs.Fail(err)
		}
		targets = pasteAttachmentTargets(rs.Screen())
	}
	var made []values.Ref
	var insertTokens []string
	for _, item := range items {
		item.Title = args.String("title", item.Title)
		item.Source = args.String("source", source)
		item.Tags = append(item.Tags, args.Strings("tags")...)
		rec, err := p.records.Attach(item, targets, ownerOrAgent(rs, args))
		if err != nil {
			return rs.Fail(err)
		}
		made = append(made, rec.Ref())
		if inTextInput && args.Bool("insertRef", true) {
			if tok := attachmentInputToken(rec); tok != "" {
				insertTokens = append(insertTokens, tok)
			}
		}
	}
	if len(insertTokens) > 0 {
		rs = rs.WithScreen(insertTokensIntoFocusedInput(rs.Screen(), insertTokens))
	}
	label := p.namesOf(made)
	if len(targets) > 0 {
		return p.refreshed(rs, fmt.Sprintf("Attached %s to %s", label, p.namesOf(targets))).WithValue("", made)
	}
	return p.refreshed(rs, "Attached "+label+" into prompt").WithValue("", made)
}

func attachmentInputToken(rec values.Record) string {
	if abs := strings.TrimSpace(rec.Field("absPath").DisplayText()); abs != "" {
		return "@" + abs
	}
	if path := strings.TrimSpace(rec.Field("path").DisplayText()); path != "" {
		if data.InferClipKind(path) == data.ClipKindURL {
			return path
		}
		return "@" + path
	}
	if !rec.Ref().IsZero() {
		return "@" + rec.Ref().String()
	}
	return ""
}

func insertTokensIntoFocusedInput(screen values.Screen, tokens []string) values.Screen {
	joined := strings.Join(tokens, " ")
	if joined == "" {
		return screen
	}
	return screen.UpdateFocusedText(func(in values.TextInput) values.TextInput {
		val := []rune(in.Value())
		cur := min(max(0, in.Cursor()), len(val))
		prefix := ""
		if cur > 0 && val[cur-1] != ' ' && val[cur-1] != '\n' && val[cur-1] != '\t' {
			prefix = " "
		}
		suffix := " "
		if cur < len(val) && (val[cur] == ' ' || val[cur] == '\n' || val[cur] == '\t') {
			suffix = ""
		}
		return in.Insert(prefix + joined + suffix)
	})
}

// stepAttachClipboard attaches what the system clipboard holds: a copied file,
// an image, else its text as a record, a URL, a file or plain text.
func (p *Prototype) stepAttachClipboard(rs values.RunState, args values.Args) values.RunState {
	media := p.clipboard.Media()
	if media.File != "" || len(media.Image) > 0 {
		item, err := p.managedPasteAttachment(media, "")
		if err != nil {
			return rs.Fail(err)
		}
		return p.attach(rs, args, attachedFromClipboard, item)
	}
	value, err := p.register(registerClipboard)
	if err != nil {
		return rs.Fail(err)
	}
	if value.Empty() {
		return rs.Fail(fmt.Errorf("the clipboard is empty: copy something first"))
	}
	items := p.textItems(p.typed(value))
	for i, item := range items {
		if item.Kind != data.AttachmentText {
			continue
		}
		items[i], err = p.managedPasteAttachment(clipboard.Media{}, item.Text)
		if err != nil {
			return rs.Fail(err)
		}
	}
	return p.attach(rs, args, attachedFromClipboard, items...)
}

func (p *Prototype) textItems(value clipboard.Value) []data.AttachInput {
	var items []data.AttachInput
	for _, ref := range value.Refs() {
		items = append(items, p.refItem(ref))
	}
	if len(items) > 0 {
		return items
	}
	text := strings.TrimSpace(value.Text())
	if data.InferClipKind(text) == data.ClipKindURL {
		return []data.AttachInput{{Kind: data.AttachmentURL, Path: text}}
	}
	if path := p.typedPath(text); filepath.IsAbs(typedHome(text)) {
		if item, err := fileItem(path); err == nil {
			return []data.AttachInput{item}
		}
	}
	return []data.AttachInput{{Kind: data.AttachmentText, Text: value.Text()}}
}

// refItem attaches a record; a file record is attached as its file.
func (p *Prototype) refItem(ref values.Ref) data.AttachInput {
	rec, err := p.reader.Load(ref)
	if err != nil {
		return data.AttachInput{Ref: data.Record{Kind: ref.Kind, ID: ref.ID}.Ref()}
	}
	if ref.Kind == filesystem.Kind {
		if item, err := fileItem(rec.Ref().ID); err == nil {
			return item
		}
	}
	return data.AttachInput{Ref: data.Record{Kind: rec.Kind(), ID: rec.Ref().ID}.Ref(), Title: rec.HumanTitle()}
}

func fileItem(path string) (data.AttachInput, error) {
	info, err := os.Stat(path)
	if err != nil {
		return data.AttachInput{}, fmt.Errorf("attach: %w", err)
	}
	return fileItemFromInfo(path, info), nil
}

func fileItemFromInfo(path string, info os.FileInfo) data.AttachInput {
	if info.IsDir() {
		return data.AttachInput{Path: path, Mime: "inode/directory"}
	}
	return data.AttachInput{Path: path, Size: info.Size()}
}

// typedHome reads a path as people paste it: quoted, after an @, or from ~.
func typedHome(text string) string {
	text = strings.Trim(strings.TrimPrefix(strings.TrimSpace(text), "@"), `"'`)
	if rest, ok := strings.CutPrefix(text, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return text
}

func (p *Prototype) typedPath(text string) string {
	path := typedHome(text)
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(p.filesystem.CurrentDir(), path)
	}
	return path
}

// stepAttachFile attaches the file at path, or asks for one.
func (p *Prototype) stepAttachFile(rs values.RunState, args values.Args) values.RunState {
	if path := p.typedPath(args.String("path", "")); path != "" {
		item, err := fileItem(path)
		if err != nil {
			return rs.Fail(err)
		}
		return p.attach(rs, args, attachedFromPicker, item)
	}
	_, focusedRegion := rs.Screen().Top().Page().FocusedLeaf()
	_, inTextInput := focusedRegion.Input()
	targets, err := actionTargets(rs, args)
	if err != nil {
		if !inTextInput {
			return rs.Fail(err)
		}
		targets = pasteAttachmentTargets(rs.Screen())
	}
	targetLabel := "prompt"
	if len(targets) > 0 {
		targetLabel = p.namesOf(targets)
	}
	page, err := p.ui.Open(values.Route{View: attachPromptPage, Params: values.Map{
		"markdown": "## Attach a file to " + targetLabel + "\n\nType or paste its path. `~` is your home; a relative path starts at " + p.filesystem.CurrentDir() + ".",
	}})
	if err != nil {
		return rs.Fail(err)
	}
	input := values.NewTextInput(page.FocusID()+"/input", "File", "", "insert",
		func(state values.RunState, text string) values.RunState {
			state = state.WithScreen(state.Screen().Pop())
			if strings.TrimSpace(text) == "" {
				return state
			}
			invokeArgs := values.Args{
				"path": text, "source": args.String("source", attachedFromPicker), "tags": args.Strings("tags"), "title": args.String("title", ""),
			}
			if len(targets) > 0 {
				invokeArgs["ref"] = targets
			}
			return state.Invoke(values.Command{Verb: "attachment.fromFile", Args: invokeArgs})
		},
		func(state values.RunState) values.RunState { return state.WithScreen(state.Screen().Pop()) },
	)
	page = page.UpdateRegion(page.FocusID(), func(region values.Region) values.Region { return region.WithInput(input) })
	return rs.WithScreen(rs.Screen().Push(page))
}

// stepAttachCreate attaches what it is given: a record, a path or URL, or text.
func (p *Prototype) stepAttachCreate(rs values.RunState, args values.Args) values.RunState {
	source := attachedFromPicker
	if call := rs.CallContext(); call.PaneID != "" || call.AgentID != "" {
		source = attachedByAgent
	}
	if ref, ok := args.Ref("attach"); ok {
		return p.attach(rs, args, source, p.refItem(ref))
	}
	if path := strings.TrimSpace(args.String("path", "")); data.InferClipKind(path) == data.ClipKindURL {
		return p.attach(rs, args, source, data.AttachInput{Kind: data.AttachmentURL, Path: path})
	} else if path != "" {
		item, err := fileItem(p.typedPath(path))
		if err != nil {
			return rs.Fail(err)
		}
		return p.attach(rs, args, source, item)
	}
	return p.attach(rs, args, source, data.AttachInput{Kind: data.AttachmentText, Text: args.String("text", "")})
}

func (p *Prototype) stepAttachmentList(rs values.RunState, args values.Args) values.RunState {
	targets, err := actionTargets(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	return p.stepRoutePush(rs, values.Args{"view": args.String("page", attachmentsPage), "ref": targets[0]})
}

// stepAttachmentOpen shows an attachment as what it is: a file or URL in its
// handler, a record on its page, text on the attachment's own page.
func (p *Prototype) stepAttachmentOpen(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.attachmentArg(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	if rs.Screen().Top().Z() > 0 {
		rs = rs.WithScreen(rs.Screen().Pop())
	}
	if path := rec.Field("path").DisplayText(); path != "" {
		return p.stepHandleFile(rs, values.Args{"uri": path})
	}
	target := rec.Ref()
	if ref, ok := rec.Field("ref").AsRef(); ok {
		target = ref
	}
	return rs.Invoke(values.Command{Verb: "route.open", Args: values.Args{"ref": target}})
}

// attachmentArg is the attachment an action names: the attachment argument,
// the focused one, else the newest on the focused record.
func (p *Prototype) attachmentArg(rs values.RunState, args values.Args) (values.Record, error) {
	if args["attachment"] != nil {
		return p.readStepRecord(args, "attachment")
	}
	subject, _ := rs.Value("$subject")
	if rec, ok := subject.(values.Record); ok && rec.Kind() == data.KindAttachment {
		return rec, nil
	}
	targets, err := actionTargets(rs, args)
	if err != nil {
		return values.Record{}, err
	}
	rows, err := p.reader.Related(targets[0], data.RelAttached)
	if err != nil {
		return values.Record{}, err
	}
	if len(rows) == 0 {
		return values.Record{}, fmt.Errorf("%s has no attachments", p.namesOf(targets))
	}
	return rows[len(rows)-1], nil
}

// stepAttachmentRemove takes an attachment off a record. The attachment stays,
// since others may use it; archive archives it as well.
func (p *Prototype) stepAttachmentRemove(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.attachmentArg(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	holders, err := p.attachmentHolders(rs, args, rec)
	if err != nil {
		return rs.Fail(err)
	}
	actor := ownerOrAgent(rs, args)
	for _, from := range holders {
		if _, err := p.records.UnrelateEdge(from, data.RelAttached, rec.Ref(), actor); err != nil {
			return rs.Fail(err)
		}
	}
	said := "Removed "
	if args.Bool("archive", false) {
		if _, err := rec.Archive(); err != nil {
			return rs.Fail(err)
		}
		said = "Archived "
	}
	return p.refreshed(rs, said+rec.HumanTitle())
}

// attachmentHolders is the records to take rec off: the ones asked for, else
// every record it is attached to when the attachment itself is focused.
func (p *Prototype) attachmentHolders(rs values.RunState, args values.Args, rec values.Record) ([]values.Ref, error) {
	targets, err := actionTargets(rs, args)
	if err != nil || len(targets) != 1 || targets[0] != rec.Ref() {
		return targets, err
	}
	rows, err := p.reader.Related(rec.Ref(), data.RelAttached)
	if err != nil {
		return nil, err
	}
	holders := make([]values.Ref, len(rows))
	for i, row := range rows {
		holders[i] = row.Ref()
	}
	return holders, nil
}
