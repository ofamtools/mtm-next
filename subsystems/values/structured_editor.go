package values

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// StructuredEntry describes one key-value pair in an object or one item in a list.
type StructuredEntry struct {
	Key     string
	Index   int
	Value   any
	Kind    FieldKind
	Display string
	Tone    string
	Nested  bool
}

// StructuredEditorState is the pure value object backing object_editor and list_editor.
type StructuredEditorState struct {
	FieldName string
	Label     string
	IsList    bool
	Object    Map
	List      []any
	Cursor    int
}

// NormalizeObjectValue returns a deep-cloned Map for raw, defaulting nil to an empty map.
func NormalizeObjectValue(raw any) Map {
	switch v := raw.(type) {
	case Map:
		return CopyJSONMap(v)
	case Args:
		return CopyJSONMap(Map(v))
	default:
		return Map{}
	}
}

// NormalizeListValue returns a deep-cloned []any slice for raw.
func NormalizeListValue(raw any) []any {
	switch v := raw.(type) {
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = copyJSONValue(item)
		}
		return out
	case []string:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	default:
		return []any{}
	}
}

// ObjectEntries projects a Map into deterministically sorted StructuredEntries.
func ObjectEntries(raw Map) []StructuredEntry {
	if len(raw) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(raw))
	entries := make([]StructuredEntry, 0, len(keys))
	for i, key := range keys {
		entry := classifyStructuredValue(raw[key])
		entry.Key = key
		entry.Index = i
		entries = append(entries, entry)
	}
	return entries
}

// ListEntries projects a slice into ordered StructuredEntries.
func ListEntries(raw []any) []StructuredEntry {
	if len(raw) == 0 {
		return nil
	}
	entries := make([]StructuredEntry, 0, len(raw))
	for i, item := range raw {
		entry := classifyStructuredValue(item)
		entry.Key = fmt.Sprintf("[%d]", i)
		entry.Index = i
		entries = append(entries, entry)
	}
	return entries
}

func classifyStructuredValue(val any) StructuredEntry {
	switch v := val.(type) {
	case bool:
		tone := "muted"
		if v {
			tone = "success"
		}
		return StructuredEntry{Value: v, Kind: FieldBool, Display: strconv.FormatBool(v), Tone: tone}
	case Map:
		return StructuredEntry{Value: CopyJSONMap(v), Kind: FieldObject, Display: formatObjectSummary(len(v)), Tone: "info", Nested: true}
	case Args:
		return StructuredEntry{Value: CopyJSONMap(Map(v)), Kind: FieldObject, Display: formatObjectSummary(len(v)), Tone: "info", Nested: true}
	case []any:
		return StructuredEntry{Value: NormalizeListValue(v), Kind: FieldList, Display: formatListSummary(len(v)), Tone: "accent", Nested: true}
	case []string:
		return StructuredEntry{Value: NormalizeListValue(v), Kind: FieldList, Display: formatListSummary(len(v)), Tone: "accent", Nested: true}
	case int, int64, float64:
		return StructuredEntry{Value: v, Kind: FieldNumber, Display: fmt.Sprint(v), Tone: "text"}
	case Ref:
		return StructuredEntry{Value: v, Kind: FieldRef, Display: v.String(), Tone: "accent"}
	case nil:
		return StructuredEntry{Value: nil, Kind: FieldText, Display: "null", Tone: "muted"}
	case string:
		tone := "text"
		if v == "" {
			tone = "muted"
		}
		return StructuredEntry{Value: v, Kind: FieldText, Display: v, Tone: tone}
	default:
		return StructuredEntry{Value: v, Kind: FieldText, Display: fmt.Sprint(v), Tone: "text"}
	}
}

func formatObjectSummary(n int) string {
	switch n {
	case 0:
		return "{empty}"
	case 1:
		return "{1 key}"
	default:
		return fmt.Sprintf("{%d keys}", n)
	}
}

func formatListSummary(n int) string {
	switch n {
	case 0:
		return "[empty]"
	case 1:
		return "[1 item]"
	default:
		return fmt.Sprintf("[%d items]", n)
	}
}

// NewObjectEditorState constructs a StructuredEditorState for a map value.
func NewObjectEditorState(fieldName, label string, raw Map) StructuredEditorState {
	if label == "" {
		label = HumanizeLabel(fieldName)
	}
	return StructuredEditorState{
		FieldName: fieldName,
		Label:     label,
		IsList:    false,
		Object:    NormalizeObjectValue(raw),
	}
}

