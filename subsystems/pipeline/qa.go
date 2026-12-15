package pipeline

import (
	"fmt"
	"strings"
)

// BuildQAChecklistPlan produces a pure 1-by-1 pre-merge QA checklist specification
// embedding how-to-get-there, what-to-test, expected-result, and optional frame paths.
func BuildQAChecklistPlan(run Run, trialLaunchCmd string, items []QAItemSpec) QAChecklistPlan {
	title := strings.TrimSpace(run.Title())
	if title == "" {
		title = run.Ref().String()
	}
	launch := strings.TrimSpace(trialLaunchCmd)
	if launch == "" {
		launch = strings.TrimSpace(run.TrialBin())
	}

	var desc strings.Builder
	fmt.Fprintf(&desc, "Pre-merge 1-by-1 QA walkthrough for `%s`.", run.Ref())
	if branch := strings.TrimSpace(run.Branch()); branch != "" {
		fmt.Fprintf(&desc, "\nBranch: `%s`", branch)
	}
	if launch != "" {
		fmt.Fprintf(&desc, "\nLaunch trial build:\n```sh\n%s\n```", launch)
	}
	fmt.Fprintf(&desc, "\nTotal checks: %d", len(items))

	planned := make([]QAChecklistItem, 0, len(items))
	for i, item := range items {
		itemTitle := strings.TrimSpace(item.Title)
		if itemTitle == "" {
			itemTitle = fmt.Sprintf("Check %d", i+1)
		}
		planned = append(planned, QAChecklistItem{
			Index:    i + 1,
			Title:    fmt.Sprintf("%d. %s", i+1, itemTitle),
			Notes:    formatQAItemNotes(item),
			Assignee: strings.TrimSpace(item.Assignee),
			Checked:  false,
		})
	}

	return QAChecklistPlan{
		RunRef:         run.Ref(),
		Title:          fmt.Sprintf("Pre-Merge QA: %s", title),
		Description:    desc.String(),
		TrialLaunchCmd: launch,
		OwnerKind:      KindRun,
		Items:          planned,
	}
}

// CompilePunchList compiles failed QA checklist outcomes into structured feedback
// suitable for routing back to the implementation stage.
func CompilePunchList(outcomes []QAOutcome) PunchList {
	var failed []QAOutcome
	passed := 0
	for _, outcome := range outcomes {
		if outcome.Passed {
			passed++
			continue
		}
		failed = append(failed, outcome)
	}
	if len(failed) == 0 {
		return PunchList{
			PassedCount: passed,
		}
	}
	return PunchList{
		FailedCount: len(failed),
		PassedCount: passed,
		Items:       failed,
		TargetStage: "implement",
		Markdown:    formatPunchListMarkdown(failed),
	}
}

func formatQAItemNotes(item QAItemSpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**How to get there:** %s\n", strings.TrimSpace(item.HowToGetThere))
	fmt.Fprintf(&b, "**What to test:** %s\n", strings.TrimSpace(item.WhatToTest))
	fmt.Fprintf(&b, "**Expected result:** %s", strings.TrimSpace(item.ExpectedResult))
	frames := dedupeStrings(item.FramePaths)
	if len(frames) > 0 {
		b.WriteString("\n**Frames:**")
		for _, frame := range frames {
			fmt.Fprintf(&b, "\n- `%s`", frame)
		}
	}
	return b.String()
}

func formatPunchListMarkdown(failed []QAOutcome) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# QA Punch List (%d failed)\n", len(failed))
	for i, item := range failed {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = fmt.Sprintf("Failed check %d", i+1)
		}
		fmt.Fprintf(&b, "\n## %d. %s\n", i+1, title)
		if actual := strings.TrimSpace(item.ActualResult); actual != "" {
			fmt.Fprintf(&b, "- **Actual result:** %s\n", actual)
		}
		if notes := strings.TrimSpace(item.Notes); notes != "" {
			fmt.Fprintf(&b, "- **Notes:** %s\n", notes)
		}
		frames := dedupeStrings(item.FramePaths)
		if len(frames) > 0 {
			b.WriteString("- **Frames:**\n")
			for _, frame := range frames {
				fmt.Fprintf(&b, "  - `%s`\n", frame)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
