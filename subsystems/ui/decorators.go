package ui

import (
	"fmt"
	"reflect"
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
	Name       string
	Fn         func(rec values.Record) []ochazukeui.Badge
	Project    func(rec values.Record, params values.Map) []ochazukeui.Badge
	ReadsGraph bool
}

func (d DecoratorFunc) Key() string { return d.Name }

func (d DecoratorFunc) Decorate(rec values.Record) []ochazukeui.Badge {
	return d.project(rec, nil)
}

func (d DecoratorFunc) project(rec values.Record, params values.Map) []ochazukeui.Badge {
	if d.Project != nil {
		return d.Project(rec, params)
	}
	return d.Fn(rec)
}

func (d DecoratorFunc) DependsOnGraph() bool { return d.ReadsGraph }

// DecoratorRegistry maps decorator keys to RowDecorators.
type DecoratorRegistry struct {
	mu         sync.RWMutex
	decorators map[string]RowDecorator
	revision   uint64
}

// NewDecoratorRegistry returns a registry holding every built-in decorator.
func NewDecoratorRegistry() *DecoratorRegistry {
	r := &DecoratorRegistry{decorators: map[string]RowDecorator{}}
	r.Register(DecoratorFunc{Name: "flag_gutter", Project: flagGutter})
	r.Register(DecoratorFunc{Name: "status_badge", Project: collectionStatusBadges})
	r.Register(DecoratorFunc{Name: "lane_strip", Fn: laneStrip})
	r.Register(DecoratorFunc{Name: "lane_bars", Fn: laneBars})
	r.Register(DecoratorFunc{Name: "needs_me_strip", Fn: needsMeStrip})
	r.Register(DecoratorFunc{Name: "approval_badge", Fn: approvalBadge})
	r.Register(DecoratorFunc{Name: "dirty_gutter", Fn: dirtyGutter, ReadsGraph: true})
	r.Register(DecoratorFunc{Name: "verb_kind", Fn: verbKind})
	r.Register(DecoratorFunc{Name: "conflict_gutter", Fn: conflictGutter, ReadsGraph: true})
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
	return r.project(keys, rec, nil)
}

func (r *DecoratorRegistry) project(keys []string, rec values.Record, params values.Map) []ochazukeui.Badge {
	var out []ochazukeui.Badge
	if count := rec.VariantCount(); count > 1 {
		out = append(out, ochazukeui.Badge{Text: fmt.Sprintf("×%d", count), Tone: "accent"})
	}
	for _, k := range keys {
		if d, ok := r.Lookup(k); ok {
			if contextual, ok := d.(interface {
				project(values.Record, values.Map) []ochazukeui.Badge
			}); ok {
				out = append(out, contextual.project(rec, params)...)
			} else {
				out = append(out, d.Decorate(rec)...)
			}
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

func flagGutter(rec values.Record, params values.Map) []ochazukeui.Badge {
	args := values.Args(params)
	styles, _ := params["flagStyles"].(values.Map)
	var out []ochazukeui.Badge
	for _, row := range flagRows {
		rawStyle, _ := styles[row.On].(values.Map)
		style := values.Args(rawStyle)
		enabled := flagOn(rec.Field(row.Field), row.On)
		for _, name := range style.Strings("fields") {
			enabled = enabled || flagOn(rec.Field(name), row.On)
		}
		if enabled {
			text, tone := row.Text, row.Tone
			if args.Bool("distinctFlagStyling", true) {
				text, tone = style.String("glyph", text), style.String("tone", tone)
			}
			out = append(out, ochazukeui.Badge{Text: text, Tone: tone})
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

var dirtyGutterBadges = map[string]ochazukeui.Badge{
	"new":      {Text: "+", Tone: "success"},
	"dirty":    {Text: "●", Tone: "warning"},
	"conflict": {Text: "✕", Tone: "error"},
	"warning":  {Text: "⚠", Tone: "warning"},
}

func recordReaderOf(rec values.Record) any {
	if provider, ok := any(rec).(interface{ Reader() values.GraphReader }); ok {
		return provider.Reader()
	}
	return nil
}

func resolveSandboxStatus(reader any, ref values.Ref, facts values.Map) string {
	if source, ok := reader.(interface{ SandboxStatus(values.Ref) string }); ok {
		if status := strings.TrimSpace(source.SandboxStatus(ref)); status != "" {
			return status
		}
	}
	return strings.TrimSpace(values.Args(facts).String("sandboxStatus", ""))
}

func dirtyGutter(rec values.Record) []ochazukeui.Badge {
	status := strings.ToLower(resolveSandboxStatus(recordReaderOf(rec), rec.Ref(), rec.BindingFacts()))
	if badge, ok := dirtyGutterBadges[status]; ok {
		return []ochazukeui.Badge{badge}
	}
	return nil
}

func sliceLen(v any) int {
	if v == nil {
		return 0
	}
	switch s := v.(type) {
	case []any:
		return len(s)
	case []string:
		return len(s)
	case []values.Map:
		return len(s)
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice {
		return rv.Len()
	}
	return 0
}

func verbKind(rec values.Record) []ochazukeui.Badge {
	if n := sliceLen(rec.Field("composedOf").Value); n > 0 {
		return []ochazukeui.Badge{{Text: fmt.Sprintf("composed (%d)", n), Tone: "accent"}}
	}
	return []ochazukeui.Badge{{Text: "atomic", Tone: "muted"}}
}

var conflictGutterDefaults = map[string]ochazukeui.Badge{
	"collision": {Text: "✕ collision", Tone: "error"},
	"reserved":  {Text: "⛔ reserved", Tone: "error"},
	"error":     {Text: "✕ conflict", Tone: "error"},
	"critical":  {Text: "✕ conflict", Tone: "error"},
	"shadow":    {Text: "⚠ shadow", Tone: "warning"},
	"warning":   {Text: "⚠ warning", Tone: "warning"},
	"warn":      {Text: "⚠ warning", Tone: "warning"},
	"unbound":   {Text: "⊘ unbound", Tone: "muted"},
	"info":      {Text: "info", Tone: "info"},
	"muted":     {Text: "", Tone: "muted"},
}

func resolveBindingConflict(reader any, ref values.Ref, facts values.Map) (severity, label string) {
	if source, ok := reader.(interface {
		BindingConflictSeverity(values.Ref) (string, string)
	}); ok {
		sev, lbl := source.BindingConflictSeverity(ref)
		sev, lbl = strings.TrimSpace(sev), strings.TrimSpace(lbl)
		if sev != "" || lbl != "" {
			return sev, lbl
		}
	}
	args := values.Args(facts)
	return strings.TrimSpace(args.String("conflictSeverity", "")), strings.TrimSpace(args.String("conflictLabel", ""))
}

func conflictGutter(rec values.Record) []ochazukeui.Badge {
	severity, label := resolveBindingConflict(recordReaderOf(rec), rec.Ref(), rec.BindingFacts())
	if severity == "" && label == "" {
		return nil
	}
	def, known := conflictGutterDefaults[strings.ToLower(severity)]
	text := label
	if text == "" {
		text = def.Text
	}
	if text == "" {
		return nil
	}
	tone := def.Tone
	if !known {
		tone = inferConflictTone(text)
	}
	return []ochazukeui.Badge{{Text: text, Tone: tone}}
}

func inferConflictTone(label string) string {
	switch {
	case strings.HasPrefix(label, "✕"), strings.HasPrefix(label, "⛔"):
		return "error"
	case strings.HasPrefix(label, "⊘"):
		return "muted"
	default:
		return "warning"
	}
}
