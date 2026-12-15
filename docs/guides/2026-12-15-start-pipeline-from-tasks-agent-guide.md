# Agent Handoff Guide — Starting & Running a Matomeru Pipeline From the Tasks Outline

Share this file directly with any agent (or on another machine) running `mtm-next` (`v0.3.82+`). It covers how to launch a deterministic pipeline straight from a focused task in the Tasks Outline, how the end-to-end 7-step lifecycle runs, and the exact MCP/CLI payloads to use.

---

## 1. Launching a Pipeline From the Tasks Outline (Human TUI)

Every Tasks outline surface (`Work`, `Outline`, `Modal Outline`, and `Live Panes → Tasks`) exposes a visible **`Start Pipeline`** button right next to **`Send to Agent`** in the rich outline header:

1. **Focus a task** in **Work**, **Outline**, or **Live Panes → Tasks**.
2. **Trigger `Start Pipeline`:**
   - Click / activate **`Start Pipeline`** in the outline header, OR press **`g ;`** → **`Start Pipeline`**, OR run `:pipeline.start`.
   - The verb automatically receives `tasks: ["$ref"]` for the focused task (or falls back to the focused task on screen if called argless).
3. **Pick a Launch Kit (`pipeline.config`):**
   - Because no `config` is passed yet, `pipeline.start` opens the **Start Pipeline** Launch Kit picker (`OFAM mtm-next Config`, `OG Pipeline 3.0`, `Bug-Fix TDD`, `Quick Low-Reasoning Q&A`, etc.).
   - Selecting a Launch Kit immediately creates the `pipeline.run` and **auto-inherits**:
     - `title` from the task's human title
     - `tasks` (`[task:<id>]`)
     - `project` from the task's `project` ref
     - `repoPath` from the task's `baseDir`/`repoPath` (or the linked project's `defaultDir`/`path`)
     - `requireQA` from the Launch Kit's `defaultRequireQA` (or global `pipeline.qa.defaultRequired`)
4. **Track & QA in Pipelines:**
   - Open **Pipelines** (2-pane Live-Nav; switch mockup views live with **`g V`**: `Neon A`, `Neon B`, `Opus 5.5`, `Fable 5.2`).

---

## 2. Launching & Driving a Pipeline Programmatically (Agent / MCP / CLI)

### Prerequisites on a Fresh Machine / DB
Seed the day-one presets once (idempotent — safe to re-run):
```bash
mtm mcp call pipeline.presets.seed '{}'
```
This populates starter `model`, `agent.profile`, `context.preset`, `pipeline.phase`, `pipeline`, and `pipeline.config` (Launch Kit) records.

### Step A — Start a Run From One or More Tasks
```bash
mtm mcp call pipeline.start '{
  "config": "pipeline.config:ofam-mtm-next",
  "tasks": ["task:<TASK_ID>"],
  "requireQA": true
}'
```
*(You can omit `title`, `project`, and `repoPath` — `pipeline.start` auto-inherits all three from `tasks[0]` and its linked `project`. Pass `"task": "task:<TASK_ID>"` as a shorthand for a single task, or `"overrides": {...}` for per-stage model/agent/context overrides.)*

### Step B — Check Branch File-Touch Conflicts (Parallel Safety)
Before merging (or when launching parallel worktrees), check overlaps against sibling active runs:
```bash
mtm mcp call pipeline.conflicts '{"run": "pipeline.run:<RUN_ID>"}'
```
- **0 conflicts (`Safe to Merge`):** Merge immediately without waiting on slower sibling branches.
- **Overlapping files:** Inspect colliding paths; drain safe runs first, then rebase the overlapping branch last.

### Step C — Deterministic Gate Check & Check Submission
```bash
# Inspect contract lock, touched files, and current stage readiness:
mtm mcp call pipeline.check '{"run": "pipeline.run:<RUN_ID>"}'

# Record a stage check verdict (pass/fail + evidence):
mtm mcp call pipeline.submit_check '{
  "run": "pipeline.run:<RUN_ID>",
  "passed": true,
  "summary": "Targeted tests, hygiene, and <1s UX gates passed."
}'
```

### Step D — Pre-Merge 1-by-1 Human QA Checklist (When `requireQA: true`)
1. **Generate/open the 1-by-1 QA checklist** linked to the run (every item must state **How to get there**, **What to test**, and **Expected result**):
   ```bash
   mtm mcp call pipeline.qa.open '{"run": "pipeline.run:<RUN_ID>"}'
   ```
2. **Walk items 1-by-1** in **Pipelines → QA Checklists** (or toggle items via `checklist.toggleItem`).
3. **Complete QA:**
   ```bash
   mtm mcp call pipeline.qa.complete '{
     "run": "pipeline.run:<RUN_ID>",
     "notes": "All QA checks verified on isolated trial build."
   }'
   ```
   - **All items checked:** Unlocks `ready_to_merge` → squash-merge → release → `mtm-next daemon upgrade --json`.
   - **Any unchecked/failed items:** Compiles a Punch List and loops the run back to implementation.

---

## 3. Turning Unrefined Ideas Into Tasks First (Optional Inception Step)

If you are starting from rough `concept` notes instead of existing tasks:
```bash
mtm mcp call pipeline.ideas.refine '{
  "ideas": ["concept:<ID_1>", "concept:<ID_2>"]
}'
```
Review/adjust the generated `task` records in **Ideas & Tasks** or the **Tasks Outline**, then trigger **Start Pipeline** on each task.

---

## 4. Wiring `Start Pipeline` on Any Custom / Extension Outline Page

In any Matomeru page JSON (`subsystems/ui/pages/*.json` or `<configDir>/extensions/<ext>/pages/*.json`), add this entry inside `outline.richHeader.actions`:

```json
{
  "label": "Start Pipeline",
  "command": "pipeline.start",
  "args": {
    "tasks": ["$ref"]
  }
}
```

### Key Implementation Files in `mtm-next`
- **Action button wiring:** `subsystems/ui/pages/work.json`, `subsystems/ui/pages/outline.json`, `subsystems/ui/pages/modal_outline.json`, `subsystems/ui/pages/panes.json`
- **Task/Project/Repo auto-inheritance & Launch Kit picker:** `subsystems/pipeline_steps.go` (`stepPipelineStart`)
- **2-pane Live-Nav Pipeline workspace + 4 switchable mockup views (`g V`):** `subsystems/ui/pages/pipelines.json`, `subsystems/ui/pages/pipeline_workspace.json`, `subsystems/pipeline_workspace_source.go`, `subsystems/ui/pipeline_mockup_*.go`
- **Verb definitions:** `defaults/verbs/pipelines.json`
