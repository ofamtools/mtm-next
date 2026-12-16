package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/subsystems/values"
)

// SubmitCheckVerb names the verb an agent calls to report its StepCheck.
const SubmitCheckVerb = "pipeline.submit_check"

// StepDispatchPlan is the pure, sealed description of how to hand one step to its executor:
// the prompt, working directory, agent profile, model, and lane title. Building it does no I/O.
type StepDispatchPlan struct {
	runRef       values.Ref
	stepRef      values.Ref
	stageSlug    string
	executor     string
	prompt       string
	cwd          string
	agentProfile string
	harness      string
	model        string
	laneTitle    string
	submitCall   string
}

// BuildStepDispatchPlan projects (run, stage, step) into a StepDispatchPlan.
func BuildStepDispatchPlan(run Run, stage ResolvedStage, step Step) StepDispatchPlan {
	agentProfile := firstNonEmpty(step.AgentProfile(), stage.AgentProfile())
	return StepDispatchPlan{
		runRef:       run.Ref(),
		stepRef:      step.Ref(),
		stageSlug:    stage.Slug(),
		executor:     firstNonEmpty(step.Executor(), stage.Executor()),
		prompt:       dispatchPrompt(run, stage, step, agentProfile),
		cwd:          firstNonEmpty(run.WorktreePath(), run.RepoPath()),
		agentProfile: agentProfile,
		harness:      dispatchHarness(run, agentProfile),
		model:        firstNonEmpty(step.Model(), stage.Model()),
		laneTitle:    dispatchLaneTitle(run, stage, step),
		submitCall:   submitCheckCall(run.Ref(), step.Ref(), stage.CheckSchema()),
	}
}

// RunRef identifies the run the step belongs to.
func (p StepDispatchPlan) RunRef() values.Ref { return p.runRef }

// StepRef identifies the step being dispatched.
func (p StepDispatchPlan) StepRef() values.Ref { return p.stepRef }

// StageSlug returns the slug of the stage being executed.
func (p StepDispatchPlan) StageSlug() string { return p.stageSlug }

// Executor returns the stage execution mode (agent, deterministic, human_qa, action).
func (p StepDispatchPlan) Executor() string { return p.executor }

// Prompt returns the full agent prompt, including the exact submit_check call.
func (p StepDispatchPlan) Prompt() string { return p.prompt }

// Cwd returns the working directory: the run's worktree path, else its repo path.
func (p StepDispatchPlan) Cwd() string { return p.cwd }

// AgentProfile returns the agent profile to launch.
func (p StepDispatchPlan) AgentProfile() string { return p.agentProfile }

// Harness returns the run-level harness to launch with when the run's own agent
// default reached this stage (a per-stage override replaces it); empty otherwise.
func (p StepDispatchPlan) Harness() string { return p.harness }

// Model returns the model to launch with.
func (p StepDispatchPlan) Model() string { return p.model }

// LaneTitle returns the title for the stage lane that tracks this step.
func (p StepDispatchPlan) LaneTitle() string { return p.laneTitle }

// SubmitCheckCall returns the exact CLI call the prompt asks the agent to make.
func (p StepDispatchPlan) SubmitCheckCall() string { return p.submitCall }

func dispatchPrompt(run Run, stage ResolvedStage, step Step, agentProfile string) string {
	var body strings.Builder
	if base := strings.TrimSpace(stage.BasePrompt()); base != "" {
		body.WriteString(base)
		body.WriteString("\n\n")
	}
	body.WriteString("## Pipeline Step\n")
	fmt.Fprintf(&body, "- **Run:** `%s` (%s)\n", run.Ref(), run.Title())
	fmt.Fprintf(&body, "- **Step:** `%s`\n", step.Ref())
	fmt.Fprintf(&body, "- **Stage:** %s (`%s`), attempt %d\n", stage.Title(), stage.Slug(), max(step.Attempt(), 1))
	if branch := run.Branch(); branch != "" {
		fmt.Fprintf(&body, "- **Branch:** `%s`\n", branch)
	}
	if cwd := firstNonEmpty(run.WorktreePath(), run.RepoPath()); cwd != "" {
		fmt.Fprintf(&body, "- **Working directory:** `%s`\n", cwd)
	}

	if contexts := stage.ContextPresets(); len(contexts) > 0 {
		fmt.Fprintf(&body, "- **Context presets:** %s\n", strings.Join(contexts, ", "))
	}
	if extra := strings.TrimSpace(run.AppendPrompt()); extra != "" {
		body.WriteString("\n## Run Instructions\n")
		body.WriteString(extra)
		body.WriteString("\n")
	}

	schema := stage.CheckSchema()
	body.WriteString("\n## StepCheck Contract\n")
	body.WriteString("Report `overall_status` (`pass` or `fail`) and one entry in `items` for each required check")
	body.WriteString(" (`status`: `pass`, `fail` or `skip`, plus `summary_or_reason`).")
	body.WriteString(" Optional `new_work.tasks` lists follow-up tasks.\n")
	if len(schema) == 0 {
		body.WriteString("- Required items: none\n")
	} else {
		for _, item := range schema {
			fmt.Fprintf(&body, "- Required item: `%s`\n", item)
		}
	}

	body.WriteString("\n## Submit\n")
	body.WriteString("When the stage is finished, submit the check with exactly this call (fill in each reason; use `fail` where a check failed):\n\n")
	body.WriteString("```bash\n")
	body.WriteString(submitCheckCall(run.Ref(), step.Ref(), schema))
	body.WriteString("\n```\n")

	related := []values.Ref{run.Ref()}
	related = append(related, run.TaskRefs()...)
	related = append(related, run.LaneRef(), run.ProjectRef())
	return BuildAgentHandoff(AgentHandoffSpec{
		FocusedRef:   step.Ref(),
		RelatedRefs:  related,
		Prompt:       body.String(),
		AgentProfile: agentProfile,
	}).RenderedPrompt()
}

func submitCheckCall(runRef, stepRef values.Ref, schema []string) string {
	items := make(map[string]CheckItem, len(schema))
	for _, name := range schema {
		items[name] = CheckItem{Status: "pass", SummaryOrReason: "<reason>"}
	}
	check := marshalPlain(StepCheck{Items: items, OverallStatus: "pass", Summary: "<summary>"})
	args := marshalPlain(map[string]string{
		"run":       runRef.String(),
		"step":      stepRef.String(),
		"checkJSON": check,
	})
	return fmt.Sprintf("mtm mcp call %s '%s'", SubmitCheckVerb, strings.ReplaceAll(args, "'", `'\''`))
}

// marshalPlain encodes v as compact JSON without HTML escaping, so placeholders stay readable.
func marshalPlain(v any) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(buf.String())
}

func dispatchLaneTitle(run Run, stage ResolvedStage, step Step) string {
	title := fmt.Sprintf("%s · %s", run.Title(), stage.Title())
	if step.Attempt() > 1 {
		title = fmt.Sprintf("%s (attempt %d)", title, step.Attempt())
	}
	return title
}

// dispatchHarness returns the run's harness when the stage still uses the run-level agent
// default: the harness itself, or the run's agent profile when both were given.
func dispatchHarness(run Run, agentProfile string) string {
	harness := run.Harness()
	if harness == "" {
		return ""
	}
	if agentProfile == harness || (!run.AgentProfile().IsZero() && agentProfile == run.AgentProfile().String()) {
		return harness
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
