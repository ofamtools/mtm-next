package mcpui

import (
	"errors"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// Undo tool names: take back one change set (or back to it) and redo it.
const (
	ToolUndo = "data.undo"
	ToolRedo = "data.redo"
)

// UndoArgs are the arguments of data.undo.
type UndoArgs struct {
	ChangeSet int64  `json:"changeSet"`
	To        bool   `json:"to,omitempty"`
	OnLater   string `json:"onLater,omitempty"`
	By        string `json:"by,omitempty"`
}

// RedoArgs are the arguments of data.redo.
type RedoArgs struct {
	ChangeSet int64  `json:"changeSet"`
	OnLater   string `json:"onLater,omitempty"`
	By        string `json:"by,omitempty"`
}

// UndoToolResult is what data.undo and data.redo return: one result per
// change set written (several for to), each with what it kept.
type UndoToolResult struct {
	Results []data.UndoResult `json:"results"`
}

type undoOpArgs struct {
	UndoArgs
	Op string `json:"op,omitempty"`
}

func (d *DataTools) applyUndo(actor core.Actor, args undoOpArgs) (*UndoToolResult, error) {
	if args.ChangeSet <= 0 {
		return nil, errors.New("changeSet is required")
	}
	who := agentActor(actor, args.By)
	var out []data.UndoResult
	var err error
	switch {
	case args.Op == "redo":
		var res data.UndoResult
		res, err = d.store.RedoChangeSetWith(args.ChangeSet, who, args.OnLater)
		out = []data.UndoResult{res}
	case args.To:
		out, err = d.store.UndoTo(args.ChangeSet, who, args.OnLater)
	default:
		var res data.UndoResult
		res, err = d.store.UndoChangeSetWith(args.ChangeSet, who, args.OnLater)
		out = []data.UndoResult{res}
	}
	if err != nil {
		return nil, err
	}
	return &UndoToolResult{Results: out}, nil
}
