package subsystems

import (
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/catalog"
	"ofam.dev/mtm-next/subsystems/ui"
	"ofam.dev/mtm-next/subsystems/values"
)

// bindingDiagnostics replaces the inspected record with its current draft,
// then delegates every conflict decision to the catalog's shared analyzer.
func bindingDiagnostics(draft values.Record) ([]ui.Diagnostic, error) {
	reader := draft.Reader()
	if reader == nil {
		return nil, fmt.Errorf("record has no graph reader")
	}
	bindings, err := reader.Query(values.QuerySpec{Kind: "binding"})
	if err != nil {
		return nil, err
	}
	verbRecords, err := reader.Query(values.QuerySpec{Kind: "verb"})
	if err != nil {
		return nil, err
	}
	verbs := make([]values.VerbSpec, 0, verbRecords.Len())
	for _, rec := range verbRecords.Items() {
		verb, err := as[values.VerbSpec](rec)
		if err != nil {
			return nil, err
		}
		verbs = append(verbs, verb)
	}
	target, err := as[values.BindingRule](draft)
	if err != nil {
		return nil, err
	}
	rules := make([]values.BindingRule, 0, bindings.Len()+1)
	peers := map[string][]values.Record{}
	found := false
	for _, rec := range bindings.Items() {
		if rec.Ref() == draft.Ref() {
			rec, found = draft, true
		}
		rule, err := as[values.BindingRule](rec)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
		id := catalog.RuleID(rule)
		peers[id] = append(peers[id], rec)
	}
	if !found {
		rules = append(rules, target)
	}
	id := catalog.RuleID(target)
	conflicts := collectRuleConflicts(catalog.AnalyzeRules(rules, verbs), id, "")
	out := make([]ui.Diagnostic, 0, len(conflicts))
	seen := map[string]bool{}
	for _, conflict := range conflicts {
		peerID := conflict.PeerRuleID
		reverse := conflict.RuleID != id
		if reverse {
			peerID = conflict.RuleID
		}
		candidates := peers[peerID]
		if peerID == "" {
			candidates = []values.Record{{}}
		}
		for _, peer := range candidates {
			if peer.Ref() == draft.Ref() {
				continue
			}
			key := string(conflict.Kind) + ":" + peer.Ref().String()
			if seen[key] {
				continue
			}
			seen[key] = true
			summary, tone := conflict.Summary, conflict.Severity
			switch conflict.Kind {
			case catalog.ConflictExactCollision:
				summary = "✕ Exact collision with " + peer.Ref().ID
			case catalog.ConflictUnbound:
				summary = "⊘ unbound · " + conflict.Summary
			case catalog.ConflictShadowed:
				summary = "⚠ Shadowed by " + peer.Ref().ID
				if reverse {
					summary = "⚠ Shadows " + peer.Ref().ID
				}
			}
			detail := conflict.Summary
			if !peer.Ref().IsZero() {
				rule, _ := as[values.BindingRule](peer)
				detail = fmt.Sprintf("id=%s · mode=%s · nounKind=%s · keys=%s · verb=%s · when=%s", peer.Ref().ID, rule.Mode, rule.NounKind, strings.Join(rule.Keys, " "), rule.Verb, rule.When)
			}
			out = append(out, ui.Diagnostic{Summary: summary, Detail: detail, Tone: tone})
		}
	}
	if len(out) == 0 {
		out = append(out, ui.Diagnostic{Summary: "✓ No conflicts", Tone: "success"})
	}
	return out, nil
}
