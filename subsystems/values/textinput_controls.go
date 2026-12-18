package values

// Capabilities exposes the buffer's atomic operations. Binding data selects
// which operations are invoked in each local mode.
func (t TextInput) Capabilities() []Capability {
	if t.inheritKeyMode {
		return nil
	}
	caps := append(t.editingCapabilities(),
		t.textCapability("text.captureKey", "capture key", func(cur TextInput, args Args) TextInput { return cur.captureKey(args.String("key", "")) }),
		t.textCapability("text.insert", "type", func(cur TextInput, args Args) TextInput { return cur.Insert(args.String("text", "")) }),
		t.editCapability("text.historyPrev", "previous history", TextInput.HistoryPrev),
		t.editCapability("text.historyNext", "next history", TextInput.HistoryNext),
		t.editCapability("text.enterNormal", "normal mode", TextInput.EnterNormal),
		t.editCapability("text.enterInsert", "insert mode", TextInput.EnterInsert),
		t.editCapability("text.append", "append", TextInput.Append),
		t.editCapability("text.insertStart", "insert at start", TextInput.InsertStart),
		t.editCapability("text.appendEnd", "append at end", TextInput.AppendEnd),
		t.editCapability("text.changeToEnd", "change to end", TextInput.ChangeToEnd),
		t.textCapability("text.findChar", "find character", func(cur TextInput, args Args) TextInput {
			chars := []rune(args.String("char", ""))
			if len(chars) != 1 {
				return cur
			}
			return cur.Find(FindChar{Char: chars[0], Forward: args.Bool("forward", true), Till: args.Bool("till", false)})
		}),
		t.editCapability("text.repeatFind", "repeat find", func(cur TextInput) TextInput { return cur.RepeatFind(false) }),
		t.editCapability("text.repeatFindReverse", "reverse find", func(cur TextInput) TextInput { return cur.RepeatFind(true) }),
		Capability{Name: "text.submit", Hint: "accept", Owner: t.Ref(), Apply: t.submit},
		Capability{Name: "text.cancel", Hint: "cancel", Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState { return t.Cancel(rs) }},
	)
	if t.saveOnEscape {
		caps = append(caps, Capability{Name: "text.commit", Hint: "save and exit", Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState { return t.Submit(rs) }})
	}
	if t.onAdjust != nil {
		caps = append(caps, Capability{Name: "text.adjust", Hint: "adjust placement", Owner: t.Ref(), Apply: t.onAdjust})
	}
	if t.IsCollectionQuery() {
		caps = append(caps,
			t.queryMotionCapability("list.down", "down", DirDown),
			t.queryMotionCapability("list.up", "up", DirUp),
			Capability{Name: "text.submitAccept", Hint: "apply filter and select", Owner: t.Ref(), Apply: t.submitAndAccept},
			t.queryCapability("text.cycleFilterMode", "cycle match mode", Region.cycleFilterMode),
			t.queryCapability("text.toggleSearchMode", "toggle filter and search", Region.toggleSearchMode),
		)
	}
	if t.onChange.Verb != "" {
		caps = append(caps, Capability{Name: textChangedVerb, Hint: "apply edit", Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return rs.WithValue("input", t.Value()).Invoke(t.onChange)
		}})
	}
	return append(caps, t.completionCapabilities()...)
}

