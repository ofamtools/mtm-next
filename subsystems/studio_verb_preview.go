package subsystems

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ofam.dev/mtm-next/subsystems/actions"
	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/config"
	"ofam.dev/mtm-next/subsystems/values"
)

func (d *designer) buildVerbPreview(rec values.Record) studioPreviewResult {
	spec, err := as[values.VerbSpec](rec)
	if err != nil {
		return studioPreviewResult{notice: err.Error(), noticeTone: "error"}
	}
	if spec.ID == "" {
		spec.ID = rec.Ref().ID
	}
	if spec.NounKind == "" {
		spec.NounKind, _ = catalog.SplitVerbID(spec.ID)
	}
	forkCat, _ := d.sandbox.ForkCatalog(d.source.catalog)

	// Card 1: Signature & Params.
	kindBadge := studioPreviewBadge{Text: "atomic", Tone: "muted"}
	if spec.IsComposed() {
		kindBadge = studioPreviewBadge{Text: fmt.Sprintf("composed (%d)", len(spec.ComposedOf)), Tone: "accent"}
	}
	sigBadges := []studioPreviewBadge{kindBadge}
	if spec.NounKind != "" {
		sigBadges = append(sigBadges, studioPreviewBadge{Text: spec.NounKind, Tone: "info"})
	}
	var paramRows []studioPreviewRow
	if spec.SubjectParam != "" {
		paramRows = append(paramRows, studioPreviewRow{
			Badge: "subject", Tone: "info", Label: spec.SubjectParam, Detail: "explicit subject parameter",
		})
	}
	for _, param := range spec.Params {
		badge, tone := "opt", "muted"
		if param.Required {
			badge, tone = "req", "accent"
		}
		detail := param.Type
		if len(param.Enum) > 0 {
			detail += " [" + strings.Join(param.Enum, "|") + "]"
		}
		paramRows = append(paramRows, studioPreviewRow{
			Badge: badge, Tone: tone, Label: param.Name, Detail: detail, Meta: param.Description,
		})
	}
	sigCard := studioPreviewSection{
		ID: "verb-signature", Title: spec.ID, Subtitle: spec.Description,
		Badges: sigBadges, Rows: paramRows, Empty: "No declared parameters.",
	}

	// Card 2: Composed Pipeline.
	var stepRows []studioPreviewRow
	for i, step := range spec.ComposedOf {
		var metaParts []string
		if step.As != "" {
			metaParts = append(metaParts, "as "+step.As)
		}
		if step.When != "" {
			metaParts = append(metaParts, "when "+step.When)
		}
		stepRows = append(stepRows, studioPreviewRow{
			Badge: strconv.Itoa(i + 1), Tone: "accent", Label: step.Verb,
			Detail: formatCompactArgs(step.Args), Meta: strings.Join(metaParts, " · "),
		})
	}
	pipeCard := studioPreviewSection{
		ID: "verb-pipeline", Title: "Composed Pipeline", Rows: stepRows,
		Empty: "Atomic verb — executes registered capability or global handler.",
	}

	// Card 3: Static Checks.
	issues := validateVerbSpec(spec, forkCat)
	var checkRows []studioPreviewRow
	checkTone := "success"
	if len(issues) == 0 {
		checkRows = []studioPreviewRow{{Badge: "✓", Tone: "success", Label: "All static checks passed"}}
	} else {
		checkTone = "warning"
		for _, issue := range issues {
			if issue.Tone == "error" {
				checkTone = "error"
			}
			checkRows = append(checkRows, issue)
		}
	}
	checksCard := studioPreviewSection{
		ID: "verb-checks", Title: "Static Checks", Tone: checkTone, Rows: checkRows,
	}

	// Card 4: Dry-Run Trace.
	traceCard := studioPreviewSection{
		ID: "verb-dry-run", Title: "Dry-Run Trace", Tone: "info",
		Empty: "Run designer.testVerb to execute against an isolated scratch sandbox.",
	}
	if d.lastDryRun != nil && d.lastDryRun.verbID == spec.ID {
		res := d.lastDryRun
		var traceRows []studioPreviewRow
		if !res.subjectRef.IsZero() {
			traceRows = append(traceRows, studioPreviewRow{
				Badge: "subject", Tone: "info", Label: res.subjectRef.String(), Detail: "isolated scratch sandbox",
			})
		}
		for i, st := range res.steps {
			badge, tone, detail := "✓ ran", "success", ""
			if st.Skipped {
				badge, tone = "⊘ skipped", "muted"
			} else if st.Err != "" {
				badge, tone, detail = "✕ err", "error", st.Err
			}
			meta := ""
			if !st.Owner.IsZero() {
				meta = st.Owner.String()
			}
			traceRows = append(traceRows, studioPreviewRow{
				Badge: fmt.Sprintf("%d %s", i+1, badge), Tone: tone, Label: st.Verb, Detail: detail, Meta: meta,
			})
		}
		if res.err != "" {
			traceCard.Tone = "error"
			if len(res.steps) == 0 {
				traceRows = append(traceRows, studioPreviewRow{Badge: "✕ err", Tone: "error", Label: res.err})
			}
		} else {
			traceCard.Tone = "success"
		}
		if len(res.dirty) > 0 {
			refs := make([]string, len(res.dirty))
			for i, ref := range res.dirty {
				refs[i] = ref.String()
			}
			traceRows = append(traceRows, studioPreviewRow{
				Badge: "scratch", Tone: "warning",
				Label:  fmt.Sprintf("%d staged mutations (discarded)", len(res.dirty)),
				Detail: strings.Join(refs, ", "),
			})
		}
		traceCard.Rows = traceRows
	}

	return studioPreviewResult{sections: []studioPreviewSection{sigCard, pipeCard, checksCard, traceCard}}
}

