package mcpui

import (
	"encoding/json"
	"fmt"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// InheritFromArgs are the arguments of data.inherit_from.
type InheritFromArgs struct {
	Target       json.RawMessage `json:"target"`
	Source       json.RawMessage `json:"source"`
	Kinds        []string        `json:"kinds,omitempty"`
	ExcludeKinds []string        `json:"excludeKinds,omitempty"`
	Direction    string          `json:"direction,omitempty"`
	IncludeRefs  bool            `json:"includeRefs,omitempty"`
	Recursive    bool            `json:"recursive,omitempty"`
	Depth        int             `json:"depth,omitempty"`
	By           string          `json:"by,omitempty"`
}

// InheritFrom copies source's relations (and optionally ref fields) onto target.
func (d *DataTools) InheritFrom(actor core.Actor, args InheritFromArgs) (map[string]any, error) {
	target, err := parseFlexibleRef(args.Target)
	if err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	source, err := parseFlexibleRef(args.Source)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	res, cs, err := d.store.InheritFrom(target, source, data.InheritOptions{
		Kinds:        args.Kinds,
		ExcludeKinds: args.ExcludeKinds,
		Direction:    args.Direction,
		IncludeRefs:  args.IncludeRefs,
		Recursive:    args.Recursive,
		Depth:        args.Depth,
	}, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res, "changeSet": cs}, nil
}
