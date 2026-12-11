package values

import (
	"encoding/json"
	"slices"
)

// ChangeResult describes an applied history change without exposing storage types.
// A zero revision means there was no change to apply.
type ChangeResult struct {
	summary string
	refs    []Ref
	rev     int64
}

func NewChangeResult(summary string, refs []Ref, rev int64) ChangeResult {
	return ChangeResult{summary: summary, refs: slices.Clone(refs), rev: rev}
}

func (r ChangeResult) Summary() string { return r.summary }
func (r ChangeResult) Refs() []Ref     { return slices.Clone(r.refs) }
func (r ChangeResult) Rev() int64      { return r.rev }

// MarshalJSON exposes the complete result to command and MCP callers.
func (r ChangeResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(Map{"summary": r.Summary(), "refs": r.Refs(), "rev": r.Rev()})
}
