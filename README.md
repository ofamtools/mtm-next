# Matomeru Next

**Docs & Design Pages:** [ofamtools.github.io/mtm-next](https://ofamtools.github.io/mtm-next/)

Matomeru Next (`mtm-next`) is a terminal workspace built on ochazuke. Its clean-room runtime gives each subsystem a package API, shares value objects and view trees, and composes pages and bindings from JSON. The entrypoint assembles the runtime and connects it to the terminal, SQLite, and optional HTTP serving.

## Quickstart

Install Go 1.26 or later. Start with a temporary SQLite database seeded with demo records.

```sh
go run ./cmd/mtm-next
```

Use `--snapshot` to open a temporary copy of your existing Matomeru database or `--live` to open it directly. Changes made in live mode are written to that database.

```sh
go run ./cmd/mtm-next --snapshot
go run ./cmd/mtm-next --live
```

For a non-interactive demo that cycles through the pages and exits, use `go run ./cmd/mtm-next --smoke`.

## Install on a new machine

Needs Go 1.26+, git, and SSH access to `ofamtools/mtm-next`.

```sh
# 1. Build and install
git clone git@github.com:ofamtools/mtm-next.git
cd mtm-next
go build -o ~/bin/mtm-next ./cmd/mtm-next

# 2. Wire harnesses, skills, MCP and hooks
mtm-next setup sync                    # with the HTTP daemon
mtm-next setup sync --transport stdio  # without it
mtm-next setup check                   # see what is wired

# 3. Find this machine's real models and repo context
cd /path/to/your/repo
mtm mcp call pipeline.machine.scan '{"dir":"."}'

# 4. Seed starter agent profiles, phases, pipelines and configs
mtm mcp call pipeline.presets.seed '{}'

# 5. Open the Pipeline Config studio
mtm-next --live --view pipeline_config
```

Steps 3 and 4 are also the **Scan Machine** and **Seed Defaults**
buttons in the studio.

## Models, harnesses, agents and pipelines

The Pipeline Config studio edits every piece in one place:
`model`, `harness`, `agent.profile`, `context.preset`, `pipeline.phase`,
`pipeline` and `pipeline.config`. `--view` opens any page or index:

```sh
mtm-next --live --view pipeline_config
mtm-next --live --view index:model
mtm-next --live --view pipelines
```

From the CLI or an agent, the same records go through `data.*`:

```sh
mtm mcp call data.query '{"kind":"model"}'
mtm mcp call data.update '{"ref":"harness:claude-fable","fields":{"defaultModel":"model:claude-fable-5-2"}}'
mtm mcp call data.update '{"ref":"agent.profile:<ID>","fields":{"model":"model:claude-sonnet","harness":"harness:claude-fable"}}'
```

Move a whole setup to another machine:

```sh
mtm mcp call pipeline.presets.export '{"path":"~/mtm-pipeline-bundle.json"}'   # old machine
mtm mcp call pipeline.presets.import '{"path":"~/mtm-pipeline-bundle.json"}'   # new machine
```

Full recipes (every field, all 16 `pipeline.*` verbs, run, pause,
resume, cancel and QA): `mtm-next skill mtm-pipeline`, or
[`setup/assets/skills/mtm-pipeline/SKILL.md`](setup/assets/skills/mtm-pipeline/SKILL.md).
Design: [`docs/designs/pipeline-config-studio-design.html`](docs/designs/pipeline-config-studio-design.html).

## Continuous integration

GitHub Actions checks formatting, vet, module hygiene, and repository invariants on Ubuntu. Subsystem and entrypoint tests run on Ubuntu and macOS. Three Ubuntu jobs run the race detector across subsystem packages, runtime integration tests, and the entrypoint.
