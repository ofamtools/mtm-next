package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type ComposerConfig struct {
	Modes             []ComposerMode `json:"modes"`
	SpotlightWidthPct int            `json:"spotlightWidthPct"`
	InitialMode       string         `json:"initialMode"`
}

type ComposerMode struct {
	ID          string          `json:"id"`
	Label       string          `json:"label"`
	Description string          `json:"description"`
	SubmitVerb  string          `json:"submitVerb"`
	SubmitArgs  Map             `json:"submitArgs"`
	Fields      []ComposerField `json:"fields"`
}

type ComposerField struct {
	Name          string       `json:"name"`
	Label         string       `json:"label"`
	Type          string       `json:"type"`
	Placeholder   string       `json:"placeholder"`
	RefKinds      []string     `json:"refKinds"`
	AllowNew      bool         `json:"allowNew"`
	NewLabel      string       `json:"newLabel"`
	AppliesPreset bool         `json:"appliesPreset"`
	Enum          []string     `json:"enum"`
	Slot          ComposerSlot `json:"slot"`
}

type ComposerSlot struct {
	Row  int `json:"row"`
	Col  int `json:"col"`
	Span int `json:"span"`
}

type ComposerStage string

const (
	StageChooseMode ComposerStage = "choose-mode"
	StagePickField  ComposerStage = "pick-field"
	StageEditValue  ComposerStage = "edit-value"
)

// ComposerNewChoice is the synthetic reference choice a caller can use to open
// creation or interpret an explicit request for a new target.
const ComposerNewChoice = "+new"

type SpotlightComposer struct {
	config          ComposerConfig
	activeMode      int
	stage           ComposerStage
	selectedMode    int
	activeField     string
	draft           Map
	inherited       Map
	displayLabels   Map
	inheritedLabels Map
	explicit        map[string]bool
	choicesByField  map[string][]CompletionChoice
	input           TextInput
	enumCursor      int
	multiSelected   map[string]bool
	multiLabels     map[string]string
	landedField     string
}

func NewSpotlightComposer(cfg ComposerConfig, inherited Map, displayLabels Map) SpotlightComposer {
	cfg.Modes = copyComposerModes(cfg.Modes)
	for i := range cfg.Modes {
		for j := range cfg.Modes[i].Fields {
			slot := &cfg.Modes[i].Fields[j].Slot
			if slot.Span == 0 {
				slot.Span = 1
			}
		}
	}
	c := SpotlightComposer{
		config: cfg, stage: StageChooseMode,
		inherited: CopyJSONMap(inherited), inheritedLabels: CopyJSONMap(displayLabels),
		displayLabels: CopyJSONMap(displayLabels),
	}
	if len(cfg.Modes) == 1 {
		return c.SelectMode(0)
	}
	if cfg.InitialMode != "" {
		for i, mode := range cfg.Modes {
			if mode.ID == cfg.InitialMode {
				return c.SelectMode(i)
			}
		}
	}
	return c
}

func copyComposerModes(modes []ComposerMode) []ComposerMode {
	out := slices.Clone(modes)
	for i := range out {
		out[i].SubmitArgs = CopyJSONMap(out[i].SubmitArgs)
		out[i].Fields = slices.Clone(out[i].Fields)
		for j := range out[i].Fields {
			f := &out[i].Fields[j]
			f.Enum = slices.Clone(f.Enum)
			f.RefKinds = slices.Clone(f.RefKinds)
		}
	}
	return out
}

func (c SpotlightComposer) Stage() ComposerStage  { return c.stage }
func (c SpotlightComposer) Modes() []ComposerMode { return copyComposerModes(c.config.Modes) }
func (c SpotlightComposer) ModeIndex() int        { return c.activeMode }
func (c SpotlightComposer) Input() TextInput      { return copyComposerEditor(c.input) }
func copyComposerEditor(input TextInput) TextInput {
	input.choices = copyComposerChoices(input.choices)
	input.selectedValue = copyJSONValue(input.selectedValue)
	return input
}

