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

## Continuous integration

GitHub Actions checks formatting, vet, module hygiene, and repository invariants on Ubuntu. Subsystem and entrypoint tests run on Ubuntu and macOS. Three Ubuntu jobs run the race detector across subsystem packages, runtime integration tests, and the entrypoint.
