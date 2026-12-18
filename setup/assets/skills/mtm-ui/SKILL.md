---
name: mtm-ui
description: Publishes agent output to the owner through Matomeru with verified MCP payloads for `ui.create_page`, `ui.update_page`, `ui.list_pages`, `ui.ask`, `data.log_qa`, `data.add_context`, `data.suggest_command` and `clipboard.*`, plus `mtm web open`. Use when an answer or report is longer than ten lines, when the owner explicitly asks to record a Q&A, when a decision is needed from the owner, when recording a URL, PR, file or snippet as context, when giving the owner a command to run, or when sharing something through the clipboard or browser.
---

# mtm-ui

Call tools with `mtm mcp call <tool> '<json>'` or the `mtm` MCP gateway. `pane` defaults to `$MTM_PANE_ID`, `task` to the pane's task, and `turn` to the pane's active turn (`spawnedBy`) where noted. Never put secrets in a page, question, context item, command or clip.

## User-facing deliverables (Prompt Feed dots)

Whenever you produce a **user-facing deliverable** — a Markdown report or doc, an HTML file, an interactive UI page, a requested URL/PR/link, or an image/user file (NOT routine source-code edits) — report it via Matomeru MCP so it automatically links to the current turn (`spawnedBy`) and attaches a colored dot to the turn card in Prompt Feed:

- **Markdown report / doc / dossier:** `data.create_document`
- **Interactive UI page / >10-line output:** `ui.create_page`
- **Requested URL, PR, HTML file, image, or user file:** `data.add_context` (`contextKind`: `url`, `pr`, `html`, `file`, `doc`, `image`, `dir`)

Pass `turn` only when targeting a turn other than your pane's active turn; otherwise active-turn linking is automatic.

## Pages

Any output, answer or context block over **10 lines** goes on its own page:

```sh
mtm mcp call ui.create_page '{"pane":"'"$MTM_PANE_ID"'","title":"Review report","root":{"kind":"markdown","props":{"markdown":"# Report\n..."}}}'
```

- `ui.create_page`: `title`, `root` (required); `pane`, `task`, `lane`, `turn`, `slug`, `id`, `pageKind` (`screen`, `questions`, `decisions`, `plan`, `response`, `custom`, `outline`, `signals`, `app`, `pane`, `template`; default `custom`), `pinned`, `baseDir` (alias `cwd`, for relative Markdown links), `routes`, `tabSetting`. Returns `{id, ref, slug, updatedAt}`.
- `root` is a ViewNode: `kind`, `id`, `title`, `props`, `children`, `ref`, `tone`, `border`, `gap`, `ratio`, `focusable`, `scope`, `traits`, `filter`, `unread`. Give a node an `id` if you will patch it later.
- `ui.update_page`: `page` (ID, or slug with `pane`), `mode` (`prepend`, `append`, `replace`, `patch`) (both required); `node` (aliases `card`, `root`), `targetId`, `title`, `baseDir`. The page becomes unread.
- `ui.list_pages`: `pane` (omit for every pane, unread first), `includeArchived`. Lists unread state and each question's answer.

## Owner Q&A (questions: made by the owner)

A `question` is the owner's own Q&A journal entry. Never guess that the owner asked an informational question and never log one on your own: the owner pushes questions explicitly.

- `question.ask` (TUI, outline `Ask Q&A`, CLI or MCP): records an open question linked to its task, pane and lane and sends it to the pane. The daemon links it to the turn that carries the prompt and records that turn's final response as the answer. Params: `prompt`, `details`, `pane`, `task`, `lane`, `newPane`, `agentProfile`, `harness`, `model`, `cwd`, `dispatch` (default true when a pane, task or new pane is given), `mode`, `by`.
- `turn.saveAsQuestion` (`Q` on a turn): saves a finished turn's prompt and response as an answered question; saving the same turn again returns the same question. Params: `turn` (default the subject), `prompt`, `answer`, `task`, `by`.
- `data.log_qa`: only when the owner explicitly asks you to record a Q&A pair.

```sh
mtm mcp call data.log_qa '{"prompt":"<owner words, verbatim>","answer":"<structured Markdown>","pane":"'"$MTM_PANE_ID"'","page":"qa"}'
```