// NewListEditorState constructs a StructuredEditorState for a slice value.
func NewListEditorState(fieldName, label string, raw []any) StructuredEditorState {
	if label == "" {
		label = HumanizeLabel(fieldName)
	}
	return StructuredEditorState{
		FieldName: fieldName,
		Label:     label,
		IsList:    true,
		List:      NormalizeListValue(raw),
	}
}

// StructuredEditorStateFromRecord reconstructs editor state from its synthetic record.
func StructuredEditorStateFromRecord(rec Record, cursor int) StructuredEditorState {
	raw := rec.Raw()
	fieldName := Args(raw).String("field", rec.Ref().ID)
	label := Args(raw).String("label", HumanizeLabel(fieldName))
	isList := Args(raw).Bool("isList", false)
	var state StructuredEditorState
	if isList {
		state = NewListEditorState(fieldName, label, NormalizeListValue(raw["value"]))
	} else {
		state = NewObjectEditorState(fieldName, label, NormalizeObjectValue(raw["value"]))
	}
	state.Cursor = state.clampCursor(cursor)
	return state
}

// ToRecord encodes the editor state as a standard Record for the universal ViewNode pipeline.
func (s StructuredEditorState) ToRecord(ref Ref) Record {
	kind := "object"
	if s.IsList {
		kind = "list"
	}
	props := Map{
		"title":  s.Label,
		"field":  s.FieldName,
		"label":  s.Label,
		"kind":   kind,
		"isList": s.IsList,
		"value":  s.Value(),
	}
	return NewRecord(ref, Schema{Kind: ref.Kind, Title: s.Label}, props, nil, nil)
}

// Entries returns all current entries in deterministic order.
func (s StructuredEditorState) Entries() []StructuredEntry {
	if s.IsList {
		return ListEntries(s.List)
	}
	return ObjectEntries(s.Object)
}

// Selected returns the currently focused entry.
func (s StructuredEditorState) Selected() (StructuredEntry, bool) {
	entries := s.Entries()
	if len(entries) == 0 {
		return StructuredEntry{}, false
	}
	idx := s.clampCursor(s.Cursor)
	return entries[idx], true
}

func (s StructuredEditorState) clampCursor(cursor int) int {
	n := len(s.Entries())
	if n == 0 {
		return 0
	}
	if cursor < 0 {
		return 0
	}
	if cursor >= n {
		return n - 1
	}
	return cursor
}

// Move shifts the cursor by delta, wrapping around the entry list.
func (s StructuredEditorState) Move(delta int) StructuredEditorState {
	n := len(s.Entries())
	if n == 0 {
		s.Cursor = 0
		return s
	}
	s.Cursor = (s.clampCursor(s.Cursor) + n + (delta % n)) % n
	return s
}

// AddEntry inserts a new key-value pair (object) or appends an item (list).
func (s StructuredEditorState) AddEntry(key string, value any) (StructuredEditorState, error) {
	if s.IsList {
		next := NormalizeListValue(s.List)
		next = append(next, copyJSONValue(value))
		s.List = next
		s.Cursor = len(next) - 1
		return s, nil
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return s, fmt.Errorf("key cannot be empty")
	}
	next := NormalizeObjectValue(s.Object)
	next[key] = copyJSONValue(value)
	s.Object = next
	s.Cursor = s.indexOfKey(key)
	return s, nil
}

// EditEntry updates the currently selected entry's value.
func (s StructuredEditorState) EditEntry(value any) (StructuredEditorState, error) {
	entry, ok := s.Selected()
	if !ok {
		return s, fmt.Errorf("no entry selected")
	}
	if s.IsList {
		next := NormalizeListValue(s.List)
		next[entry.Index] = copyJSONValue(value)
		s.List = next
		s.Cursor = entry.Index
		return s, nil
	}
	next := NormalizeObjectValue(s.Object)
	next[entry.Key] = copyJSONValue(value)
	s.Object = next
	s.Cursor = s.indexOfKey(entry.Key)
	return s, nil
}

