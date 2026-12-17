# Squire

Unified AI code assistant toolkit. Single binary that embeds AID generation, Cartograph (semantic graph), and Chisel (refactoring).

## Architecture

Pipeline architecture — each command is a thin orchestrator over embedded libraries:

- **detect** (`internal/detect/`) — Language detection from file markers (go.mod, package.json, etc.)
- **generate** (`internal/generate/`) — L1 AID generation. Shells out to language-specific generators (aid-gen-go, etc.), stamps `@code_version`, and records source hashes for staleness tracking (`record.go`).
- **carto** (`internal/carto/`) — Embedded Cartograph engine. Imports `cartograph/pkg/{graph,loader,query,output}` directly — no external binary.
- **refactor** (`internal/refactor/`) — Embedded Chisel engine. Implements `resolve.GraphQuerier` using the embedded Cartograph instead of shelling out.
- **agents** (`internal/agents/`) — Generates AGENTS.md with universal AI instructions + project-specific hints.
- **freshness** (`internal/freshness/`) — Staleness detection. Records a hash of each package's source files in `.aidocs/.squire-state.json` at generation and compares it with the current source. Unverifiable means stale.
- **status** (`internal/status/`) — Thin wrapper over freshness for `squire status`, `generate`, and `doctor`.
- **tools** (`internal/tools/`) — Downloads tool binaries from GitHub releases. Tracks versions in `~/.squire/versions.json`.

## Dependencies

- `github.com/dan-strohschein/aidkit` — AID parser (pkg/parser) for validation and manifest generation
- `github.com/dan-strohschein/cartograph` — Graph engine (pkg/graph, pkg/loader, pkg/query, pkg/output)
- `github.com/dan-strohschein/chisel` — Refactoring engine (resolve, edit, patch)

go.mod pins published versions and must never contain local `replace` directives. To develop against sibling checkouts, use a `go.work` file (gitignored):

```bash
go work init . ../AID/tools/aidkit ../cartograph ../chisel
```

Before pushing, run `GOWORK=off go build ./...` to check that squire builds against the published versions.

## Build

```bash
go build -o squire ./cmd/squire
```

With version stamping:
```bash
go build -ldflags "-X github.com/dan-strohschein/squire/internal/version.Version=v1.0.0" -o squire ./cmd/squire
```

## Key Design Decisions

- **Embed over shell-out** — Cartograph and Chisel are imported as Go libraries, not external binaries. This means `squire init` + `squire query` work with zero additional installs.
- **Generators are external** — Language-specific generators (aid-gen-go, aid-gen-ts, etc.) are separate binaries because they have language-specific dependencies. Squire downloads them on demand.
- **AGENTS.md is the AI integration point** — A plain markdown file that any LLM can read. Not Claude-specific, not Cursor-specific. Universal.
- **Dry-run by default** — All refactor commands preview changes. Pass `--apply` to modify files.
- **Staleness via content hash** — Fresh means the recorded source hash matches the files on disk, so uncommitted edits, new files, and projects without git are all handled. A package is only recorded when the generator actually wrote its .aid file. `@code_version git:<short-hash>` is still stamped, as information only.

## Commands

| Command | Entry point | What it does |
|---------|------------|-------------|
| `init` | `cmdInit()` | Detect → Generate → Validate → Graph stats → AGENTS.md |
| `generate` | `cmdGenerate()` | Staleness check → Regenerate stale → Rebuild AGENTS.md |
| `status` | `cmdStatus()` | Show stale/fresh/missing counts + graph stats |
| `doctor` | `cmdDoctor()` | Check tools + project + graph + coverage |
| `query` | `cmdQuery()` → `carto.Run()` | Embedded Cartograph queries |
| `refactor` | `cmdRefactor()` | Intent → Resolve → Edit → Patch (all embedded) |
| `install` | `cmdInstall()` → `tools.Install()` | Download from GitHub releases |
| `upgrade` | `cmdUpgrade()` → `tools.Upgrade()` | Check + update all installed tools |
