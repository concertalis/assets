# Assets

Logical asset IDs mapped to hashed files and URLs with integrity metadata from
frontend build manifests.

> **Status: working.** The root module and its HTTP handler are implemented,
> and the complete example lives in the separate `example` module. The public
> contract is recorded in [ADR 0001](adr/0001-public-contract.md); the
> changelog records every change.

Assets is a Go library, not a command-line application. It reads a frontend
build manifest, resolves a stable name to the hashed file URL and integrity
value, lists the other files a page needs, and optionally serves the listed
files through a small verified HTTP handler.

## Modules

```text
github.com/concertalis/assets
github.com/concertalis/assets/example
```

Requires Go 1.27 or later. The root module has no dependencies; the `example`
module demonstrates the complete ADR program with `html/template`, Libretto
v0.2.0 and real HTTP tests, using a local `replace` for development only.

## What works

Manifest loading and validation from any `fs.FS`, loose lookup keys with strict
file paths, base URLs for paths and CDNs, SHA-384 integrity, dependency-first
entry resolution in Vite's order, stylesheet entries, a verified in-memory
serving handler with opt-in immutable caching, and exported sentinel errors
with contextual detail. The [guide](guide.md) starts with the smallest useful
program and covers loading, names and paths, entries, integrity, serving,
mounting the handler, deployment and the module layout; runnable examples live
alongside the packages.

The [glossary](glossary.md) defines the terms used by the project.

## Development

Use Drun as the project entrypoint:

```bash
xdrun --list
xdrun ci
```

The CI task checks formatting, static analysis, linting, tests, builds,
security, vulnerabilities, and this documentation site across all modules.
