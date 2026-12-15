package values

import (
	"encoding/json"
	"fmt"
)

// KeyboardSpec is an authored physical layout and its current presentation.
// Rows and additional keys are data; the component supplies no named layout.
type KeyboardSpec struct {
	Rows      []KeyboardRow    `json:"rows"`
	OtherKeys []KeyboardKey    `json:"otherKeys,omitempty"`
	KeyWidth  int              `json:"keyWidth,omitempty"`
	Actions   []KeyboardAction `json:"actions,omitempty"`
}

// KeyboardRow positions equal-width keycaps after an optional cell offset.
type KeyboardRow struct {
	Offset int           `json:"offset,omitempty"`
	Keys   []KeyboardKey `json:"keys"`
}

// KeyboardKey contains presentation and ordinary interaction data for a cap.
type KeyboardKey struct {
	Key        string           `json:"key"`
	ShiftedKey string           `json:"shiftedKey,omitempty"`
	Legend     string           `json:"legend,omitempty"`
	State      string           `json:"state,omitempty"`
	Badge      string           `json:"badge,omitempty"`
	Sublabel   string           `json:"sublabel,omitempty"`
	Tone       string           `json:"tone,omitempty"`
	BgTone     string           `json:"bgTone,omitempty"`
	Facts      Map              `json:"facts,omitempty"`
	Actions    []KeyboardAction `json:"actions,omitempty"`
}

// KeyboardAction carries any caller-authored command without interpreting it.
type KeyboardAction struct {
	Label   string  `json:"label"`
	Command Command `json:"command"`
}

// DecodeKeyboard accepts the same JSON shape from typed and authored inputs.
// Decoding copies containers, so later presentation edits cannot mutate a
// caller's layout, facts, or command arguments.
func DecodeKeyboard(raw any) (KeyboardSpec, error) {
	if raw == nil {
		return KeyboardSpec{}, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return KeyboardSpec{}, fmt.Errorf("keyboard: %w", err)
	}
	var spec KeyboardSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return KeyboardSpec{}, fmt.Errorf("keyboard: %w", err)
	}
	return spec, nil
}