// editingCapabilities provides cursor and buffer edits to any editor placement.
func (t TextInput) editingCapabilities() []Capability {
	caps := []Capability{
		t.editCapability("text.clear", "clear", TextInput.Clear),
		t.editCapability("text.lineStart", "line start", TextInput.LineStart),
		t.editCapability("text.lineEnd", "line end", TextInput.LineEnd),
		t.editCapability("text.lineUp", "line up", TextInput.LineUp),
		t.editCapability("text.lineDown", "line down", TextInput.LineDown),
		t.editCapability("text.docTop", "document top", TextInput.DocTop),
		t.editCapability("text.docBottom", "document bottom", TextInput.DocBottom),
		t.editCapability("text.firstNonBlank", "first nonblank", TextInput.FirstNonBlank),
		t.editCapability("text.charBack", "previous character", TextInput.CharBack),
		t.editCapability("text.charForward", "next character", TextInput.CharForward),
		t.editCapability("text.wordBack", "previous word", TextInput.WordBack),
		t.editCapability("text.wordForward", "next word", TextInput.WordForward),
		t.editCapability("text.wordEnd", "word end", TextInput.WordEnd),
		t.editCapability("text.deleteForward", "delete character", TextInput.DeleteForward),
		t.editCapability("text.killWordBack", "kill previous word", TextInput.KillWordBack),
		t.editCapability("text.killWordForward", "kill next word", TextInput.KillWordForward),
		t.editCapability("text.killToStart", "kill to start", TextInput.KillToStart),
		t.editCapability("text.killToEnd", "kill to end", TextInput.KillToEnd),
		t.editCapability("text.yank", "yank", TextInput.Yank),
		t.editCapability("text.transpose", "transpose", TextInput.Transpose),
		t.editCapability("text.undo", "undo", TextInput.Undo),
		{Name: "text.backspace", Hint: "backspace", Owner: t.Ref(), Apply: func(rs RunState, args Args) RunState {
			if t.IsCollectionQuery() && t.Value() == "" {
				return t.Cancel(rs)
			}
			return t.editCapability("text.backspace", "backspace", TextInput.Backspace).Apply(rs, args)
		}},
	}
	if t.AllowsMultiline() {
		caps = append(caps, t.editCapability("text.linebreak", "insert line break", func(cur TextInput) TextInput { return cur.Insert("\n") }))
	}
	return caps
}

func (t TextInput) scopedEditingCapabilities(owner Ref) []Capability {
	caps := t.editingCapabilities()
	for i := range caps {
		caps[i].Owner = owner
	}
	return caps
}

func (t TextInput) editCapability(name, hint string, update func(TextInput) TextInput) Capability {
	return t.textCapability(name, hint, func(cur TextInput, _ Args) TextInput { return update(cur) })
}

func (t TextInput) textCapability(name, hint string, update func(TextInput, Args) TextInput) Capability {
	return Capability{Name: name, Hint: hint, Owner: t.Ref(), Apply: func(rs RunState, args Args) RunState {
		value := t.Value()
		screen, fx := rs.Screen().editText(func(cur TextInput) TextInput {
			next := update(cur, args)
			if next.Value() != cur.Value() || next.Cursor() != cur.Cursor() || next.Mode() != cur.Mode() {
				next = next.refreshCompletions()
			}
			value = next.Value()
			return next
		})
		if fx.Kind != "" {
			rs = rs.WithEffect(fx)
		}
		rs = rs.WithScreen(screen).WithValue("text", value)
		if value != t.Value() && fx.Kind == "" && t.onChange.Verb != "" {
			return rs.WithValue("input", value).Invoke(t.onChange)
		}
		return rs
	}}
}

func (t TextInput) queryCapability(name, hint string, update func(Region) Region) Capability {
	return Capability{Name: name, Hint: hint, Owner: t.Ref(), Apply: func(rs RunState, _ Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(update))
	}}
}

func (t TextInput) queryMotionCapability(name, hint string, dir Dir) Capability {
	return Capability{Name: name, Hint: hint, Owner: t.Ref(), Apply: func(rs RunState, args Args) RunState {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		return region.motionCapability(name, hint, dir, UnitItem).Apply(rs, args)
	}}
}

func (t TextInput) submitAndAccept(rs RunState, _ Args) RunState {
	rs = t.Submit(rs)
	if rs.Err() != nil {
		return rs
	}
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if region.onCommit != nil {
		return rs.Invoke(Command{Verb: "list.commitSelection"})
	}
	if region.onSelect != nil {
		return rs.Invoke(Command{Verb: "list.accept"})
	}
	if rec, ok := region.Selected(); ok {
		switch region.itemMode {
		case "open-page":
			return rs.Invoke(Command{Verb: "page.openEntry"})
		case "choose-command", "invoke-command":
			return rs.Invoke(Command{Verb: "ui.commands.choose"})
		default:
			return rs.Invoke(Command{Verb: "route.open", Args: Args{"ref": rec.Ref()}})
		}
	}
	return rs
}