func validateVerbSpec(spec values.VerbSpec, cat *catalog.Catalog) []studioPreviewRow {
	var issues []studioPreviewRow
	snap := cat.Reader().Open()

	for i, step := range spec.ComposedOf {
		stepLabel := fmt.Sprintf("step %d (%s)", i+1, step.Verb)
		if strings.TrimSpace(step.Verb) == "" {
			issues = append(issues, studioPreviewRow{
				Badge: "✕ unknown verb", Tone: "error", Label: stepLabel, Detail: "step verb is empty",
			})
			continue
		}
		if step.When != "" {
			if err := validateStepWhen(step.When); err != nil {
				issues = append(issues, studioPreviewRow{
					Badge: "✕ invalid when", Tone: "error", Label: stepLabel, Detail: err.Error(),
				})
			}
		}
		if step.Verb == spec.ID {
			continue // Direct self-call delegates to atomic handler.
		}
		target, ok := snap.Verb(step.Verb)
		if !ok {
			issues = append(issues, studioPreviewRow{
				Badge: "✕ unknown verb", Tone: "error", Label: stepLabel,
				Detail: fmt.Sprintf("verb %q is not registered in catalog", step.Verb),
			})
			continue
		}
		for _, param := range target.Params {
			if !param.Required || target.SubjectParam == param.Name {
				continue
			}
			if _, provided := step.Args[param.Name]; !provided {
				issues = append(issues, studioPreviewRow{
					Badge: "⚠ missing param", Tone: "warning", Label: stepLabel,
					Detail: fmt.Sprintf("missing required param %q for %s", param.Name, target.ID),
				})
			}
		}
	}
	if cycle := detectVerbCycle(spec, snap); len(cycle) > 0 {
		issues = append(issues, studioPreviewRow{
			Badge: "✕ cycle", Tone: "error", Label: "composedOf cycle", Detail: strings.Join(cycle, " -> "),
		})
	}
	return issues
}

