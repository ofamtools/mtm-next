# Pipeline 3.0 Original Art Notes (`~/work/ch` -> Matomeru Starter Presets)

**Date:** 2026-12-15  
**Sources inspected (read-only):**
- `~/work/ch/prompts/` (`pipeline.md`, `redo.md`, `index.md`, feature scratch prompts)
- `~/work/ch/main/` (`.claude/skills/lfeature/prompts/`, `packages/contracts/src/pipeline.ts`, `apps/server/src/pipeline/`, `apps/server/src/orchestration/Layers/PipelineStepSelfCheckReactor.ts`, `apps/server/src/workflow/HookRunner.ts`, `pipeline.json`, `.pipeline/common-mistakes.md`, `.pipeline/agent-prompts/`, `.pipeline/agents/`)
- `~/work/ch/vid/*-check.json`, `*-quality*.json`, `*-review*.json` (84 check artifacts across real pipeline runs)
- `~/hub/ai/agents/ux-reviewer.md` and `~/hub/ai/agents/architecture-reviewer.md`

**Output catalog:** [pipeline_starter_presets.json](../subsystems/config/defaults/pipeline_starter_presets.json)

---

## 1. Core Design Philosophy from `~/work/ch/prompts/pipeline.md`

The owner's original Pipeline 3.0 mandate established five enduring principles:

1. **Server owns everything deterministic:** Worktree claiming, self-check prompting, JSON validation, auto-advance, commit-after-acceptance, and integration belong in the server/engine — never in ad-hoc agent shell scripts.
2. **Structured JSON contracts:** Agents communicate completion, blockers, quality issues, and discovered follow-up work via predefined JSON schemas that the server validates and branches on.
3. **Decoupled pipeline library:** Separate the workflow/pipeline engine from app UI so consumers can define loops, reusable action catalogs, and lifecycle hooks cleanly.
4. **Pipeline vs. Phase abstraction:** Starting a pipeline auto-advances across phases without manual per-phase babysitting, while every phase and run remains fully inspectable and overridable.
5. **Adversarial code review + UI/UX review baked in:** Dedicated read-only code reviewer (clean-code, encapsulation, procedural-detector) and UI/UX reviewer (open layout, discoverability, polished interactions).

---

## 2. Original 7-Phase Model & Role Prompts (`~/work/ch/main`)

In `~/work/ch/main/pipeline.json` (`config.steps`) and `pipelineEventReconciler.ts`, the original pipeline ran 7 ordered phases:

| # | Phase | Role Prompt & Companion Instructions (`lfeature/prompts/`) | Primary Artifact / Output |
|---|---|---|---|
| 1 | `discover` | `feature-interviewer.md` | `.pipeline/features/<slug>.md` (research first, cite real files/patterns, `<!-- NEW -->` markers, zero TBDs, show full file inline before approval) |
| 2 | `story` | `ux-storyteller.md` + `ux-storyteller.instructions.md` | `.pipeline/stories/<slug>/stories.md` (screen & component inventory, user stories covering `empty`/`loading`/`populated`/`error`, mandatory wiring section) |
| 3 | `ui-design` | `ui-designer.md` + `ui-designer.instructions.md` | `.pipeline/features/<slug>/ui/` (`MOCKUP.md`, `index.html`, `screens/`, `components/`, `tokens.css`) |
| 4 | `atomize` | `task-atomizer.md` + `task-atomizer.instructions.md` | `.pipeline/stories/<slug>/tasks/000-outline.md` + `NNN-*.md` (dependency-ordered user-visible slices, ~200 lines / 5 files max, "wiring IS the task") |
| 5 | `work` | `dev-worker.md` + `dev-worker.instructions.md` | Code commits on isolated worktree branch (`task/<slug>` / `pipeline/<slug>`), `common-mistakes.md` pre-flight, format/lint/typecheck gate |
| 6 | `verify` | `wire-verifier.md` + `wire-verifier.instructions.md` | Wiring QA ("Can a user DO this? Not 'does it compile?'") — checks route registration, component mount, store/action data flow, build/lint PASS/FAIL report |
| 7 | `integrate` | `integrator.md` + `integrator.instructions.md` | **Server-owned** (`canLaunchPipelinePhaseThread("integrate") === false`): clean merge to `main`, never force-push/rebase `main`, delete branch, archive threads; agent thread spawned only on merge conflict |

