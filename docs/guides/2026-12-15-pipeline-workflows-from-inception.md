# 5 Practical Pipeline Workflows (From Inception to Ship)

All five workflows run directly inside `mtm-next` → **Pipelines** (2-pane Live-Nav; switch mockup views anytime with `g V`) or straight from your **Tasks Outline**. Every step is driven by motions (`j`/`k`/`Tab`) + `Enter`/`Space` on visible UI controls.

---

## Workflow 1 — Brain-Dump Ideas → Refined Tasks → OG 7-Step Feature Ship
*Best for: New features, UI redesigns, or multi-file changes starting from messy rough thoughts.*

1. **Capture rough ideas (Inception):**
   - Left nav → **Ideas & Tasks** → `[ + New Idea ]` (or jot rough `concept` items anytime during the day).
2. **Refine into scoped tasks:**
   - Check `☑` the ideas you want to tackle → `[ ✦ Refine Selected Ideas ]` (`pipeline.ideas.refine`).
   - The Refiner agent groups, splits, and sharpens them into clean `task` records (with scope & acceptance criteria).
3. **Pick a Launch Kit & kick off:**
   - Left nav → **Runs** → `[ + Launch New Run ]` (`pipeline.start`).
   - Choose your **Launch Kit** (`OFAM mtm-next Config` / `OG Pipeline 3.0`), select 1+ tasks, pick 1–2 labeled **Context Presets**, and keep **`☑ Require QA`** checked.
4. **Autonomous middle stages (Zero babysitting):**
   - Pipeline runs **Spec Design** → **Locked Red-TDD Contract** → **Hill-Climb Implementation** → **Affected Tests Gate** → **`<1s` UX Hygiene Gate**.
   - Answer any blocking **Agent Questions** inline right on the run card; review a **Senior-Engineer Walkthrough** *only* if concerns were flagged.
5. **Pre-Merge 1-by-1 QA & Ship:**
   - Left nav → **QA Checklists** → `[ Open QA ]` (`pipeline.qa.open`).
   - Test each item 1-by-1 (**How to get there · What to test · Expected result**).
   - **Any fail:** Adds to Punch List → bounces straight back to **Hill-Climb Implementation**.
   - **All pass:** `[ Complete QA ]` (`pipeline.qa.complete`) unlocks merge → squash-merge → `o-release` → `mtm-next daemon upgrade`.

---

## Workflow 2 — Live Bug Spotted → Red-TDD Fix → Fast Ship
*Best for: Catching a broken binding, visual glitch, or crash in real time.*

1. **Create a focused bug task (or start directly from the bug context):**
   - Left nav → **Runs** → `[ + Launch New Run ]` using the **Bug-Fix TDD** Launch Kit (`bug-fix-tdd`).
2. **Reproduce first (Locked Red-TDD):**
   - Stage 1 writes a deterministic failing regression test capturing the exact symptom (e.g., `TestUXGate_NoGiantInlineEnumWallOnShow`) and locks the test file.
3. **Root-cause fix + fast affected gate:**
   - Stage 2 fixes the root cause in isolated worktree until the locked test + affected package tests + hygiene pass green.
4. **Verify & ship:**
   - Leave **`☑ Require QA`** on for UI/UX fixes (or uncheck for pure backend/unit bugs) → `[ Complete QA ]` → merge & install.

---

## Workflow 3 — Parallel Multi-Worktree Wave (Conflict-Aware Merging)
*Best for: Knocking out 2–4 independent features/fixes simultaneously without merge-conflict jams.*

1. **Launch parallel runs with disjoint scope:**
   - Kick off Run A, Run B, and Run C from **Runs** (`+ Launch New Run`), each in its own isolated worktree with declared `ownedGlobs` / tracked `touchedFiles`.
2. **Watch the Branch File-Touch Conflict Matrix:**
   - On **Runs**, click `[ Check Conflicts ]` (`pipeline.conflicts`) anytime.
   - Green **`Safe to Merge`** = zero file overlap with sibling runs.
   - Red **Overlap** = lists exact colliding files so you never merge blindly.
3. **Drain safe branches first:**
   - QA and merge every green `Safe to Merge` run immediately so finished work never sits blocked behind a slower branch.
   - Rebase/resolve the single overlapping branch last with clean, minimal diff.

---

## Workflow 4 — Quick Low-Reasoning Q&A, Audit, or Research (Zero Worktree Overhead)
*Best for: "How does X work?", codebase surveys, doc summaries, or external repo triage where you don't want heavy reasoning or a git branch.*

1. **Start with the Quick Low-Reasoning Kit:**
   - Left nav → **Launch Kits** (or **Playground** to preview the assembled prompt & context first) → pick **Quick Low-Reasoning Q&A** or **Research Deep-Dive**.
   - **`☐ Require QA`** defaults to **off**; uses a fast low-reasoning agent preset + your selected **Context Preset** (`Official Only` two-key gate keeps prompts lean).
2. **Review durable artifact (not scrollback):**
   - Output lands automatically as a linked Markdown `document` or answered `question` card on your Q&A page — zero branches created, zero manual cleanup.
3. **Promote if needed:**
   - If the research uncovers real work, feed the findings straight into **Workflow 1** (Ideas → Tasks → 7-Step Run).

---

## Workflow 5 — Launch a Pipeline Straight From the Tasks Outline
*Best for: You're already triaging your Work / Tasks outline (or Live Panes → Tasks) and want to fire a pipeline directly on the focused task (or multi-selected tasks) without switching pages first.*

1. **Focus the task in your outline:**
   - Navigate to the task (or subtree) in **Work**, **Outline**, or **Live Panes → Tasks**.
2. **Trigger `pipeline.start` with that task as context:**
   - Open the action / palette trigger (`:` → `pipeline.start` today; adding a visible **`Start Pipeline`** button right on the Tasks outline `richHeader` pre-bound to `tasks: ["$ref"]` next).
   - Pick your **Launch Kit** (`OFAM mtm-next Config`, `Bug-Fix TDD`, `OG Pipeline 3.0`, etc.), optionally pick 1–2 labeled **Context Presets**, and keep **`☑ Require QA`** on or off.
3. **Stay in the outline or follow the run:**
   - The new `pipeline.run` automatically links to that `task`, its `project`, and a tracked `lane` — so progress, agent questions, and the pre-merge QA checklist stay wired right back to that task card.
4. **QA & ship when ready:**
   - Jump to **Pipelines → QA Checklists** (or follow the linked checklist from the task) → verify 1-by-1 → `[ Complete QA ]` → merge & release.

---

## Quick Cheat Sheet — Where to Start
| You have... | Start at | Pick Kit | Require QA |
| --- | --- | --- | --- |
| Existing task in outline | **Work / Tasks Outline** → `pipeline.start` | `OFAM mtm-next` / `Bug-Fix TDD` | `☑ On` |
| Messy brain dump | **Pipelines → Ideas & Tasks** → Refine | `OG 3.0` / `OFAM Go TDD 7-Step` | `☑ On` |
| Concrete bug | **Pipelines → Runs** → `+ Launch New Run` | `Bug-Fix TDD` | `☑ UI` / `☐ Backend` |
| 2–4 parallel items | **Pipelines → Runs** + `[ Check Conflicts ]` | `OFAM mtm-next Config` | `☑ On` |
| Quick question / research | **Pipelines → Launch Kits** or **Playground** | `Quick Low-Reasoning Q&A` / `Research` | `☐ Off` |
