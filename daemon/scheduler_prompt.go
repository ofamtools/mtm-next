package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/harness"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

// PromptDispatch carries the resolved configuration and captured payload.
type PromptDispatch struct {
	Schedule, Occurrence, Prompt       core.Ref
	Pane, Harness, Model, AgentProfile core.Ref
	Text                               string
}

// PromptDispatcher submits a captured prompt and returns its destination pane.
type PromptDispatcher interface {
	DispatchPrompt(context.Context, PromptDispatch) (core.Ref, error)
}

type PromptDispatcherFunc func(context.Context, PromptDispatch) (core.Ref, error)

func (f PromptDispatcherFunc) DispatchPrompt(ctx context.Context, in PromptDispatch) (core.Ref, error) {
	return f(ctx, in)
}

// panePromptDispatcher reuses daemon pane I/O and the harness launch/delivery catalog.
type panePromptDispatcher struct {
	store     *data.Store
	configDir string
	runtime   panehost.PaneRuntime
}

// DispatchPrompt uses the same server as the daemon's queue dispatcher.
func (d *ServerQueueDispatcher) DispatchPrompt(ctx context.Context, in PromptDispatch) (core.Ref, error) {
	if d == nil || d.srv == nil {
		return core.Ref{}, fmt.Errorf("daemon: prompt dispatcher has no server")
	}
	return (panePromptDispatcher{store: d.srv.cfg.Store, configDir: d.srv.cfg.ConfigDir, runtime: NewServerPaneRuntime(d.srv)}).DispatchPrompt(ctx, in)
}

func (d panePromptDispatcher) DispatchPrompt(ctx context.Context, in PromptDispatch) (core.Ref, error) {
	rt := d.runtime
	if rt == nil {
		rt = NewClientPaneRuntime("", "")
	}
	pane := in.Pane
	hid := in.Harness.ID
	if pane.ID != "" {
		if hid == "" {
			if rec, err := d.store.GetCurrent(pane); err == nil {
				hid = recordDispatchRef(*rec, "harness", "harness").ID
			}
		}
		err := PromptDelivery(d.configDir)(ctx, hid, in.Text, func(b []byte) error { return rt.Write(ctx, pane.ID, b) })
		return pane, err
	}
	if hid == "" {
		hid = readHarnessConfig(d.configDir).Default
	}
	entry, model, err := resolveHarnessModel(d.store, d.configDir, hid, in.Model.ID)
	if err != nil {
		return pane, err
	}
	if len(entry.Command) == 0 {
		return pane, fmt.Errorf("unknown prompt harness %q", hid)
	}
	entry = entry.WithModel(model)
	fields := map[string]any{"title": "Scheduled prompt", "harness": hid}
	for k, v := range map[string]core.Ref{"model": in.Model, "agentProfile": in.AgentProfile} {
		if v.ID != "" {
			fields[k] = v
		}
	}
	rec, _, err := d.store.Create(data.CreateInput{Kind: "pane", Fields: fields}, daemonActor)
	if err != nil {
		return pane, err
	}
	pane = rec.Ref()
	live, err := rt.Status(ctx, pane.ID)
	if err != nil {
		return pane, err
	}
	argv, env, delivered := harness.BuildLaunchCommandWithPrompt(entry, live.MCPURL, pane.ID, in.Text)
	if len(argv) == 0 {
		return pane, fmt.Errorf("harness %q has no launch command", hid)
	}
	if err = rt.Open(ctx, panehost.PaneOpenRequest{ID: pane.ID, Cmd: harness.ShellJoin(argv), Env: env}); err != nil {
		return pane, err
	}
	if !delivered {
		err = PromptDelivery(d.configDir)(ctx, hid, in.Text, func(b []byte) error { return rt.Write(ctx, pane.ID, b) })
	}
	return pane, err
}

func recordDispatchRef(rec data.Record, name, kind string) core.Ref {
	if ref, ok := rec.RefField(name); ok {
		return ref
	}
	if id := strings.TrimSpace(rec.Text(name)); id != "" {
		if k, v, ok := strings.Cut(id, ":"); ok {
			return core.Ref{Kind: k, ID: v}
		}
		return core.Ref{Kind: kind, ID: id}
	}
	return core.Ref{}
}

