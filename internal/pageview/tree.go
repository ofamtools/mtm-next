package pageview

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/ui"
)

// Update modes for page tree mutations.
const (
	ModePrepend = "prepend"
	ModeAppend  = "append"
	ModeReplace = "replace"
	ModePatch   = "patch"
)

// Validate checks a ViewNode tree: every kind is supported and no ID is used twice.
func Validate(root ui.ViewNode) error {
	return config.ValidatePageNode(root)
}

// Encode turns a ViewNode tree into the plain JSON value stored in a page record's root field.
func Encode(root ui.ViewNode) (any, error) {
	return JSONValue(root)
}

// JSONValue converts v into the plain JSON value (maps, slices, scalars) a record field stores.
func JSONValue(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(b, &out)
	return out, err
}

// Walk visits n and every descendant in pre-order.
func Walk(n *ui.ViewNode, visit func(*ui.ViewNode)) {
	visit(n)
	for i := range n.Children {
		Walk(&n.Children[i], visit)
	}
}

// IsContainer reports whether kind is a layout container that holds children directly.
func IsContainer(kind string) bool {
	switch kind {
	case ui.KindVStack, ui.KindHStack, ui.KindGrid, ui.KindScroll:
		return true
	}
	return false
}

// Replace swaps the node with the given ID for with, anywhere below n.
func Replace(n *ui.ViewNode, id string, with ui.ViewNode) bool {
	for i := range n.Children {
		if n.Children[i].ID == id {
			n.Children[i] = with
			return true
		}
		if Replace(&n.Children[i], id, with) {
			return true
		}
	}
	return false
}

// Insert places node at the top or bottom of root (or of the node named by targetID).
// A root that cannot hold children is wrapped in a vstack first.
func Insert(root *ui.ViewNode, node ui.ViewNode, mode, targetID string) error {
	parent := root
	if targetID != "" {
		if parent = root.Find(targetID); parent == nil {
			return fmt.Errorf("%w: no node with id %q on the page", data.ErrNotFound, targetID)
		}
	} else if !IsContainer(root.Kind) {
		*root = ui.ViewNode{Kind: ui.KindVStack, Gap: 1, Children: []ui.ViewNode{*root}}
		parent = root
	}
	if mode == ModePrepend {
		parent.Children = append([]ui.ViewNode{node}, parent.Children...)
	} else {
		parent.Children = append(parent.Children, node)
	}
	return nil
}

// ApplyUpdate applies a prepend, append, replace, or patch mutation to root.
// Cards inserted via prepend or append are marked unread.
func ApplyUpdate(root *ui.ViewNode, node ui.ViewNode, mode, targetID string) error {
	switch mode {
	case ModePrepend, ModeAppend:
		added := node
		if added.Kind == ui.KindCard {
			added.Unread = true
		}
		return Insert(root, added, mode, targetID)
	case ModeReplace:
		*root = node
		return nil
	case ModePatch:
		id := targetID
		if id == "" {
			id = node.ID
		}
		if id == "" {
			return errors.New("patch needs targetId, or a node with an id")
		}
		with := node
		if with.ID == "" {
			with.ID = id
		}
		if root.ID == id {
			*root = with
			return nil
		}
		if !Replace(root, id, with) {
			return fmt.Errorf("%w: no node with id %q on the page", data.ErrNotFound, id)
		}
		return nil
	default:
		return fmt.Errorf("mode %q is not one of prepend, append, replace, patch", mode)
	}
}

// PrependCards checks that none of the cards duplicate an existing node ID on
// root, then prepends them so cards[0] lands at the top in reading order.
func PrependCards(root *ui.ViewNode, cards []ui.ViewNode) error {
	for _, card := range cards {
		if root.Find(card.ID) != nil {
			return fmt.Errorf("the page already has a card with id %q", card.ID)
		}
	}
	for i := len(cards) - 1; i >= 0; i-- {
		if err := Insert(root, cards[i], ModePrepend, ""); err != nil {
			return err
		}
	}
	return nil
}

// UniqueSlug returns base if unused among siblings, or base-2, base-3, ... otherwise.
func UniqueSlug(base string, siblings []data.Record) string {
	slug := base
	for n := 2; slices.ContainsFunc(siblings, func(p data.Record) bool { return p.Text("slug") == slug }); n++ {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	return slug
}
