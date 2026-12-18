# Prompt Feed, Pickers & Panes: What Needed Custom Go vs What Can Be Config

**Date:** 2026-12-17  
**Branch:** `feat/prompt-feed` (`ebe7391`, compared against `origin/main`)  
**Non-test delta:** ~11,290 lines added (~10,000 Go / ~1,200 JSON config — **89% Go / 11% Config**)

---

## 1. Three-Bucket Summary

Not all Go code is equal under Constitutional Law 3 (*"Go code defines only the system; instances are data"*). The ~10,000 lines of Go added on `feat/prompt-feed` fall into three distinct buckets:

| Bucket | Approx Lines | Verdict |
|---|---|---|
| **A. System & Query Engine (Genuinely Needed Go)** | ~3,700L | Storage pushdown, caching, temporal indexing, I/O adapters, terminal drawing, Vim/Nav primitives |
| **B. Generic UI Primitives (Genuinely Needed Go)** | ~1,900L | Reusable filter-pill engine, sticky binding footer, card/dot renderer, dynamic wrapped-row layout |
| **C. Instance Glue Currently in Go (Can Move to Config)** | ~4,400L | Custom picker builders, 6 active-filter projections, turn/dot verb forwarders, bespoke flipped-card layout |

---

## 2. Bucket A — What Actually Needed Custom Go (and Why)

### 2.1 High-Speed Turn Query, Grouping, Dedupe & Rev Caching (`subsystems/promptfeed/` — ~2,580L)
- **Files:** `query.go` (956L), `dots.go` (740L), `promptfeed.go` (561L), `pane_cards.go` (322L)
- **Why JSON/config can't do this today:**
  - **SQLite pushdown & `CountTurns` (~2µs):** Loading 3,300+ turns into memory per page render took seconds. `query.go` pushes `LIMIT`/`OFFSET`, `createdAt` date bounds, and bounded multi-pane `IN` filters down to SQLite so Page 1 loads in 10–21ms cold.
  - **Windowed 1-query dot discovery (`dots.go`):** Artifacts created by an agent can link to a turn via explicit relation edges OR fall inside a turn's `[startedAt - 2s, endedAt + 15s]` pane window. `dots.go` issues **one** bounded time-window query across the visible page's turns instead of `N` per-card queries, and deduplicates/classifies each dot (`D`, `?`, `Q`, `◆`, `◫`, `↗`, `◉`).
  - **Panes Mode grouping & per-card turn paging (`pane_cards.go`):** Groups turns by pane, prioritizes any active `running` turn, collapses consecutive duplicate-prompt bursts, anchors card sort order to each pane's latest turn so cards don't jump while paging `h`/`l` inside a card, and maintains per-store-rev caches invalidated strictly on `reader.Rev()` bumps.
  - **Root-task rollup:** Walks arbitrary `task.parent` chains up to the root task and merges `turn.task` + `pane.task` + `pane` tags.

### 2.2 Core State & Interaction Primitives (`subsystems/values/` — ~310L)
- **Files:** `prompt_feed_types.go` (187L), `textinput_motion.go` (70L), `region.go` (+27L), `region_presence.go` (+22L), `nav.go` (+19L)
- **Why Go:**
  - Multiline cursor math (`gg`, `G`, visual line `j`/`k`, line-edge facts `atFirstLine`/`atLastLine` so bindings can spill out of a composer cleanly).
  - `WithFilterAppendChoiceResolver` in `nav.go` / `region.go` — generic engine support for appending a dynamic row (like `+ Create root task "<query>"`) alongside live-filtered picker matches.
  - Typed read-only domain value objects (`TurnDot`, `TurnCardState`) keeping state private per Law 6.

### 2.3 Rendering, Border Styles & Dynamic Layout Geometry (`subsystems/ui/`, `subsystems/rendering/` — ~1,470L)
- **Files:** `ui/cards.go` (+600L), `ui/card_dots.go` (205L), `ui/card_presentation.go` (+114L), `ui/project.go` (+140L), `ui/text_primitives.go` (+122L), `rendering/cards.go` (+93L)
- **Why Go:**
  - Terminal cell-width wrapping, truncation with ellipses, and Lipgloss border drawing (`╔══╗` working double border, `┏━━┓` unread heavy border, `╭──╮` read rounded border, per-pane palette token lookup).
  - Dynamic `FitGeometry` / `FitMax()` height measurement in `ui/project.go` so multi-row wrapped filter pills, active-filter strips, and `/` / `@` completion dropdowns calculate exact terminal rows and never clip or overlap the list below.