// ToggleSelected flips a boolean entry in place.
func (s StructuredEditorState) ToggleSelected() (StructuredEditorState, bool) {
	entry, ok := s.Selected()
	if !ok || entry.Kind != FieldBool {
		return s, false
	}
	cur, _ := entry.Value.(bool)
	next, err := s.EditEntry(!cur)
	return next, err == nil
}

// DeleteSelected removes the currently selected entry.
func (s StructuredEditorState) DeleteSelected() (StructuredEditorState, bool) {
	entry, ok := s.Selected()
	if !ok {
		return s, false
	}
	if s.IsList {
		next := NormalizeListValue(s.List)
		next = append(next[:entry.Index], next[entry.Index+1:]...)
		s.List = next
		s.Cursor = s.clampCursor(entry.Index)
		return s, true
	}
	next := NormalizeObjectValue(s.Object)
	delete(next, entry.Key)
	s.Object = next
	s.Cursor = s.clampCursor(entry.Index)
	return s, true
}

// RenameKey renames the currently selected object key.
func (s StructuredEditorState) RenameKey(newKey string) (StructuredEditorState, error) {
	if s.IsList {
		return s, fmt.Errorf("cannot rename a list item")
	}
	entry, ok := s.Selected()
	if !ok {
		return s, fmt.Errorf("no entry selected")
	}
	newKey = strings.TrimSpace(newKey)
	if newKey == "" {
		return s, fmt.Errorf("key cannot be empty")
	}
	if newKey == entry.Key {
		return s, nil
	}
	next := NormalizeObjectValue(s.Object)
	if _, exists := next[newKey]; exists {
		return s, fmt.Errorf("key %q already exists", newKey)
	}
	next[newKey] = next[entry.Key]
	delete(next, entry.Key)
	s.Object = next
	s.Cursor = s.indexOfKey(newKey)
	return s, nil
}

// MoveItem swaps the selected list item by delta (-1 up, +1 down).
func (s StructuredEditorState) MoveItem(delta int) (StructuredEditorState, bool) {
	if !s.IsList || len(s.List) < 2 {
		return s, false
	}
	idx := s.clampCursor(s.Cursor)
	target := idx + delta
	if target < 0 || target >= len(s.List) {
		return s, false
	}
	next := NormalizeListValue(s.List)
	next[idx], next[target] = next[target], next[idx]
	s.List = next
	s.Cursor = target
	return s, true
}

// Value returns a cloned Map or []any ready for rec.Set(field, value).
func (s StructuredEditorState) Value() any {
	if s.IsList {
		return NormalizeListValue(s.List)
	}
	return NormalizeObjectValue(s.Object)
}

// RawJSON encodes the current object or list as JSON for the J escape hatch.
func (s StructuredEditorState) RawJSON() string {
	encoded, err := json.Marshal(s.Value())
	if err != nil {
		if s.IsList {
			return "[]"
		}
		return "{}"
	}
	return string(encoded)
}

// ApplyRawJSON parses a JSON object (or array for lists) and replaces the state.
func (s StructuredEditorState) ApplyRawJSON(text string) (StructuredEditorState, error) {
	trimmed := strings.TrimSpace(text)
	if s.IsList {
		if trimmed == "" {
			s.List = []any{}
			s.Cursor = 0
			return s, nil
		}
		var parsed []any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return s, fmt.Errorf("expected a JSON array: %w", err)
		}
		if parsed == nil {
			parsed = []any{}
		}
		s.List = NormalizeListValue(parsed)
		s.Cursor = s.clampCursor(s.Cursor)
		return s, nil
	}
	if trimmed == "" {
		s.Object = Map{}
		s.Cursor = 0
		return s, nil
	}
	var parsed Map
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil || parsed == nil {
		return s, fmt.Errorf("expected a JSON object")
	}
	s.Object = NormalizeObjectValue(parsed)
	s.Cursor = s.clampCursor(s.Cursor)
	return s, nil
}

func (s StructuredEditorState) indexOfKey(key string) int {
	for i, entry := range s.Entries() {
		if entry.Key == key {
			return i
		}
	}
	return 0
}

// parseStructuredScalar interprets text entered in a structured editor scalar prompt.
func parseStructuredScalar(text string) any {
	trimmed := strings.TrimSpace(text)
	switch trimmed {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			return copyJSONValue(parsed)
		}
	}
	if len(trimmed) >= 2 && strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		var unquoted string
		if err := json.Unmarshal([]byte(trimmed), &unquoted); err == nil {
			return unquoted
		}
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && strings.ContainsAny(trimmed, ".eE") {
		return f
	}
	return text
}

