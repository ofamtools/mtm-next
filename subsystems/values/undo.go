package values

import (
	"encoding/json"
	"strconv"
	"time"
)

// UndoScope restricts undo lookup to changes directly related to the active screen.
type UndoScope struct {
	Refs      map[Ref]bool
	Kinds     map[string]bool
	Global    bool
	ChangeSet int64
}

// UndoFieldDiff describes one field, record, or relation change that undoing
// a change set will revert, pairing the live current value with the value it
// will be reset to.
type UndoFieldDiff struct {
	Ref          Ref    `json:"ref"`
	RecordTitle  string `json:"recordTitle,omitempty"`
	Op           string `json:"op"`
	Field        string `json:"field,omitempty"`
	CurrentValue string `json:"currentValue"`
	ResetToValue string `json:"resetToValue"`
}

// UndoPreview summarizes the change set selected for undo together with every
// live before/after diff, or explains why an off-screen change set was skipped.
type UndoPreview struct {
	ChangeSet      int64           `json:"changeSet"`
	Action         string          `json:"action,omitempty"`
	Summary        string          `json:"summary,omitempty"`
	CreatedAt      time.Time       `json:"createdAt,omitzero"`
	RecordCount    int             `json:"recordCount"`
	Changes        []UndoFieldDiff `json:"changes,omitempty"`
	SkippedSummary string          `json:"skippedSummary,omitempty"`
}

// Int64 returns key as int64 or fallback when absent.
func (a Args) Int64(key string, fallback int64) int64 {
	if a == nil {
		return fallback
	}
	switch v := a[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return fallback
}

// UndoScope collects every record ref and active collection noun kind shown on
// the active screen layer so undo only targets changes directly related to what
// is currently on screen.
func (s Screen) UndoScope() UndoScope {
	scope := UndoScope{
		Refs:  map[Ref]bool{},
		Kinds: map[string]bool{},
	}
	if s.layers.Depth() == 0 {
		return scope
	}
	collectPageUndoScope(s.Top().Page(), &scope)
	return scope
}

func collectPageUndoScope(page Page, scope *UndoScope) {
	addRef := func(ref Ref) {
		if !ref.IsZero() {
			scope.Refs[ref] = true
		}
	}
	addKind := func(kind string) {
		if kind != "" {
			scope.Kinds[kind] = true
		}
	}
	addRef(page.record.Ref())
	if page.route.Ref != nil {
		addRef(*page.route.Ref)
	}
	addRef(page.tabSubject)

	for _, r := range page.regions {
		if r.HasInnerTabs() {
			addRef(r.innerScope)
			if child, ok := r.InnerTabs().ActivePage(); ok {
				collectPageUndoScope(child, scope)
			}
		}
		if rec, ok := r.Selected(); ok {
			addRef(rec.Ref())
		}
		if r.Kind() == RegionTerminal && r.PaneID() != "" {
			addRef(Ref{Kind: "pane", ID: r.PaneID()})
		}
		if r.Kind() != RegionList && r.Kind() != RegionNav {
			continue
		}
		for _, item := range r.nav.VisibleItems().Items() {
			addRef(item.Ref())
		}
		for _, kind := range r.undoCollectionKinds(page.route) {
			addKind(kind)
		}
	}
}

func (r Region) undoCollectionKinds(route Route) []string {
	switch r.source.From {
	case SourceQuery:
		kind := r.source.Kind
		if kind == "" {
			kind = Args(route.Params).String("kind", "")
		}
		if kind == "" && route.SetSpec != nil {
			kind = route.SetSpec.Kind
		}
		if kind != "" {
			return []string{kind}
		}
	case SourceRelated:
		if r.source.Kind != "" {
			return []string{r.source.Kind}
		}
	case SourcePanes:
		if r.source.Panes != nil {
			return []string{r.source.Panes.paneKind()}
		}
		return []string{"pane"}
	case SourcePaneCollection:
		if Args(route.Params).Bool("children", false) {
			if r.source.Panes != nil {
				return []string{r.source.Panes.paneKind()}
			}
			return []string{"pane"}
		}
		if kind := Args(route.Params).String("kind", ""); kind != "" {
			return []string{kind}
		}
	case SourceKinds:
		return r.source.KindsForRoute(route)
	case SourcePages:
		return []string{"page"}
	case SourceNone:
		if r.Follows() != "" && r.FollowMode() == FollowDebounced && r.preview.shownKind != "" {
			return []string{r.preview.shownKind}
		}
	}
	return nil
}
