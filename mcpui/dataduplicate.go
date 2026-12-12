package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// ToolDuplicate is data.duplicate: copy a record into a new record of the
// same noun (the standard action record.duplicate).
const ToolDuplicate = "data.duplicate"

// DuplicateArgs are the arguments of data.duplicate.
type DuplicateArgs struct {
	Ref       json.RawMessage `json:"ref"`
	ID        string          `json:"id,omitempty"`
	Relations string          `json:"relations,omitempty"`
	By        string          `json:"by,omitempty"`
}

// Duplicate is data.duplicate.
func (d *DataTools) Duplicate(actor core.Actor, args DuplicateArgs) (map[string]any, error) {
	ref, err := parseFlexibleRef(args.Ref)
	if err != nil {
		return nil, fmt.Errorf("ref: %w", err)
	}
	res, cs, err := d.store.Duplicate(data.DuplicateInput{Ref: ref, ID: args.ID, Relations: args.Relations}, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}
