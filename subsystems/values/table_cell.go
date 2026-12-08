package values

const (
	TableFocusCell   = "cell"
	TableFocusRow    = "row"
	TableFocusColumn = "column"

	EffectClipboardCopy = "clipboard.copy"
)

// TableNavigationEnabled identifies browse tables that act on their records.
func (r Region) TableNavigationEnabled() bool {
	return r.ViewKey() == "table" && r.NounKind() == "list" &&
		r.LocalMode() == "browse" && r.source.From != SourceItems && r.onSelect == nil && r.onCommit == nil
}

func (r Region) TableFocusMode() string {
	mode := TableFocusCell
	if r.settings != nil {
		mode = r.settings.String("table.focusMode", mode)
	}
	if override := r.nav.TableFocusMode(); override != "" {
		mode = override
	}
	if mode == TableFocusRow || mode == TableFocusColumn {
		return mode
	}
	return TableFocusCell
}

func (r Region) tableCapabilities() []Capability {
	caps := []Capability{
		{Name: "table.cycleFocusMode", Hint: "cycle table focus mode", Owner: r.Ref(), Apply: r.cycleTableFocusMode},
	}
	rec, hasRecord := r.Selected()
	mode := r.TableFocusMode()
	if mode == TableFocusRow && hasRecord {
		caps = append(caps, Capability{Name: "list.accept", Hint: "open record", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return rs.Invoke(Command{Verb: "route.open", Args: Args{"ref": rec.Ref()}})
		}})
	}
	columns := r.nav.VisibleColumns(r.QueryColumns())
	if len(columns) == 0 {
		return caps
	}
	caps = append(caps,
		r.collectionCapability("table.prevColumn", "move table left", func(cur Region, _ Args) Region { return cur.moveColumn(-1) }),
		r.collectionCapability("table.nextColumn", "move table right", func(cur Region, _ Args) Region { return cur.moveColumn(1) }),
	)
	if mode == TableFocusColumn {
		return append(caps, Capability{Name: "table.interactCell", Hint: "cycle column sort", Owner: r.Ref(), Apply: r.cycleColumnSort})
	}
	if mode != TableFocusCell || !hasRecord {
		return caps
	}
	field := rec.Field(columns[min(r.nav.FocusedColumn(), len(columns)-1)])
	edit := func(rs RunState, args Args) RunState { return r.editTableCell(rs, rec, field, args) }
	caps = append(caps,
		Capability{Name: "table.interactCell", Hint: "interact with cell", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
			if field.Kind == FieldRef {
				if ref, ok := field.AsRef(); ok {
					return rs.Invoke(Command{Verb: "route.open", Args: Args{"ref": ref}})
				}
			}
			return edit(rs, args)
		}},
		Capability{Name: "table.editCell", Hint: "edit cell", Owner: r.Ref(), Apply: edit},
		Capability{Name: "table.copyCell", Hint: "copy cell value", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState {
			return rs.WithEffect(Effect{Kind: EffectClipboardCopy, Payload: Map{"text": field.DisplayText()}}).
				WithScreen(rs.Screen().Notify(Toast{Message: "Copied " + field.DisplayLabel(), Tone: "info"}))
		}},
	)
	if field.IsToggle() || field.IsChoice() {
		caps = append(caps,
			Capability{Name: "table.toggleCell", Hint: "toggle or choose cell value", Owner: r.Ref(), Apply: edit},
			Capability{Name: "table.cycleCell", Hint: "cycle cell value", Owner: r.Ref(), Apply: func(rs RunState, args Args) RunState {
				if next, ok := rec.nextPropertyValue(field, args); ok {
					return r.saveField(rs, rec, field.Name, next, false)
				}
				return rs
			}},
		)
	}
	return caps
}

func (r Region) editTableCell(rs RunState, rec Record, field Field, args Args) RunState {
	picker := args.String("picker", "ref_picker")
	if field.Kind == FieldRef {
		return r.pickReference(rs, rec, field, picker)
	}
	return r.editField(rs, rec, field, Args{
		"choicePicker": args.String("choicePicker", "modal.picker"),
		"multiPicker":  args.String("multiPicker", "multi_picker"),
	})
}

func (r Region) cycleTableFocusMode(rs RunState, _ Args) RunState {
	next := TableFocusCell
	switch r.TableFocusMode() {
	case TableFocusCell:
		next = TableFocusRow
	case TableFocusRow:
		next = TableFocusColumn
	}
	screen := rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region {
		if next == TableFocusColumn {
			columns := len(cur.nav.VisibleColumns(cur.QueryColumns()))
			cur.nav = cur.nav.MoveColumn(max(0, cur.nav.ColOffset()-cur.nav.FocusedColumn()), columns)
		}
		cur.nav = cur.nav.WithTableFocusMode(next)
		return cur
	})
	return rs.WithScreen(screen.Notify(Toast{Message: "Table mode: " + next, Tone: "info"}))
}