// WithFormField sets the active field index on a form or structured editor Region.
func (r Region) WithFormField(index int) Region {
	if index < 0 {
		index = 0
	}
	r.formField = index
	return r
}

// WithCommit sets the commit/secondary action callback on a Region.
func (r Region) WithCommit(fn func(RunState, []Record, string) RunState) Region {
	r.onCommit = fn
	return r
}

func (r Region) editStructuredObject(rs RunState, rec Record, field Field, view string, args Args) RunState {
	state := NewObjectEditorState(field.Name, field.DisplayLabel(), NormalizeObjectValue(field.Value))
	editorRef := Ref{Kind: "structured.editor", ID: rec.Ref().String() + "/" + field.Name}
	return r.openStructuredEditor(rs, view, editorRef, state, func(next RunState, updated any) RunState {
		return r.saveField(next, rec, field.Name, updated, false)
	})
}

func (r Region) editStructuredList(rs RunState, rec Record, field Field, view string, args Args) RunState {
	state := NewListEditorState(field.Name, field.DisplayLabel(), NormalizeListValue(field.Value))
	editorRef := Ref{Kind: "structured.editor", ID: rec.Ref().String() + "/" + field.Name}
	return r.openStructuredEditor(rs, view, editorRef, state, func(next RunState, updated any) RunState {
		return r.saveField(next, rec, field.Name, updated, false)
	})
}

func (r Region) openStructuredEditor(rs RunState, view string, editorRef Ref, state StructuredEditorState, commit func(RunState, any) RunState) RunState {
	loader := rs.Screen().Top().Page().Loader()
	if loader == nil {
		return rs.Fail(fmt.Errorf("structured editor requires a page loader"))
	}
	editorRec := state.ToRecord(editorRef)
	page, err := loader.Open(Route{View: view, Params: Map{"title": state.Label, "items": []Record{editorRec}}})
	if err != nil {
		return rs.Fail(err)
	}
	page = page.UpdateRegion(page.FocusID(), func(region Region) Region {
		return region.WithCommit(func(next RunState, records []Record, _ string) RunState {
			if len(records) == 0 {
				return next
			}
			val := records[0].Raw()["value"]
			return commit(next, val)
		})
	})
	return rs.WithScreen(rs.Screen().Push(page))
}

func (r Region) structuredEditorCapabilities() []Capability {
	rec, ok := r.Selected()
	if !ok {
		return nil
	}
	state := StructuredEditorStateFromRecord(rec, r.formField)
	entries := state.Entries()
	total := max(len(entries), 1)
	caps := []Capability{
		{Name: "form.previousField", Hint: "previous entry", Owner: r.Ref(), Apply: r.moveField(-1, total)},
		{Name: "form.nextField", Hint: "next entry", Owner: r.Ref(), Apply: r.moveField(1, total)},
		{Name: "form.editField", Hint: "edit entry", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState { return r.editStructuredEntry(rs, rec, state, a) }},
		{Name: "form.cycleField", Hint: "toggle entry", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState { return r.cycleStructuredEntry(rs, rec, state, a) }},
		{Name: "structured.add", Hint: "add entry", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState { return r.addStructuredEntry(rs, rec, state, a) }},
		{Name: "structured.delete", Hint: "delete entry", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState { return r.deleteStructuredEntry(rs, rec, state) }},
		{Name: "structured.rawJson", Hint: "edit raw JSON", Owner: r.Ref(), Apply: func(rs RunState, a Args) RunState { return r.editStructuredRawJSON(rs, rec, state, a) }},
	}
	if state.IsList {
		caps = append(caps,
			Capability{Name: "structured.moveUp", Hint: "move item up", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState { return r.moveStructuredItem(rs, rec, state, -1) }},
			Capability{Name: "structured.moveDown", Hint: "move item down", Owner: r.Ref(), Apply: func(rs RunState, _ Args) RunState { return r.moveStructuredItem(rs, rec, state, 1) }},
		)
	} else {
		caps = append(caps, Capability{
			Name: "structured.rename", Hint: "rename key", Owner: r.Ref(),
			Apply: func(rs RunState, a Args) RunState { return r.renameStructuredKey(rs, rec, state, a) },
		})
	}
	return caps
}

