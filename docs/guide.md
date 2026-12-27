# Guide

`github.com/concertalis/assets` turns stable names from a frontend build
manifest into hashed file URLs, Subresource Integrity values and the files a
page needs. It is a Go library with no third-party dependencies; the full
public contract is in [ADR 0001](adr/0001-public-contract.md).

## Smallest useful program

```go
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/concertalis/assets"
)

func main() {
	bundle, err := assets.New(assets.Config{FS: os.DirFS("dist")})
	if err != nil {
		log.Fatal(err)
	}
	entry, err := bundle.Entry("src/main.js")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("main script: %s", entry.Script.URL)
	static, err := bundle.Handler(assets.HandlerOptions{})
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", static)
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", mux))
}
```

For an embedded Vite build, use `//go:embed all:dist` and
`fs.Sub(embedded, "dist")`. Plain `//go:embed dist` skips directories whose
names start with a dot, so it loses `.vite/manifest.json` and `New` returns
`ErrMissingManifest`. `//go:embed all:dist` includes hidden and underscore
names.

## Manifests and loading

`assets.New` reads a Vite manifest (the object of entry objects Vite writes to
`.vite/manifest.json`) from any `fs.FS` path. It reads `file`, `isEntry`,
`isDynamicEntry`, `imports`, `dynamicImports`, `css` and `assets`; `src` and
`name` are ignored, and unknown fields are ignored so a newer Vite release does
not break loading. A hand-written or generated manifest in the same shape works
through `Config.Manifest`, so a non-Vite build can provide `file`, `css`,
`assets` and `imports` directly.

| `Config` field | Zero value means | Purpose |
|---|---|---|
| `FS` | required | the build output tree |
| `Manifest` | `.vite/manifest.json` | manifest path inside `FS` |
| `BaseURL` | `/` | public mount prefix, matching Vite's `base` |
| `MaxManifestBytes` | `4 << 20` | maximum manifest read |
| `MaxEntries` | `4096` | maximum number of manifest entries |

All validation, existence checks and SHA-384 hashing happen in `New` before a
server starts; a returned `*Bundle` is complete, immutable and safe for
concurrent use. `New` wraps its sentinel errors with context, so test them with
`errors.Is`:

| Condition | Error |
|---|---|
| nil `FS`, negative limit or invalid `Config.Manifest` path | `ErrInvalidConfig` |
| manifest missing (`fs.ErrNotExist` also matches) | `ErrMissingManifest` |
| manifest over `MaxManifestBytes` | `ErrManifestTooLarge` |
| broken JSON, wrong shape, empty manifest, missing `file`, unknown import key | `ErrInvalidManifest` |
| duplicate key at any object level | `ErrDuplicateName` |
| more than `MaxEntries` entries | `ErrTooManyEntries` |
| invalid manifest key (empty, invalid UTF-8, control character) | `ErrInvalidManifest` wrapping `ErrInvalidName` |
| invalid `file`, `css` or `assets` path | `ErrInvalidManifest` wrapping `ErrInvalidFile` |
| listed file absent, a directory or unreadable | `ErrMissingFile` (wrapping `fs.ErrNotExist` when absent) |
| invalid `BaseURL` | `ErrInvalidBaseURL` |

Loading and tests need neither Node nor a network connection; `assets` opens no
network connection and starts no process. Vite's development server is not
supported.

## Names, keys and paths

A manifest **key** is only a lookup word. It is never opened and never becomes
part of a URL. Keys are non-empty valid UTF-8 with no control characters; `/`,
`.`, `..`, a leading slash, a backslash, a colon, spaces, `#`, `?`, `&`, `%` and
non-ASCII letters are all valid. Vite's monorepo key `../../packages/ui/lazy.js`
and plugin key `virtual:lazy` load as ordinary keys.

A **file path** is opened in `FS` and appended to the base URL, so it is
strict: non-empty valid UTF-8, relative with `/` separators, no leading or
trailing `/`, no empty segment, no `.` or `..` segment, no backslash, no colon
and no control character. `%` is an ordinary file-name character, not encoded
text: `assets/100%.png` is a valid file name and produces the URL
`/assets/100%25.png`. Spaces, `#`, `?`, `&`, non-ASCII letters and `%` are
escaped by `url.URL.String`, while `/` stays a separator:

