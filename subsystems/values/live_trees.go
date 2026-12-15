package values

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// TreeLivenessSpec names record properties and optional settings for a tree view.
type TreeLivenessSpec struct {
	EnabledSetting      string   `json:"enabledSetting,omitempty"`
	ParentFields        []string `json:"parentFields"`
	StatusField         string   `json:"statusField"`
	ActiveStatuses      []string `json:"activeStatuses"`
	RecentStatuses      []string `json:"recentStatuses"`
	RecentWindow        string   `json:"recentWindow"`
	RecentWindowSetting string   `json:"recentWindowSetting,omitempty"`
	TimestampFields     []string `json:"timestampFields,omitempty"`
}

// TreeLivenessConfig is a resolved policy for grouping and evaluating records.
type TreeLivenessConfig struct {
	Enabled         bool
	ParentFields    []string
	StatusField     string
	ActiveStatuses  []string
	RecentStatuses  []string
	RecentWindow    time.Duration
	TimestampFields []string
}

// Config resolves a declared policy against the current settings.
func (s TreeLivenessSpec) Config(settings SettingsReader) TreeLivenessConfig {
	enabled, window := true, s.RecentWindow
	if settings != nil {
		if s.EnabledSetting != "" {
			enabled = settings.Bool(s.EnabledSetting, enabled)
		}
		if s.RecentWindowSetting != "" {
			window = settings.String(s.RecentWindowSetting, window)
		}
	}
	duration, err := time.ParseDuration(strings.TrimSpace(window))
	if err != nil {
		duration = 30 * time.Minute
	}
	return TreeLivenessConfig{
		Enabled: enabled, ParentFields: s.ParentFields, StatusField: s.StatusField,
		ActiveStatuses: s.ActiveStatuses, RecentStatuses: s.RecentStatuses,
		RecentWindow: duration, TimestampFields: s.TimestampFields,
	}
}

// RecordTree contains one root and its descendants in depth-first order.
type RecordTree struct {
	Root      Record
	Children  []Record
	HasActive bool
	Latest    time.Time
}

// All returns the root followed by its descendants.
func (t RecordTree) All() []Record {
	return append([]Record{t.Root}, t.Children...)
}

// GroupRecordTrees keeps sibling order from records and retains each record
// once. Missing parents and cycles each get a root.
func GroupRecordTrees(records []Record, parentFields []string) []RecordTree {
	byRef := make(map[Ref]Record, len(records))
	var refs []Ref
	for _, rec := range records {
		ref := rec.Ref()
		if _, found := byRef[ref]; !found {
			byRef[ref] = rec
			refs = append(refs, ref)
		}
	}
	parents := make(map[Ref]Ref, len(refs))
	children := make(map[Ref][]Ref, len(refs))
	for _, ref := range refs {
		parent := recordTreeParent(byRef[ref], parentFields)
		if _, found := byRef[parent]; found && !parent.IsZero() && parent != ref {
			parents[ref] = parent
			children[parent] = append(children[parent], ref)
		}
	}

	var trees []RecordTree
	visited := make(map[Ref]bool, len(refs))
	addTree := func(root Ref) {
		tree := RecordTree{Root: byRef[root]}
		stack := []Ref{root}
		for len(stack) > 0 {
			last := len(stack) - 1
			ref := stack[last]
			stack = stack[:last]
			if visited[ref] {
				continue
			}
			visited[ref] = true
			if ref != root {
				tree.Children = append(tree.Children, byRef[ref])
			}
			for i := len(children[ref]) - 1; i >= 0; i-- {
				stack = append(stack, children[ref][i])
			}
		}
		trees = append(trees, tree)
	}
	for _, ref := range refs {
		if parents[ref].IsZero() {
			addTree(ref)
		}
	}
	// Any unvisited component contains a cycle. Start within it so that
	// branches into the cycle stay together in the same tree.
	for _, ref := range refs {
		if visited[ref] {
			continue
		}
		path := map[Ref]bool{}
		for !path[ref] {
			path[ref] = true
			ref = parents[ref]
		}
		addTree(ref)
	}
	return trees
}

