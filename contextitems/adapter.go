package contextitems

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// CommandRunner runs argv directly, never through a shell.
type CommandRunner func(context.Context, []string) ([]byte, error)

// AdapterOutput is the same recursive value for every content source.
type AdapterOutput struct {
	Props     map[string]any      `json:"props,omitempty"`
	Relations []ExtractedRelation `json:"relations,omitempty"`
	Hydrated  bool                `json:"hydrated,omitempty"`
	Notes     []string            `json:"notes,omitempty"`
}

// ExtractedRelation carries candidate properties, not pre-created references.
type ExtractedRelation struct {
	Key        string         `json:"key"`
	Relation   string         `json:"relation"`
	TargetKind string         `json:"targetKind"`
	Props      map[string]any `json:"props"`
	Recurse    bool           `json:"recurse,omitempty"`
	Output     *AdapterOutput `json:"output,omitempty"`
}

// AdapterRequest describes a preview or selective application. Nil SelectedKeys
// selects everything; a non-nil empty slice selects nothing. Preview lets a UI
// apply exactly the displayed candidates without another external fetch.
type AdapterRequest struct {
	Target       string         `json:"target"`
	Pane         string         `json:"pane,omitempty"`
	Task         string         `json:"task,omitempty"`
	Project      string         `json:"project,omitempty"`
	DryRun       bool           `json:"dryRun,omitempty"`
	ForceHydrate bool           `json:"forceHydrate,omitempty"`
	Depth        int            `json:"depth,omitempty"`
	SelectedKeys []string       `json:"selectedKeys"`
	TagContext   bool           `json:"tagContext,omitempty"`
	Preview      *AdapterOutput `json:"preview,omitempty"`
}

type adapterStore interface {
	ExtractStore
	Query(data.Query) (data.QueryResult, error)
	ApplyProps(core.Ref, map[string]any, core.Actor) (*data.Record, *data.ChangeSet, error)
}

// ExtractRecord hydrates and extracts into a pure preview before applying any
// selected candidate. All command and decoding errors occur before writes.
func (s *ExtractService) ExtractRecord(ctx context.Context, actor core.Actor, req AdapterRequest) (*AdapterOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.store == nil {
		return nil, errors.New("extraction store is nil")
	}
	kind, id, ok := strings.Cut(req.Target, ":")
	if !ok || id == "" {
		return nil, errors.New("data.extract requires a record target kind:id")
	}
	rec, err := s.store.Get(core.Ref{Kind: kind, ID: id})
	if err != nil {
		return nil, err
	}
	depth := req.Depth
	if depth == 0 {
		depth = 2
	}
	if depth < 1 || depth > 3 {
		return nil, errors.New("depth must be between 1 and 3")
	}
	out := req.Preview
	if out == nil {
		out, err = s.previewAdapter(ctx, *rec, depth, req.ForceHydrate, map[core.Ref]bool{}, "")
		if err != nil {
			return nil, err
		}
	}
	if req.DryRun {
		return out, nil
	}
	store, ok := s.store.(adapterStore)
	if !ok {
		return nil, errors.New("store does not support property application")
	}
	req.Task = s.extractTask(ExtractRequest{Task: req.Task, Pane: req.Pane})
	if req.Task == "" {
		if ref, ok := rec.RefField("task"); ok {
			req.Task = ref.ID
		}
	}
	if req.Project == "" {
		if ref, ok := rec.RefField("project"); ok {
			req.Project = ref.ID
		}
		for _, scope := range []core.Ref{{Kind: "task", ID: req.Task}, {Kind: "pane", ID: req.Pane}} {
			visited := map[core.Ref]bool{}
			for req.Project == "" && scope.ID != "" && !visited[scope] {
				visited[scope] = true
				record, err := s.store.Get(scope)
				if err != nil {
					break
				}
				if project, ok := record.RefField("project"); ok {
					req.Project = project.ID
					break
				}
				scope, _ = record.RefField("parent")
			}
		}
	}
	selected := func(key string) bool {
		if req.SelectedKeys == nil {
			return true
		}
		for _, k := range req.SelectedKeys {
			if key == k {
				return true
			}
		}
		return false
	}
	err = s.applyAdapter(ctx, store, actor, rec.Ref(), out, req, selected, "")
	return out, err
}

