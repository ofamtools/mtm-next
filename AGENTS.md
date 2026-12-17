# Matomeru Next (mtm-next)

## Constitutional Laws (Read First — Zero Exceptions)

1. **Complete Transparency:** Zero hidden concepts, zero hidden fields, zero hidden behavior. Every concept in the system — including `noun` itself, `page`, `verb`, `binding`, `trait`, `component`, `setting`, `mode`, `route`, and `field` — is a first-class inspectable noun. Never add hiding/omission props (`FormHidden`, `Hidden`, `OmitFrom*`, `HideIn*`, `SkipIn*`, `InternalOnly`).
2. **The Enabling Principle:** *"the goal of these libraries....is to enable and expose possibilities. not impose rules and limtations."* (owner, 2026-11-19). Expose and enable possibilities; never impose restrictions, gate read access, or hide capabilities.
3. **The Only Exception Is No Exceptions (Instances Are Data, Code Is Only the System):** Never write special cases. Go code defines *only* the system (engines, generic renderers, traits, and the atomic action catalog + I/O adapters). Every **instance** — every noun schema, standard page, view layout, binding, theme, setting, and composed verb — belongs in config/data files loaded through one universal schema and pipeline. Any difference in approach between built-in and user/MCP/extension instances is a violation.
4. **Stop Looking for Limitations (Stop-and-Document Protocol):** *"all models need to stop looking for limitations. if any model thinks it found one, it needs to be documented and development needs to stop until i correct the misunderstanding"* (owner, 2026-12-02). Never invent read-only/immutable fields, special-case bridges, hidden/omitted props, parallel renderers, or custom modal subclasses out of standard CRUD priors. Everything on a record is an editable `Property` in one universal pipeline (no "system columns vs user fields", no immutable values omitted from forms, no special-cased settings); a `Modal` is a single reusable `[]ViewNode` container. If any model believes it has hit a limitation, impossibility, or reason for an exception, it MUST **stop development immediately**, document the suspected limitation, and wait for the owner to correct the misunderstanding before writing code. See `~/hub/docs/2026-12-02-zero-limitations-and-single-system-protocol.md`.
5. **Universal Noun Composition:** *"if everything is a noun, then anything can be combined in any way i choose"* (owner, 2026-12-14). Every concept is a first-class noun in one uniform graph — never hardcode allowed pairings or type-gate which property can combine with which widget or verb.
6. **Strict Encapsulation & Method-Only Boundaries (Zero Direct State Access):** *"our app should be built with classes that have clear and strict boundaries and things should only interact via fn/method calls. nothing should expose its internal state to direct access and nothing should touch another thing's internal state in any way besides its exposed functions and methods."* (owner, 2026-12-17). Every service, engine, entity, handle, controller, and UI component class/struct MUST keep 100% of its internal state private (Go: zero exported fields on subsystem/service/entity/handle structs; JS/TS: `#private` class fields or closure-private state). No object or subsystem may read or mutate another object's internal state directly — all interaction happens exclusively through exposed functions/methods. Plain immutable data specs belong only at explicit JSON/config/snapshot seams and are never mutated in place by callers. Enforce structurally with `TestStrictEncapsulationBoundaries` in CI/gate, never prose alone.

## The Single-System Mental Model (Read Before Designing or Coding)

Standard CRUD training priors make models split one system into parallel categories ("system columns vs user fields", "read-only vs editable", "settings vs records", "custom modal subclasses per feature") and then glue them together with bridges that constantly break. **Reject that mental model completely:**