func validateStepWhen(when string) error {
	trimmed := strings.TrimSpace(when)
	if trimmed == "" {
		return nil
	}
	fields := strings.Fields(trimmed)
	if len(fields) >= 3 {
		rhs := strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
		rhs = strings.TrimSpace(strings.TrimPrefix(rhs, fields[1]))
		if strings.HasPrefix(rhs, `"`) {
			fields = append(fields[:2], rhs)
		}
	}
	switch len(fields) {
	case 1:
		return nil
	case 3:
		switch fields[1] {
		case "==", "!=", ">", "<", ">=", "<=":
		default:
			return fmt.Errorf("unknown operator %q in %q", fields[1], when)
		}
		if strings.HasPrefix(fields[2], `"`) {
			if _, err := strconv.Unquote(fields[2]); err != nil {
				return fmt.Errorf("malformed quoted literal in %q: %w", when, err)
			}
		}
		return nil
	default:
		return fmt.Errorf("cannot parse when guard %q", when)
	}
}

func detectVerbCycle(root values.VerbSpec, snap values.Catalog) []string {
	if !root.IsComposed() {
		return nil
	}
	visiting := map[string]bool{root.ID: true}
	path := []string{root.ID}
	var dfs func(cur values.VerbSpec) []string
	dfs = func(cur values.VerbSpec) []string {
		for _, step := range cur.ComposedOf {
			if step.Verb == "" || step.Verb == cur.ID {
				continue
			}
			if visiting[step.Verb] {
				start := max(0, slices.Index(path, step.Verb))
				return append(slices.Clone(path[start:]), step.Verb)
			}
			next, ok := snap.Verb(step.Verb)
			if !ok || !next.IsComposed() {
				continue
			}
			visiting[next.ID] = true
			path = append(path, next.ID)
			if found := dfs(next); len(found) > 0 {
				return found
			}
			path = path[:len(path)-1]
			delete(visiting, next.ID)
		}
		return nil
	}
	return dfs(root)
}

func (p *Prototype) dryRunVerb(d *designer, verbRec values.Record, args values.Args, size values.Size) verbDryRunResult {
	spec, err := as[values.VerbSpec](verbRec)
	if err != nil {
		return verbDryRunResult{verbID: verbRec.Ref().ID, err: err.Error()}
	}
	if spec.ID == "" {
		spec.ID = verbRec.Ref().ID
	}
	if spec.NounKind == "" {
		spec.NounKind, _ = catalog.SplitVerbID(spec.ID)
	}
	forkCat, _ := d.sandbox.ForkCatalog(d.source.catalog)
	scratch := d.sandbox.Clone()

	var subject values.Record
	if d.subject != nil && !d.subject.IsZero() {
		if rec, e := scratch.Load(*d.subject); e == nil {
			subject = rec
		}
	}
	if subject.Ref().IsZero() && spec.NounKind != "" && !slices.Contains([]string{"*", "app", "screen", "page", "region"}, spec.NounKind) {
		if set, e := scratch.Query(values.QuerySpec{Kind: spec.NounKind, Limit: 1}); e == nil {
			if first, ok := set.First(); ok {
				subject = first
			}
		}
		if subject.Ref().IsZero() {
			if schema, ok := scratch.Schema(spec.NounKind); ok {
				if samples := synthesizeSampleRecords(schema, scratch, 1); len(samples) > 0 {
					if created, e := scratch.Create(spec.NounKind, samples[0].Raw()); e == nil {
						subject = created
					}
				}
			}
		}
	}

	var rows []values.Record
	if !subject.Ref().IsZero() {
		rows = []values.Record{subject}
	}
	region := values.NewRegion(values.RegionSpec{
		ID: "dry-run/list", Title: "Dry Run", Kind: values.RegionList, ViewKey: "table",
		Nav: values.NewNav("dry-run", values.NewRecordSet(rows, scratch)),
	})
	scratchPage := values.NewPage(values.PageSpec{
		ID: "dry-run", Title: "Dry Run", FocusID: region.ID(), Regions: []values.Region{region},
		Reader: scratch, Settings: layeredSettings{first: p.hostSettings, then: config.SettingsIn(scratch)},
	})
	if size.Width <= 0 || size.Height <= 0 {
		size = values.Size{Width: 100, Height: 30}
	}
	scratchScreen := values.NewScreen(scratchPage, "default", size)
	scratchActions := actions.New(forkCat.Reader(), nil, scratchDryRunSteps(scratch))

	cmdArgs := values.Args{}
	for k, v := range args {
		if k != "definition" && k != "verb" {
			cmdArgs[k] = v
		}
	}
	if !subject.Ref().IsZero() {
		if _, has := cmdArgs["subject"]; !has {
			cmdArgs["subject"] = subject
		}
		if spec.SubjectParam != "" {
			if _, has := cmdArgs[spec.SubjectParam]; !has {
				cmdArgs[spec.SubjectParam] = subject.Ref()
			}
		}
	}
	beforeDirty := map[values.Ref]bool{}
	for _, ref := range scratch.DirtyRefs() {
		beforeDirty[ref] = true
	}

	eval := scratchActions.Evaluate(values.CommandEvent{Command: values.Command{Verb: spec.ID, Args: cmdArgs}}, scratchScreen)
	st := scratchActions.Execute(eval).State()

	var newDirty []values.Ref
	for _, ref := range scratch.DirtyRefs() {
		if !beforeDirty[ref] {
			newDirty = append(newDirty, ref)
		}
	}
	res := verbDryRunResult{
		verbID: spec.ID, subjectRef: subject.Ref(), steps: st.Steps(), dirty: newDirty, effects: len(st.Effects()),
	}
	if st.Err() != nil {
		res.err = st.Err().Error()
	}
	return res
}

