package subsystems

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

// SaveRef persists one staged record (created side-by-side or patched in place
// with optimistic conflict detection against live storage).
func (s *studioSandbox) SaveRef(p *Prototype, ref values.Ref) (values.Record, error) {
	if ref.IsZero() {
		return values.Record{}, fmt.Errorf("choose a definition first")
	}
	s.mu.RLock()
	origin := s.originLocked(ref)
	createdRec, isCreated := s.created[origin]
	patch := values.CopyJSONMap(s.changedLocked(origin))
	originalRaw := s.originalLocked(origin).Raw()
	s.mu.RUnlock()

	if isCreated {
		persisted, err := createLiveRecord(p, createdRec.Kind(), createdRec.Raw())
		if err != nil {
			return values.Record{}, err
		}
		s.Forget(origin)
		return persisted, nil
	}
	if len(patch) == 0 {
		return values.Record{}, fmt.Errorf("no changes to %s", ref)
	}
	live, err := loadLiveRecord(p, origin)
	if err != nil {
		return values.Record{}, err
	}
	latest := live.Raw()
	for key := range patch {
		if !jsonValuesEqual(originalRaw[key], latest[key]) {
			return values.Record{}, fmt.Errorf("%s.%s changed since editing began", ref, key)
		}
	}
	saved, err := live.Patch(patch)
	if err != nil {
		return values.Record{}, err
	}
	s.Forget(origin)
	return saved.Record(), nil
}

// SaveAsRef persists ref side-by-side under newID without modifying the live original.
func (s *studioSandbox) SaveAsRef(p *Prototype, ref values.Ref, newID string) (values.Record, error) {
	newID = strings.TrimSpace(newID)
	if ref.IsZero() {
		return values.Record{}, fmt.Errorf("choose a definition first")
	}
	if newID == "" {
		return values.Record{}, fmt.Errorf("enter a new ID")
	}
	rec, err := s.Load(ref)
	if err != nil {
		return values.Record{}, err
	}
	raw := rec.Raw()
	idField := idFieldForKind(rec.Kind())
	raw[idField] = newID
	if idField != "id" {
		raw["id"] = newID
	}
	created, err := createLiveRecord(p, rec.Kind(), raw)
	if err != nil {
		return values.Record{}, err
	}
	s.mu.RLock()
	origin := s.originLocked(ref)
	_, wasCreated := s.created[origin]
	s.mu.RUnlock()
	if wasCreated {
		s.Forget(origin)
	}
	return created, nil
}

// PromoteRef explicitly replaces the live originRef of a working copy created via
// CopyDraft, running an optimistic conflict check against live storage first.
func (s *studioSandbox) PromoteRef(p *Prototype, draftRef values.Ref) (values.Record, error) {
	if draftRef.IsZero() {
		return values.Record{}, fmt.Errorf("choose a working copy to promote")
	}
	s.mu.RLock()
	origin := s.originLocked(draftRef)
	draftRec, isCreated := s.created[origin]
	targetRef, hasOrigin := s.copyOrigin[origin]
	baseline := values.CopyJSONMap(s.copyBaseline[origin])
	s.mu.RUnlock()

	if !isCreated || !hasOrigin || targetRef.IsZero() {
		return values.Record{}, fmt.Errorf("%s is not a working copy of an existing definition", draftRef)
	}
	live, err := loadLiveRecord(p, targetRef)
	if err != nil {
		return values.Record{}, err
	}
	idField := idFieldForKind(targetRef.Kind)
	draftRaw := draftRec.Raw()
	patch := values.Map{}
	for k, v := range draftRaw {
		if k == idField || k == "id" {
			continue
		}
		if old, existed := baseline[k]; !existed || !jsonValuesEqual(old, v) {
			patch[k] = v
		}
	}
	latest := live.Raw()
	for k := range patch {
		if !jsonValuesEqual(baseline[k], latest[k]) {
			return values.Record{}, fmt.Errorf("%s.%s changed since editing began", targetRef, k)
		}
	}
	if len(patch) == 0 {
		s.Forget(origin)
		return live, nil
	}
	saved, err := live.Patch(patch)
	if err != nil {
		return values.Record{}, err
	}
	s.Forget(origin)
	return saved.Record(), nil
}

