# Assets

Logical asset IDs mapped to hashed files and URLs with integrity metadata from frontend build manifests.

> **Status: working.** The root module and its HTTP handler are implemented;
> the complete example lives in the separate `example` module. The public
> contract is recorded in [ADR 0001](docs/adr/0001-public-contract.md). The
> [changelog](CHANGELOG.md) records every change.

## Modules

```text
github.com/concertalis/assets
github.com/concertalis/assets/example
```

The root module imports only the standard library and requires Go 1.27 or
later. `example` is a separate module that demonstrates the complete ADR
program with `html/template`, Libretto v0.2.0 and real HTTP requests; its local
`replace` for the root module has no effect for consumers, and the root module
does not depend on it.

## What works today

- **Manifest loading.** `assets.New` reads a Vite-compatible manifest from any
  `fs.FS`, rejects duplicate keys, bad shapes, invalid names and paths, missing
  files and oversized input, and hashes every listed file with SHA-384. Keys
  are loose lookup words; file paths are strict relative paths, with literal
  `%` names allowed.
- **Entries.** `Bundle.Entry` returns plain `Script`, `Styles`, `Preloads` and
  `Assets` data in Vite's dependency-first order, follows static imports only,
  handles cycles and stylesheet entries, and never returns internal slices.
- **Serving.** `Bundle.Handler` reads and verifies every listed file once at
  startup and serves only those files from memory with strong ETags, byte
  ranges, `HEAD`, `304`, explicit content types, `nosniff` and `no-cache` by
  default. `HandlerOptions{Immutable: true}` opts in to immutable caching.
- **Tests and examples.** The suite covers real Vite builds (`d1`, `d2` and the
  probe), hostile manifests and file systems, concurrency under `-race`, fuzz
  targets and runnable `go doc` examples. The `example` module compares both
  template engines and verifies every address in the rendered HTML.

The [guide](docs/guide.md) starts with the smallest useful program and covers
loading, lookups, entries, the handler, mounting patterns and deployment.

## One short example

```go
bundle, err := assets.New(assets.Config{FS: os.DirFS("dist")})
if err != nil {
	return err
}
entry, err := bundle.Entry("src/main.js")
if err != nil {
	return err
}
static, err := bundle.Handler(assets.HandlerOptions{})
if err != nil {
	return err
}
mux := http.NewServeMux()
mux.Handle("/", static)
// Render entry.Script, entry.Styles, entry.Preloads and entry.Assets in a page.
```

For an embedded Vite build use `//go:embed all:dist` (plain `dist` skips the
`.vite` directory) and `fs.Sub(embedded, "dist")`.

## What it does not do

- It does not run Vite, Node or any build tool, and it needs no network or
  Node at run time or in its tests.
- It does not serve `public/` files, the manifest, source maps, dotfiles,
  directory listings or prepared `.br`/`.gz` siblings; `Handler` serves only
  manifest-listed files.
- It does not render HTML, create CSP nonces, set CORS headers, upload files or
  purge a CDN.
- It does not promise transitive SRI for JavaScript imports, and `<img>` cannot
  enforce an integrity attribute.
- It does not support Vite's development server, and it exports no descriptors
  or graph nodes.

## Place in the ecosystem

| | |
|---|---|
| Layer | web |
| Umbrella milestone | M4 |
| Ecosystem dependencies | `contracts` (allowed; not used) |
| Optional adapters | none |
| Used by | none |

Every Concertalis component works without the framework distribution, an LLM,
MCP, a network connection or telemetry.

## Verify

Run `xdrun ci` for formatting, vet, lint, tests, build, security checks and the
documentation build across all modules. The Vite test builds in `testdata/` and
`example/dist/` are committed, so no Node install and no network are needed.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
