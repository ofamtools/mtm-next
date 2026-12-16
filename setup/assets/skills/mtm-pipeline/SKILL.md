---
name: mtm-pipeline
description: Installs mtm-next on a new machine, then sets up and runs Matomeru pipelines. Covers scanning a machine's real models, the Pipeline Config studio, default models and harnesses, agent profiles, context presets, phases, pipelines, configs, export and import of a setup between machines, and all 16 `pipeline.*` verbs. Use when setting up a machine, editing models, harnesses or presets, or running, checking, pausing or QA-ing a pipeline run.
---

# mtm-pipeline

A pipeline runs one or more tasks through ordered stages.
Each stage is an agent, a deterministic check, or a human QA walk.
Every piece is an ordinary record: `model`, `harness`, `agent.profile`,
`context.preset`, `pipeline.phase`, `pipeline`, `pipeline.config`, `pipeline.run`.
Nothing is hardcoded to a repo, company or provider.

Read this skill anytime: `mtm-next skill mtm-pipeline`.

## Step 1 — Install on a new machine

Needs Go 1.26+, git, and an SSH key that can read `ofamtools/mtm-next`.

```sh
git clone git@github.com:ofamtools/mtm-next.git
cd mtm-next
go build -o ~/bin/mtm-next ./cmd/mtm-next
mtm-next --version
```

Wire harnesses, skills, MCP config and hooks:

```sh
mtm-next setup sync                    # HTTP daemon transport (default)
mtm-next setup sync --transport stdio  # no HTTP daemon on this machine
mtm-next setup check                   # audit: what is wired, what is missing
```

`setup sync` installs every bundled skill (this one included) for Claude,
Codex, Gemini and Agents. Re-run it after every upgrade; it converges.

## Step 2 — Find this machine's real models and repo context

```sh
cd /path/to/your/repo
mtm mcp call pipeline.machine.scan '{"dir":"."}'
```

| Param | Type | Default | What it does |
| --- | --- | --- | --- |
| `dir` | path | cwd | repo to scan for context |
| `dryRun` | bool | `false` | report only, write nothing |
| `includeContext` | bool | `true` | scan repo docs and skills |
| `includeLiveProbes` | bool | `true` | run `opencode models`, `o-ai` |

It reads provider and model slugs from local CLI configs (Codex, Claude,
Gemini, OMP, OpenCode, `harnesses.json`) and live CLI probes. It reads
`AGENTS.md`, `CLAUDE.md`, `README.md`, `docs/` and skills from the repo.
It then upserts real `model` and `context.preset` records.

Preview first when unsure:

```sh
mtm mcp call pipeline.machine.scan '{"dir":".","dryRun":true}'
```

Then seed the starter presets (idempotent; `force:true` re-seeds):

```sh
mtm mcp call pipeline.presets.seed '{}'
mtm mcp call pipeline.presets.seed '{"project":"project:<PROJ_ID>","force":false}'
```

Seeding adds starter context presets, phases, pipelines and configs
(for example `generic-repo`, `quick-qa-low-reasoning`, `bug-fix-fast`,
`research-fast`, `pr-review-suite`, `idea-refiner-default`).

## Step 3 — Open the Pipeline Config studio

```sh
mtm-next --live --view pipeline_config
```

Three panes: preset types · records · detail.
Types: `model`, `harness`, `agent.profile`, `context.preset`,
`pipeline.phase`, `pipeline`, `pipeline.config`.

Header actions:

| Action | Runs |
| --- | --- |
| **Scan Machine** | `pipeline.machine.scan` |
| **Seed Defaults** | `pipeline.presets.seed` |
| **Export Bundle** | `pipeline.presets.export` |
| **Start Pipeline** | `pipeline.start` |
| **Playground** | opens `pipeline_playground` |

`--view` opens any page or noun index directly:

```sh
mtm-next --live --view index:model
mtm-next --live --view index:harness
mtm-next --live --view index:agent.profile
mtm-next --live --view pipelines
mtm-next --live --view pipeline_playground
mtm-next --live --view context_presets
```