// SaveAll commits every staged creation and modified draft after a pre-flight
// optimistic conflict check across all modified drafts.
func (s *studioSandbox) SaveAll(p *Prototype) ([]values.Record, error) {
	dirty := s.DirtyRefs()
	if len(dirty) == 0 {
		return nil, fmt.Errorf("no staged changes to save")
	}
	kindRank := map[string]int{"noun": 0, "verb": 1, "template": 2, "view.scope": 3, "view": 4, "page": 5}
	rankOf := func(k string) int {
		if r, ok := kindRank[k]; ok {
			return r
		}
		return 6
	}
	slices.SortStableFunc(dirty, func(a, b values.Ref) int {
		if c := cmp.Compare(rankOf(a.Kind), rankOf(b.Kind)); c != 0 {
			return c
		}
		return compareRefs(a, b)
	})

	for _, ref := range dirty {
		s.mu.RLock()
		origin := s.originLocked(ref)
		_, isCreated := s.created[origin]
		patch := values.CopyJSONMap(s.changedLocked(origin))
		originalRaw := s.originalLocked(origin).Raw()
		s.mu.RUnlock()
		if isCreated || len(patch) == 0 {
			continue
		}
		live, err := loadLiveRecord(p, origin)
		if err != nil {
			return nil, err
		}
		latest := live.Raw()
		for key := range patch {
			if !jsonValuesEqual(originalRaw[key], latest[key]) {
				return nil, fmt.Errorf("%s.%s changed since editing began", ref, key)
			}
		}
	}

	saved := make([]values.Record, 0, len(dirty))
	for _, ref := range dirty {
		rec, err := s.SaveRef(p, ref)
		if err != nil {
			return saved, err
		}
		saved = append(saved, rec)
	}
	return saved, nil
}

func loadLiveRecord(p *Prototype, ref values.Ref) (values.Record, error) {
	if p.config.Owns(ref.Kind) {
		return p.config.Load(ref)
	}
	if rec, err := p.records.Load(ref); err == nil {
		return rec, nil
	}
	return p.reader.Load(ref)
}

func createLiveRecord(p *Prototype, kind string, raw values.Map) (values.Record, error) {
	if p.config.Owns(kind) {
		return p.config.Create(kind, raw)
	}
	return p.records.Create(kind, raw)
}

func jsonValuesEqual(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	ba, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ba) == string(bb)
}