func recordTreeParent(rec Record, fields []string) Ref {
	for _, field := range fields {
		if field == "" {
			continue
		}
		value := rec.Field(field)
		if ref, ok := value.AsRef(); ok && !ref.IsZero() {
			return ref
		}
		if id, ok := value.Value.(string); ok {
			if id = strings.TrimSpace(id); id != "" {
				return Ref{Kind: rec.Kind(), ID: id}
			}
		}
	}
	return Ref{}
}

// FilterLiveTrees evaluates whole trees, using now for the recency window.
func FilterLiveTrees(records []Record, cfg TreeLivenessConfig, now time.Time) []RecordTree {
	trees := GroupRecordTrees(records, cfg.ParentFields)
	fields := cfg.TimestampFields
	if len(fields) == 0 {
		fields = []string{"updatedAt", "createdAt"}
	}
	active, recent := treeStatuses(cfg.ActiveStatuses), treeStatuses(cfg.RecentStatuses)
	out := trees[:0]
	for _, tree := range trees {
		var hasRecent bool
		for _, member := range tree.All() {
			status := strings.ToLower(strings.TrimSpace(member.Field(cfg.StatusField).DisplayText()))
			at, _ := firstRecordTime(member, fields)
			if at.After(tree.Latest) {
				tree.Latest = at
			}
			tree.HasActive = tree.HasActive || active[status]
			hasRecent = hasRecent || (recent[status] && !at.IsZero() && now.Sub(at) <= cfg.RecentWindow)
		}
		if !cfg.Enabled || tree.HasActive || hasRecent {
			out = append(out, tree)
		}
	}
	slices.SortStableFunc(out, func(a, b RecordTree) int {
		if a.HasActive != b.HasActive {
			if a.HasActive {
				return -1
			}
			return 1
		}
		if diff := b.Latest.Compare(a.Latest); diff != 0 {
			return diff
		}
		return cmp.Compare(a.Root.Title(), b.Root.Title())
	})
	return out
}

func treeStatuses(statuses []string) map[string]bool {
	set := make(map[string]bool, len(statuses))
	for _, status := range statuses {
		set[strings.ToLower(strings.TrimSpace(status))] = true
	}
	return set
}

// FlattenRecordTrees returns each tree's root followed by its descendants.
func FlattenRecordTrees(trees []RecordTree) []Record {
	var records []Record
	for _, tree := range trees {
		records = append(records, tree.Root)
		records = append(records, tree.Children...)
	}
	return records
}

// ExpandRecordTrees includes the complete trees that contain related seeds.
func ExpandRecordTrees(records []Record, parentFields []string, reader GraphReader) []Record {
	return expandRecordTrees(records, parentFields, reader, map[string][]Record{})
}

func expandRecordTrees(records []Record, parentFields []string, reader GraphReader, candidates map[string][]Record) []Record {
	if len(records) == 0 || len(parentFields) == 0 || reader == nil {
		return records
	}
	seeds := make(map[Ref]bool, len(records))
	for _, rec := range records {
		seeds[rec.Ref()] = true
	}
	pool := slices.Clone(records)
	kinds := map[string]bool{}
	for _, rec := range records {
		kind := rec.Kind()
		if kinds[kind] {
			continue
		}
		kinds[kind] = true
		rows, cached := candidates[kind]
		if !cached {
			set, err := reader.Query(QuerySpec{Kind: kind, SortBy: "title", IncludeArchived: true})
			if err == nil {
				rows = set.Items()
			}
			candidates[kind] = rows
		}
		pool = append(pool, rows...)
	}
	var matched []RecordTree
	for _, tree := range GroupRecordTrees(pool, parentFields) {
		if seeds[tree.Root.Ref()] || slices.ContainsFunc(tree.Children, func(rec Record) bool { return seeds[rec.Ref()] }) {
			matched = append(matched, tree)
		}
	}
	return FlattenRecordTrees(matched)
}