From inside a running mtm: `route.open {"view":"pipeline_config"}`.
Every field on every record is editable in place there; the CLI recipes
below do the same thing through MCP.

## Data verbs used below

| Verb | Payload shape |
| --- | --- |
| `data.schemas` | `{}` — every kind and field |
| `data.query` | `{"kind":"model"}` (+ `query`, `limit`) |
| `data.get` | `{"ref":"model:claude-sonnet"}` |
| `data.create` | `{"kind":"…","fields":{…}}` |
| `data.update` | `{"ref":"kind:id","fields":{…}}` |

Ref fields take `kind:id` (for example `model:claude-sonnet`).

## Recipe — Models and harness default models

`model` fields: `name`, `cliModel`, `provider`, `family`,
`contextLimit` (int), `aliases` (list), `harnesses` (refs to `harness`),
`notes`.

`cliModel` is the value passed to the harness's `--model` flag. When unset
it falls back to `name`, then an alias, then the id.

```sh
# List models and harnesses
mtm mcp call data.query '{"kind":"model"}'
mtm mcp call data.query '{"kind":"harness"}'

# Add a model
mtm mcp call data.create '{
  "kind": "model",
  "fields": {
    "name": "Claude Sonnet 5.5",
    "cliModel": "sonnet",
    "provider": "anthropic",
    "family": "sonnet",
    "contextLimit": 200000,
    "aliases": ["sonnet"],
    "harnesses": ["harness:claude-fable"]
  }
}'

# Edit a model
mtm mcp call data.update '{"ref":"model:gpt-6.2-sol","fields":{"cliModel":"gpt-6.2-sol"}}'

# Set a harness's default model
mtm mcp call data.update '{
  "ref": "harness:claude-fable",
  "fields": {"defaultModel": "model:claude-fable-5-2"}
}'
```

Seeded model ids: `claude-opus-5-5`, `claude-fable-5-2`,
`claude-haiku-5-5`, `claude-sonnet`, `gpt-6.1-sol`, `gpt-6.2-sol`,
`gpt-6-astra`, `gemini-4-neon`, `omp-glm`, `omp-deepseek`.
Run `pipeline.machine.scan` to replace guesses with your real slugs.

Useful `harness` fields: `label`, `command` (argv list), `env`,
`promptMode` (`positional` | `flag` | `stdin`), `promptFlag`,
`modelFlag`, `defaultModel` (ref `model`), `mcpFlag`, `hookArgs`,
`headless`, `submitDelayMs`, `disabled`, `default`, `aliasOf`, `notes`.

## Recipe — Agent profiles (`agent.profile`)

Fields: `name`, `role` (ref `agent.role`), `harness` (ref `harness`),
`provider`, `model` (ref `model`), `reasoningLevel`
(`low` | `medium` | `high` | `xhigh` | `inherit`), `systemPrompt`,
`promptPrefix`, `promptSuffix`, `tags` (list), `defaultCwd`, `notes`,
`disabled`, `default`.

```sh
mtm mcp call data.create '{
  "kind": "agent.profile",
  "fields": {
    "name": "On-Call Incident Triage",
    "harness": "harness:claude-fable",
    "model": "model:claude-sonnet",
    "reasoningLevel": "high",
    "systemPrompt": "Triage production alerts. Read runbooks and logs first, isolate blast radius, propose minimal mitigation and rollback, and never change live state without confirmation.",
    "tags": ["oncall", "incident"]
  }
}'

# Point an existing profile at another model and harness
mtm mcp call data.update '{
  "ref": "agent.profile:<PROFILE_ID>",
  "fields": {"model": "model:claude-opus-5-5", "harness": "harness:claude-opus"}
}'
```

## Recipe — Context presets (`context.preset`)

Fields: `title`, `slug`, `description`, `directories`
(list of `{label,path}`), `subscribeTags` (list), `officialOnly` (bool),
`items` (refs: `context`, `link`, `document`, `pr`, `worktree`, `repo`,
`file.ref`), `autoTag`, `contexts` (list), `paths` (list), `notes`.