**Auxiliary prompts & discipline docs found:**
- `pipeline-auto-tagger.md`: Structured JSON tagger enforcing exactly one `category:` tag while reusing existing tag namespace.
- `.pipeline/common-mistakes.md` + `.pipeline/common-mistakes/*.md`: Fast symptom-to-check pre-flight index read before implementation and verification.
- `.pipeline/agent-prompts/gapfill--pipeline-skill-prompts--2026-05-11.md`: Per-feature prompt override cascade (`override -> global fallback`), `## Failure / Blocked` section discipline, and end-to-end persistence round-trip verification (`UI -> store -> RPC -> DB -> reload -> UI`).
- `.pipeline/agents/audit-incomplete-features-prompt.md`: Evidence-based verification ("do not trust git log or memory — prove it live") and standalone self-contained task handoff format.
- `main/prompts/plan_project.md`: Original ideation prompt for agent lifecycles (`new -> running -> asking -> idle`) chained with scripts and lifecycle hooks.

---

## 3. Prompt Composition, Runtime Contract & Lifecycle Hooks

### Prompt Assembly (`phasePromptSections.ts` & `promptInterpolator.ts`)
Each launched step composed two layers:
- **User prompt (`buildPhasePromptText`):** `promptPrefix` -> interpolated `basePrompt` (`{{var}}`, `${VAR}`, `[VAR]`) -> `promptSuffix` -> `runtimeContract` -> `assignmentContext` (slug, worktree, branch, artifact paths).
- **Developer instructions (`buildPhaseDeveloperInstructions`):** `baseDeveloperInstructions` -> `step.developerInstructions` -> deduplicated `hardRules` (step + phase detail + feature assurance templates + plan item) -> `assuranceQuestions` -> `success/failure follow-up` -> `outputContract` -> `completionRule` -> `runtimeContract`.

### Pipeline 3.0 Runtime Contract (`startPipelineStep.ts`)
Agents were explicitly forbidden from calling legacy writeback CLIs (`t3 pipeline complete-phase`, `release_feature_worktree`, etc.). Instead:
- Treat the server-injected Assigned Work block as authoritative.
- Write artifacts/code in the claimed worktree, run checks, then stop.
- Let the server drive self-check, improvement review, git commit, and auto-advance.

### Server-Owned Lifecycle Reactor (`PipelineStepSelfCheckReactor.ts` & `workflow/HookRunner.ts`)
1. **Domain & provider event stream:** Watches `thread.turn-diff-completed`, `thread.session-set`, `thread.message-sent`, and provider turn/input events.
2. **Two-pass post-turn validation loop:**
   - Pass 1 (`self_check_requested`): Sends `buildPipelineStepSelfCheckPrompt` -> validates JSON file -> decides `complete`, `continue`, or `waiting_on_user` (`need_input`).
   - Pass 2 (`improvement_check_requested`): On Pass 1 `complete`, sends `buildPipelineStepImprovementPrompt` -> validates `quality` + `new_work` JSON -> decides `complete`, `continue`, or `waiting_on_user`.
   - Parse failure recovery: Automatically sends `requestCorrectedJson` (deduplicated by `actionType:messageId`).
3. **Anti-loop safety valves:**
   - `nextPipelineStepContinueRepeat`: FNV-1a fingerprint of `(step, summary)`. Repeats > 1 apply a `10s` backoff (`CONTINUE_REPEAT_DELAY`); hitting `CONTINUE_REPEAT_STOP_COUNT = 3` automatically blocks the step instead of looping forever.
   - `SERVER_PROMPT_BLOCK_LIMIT = 50`: Hard cap on server auto-prompts per step run.
