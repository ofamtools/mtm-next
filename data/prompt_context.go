package data

import (
	"slices"
	"strings"
	"unicode"

	"ofam.dev/ochazuke/core"
)

// Prompt context is the block of context items every prompt that starts or
// hands work to an agent carries. Which items go in is data: a set of context
// marks joined with "+" ("context+pinned+starred", "official", "pinned",
// ...), or "none". The context tag marks curated records of any kind.
// Legacy official records and pinned/starred records can also be selected.
const (
	PromptContextNone    = "none"
	PromptContextDefault = "context+official+pinned+starred"
	// PromptContextHeading opens the block; a prompt that already holds it
	// is not given a second copy.
	PromptContextHeading = "## Project Context"
	// legacyPromptContextHeading is the heading earlier prompts carried.
	legacyPromptContextHeading = "## Official Project Context"
)

// ParsePromptContextSet splits a prompt-context set into its marks. Blank
// gives the default set; "none" gives no marks.
func ParsePromptContextSet(set string) []string {
	set = strings.ToLower(strings.TrimSpace(set))
	if set == "" {
		set = PromptContextDefault
	}
	var marks []string
	for _, f := range strings.FieldsFunc(set, func(r rune) bool { return r == '+' || r == ',' || r == '|' || unicode.IsSpace(r) }) {
		if f == PromptContextNone {
			return nil
		}
		if !slices.Contains(marks, f) {
			marks = append(marks, f)
		}
	}
	return marks
}

// PromptContextMarks returns the marks rec carries: its true bool fields,
// the inline context tag, "starred" when starred, and "pinned" when workspacePinned.
func PromptContextMarks(rec Record, workspacePinned bool) map[string]bool {
	marks := map[string]bool{}
	for _, fields := range []map[string]any{rec.Fields, rec.Local} {
		for k := range fields {
			if rec.Bool(k) {
				marks[strings.ToLower(k)] = true
			}
		}
	}
	if tags, ok := rec.Value("tags"); ok && slices.ContainsFunc(contextTagValues(tags), isContextTag) {
		marks["context"] = true
	}
	if rec.IsStarred() {
		marks["starred"] = true
	}
	if workspacePinned {
		marks["pinned"] = true
	}
	return marks
}

func isContextTag(tag any) bool {
	if ref, ok := AsRef(tag); ok {
		return ref == (core.Ref{Kind: KindTag, ID: "context"})
	}
	text, ok := tag.(string)
	return ok && NormalizeTagName(text) == "context"
}

func contextTagValues(value any) []any {
	switch tags := value.(type) {
	case []any:
		return tags
	case []string:
		out := make([]any, len(tags))
		for i, tag := range tags {
			out[i] = tag
		}
		return out
	case []core.Ref:
		out := make([]any, len(tags))
		for i, tag := range tags {
			out[i] = tag
		}
		return out
	default:
		return nil
	}
}

// WithoutCuratedContextTag removes the inline form of the context tag.
func WithoutCuratedContextTag(tags any) []any {
	return slices.DeleteFunc(slices.Clone(contextTagValues(tags)), isContextTag)
}

// PromptContextRecords returns active records of the root project that carry
// any mark in set. An empty project selects unassociated workspace records.
func (s *Store) PromptContextRecords(projectID, set string) ([]Record, error) {
	marks := ParsePromptContextSet(set)
	if len(marks) == 0 {
		return nil, nil
	}
	candidates, err := s.promptContextCandidates(projectID)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	tagged, err := s.Related(core.Ref{Kind: KindTag, ID: "context"}, RelTag, Incoming)
	if err != nil {
		return nil, err
	}
	curated := make(map[core.Ref]bool, len(tagged))
	for _, rel := range tagged {
		curated[rel.From] = true
	}
	pinned, err := s.Related(WorkspaceRef, RelPinned, Outgoing)
	if err != nil {
		return nil, err
	}
	pins := make(map[core.Ref]bool, len(pinned))
	for _, rel := range pinned {
		pins[rel.To] = true
	}
	var out []Record
	for _, rec := range candidates {
		if rec.IsArchived() {
			continue
		}
		have := PromptContextMarks(rec, pins[rec.Ref()])
		have["context"] = have["context"] || curated[rec.Ref()]
		if slices.ContainsFunc(marks, func(m string) bool { return have[m] }) {
			out = append(out, rec)
		}
	}
	return out, s.OrderRecords(KindContext, out)
}

func (s *Store) promptContextCandidates(projectID string) ([]Record, error) {
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		scope, err := s.ProjectScope(s.RootProjectID(projectID), nil, false)
		if err != nil {
			return nil, err
		}
		return s.projectPromptContextCandidates(scope)
	}
	res, err := s.Query(Query{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(res.Items, func(rec Record) bool {
		_, task := rec.RefField("task")
		_, pane := rec.RefField("pane")
		return task || pane
	}), nil
}

func (s *Store) projectPromptContextCandidates(scope ProjectScope) ([]Record, error) {
	out := append(slices.Clone(scope.Tasks), scope.Panes...)
	seen := make(map[core.Ref]bool, len(out))
	for _, rec := range out {
		seen[rec.Ref()] = true
	}
	for _, schema := range s.Registry().List() {
		items, err := s.ProjectRecords(scope, schema.Kind, false)
		if err != nil {
			return nil, err
		}
		for _, rec := range items {
			if !seen[rec.Ref()] {
				seen[rec.Ref()] = true
				out = append(out, rec)
			}
		}
	}
	return out, nil
}

// workspacePinnedIDs are the IDs of the records of kind the workspace pins.
func (s *Store) workspacePinnedIDs(kind string) (map[string]bool, error) {
	recs, err := s.RelatedRecords(WorkspaceRef, RelPinned, Outgoing)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, rec := range recs {
		if rec.Kind == kind {
			out[rec.ID] = true
		}
	}
	return out, nil
}

// PromptContextBlock renders the prompt-context block of projectID for set;
// "" when no item matches.
func (s *Store) PromptContextBlock(projectID, set string) (string, error) {
	recs, err := s.PromptContextRecords(projectID, set)
	if err != nil {
		return "", err
	}
	return s.FormatProjectContextMarkdown(recs), nil
}

// HasPromptContext reports whether prompt already carries a context block.
func HasPromptContext(prompt string) bool {
	for _, h := range []string{PromptContextHeading, legacyPromptContextHeading} {
		if strings.HasPrefix(prompt, h+"\n") || strings.Contains(prompt, "\n"+h+"\n") {
			return true
		}
	}
	return false
}

// WithPromptContext is the one composer every agent-starting prompt goes
// through: it puts projectID's prompt-context block for set ahead of prompt.
// A blank prompt, a prompt that already holds a block, and a set or project
// with no matching items come back unchanged.
func (s *Store) WithPromptContext(prompt, projectID, set string) (string, error) {
	if strings.TrimSpace(prompt) == "" || HasPromptContext(prompt) {
		return prompt, nil
	}
	block, err := s.PromptContextBlock(projectID, set)
	if err != nil || block == "" {
		return prompt, err
	}
	return strings.TrimRight(block, "\n") + "\n\n" + prompt, nil
}