`officialOnly: true` keeps a preset out of prompts unless official
context is asked for; attaching it for discovery costs no tokens.

```sh
mtm mcp call data.create '{
  "kind": "context.preset",
  "fields": {
    "title": "Checkout On-Call Bundle",
    "slug": "checkout-oncall",
    "description": "Runbooks and SLOs for checkout alerts.",
    "paths": ["docs/runbooks/checkout.md", "services/checkout/"],
    "directories": [
      {"label": "Checkout Service", "path": "services/checkout"},
      {"label": "Runbooks", "path": "docs/runbooks"}
    ],
    "subscribeTags": ["oncall", "checkout"],
    "officialOnly": true
  }
}'
```

## Recipe — Phases (`pipeline.phase`)

Fields: `title`, `slug`, `description`, `executor`
(`agent` | `deterministic` | `human`), `basePrompt`, `defaultAgent`
(ref `agent.profile`), `recommendedModel` (ref `model`),
`defaultContexts` (list of preset slugs), `command`, `action`,
`checkSchema` (list), `loopBackTo` (phase slug), `lockArtifacts` (list),
`timeoutSec` (int).

`basePrompt` is for agent phases; deterministic phases use `command`.

```sh
mtm mcp call data.create '{
  "kind": "pipeline.phase",
  "fields": {
    "title": "Incident Triage",
    "slug": "incident-triage",
    "executor": "agent",
    "basePrompt": "Inspect the alert, logs and recent deploys. Output root cause, blast radius and fix options, then submit StepCheck JSON.",
    "defaultAgent": "agent.profile:<PROFILE_ID>",
    "recommendedModel": "model:claude-sonnet",
    "defaultContexts": ["checkout-oncall"],
    "checkSchema": ["root_cause_identified", "mitigation_ready"],
    "loopBackTo": "incident-triage",
    "timeoutSec": 600
  }
}'

mtm mcp call data.create '{
  "kind": "pipeline.phase",
  "fields": {
    "title": "Go Tests",
    "slug": "go-tests",
    "executor": "deterministic",
    "command": "go test ./...",
    "loopBackTo": "incident-triage"
  }
}'
```

## Recipe — Pipelines and configs

`pipeline` fields: `title`, `slug`, `description`, `stages`
(ordered phase slugs), `defaultRequireQA` (bool), `repoKind`.

`pipeline.config` fields: `title`, `slug`, `description`, `pipeline`
(ref), `defaultAgent` (ref `agent.profile`), `defaultModel` (ref
`model`), `defaultContexts` (list), `stageOverrides` (JSON string keyed
by phase slug or `"*"`), `refinerPreset` (bool), `defaultRequireQA`
(bool), `project` (ref).

```sh
mtm mcp call data.create '{
  "kind": "pipeline",
  "fields": {
    "title": "On-Call Hotfix",
    "slug": "oncall-hotfix",
    "repoKind": "generic",
    "defaultRequireQA": true,
    "stages": ["incident-triage", "go-tests", "qa-checklist-walk"]
  }
}'

mtm mcp call data.create '{
  "kind": "pipeline.config",
  "fields": {
    "title": "Checkout On-Call",
    "slug": "checkout-oncall-default",
    "pipeline": "pipeline:<PIPELINE_ID>",
    "defaultAgent": "agent.profile:<PROFILE_ID>",
    "defaultModel": "model:claude-sonnet",
    "defaultContexts": ["checkout-oncall"],
    "defaultRequireQA": true,
    "stageOverrides": "{\"go-tests\":{\"command\":\"go test ./services/checkout/...\"}}"
  }
}'
```

### How settings resolve

Lowest to highest; the later one wins.

1. Building blocks: `model`, `harness.defaultModel`, `agent.profile`, `context.preset`.
2. `pipeline.phase` defaults (`defaultAgent`, `recommendedModel`, `defaultContexts`).
3. `pipeline` topology (`stages`, `defaultRequireQA`).
4. `pipeline.config` defaults and `stageOverrides`.
5. `pipeline.start` run-level `harness`, `model`, `agentProfile`, `prompt`, `contextPreset`.
6. `pipeline.start` per-stage `overrides`.