func scratchDryRunSteps(scratch *studioSandbox) map[string]actions.StepFunc {
	return map[string]actions.StepFunc{
		"record.create": func(rs values.RunState, args values.Args) values.RunState {
			fields, _ := args["fields"].(values.Map)
			if fields == nil {
				if m, ok := args["fields"].(map[string]any); ok {
					fields = values.Map(m)
				} else {
					fields = values.Map{}
				}
			}
			rec, err := scratch.Create(args.String("kind", ""), fields)
			if err != nil {
				return rs.Fail(err)
			}
			return rs.WithValue("record", rec)
		},
		"record.property": func(rs values.RunState, args values.Args) values.RunState {
			ref, ok := args.Ref("ref")
			if !ok {
				if sub, ok2 := rs.Value("$subject"); ok2 {
					if rec, ok3 := sub.(values.Record); ok3 {
						ref, ok = rec.Ref(), !rec.Ref().IsZero()
					}
				}
			}
			if !ok {
				return rs.Fail(fmt.Errorf("record.property requires a target ref"))
			}
			saved, err := scratch.Patch(ref, values.Map{args.String("field", args.String("prop", "")): args["value"]})
			if err != nil {
				return rs.Fail(err)
			}
			return rs.WithValue("record", saved.Record())
		},
		"record.relate": func(rs values.RunState, args values.Args) values.RunState {
			from, ok1 := args.Ref("from")
			to, ok2 := args.Ref("to")
			if !ok1 || !ok2 {
				return rs.Fail(fmt.Errorf("record.relate requires from and to refs"))
			}
			saved, err := scratch.Relate(args.String("kind", "link"), from, to)
			if err != nil {
				return rs.Fail(err)
			}
			return rs.WithValue("record", saved.Record())
		},
		"record.unrelate": func(rs values.RunState, args values.Args) values.RunState {
			from, ok1 := args.Ref("from")
			to, ok2 := args.Ref("to")
			if !ok1 || !ok2 {
				return rs.Fail(fmt.Errorf("record.unrelate requires from and to refs"))
			}
			saved, err := scratch.Unrelate(args.String("kind", "link"), from, to)
			if err != nil {
				return rs.Fail(err)
			}
			return rs.WithValue("record", saved.Record())
		},
		"toast": func(rs values.RunState, args values.Args) values.RunState {
			msg := args.String("message", args.String("text", ""))
			return rs.WithScreen(rs.Screen().Notify(values.Toast{Tone: "info", Message: msg}))
		},
	}
}
