package mcpui

import (
	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// ToolDeriveLinks runs the nouns' link rules over the stored records.
const ToolDeriveLinks = "data.derive_links"

// DeriveLinksArgs are the arguments of data.derive_links.
type DeriveLinksArgs struct {
	Kinds           []string `json:"kinds,omitempty"`
	IncludeArchived bool     `json:"includeArchived,omitempty"`
	DryRun          bool     `json:"dryRun,omitempty"`
	List            bool     `json:"list,omitempty"`
	By              string   `json:"by,omitempty"`
}

// DeriveLinks runs the link rules (data.Store.DeriveLinks).
func (d *DataTools) DeriveLinks(actor core.Actor, args DeriveLinksArgs) (map[string]any, error) {
	res, err := d.store.DeriveLinks(data.DeriveLinksOptions{Kinds: args.Kinds, IncludeArchived: args.IncludeArchived, DryRun: args.DryRun}, actor)
	if err != nil {
		return nil, err
	}
	if !args.List {
		res.Relations, res.Records = nil, nil
	}
	return map[string]any{"result": res}, nil
}
