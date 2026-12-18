package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// TextInput owns an immutable rune-indexed buffer and its local editing mode.
type TextInput struct {
	properties      Map
	id              string
	label           string
	value           string
	cursor          int
	mode            string
	inactiveMode    string
	onChange        Command
	keyScope        Ref
	killRing        string
	undo            []textSnapshot
	history         []string
	historyIdx      int
	historyDraft    textSnapshot
	lastFind        *FindChar
	onSubmit        func(RunState, string, Args) RunState
	onCancel        func(RunState) RunState
	onAdjust        func(RunState, Args) RunState
	collectionQuery bool
	unifiedFilter   bool
	queryControls   bool
	actionHint      string
	inlinePlacement string
	hierarchyDraft  *hierarchyDraft
	aboveTree       bool
	saveOnEscape    bool
	singleLineOnly  bool
	inheritKeyMode  bool
	onEdit          func(Region, string) Region
	exclusiveKeys   bool

	placement           string
	completion          *textCompletion
	choices             []CompletionChoice
	completionIndex     int
	completionDismissed bool
	selectedValue       any
	onSelect            func(RunState, any) RunState
}

type textSnapshot struct {
	value  string
	cursor int
}

func NewTextInput(id, label, value, mode string, onSubmit func(RunState, string) RunState, onCancel func(RunState) RunState) TextInput {
	input := TextInput{id: id, label: label, value: value, cursor: len([]rune(value)), mode: mode, onCancel: onCancel}
	if onSubmit != nil {
		input.onSubmit = func(rs RunState, text string, _ Args) RunState { return onSubmit(rs, text) }
	}
	return input
}

func newCommandTextInput(id string, args Args, close func(RunState) RunState) TextInput {
	label := args.String("label", "Text")
	if formatArgs, ok := args["labelArgs"].([]any); ok && len(formatArgs) > 0 {
		label = fmt.Sprintf(label, formatArgs...)
	}
	return NewTextInput(id, label, args.String("initial", ""), "insert", nil, close).withCommand(args)
}

func (t TextInput) withCommand(args Args) TextInput {
	command, field := args.String("submitVerb", ""), args.String("submitField", "")
	skipBlank := args.Bool("skipBlank", false)
	skipBlankSetting := args.String("skipBlankSetting", "")
	continueSetting := args.String("continueSetting", "")
	submitArgs := maps.Clone(args)
	for _, option := range []string{"submitVerb", "submitField", "label", "labelArgs", "initial", "inline"} {
		delete(submitArgs, option)
	}
	submitArgs[field] = "$step.input"
	close := t.onCancel
	t.saveOnEscape = args.Bool("saveOnEscape", false)
	t.singleLineOnly = !args.Bool("lineBreaks", true)
	t.onSubmit = func(rs RunState, text string, options Args) RunState {
		nonempty := strings.TrimSpace(text) != ""
		settings := rs.Screen().Top().Page().Settings()
		rs = close(rs)
		shouldSkipBlank := skipBlank
		if skipBlankSetting != "" && settings != nil {
			shouldSkipBlank = settings.Bool(skipBlankSetting, skipBlank)
		}
		if shouldSkipBlank && !nonempty {
			return rs
		}
		continues := nonempty && continueSetting != "" && options.Bool("continue", false) &&
			(settings == nil || settings.Bool(continueSetting, true))
		return rs.WithValue("input", text).WithValue("inputContinues", continues).
			Invoke(Command{Verb: command, Args: submitArgs})
	}
	return t
}

func (t TextInput) ID() string       { return t.id }
func (t TextInput) Label() string    { return t.label }
func (t TextInput) Value() string    { return t.value }
func (t TextInput) Title() string    { return t.label }
func (t TextInput) Mode() string     { return t.mode }
func (t TextInput) Cursor() int      { return t.cursor }
func (t TextInput) KillRing() string { return t.killRing }
func (t TextInput) NounKind() string { return "text" }
func (t TextInput) LocalMode() string {
	if t.inheritKeyMode {
		return ""
	}
	return t.mode
}
func (t TextInput) ExclusiveKeys() bool {
	return t.exclusiveKeys || t.LocalMode() == "insert" || t.LocalMode() == "normal" && t.placement == ""
}

// ExclusiveCaptureKeys also isolates capture bindings when this input explicitly traps keys.
func (t TextInput) ExclusiveCaptureKeys() bool { return t.exclusiveKeys }

func (t TextInput) KeyScope() Ref {
	if t.mode == "insert" {
		return t.keyScope
	}
	return Ref{}
}
func (t TextInput) Ref() Ref                { return runtimeRef(t.properties, "text", t.id) }
func (t TextInput) IsCollectionQuery() bool { return t.collectionQuery }
func (t TextInput) BindingFacts() Map {
	return Map{
		"inputEmpty":          t.Value() == "",
		"unifiedFilter":       t.unifiedFilter,
		"filterQueryControls": t.queryControls,
		"hasCompletions":      len(t.choices) > 0,
		"inheritsKeyMode":     t.inheritKeyMode,
		"atFirstLine":         t.AtFirstLine(),
		"atLastLine":          t.AtLastLine(),
	}
}

