package mcpui

import (
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

const (
	ToolWorkIdeaMark     = "work.idea.mark"
	ToolWorkIdeaPromote  = "work.idea.promote"
	ToolWorkMarkReviewed = "work.mark_reviewed"
)

// WorkIdeaTools is the command bridge for task ideas and owner review. UI,
// CLI and MCP all use the same atomic Store mutations.
type WorkIdeaTools struct{ store *data.Store }

func NewWorkIdeaTools(store *data.Store) *WorkIdeaTools { return &WorkIdeaTools{store: store} }

type WorkIdeaArgs struct {
	ID  string   `json:"id,omitempty"`
	IDs []string `json:"ids,omitempty"`
}

type workIdeaOpArgs struct {
	WorkIdeaArgs
	Op string `json:"op,omitempty"`
}

type WorkIdeaResult struct {
	Tasks     []data.Record   `json:"tasks,omitempty"`
	ChangeSet *data.ChangeSet `json:"changeSet,omitempty"`
}

func (t *WorkIdeaTools) run(actor core.Actor, args workIdeaOpArgs) (WorkIdeaResult, error) {
	var result WorkIdeaResult
	if t.store == nil {
		return result, fmt.Errorf("store unavailable")
	}
	ids := append([]string{}, args.IDs...)
	if args.ID != "" {
		ids = append(ids, args.ID)
	}
	var refs []core.Ref
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(id), data.KindTask+":"))
		if id == "" || strings.Contains(id, ":") {
			return result, fmt.Errorf("expected task IDs")
		}
		if !seen[id] {
			refs = append(refs, core.Ref{Kind: data.KindTask, ID: id})
			seen[id] = true
		}
	}
	if len(refs) == 0 {
		return result, fmt.Errorf("id or ids is required")
	}
	var err error
	switch args.Op {
	case "mark":
		result.ChangeSet, err = t.store.ToggleTaskIdeas(refs, actor)
	case "mark_reviewed":
		result.ChangeSet, err = t.store.MarkWorkReviewed(refs, time.Now().UTC(), actor)
	case "promote":
		for _, ref := range refs {
			task, e := t.store.PromoteTaskIdea(ref.ID, actor)
			if e != nil {
				return result, e
			}
			result.Tasks = append(result.Tasks, *task)
		}
	default:
		return result, fmt.Errorf("unknown work op %q", args.Op)
	}
	return result, err
}
