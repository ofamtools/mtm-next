package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/ochazuke/core"
)

// ToolRetype is data.retype: change a record's type (kind).
const ToolRetype = "data.retype"

// RetypeArgs are the arguments of data.retype.
type RetypeArgs struct {
	Ref  json.RawMessage `json:"ref"`
	Kind string          `json:"kind"`
	By   string          `json:"by,omitempty"`
}

// Retype is data.retype.
func (d *DataTools) Retype(actor core.Actor, args RetypeArgs) (map[string]any, error) {
	ref, err := parseFlexibleRef(args.Ref)
	if err != nil {
		return nil, fmt.Errorf("ref: %w", err)
	}
	res, cs, err := d.store.Retype(ref, args.Kind, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}