func (s *ExtractService) previewAdapter(ctx context.Context, rec data.Record, depth int, force bool, visited map[core.Ref]bool, prefix string) (*AdapterOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := &AdapterOutput{Props: map[string]any{}}
	identity := rec.Ref()
	if identity.ID == "" {
		raw, _ := json.Marshal(rec.Fields)
		identity.ID = fmt.Sprintf("candidate:%x", sha256.Sum256(raw))
	}
	if identity.ID != "" {
		if visited[identity] {
			out.Notes = append(out.Notes, "Cycle: "+rec.Kind+":"+rec.ID)
			return out, nil
		}
		visited[identity] = true
		defer delete(visited, identity)
	}
	schema, ok := s.store.Registry().Get(rec.Kind)
	if !ok {
		return nil, fmt.Errorf("unknown noun %q", rec.Kind)
	}
	fields := rec.MergedFields()
	payload := any(fields)
	spec := schema.ContentAdapter
	if spec != nil {
		hydrate := force || len(spec.WhenEmptyFields) == 0
		for _, name := range spec.WhenEmptyFields {
			if adapterEmpty(fields[name]) {
				hydrate = true
			}
		}
		if hydrate && len(spec.Command) > 0 {
			if spec.Format != "" && spec.Format != "json" {
				return nil, fmt.Errorf("unsupported adapter format %q", spec.Format)
			}
			argv := make([]string, len(spec.Command))
			for i, arg := range spec.Command {
				var err error
				argv[i], err = adapterArgument(arg, fields)
				if err != nil {
					return nil, err
				}
			}
			run := s.commandRunner
			if run == nil {
				run = func(ctx context.Context, argv []string) ([]byte, error) {
					return exec.CommandContext(ctx, argv[0], argv[1:]...).Output()
				}
			}
			raw, err := run(ctx, argv)
			if err != nil {
				return nil, fmt.Errorf("hydrate %s: %w", rec.Kind, err)
			}
			if err = json.Unmarshal(raw, &payload); err != nil {
				return nil, fmt.Errorf("decode %s: %w", rec.Kind, err)
			}
			if spec.Select != nil {
				items, ok := adapterPath(payload, spec.Select.From)
				if !ok {
					return nil, errors.New("adapter selection collection is missing")
				}
				list, ok := items.([]any)
				if !ok {
					return nil, errors.New("adapter selection requires an array")
				}
				matched := false
				for _, item := range list {
					match := true
					for path, field := range spec.Select.MatchFields {
						got, exists := adapterPath(item, path)
						want, present := adapterPath(fields, field)
						if !exists || !present || !adapterEqual(got, want) {
							match = false
							break
						}
					}
					if match {
						payload = item
						matched = true
						break
					}
				}
				if !matched {
					return nil, errors.New("adapter response has no matching record")
				}
			}
			mapped := adapterMap(payload, fields, spec.PropsMap)
			for name, value := range mapped {
				if !adapterEqual(fields[name], value) {
					out.Props[name] = value
				}
				fields[name] = value
			}
			out.Hydrated = true
		}
		// Stored child collections use the same mapping pipeline as fresh responses.
		for _, child := range spec.Children {
			raw, found := adapterPath(payload, child.From)
			if !found {
				raw, found = adapterPath(fields, child.From)
			}
			if !found {
				continue
			}
			items, ok := raw.([]any)
			if !ok {
				return nil, fmt.Errorf("adapter child %q must be a JSON array", child.From)
			}
			for _, item := range items {
				props := adapterMap(item, fields, child.PropsMap)
				candidate := ExtractedRelation{Relation: child.Relation, TargetKind: child.TargetKind, Props: props, Recurse: child.Recurse}
				if candidate.Relation == "" {
					candidate.Relation = data.RelContext
				}
				candidate.Key = s.adapterRelationKey(prefix, candidate)
				if child.Recurse && depth > 1 {
					next := data.Record{Kind: child.TargetKind, Fields: maps.Clone(props)}
					if store, ok := s.store.(adapterStore); ok {
						existing, err := adapterFind(store, child.TargetKind, props)
						if err != nil {
							return nil, err
						}
						if existing != nil {
							next = *existing
							next.Fields = maps.Clone(existing.Fields)
							maps.Copy(next.Fields, props)
						}
					}
					var err error
					candidate.Output, err = s.previewAdapter(ctx, next, depth-1, force, visited, candidate.Key+"/")
					if err != nil {
						return nil, err
					}
				}
				out.Relations = append(out.Relations, candidate)
			}
		}
	}
	rec.Fields = fields
	text := adapterText(schema, rec)
	rs := s.rules
	if rs == nil {
		var err error
		rs, err = LoadRules(s.configDir, s.store.Registry())
		if err != nil {
			out.Notes = append(out.Notes, err.Error())
		}
	}
	for _, item := range Extract(text, Options{Rules: rs, Source: FromRecord, KeepLines: true}) {
		value := item.Value
		if item.Kind == KindFile && item.Path != "" {
			value = item.Path
		}
		if s.maskSecrets != nil {
			value = s.maskSecrets(value)
			item.Label = s.maskSecrets(item.Label)
		}
		item.Value = value
		input, err := data.SpecificContextInput(data.CreateInput{Kind: data.KindContext, Fields: map[string]any{"value": value, "contextKind": item.Kind, "title": extractedTitle(item), "language": item.Language, "line": item.Line, "col": item.Col}})
		if err != nil {
			return nil, err
		}
		candidate := ExtractedRelation{Relation: data.RelContext, TargetKind: input.Kind, Props: input.Fields}
		if candidate.TargetKind == rec.Kind {
			same := false
			for _, key := range schema.UniqueFields {
				if !adapterEmpty(fields[key]) && adapterEqual(fields[key], candidate.Props[key]) {
					same = true
					break
				}
			}
			if same {
				continue
			}
		}
		candidate.Key = s.adapterRelationKey(prefix, candidate)
		out.Relations = append(out.Relations, candidate)
	}
	seen := map[string]bool{}
	unique := out.Relations[:0]
	for _, rel := range out.Relations {
		if !seen[rel.Key] {
			seen[rel.Key] = true
			unique = append(unique, rel)
		}
	}
	out.Relations = unique
	return out, nil
}