```text
file: assets/logo #1?.é&x.png, base: /app/
URL:  /app/assets/logo%20%231%3F.%C3%A9&x.png
```

Keys starting with `_` are Vite's internal chunk names (for example
`_shared-ByledO34.js`). They are valid inside the manifest and are followed
through `imports` and `dynamicImports`, but `Lookup` and `Entry` return
`ErrReservedName` for them because their hash changes on every build.

To resolve one file, call `Lookup`:

```go
logo, err := bundle.Lookup("src/logo.png")
if err != nil {
	return err
}
fmt.Println(logo.URL, logo.Integrity)
```

## Base URLs

`BaseURL` matches Vite's `base` option. The manifest `file` already begins with
`assets/`, so join the prefix with the file path:

| `BaseURL` | URL for `assets/main-AEXlUhJ2.js` |
|---|---|
| `/` | `/assets/main-AEXlUhJ2.js` |
| `/app/` | `/app/assets/main-AEXlUhJ2.js` |
| `/assets/` | `/assets/assets/main-AEXlUhJ2.js` |
| `https://cdn.example/x/` | `https://cdn.example/x/assets/main-AEXlUhJ2.js` |

A valid base is either an absolute path starting with `/` (not `//`) and
ending with `/`, or an absolute `http`/`https` URL with a non-empty host, a
path starting and ending with `/`, and no userinfo, query or fragment. Relative
bases, protocol-relative bases, other schemes, missing trailing slashes, empty
or dot segments, backslashes and control characters return `ErrInvalidBaseURL`.

For a cross-origin CDN base, the serving host must send CORS headers (for
example `Access-Control-Allow-Origin: *`) and page tags that carry integrity
need `crossorigin="anonymous"`. Always emitting `crossorigin="anonymous"` works
for both same-origin and CDN URLs.

## Entries

```go
type Entry struct {
	Script   File // zero File for a stylesheet entry
	Styles   []File
	Preloads []File
	Assets   []File
}
```

`Entry(name)` requires a manifest entry with `isEntry` or `isDynamicEntry`;
anything else returns `ErrNotEntry`. An entry whose `file` ends in `.css`
(case-insensitively) is a **stylesheet entry**: `Script` is the zero `File` and
its own file appears in `Styles`, so a template emits a `<script>` tag only
when `Script.URL != ""`.

Resolution follows Vite 8's dependency-first (post-order) order:

1. For a non-stylesheet entry, `Script` is the entry's own file.
2. Walk the entry and its static `imports` depth-first in manifest order; a
   node is visited before its imports so cycles terminate, and each node is
   processed after its imports.
3. Append each node's `css` files in manifest order to `Styles`, first
   occurrence winning. Imported CSS therefore comes before the entry's own CSS.
4. For every node other than the entry, append its `file` to `Preloads`,
   skipping duplicates, so imported chunks come before the chunks importing
   them.
5. Append each node's `assets` files in manifest order to `Assets`, skipping
   duplicates.
6. `dynamicImports` are never followed for the initial page. A lazy chunk, its
   CSS and its assets stay out of the entry; looking up a dynamic entry
   directly with `Entry("src/lazy.js")` or `Entry("virtual:lazy")` works.

Every returned slice is a fresh copy. `Entry` uses an explicit stack rather
than recursion, so very deep import graphs cannot overflow it. The traversal is
linear in entries and import edges; a dense 4096-entry graph with about 490,000
import edges and a manifest just under the default 4 MiB limit loads and
resolves in well under a second in the test suite.

A CSS-only shared chunk is appended at the end of an entry's `css` list by
Vite without an `imports` edge. `assets` keeps Vite's list order and cannot
recover the original cascade; import shared CSS from the entry's source, set
`build.cssCodeSplit: false`, or keep rules independent of order.

## Integrity

`File.Integrity` is SHA-384 computed by `New` from the exact listed file bytes,
formatted as `sha384-` followed by padded standard base64. It is never read
from the manifest. `New` streams files through the hash and holds no asset
bytes; `Handler` checks bytes against this value at startup.

