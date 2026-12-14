package viewtree

import (
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// ViewTree is the compiled UI projection handed from ui.Project(screen) to rendering.Paint(tree, target).
type ViewTree struct {
	root         ui.ViewNode
	focusID      string
	contextChain []core.ContextFrame
	warnings     []string
	screen       values.Screen
}

// New constructs a ViewTree result object.
func New(root ui.ViewNode, focusID string, chain []core.ContextFrame, warnings []string, screen values.Screen) ViewTree {
	return ViewTree{
		root:         root,
		focusID:      focusID,
		contextChain: slices.Clone(chain),
		warnings:     slices.Clone(warnings),
		screen:       screen,
	}
}

func (vt ViewTree) Root() ui.ViewNode                 { return vt.root }
func (vt ViewTree) FocusID() string                   { return vt.focusID }
func (vt ViewTree) ContextChain() []core.ContextFrame { return slices.Clone(vt.contextChain) }
func (vt ViewTree) Warnings() []string                { return slices.Clone(vt.warnings) }
func (vt ViewTree) Screen() values.Screen             { return vt.screen }

// FocusedPropertyOrder finds the property list that owns the projected focus.
func (vt ViewTree) FocusedPropertyOrder() (values.Ref, []string) {
	var find func(ui.ViewNode) (values.Ref, []string)
	find = func(node ui.ViewNode) (values.Ref, []string) {
		names, hasOrder := node.Props["propertyOrder"].([]string)
		if hasOrder && node.Ref != nil && (vt.focusID == node.ID || strings.HasPrefix(vt.focusID, node.ID+"/")) {
			return values.Ref{Kind: node.Ref.Kind, ID: node.Ref.ID}, names
		}
		for _, child := range node.Children {
			if ref, order := find(child); !ref.IsZero() {
				return ref, order
			}
		}
		return values.Ref{}, nil
	}
	return find(vt.root)
}

// Nodes returns a flat slice of every ViewNode in the tree (pre-order).
func (vt ViewTree) Nodes() []ui.ViewNode {
	var out []ui.ViewNode
	var walk func(n ui.ViewNode)
	walk = func(n ui.ViewNode) {
		out = append(out, n)
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(vt.root)
	return out
}
