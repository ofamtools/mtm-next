package values

import "encoding/json"

// captureChord uses the ordinary focused input and field-save pipeline. The
// binding supplies its mode and help; the field schema supplies its semantics.
func (r Region) captureChord(rs RunState, rec Record, field Field, args Args) RunState {
	input := NewTextInput(r.ID()+".field", field.Label+" · "+args.String("hint", ""), "[]", args.String("mode", ""),
		func(state RunState, text string) RunState {
			keys, err := field.ParseText(text)
			if err != nil {
				return state.Fail(err)
			}
			return r.saveField(state, rec, field.Name, keys, false)
		},
		func(state RunState) RunState {
			return state.WithScreen(state.Screen().UpdateRegion(r.ID(), Region.CloseInput))
		}).withInlinePlacement("replace")
	input.exclusiveKeys = args.Bool("exclusiveKeys", false)
	return rs.WithScreen(rs.Screen().UpdateRegion(r.ID(), func(region Region) Region { return region.WithInput(input) }))
}

func (t TextInput) captureKey(key string) TextInput {
	if key == "" {
		return t
	}
	var keys []string
	if err := json.Unmarshal([]byte(t.value), &keys); err != nil {
		return t
	}
	keys = append(keys, key)
	encoded, _ := json.Marshal(keys)
	return t.replace(0, len([]rune(t.value)), string(encoded))
}