func (r Region) commitStructuredState(rs RunState, rec Record, next StructuredEditorState) RunState {
	updatedRec := next.ToRecord(rec.Ref())
	saved := NewSaveResult(updatedRec, rs.Screen().StoreRev(), []string{"value"})
	screen := rs.Screen().RefreshRecord(rec.Ref(), saved)
	screen = refreshStructuredRoute(screen, rec.Ref(), updatedRec)
	screen = screen.UpdateRegion(r.ID(), func(cur Region) Region {
		cur.formField = next.Cursor
		return cur.CloseInput()
	})
	rs = rs.WithScreen(screen)
	if r.onCommit != nil {
		return r.onCommit(rs, []Record{updatedRec}, "")
	}
	return rs
}

func refreshStructuredRoute(screen Screen, ref Ref, updated Record) Screen {
	screen.layers = screen.layers.mapPages(func(p Page) Page {
		items, ok := p.route.Params["items"].([]Record)
		if !ok {
			return p
		}
		idx := slices.IndexFunc(items, func(item Record) bool { return item.Ref() == ref })
		if idx < 0 {
			return p
		}
		clonedItems := slices.Clone(items)
		clonedItems[idx] = updated
		params := maps.Clone(p.route.Params)
		params["items"] = clonedItems
		p.route.Params = params
		return p
	})
	return screen
}

func (r Region) cycleStructuredEntry(rs RunState, rec Record, state StructuredEditorState, args Args) RunState {
	if toggled, ok := state.ToggleSelected(); ok {
		return r.commitStructuredState(rs, rec, toggled)
	}
	if args.Bool("fallbackEdit", false) {
		return r.editStructuredEntry(rs, rec, state, args)
	}
	return rs
}

func (r Region) editStructuredEntry(rs RunState, rec Record, state StructuredEditorState, args Args) RunState {
	entry, ok := state.Selected()
	if !ok {
		return r.addStructuredEntry(rs, rec, state, args)
	}
	switch entry.Kind {
	case FieldBool:
		toggled, _ := state.ToggleSelected()
		return r.commitStructuredState(rs, rec, toggled)
	case FieldObject:
		objectPage := args.String("objectEditor", Args(r.viewParams).String("objectEditor", "object_editor"))
		childState := NewObjectEditorState(entry.Key, state.Label+" · "+entry.Key, NormalizeObjectValue(entry.Value))
		childRef := Ref{Kind: "structured.editor", ID: rec.Ref().ID + "/" + entry.Key}
		return r.openStructuredEditor(rs, objectPage, childRef, childState, func(next RunState, updated any) RunState {
			edited, err := state.EditEntry(updated)
			if err != nil {
				return next.Fail(err)
			}
			return r.commitStructuredState(next, rec, edited)
		})
	case FieldList:
		listPage := args.String("listEditor", Args(r.viewParams).String("listEditor", "list_editor"))
		childState := NewListEditorState(entry.Key, state.Label+" · "+entry.Key, NormalizeListValue(entry.Value))
		childRef := Ref{Kind: "structured.editor", ID: rec.Ref().ID + "/" + entry.Key}
		return r.openStructuredEditor(rs, listPage, childRef, childState, func(next RunState, updated any) RunState {
			edited, err := state.EditEntry(updated)
			if err != nil {
				return next.Fail(err)
			}
			return r.commitStructuredState(next, rec, edited)
		})
	}
	initial := entry.Display
	if entry.Value == nil {
		initial = ""
	}
	label := "Value for " + entry.Key
	if state.IsList {
		label = fmt.Sprintf("Item %d", entry.Index+1)
	}
	input := NewTextInput(r.ID()+".entry", label, initial, "insert",
		func(st RunState, text string) RunState {
			edited, err := state.EditEntry(parseStructuredScalar(text))
			if err != nil {
				return st.Fail(err)
			}
			return r.commitStructuredState(st, rec, edited)
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

func (r Region) addStructuredEntry(rs RunState, rec Record, state StructuredEditorState, args Args) RunState {
	if state.IsList {
		if val, given := args["value"]; given {
			added, err := state.AddEntry("", val)
			if err != nil {
				return rs.Fail(err)
			}
			return r.commitStructuredState(rs, rec, added)
		}
		input := NewTextInput(r.ID()+".add", "New item", "", "insert",
			func(st RunState, text string) RunState {
				added, err := state.AddEntry("", parseStructuredScalar(text))
				if err != nil {
					return st.Fail(err)
				}
				return r.commitStructuredState(st, rec, added)
			},
			func(st RunState) RunState {
				return st.WithScreen(st.Screen().UpdateRegion(r.ID(), Region.CloseInput))
			},
		)
		return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
	}
	if key := args.String("key", ""); key != "" {
		val := args["value"]
		if s, ok := val.(string); ok && args.Bool("parse", false) {
			val = parseStructuredScalar(s)
		}
		added, err := state.AddEntry(key, val)
		if err != nil {
			return rs.Fail(err)
		}
		return r.commitStructuredState(rs, rec, added)
	}
	keyInput := NewTextInput(r.ID()+".add-key", "New key", "", "insert",
		func(st RunState, rawKey string) RunState {
			key := strings.TrimSpace(rawKey)
			if key == "" {
				return st.Fail(fmt.Errorf("key cannot be empty"))
			}
			valInput := NewTextInput(r.ID()+".add-value", "Value for "+key, "", "insert",
				func(next RunState, rawVal string) RunState {
					added, err := state.AddEntry(key, parseStructuredScalar(rawVal))
					if err != nil {
						return next.Fail(err)
					}
					return r.commitStructuredState(next, rec, added)
				},
				func(next RunState) RunState {
					return next.WithScreen(next.Screen().UpdateRegion(r.ID(), Region.CloseInput))
				},
			)
			return st.WithScreen(st.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(valInput) }))
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(keyInput) }))
}

