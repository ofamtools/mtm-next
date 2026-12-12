package mcpui

import (
	"fmt"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
)

// Task lineage MCP tool names.
const (
	ToolTaskRewrite = "task." + data.TaskTypeRewrite
	ToolTaskSplit   = "task." + data.TaskTypeSplit
	ToolTaskJoin    = "task." + data.TaskTypeJoin
)

type taskRewriteArgs struct {
	Pane     string `json:"pane,omitempty"`
	SourceID string `json:"sourceID"`
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	By       string `json:"by,omitempty"`
}

type taskSplitArgs struct {
	Pane     string               `json:"pane,omitempty"`
	SourceID string               `json:"sourceID"`
	Parts    []data.TaskSplitPart `json:"parts"`
	By       string               `json:"by,omitempty"`
}

type taskJoinArgs struct {
	Pane      string   `json:"pane,omitempty"`
	SourceIDs []string `json:"sourceIDs"`
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	By        string   `json:"by,omitempty"`
}

type taskLineageArgs struct {
	Op        string               `json:"op,omitempty"`
	Pane      string               `json:"pane,omitempty"`
	SourceID  string               `json:"sourceID,omitempty"`
	SourceIDs []string             `json:"sourceIDs,omitempty"`
	Title     string               `json:"title,omitempty"`
	Body      string               `json:"body,omitempty"`
	Parts     []data.TaskSplitPart `json:"parts,omitempty"`
	By        string               `json:"by,omitempty"`
}

type taskLineageResult struct {
	Task  *data.Record  `json:"task,omitempty"`
	Tasks []data.Record `json:"tasks,omitempty"`
}

func (t *TaskTools) runLineage(actor core.Actor, args taskLineageArgs) (taskLineageResult, error) {
	var result taskLineageResult
	settings, err := agentcfg.LoadLineageSettings(t.ConfigDir)
	if err != nil {
		return result, fmt.Errorf("lineage settings: %w", err)
	}
	refiner, err := agentcfg.LoadRefinerSettings(t.ConfigDir)
	if err != nil {
		return result, fmt.Errorf("refiner settings: %w", err)
	}
	opts := settings.Options(refiner.FoldOriginals, args.Pane)
	who := agentActor(actor, args.By)
	switch args.Op {
	case data.TaskTypeRewrite:
		result.Task, err = t.store.RewriteTask(args.SourceID, args.Title, args.Body, who, opts)
	case data.TaskTypeSplit:
		result.Tasks, err = t.store.SplitTask(args.SourceID, args.Parts, who, opts)
	case data.TaskTypeJoin:
		result.Task, err = t.store.JoinTasks(args.SourceIDs, args.Title, args.Body, who, opts)
	default:
		return result, fmt.Errorf("unknown task lineage op %q", args.Op)
	}
	return result, err
}