4. **Completion & Auto-Advance:** `completePipelineStepWithServerAction` runs `complete_phase`, records timeline events, and calls `maybeAutoAdvanceStep` (auto-launching every phase except server-owned `integrate`).
5. **Worktree health & running-state audit:**
   - `worktreeAvailability.ts`: Classifies worktrees into `available | busy | dirty | dirty_stale (>30m) | missing | invalid | error`.
   - `pipelineRunningStatePoller.ts`: Audits live sessions every `60s`, clearing interrupted threads and reconciling feature status from event history (`pipelineEventReconciler.ts`).
6. **Workflow shell hooks (`workflow/HookRunner.ts`):** Pre/post/error shell hooks injected with `WF_RUN_ID`, `WF_STEP_ID`, `WF_STEP_STATUS`, and `WF_VAR_*` plus bounded timeouts.

---

## 4. Check JSON Schemas Extracted (`~/work/ch/vid/*-check.json` & `stepSelfCheck.ts`)

Inspection of all 84 non-empty JSON artifacts in `~/work/ch/vid/` and `stepSelfCheck.ts` revealed **three** exact schemas:

1. **Standard Step Self-Check (30 files, e.g. `*-work-check.json`, `work_completion_check.json`):**
   - `items`: map of `<snake_case_check_name>` -> `{ status: "incomplete"|"partial"|"complete"|"need_input", summary_or_reason: string }`
   - Common keys observed: `requested_work`, `repo_grounding`, `next_step_artifacts`, `blockers_and_questions`, `validation`.
   - `overall_status`: optional summary enum using the same 4 statuses.
2. **Atomize Task-List Self-Check (e.g. `default-editor-setting-atomize-items.json`):**
   - `items`: array of `{ type: "task", index_or_key: "001", path: "...", summary: "..." }` (excluding `000-outline.md`).
   - Persisted directly as structured task records by `persistAtomizeTaskItems`.
3. **Quality / Improvement & Follow-Up Check (53 files, e.g. `*-quality*.json`, `*-self-review.json`):**
   - `quality`: `{ has_improvements: bool, overall_recommendation: "accept"|"continue"|"revise"|"ask_user", items: [{ type, severity: "low"|"medium"|"high", summary, recommended_action }] }`
   - `new_work`: `{ features: [{ slug, title, reason, priority }], tasks: [{ title, reason, suggested_step }] }`

---

## 5. External Reviewer DNA Incorporated (`~/hub/ai/agents/`)

- **`ux-reviewer.md`:** Read-only interaction audit against `UX-RULES.md`, `o-story` headless assertions, live `tui-drive` PTY frame capture against temporary/copied state, and **8 Standing Experience Checks** (re-invoke while open, stable frame, resize, repeat, escape from each state, open from elsewhere, mandatory mode/focus transition verification, mandatory error/blocking recovery).
- **`architecture-reviewer.md`:** Read-only **8-Point Architectural Audit + Constitutional Laws & Mechanical Hygiene** (Open-Closed addition over modification, zero cross-type field access even same-package, complete argless human-named atomic APIs, universal concept structs with zero `*Request/*Response`, high-level concept parameters on facades, Law of Demeter delegation, Package-as-Namespace + 3-tier abstraction ladder with zero `*Facade` suffix, `ext/` side-effect boundary, and pragmatism valve requiring realistic 4-10 line Before/After fixes).

---

## 6. Mapping into Matomeru's Starter Presets

All legacy `.pipeline/`, `t3 pipeline`, and Bun-specific assumptions were stripped from the base stages so stages and pipelines stay completely repo-agnostic; repo-specific commands, models, and contexts are bound in `configs`.