func (r Region) deleteStructuredEntry(rs RunState, rec Record, state StructuredEditorState) RunState {
	next, ok := state.DeleteSelected()
	if !ok {
		return rs
	}
	return r.commitStructuredState(rs, rec, next)
}

func (r Region) renameStructuredKey(rs RunState, rec Record, state StructuredEditorState, args Args) RunState {
	entry, ok := state.Selected()
	if !ok || state.IsList {
		return rs
	}
	if newKey := args.String("key", ""); newKey != "" {
		renamed, err := state.RenameKey(newKey)
		if err != nil {
			return rs.Fail(err)
		}
		return r.commitStructuredState(rs, rec, renamed)
	}
	input := NewTextInput(r.ID()+".rename", "Rename key", entry.Key, "insert",
		func(st RunState, rawKey string) RunState {
			renamed, err := state.RenameKey(rawKey)
			if err != nil {
				return st.Fail(err)
			}
			return r.commitStructuredState(st, rec, renamed)
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

func (r Region) moveStructuredItem(rs RunState, rec Record, state StructuredEditorState, delta int) RunState {
	moved, ok := state.MoveItem(delta)
	if !ok {
		return rs
	}
	return r.commitStructuredState(rs, rec, moved)
}

func (r Region) editStructuredRawJSON(rs RunState, rec Record, state StructuredEditorState, args Args) RunState {
	if rawText, given := args["json"].(string); given {
		updated, err := state.ApplyRawJSON(rawText)
		if err != nil {
			return rs.Fail(err)
		}
		return r.commitStructuredState(rs, rec, updated)
	}
	input := NewTextInput(r.ID()+".raw-json", "Raw JSON", state.RawJSON(), "insert",
		func(st RunState, text string) RunState {
			updated, err := state.ApplyRawJSON(text)
			if err != nil {
				return st.Fail(err)
			}
			return r.commitStructuredState(st, rec, updated)
		},
		func(st RunState) RunState {
			return st.WithScreen(st.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		},
	)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(cur Region) Region { return cur.WithInput(input) }))
}

func (r Region) formActionCapabilities(rec Record, hasRec bool) []Capability {
	var caps []Capability
	if r.onSelect != nil && hasRec {
		caps = append(caps, Capability{
			Name: "form.submit", Hint: "run command", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return r.onSelect(rs, rec) },
		})
	}
	if r.onCommit != nil && hasRec {
		caps = append(caps, Capability{
			Name: "form.rawJson", Hint: "edit raw arguments", Owner: r.Ref(),
			Apply: func(rs RunState, _ Args) RunState { return r.onCommit(rs, []Record{rec}, "") },
		})
	}
	return caps
}