func (s *Scheduler) evalPromptSchedule(ctx context.Context, rec, occ data.Record, now time.Time) (string, map[string]any, string) {
	fail := func(err error) (string, map[string]any, string) {
		return "failed", map[string]any{"error": err.Error()}, err.Error()
	}
	schedule := data.ShareableContextMap(s.store.ContextSchema(rec.Kind), rec)
	in := PromptDispatch{Schedule: rec.Ref(), Occurrence: occ.Ref(), Text: data.Text(schedule["prompt"])}
	in.Prompt = recordDispatchRef(rec, "promptRef", "prompt")
	var saved data.Record
	if in.Prompt.ID != "" {
		p, err := s.store.GetCurrent(in.Prompt)
		if err != nil {
			return fail(err)
		}
		saved = *p
		if body := data.Text(data.ShareableContextMap(s.store.ContextSchema(saved.Kind), saved)["body"]); strings.TrimSpace(body) != "" {
			in.Text = body
		}
	}
	for name, dst := range map[string]*core.Ref{"pane": &in.Pane, "harness": &in.Harness, "model": &in.Model, "agentProfile": &in.AgentProfile} {
		kind := name
		if name == "agentProfile" {
			kind = "agent.profile"
		}
		*dst = recordDispatchRef(rec, name, kind)
		if dst.ID == "" {
			*dst = recordDispatchRef(saved, name, kind)
		}
	}
	if in.AgentProfile.ID != "" {
		profile, err := s.store.GetCurrent(in.AgentProfile)
		if err != nil {
			return fail(err)
		}
		if in.Harness.ID == "" {
			in.Harness = recordDispatchRef(*profile, "harness", "harness")
		}
		if in.Model.ID == "" {
			in.Model = recordDispatchRef(*profile, "model", "model")
		}
	}
	matches, configured, err := s.promptMatches(rec, now)
	if err != nil {
		return fail(err)
	}
	skip := true
	if _, ok := rec.Value("skipIfEmpty"); ok {
		skip = rec.Bool("skipIfEmpty")
	}
	if configured && len(matches) == 0 && skip {
		return "skipped", nil, "no active records matched the prompt search"
	}
	if strings.TrimSpace(in.Text) == "" {
		return fail(fmt.Errorf("schedule %s has no prompt text", rec.ID))
	}
	payload, err := s.promptPayload(rec, occ, matches)
	if err != nil {
		return fail(err)
	}
	in.Text += "\n\n" + payload
	fields := map[string]any{"text": in.Text, "mode": "prompt", "deliveryStatus": "queued", "actor": daemonActor.ID}
	for name, ref := range map[string]core.Ref{"prompt": in.Prompt, "occurrence": in.Occurrence, "pane": in.Pane, "harness": in.Harness, "model": in.Model} {
		if ref.ID != "" {
			fields[name] = ref
		}
	}
	delivery, _, err := s.store.Create(data.CreateInput{Kind: "delivery", Fields: fields}, daemonActor)
	if err != nil {
		return fail(err)
	}
	extra := map[string]any{"delivery": delivery.Ref()}
	if _, _, err = s.store.Patch(data.PatchInput{Ref: delivery.Ref(), Fields: map[string]any{"deliveryStatus": "dispatched", "dispatchedAt": now.UTC().Format(data.TimeFormat)}}, daemonActor); err != nil {
		return fail(err)
	}
	pane, dispatchErr := s.promptDispatcher.DispatchPrompt(ctx, in)
	patch := map[string]any{"deliveryStatus": "delivered", "completedAt": s.clock().UTC().Format(data.TimeFormat)}
	outcome := "done"
	summary := "scheduled prompt dispatched"
	if pane.ID != "" {
		patch["pane"] = pane
		extra["pane"] = pane
		if destination, readErr := s.store.GetCurrent(pane); readErr == nil {
			for _, name := range []string{"harness", "model"} {
				if _, set := fields[name]; !set {
					if ref := recordDispatchRef(*destination, name, name); ref.ID != "" {
						patch[name] = ref
					}
				}
			}
		}
	}
	if dispatchErr != nil {
		outcome = "failed"
		summary = dispatchErr.Error()
		patch["deliveryStatus"] = "failed"
		patch["error"] = summary
		extra["error"] = summary
	}
	if _, _, err = s.store.Patch(data.PatchInput{Ref: delivery.Ref(), Fields: patch}, daemonActor); err != nil {
		extra["error"] = err.Error()
		return "failed", extra, err.Error()
	}
	return outcome, extra, summary
}

type promptMatch struct {
	record data.Record
}