SRI verifies the element it is attached to: `<script type="module">`,
`<link rel="stylesheet">`, `<link rel="preload">` and
`<link rel="modulepreload">`. It does not transitively verify static `import`
or `import()` inside JavaScript, and `<img>` has no `integrity` attribute.
`Lookup` still exposes an image's integrity for a preload or audit. CSP and
trusting the origin remain part of the boundary.

`html/template` and Libretto may encode `+` in an integrity value as `&#43;`;
the browser decodes the attribute to the same SRI string.

## Serving files

```go
static, err := bundle.Handler(assets.HandlerOptions{})
if err != nil {
	return err
}
```

`Handler` reads every manifest-listed file once at call time, recomputes
SHA-384 and compares it with the value from `New`. A missing or unreadable file
returns `ErrMissingFile`; changed bytes return `ErrIntegrityMismatch`; a nil
bundle returns `ErrInvalidConfig`. These are startup errors before any request
is served. The verified bytes are kept in an unexported map owned by that
handler and requests never touch the `fs.FS` again, so a changed or deleted
`os.DirFS` file does not affect an existing handler. A new `Handler` on the
same bundle is refused until the file is restored or a new bundle is built, and
a handler built before any change keeps serving its verified snapshot.

The handler holds one copy of the sum of listed file sizes in memory. With
`os.DirFS` that is roughly the total size on the heap; with `embed.FS` the
executable already contains one copy, so budget about twice the listed size
across binary and heap. Calling `Handler` twice doubles the snapshot. Small
scripts, styles, fonts and icons fit easily; very large video or audio belong
in `public/`, a CDN or an application handler that streams them.

Rules of the returned handler:

- Only `GET` and `HEAD`; other methods get `405` with `Allow: GET, HEAD`.
- It matches `r.URL.Path` exactly against `basePath + manifest file` paths.
  Only listed files exist in that map, so folder listings, `public/` files
  (`robots.txt`, `favicon.ico`), `.vite/manifest.json`, source maps, dotfiles,
  unknown names, directories and traversal shapes are all `404`.
- Strong `ETag` from the quoted integrity; `http.ServeContent` handles `HEAD`,
  byte ranges (`206`), `If-None-Match` (`304`) and `Content-Length`. No
  `Last-Modified` is sent because bytes are verified rather than trusted by
  date. Range and `304` requests read only the in-memory snapshot and allocate
  only the response, not the file size.
- A fixed extension table gives the same `Content-Type` on every OS:
  JavaScript, CSS, HTML, JSON, SVG/PNG/JPEG/GIF/WebP/AVIF/APNG/BMP/ICO/CUR/JXL
  images, WOFF/WOFF2/TTF/OTF/EOT fonts, MP4/WebM/MOV video,
  OGG/MP3/WAV/FLAC/AAC/Opus/M4A audio, WebVTT (`.vtt`), XML, wasm and text,
  plus `.webmanifest` as `application/manifest+json` and `.pdf` as
  `application/pdf`. Unknown extensions are `application/octet-stream`. Every
  response carries `X-Content-Type-Options: nosniff`.
- The default is `Cache-Control: no-cache` on every listed file, including
  hashed names and look-alike names such as `apple-touch-icon-precomposed.png`.
  The handler never guesses immutable caching from a filename.
  `HandlerOptions{Immutable: true}` opts in to
  `Cache-Control: public, max-age=31536000, immutable` on every listed file.
  Enable it only when the build guarantees a content hash in every listed name:
  otherwise browsers keep a stale URL for a year, pages can mix mismatched
  HTML, script, CSS or images, and a fixed deploy is invisible until the cache
  expires or is purged.
- Prepared `.br` and `.gz` siblings are not served and no `Content-Encoding` or
  `Vary` is added for any `Accept-Encoding` value. Transport compression by a
  server or CDN still decodes to the same bytes and matches SRI.

### Mounting the handler

