package values

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// CompletionChoice separates the saved value from the suggestion's label and detail.
type CompletionChoice struct {
	Value  any
	Label  string
	Detail string
}

// CompletionQuery identifies the token being edited. For a selector the
// complete input is the query.
type CompletionQuery struct {
	Prefix     string
	Text       string
	Start, End int
}

type textCompletion struct {
	selector      bool
	acceptSubmits bool
	prefixes      string
	resolve       func(CompletionQuery) []CompletionChoice
}

// WithCompletion configures selection or token completions for this editor.
func (t TextInput) WithCompletion(selector bool, prefixes string, resolve func(CompletionQuery) []CompletionChoice) TextInput {
	t.completion = &textCompletion{selector: selector, prefixes: prefixes, resolve: resolve}
	return t.refreshCompletions()
}

// WithLineBreaks makes the line-break action available to this input.
func (t TextInput) WithLineBreaks() TextInput {
	return t.WithMultiline(true)
}

// WithMultiline controls the line-break action. Multiline is enabled by default.
func (t TextInput) WithMultiline(allow bool) TextInput {
	t.singleLineOnly = !allow
	return t
}

func (t TextInput) AllowsMultiline() bool { return !t.singleLineOnly }

// WithAcceptSubmits makes completion acceptance submit the edited buffer.
func (t TextInput) WithAcceptSubmits(enabled bool) TextInput {
	if t.completion != nil {
		completion := *t.completion
		completion.acceptSubmits = enabled
		t.completion = &completion
	}
	return t
}

// WithPlacement ties the editing buffer to a projected input occurrence.
func (t TextInput) WithPlacement(placement string) TextInput {
	t.placement = placement
	return t
}

// Placement identifies the relative projection occurrence that owns the input.
func (t TextInput) Placement() string { return t.placement }

// SelectedValue is the stored value last accepted by a selector.
func (t TextInput) SelectedValue() any { return t.selectedValue }

func (t TextInput) completionQuery() (CompletionQuery, bool) {
	if t.completion == nil || t.mode != "insert" || t.completionDismissed {
		return CompletionQuery{}, false
	}
	if t.completion.selector {
		return CompletionQuery{Text: t.value}, true
	}
	if t.completion.prefixes == "" {
		return CompletionQuery{}, false
	}
	runes := []rune(t.value)
	start, end := t.cursor, t.cursor
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}
	if start == t.cursor || !strings.ContainsRune(t.completion.prefixes, runes[start]) {
		return CompletionQuery{}, false
	}
	for end < len(runes) && !unicode.IsSpace(runes[end]) {
		end++
	}
	return CompletionQuery{Prefix: string(runes[start]), Text: string(runes[start+1 : t.cursor]), Start: start, End: end}, true
}

// Completions returns current suggestions and the selected suggestion's index.
func (t TextInput) Completions() ([]CompletionChoice, int) {
	if len(t.choices) == 0 {
		return nil, 0
	}
	return slices.Clone(t.choices), min(max(0, t.completionIndex), len(t.choices)-1)
}

// refreshCompletions runs only when an editor is prepared or an input action
// changes the text, cursor, or mode. Projection and binding discovery read it.
func (t TextInput) refreshCompletions() TextInput {
	t.choices = nil
	if q, ok := t.completionQuery(); ok {
		t.choices = t.completion.resolve(q)
	}
	return t
}

func (t TextInput) completionCapabilities() []Capability {
	items, index := t.Completions()
	if len(items) == 0 {
		return nil
	}
	return []Capability{
		t.editCapability("text.completionNext", "next suggestion", func(cur TextInput) TextInput {
			cur.completionIndex = (index + 1) % len(items)
			return cur
		}),
		t.editCapability("text.completionPrevious", "previous suggestion", func(cur TextInput) TextInput {
			cur.completionIndex = (index + len(items) - 1) % len(items)
			return cur
		}),
		{Name: "text.completionAccept", Owner: t.Ref(), Hint: "accept suggestion",
			Apply: func(rs RunState, _ Args) RunState { return t.acceptChoice(rs, items[index]) }},
	}
}

func (t TextInput) acceptChoice(rs RunState, item CompletionChoice) RunState {
	if !t.completion.selector {
		token, ok := t.completionQuery()
		if !ok {
			return rs
		}
		screen := rs.Screen().UpdateFocusedText(func(cur TextInput) TextInput {
			return cur.replace(token.Start, token.End, token.Prefix+fmt.Sprint(item.Value)).dismissCompletion()
		})
		rs = rs.WithScreen(screen).WithValue("text", item.Value)
		if t.completion.acceptSubmits {
			return t.submitAccepted(rs)
		}
		return rs
	}
	screen := rs.Screen().UpdateFocusedText(func(cur TextInput) TextInput {
		cur = cur.replace(0, len([]rune(cur.value)), item.Label).dismissCompletion()
		cur.selectedValue = item.Value
		return cur
	})
	rs = rs.WithScreen(screen).WithValue("input", item.Value)
	if t.onSelect != nil {
		return t.onSelect(rs, item.Value)
	}
	if t.completion.acceptSubmits {
		return t.submitAccepted(rs).WithValue("input", item.Value)
	}
	return rs
}

func (t TextInput) submitAccepted(rs RunState) RunState {
	_, region := rs.Screen().Top().Page().FocusedLeaf()
	if input, ok := region.Input(); ok {
		return input.Submit(rs)
	}
	return rs
}

func (t TextInput) dismissCompletion() TextInput {
	t.completionDismissed = true
	t.choices = nil
	return t
}

func (t TextInput) resetCompletion() TextInput {
	t.completionIndex = 0
	t.completionDismissed = false
	return t
}

// WithSelectionAction runs a configured command when a selector accepts a choice.
// Use $step.input in its arguments to pass the selected value.
func (t TextInput) WithSelectionAction(command Command) TextInput {
	t.onSelect = func(rs RunState, _ any) RunState { return rs.Invoke(command) }
	return t
}
