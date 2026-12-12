package mcpui

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// The generic property tools: the TUI's record.prop.set, .toggle and
// .cycle verbs (data.Store.ApplyPropOp) on any property of any record,
// universal ones included. data.prop.set with a null or empty value clears
// the property. Every data tool's over argument runs them on a list's
// members.
const (
	ToolPropSet    = "data.prop.set"
	ToolPropToggle = "data.prop.toggle"
	ToolPropCycle  = "data.prop.cycle"
)

// PropSetArgs are data.prop.set's arguments.
type PropSetArgs struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Prop  string `json:"prop,omitempty"`
	Value any    `json:"value,omitempty"`
	By    string `json:"by,omitempty"`
}

// PropToggleArgs are data.prop.toggle's arguments.
type PropToggleArgs struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Prop string `json:"prop,omitempty"`
	By   string `json:"by,omitempty"`
}

// PropCycleArgs are data.prop.cycle's arguments.
type PropCycleArgs struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Prop   string `json:"prop,omitempty"`
	Values []any  `json:"values,omitempty"`
	Dir    int    `json:"dir,omitempty"`
	By     string `json:"by,omitempty"`
}

// propArgs is every data.prop.* tool's arguments, as one tool reads them.
type propArgs struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Prop   string `json:"prop,omitempty"`
	Value  any    `json:"value,omitempty"`
	Values []any  `json:"values,omitempty"`
	Dir    int    `json:"dir,omitempty"`
	By     string `json:"by,omitempty"`
}

type propOpArgs struct {
	propArgs
	Op string `json:"op,omitempty"`
}

// applyProp runs one data.prop.* tool.
func (d *DataTools) applyProp(actor core.Actor, args propOpArgs) (map[string]any, error) {
	ref, err := needRef(args.Kind, args.ID)
	if err != nil {
		return nil, err
	}
	op := data.PropOp{Op: args.Op, Prop: strings.TrimSpace(args.Prop), Value: args.Value, Values: args.Values, Dir: args.Dir,
		Action: "record.prop." + args.Op}
	cs, changes, err := d.store.ApplyPropOp([]core.Ref{ref}, op, agentActor(actor, args.By))
	if err != nil {
		return nil, err
	}
	rec, err := d.store.Get(changes[0].Ref)
	if err != nil {
		return nil, fmt.Errorf("read back: %w", err)
	}
	return map[string]any{"record": rec, "changes": changes, "changeSet": cs}, nil
}