- **`http.ServeMux` at `/`** works with any base. With `BaseURL: "/"`, mount
  `mux.Handle("/", static)` (or `mux.Handle("GET /", static)`) alongside more
  specific page routes such as `GET /{$}`. With `BaseURL: "/app/"`, mount
  `mux.Handle("/app/", static)` or `"/"`; `ServeMux` passes the full request
  path `/app/assets/...` to the handler and it matches. Mounting `/app/` with
  base `/` does not make the handler answer `/app/assets/...`.
- **`http.StripPrefix`** works only when the path left after stripping is
  still exactly `basePath + manifest file`. `StripPrefix` removes its prefix
  verbatim, so stripping `"/static"` from `/static/assets/a.js` leaves
  `/assets/a.js` and matches a `BaseURL: "/"` handler; stripping `"/static/"`
  leaves `assets/a.js` without its leading slash and returns `404`. Never strip
  the base path itself: with `BaseURL: "/app/"`, `http.StripPrefix("/app", h)`
  turns `/app/assets/a.js` into `/assets/a.js`, which does not match. Use this
  only for an outer proxy prefix that is outside `BaseURL`.
- **CDN base** (`BaseURL: "https://cdn.example/x/"`) makes page URLs absolute
  (`https://cdn.example/x/assets/...`). The handler matches the URL's path on
  whatever host it is mounted: it serves `/x/assets/...` and returns `404` for
  `/assets/...`. Run it on the CDN origin if the CDN pulls from this server, or
  leave it out when a CDN serves the build tree directly; send CORS headers from
  the serving origin and keep `crossorigin="anonymous"` on tags with integrity.
  The handler does not set CORS headers itself.

`public/` files stay the application's responsibility: serve that directory
with `http.FileServerFS` or your own route. No `Files()` method is exported;
lookups by stable key are the public way to get a `File`.

## Deployment and reload

A `*Bundle` is immutable after `New` succeeds. To deploy a new build, upload
the new files before switching pages, keep old hashed files reachable for at
least as long as old pages or clients may request them, and never replace a
hashed filename with different bytes. Construct a new `*Bundle` and handler and
swap them atomically, for example with `atomic.Pointer[*Bundle]`; old and new
bundles and handlers coexist for overlapping requests. Calling `New` does not
mutate an existing bundle, and lookups and concurrent requests are safe under
`-race`.

With a mutable `os.DirFS`, `New` hashes the bytes present at load time. An
already-built handler keeps serving its verified snapshot; calling `Handler`
again on the same bundle after a change or deletion returns
`ErrIntegrityMismatch` or `ErrMissingFile`. Restore the original bytes or build
a new bundle for the new bytes. The package cannot purge a CDN or keep an old
file alive; that remains the deployment's job.

## Errors and startup checks

`Lookup` and `Entry` return `ErrInvalidName`, `ErrReservedName`,
`ErrUnknownName` or `ErrNotEntry`, and never panic, including on a nil
`*Bundle` (which returns `ErrInvalidConfig`). `Handler` on a nil bundle returns
`ErrInvalidConfig` and a nil handler. Resolve every name an application uses
during construction or startup and fail startup on an error rather than
rendering a page with an empty URL; a missing name becomes a startup failure,
not a broken page for a user.

## Examples and module layout

The root package has runnable examples in `example_test.go` for loading
(`ExampleNew`), one file (`ExampleBundle_Lookup`), one entry
(`ExampleBundle_Entry`) and the handler (`ExampleBundle_Handler`).

The complete ADR program lives in the separate `example` module
(`github.com/concertalis/assets/example`). It embeds the probe build with
`//go:embed all:dist`, renders the admin page with both `html/template` and
Libretto v0.2.0 (`views/` is generated by Libretto, `viewmodels/` holds the
typed page data), and serves files through `Bundle.Handler`. Its tests send
real HTTP requests, check that every address in the rendered HTML answers 200,
and compare each integrity attribute with the bytes received. The module uses
a local `replace` for the root module and requires Libretto v0.2.0; the root
module does not import it. `xdrun ci` runs vet, lint, tests, build, security
and docs in every module, including `example`.

## Limits and what is not exported

Not exported: descriptors, graph nodes, a folder scanner, a second manifest
format, a Vite development server, a reload method, a global bundle, prepared
compression variants or long-term cache guessing.
