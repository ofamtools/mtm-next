package subsystems

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/clipboard"
	"ofam.dev/mtm-next/subsystems/values"
)

// WithClipboardHost names the system clipboard that yanks are mirrored onto
// and pastes can read. Without one, yanks stay in the session's registers.
func WithClipboardHost(host clipboard.Host) PrototypeOption {
	return func(opts *prototypeOptions) { opts.clipboard = host }
}

func (p *Prototype) registerClipboardSteps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["yank.formats"] = p.stepYankFormats
	steps["yank.copy"] = p.stepYankCopy
	steps["clipboard.read"] = p.stepClipboardRead
	steps["clipboard.push"] = p.stepClipboardPush
	steps["clipboard.copy"] = p.stepClipboardCopy
	steps["paste.plan"] = p.stepPastePlan
	steps["paste.outline"] = p.stepPasteOutline
	steps["paste.sources"] = p.stepPasteSources
	steps["record.relateMany"] = p.stepRecordRelateMany
	steps["record.appendText"] = p.stepRecordAppendText
	steps["ui.run"] = p.stepUIRun
}

// yankSubjects is the checked rows of the focused list, else the subject.
func (p *Prototype) yankSubjects(rs values.RunState, args values.Args) ([]values.Record, error) {
	var refs []values.Ref
	if args["record"] == nil {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		refs = region.Nav().CheckedRefs()
	}
	if len(refs) == 0 {
		subject := args["record"]
		if subject == nil {
			subject, _ = rs.Value("$subject")
		}
		rec, err := p.readStepRecord(values.Args{"record": subject}, "record")
		if err != nil {
			return nil, fmt.Errorf("nothing here to yank")
		}
		return []values.Record{rec}, nil
	}
	recs := make([]values.Record, 0, len(refs))
	for _, ref := range refs {
		rec, err := p.reader.Load(ref)
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

func (p *Prototype) stepYankFormats(rs values.RunState, args values.Args) values.RunState {
	recs, err := p.yankSubjects(rs, args)
	if err != nil {
		return rs.Fail(err)
	}
	byKind := map[string][]string{}
	if rules, ok := argumentMap(args["primaryByKind"]); ok {
		for kind := range rules {
			byKind[kind] = values.Args(rules).Strings(kind)
		}
	}
	preferred := args.String("format", "")
	if preferred == "" {
		preferred = p.settings.String("yank.defaultFormat", clipboard.FormatRef)
	}
	formats := clipboard.Formats(recs, clipboard.PrimaryRule{Fields: args.Strings("primary"), ByKind: byKind}, preferred)
	rows := make([]values.Record, len(formats))
	for i, format := range formats {
		rows[i] = format.Row()
	}
	return rs.WithValue("", rows)
}

// yankArgs reads the value to yank: a picker row in format, or text, refs,
// valueKind and field on their own.
func yankArgs(rs values.RunState, args values.Args) clipboard.Value {
	from := args
	if row, ok := args["format"].(values.Record); ok {
		from = values.Args(row.Raw())
	}
	return clipboard.NewValue(clipboard.ValueSpec{
		Text: from.String("text", ""), Kind: from.String("valueKind", ""), Field: from.String("format", from.String("field", "")),
		Refs: refList(from["refs"]), Cut: args.Bool("cut", false), Origin: rs.Screen().Top().Page().Title(),
	})
}

func (p *Prototype) stepYankCopy(rs values.RunState, args values.Args) values.RunState {
	value := yankArgs(rs, args)
	if value.Empty() {
		return rs.Fail(fmt.Errorf("nothing here to yank"))
	}
	if err := p.yankRegister(value); err != nil {
		return rs.Fail(err)
	}
	if name := args.String("reg", ""); name != "" && name != registerUnnamed && name != registerYank {
		if err := p.setRegister(name, value); err != nil {
			return rs.Fail(err)
		}
	}
	done := "Yanked"
	if value.Cut() {
		done = "Cut"
	}
	message, tone := p.copyToSystem(value)
	if args.Bool("share", false) {
		if _, err := p.pushClip(rs, value); err != nil {
			return rs.Fail(err)
		}
		message += " · shared"
	}
	what := value.Field()
	if what != "" {
		what = " " + what
	}
	return notify(rs, fmt.Sprintf("%s%s: %s%s", done, what, clipboard.Preview(value.Text(), 48), message), tone)
}

// copyToSystem mirrors value onto the system clipboard and says so only when
// that did not happen: the value is in the registers either way.
func (p *Prototype) copyToSystem(value clipboard.Value) (note, tone string) {
	if !p.settings.Bool("yank.systemClipboard", true) {
		return " · register only", "info"
	}
	copied, err := p.clipboard.Copy(value)
	if copied && err == nil {
		err = p.setRegister(registerClipboard, value.Copied())
	}
	switch {
	case err != nil:
		return " · register only: " + err.Error(), "warning"
	case !copied:
		return " · register only", "info"
	}
	return "", "success"
}

func notify(rs values.RunState, message, tone string) values.RunState {
	return rs.WithScreen(rs.Screen().Notify(values.Toast{Message: message, Tone: tone}))
}

// clipKindOf names what a value is on the shared clipboard.
func clipKindOf(value clipboard.Value) string {
	if value.NamesRefs() {
		return data.ClipKindRef
	}
	if value.Kind() == data.ClipKindCode || value.Kind() == data.ClipKindPath {
		return value.Kind()
	}
	return data.InferClipKind(value.Text())
}

// pushClip puts value on the shared clipboard as the owner, once: pushing what
// the newest clip already holds adds nothing.
func (p *Prototype) pushClip(rs values.RunState, value clipboard.Value) (bool, error) {
	newest, err := p.reader.Query(values.QuerySpec{Kind: data.KindClip, SortBy: "createdAt", Desc: true, Limit: 1})
	if err != nil {
		return false, err
	}
	if clip, ok := newest.First(); ok && clip.Field("content").DisplayText() == value.Text() {
		return false, nil
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	pane := callPaneID(rs, values.Args{"pane": region.PaneID()}, "pane")
	_, err = p.records.PutClip(data.ClipInput{
		Content: value.Text(), Kind: clipKindOf(value), AuthorKind: data.ClipAuthorOwner,
	}, pane, callTaskID(rs, nil), callActorID(rs, values.Args{"by": "user"}))
	return err == nil, err
}

// stepClipboardPush shares text, else the unnamed register, else the system
// clipboard.
func (p *Prototype) stepClipboardPush(rs values.RunState, args values.Args) values.RunState {
	value := clipboard.NewValue(clipboard.ValueSpec{Text: args.String("text", "")})
	for _, name := range []string{registerUnnamed, registerClipboard} {
		if strings.TrimSpace(value.Text()) != "" {
			break
		}
		var err error
		if value, err = p.register(name); err != nil {
			return rs.Fail(err)
		}
	}
	if strings.TrimSpace(value.Text()) == "" {
		return rs.Fail(fmt.Errorf("nothing to share: yank something first"))
	}
	added, err := p.pushClip(rs, value)
	if err != nil {
		return rs.Fail(err)
	}
	if !added {
		return notify(rs, "Already the newest shared clip", "info")
	}
	return notify(rs, "Shared: "+clipboard.Preview(value.Text(), 48), "success")
}

// stepClipboardCopy yanks a shared clip and stamps when it was copied.
func (p *Prototype) stepClipboardCopy(rs values.RunState, args values.Args) values.RunState {
	rec, err := p.readStepRecord(args, "clip")
	if err != nil {
		return rs.Fail(err)
	}
	value := p.clipValue(rec)
	if err := p.yankRegister(value); err != nil {
		return rs.Fail(err)
	}
	note, tone := p.copyToSystem(value)
	if _, err := rec.Patch(values.Map{"copiedAt": time.Now().UTC().Format(data.TimeFormat)}); err != nil {
		return rs.Fail(err)
	}
	return notify(rs, "Copied clip: "+rec.HumanTitle()+note, tone)
}

func (p *Prototype) clipValue(rec values.Record) clipboard.Value {
	return p.typed(clipboard.NewValue(clipboard.ValueSpec{
		Text: rec.Field("content").DisplayText(), Kind: rec.Field("clipKind").DisplayText(), Origin: rec.Ref().String(),
	}))
}