func adapterText(schema data.Schema, rec data.Record) string {
	fields := data.ShareableContextMap(schema, rec)
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var parts []string
	for _, key := range keys {
		switch v := fields[key].(type) {
		case string:
			parts = append(parts, v)
		default:
			if raw, err := json.Marshal(v); err == nil {
				parts = append(parts, string(raw))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func adapterArgument(arg string, fields map[string]any) (string, error) {
	for start := strings.Index(arg, "{{"); start >= 0; start = strings.Index(arg, "{{") {
		end := strings.Index(arg[start+2:], "}}")
		if end < 0 {
			return "", errors.New("unclosed adapter argument")
		}
		end += start + 2
		name := strings.TrimSpace(arg[start+2 : end])
		value, ok := adapterPath(fields, name)
		if !ok || adapterEmpty(value) {
			return "", fmt.Errorf("missing adapter argument %q", name)
		}
		replacement := fmt.Sprint(value)
		if strings.Contains(replacement, "{{") {
			return "", fmt.Errorf("invalid adapter argument %q", name)
		}
		arg = arg[:start] + replacement + arg[end+2:]
	}
	return arg, nil
}

func adapterMap(payload any, parent map[string]any, mapping map[string]string) map[string]any {
	out := map[string]any{}
	for name, path := range mapping {
		source := payload
		if strings.HasPrefix(path, "$parent.") {
			source = parent
			path = strings.TrimPrefix(path, "$parent.")
		}
		if value, ok := adapterPath(source, path); ok {
			out[name] = value
		}
	}
	return out
}
func adapterPath(value any, path string) (any, bool) {
	if path == "" || path == "$" {
		return value, true
	}
	for _, part := range strings.Split(path, ".") {
		switch object := value.(type) {
		case map[string]any:
			var ok bool
			value, ok = object[part]
			if !ok {
				return nil, false
			}
		case []any:
			i, e := strconv.Atoi(part)
			if e != nil || i < 0 || i >= len(object) {
				return nil, false
			}
			value = object[i]
		default:
			return nil, false
		}
	}
	return value, true
}
func adapterEmpty(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.String, reflect.Slice, reflect.Map:
		return v.Len() == 0
	}
	return false
}
func adapterEqual(a, b any) bool {
	aa, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(aa) == string(bb)
}
func (s *ExtractService) adapterRelationKey(prefix string, r ExtractedRelation) string {
	identity := r.Props
	if schema, ok := s.store.Registry().Get(r.TargetKind); ok {
		for _, field := range schema.UniqueFields {
			if !adapterEmpty(r.Props[field]) {
				identity = map[string]any{field: r.Props[field]}
				break
			}
		}
	}
	if identity == nil {
		identity = map[string]any{}
	}
	if len(identity) == len(r.Props) && !adapterEmpty(r.Props["canonKey"]) {
		identity = map[string]any{"canonKey": r.Props["canonKey"]}
	}
	raw, _ := json.Marshal([]any{r.Relation, r.TargetKind, identity})
	return fmt.Sprintf("%srelation:%x", prefix, sha256.Sum256(raw))
}

func adapterFind(store adapterStore, kind string, props map[string]any) (*data.Record, error) {
	schema, ok := store.Registry().Get(kind)
	if !ok {
		return nil, fmt.Errorf("unknown target noun %q", kind)
	}
	// Preserve the established context canonicalization before matching literal
	// natural keys (for example two spellings of the same URL).
	if !adapterEmpty(props["canonKey"]) && data.Text(props["id"]) == "" {
		record, err := store.FindSpecificContext(data.CreateInput{Kind: kind, Fields: props}, false)
		if err != nil || record != nil {
			return record, err
		}
	}
	result, err := store.Query(data.Query{Kind: kind, IncludeArchived: true})
	if err != nil {
		return nil, err
	}
	// A supplied id is an ordinary editable property and also identifies a target.
	if id := data.Text(props["id"]); id != "" {
		for _, rec := range result.Items {
			if rec.ID == id {
				return &rec, nil
			}
		}
	}
	for _, rec := range result.Items {
		fields := rec.MergedFields()
		match := len(props) > 0
		if len(schema.UniqueFields) > 0 {
			match = false
			for _, key := range schema.UniqueFields {
				if !adapterEmpty(props[key]) && adapterEqual(fields[key], props[key]) {
					match = true
					break
				}
			}
		} else if !adapterEmpty(props["canonKey"]) {
			match = adapterEqual(fields["canonKey"], props["canonKey"])
		} else {
			for key, value := range props {
				if !adapterEqual(fields[key], value) {
					match = false
					break
				}
			}
		}
		if match {
			return &rec, nil
		}
	}
	return nil, nil
}

func (s *ExtractService) applyAdapter(ctx context.Context, store adapterStore, actor core.Actor, source core.Ref, out *AdapterOutput, req AdapterRequest, selected func(string) bool, prefix string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	props := map[string]any{}
	for name, value := range out.Props {
		if selected(prefix + "prop:" + name) {
			props[name] = value
		}
	}
	if len(props) > 0 {
		rec, _, err := store.ApplyProps(source, props, actor)
		if err != nil {
			return err
		}
		source = rec.Ref()
		if prefix == "" {
			req.Target = source.Kind + ":" + source.ID
		}
	}
	for _, candidate := range out.Relations {
		if !selected(candidate.Key) {
			continue
		}
		rec, err := adapterFind(store, candidate.TargetKind, candidate.Props)
		if err != nil {
			return err
		}
		candidateProps := map[string]any{}
		for key, value := range candidate.Props {
			if selected(candidate.Key + "/prop:" + key) {
				candidateProps[key] = value
			}
		}
		if rec == nil {
			rec, _, err = store.Create(data.CreateInput{Kind: candidate.TargetKind, Fields: candidateProps}, actor)
		} else if len(candidateProps) > 0 {
			rec, _, err = store.ApplyProps(rec.Ref(), candidateProps, actor)
		}
		if err != nil {
			return err
		}
		for _, edge := range []struct {
			from core.Ref
			kind string
		}{{source, candidate.Relation}, {core.Ref{Kind: "task", ID: req.Task}, data.RelContext}, {core.Ref{Kind: "project", ID: req.Project}, data.RelContext}, {adapterRootRef(req.Target), data.RelContext}} {
			if edge.from.ID == "" || edge.from == rec.Ref() {
				continue
			}
			if err = adapterRelate(store, actor, edge.from, edge.kind, rec.Ref()); err != nil {
				return err
			}
		}
		if req.TagContext {
			tag, e := adapterFind(store, "tag", map[string]any{"title": "context"})
			if e != nil {
				return e
			}
			if tag == nil {
				tag, _, e = store.Create(data.CreateInput{Kind: "tag", Fields: map[string]any{"title": "context"}}, actor)
				if e != nil {
					return e
				}
			}
			if err = adapterRelate(store, actor, rec.Ref(), "tag", tag.Ref()); err != nil {
				return err
			}
		}
		if candidate.Output != nil {
			if err = s.applyAdapter(ctx, store, actor, rec.Ref(), candidate.Output, req, selected, candidate.Key+"/"); err != nil {
				return err
			}
		}
	}
	return nil
}
func adapterRelate(store adapterStore, actor core.Actor, from core.Ref, kind string, to core.Ref) error {
	rels, err := store.Related(from, kind, data.Outgoing)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		if rel.To == to {
			return nil
		}
	}
	_, _, err = store.Relate(data.RelateInput{From: from, Kind: kind, To: to}, actor)
	return err
}

func adapterRootRef(target string) core.Ref {
	kind, id, _ := strings.Cut(target, ":")
	return core.Ref{Kind: kind, ID: id}
}