func (c SpotlightComposer) Editor() TextInput               { return c.Input() }
func (c SpotlightComposer) LandedField() string             { return c.landedField }
func (c SpotlightComposer) OptionIndex() int                { return c.enumCursor }
func (c SpotlightComposer) IsDraft(name string) bool        { _, ok := c.draft[name]; return ok }
func (c SpotlightComposer) MultiSelected(value string) bool { return c.multiSelected[value] }

func (c SpotlightComposer) WidthPct() int {
	if c.config.SpotlightWidthPct <= 0 {
		return 60
	}
	return min(100, c.config.SpotlightWidthPct)
}

func (c SpotlightComposer) mode() ComposerMode {
	if len(c.config.Modes) == 0 {
		return ComposerMode{}
	}
	return c.config.Modes[c.activeMode]
}

func (c SpotlightComposer) ActiveMode() ComposerMode {
	if len(c.config.Modes) == 0 {
		return ComposerMode{}
	}
	return copyComposerModes(c.config.Modes[c.activeMode : c.activeMode+1])[0]
}

func (c SpotlightComposer) ActiveField() ComposerField {
	for _, field := range c.ActiveMode().Fields {
		if field.Name == c.activeField {
			return field
		}
	}
	return ComposerField{}
}

func (c SpotlightComposer) Value(name string) (any, bool) {
	value, ok := c.draft[name]
	if !ok {
		value, ok = c.inherited[name]
	}
	return copyJSONValue(value), ok
}

// DisplayLabel presents references using their supplied labels or the available
// choices. Unresolved reference IDs remain values for submission.
func (c SpotlightComposer) DisplayLabel(name string) string {
	value, _ := c.Value(name)
	if !composerValueSet(value) {
		return ""
	}
	if label, _ := c.displayLabels[name].(string); label != "" {
		return label
	}
	for _, field := range c.mode().Fields {
		if field.Name != name {
			continue
		}
		switch field.Type {
		case "ref":
			return c.choiceLabel(name, fmt.Sprint(value))
		case "multi":
			var labels []string
			for _, item := range composerMultiValues(value) {
				label := c.choiceLabel(name, item)
				if label == "" && len(field.RefKinds) == 0 {
					label = item
				}
				if label != "" {
					labels = append(labels, label)
				}
			}
			return strings.Join(labels, ", ")
		case "bool":
			if value == true {
				return "Yes"
			}
			if value == false {
				return "No"
			}
		}
		break
	}
	return fmt.Sprint(value)
}

func (c SpotlightComposer) choiceLabel(name, value string) string {
	for _, choice := range c.choicesByField[name] {
		if fmt.Sprint(choice.Value) == value {
			return choice.Label
		}
	}
	return ""
}

func copyComposerChoices(choices []CompletionChoice) []CompletionChoice {
	out := slices.Clone(choices)
	for i := range out {
		out[i].Value = copyJSONValue(out[i].Value)
	}
	return out
}

func (c SpotlightComposer) WithChoices(field string, choices []CompletionChoice) SpotlightComposer {
	all := make(map[string][]CompletionChoice, len(c.choicesByField)+1)
	maps.Copy(all, c.choicesByField)
	all[field] = copyComposerChoices(choices)
	c.choicesByField = all
	return c.refreshChoices(field == c.activeField)
}

func (c SpotlightComposer) WithAllChoices(byField map[string][]CompletionChoice) SpotlightComposer {
	c.choicesByField = make(map[string][]CompletionChoice, len(byField))
	for field, choices := range byField {
		c.choicesByField[field] = copyComposerChoices(choices)
	}
	return c.refreshChoices(true)
}

func (c SpotlightComposer) refreshChoices(active bool) SpotlightComposer {
	if c.stage == StagePickField {
		c.input = c.input.WithCompletion(true, "", c.fieldCompletion())
	} else if c.stage == StageEditValue && active {
		field := c.ActiveField()
		if field.Type == "ref" || field.Type == "multi" {
			c.input = c.input.WithCompletion(true, "", composerCompletion(c.fieldChoices(field)))
		}
	}
	return c
}

