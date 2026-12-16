package values

import (
	"encoding/json"
	"fmt"
	"slices"
)

// SegmentedControl is one button of several segments over a route
// parameter: each segment sets Param to its value in place, the segment
// holding the current value is active, and More opens a further choice. Any
// region declares one in its "segments" view param.
type SegmentedControl struct {
	Param string    `json:"param"`
	Items []Segment `json:"items"`
	// Default is the active value while the route does not set Param.
	Default string         `json:"default,omitempty"`
	More    *SegmentAction `json:"more,omitempty"`
}

// Segment is one choice of a SegmentedControl.
type Segment struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
}

// SegmentAction is a trailing action of a SegmentedControl.
type SegmentAction struct {
	Label   string `json:"label"`
	Key     string `json:"key,omitempty"`
	Command string `json:"command"`
	Args    Map    `json:"args,omitempty"`
}

// SegmentSetVerb is the verb a segment runs: it sets the route parameter in
// place, so the page keeps its regions, focus and drafts.
const SegmentSetVerb = "query.setParameter"

// DecodeSegmentedControl reads the "segments" view param.
func DecodeSegmentedControl(params Map) (SegmentedControl, bool) {
	raw, ok := params["segments"]
	if !ok || raw == nil {
		return SegmentedControl{}, false
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return SegmentedControl{}, false
	}
	var control SegmentedControl
	if err := json.Unmarshal(encoded, &control); err != nil || control.Param == "" || len(control.Items) == 0 {
		return SegmentedControl{}, false
	}
	return control, true
}

// Value is the parameter's current value on route.
func (c SegmentedControl) Value(route Route) string {
	if value, ok := route.Params[c.Param]; ok && value != nil {
		return fmt.Sprint(value)
	}
	return c.Default
}

// Active is the index of the segment holding route's value, or -1 when the
// value is one only More reaches.
func (c SegmentedControl) Active(route Route) int {
	value := c.Value(route)
	return slices.IndexFunc(c.Items, func(s Segment) bool { return s.Value == value })
}

// Command sets the parameter to segment's value.
func (c SegmentedControl) Command(segment Segment) Command {
	return Command{Verb: SegmentSetVerb, Args: Args{"parameter": c.Param, "value": segment.Value}}
}

// Cycle is the command that moves dir segments from the active one,
// wrapping at either end.
func (c SegmentedControl) Cycle(route Route, dir int) Command {
	return c.Command(c.Items[cycleIndex(max(0, c.Active(route)), dir, len(c.Items))])
}

// PageSegments finds the first segmented control a region of page declares.
func (p Page) PageSegments() (SegmentedControl, bool) {
	for _, region := range p.regions {
		if control, ok := DecodeSegmentedControl(region.viewParams); ok {
			return control, true
		}
	}
	return SegmentedControl{}, false
}