// IsUnifiedFilter reports whether the input owns the unified collection filter.
func (t TextInput) IsUnifiedFilter() bool { return t.unifiedFilter }

// ActionHint is text describing the active input actions.
func (t TextInput) ActionHint() string { return t.actionHint }

// WithActionHint attaches a description of the input actions to its presentation.
func (t TextInput) WithActionHint(hint string) TextInput {
	t.actionHint = hint
	return t
}
func (t TextInput) InlinePlacement() string { return t.inlinePlacement }
func (t TextInput) AboveTree() bool         { return t.aboveTree }

// TextInputFingerprint captures every renderable field of a TextInput as a
// pure comparable value (excluding callback closures) so projection caching
// compares active inline editors without reflect.DeepEqual failing on funcs.
type TextInputFingerprint struct {
	Present             bool
	Ref                 Ref
	ID                  string
	Label               string
	Value               string
	Cursor              int
	Mode                string
	KeyScope            Ref
	CollectionQuery     bool
	UnifiedFilter       bool
	QueryControls       bool
	ActionHint          string
	InlinePlacement     string
	AboveTree           bool
	SaveOnEscape        bool
	LineBreaks          bool
	ExclusiveKeys       bool
	HasHierarchyDraft   bool
	DraftRecord         Ref
	DraftAnchor         Ref
	DraftPlacement      string
	Placement           string
	CompletionIndex     int
	CompletionDismissed bool
}

// Fingerprint returns a comparable value snapshot of t's renderable state.
func (t TextInput) Fingerprint() TextInputFingerprint {
	fp := TextInputFingerprint{
		Present:             true,
		Ref:                 t.Ref(),
		ID:                  t.id,
		Label:               t.label,
		Value:               t.value,
		Cursor:              t.cursor,
		Mode:                t.mode,
		KeyScope:            t.keyScope,
		CollectionQuery:     t.collectionQuery,
		UnifiedFilter:       t.unifiedFilter,
		QueryControls:       t.queryControls,
		ActionHint:          t.actionHint,
		InlinePlacement:     t.inlinePlacement,
		AboveTree:           t.aboveTree,
		SaveOnEscape:        t.saveOnEscape,
		LineBreaks:          t.AllowsMultiline(),
		ExclusiveKeys:       t.exclusiveKeys,
		Placement:           t.placement,
		CompletionIndex:     t.completionIndex,
		CompletionDismissed: t.completionDismissed,
	}
	if t.hierarchyDraft != nil {
		fp.HasHierarchyDraft = true
		fp.DraftRecord = t.hierarchyDraft.record
		fp.DraftAnchor = t.hierarchyDraft.anchor
		fp.DraftPlacement = t.hierarchyDraft.placement
	}
	return fp
}

func (t TextInput) withInlinePlacement(placement string) TextInput {
	t.inlinePlacement = placement
	return t
}

func (t TextInput) withKeyScope(scope Ref) TextInput {
	t.keyScope = scope
	return t
}

func (t TextInput) forCollectionQuery() TextInput {
	t.collectionQuery = true
	return t
}

func (t TextInput) forUnifiedFilter(queryControls bool) TextInput {
	t.unifiedFilter = true
	t.queryControls = queryControls
	return t
}

func (t TextInput) withSaveOnEscape() TextInput {
	t.saveOnEscape = true
	return t
}

func (t TextInput) snapshot() textSnapshot { return textSnapshot{value: t.value, cursor: t.cursor} }

func (t TextInput) move(cursor int) TextInput {
	limit := len([]rune(t.value))
	if t.mode == "normal" {
		limit = max(0, limit-1)
	}
	t.cursor = min(max(0, cursor), limit)
	return t
}

func (t TextInput) replace(start, end int, text string) TextInput {
	runes := []rune(t.value)
	start, end = min(max(0, start), len(runes)), min(max(0, end), len(runes))
	if start > end {
		start, end = end, start
	}
	next := string(runes[:start]) + text + string(runes[end:])
	if next == t.value {
		return t
	}
	t.undo = append(slices.Clone(t.undo), t.snapshot())
	t.value = next
	t.selectedValue = nil
	return t.move(start + len([]rune(text))).resetCompletion()
}