// SandboxStatus reports the dirty/new status of ref for the dirty_gutter decorator.
func (s *studioSandbox) SandboxStatus(ref values.Ref) string {
	if ref.IsZero() {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	origin := s.originLocked(ref)
	if _, ok := s.created[origin]; ok {
		return "new"
	}
	if _, ok := s.drafts[origin]; ok && len(s.changedLocked(origin)) > 0 {
		return "dirty"
	}
	return ""
}

// BindingConflictSeverity reports the highest-severity conflict and label for a
// binding record, powering the conflict_gutter decorator.
func (s *studioSandbox) BindingConflictSeverity(ref values.Ref) (string, string) {
	if ref.Kind != "binding" || ref.ID == "" {
		return "", ""
	}
	conflicts := s.ConflictsForRef(ref)
	if len(conflicts) == 0 {
		return "", ""
	}
	return conflictSeverityAndLabel(conflicts)
}

// ConflictsForRef returns all binding diagnostics targeting ref.
func (s *studioSandbox) ConflictsForRef(ref values.Ref) []catalog.BindingConflict {
	if ref.Kind != "binding" || ref.ID == "" {
		return nil
	}
	cmap := s.ConflictMap()
	if len(cmap) == 0 {
		return nil
	}
	ruleID := ref.ID
	if rec, err := s.Load(ref); err == nil {
		if rule, err := as[values.BindingRule](rec); err == nil {
			if id := catalog.RuleID(rule); id != "" {
				ruleID = id
			}
		}
	}
	if direct := cmap[ruleID]; len(direct) > 0 {
		return slices.Clone(direct)
	}
	if ruleID != ref.ID {
		if fallback := cmap[ref.ID]; len(fallback) > 0 {
			return slices.Clone(fallback)
		}
	}
	return nil
}

func conflictSeverityAndLabel(conflicts []catalog.BindingConflict) (string, string) {
	rank := map[catalog.ConflictKind]int{
		catalog.ConflictReservedKey:    5,
		catalog.ConflictExactCollision: 4,
		catalog.ConflictDanglingVerb:   3,
		catalog.ConflictShadowed:       2,
		catalog.ConflictUnbound:        1,
	}
	best := conflicts[0]
	for _, c := range conflicts[1:] {
		if rank[c.Kind] > rank[best.Kind] {
			best = c
		}
	}
	switch best.Kind {
	case catalog.ConflictReservedKey:
		return "reserved", "⛔ reserved"
	case catalog.ConflictExactCollision:
		return "collision", "✕ collision"
	case catalog.ConflictDanglingVerb:
		return "error", "✕ dangling verb"
	case catalog.ConflictShadowed:
		return "shadow", "⚠ shadow"
	case catalog.ConflictUnbound:
		return "unbound", "⊘ unbound"
	default:
		return best.Severity, best.Summary
	}
}

// RecordBindingFacts forwards base binding facts and attaches sandboxStatus and
// conflict metadata without polluting rec.Raw().
func (s *studioSandbox) RecordBindingFacts(record values.Record) values.Map {
	s.mu.RLock()
	base := s.base
	s.mu.RUnlock()
	facts := values.Map{}
	if baseFacts := bindingFacts(base, record); len(baseFacts) > 0 {
		maps.Copy(facts, baseFacts)
	}
	if status := s.SandboxStatus(record.Ref()); status != "" {
		facts["sandboxStatus"] = status
	}
	if record.Kind() == "binding" {
		if sev, lbl := s.BindingConflictSeverity(record.Ref()); sev != "" || lbl != "" {
			if sev != "" {
				facts["conflictSeverity"] = sev
			}
			if lbl != "" {
				facts["conflictLabel"] = lbl
			}
		}
	}
	return facts
}

// bindings returns (before, after) binding record pairs for modified or created bindings.
func (s *studioSandbox) bindings() ([]values.Record, []values.Record) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var before, after []values.Record
	seen := map[values.Ref]bool{}
	for _, e := range s.history[:s.applied] {
		switch e.kind {
		case editPatch:
			ref := e.patch.Ref()
			if ref.Kind == "binding" && !seen[ref] {
				if draft, ok := s.drafts[ref]; ok {
					seen[ref] = true
					before = append(before, e.before)
					after = append(after, draft)
				}
			}
		case editCreate:
			ref := e.createRef
			if ref.Kind == "binding" && !seen[ref] {
				if created, ok := s.created[ref]; ok {
					seen[ref] = true
					after = append(after, created)
				}
			}
		}
	}
	return before, after
}

func (s *studioSandbox) stagedVerbs() []values.Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []values.Record
	for _, m := range []map[values.Ref]values.Record{s.drafts, s.created} {
		for _, rec := range m {
			if rec.Kind() == "verb" {
				out = append(out, rec)
			}
		}
	}
	return out
}

// ForkCatalog forks base with every staged verb and binding from the sandbox applied.
func (s *studioSandbox) ForkCatalog(base *catalog.Catalog) (*catalog.Catalog, error) {
	if base == nil {
		base = s.baseCatalog
	}
	if base == nil {
		base = catalog.New()
	}
	before, after := s.bindings()
	fork, err := rebind(base, before, after)
	if err != nil {
		fork = base.Fork()
		for _, rec := range before {
			if rule, e := as[values.BindingRule](rec); e == nil {
				_, _ = fork.Writer().Unbind(rule)
			}
		}
		for _, rec := range after {
			if rule, e := as[values.BindingRule](rec); e == nil {
				_, _ = fork.Writer().Bind(rule)
			}
		}
	}
	for _, rec := range s.stagedVerbs() {
		if spec, e := as[values.VerbSpec](rec); e == nil && spec.ID != "" {
			_, _ = fork.Writer().RegisterVerb(spec)
		}
	}
	return fork, nil
}

