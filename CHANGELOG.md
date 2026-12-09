# Changelog

## v0.3.3 — Modal Key Isolation, `binding.reload` & `app.upgrade`

- **Modal & Input Key Isolation:** Made `TextInput` exclusive in both `insert` and `normal` modes, made `query-input`, `query-pattern`, and `multi-select` regions exclusive, and excluded record/app/query chords (`g G`, `g i`, `g f`, `g p`, etc.) from picker modal modes so `g` and other keys never leak to the app, page, or session from inside modals or inputs.
- **Live `binding.reload` (`g B`):** Reloads bindings, verbs, settings, routes, themes, and pages from disk without restarting the TUI.
- **In-Place `app.upgrade` (`g U`):** Upgrades a running handoff-capable daemon via zero-downtime `syscall.Exec` (leaving all live agent sessions untouched) and re-execs the TUI binary with automatic or explicit `mtm-next` <-> `mtm` binary switching (`app.upgradeTarget`).

## v0.3.2 — Core Fixes, Work Noun Views, Extensions & Collaborative Paint Canvas

- **Unified `g f` Query Filter & Full Property Universe (L1):** Made the `g f` query modal and inline query header the default and sole collection filter (`/` routes to `query.filter`), removed the legacy column-query system, and exposed every declared, universal, and extra property for Sort (`#s`), Group (`#g`), Filter (`#f`), and Visibility (`#v`) regardless of hidden table columns.
- **Modal Filter Lock & No Numbered Pages (L2):** `Enter` and `Esc` inside any modal's filter or input mode always lock/apply the filter and transition to browse mode without ever closing the modal; removed hardcoded `1`–`9` numbered page shortcuts in favor of `g p` / `ctrl+p`.
- **Act Modal Hierarchy & Prefix Grouping (L3):** Exposed both Instance/Leaf and Noun Kind levels plus labeled Terminal and Pane levels in Act Picker, grouped by verb prefix ordered most specific to most generic.
- **Async Shell Mounting & Lazy Loading (L4):** Mounted page shells immediately with placeholder regions and loaded data, follower panes, and live refreshes asynchronously off the UI thread with monotonic stale-token guards.
- **Extension Pages & Contributions (L5):** Enabled extension bundles and probed `o-*` binaries to contribute declarative pages, nouns, verbs, bindings, routes, settings, and themes through the single universal pipeline.
- **Proto-14 Relation Graph & Proto-08 Approvals (L6):** Added the interactive multi-hop Mermaid Relation Graph walker (`g G`) and TUI Agent Approvals & `ui.ask` decision queue (`g A`).
- **Work Noun Palette, Multiline Flippable Cards, Dossier Show & Styled Forms (L7):** Added distinct full-palette colors across Work/User nouns, 5 configurable card list styles (`bordered`, `joined`, `stacked-bg`, `borderless`, `divider`), 2-sided flippable + expandable multiline cards with constant anchor headers, restored the `dossier` Show layout with uniform-width boolean toggle grids, and modernized Edit form & picker badges.
- **Live Collaborative Paint Canvas (L8):** Added a first-class `paint` noun and live truecolor TUI Paint Canvas (`g p` -> Paint Canvas) with brush/fg/bg/box/line/fill/text/eyedropper/undo tools plus atomic `paint.*` MCP verbs for simultaneous human + agent co-editing.
- **About Page (`app.about`):** Added `app.about` displaying version, commit SHA, build metadata, `ofam.dev/*` dependency versions, and changelog.

## v0.3.1

- Restored stable baseline (`3a0d028` / `v0.2.17`) prior to core-fix wave.

## v0.3.0

- Experimental styling wave (reverted in `v0.3.1`).

## v0.2.17

- Clean-room subsystem runtime with universal Show/Edit pipeline, Portal, Explorer, Configs, AI Tools, and Checklists.
