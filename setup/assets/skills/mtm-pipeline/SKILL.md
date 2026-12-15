---
name: mtm-pipeline
description: Composes, tests, and runs repo-agnostic Matomeru pipelines, agent profiles, context presets, phases, configs, and QA checklists via CLI and MCP. Use when building custom or on-call agents, wiring context presets, authoring phases or pipelines, testing in the Pipeline Playground, or calling `pipeline.*` verbs.
---

# mtm-pipeline

Composable, repo-agnostic, company-agnostic workflow engine built on first-class Matomeru records. Works for Go/TS/Python services, web apps, on-call incident response, Q&A, research, and OFAM repos with zero hardcoded org context.

Read anytime with `mtm-next skill mtm-pipeline` (auto-synced to Claude, Codex, Gemini, and Agents via `mtm setup sync`).

## Mental Model

- **Deterministic Go engine owns state:** transitions, contract-test locks (`contractSHA`, `lockedFiles`), affected-package test selection, cross-run file-touch conflict detection, trial builds, 1-by-1 QA checklists, and conflict-safe merge.
- **LLMs own focused cognitive phases:** execute one scoped step and submit structured `StepCheck` JSON (`pipeline.submit_check`).
- **End-to-end flow:** `Ideas (concept)` → `Refiner Preset` → `Tasks` → `Pipeline Run` → `Pre-Merge 1-by-1 QA Checklist` ("how to get there" + pass/fail punch-list loop back to implementation) → `Conflict-Safe Merge`.

## 4-Level Preset Cascade

Every stage resolves deterministically from base defaults to run-specific overrides (`ResolvePlan`):

1. **Building blocks:** `model` + `agent.profile` (harness, model, `reasoningLevel`, `systemPrompt`) + `context.preset` (paths/directories, tags, `officialOnly` prompt gate).
2. **`pipeline.phase` (base):** reusable stage blueprint (`slug`, `executor`, optional `basePrompt`, `defaultAgent`, `recommendedModel`, `defaultContexts`, `checkSchema`, `loopBackTo`).
3. **`pipeline` (pure topology):** ordered `stages[]` flow + `defaultRequireQA` + optional `stageOverrides`.
4. **`pipeline.config` (binding):** binds one `pipeline` + `defaultAgent`, `defaultModel`, `defaultContexts`, `refinerPreset`, `defaultRequireQA`, and per-phase `stageOverrides` (keyed by slug or `"*"`).
5. **`pipeline.run` (execution):** attaches 1+ `tasks[]`, branch/worktree, `requireQA` toggle (`false` auto-skips QA), and final per-run `overrides`.

## Copy-Paste Recipes

Every recipe uses `mtm mcp call data.create '<json>'` (works identically through the `mtm` MCP gateway on any machine).

### 1. On-Call & Custom Agent Profiles (`agent.profile`)

Supported `reasoningLevel`: `low`, `medium`, `high`, `xhigh`, `inherit`.

```sh
mtm mcp call data.create '{
  "kind": "agent.profile",
  "fields": {
    "name": "On-Call Incident Triage",
    "role": "triage",
    "harness": "claude-fable",
    "model": "claude-sonnet",
    "reasoningLevel": "high",
    "systemPrompt": "Triage production alerts fast. Read runbooks and logs first, isolate blast radius, propose minimal mitigation and rollback steps, and never mutate live state without confirmation.",
    "tags": ["oncall", "incident"]
  }
}'
```

### 2. Custom Context Presets (`context.preset`)

Use labeled `directories`, `subscribeTags`, and `officialOnly: true` as a 2-key prompt gate so attaching a preset for discovery never bloats LLM prompts unless explicitly opted in:

