package viewtree

import (
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// Action is one command declared by a projected ViewNode.
type Action struct {
	Label, Context string
	Command        values.Command
}

// ActionsAt lists the actions declared by a node and its descendants, plus any
// sibling outline-header actions on the enclosing focus region.
func (vt ViewTree) ActionsAt(id string) []Action {
	root := vt.Root()
	node, region := findNodeAndRegion(&root, id, nil)
	if node == nil {
		return nil
	}
	var actions []Action
	var walk func(ui.ViewNode)
	walk = func(node ui.ViewNode) {
		props := values.Args(node.Props)
		context := props.String("href", props.String("markdown", node.Title))
		for _, action := range node.Actions {
			actions = append(actions, Action{Label: action.Label, Context: context,
				Command: values.Command{Verb: action.Command, Args: values.Args(action.Args)},
			})
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(*node)
	if region != nil && node.Facts["focusRegion"] != true {
		headerID := region.ID + "/outline-header"
		if id != headerID && !strings.HasPrefix(id, headerID+"/") {
			for _, child := range region.Children {
				if child.ID == headerID {
					walk(child)
					break
				}
			}
		}
	}
	return actions
}

func findNodeAndRegion(node *ui.ViewNode, id string, enclosing *ui.ViewNode) (*ui.ViewNode, *ui.ViewNode) {
	if node.ID == id {
		return node, enclosing
	}
	nextRegion := enclosing
	if node.Facts["focusRegion"] == true {
		nextRegion = node
	}
	for i := range node.Children {
		if found, region := findNodeAndRegion(&node.Children[i], id, nextRegion); found != nil {
			return found, region
		}
	}
	return nil, nil
}