### 2.4 Live Sticky Binding Footer (`subsystems/ui/binding_hints.go` — 430L)
- **Why Go:** Introspects the live `ResponderChain` + `Facts` on every frame, filters by `when` / `exceptModes` / `ifSetting`, resolves the focused region/item's active bindings, and formats a non-scrolling sticky footer. Any page can now mount `"viewKey": "binding.footer"` purely in JSON.

### 2.5 Generic Control-Pill & Filter-Bar Engine (`subsystems/explorer_search.go` — +488L)
- **Why Go:** Generic engine that reads a page's JSON `controls` array (`inputType`, `choices`, `query`, `projection`, `multiple`, `rowGroup`, `activeTone`, `displayParams`, `verb`) and turns them into focusable framed pills, inline inputs, and pickers.

### 2.6 I/O Adapters & Provenance Hooks (~290L)
- **Files:** `harness/harness.go` (+151L), `attachment_steps.go` (+84L), `attachment_paste.go` (+16L), `mcp_active_turn.go` (35L), `mcp_verbs_ui.go` (+21L)
- **Why Go:** Real external I/O boundaries — OS clipboard paste, file path resolution, harness/model capability merging (`configurableSettings`), and MCP active-turn auto-linking when an agent creates a doc/page/question/link.

---

## 3. Bucket C — What Ended Up in Go That Could Move to Config/Data (~4,400L)

These are the places where we wrote feature-specific Go instead of extending the generic data-driven system:

1. **Nested Model Picker & Custom Task Picker (`prompt_feed_model_picker.go` 743L + `panes_task_picker.go` 116L)**
   - **What it does in Go:** Builds 3-level nested picker trees (Harness -> Model -> Harness-allowed Settings), adds synthetic "Default" / "Clear" / "+ Create root task" rows, and binds custom `onSelect` closures.
   - **How it could be config:** A declarative `pickerSpec` in JSON (`levels[]`, `clearOption`, `createFromFilter: {kind, titleField, inheritFields}`, `sortBy`, `onPick` verb).

2. **Active-Filter Projections (`promptfeed/active_filters.go` 310L + `ActivePanes` / `targetPanes` ~180L)**
   - **What it does in Go:** 6 separate Go projections (`activePanes`, `targetPanes`, `activeTasks`, `activeTags`, `activeHarnesses`, `activeStatuses`) that scan non-archived turns, deduplicate referenced entities, and sort them.
   - **How it could be config:** One generic `distinctFrom` / `havingRelated` query parameter on `SourceConfig` (`"having": {"kind": "turn", "nonArchived": true}, "sortBy": "latestTurnAt desc"`).

3. **Flipped Card Webpage Projector (`subsystems/ui/prompt_card_detail.go` — 619L)**
   - **What it does in Go:** Hand-assembles the scrollable prompt + response + dots + metadata lines for the flipped overlay.
   - **How it could be config:** Composing generic `ViewNode` primitives (`markdown`, `card.dots`, `properties`) inside `prompt_card_overlay.json` once a generic scrollable document container exists.

4. **Card, Reply & Dot Action Glue (`prompt_feed_actions.go` 558L + `prompt_feed_dots.go` 536L + `prompt_feed_reply.go` 404L + `prompt_feed.go` 967L)**
   - **What it does in Go:** Resolves `turn -> pane` for actions like rename/tag/assignTask/openLive, toggles `readStatus`/`readDots`, manages reply overlay submission, and routes dot actions (`open`, `copy`, `reveal`, `browser`).
   - **How it could be config:** Composable verbs in `verbs.json` (`composedOf`) with ref traversal (`$subject.pane`) + a declarative dot-action dispatch table by artifact `kind`.

5. **2D Visual Pill-Row Navigation (`prompt_feed_nav.go` — 190L)**
   - **What it does in Go:** Measures rendered x-offsets of wrapped pills so `j`/`k` jumps to the closest pill vertically.
   - **How it could be config/generic:** Promote into generic `values.Nav` spatial-grid motion enabled by a single region JSON flag (`"layout": "wrap-grid"`).

---

## 4. The 2-Pane Modal `l` Bug (Why It's a 2-Line Fix)

In `subsystems/catalog/bindings.json`:

```json
324: {"nounKind": "list", "mode": "picker",           "keys": ["enter"], "verb": "list.focusFollower", "when": "facts.overlay && facts.hasFollower && !facts.acceptsSelection", "capture": true, ...}
325: {"nounKind": "list", "mode": "overlay-controls", "keys": ["l"],     "verb": "list.focusFollower", "when": "facts.overlay && facts.hasFollower && !facts.acceptsSelection && !facts.canDrillDown", "capture": true, ...}
326: {"nounKind": "list", "mode": "overlay-controls", "keys": ["right"], "verb": "list.focusFollower", "when": "facts.overlay && facts.hasFollower && !facts.acceptsSelection && !facts.canDrillDown", "capture": true, ...}
```