| Original Source DNA | Matomeru Preset Kind & Slug | Key Evolution in Matomeru |
|---|---|---|
| `AGENTS.md`, Constitutional Laws, `architecture-reviewer.md` | `context.preset`: `ofam-laws-and-agents` | Reusable context bundle attached by config |
| `UX-RULES.md`, `ux-reviewer.md`, `o-story`, `tui-drive` | `context.preset`: `ochazuke-ux-rules` | Reusable UX rules & standing-check bundle |
| `CLAUDE.md`, `.pipeline/common-mistakes.md`, persistence round-trip rule | `context.preset`: `repo-conventions` | Repo-agnostic baseline conventions |
| `feature-interviewer.md` + `task-atomizer.md` | `pipeline.phase`: `idea-refiner` | Wired to `pipeline.ideas.refine` (group, split, sharpen rough ideas -> tasks) |
| `feature-interviewer.md` + `ux-storyteller.md` + `ui-designer.md` + `task-atomizer.md` | `pipeline.phase`: `spec-design` | Adds explicit disjoint `ownedGlobs[]` and Single-System design check |
| Behavioral TDD + `ux-reviewer.md` stories + `contractSHA` design | `pipeline.phase`: `red-tdd-contract` | Writes failing behavioral/keystroke tests and locks `lockedFiles[]` |
| `dev-worker.md` + `startPipelineStep.ts` runtime contract | `pipeline.phase`: `hill-climb-impl` | Strictly inside `ownedGlobs`, zero edits to `lockedFiles`, calls only `pipeline.check` |
| Server-owned deterministic checks + `scripts/gate.sh` | `pipeline.phase`: `affected-tests-gate` | Deterministic `<15s` action (`pipeline.check`): lock verification, `touchedFiles[]` sync, targeted affected tests |
| `wire-verifier.md` static checks + `UX-RULES` invariants | `pipeline.phase`: `ux-graph-gate` | Deterministic `<1s` static route/page/binding/verb closure + modal isolation gate |
| `wire-verifier.md` ("Can a user DO this?") + `ux-reviewer.md` live walks | `pipeline.phase`: `qa-checklist-walk` | Pre-merge isolated trial build + living 1-by-1 `checklist` (`How to Get There`, `What to Test`, `Expected Result`), fail -> punch list loopback, toggleable via `requireQA` |
| `architecture-reviewer.md` + `prompts/pipeline.md` adversarial reviewer + `improvementReview` schema | `pipeline.phase`: `arch-review` | Read-only 8-point + hygiene audit emitting `quality` + `new_work` JSON |
| `integrator.md` + server-owned `integrate` guard + `CheckConflicts` | `pipeline.phase`: `conflict-safe-merge` | Deterministic `pipeline.conflicts` file-touch matrix check, safe merge, cleanup, optional release |
| Full 7-step OFAM TDD workflow | `pipeline`: `ofam-go-tdd-7step` | Spec -> Red TDD -> Hill-Climb -> Deterministic Gates (`affected-tests` + `ux-graph`) -> QA -> Arch Review -> Merge |
| General feature workflow | `pipeline`: `generic-feature-5step` | Spec -> Hill-Climb -> Tests Gate -> QA -> Merge |
| Small bug/config fix workflow | `pipeline`: `quick-fix-3step` | Hill-Climb -> Tests Gate -> Merge (`defaultRequireQA: false`) |
| `mtm-next` / ochazuke binding | `pipeline.config`: `ofam-mtm-next` | Binds `ofam-go-tdd-7step`, OFAM/Ochazuke contexts, Fable/Opus/Neon profiles, `~/bin/heavy scripts/gate.sh` |
| Any repo binding | `pipeline.config`: `generic-repo` | Binds `generic-feature-5step` + `repo-conventions` |
| Idea Refiner binding | `pipeline.config`: `idea-refiner-default` | Binds `idea-refiner` preset for unrefined idea -> task dispatch |
