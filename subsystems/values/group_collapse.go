package values

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// DefaultCollapsed reports whether this group starts collapsed when no
// per-group override is active.
func (g Group) DefaultCollapsed() bool { return g.collapsed }

// Unread reports whether this group carries an unread signal.
func (g Group) Unread() bool { return g.unread }

// WithHeader returns a copy carrying header as the group's own record.
func (g Group) WithHeader(header Record) Group { g.header = header; return g }

// WithCollapsed returns a copy declaring its default collapsed state.
func (g Group) WithCollapsed(collapsed bool) Group { g.collapsed = collapsed; return g }

// WithUnread returns a copy declaring its unread indicator.
func (g Group) WithUnread(unread bool) Group { g.unread = unread; return g }

// WithSection returns a copy belonging to section.
func (g Group) WithSection(section string) Group { g.section = section; return g }

// WithTone returns a copy styled with tone.
func (g Group) WithTone(tone string) Group { g.tone = tone; return g }

// GroupBy partitions the set by a field or transformed field value in source order.
func (s RecordSet) GroupBy(expr string) []Group {
	return s.groupBy(expr, time.Now())
}

func (s RecordSet) groupBy(expr string, now time.Time) []Group {
	fn, field := ParseGroupExpr(expr)
	buckets := map[string][]Record{}
	headers := map[string]Record{}
	labels := map[string]string{}
	var order []string
	for _, rec := range s.items {
		key := groupLabel(fn, rec.Field(field), now)
		if _, ok := buckets[key]; !ok {
			order = append(order, key)
			labels[key] = key
			if header := groupHeaderRecord(s.reader, fn, field, rec); !header.Ref().IsZero() {
				headers[key] = header
				if title := strings.TrimSpace(header.HumanTitle()); title != "" && title != header.Ref().String() {
					labels[key] = title
				}
			}
		}
		buckets[key] = append(buckets[key], rec)
	}
	out := make([]Group, 0, len(order))
	for _, key := range order {
		g := NewGroup(labels[key], NewRecordSet(buckets[key], s.reader))
		g.header = headers[key]
		out = append(out, g)
	}
	return out
}

func groupHeaderRecord(reader GraphReader, fn, field string, rec Record) Record {
	if (fn != "" && fn != "exact") || reader == nil {
		return Record{}
	}
	ref, ok := rec.Field(field).AsRef()
	if !ok || ref.IsZero() {
		return Record{}
	}
	header, err := reader.Load(ref)
	if err != nil {
		return Record{}
	}
	return header
}

func collapsedGroupRef(label string) Ref {
	return Ref{Kind: "group", ID: label}
}

// IsCollapsedGroupRow reports whether rec is a collapsed group summary row.
func IsCollapsedGroupRow(rec Record) bool {
	collapsed, _ := rec.Field("groupCollapsed").AsBool()
	return collapsed && rec.Kind() == "group"
}

// CollapsedGroupLabel returns the group label represented by a collapsed group row.
func CollapsedGroupLabel(rec Record) (string, bool) {
	if !IsCollapsedGroupRow(rec) {
		return "", false
	}
	label := rec.Field("groupLabel").DisplayText()
	return label, label != ""
}

// CollapsedGroupTitle returns the display title for a collapsed group row.
func CollapsedGroupTitle(group Group) string {
	if header := group.Header(); !header.Ref().IsZero() {
		if title := strings.TrimSpace(header.HumanTitle()); title != "" && title != header.Ref().String() {
			return title
		}
		if title := strings.TrimSpace(header.Title()); title != "" && title != header.Ref().String() {
			return title
		}
	}
	if sec := group.Section(); sec != "" && sec != group.Label {
		return strings.TrimPrefix(group.Label, sec+" / ")
	}
	return group.Label
}

// GroupCollapsed reports whether groups collapse to one line by default.
func (n Nav) GroupCollapsed() bool { return n.groupCollapsed }

// WithGroupCollapsed sets whether groups collapse by default and clears per-group overrides.
func (n Nav) WithGroupCollapsed(collapsed bool) Nav {
	selected, _ := n.Selected()
	n.groupCollapsed = collapsed
	n.collapsed = nil
	return n.rebuild().restoreSelection(selected.Ref())
}

// WithDefaultGroupCollapsed configures the default collapsed state restored by ClearQuery.
func (n Nav) WithDefaultGroupCollapsed(collapsed bool) Nav {
	n.defaultGroupCollapsed = collapsed
	return n.WithGroupCollapsed(collapsed)
}

// GroupForLabel returns the visible group matching label.
func (n Nav) GroupForLabel(label string) (Group, bool) {
	for _, group := range n.visibleGroups {
		if group.Label == label {
			return group, true
		}
	}
	return Group{}, false
}