// ConflictMap runs catalog.AnalyzeRules over all sandboxed bindings and verbs,
// caching the result per sandbox rev.
func (s *studioSandbox) ConflictMap() map[string][]catalog.BindingConflict {
	s.mu.RLock()
	rev := s.rev
	if s.conflictRev == rev && s.conflicts != nil {
		cached := s.conflicts
		s.mu.RUnlock()
		return cached
	}
	baseCat := s.baseCatalog
	s.mu.RUnlock()

	fork, _ := s.ForkCatalog(baseCat)
	verbs := fork.Reader().Open().AllVerbs()

	var rules []values.BindingRule
	seenRuleIDs := map[string]bool{}
	if set, err := s.Query(values.QuerySpec{Kind: "binding"}); err == nil {
		for _, rec := range set.Items() {
			if rule, err := as[values.BindingRule](rec); err == nil {
				rules = append(rules, rule)
				seenRuleIDs[catalog.RuleID(rule)] = true
			}
		}
	}
	if baseCat != nil {
		before, _ := s.bindings()
		removed := map[string]bool{}
		for _, rec := range before {
			if rule, err := as[values.BindingRule](rec); err == nil {
				removed[catalog.RuleID(rule)] = true
			}
		}
		snap := baseCat.Reader().Open()
		addRule := func(r values.BindingRule) {
			id := catalog.RuleID(r)
			if !seenRuleIDs[id] && !removed[id] {
				seenRuleIDs[id] = true
				rules = append(rules, r)
			}
		}
		for _, v := range snap.AllVerbs() {
			if v.NounKind != "" {
				for _, r := range snap.Noun(v.NounKind).BindingRules() {
					addRule(r)
				}
			}
		}
		for _, r := range snap.Noun("*").BindingRules() {
			addRule(r)
		}
		for _, r := range snap.CaptureBindings() {
			addRule(r)
		}
	}

	analyzed := catalog.AnalyzeRules(rules, verbs)
	s.mu.Lock()
	if s.rev == rev {
		s.conflictRev = rev
		s.conflicts = analyzed
	}
	s.mu.Unlock()
	return analyzed
}

// UnifiedDiff returns standard unified diff output (---/+++/@@/-/+) consumed
// directly by ui.buildDiff. Pass zero ref to diff every dirty record.
func (s *studioSandbox) UnifiedDiff(ref values.Ref) string {
	targets := []values.Ref{ref}
	if ref.IsZero() {
		targets = s.DirtyRefs()
	}
	if len(targets) == 0 {
		return "No changes"
	}
	var blocks []string
	for _, target := range targets {
		if block := s.unifiedDiffOne(target); block != "" {
			blocks = append(blocks, block)
		}
	}
	if len(blocks) == 0 {
		return "No changes"
	}
	return strings.Join(blocks, "\n")
}

func (s *studioSandbox) unifiedDiffOne(ref values.Ref) string {
	s.mu.RLock()
	origin := s.originLocked(ref)
	createdRec, isCreated := s.created[origin]
	draftRec, isDraft := s.drafts[origin]
	origRec := s.originalLocked(origin)
	copyFrom := s.copyOrigin[origin]
	copyBase := values.CopyJSONMap(s.copyBaseline[origin])
	s.mu.RUnlock()

	if isCreated {
		afterText := marshalCanonicalJSON(createdRec.Raw())
		if !copyFrom.IsZero() && len(copyBase) > 0 {
			return formatUnifiedDiff("a/"+copyFrom.String(), "b/"+createdRec.Ref().String(), marshalCanonicalJSON(copyBase), afterText)
		}
		return formatUnifiedDiff("/dev/null", "b/"+createdRec.Ref().String(), "", afterText)
	}
	if !isDraft {
		return ""
	}
	beforeText := marshalCanonicalJSON(origRec.Raw())
	afterText := marshalCanonicalJSON(draftRec.Raw())
	if beforeText == afterText {
		return ""
	}
	return formatUnifiedDiff("a/"+origin.String(), "b/"+draftRec.Ref().String(), beforeText, afterText)
}

func marshalCanonicalJSON(raw values.Map) string {
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Sprint(raw)
	}
	return string(b)
}

func splitNonEmptyLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

type diffOp struct {
	kind       byte
	text       string
	oldN, newN int
}

func formatUnifiedDiff(oldLabel, newLabel, beforeText, afterText string) string {
	ops := diffLines(splitNonEmptyLines(beforeText), splitNonEmptyLines(afterText))
	if !slices.ContainsFunc(ops, func(op diffOp) bool { return op.kind != ' ' }) {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", oldLabel, newLabel)
	const ctx = 1
	for i, n := 0, len(ops); i < n; {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		start, end := max(0, i-ctx), i
		for end < n {
			if ops[end].kind != ' ' {
				end++
				continue
			}
			run := end
			for run < n && ops[run].kind == ' ' {
				run++
			}
			if run < n && run-end <= ctx*2 {
				end = run
				continue
			}
			end = min(n, end+ctx)
			break
		}
		os, oc, ns, nc := hunkSpan(ops, start, end)
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", os, oc, ns, nc)
		for k := start; k < end; k++ {
			out.WriteByte(ops[k].kind)
			out.WriteString(ops[k].text)
			out.WriteByte('\n')
		}
		i = end
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func diffLines(a, b []string) []diffOp {
	m, n := len(a), len(b)
	if int64(m+1)*int64(n+1) > 1_000_000 {
		return diffLargeText(a, b)
	}
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	var ops []diffOp
	for i, j := 0, 0; i < m || j < n; {
		switch {
		case i < m && j < n && a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i], i + 1, j + 1})
			i++
			j++
		case i < m && (j == n || dp[i+1][j] >= dp[i][j+1]):
			ops = append(ops, diffOp{'-', a[i], i + 1, j + 1})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j], i + 1, j + 1})
			j++
		}
	}
	return ops
}