- **One Category — `Property`:** Everything on a record is an ordinary, editable `Property` defined by one universal schema in data. There is no "record column vs field vs system prop vs workspace status" distinction anywhere above `data/`. There are **no immutable/read-only system values** and **no omitted props** — every property (`id`, `kind`, `createdAt`, `updatedAt`, `starStatus`, `pinStatus`, `markStatus`, `archiveStatus`, `snoozedUntil`, declared fields, extra fields, relations) shows on Show, Edit forms, and Index tables and is editable through the exact same pipeline. Whether a property is indexed in a SQLite column, stored in a relation edge, or stored in JSON is purely a private storage detail inside `data/`.
- **Settings Is Not Special:** A Setting is just a record with Properties. Settings, Show, Edit forms, and Noun Index tables all use **one** `(Property, value)` presenter — so every `bool`/two-state badge property is a toggleable badge everywhere, every `enum` property is a picker everywhere, and every `ref` is a link + picker everywhere.
- **One Reusable `Modal` Container (Universal, Reusable, Composable):** Every UI element is **one `ViewNode` primitive** with two orthogonal capability layers: **Layout Traits** (`trait.overlay`, `trait.split`, `trait.region`, `trait.scroll` — owned by `ochazuke`, handling focus movement, focus trapping, `ContextChain`/binding isolation, scroll, resize, and close) and **Domain Scopes** (`Ref`, noun `Kind`, focused `Property`, and immediate relations — owned by data/app). Any page definition can be composed verbatim into a Tab, a Split/Region/Pane, or the single reusable Modal (`[]ui.ViewNode`) with zero `*_modal.go` wrappers. Always look for **Reuse and Config first** before writing any new code.
- **One Renderer Per Surface:** Opt-out settings (such as `show.layout`) change layout geometry or styling inside **one** shared renderer — never by keeping a frozen legacy renderer beside a new one.
- **Enforce With Behavioral + Static Gates:** Regex name-bans alone miss `!facts.column` in JSON bindings or renamed exclusions. Pair static AST/JSON guards (banning `!facts.column`, `!facts.readOnly`, custom `modal.Modal`, `"base": "normal"` on modal modes) with behavioral invariant tests (every property editable on Show + Edit across all layouts; every modal trapping focus and isolating bindings).

Matomeru Next is a terminal app built on ochazuke. The laws above govern all changes to the subsystem runtime and its adapters.

## Repository checks

- Keep each subsystem behind its package API. Share value types through `subsystems/values` and view nodes through `subsystems/viewtree`.
- Keep JSON assets with their owning packages and use `ext/` for I/O adapters.
- Run formatting, build, and vet locally. GitHub Actions runs the subsystem, entrypoint, race, and repository hygiene tests.

## Local gate

- Run `GOWORK=off GOFLAGS=-trimpath ~/bin/heavy scripts/gate.sh` before committing.
- The gate formats changed Go files and vets and tests their packages, direct importers, and root hygiene for Go or JSON changes.
- Use `--base REF` to change the comparison from `origin/main`, or `--all` to check every package.

## Feature & Concept Design Docs (`docs/designs/`)

For every new concept, noun, subsystem, or feature set, drop an interactive HTML design doc into `docs/designs/<concept>-design.html` before coding and open it via `mtm web open`:

- **Nested accordions:** `File -> Struct / Class / Stateless Facade -> Fields/Props · Functions/Constructors · Methods -> Outgoing Call Graph`.
- **Call & boundary tracing:** Tag every outgoing call on every method as `INTERNAL` (same struct / private helper), `CROSS-TYPE` (sibling struct via methods only — zero field access), or `CROSS-SUBSYSTEM` (crossing into a peer subsystem or `ext/`).
- **Controls & summary:** Include Expand All / Collapse All, live Search, a Cross-Boundary filter toggle, a Boundary Crossings Matrix, and any JSON noun bundle / page config schema.
- **Reference example:** `docs/designs/checklists-design.html`.

## Discoverable page actions

Expose relevant actions on pages and regions as clickable or activatable buttons, links, and badges, following Live Panes’ ← Back link and the reusable View-Switcher Dropdown pill. Include actions such as add/manage context, edit base directory or default agent profile, step out of scoped outlines, and send to agent so capabilities are discoverable without memorizing keybindings.

## Layered composable actions on every noun & page

Every noun and page MUST provide actions at all three tiers, and **every action at every tier must itself be composable**:

- **Atomic actions:** low-level composable actions that can be combined to do anything and everything a user or agent will need to do.
- **Mid-level and high-level actions:** actions that compose the atomic (and mid-level) actions into single, simple, triggerable actions that accomplish high-level user goals — while remaining composable into higher-level workflows.

## Context-shareable field metadata (`shareableAsContext`)

Every noun field schema supports `shareableAsContext: bool` (and any record supports per-value overrides via `shareableFields: map[string]bool`) to declare which properties belong in compact AI prompts, shared context bundles (`data.share_context`), and exports: include ONLY properties holding unique record content or lookup/reference keys needed to find the record later, and NEVER bookkeeping, timestamp, or UI noise.

- **Hard invariant:** `id`, `recordKind`, and every `uniqueFields` lookup key MUST always be `shareableAsContext: true` and cannot be suppressed — enforced by deterministic tests in `data/context_share_test.go` and `subsystems/config/shareable_context_test.go`.
- **Law 1 distinction:** `shareableAsContext` governs compact AI/export projection ONLY and NEVER hides fields from Show, Edit, Index, `data.get`, or `data.query`.
