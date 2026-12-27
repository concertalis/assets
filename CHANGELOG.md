# Changelog

All notable changes to Assets are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-27

### Added

- Repository skeleton: README, LICENSE (BSD-3-Clause), AGENTS.md, SCAFFOLDING.md.
- Phillarmonic project foundation: Drun tasks and module script, Zensical
  documentation, linter configuration, shared ignore rules and the Linux, macOS
  and Windows CI matrix.
- ADR 0001: the accepted public contract for manifest loading, loose lookup
  keys with strict file paths, base URLs, SHA-384 integrity, dependency-first
  entry resolution and a small verified HTTP handler that reads and verifies
  listed files once at startup, serves them from memory, defaults to
  `no-cache` and offers explicit opt-in immutable caching. This version exports
  no descriptors or graph nodes.
- `New`, `Lookup` and `Entry`: manifest loading from any `fs.FS` with
  Vite-compatible keys, strict file paths, SHA-384 integrity, base URLs for
  paths and CDNs, dependency-first entry resolution, stylesheet entries and
  exported sentinel errors. Errors about a base URL do not repeat credentials.
- `Bundle.Handler`: a verified in-memory serving handler for manifest-listed
  files with strong ETags, ranges, `HEAD`, `304`, explicit content types,
  `nosniff`, `no-cache` by default and opt-in immutable caching.
- Real Vite 8.4.6 builds in `testdata/`, hostile manifest and filesystem tests,
  concurrency tests, exported-API and dependency checks, and fuzz targets for
  the manifest reader, base URL and handler paths.
- Runnable `go doc` examples in `example_test.go` for loading, one file, one
  entry and the handler, and the separate `example` module with the complete
  ADR program, Libretto v0.2.0 templates, `html/template` pages and real HTTP
  tests that verify every address in the HTML.
- Documentation: README, guide, glossary and llms.txt describe the implemented
  library, handler and example module; the accepted ADR stays the contract.