## Recipe — Move your setup to another machine

On the old machine:

```sh
mtm mcp call pipeline.presets.export '{"path":"~/mtm-pipeline-bundle.json"}'

# Only some kinds
mtm mcp call pipeline.presets.export '{
  "path": "~/agents-only.json",
  "kinds": ["model", "agent.profile"]
}'
```

| Param | Type | What it does |
| --- | --- | --- |
| `path` | path | file to write (else JSON is returned) |
| `kinds` | list | limit to these kinds |

The bundle is one `schemaVersion: 1` JSON file holding `model`,
`agent.profile`, `context.preset`, `pipeline.phase`, `pipeline` and
`pipeline.config` records.

Copy it over (`scp`, a repo, a gist), then on the new machine after
Steps 1–2:

```sh
mtm mcp call pipeline.presets.import '{"path":"~/mtm-pipeline-bundle.json"}'
mtm mcp call pipeline.presets.import '{"path":"~/mtm-pipeline-bundle.json","project":"project:<PROJ_ID>"}'
mtm mcp call pipeline.presets.import '{"bundle":"<JSON STRING>"}'
```

| Param | Type | Default | What it does |
| --- | --- | --- | --- |
| `path` | path | — | bundle file to read |
| `bundle` | string | — | bundle JSON inline |
| `project` | ref | — | bind imported configs to it |
| `force` | bool | `false` | overwrite records that exist |

Import is idempotent. Re-run `pipeline.machine.scan` afterwards so model
slugs match the new machine's CLIs.

## Recipe — Run, check, steer and QA a run

### All 16 `pipeline.*` verbs

| Verb | Does |
| --- | --- |
| `pipeline.machine.scan` | find real models and repo context |
| `pipeline.presets.seed` | add starter presets if absent |
| `pipeline.presets.export` | write a portable bundle |
| `pipeline.presets.import` | read a portable bundle |
| `pipeline.start` | start a run from tasks |
| `pipeline.step.dispatch` | (re)dispatch the current step |
| `pipeline.step.reconcile` | settle a step after its pane ends |
| `pipeline.submit_check` | submit StepCheck JSON for a step |
| `pipeline.check` | affected tests, locks, conflicts |
| `pipeline.conflicts` | file-touch matrix across runs |
| `pipeline.run.pause` | stop a run advancing |
| `pipeline.run.resume` | resume and dispatch if waiting |
| `pipeline.run.cancel` | cancel and close running steps |
| `pipeline.qa.open` | build or open the QA checklist |
| `pipeline.qa.complete` | pass to merge, or loop back |
| `pipeline.ideas.refine` | turn ideas into tasks |

Verbs that take `run` default it to the focused run in the TUI; from the
CLI always pass it.

### Start

`pipeline.start` params: `title`, `pipeline`, `config`, `harness`,
`model`, `agentProfile`, `prompt`, `contextPreset`, `cwd`, `tasks`,
`lane`, `project`, `repoPath`, `baseBranch`, `branch`, `worktreePath`,
`requireQA` (default `true`), `overrides` (JSON string),
`includeSubtasks` (default `true`).

Both `pipeline` and `config` are optional; give either.

```sh
mtm mcp call pipeline.start '{
  "title": "Fix checkout timeout",
  "config": "pipeline.config:<CONFIG_ID>",
  "tasks": ["task:<TASK_ID>"],
  "project": "project:<PROJ_ID>",
  "repoPath": "/path/to/repo",
  "baseBranch": "main",
  "branch": "work/checkout-timeout",
  "worktreePath": "/path/to/repo/.worktrees/checkout-timeout",
  "model": "model:claude-opus-5-5",
  "prompt": "Keep the fix to one commit.",
  "requireQA": true,
  "overrides": "{\"go-tests\":{\"command\":\"go test ./services/checkout/...\"}}"
}'
```

### Steer