func (c SpotlightComposer) SelectMode(index int) SpotlightComposer {
	if index < 0 || index >= len(c.config.Modes) {
		return c
	}
	if c.selectedMode != index {
		c.draft, c.explicit, c.landedField = nil, nil, ""
		c.displayLabels = c.inheritedLabels
	}
	c.activeMode, c.selectedMode = index, index
	return c.BackToFields()
}

func (c SpotlightComposer) MoveMode(delta int) SpotlightComposer {
	if c.stage == StageChooseMode {
		c.activeMode = composerMove(c.activeMode, delta, len(c.config.Modes))
	}
	return c
}

func (c SpotlightComposer) SwitchToModeStage() SpotlightComposer {
	if len(c.config.Modes) > 1 {
		c.stage, c.activeField, c.input = StageChooseMode, "", TextInput{}
	}
	return c
}

func composerMove(index, delta, count int) int {
	if count == 0 {
		return 0
	}
	return (index + delta%count + count) % count
}

func (c SpotlightComposer) BackToFields() SpotlightComposer {
	if len(c.config.Modes) == 0 {
		return c
	}
	c.stage, c.activeField = StagePickField, ""
	c.multiSelected, c.multiLabels, c.enumCursor = nil, nil, 0
	c.input = newComposerEditor("", false).WithCompletion(true, "", c.fieldCompletion())
	return c
}

func newComposerEditor(value string, multiline bool) TextInput {
	return NewTextInput("spotlight-composer", "", value, "insert", nil, nil).WithMultiline(multiline)
}

func (c SpotlightComposer) fieldCompletion() func(CompletionQuery) []CompletionChoice {
	fields := c.mode().Fields
	choices := make([]CompletionChoice, 0, len(fields))
	for _, field := range fields {
		detail := field.Type
		if text := c.DisplayLabel(field.Name); text != "" {
			detail += " · " + strings.SplitN(text, "\n", 2)[0]
			if !c.IsDraft(field.Name) {
				detail += " (default)"
			}
		}
		choices = append(choices, CompletionChoice{Value: field.Name, Label: field.DisplayName(), Detail: detail})
	}
	return func(query CompletionQuery) []CompletionChoice {
		match := textMatcher(strings.TrimSpace(query.Text), MatchFuzzy)
		out := make([]CompletionChoice, 0, len(choices))
		for _, choice := range choices {
			if match(choice.Label) || match(choice.Value.(string)) {
				out = append(out, choice)
			}
		}
		return out
	}
}

func (f ComposerField) DisplayName() string {
	if f.Label != "" {
		return f.Label
	}
	return f.Name
}

func (c SpotlightComposer) SelectField(name string) SpotlightComposer {
	if c.stage == StageChooseMode {
		return c
	}
	for _, field := range c.mode().Fields {
		if field.Name == name {
			return c.editField(field)
		}
	}
	return c
}

func (c SpotlightComposer) editField(field ComposerField) SpotlightComposer {
	c.stage, c.activeField, c.enumCursor = StageEditValue, field.Name, 0
	c.multiSelected, c.multiLabels = nil, nil
	value, _ := c.Value(field.Name)
	switch field.Type {
	case "ref", "multi":
		c.input = newComposerEditor("", false).WithCompletion(true, "", composerCompletion(c.fieldChoices(field)))
		if field.Type == "multi" {
			c.multiSelected = make(map[string]bool)
			c.multiLabels = make(map[string]string)
			items := composerMultiValues(value)
			labels := strings.Split(c.DisplayLabel(field.Name), ", ")
			for i, item := range items {
				c.multiSelected[item] = true
				if len(items) == len(labels) {
					c.multiLabels[item] = labels[i]
				}
			}
		}
	case "enum", "bool":
		c.input = TextInput{}
		for i, choice := range c.fieldChoices(field) {
			if choice.Value == value {
				c.enumCursor = i
				break
			}
		}
	default:
		text := ""
		if value != nil {
			text = fmt.Sprint(value)
		}
		c.input = newComposerEditor(text, field.Type == "markdown")
	}
	return c
}

