package values

import (
	"fmt"
	"slices"
	"strings"
)

const (
	ContentKindText     = "text"
	ContentKindBadge    = "badge"
	ContentKindField    = "field"
	ContentKindDivider  = "divider"
	ContentKindRow      = "row"
	ViewKeyContentStack = "content-stack"
)

// ContentItem is a pure JSON-serializable line primitive inside a LayoutNode
// or "content-stack" view (works identically across Pages, Cards, and Chips).
type ContentItem struct {
	Kind     string        `json:"kind"`               // "text", "badge", "field", "divider", "row"
	Text     string        `json:"text,omitempty"`     // static text or {{field}} template
	Label    string        `json:"label,omitempty"`    // optional label for "field" or "divider"
	Field    string        `json:"field,omitempty"`    // field name for "field" (e.g. "workStatus")
	Tone     string        `json:"tone,omitempty"`     // "text", "muted", "accent", "info", "success", "warning", "error"
	Bold     bool          `json:"bold,omitempty"`     // bold styling for text/heading
	Children []ContentItem `json:"children,omitempty"` // for Kind == "row" (inline horizontal line)
}

var validContentKinds = map[string]string{
	ContentKindText: ContentKindText, ContentKindBadge: ContentKindBadge,
	ContentKindField: ContentKindField, ContentKindDivider: ContentKindDivider, ContentKindRow: ContentKindRow,
}

func NormalizeContentKind(raw string) string {
	return validContentKinds[strings.ToLower(strings.TrimSpace(raw))]
}

func IsContentViewKey(viewKey string) bool {
	k := strings.ToLower(strings.TrimSpace(viewKey))
	return k == ViewKeyContentStack || validContentKinds[k] != "" && k != ContentKindRow
}

func (item ContentItem) Clone() ContentItem {
	out := item
	out.Children = cloneContentItems(item.Children)
	return out
}

func (item ContentItem) ToMap() Map {
	out := Map{"kind": item.Kind}
	for k, v := range map[string]string{"text": item.Text, "label": item.Label, "field": item.Field, "tone": item.Tone} {
		if v != "" {
			out[k] = v
		}
	}
	if item.Bold {
		out["bold"] = true
	}
	if len(item.Children) > 0 {
		out["children"] = ContentItemsToAny(item.Children)
	}
	return out
}

func (item ContentItem) EditableText() string {
	switch item.Kind {
	case ContentKindDivider:
		if item.Label != "" {
			return item.Label
		}
		return item.Text
	case ContentKindField:
		if item.Label != "" && item.Field != "" {
			return item.Label + ": " + item.Field
		}
		if item.Field != "" {
			return item.Field
		}
		return item.Label
	case ContentKindRow:
		for i := len(item.Children) - 1; i >= 0; i-- {
			if txt := item.Children[i].EditableText(); txt != "" {
				return txt
			}
		}
	}
	return item.Text
}

func ContentItemFromMap(m Map) (ContentItem, error) {
	if m == nil {
		return ContentItem{}, fmt.Errorf("values: nil content item map")
	}
	args := Args(m)
	rawKind := args.String("kind", ContentKindText)
	kind := NormalizeContentKind(rawKind)
	if kind == "" {
		return ContentItem{}, fmt.Errorf("values: unknown content item kind %q", rawKind)
	}
	item := ContentItem{
		Kind: kind, Text: args.String("text", ""), Label: args.String("label", ""),
		Field: args.String("field", ""), Tone: strings.TrimSpace(args.String("tone", "")), Bold: args.Bool("bold", false),
	}
	if rawKids, ok := m["children"]; ok && rawKids != nil {
		kids, err := DecodeContentItems(rawKids)
		if err != nil {
			return ContentItem{}, err
		}
		item.Children = kids
	}
	return item, nil
}

func ContentItemsToAny(items []ContentItem) []any {
	if len(items) == 0 {
		return nil
	}
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item.ToMap()
	}
	return out
}

func DecodeContentItems(raw any) ([]ContentItem, error) {
	switch list := raw.(type) {
	case nil:
		return nil, nil
	case []ContentItem:
		return cloneContentItems(list), nil
	case []Map:
		out := make([]ContentItem, 0, len(list))
		for _, m := range list {
			item, err := ContentItemFromMap(m)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, nil
	case []any:
		out := make([]ContentItem, 0, len(list))
		for _, entry := range list {
			switch v := entry.(type) {
			case ContentItem:
				out = append(out, v.Clone())
			case Map:
				item, err := ContentItemFromMap(v)
				if err != nil {
					return nil, err
				}
				out = append(out, item)
			default:
				return nil, fmt.Errorf("values: content item must be an object, got %T", entry)
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("values: content items must be a list, got %T", raw)
	}
}

func cloneContentItems(items []ContentItem) []ContentItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]ContentItem, len(items))
	for i, item := range items {
		out[i] = item.Clone()
	}
	return out
}