func promptStrings(v any) []string {
	var out []string
	switch v := v.(type) {
	case []string:
		out = v
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
func promptFieldStrings(rec data.Record, name string) []string {
	v, _ := rec.Value(name)
	return promptStrings(v)
}
func (s *Scheduler) promptMatches(rec data.Record, now time.Time) ([]promptMatch, bool, error) {
	kinds := promptFieldStrings(rec, "searchKinds")
	anyTags := promptFieldStrings(rec, "tagAny")
	allTags := promptFieldStrings(rec, "tagAll")
	var combos [][]string
	raw, _ := rec.Value("tagCombos")
	b, _ := json.Marshal(raw)
	_ = json.Unmarshal(b, &combos)
	configured := len(kinds)+len(anyTags)+len(allTags)+len(combos) > 0
	if !configured {
		return nil, false, nil
	}
	selected := map[string]bool{}
	for _, k := range kinds {
		selected[k] = true
	}
	res, err := s.store.Query(data.Query{})
	if err != nil {
		return nil, true, err
	}
	byRef := map[core.Ref]data.Record{}
	for _, item := range res.Items {
		byRef[item.Ref()] = item
	}
	for _, schema := range s.store.Registry().List() {
		if len(selected) > 0 && !selected["*"] && !selected[schema.Kind] {
			continue
		}
		for ref := range byRef {
			if ref.Kind == schema.Kind {
				delete(byRef, ref)
			}
		}
		current, err := s.store.QueryCurrent(data.Query{Kind: schema.Kind})
		if err != nil {
			return nil, true, err
		}
		for _, item := range current.Items {
			byRef[item.Ref()] = item
		}
	}

	var out []promptMatch
	for _, item := range byRef {
		if len(selected) > 0 && !selected["*"] && !selected[item.Kind] {
			continue
		}
		if item.IsArchived() || item.IsSnoozed(now) {
			continue
		}
		tags := map[string]bool{}
		for _, tag := range promptFieldStrings(item, "tags") {
			tags[data.NormalizeTagName(tag)] = true
		}
		rels, err := s.store.Related(item.Ref(), "tag", data.Outgoing)
		if err != nil {
			return nil, true, err
		}
		for _, rel := range rels {
			tag, err := s.store.GetCurrent(rel.To)
			if err != nil {
				return nil, true, err
			}
			name := tag.Text("name")
			if name == "" {
				name = tag.ID
			}
			tags[data.NormalizeTagName(name)] = true
		}
		all := func(xs []string) bool {
			for _, x := range xs {
				if !tags[data.NormalizeTagName(x)] {
					return false
				}
			}
			return true
		}
		if !all(allTags) {
			continue
		}
		if len(anyTags) > 0 {
			found := false
			for _, x := range anyTags {
				found = found || tags[data.NormalizeTagName(x)]
			}
			if !found {
				continue
			}
		}
		if len(combos) > 0 {
			found := false
			for _, combo := range combos {
				found = found || all(combo)
			}
			if !found {
				continue
			}
		}
		out = append(out, promptMatch{record: item})
	}
	sort.Slice(out, func(i, j int) bool { return data.RefText(out[i].record.Ref()) < data.RefText(out[j].record.Ref()) })
	return out, true, nil
}
func (s *Scheduler) promptPayload(rec, occ data.Record, matches []promptMatch) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "## Schedule info\n- Schedule: %s\n- Occurrence: %s\n", data.RefText(rec.Ref()), data.RefText(occ.Ref()))
	schedule := data.ShareableContextMap(s.store.ContextSchema(rec.Kind), rec)
	for _, field := range []struct{ name, label string }{{"title", "Title"}, {"cron", "Cron"}} {
		if value, ok := schedule[field.name]; ok {
			fmt.Fprintf(&b, "- %s: %s\n", field.label, data.Text(value))
		}
	}
	if list := recordDispatchRef(data.Record{Fields: schedule}, "channelList", "list"); list.ID != "" {
		members, err := s.store.Members(list, 1)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "- Channel list: %s\n", data.RefText(list))
		for _, ref := range members {
			item, err := s.store.GetCurrent(ref)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "\n%s\n", s.store.FormatShareableContextMarkdown(*item))
		}
	}
	b.WriteString("\n## Matched items\n")
	for _, item := range matches {
		fmt.Fprintf(&b, "\n%s\n", s.store.FormatShareableContextMarkdown(item.record))
	}
	b.WriteString("\n## Fetch full details via mtm-next MCP\nCall these tools with the JSON arguments shown:\n")
	for _, item := range matches {
		ref := item.record.Ref()
		args, _ := json.Marshal(map[string]any{"ref": ref})
		fmt.Fprintf(&b, "- data.get %s\n- data.related %s\n", args, args)
		q, _ := json.Marshal(map[string]any{"kind": ref.Kind})
		fmt.Fprintf(&b, "- data.query %s\n", q)
	}
	return b.String(), nil
}