func (c SpotlightComposer) fieldChoices(field ComposerField) []CompletionChoice {
	switch field.Type {
	case "bool":
		return []CompletionChoice{{Value: true, Label: "Yes"}, {Value: false, Label: "No"}}
	case "ref":
		choices := c.choicesByField[field.Name]
		if field.AllowNew {
			label := field.NewLabel
			if label == "" {
				label = "+ New"
			}
			return append([]CompletionChoice{{Value: ComposerNewChoice, Label: label}}, choices...)
		}
		return choices
	case "multi":
		if choices := c.choicesByField[field.Name]; len(choices) > 0 {
			return choices
		}
	}
	out := make([]CompletionChoice, len(field.Enum))
	for i, option := range field.Enum {
		out[i] = CompletionChoice{Value: option, Label: option}
	}
	return out
}

func composerCompletion(choices []CompletionChoice) func(CompletionQuery) []CompletionChoice {
	return func(query CompletionQuery) []CompletionChoice {
		match := textMatcher(strings.TrimSpace(query.Text), MatchFuzzy)
		out := make([]CompletionChoice, 0, len(choices))
		for _, choice := range choices {
			if match(choice.Label) || match(choice.Detail) {
				out = append(out, choice)
			}
		}
		return copyComposerChoices(out)
	}
}

func (c SpotlightComposer) Options() []CompletionChoice {
	return copyComposerChoices(c.fieldChoices(c.ActiveField()))
}

func (c SpotlightComposer) MoveOption(delta int) SpotlightComposer {
	if c.stage != StageEditValue {
		return c
	}
	switch c.ActiveField().Type {
	case "enum", "bool":
		c.enumCursor = composerMove(c.enumCursor, delta, len(c.Options()))
	case "ref", "multi":
		items, cursor := c.input.Completions()
		c.input.completionIndex = composerMove(cursor, delta, len(items))
	}
	return c
}

func (c SpotlightComposer) ToggleMulti(values ...string) SpotlightComposer {
	if c.stage != StageEditValue || c.ActiveField().Type != "multi" {
		return c
	}
	if len(values) == 0 {
		if options, index := c.input.Completions(); len(options) != 0 {
			values = []string{fmt.Sprint(options[index].Value)}
		}
	}
	c.multiSelected = maps.Clone(c.multiSelected)
	for _, value := range values {
		c.multiSelected[value] = !c.multiSelected[value]
	}
	return c
}

func composerMultiValues(value any) []string {
	switch members := value.(type) {
	case []string:
		return members
	case []any:
		out := make([]string, len(members))
		for i, item := range members {
			out[i] = fmt.Sprint(item)
		}
		return out
	}
	return nil
}

// CurrentChoice reports the completion to accept, including the synthetic
// ComposerNewChoice. The caller handles creation and commits the resulting value.
func (c SpotlightComposer) CurrentChoice() (CompletionChoice, bool) {
	if choices, index := c.Input().Completions(); len(choices) > 0 {
		return choices[index], true
	}
	if value := c.Input().SelectedValue(); value != nil {
		return CompletionChoice{Value: value, Label: c.input.Value()}, true
	}
	return CompletionChoice{}, false
}

func (c SpotlightComposer) CommitCurrent() SpotlightComposer {
	if c.stage == StagePickField {
		if choice, ok := c.CurrentChoice(); ok {
			return c.SelectField(fmt.Sprint(choice.Value))
		}
	}
	if c.stage != StageEditValue {
		return c
	}
	field := c.ActiveField()
	switch field.Type {
	case "ref":
		if choice, ok := c.CurrentChoice(); ok {
			return c.CommitFieldValue(choice.Value, choice.Label)
		}
	case "enum", "bool":
		if options := c.Options(); len(options) > 0 {
			choice := options[c.enumCursor]
			return c.CommitFieldValue(choice.Value, choice.Label)
		}
	case "multi":
		return c.commitMulti(field)
	default:
		return c.CommitFieldValue(c.input.Value(), "")
	}
	return c
}

