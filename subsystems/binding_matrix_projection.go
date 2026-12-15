package subsystems

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/values"
)

// matrixProjection consumes context and authored layout without store access.
type matrixProjection struct {
	state  bindingMatrixState
	layout values.KeyboardSpec
	params values.Map
	slots  map[string]catalog.KeySlot
	chosen values.BindingRule
}

func (p *Prototype) projectBindingKeyboard(state bindingMatrixState, matrix catalog.KeyMatrix, layout values.KeyboardSpec, params values.Map, chosen values.BindingRule) values.KeyboardSpec {
	projection := matrixProjection{state: state, layout: layout, params: params, chosen: chosen, slots: map[string]catalog.KeySlot{}}
	for _, slot := range matrix.Layer(state.Prefix) {
		projection.slots[slot.Key] = slot
	}
	board, _ := values.DecodeKeyboard(layout)
	physical := map[string]bool{}
	for i, row := range board.Rows {
		var keys []values.KeyboardKey
		for _, key := range row.Keys {
			if !p.settings.Bool("bindingMatrix.showModifiers", true) && values.Args(key.Facts).Bool("modifier", false) {
				continue
			}
			physical[projection.stroke(key)] = true
			keys = append(keys, projection.keycap(key))
		}
		board.Rows[i].Keys = keys
	}
	for _, slot := range matrix.Layer(state.Prefix) {
		if !physical[slot.Key] {
			board.OtherKeys = append(board.OtherKeys, projection.keycap(values.KeyboardKey{Key: slot.Key, Legend: slot.Key}))
			physical[slot.Key] = true
		}
	}
	if state.Key != "" && !physical[state.Key] {
		board.OtherKeys = append(board.OtherKeys, projection.keycap(values.KeyboardKey{Key: state.Key, Legend: state.Key}))
	}
	// Header controls are ordinary caller-authored actions.
	raw, _ := json.Marshal(params["controls"])
	_ = json.Unmarshal(raw, &board.Actions)
	return board
}

func (p matrixProjection) stroke(cap values.KeyboardKey) string {
	if values.Args(cap.Facts).Bool("modifier", false) {
		return cap.Key
	}
	// Only physical layout keys receive a selected layer. OtherKeys already
	// carry their complete canonical stroke, including modifiers.
	physical := false
	for _, row := range p.layout.Rows {
		for _, key := range row.Keys {
			physical = physical || key.Key == cap.Key
		}
	}
	if !physical {
		return cap.Key
	}
	key := cap.Key
	if len(p.state.Modifiers) == 1 && p.state.Modifiers[0] == "shift" && cap.ShiftedKey != "" {
		return cap.ShiftedKey
	}
	// Layout data supplies protocol order, independent of activation order.
	var modifiers []string
	for _, row := range p.layout.Rows {
		for _, item := range row.Keys {
			if values.Args(item.Facts).Bool("modifier", false) && slices.Contains(p.state.Modifiers, item.Key) {
				modifiers = append(modifiers, item.Key)
			}
		}
	}
	return strings.Join(append(modifiers, key), "+")
}

func (p matrixProjection) keycap(cap values.KeyboardKey) values.KeyboardKey {
	stroke := p.stroke(cap)
	slot := p.slots[stroke]
	bound := matrixKeyOccupied(p.state, stroke)
	cap.State, cap.Badge = p.availability(slot, bound)
	if p.state.View == "actions" {
		cap.State, cap.Badge = p.actionState(cap.Key)
	}
	if p.state.Probe {
		cap.State = "dimmed"
		if slices.Contains(catalog.StrokeKeys(p.state.Key, p.layout), cap.Key) || cap.Key == p.state.Key {
			cap.State = "depressed"
		}
	}
	if slices.Contains(p.state.Modifiers, cap.Key) {
		cap.State = "depressed"
	}
	states, _ := p.params["states"].(values.Map)
	style, _ := states[cap.State].(values.Map)
	cap.Tone = values.Args(style).String("tone", cap.Tone)
	cap.BgTone = values.Args(style).String("bgTone", cap.BgTone)
	cap.Facts = maps.Clone(cap.Facts)
	if cap.Facts == nil {
		cap.Facts = values.Map{}
	}
	maps.Copy(cap.Facts, values.Map{"key": cap.Key, "stroke": stroke, "bound": bound, "hasPrefix": len(slot.Children) > 0, "selected": stroke == p.state.Key})
	if stroke == p.state.Key {
		cap.Sublabel = "•"
	} else if cap.ShiftedKey != "" {
		cap.Sublabel = cap.ShiftedKey
	}
	if slices.Contains(p.state.Modifiers, "shift") && cap.ShiftedKey != "" {
		cap.Legend = cap.ShiftedKey
	}
	if len(cap.Actions) == 0 {
		cap.Actions = matrixKeyActions(p.params["keyActions"], stroke)
	}
	return cap
}

func (p matrixProjection) availability(slot catalog.KeySlot, bound bool) (string, string) {
	state := "highlighted"
	if bound {
		state = "dimmed"
	}
	if p.state.View == "used" {
		state = "dimmed"
		if bound {
			state = "highlighted"
		}
	}
	if len(slot.Children) > 0 {
		return "prefix", "▸" + strconv.Itoa(len(slot.Children))
	}
	return state, ""
}

func (p matrixProjection) actionState(key string) (string, string) {
	var steps []string
	for i, stroke := range p.chosen.Keys {
		if slices.Contains(catalog.StrokeKeys(stroke, p.layout), key) {
			steps = append(steps, strconv.Itoa(i+1))
		}
	}
	if len(steps) > 0 {
		return "highlighted", strings.Join(steps, ",")
	}
	return "dimmed", ""
}

func matrixKeyActions(raw any, key string) []values.KeyboardAction {
	encoded, _ := json.Marshal(raw)
	var actions []values.KeyboardAction
	_ = json.Unmarshal(encoded, &actions)
	for i := range actions {
		actions[i].Command.Args = maps.Clone(actions[i].Command.Args)
		if actions[i].Command.Args == nil {
			actions[i].Command.Args = values.Args{}
		}
		actions[i].Command.Args["key"] = key
	}
	return actions
}

// Class declarations remain one inspectable row, using the dispatch matcher.
func matrixCombos(matrix catalog.KeyMatrix, key string, layout values.KeyboardSpec) []values.BindingRule {
	out := matrix.Combos(key, layout)
	for _, rule := range matrix.Rules() {
		if rule.Class != "" && actions.KeyClass(rule.Class).Matches(values.KeyEvent{Key: key}) {
			out = append(out, rule)
		}
	}
	return out
}

func matrixKeyOccupied(state bindingMatrixState, key string) bool {
	for _, rule := range state.Rules {
		if rule.Unbind {
			continue
		}
		if len(state.Prefix) == 0 && rule.Class != "" && actions.KeyClass(rule.Class).Matches(values.KeyEvent{Key: key}) {
			return true
		}
		if len(rule.Keys) == len(state.Prefix)+1 && slices.Equal(rule.Keys[:len(state.Prefix)], state.Prefix) && rule.Keys[len(state.Prefix)] == key {
			return true
		}
	}
	return false
}