// OnCollapsedGroup reports whether the cursor sits on a collapsed group summary row.
func (n Nav) OnCollapsedGroup() bool {
	rec, ok := n.Selected()
	return ok && IsCollapsedGroupRow(rec)
}

// CanToggleGroup reports whether the cursor is on a collapsed group row or a grouped record.
func (n Nav) CanToggleGroup() bool {
	_, ok := n.selectedGroup()
	return ok
}

// ToggleGroup expands or collapses one group without affecting its peers.
func (n Nav) ToggleGroup(label string) Nav {
	if label == "" {
		var ok bool
		label, ok = n.selectedGroup()
		if !ok {
			return n
		}
	}
	wasExpanded := n.GroupExpanded(label)
	if n.collapsed == nil {
		n.collapsed = make(map[string]bool)
	} else {
		n.collapsed = maps.Clone(n.collapsed)
	}
	n.collapsed[label] = wasExpanded
	n = n.rebuild()
	if !wasExpanded {
		if ref, ok := n.groupRowTarget(label); ok {
			return n.restoreSelection(ref)
		}
	}
	return n.restoreSelection(collapsedGroupRef(label))
}

// groupRowRecord is the selectable row of a group: its one-line summary when
// collapsed, or its heading when open. Both share one ref, so the cursor
// stays put when the row folds either way.
func (n Nav) groupRowRecord(group Group, collapsed bool) Record {
	title := CollapsedGroupTitle(group)
	count := group.ChildCount()
	if first, ok := group.Items.First(); ok && n.IsProjectHeader(first) {
		title = strings.ToUpper(group.Label)
		count = n.ProjectPaneCount(first.Ref())
	}
	display := fmt.Sprintf("%s (%d)", title, count)
	fields := Map{
		"title":          display,
		"groupRow":       true,
		"groupLabel":     group.Label,
		"groupTitle":     title,
		"groupCount":     count,
		"groupCollapsed": collapsed,
		"groupUnread":    group.unread,
		"action":         Command{Verb: "list.toggleGroup", Args: Args{"label": group.Label}},
	}
	route := Route{}
	if header := group.Header(); !header.Ref().IsZero() {
		fields["groupHeaderRef"] = header.Ref()
		if r := header.DefaultRoute(); r.View != "" {
			route = r
		}
	}
	return NewRecord(collapsedGroupRef(group.Label), Schema{Kind: "group"}, fields, nil, nil).WithDefaultRoute(route)
}

func recordOwnUnread(rec Record) bool {
	if rec.Ref().IsZero() {
		return false
	}
	if unread, ok := rec.Field("unread").AsBool(); ok && unread {
		return true
	}
	return rec.Field("readStatus").DisplayText() == "unread"
}

// CollapsedGroupGutter projects the unread dot (when unread) and ONLY the
// group item's own flags/glyphs. Child item flags are never aggregated.
func (n Nav) CollapsedGroupGutter(group Group) []ChoiceOption {
	header := group.Header()
	if header.Ref().IsZero() {
		if first, ok := group.Items.First(); ok && n.IsProjectHeader(first) {
			header = first
		}
	}
	var out []ChoiceOption
	unread := group.unread
	if !unread && !header.Ref().IsZero() {
		if n.panes != nil {
			unread = n.panes.config.Rank.IsUnread(header)
		} else {
			unread = recordOwnUnread(header)
		}
	}
	if unread {
		glyph, tone := "●", "info"
		if n.panes != nil {
			for _, mark := range n.panes.config.Gutter {
				if mark.Signal == "unread" && mark.Glyph != "" {
					glyph, tone = mark.Glyph, mark.Tone
					break
				}
			}
		}
		out = append(out, ChoiceOption{Label: glyph, Tone: tone})
	}
	if header.Ref().IsZero() {
		return out
	}
	if n.panes != nil {
		rank := n.panes.config.Rank
		for _, mark := range n.panes.config.Gutter {
			if mark.Signal == "pinned" && rank.IsPinned(header) && mark.Glyph != "" {
				out = append(out, ChoiceOption{Label: mark.Glyph, Tone: mark.Tone})
			}
		}
		if glyph := n.PaneGlyph(header.Ref()); glyph != "" {
			out = append(out, ChoiceOption{Label: glyph, Tone: "accent"})
		} else if n.IsProjectHeader(header) {
			out = append(out, ChoiceOption{Label: "◈", Tone: group.Tone()})
		}
	}
	return out
}

func (n Nav) expandAllCollapsedMap() map[string]bool {
	if !slices.ContainsFunc(n.visibleGroups, func(g Group) bool { return g.collapsed }) {
		return nil
	}
	overrides := make(map[string]bool, len(n.visibleGroups))
	for _, g := range n.visibleGroups {
		if g.collapsed {
			overrides[g.Label] = false
		}
	}
	return overrides
}