// HydrateNodeContentItems synchronizes Items, ViewKey, and ViewParams when
// loading a LayoutNode from layoutTree, template.root, or PageConfig.
func HydrateNodeContentItems(n *LayoutNode) {
	if n == nil || !n.IsLeaf() {
		return
	}
	if len(n.Items) > 0 {
		if n.ViewKey == "" || n.ViewKey == ViewKeyContentStack {
			syncNodeContent(n)
		}
		return
	}
	switch k := strings.ToLower(strings.TrimSpace(n.ViewKey)); k {
	case ViewKeyContentStack:
		if items, err := DecodeContentItems(n.ViewParams["items"]); err == nil && len(items) > 0 {
			n.Items = items
		}
	case ContentKindText, ContentKindBadge, ContentKindField, ContentKindDivider:
		args := Args(n.ViewParams)
		n.Items = []ContentItem{{
			Kind: k, Text: args.String("text", ""), Label: args.String("label", ""),
			Field: args.String("field", ""), Tone: strings.TrimSpace(args.String("tone", "")), Bold: args.Bool("bold", false),
		}}
	}
}

func syncNodeContent(n *LayoutNode) {
	if n.ViewParams != nil {
		n.ViewParams = CopyJSONMap(n.ViewParams)
		for _, k := range []string{"items", "text", "label", "field", "tone", "bold"} {
			delete(n.ViewParams, k)
		}
	}
	if len(n.Items) == 0 {
		if IsContentViewKey(n.ViewKey) {
			n.ViewKey = ""
		}
		if len(n.ViewParams) == 0 {
			n.ViewParams = nil
		}
		return
	}
	n.ViewKey, n.ViewRef, n.TemplateRef = ViewKeyContentStack, "", ""
	if n.ViewParams == nil {
		n.ViewParams = Map{}
	}
	n.ViewParams["items"] = ContentItemsToAny(n.Items)
}

func (c LayoutCanvas) editContentItems(fn func([]ContentItem) []ContentItem) LayoutCanvas {
	return c.updateFocusedLeaf(func(n *LayoutNode) {
		HydrateNodeContentItems(n)
		n.Items = fn(cloneContentItems(n.Items))
		syncNodeContent(n)
	})
}

func (c LayoutCanvas) AppendContentItem(item ContentItem) LayoutCanvas {
	clean := item.Clone()
	if clean.Kind = NormalizeContentKind(item.Kind); clean.Kind == "" {
		clean.Kind = ContentKindText
	}
	return c.editContentItems(func(items []ContentItem) []ContentItem { return append(items, clean) })
}

func (c LayoutCanvas) UpdateLastContentItem(text, tone string) LayoutCanvas {
	return c.UpdateContentItem(-1, text, tone)
}

func (c LayoutCanvas) UpdateContentItem(index int, text, tone string) LayoutCanvas {
	return c.editContentItems(func(items []ContentItem) []ContentItem {
		if len(items) == 0 {
			return items
		}
		applyContentItemEdit(&items[resolveContentIndex(len(items), index)], text, tone)
		return items
	})
}

func (c LayoutCanvas) RemoveContentItem(index int) LayoutCanvas {
	return c.editContentItems(func(items []ContentItem) []ContentItem {
		if len(items) == 0 {
			return items
		}
		idx := resolveContentIndex(len(items), index)
		return slices.Delete(items, idx, idx+1)
	})
}

func (c LayoutCanvas) MoveContentItem(index, delta int) LayoutCanvas {
	if delta == 0 {
		return c.Clone()
	}
	return c.editContentItems(func(items []ContentItem) []ContentItem {
		if len(items) <= 1 {
			return items
		}
		idx := resolveContentIndex(len(items), index)
		target := max(0, min(idx+delta, len(items)-1))
		if target == idx {
			return items
		}
		moved := items[idx]
		return slices.Insert(slices.Delete(items, idx, idx+1), target, moved)
	})
}

func resolveContentIndex(n, index int) int {
	if index < 0 || index >= n {
		return n - 1
	}
	return index
}

func applyContentItemEdit(item *ContentItem, text, tone string) {
	if t := strings.TrimSpace(tone); t != "" {
		item.Tone = t
	}
	switch item.Kind {
	case ContentKindDivider:
		item.Label = text
	case ContentKindField:
		if lbl, fld, ok := strings.Cut(text, ":"); ok {
			item.Label, item.Field = strings.TrimSpace(lbl), strings.TrimSpace(fld)
		} else {
			item.Field = strings.TrimSpace(text)
		}
	case ContentKindRow:
		if len(item.Children) > 0 {
			applyContentItemEdit(&item.Children[len(item.Children)-1], text, tone)
			return
		}
		item.Text = text
	default:
		item.Text = text
	}
}
