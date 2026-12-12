package ui

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"ofam.dev/mtm-next/subsystems/values"
	ochazukeui "ofam.dev/ochazuke/ui"
)

// RowDecorator turns one record into the badges drawn beside its row.
type RowDecorator interface {
	Key() string
	Decorate(rec values.Record) []ochazukeui.Badge
}

// DecoratorFunc adapts a plain function into a RowDecorator.
type DecoratorFunc struct {
	Name string
	Fn   func(rec values.Record) []ochazukeui.Badge
}

func (d DecoratorFunc) Key() string { return d.Name }

func (d DecoratorFunc) Decorate(rec values.Record) []ochazukeui.Badge { return d.Fn(rec) }

// DecoratorRegistry maps decorator keys to RowDecorators.
type DecoratorRegistry struct {
	mu         sync.RWMutex
	decorators map[string]RowDecorator
	revision   uint64
}

// NewDecoratorRegistry returns a registry holding every built-in decorator.
func NewDecoratorRegistry() *DecoratorRegistry {
	r := &DecoratorRegistry{decorators: map[string]RowDecorator{}}
	r.Register(DecoratorFunc{Name: "flag_gutter", Fn: flagGutter})
	r.Register(DecoratorFunc{Name: "lane_strip", Fn: laneStrip})
	r.Register(DecoratorFunc{Name: "lane_bars", Fn: laneBars})
	r.Register(DecoratorFunc{Name: "needs_me_strip", Fn: needsMeStrip})
	r.Register(DecoratorFunc{Name: "approval_badge", Fn: approvalBadge})
	return r
}

// Register adds or replaces a decorator under its Key.
func (r *DecoratorRegistry) Register(d RowDecorator) {
	r.mu.Lock()
	r.decorators[d.Key()] = d
	r.revision++
	r.mu.Unlock()
}

// Revision returns the current decorator registry mutation counter.
func (r *DecoratorRegistry) Revision() uint64 {
	r.mu.RLock()
	rev := r.revision
	r.mu.RUnlock()
	return rev
}

// Lookup returns the decorator registered under key.
func (r *DecoratorRegistry) Lookup(key string) (RowDecorator, bool) {
	r.mu.RLock()
	d, ok := r.decorators[key]
	r.mu.RUnlock()
	return d, ok
}

// Keys lists every registered decorator key, sorted.
func (r *DecoratorRegistry) Keys() []string {
	r.mu.RLock()
	keys := make([]string, 0, len(r.decorators))
	for k := range r.decorators {
		keys = append(keys, k)
	}
	r.mu.RUnlock()
	sort.Strings(keys)
	return keys
}

// Decorate runs the named decorators in order and concatenates their badges.
// A key with no decorator adds nothing.
func (r *DecoratorRegistry) Decorate(keys []string, rec values.Record) []ochazukeui.Badge {
	var out []ochazukeui.Badge
	for _, k := range keys {
		if d, ok := r.Lookup(k); ok {
			out = append(out, d.Decorate(rec)...)
		}
	}
	return out
}

func badgeText(badges []ochazukeui.Badge) string {
	parts := make([]string, len(badges))
	for i, b := range badges {
		parts[i] = b.Text
	}
	return strings.Join(parts, " ")
}

func badgeTone(badges []ochazukeui.Badge) string {
	if len(badges) == 0 {
		return ""
	}
	return badges[0].Tone
}

// flagRow is one workspace flag the flag gutter draws when the record's
// property holds On (or the bool true).
type flagRow struct {
	Field, On, Text, Tone string
}

var flagRows = []flagRow{
	{Field: "starStatus", On: "starred", Text: "★", Tone: "status.starred"},
	{Field: "pinStatus", On: "pinned", Text: "▲", Tone: "status.pinned"},
	{Field: "markStatus", On: "marked", Text: "●", Tone: "info"},
	{Field: "archiveStatus", On: "archived", Text: "▣", Tone: "status.archived"},
}

func flagOn(f values.Field, on string) bool {
	if b, ok := f.AsBool(); ok {
		return b
	}
	return f.DisplayText() == on
}

func flagGutter(rec values.Record) []ochazukeui.Badge {
	var out []ochazukeui.Badge
	for _, row := range flagRows {
		if flagOn(rec.Field(row.Field), row.On) {
			out = append(out, ochazukeui.Badge{Text: row.Text, Tone: row.Tone})
		}
	}
	if !rec.Field("snoozedUntil").IsZero() {
		out = append(out, ochazukeui.Badge{Text: "", Tone: "status.snoozed"})
	}
	return out
}

func laneStrip(rec values.Record) []ochazukeui.Badge {
	status := rec.Field("laneStatus").DisplayText()
	if status == "" {
		return nil
	}
	return []ochazukeui.Badge{{Text: status, Tone: "status." + status}}
}

func numberField(rec values.Record, name string) (float64, bool) {
	switch v := rec.Field(name).Value.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

// laneProgress reads done/total counts, or a progress fraction (0..1 or 0..100).
func laneProgress(rec values.Record) (done, total float64, ok bool) {
	if d, okD := numberField(rec, "done"); okD {
		if t, okT := numberField(rec, "total"); okT && t > 0 {
			return d, t, true
		}
	}
	p, okP := numberField(rec, "progress")
	if !okP {
		return 0, 0, false
	}
	if p > 1 {
		p /= 100
	}
	return p * 4, 4, true
}

const laneBarCells = 4

func laneBars(rec values.Record) []ochazukeui.Badge {
	done, total, ok := laneProgress(rec)
	if !ok {
		return nil
	}
	filled := int(done / total * laneBarCells)
	filled = max(0, min(laneBarCells, filled))
	bar := strings.Repeat("▰", filled) + strings.Repeat("▱", laneBarCells-filled)
	tone := "info"
	if done >= total {
		tone = "success"
	}
	return []ochazukeui.Badge{{Text: fmt.Sprintf("%s %g/%g", bar, done, total), Tone: tone}}
}

// needsMeStates maps an agentState value that waits on the owner to its tone.
var needsMeStates = map[string]string{"needs_input": "status.needs_you", "blocked": "status.blocked"}

func needsMeStrip(rec values.Record) []ochazukeui.Badge {
	if b, ok := rec.Field("needsMe").AsBool(); ok && b {
		return []ochazukeui.Badge{{Text: "needs you", Tone: "status.needs_you"}}
	}
	if tone, ok := needsMeStates[rec.Field("agentState").DisplayText()]; ok {
		return []ochazukeui.Badge{{Text: "needs you", Tone: tone}}
	}
	return nil
}

func approvalBadge(rec values.Record) []ochazukeui.Badge {
	item := values.PresentApprovalItem(rec.WithReader(nil))
	if item.Handled && item.Verdict != "" {
		return []ochazukeui.Badge{{Text: item.Verdict, Tone: item.VerdictTone}}
	}
	return []ochazukeui.Badge{{Text: item.Risk, Tone: item.RiskTone}}
}
