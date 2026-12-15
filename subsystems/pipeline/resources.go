package pipeline

import (
	"fmt"
	"slices"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// ResourceAction is the deterministic decision produced by EvaluateResources.
type ResourceAction string

const (
	ResourceAllow             ResourceAction = "allow"
	ResourceWarn              ResourceAction = "warn"
	ResourceAutoPurge         ResourceAction = "auto_purge"
	ResourceBlockAndRemediate ResourceAction = "block_and_remediate"
)

// ResourcePolicy configures thresholds, idle-safe cache purges, and remediation routing.
type ResourcePolicy struct {
	MaxParallelRuns    int      `json:"maxParallelRuns,omitempty"`
	WarnFreeDiskGB     float64  `json:"warnFreeDiskGB,omitempty"`
	MinFreeDiskGB      float64  `json:"minFreeDiskGB,omitempty"`
	MaxCPUPercent      float64  `json:"maxCPUPercent,omitempty"`
	MaxLoadAvg         float64  `json:"maxLoadAvg,omitempty"`
	MaxActiveWorktrees int      `json:"maxActiveWorktrees,omitempty"`
	AutoPurgeWhenIdle  bool     `json:"autoPurgeWhenIdle,omitempty"`
	PurgePaths         []string `json:"purgePaths,omitempty"`
	RemediationConfig  string   `json:"remediationConfig,omitempty"`
	RemediationPrompt  string   `json:"remediationPrompt,omitempty"`
}

// ResourceSnapshot captures live host and workspace metrics supplied by the caller.
type ResourceSnapshot struct {
	FreeDiskGB      float64            `json:"freeDiskGB"`
	CPUPercent      float64            `json:"cpuPercent"`
	LoadAvg1m       float64            `json:"loadAvg1m"`
	ActiveRuns      int                `json:"activeRuns"`
	ActiveWorktrees int                `json:"activeWorktrees"`
	ActiveWorkers   int                `json:"activeWorkers"`
	CacheSizesMB    map[string]float64 `json:"cacheSizesMB,omitempty"`
}

// ResourceGateDecision is the sealed result of evaluating a ResourceSnapshot against a ResourcePolicy.
type ResourceGateDecision struct {
	action            ResourceAction
	reasons           []string
	warnings          []string
	purgePaths        []string
	remediationConfig string
	remediationPrompt string
}

// Action returns the deterministic gate verdict.
func (d ResourceGateDecision) Action() ResourceAction { return d.action }

// Allowed reports whether new pipeline work or worktree creation may proceed.
func (d ResourceGateDecision) Allowed() bool {
	return d.action == ResourceAllow || d.action == ResourceWarn
}

// Reasons returns blocking or remediation reasons.
func (d ResourceGateDecision) Reasons() []string { return slices.Clone(d.reasons) }

// Warnings returns non-blocking resource warnings.
func (d ResourceGateDecision) Warnings() []string { return slices.Clone(d.warnings) }

// PurgePaths returns cache/worktree paths eligible for automatic cleanup when idle.
func (d ResourceGateDecision) PurgePaths() []string { return slices.Clone(d.purgePaths) }

// RemediationConfig returns the configured pipeline.config slug for self-healing remediation.
func (d ResourceGateDecision) RemediationConfig() string { return d.remediationConfig }

// RemediationPrompt returns the context-rich prompt for a remediation agent when blocked.
func (d ResourceGateDecision) RemediationPrompt() string { return d.remediationPrompt }

// EvaluateResources checks host/workspace metrics against configurable thresholds.
func EvaluateResources(policy ResourcePolicy, snap ResourceSnapshot) ResourceGateDecision {
	var reasons []string
	var warnings []string

	lowDisk := policy.MinFreeDiskGB > 0 && snap.FreeDiskGB < policy.MinFreeDiskGB
	warnDisk := !lowDisk && policy.WarnFreeDiskGB > 0 && snap.FreeDiskGB < policy.WarnFreeDiskGB
	if lowDisk {
		reasons = append(reasons, fmt.Sprintf("free disk %.1f GB below minimum %.1f GB", snap.FreeDiskGB, policy.MinFreeDiskGB))
	} else if warnDisk {
		warnings = append(warnings, fmt.Sprintf("free disk %.1f GB below warning threshold %.1f GB", snap.FreeDiskGB, policy.WarnFreeDiskGB))
	}
	if policy.MaxCPUPercent > 0 && snap.CPUPercent >= policy.MaxCPUPercent {
		reasons = append(reasons, fmt.Sprintf("CPU %.1f%% at or above limit %.1f%%", snap.CPUPercent, policy.MaxCPUPercent))
	}
	if policy.MaxLoadAvg > 0 && snap.LoadAvg1m >= policy.MaxLoadAvg {
		reasons = append(reasons, fmt.Sprintf("load avg %.2f at or above limit %.2f", snap.LoadAvg1m, policy.MaxLoadAvg))
	}
	if policy.MaxActiveWorktrees > 0 && snap.ActiveWorktrees >= policy.MaxActiveWorktrees {
		reasons = append(reasons, fmt.Sprintf("active worktrees %d at or above limit %d", snap.ActiveWorktrees, policy.MaxActiveWorktrees))
	}
	if policy.MaxParallelRuns > 0 && snap.ActiveRuns >= policy.MaxParallelRuns {
		reasons = append(reasons, fmt.Sprintf("parallel runs %d at or above limit %d", snap.ActiveRuns, policy.MaxParallelRuns))
	}

	if len(reasons) == 0 {
		if len(warnings) > 0 {
			return ResourceGateDecision{action: ResourceWarn, warnings: warnings}
		}
		return ResourceGateDecision{action: ResourceAllow}
	}

	// When disk is low and all workers are idle, prefer deterministic cache purge first.
	if lowDisk && len(reasons) == 1 && policy.AutoPurgeWhenIdle && snap.ActiveWorkers == 0 && len(policy.PurgePaths) > 0 {
		return ResourceGateDecision{
			action:     ResourceAutoPurge,
			reasons:    reasons,
			warnings:   warnings,
			purgePaths: slices.Clone(policy.PurgePaths),
		}
	}

	prompt := strings.TrimSpace(policy.RemediationPrompt)
	if prompt == "" {
		prompt = fmt.Sprintf(
			"Resource gate tripped (%s). Inspect disk (%.1f GB free), CPU (%.1f%%), worktrees (%d), and caches; clean safe stale artifacts and report root cause.",
			strings.Join(reasons, "; "), snap.FreeDiskGB, snap.CPUPercent, snap.ActiveWorktrees,
		)
	}
	return ResourceGateDecision{
		action:            ResourceBlockAndRemediate,
		reasons:           reasons,
		warnings:          warnings,
		purgePaths:        slices.Clone(policy.PurgePaths),
		remediationConfig: policy.RemediationConfig,
		remediationPrompt: prompt,
	}
}

// AgentHandoffSpec captures ambient UI/record context when kicking off an agent from any phase or step.
type AgentHandoffSpec struct {
	PageID          string            `json:"pageId"`
	FocusedRef      values.Ref        `json:"focusedRef"`
	RelatedRefs     []values.Ref      `json:"relatedRefs,omitempty"`
	Prompt          string            `json:"prompt"`
	AgentProfile    string            `json:"agentProfile,omitempty"`
	ShareableFields map[string]string `json:"shareableFields,omitempty"`
}

// AgentHandoff is the sealed prompt packet handed to an agent invoked in place.
type AgentHandoff struct {
	pageID       string
	focusedRef   values.Ref
	relatedRefs  []values.Ref
	agentProfile string
	rendered     string
}

// PageID returns the originating UI page identifier.
func (h AgentHandoff) PageID() string { return h.pageID }

// FocusedRef returns the primary focused subject reference.
func (h AgentHandoff) FocusedRef() values.Ref { return h.focusedRef }

// RelatedRefs returns the linked context refs included in the handoff.
func (h AgentHandoff) RelatedRefs() []values.Ref { return slices.Clone(h.relatedRefs) }

// AgentProfile returns the selected go-to agent preset slug, if any.
func (h AgentHandoff) AgentProfile() string { return h.agentProfile }

// RenderedPrompt returns the assembled prompt with full ambient subject context.
func (h AgentHandoff) RenderedPrompt() string { return h.rendered }

// BuildAgentHandoff formats a compact, grounded handoff packet from the current page and focused subject.
func BuildAgentHandoff(spec AgentHandoffSpec) AgentHandoff {
	var b strings.Builder
	b.WriteString("## Ambient Subject Context\n")
	if spec.PageID != "" {
		fmt.Fprintf(&b, "- **Page:** `%s`\n", spec.PageID)
	}
	if !spec.FocusedRef.IsZero() {
		fmt.Fprintf(&b, "- **Focused:** `%s`\n", spec.FocusedRef.String())
	}
	if len(spec.RelatedRefs) > 0 {
		refs := make([]string, 0, len(spec.RelatedRefs))
		for _, r := range spec.RelatedRefs {
			if !r.IsZero() {
				refs = append(refs, "`"+r.String()+"`")
			}
		}
		if len(refs) > 0 {
			fmt.Fprintf(&b, "- **Related:** %s\n", strings.Join(refs, ", "))
		}
	}
	if len(spec.ShareableFields) > 0 {
		keys := make([]string, 0, len(spec.ShareableFields))
		for k := range spec.ShareableFields {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if v := strings.TrimSpace(spec.ShareableFields[k]); v != "" {
				fmt.Fprintf(&b, "- **%s:** %s\n", k, v)
			}
		}
	}
	if p := strings.TrimSpace(spec.Prompt); p != "" {
		b.WriteString("\n## Request\n")
		b.WriteString(p)
		b.WriteString("\n")
	}
	return AgentHandoff{
		pageID:       spec.PageID,
		focusedRef:   spec.FocusedRef,
		relatedRefs:  slices.Clone(spec.RelatedRefs),
		agentProfile: spec.AgentProfile,
		rendered:     b.String(),
	}
}

// ReviewConcern represents one questionable architectural or risk item warranting human review.
type ReviewConcern struct {
	Severity     string `json:"severity"`
	Where        string `json:"where"`
	Title        string `json:"title"`
	WhyItMatters string `json:"whyItMatters"`
	Walkthrough  string `json:"walkthrough"`
	Alternative  string `json:"alternative,omitempty"`
}

// ReviewVerdict summarizes an engineering review pass.
type ReviewVerdict struct {
	Verdict  string          `json:"verdict"`
	Summary  string          `json:"summary"`
	Concerns []ReviewConcern `json:"concerns,omitempty"`
}

// ShouldCreateWalkthrough returns true ONLY when there are real concerns worth a human walkthrough artifact.
func ShouldCreateWalkthrough(verdict ReviewVerdict) bool {
	return len(verdict.Concerns) > 0
}

// FormatWalkthroughReport builds a senior-engineer walkthrough Markdown artifact for questionable findings.
func FormatWalkthroughReport(run Run, verdict ReviewVerdict) string {
	if !ShouldCreateWalkthrough(verdict) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Engineering Review Walkthrough: %s\n\n", run.Title())
	fmt.Fprintf(&b, "- **Run:** `%s`\n", run.Ref().String())
	if br := run.Branch(); br != "" {
		fmt.Fprintf(&b, "- **Branch:** `%s`\n", br)
	}
	fmt.Fprintf(&b, "- **Verdict:** `%s` (%d concern(s))\n", verdict.Verdict, len(verdict.Concerns))
	if s := strings.TrimSpace(verdict.Summary); s != "" {
		fmt.Fprintf(&b, "\n%s\n", s)
	}
	for i, c := range verdict.Concerns {
		fmt.Fprintf(&b, "\n## %d. [%s] %s\n", i+1, strings.ToUpper(c.Severity), c.Title)
		if c.Where != "" {
			fmt.Fprintf(&b, "- **Where:** `%s`\n", c.Where)
		}
		if c.WhyItMatters != "" {
			fmt.Fprintf(&b, "- **Why it matters:** %s\n", c.WhyItMatters)
		}
		if c.Walkthrough != "" {
			fmt.Fprintf(&b, "- **Walkthrough:** %s\n", c.Walkthrough)
		}
		if c.Alternative != "" {
			fmt.Fprintf(&b, "- **Alternative:** %s\n", c.Alternative)
		}
	}
	return b.String()
}