func (c SpotlightComposer) commitMulti(field ComposerField) SpotlightComposer {
	var values, labels []string
	remaining := maps.Clone(c.multiSelected)
	for _, choice := range c.fieldChoices(field) {
		key := fmt.Sprint(choice.Value)
		if remaining[key] {
			values = append(values, key)
			labels = append(labels, choice.Label)
			delete(remaining, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(remaining)) {
		if remaining[key] {
			values = append(values, key)
			if label := c.multiLabels[key]; label != "" {
				labels = append(labels, label)
			}
		}
	}
	return c.CommitFieldValue(values, strings.Join(labels, ", "))
}

func (c SpotlightComposer) UpdateInput(fn func(TextInput) TextInput) SpotlightComposer {
	if c.input.ID() != "" && fn != nil {
		next := fn(c.Input())
		if next.Value() != c.input.Value() || next.Cursor() != c.input.Cursor() || next.Mode() != c.input.Mode() {
			next = next.refreshCompletions()
		}
		c.input = copyComposerEditor(next)
	}
	return c
}

func (c SpotlightComposer) CommitFieldValue(value any, displayLabel string) SpotlightComposer {
	if c.stage != StageEditValue {
		return c
	}
	if c.ActiveField().Type == "ref" && value == ComposerNewChoice {
		return c
	}
	name := c.activeField
	c.draft = composerWritableMap(c.draft)
	c.displayLabels = composerWritableMap(c.displayLabels)
	explicit := make(map[string]bool, len(c.explicit)+1)
	maps.Copy(explicit, c.explicit)
	c.explicit = explicit
	c.draft[name], c.displayLabels[name], c.landedField = copyJSONValue(value), displayLabel, name
	c.explicit[name] = true
	return c.BackToFields()
}

func composerWritableMap(src Map) Map {
	out := make(Map, len(src)+1)
	maps.Copy(out, src)
	return out
}

func (c SpotlightComposer) ApplyPresetDefaults(vals Map, labels Map) SpotlightComposer {
	c.draft = composerWritableMap(c.draft)
	c.displayLabels = composerWritableMap(c.displayLabels)
	for name, value := range vals {
		if !c.explicit[name] {
			c.draft[name] = copyJSONValue(value)
			c.displayLabels[name] = copyJSONValue(labels[name])
		}
	}
	return c.refreshChoices(false)
}

func composerValueSet(value any) bool {
	switch val := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(val) != ""
	case []string:
		return len(val) != 0
	case []any:
		return len(val) != 0
	case Map:
		return len(val) != 0
	}
	return true
}

func (c SpotlightComposer) SubmitCommand() (Command, error) {
	mode := c.mode()
	if c.stage == StageChooseMode || mode.SubmitVerb == "" {
		return Command{}, fmt.Errorf("choose a composer mode with a submit verb")
	}
	args := composerWritableMap(mode.SubmitArgs)
	maps.Copy(args, c.inherited)
	maps.Copy(args, c.draft)
	maps.DeleteFunc(args, func(_ string, value any) bool { return !composerValueSet(value) })
	return Command{Verb: mode.SubmitVerb, Args: Args(CopyJSONMap(args))}, nil
}

func (c SpotlightComposer) Facts() Map {
	filled := 0
	for _, field := range c.mode().Fields {
		value, _ := c.Value(field.Name)
		if composerValueSet(value) {
			filled++
		}
	}
	items, _ := c.input.Completions()
	return Map{
		"stage": string(c.stage), "mode": c.mode().ID,
		"activeField": c.activeField, "activeFieldType": c.ActiveField().Type,
		"modesCount": len(c.config.Modes), "filledCount": filled,
		"canSubmit":     c.stage != StageChooseMode && c.mode().SubmitVerb != "",
		"hasCompletion": len(items) > 0,
	}
}

func (c SpotlightComposer) NounKind() string  { return "spotlight-composer" }
func (c SpotlightComposer) LocalMode() string { return c.NounKind() }
func (c SpotlightComposer) Ref() Ref          { return Ref{Kind: c.NounKind(), ID: c.NounKind()} }
func (c SpotlightComposer) BindingFacts() Map { return c.Facts() }

func (c SpotlightComposer) Capabilities() []Capability {
	caps := []Capability{
		c.capability("composer.chooseMode", "choose mode", func(cur SpotlightComposer, args Args) SpotlightComposer {
			return cur.SelectMode(args.Int("index", cur.ModeIndex()))
		}),
		c.capability("composer.moveMode", "move mode", func(cur SpotlightComposer, args Args) SpotlightComposer {
			return cur.MoveMode(args.Int("delta", 1))
		}),
	}
	if c.stage == StageChooseMode {
		return caps
	}
	caps = append(caps,
		c.capability("composer.switchMode", "switch mode", func(cur SpotlightComposer, _ Args) SpotlightComposer { return cur.SwitchToModeStage() }),
		c.capability("composer.pickField", "choose field", func(cur SpotlightComposer, args Args) SpotlightComposer {
			if field := args.String("field", ""); field != "" {
				return cur.SelectField(field)
			}
			return cur.CommitCurrent()
		}),
		Capability{Name: "composer.submit", Hint: "launch", Owner: c.Ref(), Apply: func(rs RunState, _ Args) RunState {
			_, region := rs.Screen().Top().Page().FocusedLeaf()
			if current := region.Composer(); current != nil {
				cmd, err := current.SubmitCommand()
				if err != nil {
					return rs.Fail(err)
				}
				return rs.Invoke(cmd)
			}
			return rs
		}},
	)
	if c.stage == StageEditValue {
		caps = append(caps,
			c.capability("composer.backToFields", "back to fields", func(cur SpotlightComposer, _ Args) SpotlightComposer { return cur.BackToFields() }),
			c.capability("composer.commitValue", "set value", func(cur SpotlightComposer, args Args) SpotlightComposer {
				if value, ok := args["value"]; ok {
					return cur.CommitFieldValue(value, args.String("label", ""))
				}
				return cur.CommitCurrent()
			}),
			c.capability("composer.moveOption", "move option", func(cur SpotlightComposer, args Args) SpotlightComposer {
				return cur.MoveOption(args.Int("delta", 1))
			}),
		)
		if c.ActiveField().Type == "multi" {
			caps = append(caps, c.capability("composer.toggleMulti", "toggle choice", func(cur SpotlightComposer, args Args) SpotlightComposer {
				if value, ok := args["value"]; ok {
					return cur.ToggleMulti(fmt.Sprint(value))
				}
				return cur.ToggleMulti()
			}))
		}
	}
	if c.input.ID() != "" {
		for _, cap := range c.input.Capabilities() {
			cap.Apply = composerTextCapability(cap.Apply)
			caps = append(caps, cap)
		}
	}
	return caps
}

func (c SpotlightComposer) capability(name, hint string, apply func(SpotlightComposer, Args) SpotlightComposer) Capability {
	return Capability{Name: name, Hint: hint, Owner: c.Ref(), Apply: func(rs RunState, args Args) RunState {
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(func(region Region) Region {
			if cur := region.Composer(); cur != nil {
				return region.WithComposer(apply(*cur, args))
			}
			return region
		}))
	}}
}

// Run the shared text action against the composer's buffer as the focused editor.
// Keep the buffer in the composer across actions, alongside its field and mode.
func composerTextCapability(apply func(RunState, Args) RunState) func(RunState, Args) RunState {
	return func(rs RunState, args Args) RunState {
		_, region := rs.Screen().Top().Page().FocusedLeaf()
		if region.composer == nil || region.composer.input.ID() == "" {
			return rs
		}
		edit := rs.Screen().UpdateFocusedRegion(func(r Region) Region {
			r.query = nil
			return r.WithInput(r.composer.Input())
		})
		rs = apply(rs.WithScreen(edit), args)
		return rs.WithScreen(rs.Screen().UpdateFocusedRegion(func(r Region) Region {
			composer := *r.composer
			composer.input = copyComposerEditor(*r.input)
			r.input, r.query = region.input, region.query
			return r.WithComposer(composer)
		}))
	}
}
