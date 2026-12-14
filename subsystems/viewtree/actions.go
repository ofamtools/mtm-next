package viewtree

import (
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/ui"
)

// Action is one command declared by a projected ViewNode.
type Action struct {
	Label, Context string
	Command        values.Command
}

// ActionsAt lists the actions declared by a node and its descendants.
func (vt ViewTree) ActionsAt(id string) []Action {
	root := vt.Root()
	node := root.Find(id)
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
	return actions
}