- `enter` is bound on `mode: "picker"`, while `l` and `right` were bound on `mode: "overlay-controls"`.
- **Only `contextual_settings.json`** declares `"baseModes": ["overlay-controls"]`.
- Every other 2-pane picker modal (`details_modal.json`, `crossref_picker.json`, `attachments.json`, `hints_picker.json`) uses `mode: "picker"` without `overlay-controls`, so `l` falls through to `bindings.json:322` (`class: "graphic" -> picker.search`) and types `"l"` into the left filter.
- **Fix:** Change `"mode": "overlay-controls"` to `"mode": "picker"` on lines 325–326 (and decide whether to drop `!facts.acceptsSelection` so `l` moves right even on selectable left panes while `Enter` selects).

---

## 5. Similar-But-Different Code Clusters Across `mtm-next`

Audited across the repo on 2026-12-17:

1. **15 Multi-Region Overlays, 5 Different Left->Right Focus Mechanisms:**
   - `act_picker.json` & `paste_picker.json` (`act-context` + `ui.commands.focusNext`)
   - `contextual_settings.json` (`picker` + `baseModes: ["overlay-controls"]` + `list.focusFollower`)
   - `details_modal.json`, `crossref_picker.json`, `attachments.json`, `hints_picker.json` (`picker` without `overlay-controls`)
   - `modal_checklist.json` (`checklists` with custom `enter -> list.focusFollower`)
   - `studio-catalog` (`enter -> page.focusNext`)
2. **32 `*_picker.json` Pages (15 `classic_*_picker.json`) + 22 Go Files Calling `openRecordPicker` / `OpenMultiPicker` / `OpenNested`:**
   - 99 call sites across 22 Go files assembling picker rows, clear rows, and `onSelect` callbacks by hand instead of one declarative picker spec.
3. **17 Registered Collection Projections (`RegisterCollectionProjection`):**
   - 10 in `prompt_feed.go` (6 are distinct-filter-list queries), 4 in `loop.go`, 2 in `pipeline_workspace_source.go`, 1 in `conversations.go`.
4. **69 Distinct Region `mode`s Across `subsystems/ui/pages/*.json`:**
   - Many one-off modes (`prompt-feed-cards`, `explorer-search-controls`, `task-thread`, `conversation-thread`, `checklists`) re-declaring slightly different `j`/`k`/`l`/`r`/`enter` bindings.
5. **3 Overlapping Card/Detail Projectors:**
   - `ui/cards.go` + `ui/card_presentation.go` (generic cards), `ui/prompt_card_detail.go` (619L flipped card), and `ui/layout_canvas.go` (`record.card`).

---

## 6. Tools & Commands Used to Find Drift & Duplicates

These four repeatable commands catch similar-but-different code in seconds:

### 6.1 JSON Schema-Shape Grouping (Finds Outlier Modals/Pages Instantly)
```bash
python3 -c '
import glob, json
for p in sorted(glob.glob("subsystems/ui/pages/*.json")):
    d = json.load(open(p))
    if d.get("presentation") == "overlay" and len(d.get("regions", [])) >= 2:
        regs = [(r.get("id"), r.get("kind"), r.get("mode"), r.get("baseMode"), r.get("baseModes")) for r in d["regions"]]
        print(f"{p}: {regs}")
'
```

### 6.2 Mode & ViewKey Explosion Audit
```bash
python3 -c '
import glob, json, collections
modes, views = collections.Counter(), collections.Counter()
for p in sorted(glob.glob("subsystems/ui/pages/*.json")):
    for r in json.load(open(p)).get("regions", []):
        if r.get("mode"): modes[r["mode"]] += 1
        if r.get("viewKey"): views[r["viewKey"]] += 1
print("modes:", len(modes), modes.most_common(15))
print("viewKeys:", len(views), views.most_common(15))
'
```

### 6.3 Ripgrep Structural Fingerprints (`rg`)
```bash
# Find every conflicting/parallel key binding across modes
rg -n '"keys": \["(l|e|r|R|enter)"\]' subsystems/catalog/bindings.json

# Find every Go file hand-building pickers or projections
rg -l 'openRecordPicker|OpenMultiPicker|OpenNested|RegisterCollectionProjection' subsystems/ | sort

# Measure Go vs JSON ratio on a branch (non-test)
git diff --stat origin/main...HEAD -- ':!*_test.go'
```

### 6.4 Permanent Go Static Hygiene Tests
Once a drift class is found, encode it as a test in the root hygiene suite alongside `TestStrictEncapsulationBoundaries`, `TestNoGodFiles`, `TestReservedBindingHygiene`, and `TestModalKeyIsolation` so no future PR can reintroduce a mismatched 2-pane modal or shadow a global key.