```sh
mtm mcp call pipeline.step.dispatch  '{"run":"pipeline.run:<RUN_ID>"}'
mtm mcp call pipeline.step.dispatch  '{"run":"pipeline.run:<RUN_ID>","step":"pipeline.step:<STEP_ID>"}'
mtm mcp call pipeline.step.reconcile '{"run":"pipeline.run:<RUN_ID>"}'
mtm mcp call pipeline.run.pause  '{"run":"pipeline.run:<RUN_ID>"}'
mtm mcp call pipeline.run.resume '{"run":"pipeline.run:<RUN_ID>"}'
mtm mcp call pipeline.run.cancel '{"run":"pipeline.run:<RUN_ID>"}'
```

`step.reconcile` does nothing when a check was submitted; otherwise it
marks the step as needing a check.

### Check

```sh
# dryRun=true lists affected packages without running tests
mtm mcp call pipeline.check '{"run":"pipeline.run:<RUN_ID>","baseBranch":"main","dryRun":false}'
mtm mcp call pipeline.conflicts '{"project":"project:<PROJ_ID>","run":"pipeline.run:<RUN_ID>"}'

# Read run state
mtm mcp call data.get '{"ref":"pipeline.run:<RUN_ID>"}'
mtm mcp call data.query '{"kind":"pipeline.step"}'
```

`runStatus`: `planned`, `running`, `paused`, `awaiting_qa`, `qa_failed`,
`ready_to_merge`, `merged`, `done`, `failed`, `cancelled`.

### Submit a step's check (agents do this)

```sh
mtm mcp call pipeline.submit_check '{
  "run": "pipeline.run:<RUN_ID>",
  "summary": "Root cause isolated and fix verified.",
  "checkJSON": "{\"overall_status\":\"pass\",\"items\":{\"tests_ok\":{\"status\":\"pass\",\"summary_or_reason\":\"All affected tests passed\"}},\"new_work\":{\"tasks\":[{\"title\":\"Add alert threshold test\",\"priority\":\"medium\"}]}}"
}'
```

Rules:

- `overall_status`: `pass` | `fail` | `skip`.
- Every `checkSchema` item needs a non-empty `summary_or_reason`.
- A `pass` is refused if any item has `status: "fail"`.
- `fail` loops back to the phase's `loopBackTo`.
- The same failure 3 times pauses the run; escalate, don't thrash.

### QA and merge

```sh
mtm mcp call pipeline.qa.open '{
  "run": "pipeline.run:<RUN_ID>",
  "trialBin": "/tmp/trial-bin",
  "items": [{
    "title": "Checkout timeout recovery",
    "howToGetThere": "Run the trial server and POST /checkout?delay=5s",
    "whatToTest": "Timeout response and retry header",
    "expectedResult": "HTTP 504 with Retry-After and no panic"
  }]
}'

mtm mcp call pipeline.qa.complete '{"run":"pipeline.run:<RUN_ID>","notes":"All items verified."}'
```

All items passed: the run becomes `ready_to_merge`.
Any failed: they become a punch list and the run loops back.
`requireQA: false` skips QA.

### Ideas to tasks

```sh
mtm mcp call pipeline.ideas.refine '{
  "ideas": ["concept:<IDEA_1>", "concept:<IDEA_2>"],
  "config": "pipeline.config:<REFINER_CONFIG_ID>",
  "project": "project:<PROJ_ID>",
  "prompt": "Keep each task to one PR."
}'
```

## Try it safely first

Open `mtm-next --live --view pipeline_playground` to preview the resolved
prompts and settings of a config, and to replay pass/fail outcomes,
without touching git or the database.

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `mtm` not found | `mtm-next setup sync`; check `~/bin` on `PATH` |
| MCP calls refused | daemon down: use `--transport stdio` |
| Wrong `--model` sent | set the model's `cliModel` |
| Harness has no model | set `harness.defaultModel` |
| Starter presets missing | `pipeline.presets.seed '{"force":true}'` |
| Kind or field unknown | `data.schemas '{}'` |