// Insert inserts text at the rune cursor, retaining the prior value for undo.
func (t TextInput) Insert(text string) TextInput { return t.replace(t.cursor, t.cursor, text) }
func (t TextInput) Clear() TextInput             { return t.replace(0, len([]rune(t.value)), "") }
func (t TextInput) Backspace() TextInput         { return t.replace(t.cursor-1, t.cursor, "") }
func (t TextInput) DeleteForward() TextInput     { return t.replace(t.cursor, t.cursor+1, "") }
func (t TextInput) LineStart() TextInput         { return t.move(t.lineStartIndex()) }
func (t TextInput) LineEnd() TextInput {
	cursor := t.lineEndIndex()
	if t.mode == "normal" {
		cursor = max(t.lineStartIndex(), cursor-1)
	}
	return t.move(cursor)
}

// WithCursor positions the cursor at a rune offset, clamped to the buffer.
func (t TextInput) WithCursor(cursor int) TextInput { return t.move(cursor) }

func (t TextInput) CharBack() TextInput    { return t.move(t.cursor - 1) }
func (t TextInput) CharForward() TextInput { return t.move(t.cursor + 1) }

func (t TextInput) kill(start, end int) TextInput {
	runes := []rune(t.value)
	start, end = min(max(0, start), len(runes)), min(max(0, end), len(runes))
	if start == end {
		return t
	}
	t.killRing = string(runes[start:end])
	return t.replace(start, end, "")
}
func (t TextInput) KillToStart() TextInput { return t.kill(t.lineStartIndex(), t.cursor) }
func (t TextInput) KillToEnd() TextInput   { return t.kill(t.cursor, t.lineEndIndex()) }
func (t TextInput) Yank() TextInput        { return t.Insert(t.killRing) }

func (t TextInput) Transpose() TextInput {
	runes := []rune(t.value)
	start, end := t.lineStartIndex(), t.lineEndIndex()
	if end-start < 2 || t.cursor == start {
		return t
	}
	right := min(t.cursor, end-1)
	runes[right-1], runes[right] = runes[right], runes[right-1]
	return t.replace(right-1, right+1, string(runes[right-1:right+1])).move(right + 1)
}

func (t TextInput) Undo() TextInput {
	if len(t.undo) == 0 {
		return t
	}
	prior := t.undo[len(t.undo)-1]
	t.undo = slices.Clone(t.undo[:len(t.undo)-1])
	t.value = prior.value
	return t.move(prior.cursor).resetCompletion()
}

// WithHistory copies caller-owned history and starts browsing at the draft.
func (t TextInput) WithHistory(history []string) TextInput {
	t.history = slices.Clone(history)
	t.historyIdx = len(t.history)
	t.historyDraft = t.snapshot()
	return t
}
func (t TextInput) History() []string { return slices.Clone(t.history) }
func (t TextInput) AddHistory(value string) TextInput {
	if value != "" && (len(t.history) == 0 || t.history[len(t.history)-1] != value) {
		t.history = append(slices.Clone(t.history), value)
	}
	t.historyIdx = len(t.history)
	return t
}
func (t TextInput) HistoryPrev() TextInput {
	if t.historyIdx <= 0 {
		return t
	}
	if t.historyIdx == len(t.history) {
		t.historyDraft = t.snapshot()
	}
	t.historyIdx--
	return t.replace(0, len([]rune(t.value)), t.history[t.historyIdx]).LineEnd()
}
func (t TextInput) HistoryNext() TextInput {
	if t.historyIdx >= len(t.history) {
		return t
	}
	t.historyIdx++
	if t.historyIdx == len(t.history) {
		return t.replace(0, len([]rune(t.value)), t.historyDraft.value).move(t.historyDraft.cursor)
	}
	return t.replace(0, len([]rune(t.value)), t.history[t.historyIdx]).LineEnd()
}

func (t TextInput) EnterNormal() TextInput {
	if t.inactiveMode != "" {
		t.mode = t.inactiveMode
		return t
	}
	if t.mode == "insert" && t.cursor > 0 {
		t.cursor--
	}
	t.mode = "normal"
	return t.move(t.cursor)
}
func (t TextInput) EnterInsert() TextInput { t.mode = "insert"; return t }
func (t TextInput) Append() TextInput      { return t.EnterInsert().CharForward() }
func (t TextInput) InsertStart() TextInput { return t.EnterInsert().FirstNonBlank() }
func (t TextInput) AppendEnd() TextInput   { return t.EnterInsert().LineEnd() }
func (t TextInput) ChangeToEnd() TextInput { return t.EnterInsert().KillToEnd() }

func (t TextInput) Submit(rs RunState) RunState {
	return t.submit(rs, nil)
}

func (t TextInput) submit(rs RunState, args Args) RunState {
	rs = rs.WithScreen(rs.Screen().UpdateFocusedText(func(cur TextInput) TextInput { return cur.AddHistory(cur.Value()) }))
	if t.onSubmit == nil {
		return rs
	}
	return t.onSubmit(rs, t.value, args)
}
func (t TextInput) Cancel(rs RunState) RunState {
	if t.onCancel == nil {
		return rs
	}
	return t.onCancel(rs)
}