// diffLargeText preserves common edges and groups the intervening replacement.
// It keeps a unified diff available without a quadratic work table.
func diffLargeText(a, b []string) []diffOp {
	prefix := 0
	for prefix < min(len(a), len(b)) && a[prefix] == b[prefix] {
		prefix++
	}
	left, right := len(a), len(b)
	for left > prefix && right > prefix && a[left-1] == b[right-1] {
		left--
		right--
	}
	ops := make([]diffOp, 0, len(a)+right-prefix)
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{' ', a[i], i + 1, i + 1})
	}
	for i := prefix; i < left; i++ {
		ops = append(ops, diffOp{'-', a[i], i + 1, prefix + 1})
	}
	for i := prefix; i < right; i++ {
		ops = append(ops, diffOp{'+', b[i], left + 1, i + 1})
	}
	for i := left; i < len(a); i++ {
		ops = append(ops, diffOp{' ', a[i], i + 1, right + i - left + 1})
	}
	return ops
}

func hunkSpan(ops []diffOp, start, end int) (oldStart, oldCount, newStart, newCount int) {
	for k := start; k < end; k++ {
		if ops[k].kind != '+' {
			if oldStart == 0 {
				oldStart = ops[k].oldN
			}
			oldCount++
		}
		if ops[k].kind != '-' {
			if newStart == 0 {
				newStart = ops[k].newN
			}
			newCount++
		}
	}
	return oldStart, oldCount, newStart, newCount
}

// --- Live Noun Schema Synthesis from Sandbox Drafts ---

func (s *studioSandbox) hasDraftNounLocked(kind string) bool {
	_, ok := s.findDraftNounLocked(kind)
	return ok
}

func (s *studioSandbox) findDraftNounLocked(kind string) (values.Record, bool) {
	if kind == "" {
		return values.Record{}, false
	}
	ref := values.Ref{Kind: "noun", ID: kind}
	if rec, ok := s.drafts[ref]; ok {
		return rec, true
	}
	if rec, ok := s.created[ref]; ok {
		return rec, true
	}
	for _, m := range []map[values.Ref]values.Record{s.drafts, s.created} {
		for _, rec := range m {
			if rec.Kind() == "noun" && (rec.Ref().ID == kind || values.Args(rec.Raw()).String("kind", "") == kind) {
				return rec, true
			}
		}
	}
	return values.Record{}, false
}

func (s *studioSandbox) draftSchema(kind string) (values.Schema, bool) {
	s.mu.RLock()
	rec, ok := s.findDraftNounLocked(kind)
	base := s.base
	s.mu.RUnlock()
	if !ok {
		return values.Schema{}, false
	}
	var fallback values.Schema
	var hasFallback bool
	if base != nil {
		fallback, hasFallback = base.Schema(kind)
	}
	return synthesizeSchemaFromNoun(rec, fallback, hasFallback), true
}

func synthesizeSchemaFromNoun(rec values.Record, fallback values.Schema, hasFallback bool) values.Schema {
	raw := rec.Raw()
	args := values.Args(raw)
	kind := cmp.Or(args.String("kind", ""), rec.Ref().ID, fallback.Kind)
	out := fallback
	if !hasFallback {
		out = values.Schema{Kind: kind}
	}
	out.Kind = kind
	out.Title = cmp.Or(args.String("title", ""), out.Title, kind)
	out.Plural = cmp.Or(args.String("plural", ""), out.Plural, out.Title+"s")
	if icon := args.String("icon", ""); icon != "" {
		out.Icon = icon
	}
	if sf := args.String("summaryField", ""); sf != "" {
		out.SummaryField = sf
	}
	if cols := stringSliceFromAny(raw["defaultColumns"]); len(cols) > 0 {
		out.DefaultColumns = cols
	}
	if parent, ok := raw["parent"].(string); ok {
		out.Parent = parent
	}
	if refs := stringSliceFromAny(raw["refs"]); len(refs) > 0 {
		out.Refs = refs
	}
	if rawFields, exists := raw["fields"]; exists {
		parsed := parseDraftSchemaFields(rawFields)
		own := make(map[string]bool, len(parsed))
		for _, f := range parsed {
			own[f.Name] = true
		}
		for _, uf := range records.UniversalProperties() {
			if own[uf.Name] {
				uf.Name = "*." + uf.Name
			}
			parsed = append(parsed, uf)
		}
		out.Fields = parsed
	} else if len(out.Fields) == 0 {
		out.Fields = records.UniversalProperties()
	}
	return out
}