```sh
mtm mcp call data.create '{
  "kind": "context.preset",
  "fields": {
    "title": "Checkout Service On-Call Bundle",
    "slug": "checkout-oncall",
    "description": "Runbooks, dashboards, and SLO definitions for checkout alerts.",
    "contexts": ["runbook.checkout", "slo.checkout"],
    "paths": ["docs/runbooks/checkout.md", "services/checkout/"],
    "directories": [
      {"label": "Checkout Service", "path": "services/checkout"},
      {"label": "Runbooks", "path": "docs/runbooks"}
    ],
    "subscribeTags": ["oncall", "checkout", "sev1"],
    "officialOnly": true,
    "notes": "Load only official runbook entries into prompts unless deeper context is requested."
  }
}'
```

### 3. Custom Phase Presets (`pipeline.phase`)

Executors: `agent`, `deterministic`, `human_qa` (or `human`), `action`. `basePrompt` is optional for deterministic/action phases.

```sh
mtm mcp call data.create '{
  "kind": "pipeline.phase",
  "fields": {
    "title": "Incident Triage & Mitigation Plan",
    "slug": "incident-triage",
    "executor": "agent",
    "basePrompt": "Inspect alert payload, logs, and recent deploys. Output root-cause hypothesis, blast radius, and rollback/fix options, then submit StepCheck JSON.",
    "defaultAgent": "agent.profile:<PROFILE_ID>",
    "recommendedModel": "claude-sonnet",
    "defaultContexts": ["checkout-oncall"],
    "checkSchema": ["root_cause_identified", "mitigation_ready"],
    "loopBackTo": "incident-triage",
    "timeoutSec": 600
  }
}'
```

### 4. Custom Pipeline & Config (`pipeline` + `pipeline.config`)

```sh
mtm mcp call data.create '{
  "kind": "pipeline",
  "fields": {
    "title": "On-Call Hotfix 4-Step",
    "slug": "oncall-hotfix-4step",
    "description": "Triage alert, implement minimal fix, verify tests, and run pre-merge QA.",
    "repoKind": "generic",
    "defaultRequireQA": true,
    "stages": ["incident-triage", "implement", "verify", "pre-merge-qa"]
  }
}'

mtm mcp call data.create '{
  "kind": "pipeline.config",
  "fields": {
    "title": "Checkout On-Call Config",
    "slug": "checkout-oncall-default",
    "pipeline": "pipeline:<PIPELINE_ID>",
    "defaultAgent": "agent.profile:<PROFILE_ID>",
    "defaultModel": "claude-sonnet",
    "defaultContexts": ["checkout-oncall"],
    "defaultRequireQA": true,
    "stageOverrides": "{\"implement\":{\"model\":\"claude-opus\",\"appendPrompt\":\"Keep rollback one commit.\"}}"
  }
}'
```

## Testing in the Pipeline Playground

Always test-drive new phases, overrides, and agents in the zero-side-effect playpen before running against real repos or live incidents:

- **Interactive TUI page:** open `pipeline_playground` (`route.open {"view":"pipeline_playground"}`) to inspect and tweak `configs`, `phases`, `agents`, and `contexts` side-by-side with live `show` details and one-click `Seed Defaults`, `Start Pipeline`, and `Check Conflicts`.
- **Pure Go dry-run preview (`pipeline.PreviewPlayground`):** resolves the real 4-level cascade, previews prompts with `SampleInput`, flags broken `loopBackTo` targets, missing agent/prompt/command wiring, and file/glob conflicts against `ActiveRuns` with zero DB or git writes.
- **Pure Go dry-run simulation (`pipeline.SimulatePlayground`):** replays `StepCheck` outcomes (`pass`, `fail` → `loopBackTo`, QA pause/auto-skip when `requireQA=false`) with the anti-thrash safety breaker (`DefaultRepeatStopCount = 3`) so infinite loops halt cleanly as `paused`.

## Pipeline Verbs & Exact Payloads

