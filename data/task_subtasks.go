package data

import (
	"cmp"
	"fmt"
	"strings"
)

// SubtasksHeading titles the section every agent-starting prompt carries for
// a task with subtasks.
const SubtasksHeading = "Subtasks (part of this request)"

// SubtasksImportance is the standing rule the section opens with: a task's
// subtasks are part of the request, not background.
const SubtasksImportance = "These subtasks are part of the owner's request — as important as the root task, often more. Treat each as a work item: read it, do it (or explicitly report why not), and report on each one."

// TaskSubtasks returns taskID's active (non-archived) descendants as a tree,
// in outline order; nil when the task has none.
func (s *Store) TaskSubtasks(taskID string) ([]TreeNode, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, nil
	}
	tree, err := s.TaskTree(false)
	if err != nil {
		return nil, err
	}
	return TreeChildrenByID(tree)[taskID], nil
}

// TreeChildrenByID indexes every node of tree by record id to its children.
func TreeChildrenByID(tree []TreeNode) map[string][]TreeNode {
	out := map[string][]TreeNode{}
	var walk func(list []TreeNode)
	walk = func(list []TreeNode) {
		for _, n := range list {
			if len(n.Children) > 0 {
				out[n.Record.ID] = n.Children
			}
			walk(n.Children)
		}
	}
	walk(tree)
	return out
}

// PruneTreeNodes returns nodes without every node drop matches, along with
// everything under it.
func PruneTreeNodes(nodes []TreeNode, drop func(Record) bool) []TreeNode {
	var out []TreeNode
	for _, n := range nodes {
		if drop(n.Record) {
			continue
		}
		n.Children = PruneTreeNodes(n.Children, drop)
		out = append(out, n)
	}
	return out
}

// FormatSubtasksSection renders the subtasks section under a heading of
// level (for example "##"): the importance rule, then every subtask with its
// work status, title, ref and description, nested children indented. It is
// "" when there are no subtasks. Every prompt that hands a task to an agent
// uses this one renderer.
func FormatSubtasksSection(level string, nodes []TreeNode) string {
	if len(nodes) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n%s\n", level, SubtasksHeading, SubtasksImportance)
	writeSubtaskNodes(&b, nodes, 0)
	return b.String()
}

func writeSubtaskNodes(b *strings.Builder, nodes []TreeNode, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, n := range nodes {
		rec := n.Record
		// An unset workStatus reads as the task schema's default, todo.
		status := cmp.Or(strings.TrimSpace(rec.Text("workStatus")), "todo")
		title := cmp.Or(strings.TrimSpace(rec.Text("title")), "(untitled)")
		fmt.Fprintf(b, "%s- [%s] %s (`task:%s`)\n", indent, status, title, rec.ID)
		if desc := strings.TrimSpace(cmp.Or(rec.Text("description"), rec.Text("body"))); desc != "" {
			for _, line := range strings.Split(desc, "\n") {
				if strings.TrimSpace(line) == "" {
					b.WriteString("\n")
					continue
				}
				fmt.Fprintf(b, "%s  %s\n", indent, line)
			}
		}
		writeSubtaskNodes(b, n.Children, depth+1)
	}
}

// HasSubtasksSection reports whether prompt already carries the section.
func HasSubtasksSection(prompt string) bool {
	return strings.Contains(prompt, " "+SubtasksHeading+"\n")
}

// WithSubtasks appends taskID's subtasks section to prompt. A blank prompt,
// a prompt that already carries the section, and a task with no subtasks
// come back unchanged.
func (s *Store) WithSubtasks(prompt, taskID string) (string, error) {
	if strings.TrimSpace(prompt) == "" || HasSubtasksSection(prompt) {
		return prompt, nil
	}
	nodes, err := s.TaskSubtasks(taskID)
	if err != nil || len(nodes) == 0 {
		return prompt, err
	}
	return strings.TrimRight(prompt, "\n") + "\n\n" + FormatSubtasksSection("##", nodes), nil
}