func parseDraftSchemaFields(raw any) []values.Field {
	var items []any
	switch v := raw.(type) {
	case []any:
		items = v
	case []values.Map:
		items = make([]any, len(v))
		for i, m := range v {
			items[i] = m
		}
	default:
		return nil
	}
	out := make([]values.Field, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			if vm, ok2 := item.(values.Map); ok2 {
				m = map[string]any(vm)
			} else {
				continue
			}
		}
		args := values.Args(m)
		name := strings.TrimSpace(args.String("name", ""))
		if name == "" {
			continue
		}
		choices := parseFieldChoices(m["choices"], m["enum"])
		refKind := args.String("refKind", "")
		if refKind == "" {
			if rk := stringSliceFromAny(m["refKinds"]); len(rk) > 0 {
				refKind = rk[0]
			}
		}
		f := values.Field{
			Name:    name,
			Label:   cmp.Or(args.String("label", ""), name),
			Kind:    parseFieldKind(args.String("kind", ""), args.String("type", ""), len(choices) > 0, refKind != ""),
			RefKind: refKind,
			Choices: choices,
		}
		if pres, ok := m["presentation"].(map[string]any); ok {
			f = f.WithPresentation(values.Map(pres))
		} else if sec := args.String("section", ""); sec != "" {
			f = f.WithPresentation(values.Map{"section": sec})
		}
		out = append(out, f)
	}
	return out
}

func parseFieldKind(kindStr, typeStr string, hasChoices, hasRef bool) values.FieldKind {
	k := strings.ToLower(strings.TrimSpace(kindStr))
	switch k {
	case string(values.FieldNumber), string(values.FieldBool), string(values.FieldChoice),
		string(values.FieldMulti), string(values.FieldRef), string(values.FieldObject), string(values.FieldTime):
		return values.FieldKind(k)
	case string(values.FieldList):
		if hasChoices || hasRef {
			return values.FieldMulti
		}
		return values.FieldList
	case string(values.FieldText):
		if hasChoices {
			return values.FieldChoice
		}
		return values.FieldText
	}
	switch strings.ToLower(strings.TrimSpace(typeStr)) {
	case "int", "float", "number":
		return values.FieldNumber
	case "bool", "boolean":
		return values.FieldBool
	case "ref":
		return values.FieldRef
	case "list":
		if hasChoices || hasRef {
			return values.FieldMulti
		}
		return values.FieldList
	case "object":
		return values.FieldObject
	}
	if hasChoices {
		return values.FieldChoice
	}
	if hasRef {
		return values.FieldRef
	}
	return values.FieldText
}

func parseFieldChoices(rawChoices, rawEnum any) []values.ChoiceOption {
	var out []values.ChoiceOption
	if items, ok := rawChoices.([]any); ok {
		for _, item := range items {
			switch v := item.(type) {
			case string:
				if v != "" {
					out = append(out, values.ChoiceOption{Value: v, Label: v})
				}
			case map[string]any:
				a := values.Args(v)
				if val := a.String("value", ""); val != "" {
					out = append(out, values.ChoiceOption{Value: val, Label: cmp.Or(a.String("label", ""), val), Tone: a.String("tone", "")})
				}
			}
		}
	}
	if len(out) == 0 {
		for _, s := range stringSliceFromAny(rawEnum) {
			out = append(out, values.ChoiceOption{Value: s, Label: s})
		}
	}
	return out
}

func stringSliceFromAny(v any) []string {
	switch s := v.(type) {
	case []string:
		return slices.Clone(s)
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok && str != "" {
				out = append(out, str)
			}
		}
		return out
	}
	return nil
}