`data.log_qa`: `prompt`, `answer` (required); `page` (page ID or slug such as `qa`), `details`, `pane`, `task`, `lane`, `turn`, `id`, `by`. Format `answer` with headings, bullets, bold labels and fenced code. Over 10 lines: publish the write-up with `ui.create_page` and keep the answer short. Questions never enter Needs Me or Approvals.

## Decisions (decisions: need the owner)

```sh
mtm mcp call ui.ask '{"pane":"'"$MTM_PANE_ID"'","title":"Which renderer?","details":"<= 10 lines of context","choices":[{"id":"shared","label":"One shared renderer","description":"what picking it does"},{"id":"split","label":"Keep both"}]}'
```

- `ui.ask`: `title`, `details`, `choices` (each `id`, `label`, `description`), `form` (`fields`, `submitLabel`), `card`, `questions` (a batch; each item `title`, `details`, `choices`, `form`, `card`, `id`), `page` (default `decisions`), `pane`, `task`, `lane`, `turn`, `id`. Creates one `decision` record per card. Returns `{id, ref, slug, updatedAt, cardId, cardIds?, batchId?}`.
- Decisions show in Needs Me, Approvals (`g A`) and the outline's `?` gutter; `decision.submit` records the answer and mails your pane.
- Give 2 to 4 choices that name what each does; not bare yes/no unless the question is literally yes/no.
- Read the answer with `ui.list_pages`.

## Context links

```sh
mtm mcp call data.add_context '{"value":"owner/repo#123","contextKind":"pr","title":"Embedded skills PR"}'
```

`data.add_context`: `value` (required: URL, PR ref `owner/repo#123`, file path or code snippet); `contextKind` (`url`, `pr`, `file`, `doc`, `gdoc`, `sheet`, `code`, `ref`, `issue`, `commit`, `branch`, `repo`, `error`, `image`, `command`, `dir`, or a kind of the user's `context_rules.json`; inferred from `value` when omitted), `title`, `source` (`prompt`, `response`, `screen`, `tool`, `curated`; default `tool`), `line`, `col`, `language`, `pane`, `task`, `turn`, `id`, `by`. Deduplicates; returns `{context, relation, deduplicated}`. The parameter is `contextKind`, not `kind`.

To store everything the extraction rules find in a target, run `mtm context extract --target clipboard|KIND:ID|PATH` (or `mtm <noun> extract-context ID`; MCP `context.extract` with `target`, `pane`, `task`, `dryRun`): one context record per value, related to the target and the task; running it again adds nothing. Text output by default, `--json` for JSON.

## Commands for the owner

```sh
mtm mcp call data.suggest_command '{"title":"Run setup tests","command":"go test ./setup -count=1","cwd":"/path/to/repo","notes":"..."}'
```

`data.suggest_command`: `title`, `command` (required); `cwd`, `notes`, `scriptPath`, `pane`, `task`, `id`, `by`. CLI: `mtm cmd create --title "..." --body "..." --field k=v` (`mtm cmd` is `mtm command`).

CLI output is readable text by default; add `--json` (or `--format json`) when a program reads it. Ids are in the first column of a list or on a write's confirmation line as `kind:id` (`created command:<ID>  <title>`). `mtm mcp call` always answers JSON.

## Browser

```sh
mtm web open <file-or-dir>        # --tailscale --no-open --json --socket PATH
mtm web url <file-or-dir>         # print the URL only
```

Serves Markdown, Mermaid and any local file or directory through the running daemon.

## Shared clipboard

| MCP tool | Arguments |
| --- | --- |
| `clipboard.put` | `content` (required), `title`, `clipKind` (`text`, `path`, `url`, `code`, `ref`), `authorKind` (`owner`, `agent`; default `agent`), `fromPane`, `project`, `by` |
| `clipboard.list` | `project`, `authorKind`, `clipKind`, `limit` (default 50) |
| `clipboard.get` | `id` (required) |

CLI: `mtm clip put [content...|-] [--title T] [--kind text|path|url|code|ref] [--project ID] [--copy]`, `mtm clip list [--project ID] [--author owner|agent] [--kind KIND] [--limit N]`, `mtm clip get [<id>]`, `mtm clip copy [<id>]`.