| Verb | Purpose |
| --- | --- |
| `pipeline.presets.seed` | Seed built-in starter contexts, phases, pipelines, and configs if absent |
| `pipeline.start` | Start a run from 1+ tasks, config/pipeline preset, QA toggle, and overrides |
| `pipeline.check` | Run deterministic affected-package tests, contract-lock check, and conflict sync |
| `pipeline.submit_check` | Submit structured `StepCheck` JSON for active step to auto-advance or loop back |
| `pipeline.conflicts` | Compute file-touch and owned-glob conflict matrix across active runs |
| `pipeline.qa.open` | Create/open the 1-by-1 pre-merge QA checklist with how-to-get-there steps |
| `pipeline.qa.complete` | Finalize QA: unlock merge if passed, or compile failed punch list and loop back |
| `pipeline.ideas.refine` | Dispatch unrefined `concept` ideas to a Refiner preset to group, split, and emit tasks |

```sh
# 1. Seed starter presets (idempotent unless force=true)
mtm mcp call pipeline.presets.seed '{"project":"project:<PROJ_ID>","force":false}'

# 2. Start a pipeline run
mtm mcp call pipeline.start '{
  "title": "Fix checkout 500 timeout",
  "config": "pipeline.config:<CONFIG_ID>",
  "tasks": ["task:<TASK_ID>"],
  "lane": "lane:<LANE_ID>",
  "project": "project:<PROJ_ID>",
  "repoPath": "/path/to/repo",
  "baseBranch": "main",
  "branch": "work/checkout-timeout",
  "worktreePath": "/path/to/repo/.worktrees/checkout-timeout",
  "requireQA": true,
  "overrides": "{\"verify\":{\"command\":\"go test ./services/checkout/...\"}}"
}'

# 3. Deterministic gate check (dryRun=true computes affected packages without executing tests)
mtm mcp call pipeline.check '{"run":"pipeline.run:<RUN_ID>","baseBranch":"main","dryRun":false}'

# 4. Submit structured StepCheck JSON for the current step
mtm mcp call pipeline.submit_check '{
  "run": "pipeline.run:<RUN_ID>",
  "step": "pipeline.step:<STEP_ID>",
  "summary": "Root cause isolated and fix verified.",
  "checkJSON": "{\"overall_status\":\"pass\",\"items\":{\"tests_ok\":{\"status\":\"pass\",\"summary_or_reason\":\"All affected unit tests passed\"}},\"new_work\":{\"tasks\":[{\"title\":\"Add alert threshold test\",\"priority\":\"medium\"}]}}"
}'

# 5. Cross-run branch conflict matrix
mtm mcp call pipeline.conflicts '{"project":"project:<PROJ_ID>","run":"pipeline.run:<RUN_ID>"}'

# 6. Open 1-by-1 pre-merge QA checklist
mtm mcp call pipeline.qa.open '{
  "run": "pipeline.run:<RUN_ID>",
  "trialBin": "/tmp/trial-bin",
  "items": [
    {
      "title": "Checkout timeout recovery",
      "howToGetThere": "Run trial server and POST /checkout with ?delay=5s",
      "whatToTest": "Verify graceful timeout response and retry header",
      "expectedResult": "HTTP 504 with Retry-After header and zero panic in logs"
    }
  ]
}'

# 7. Complete QA (all passed -> unlocks merge; any failed -> punch list loop back)
mtm mcp call pipeline.qa.complete '{"run":"pipeline.run:<RUN_ID>","checklist":"checklist:<CHK_ID>","notes":"Verified all checks."}'

# 8. Refine unrefined ideas into executable tasks
mtm mcp call pipeline.ideas.refine '{
  "ideas": ["concept:<IDEA_1>", "concept:<IDEA_2>"],
  "config": "pipeline.config:<REFINER_CONFIG_ID>",
  "project": "project:<PROJ_ID>",
  "prompt": "Group overlapping ideas and keep each task under one PR."
}'
```

## StepCheck & Anti-Thrash Rules

- `overall_status`: `pass` | `fail` | `skip`. Every required item in the stage's `checkSchema` must be present with a non-empty `summary_or_reason`.
- A `pass` overall verdict is rejected if any individual check item has `status: "fail"`.
- If the same stage failure repeats **3 times** (`repeatStopCount = 3`), stop looping and escalate with root-cause diagnostics rather than thrashing.
