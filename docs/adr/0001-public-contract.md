# ADR 0001: The Assets public contract

- **Status:** Accepted on 2026-12-27
- **Date:** 2026-12-27
- **Deciders:** Phillarmonic Software (acceptance by the maintainer, Andy)
- **Scope:** the public API of `github.com/concertalis/assets` for v0.1.0:
  loading a frontend build manifest from `fs.FS`, validating names, paths,
  base URLs and files, computing integrity metadata, resolving an entry's
  files, errors, concurrency and the serving guidance an application needs
- **Sources:** probes on Go 1.27.5 with three Vite 8.4.6 builds: the original
  two-entry probe (one lazy import, a shared chunk, CSS and an image), a second
  build `d1` (monorepo keys, virtual modules, a CSS entry and two JS entries)
  and a third build `d2` (HTML entries with nested imports and Vite's own
  generated HTML); Libretto v0.2.0; and a compiling prototype in a temporary
  module outside the repository

## Context

`assets` turns a stable name from a frontend build into the URL of the built
file, its Subresource Integrity value and the other files a page needs. It is
a Go library, not a CLI, and it must not require Node at run time or in its
tests. Its public contract has to stay small enough that the rest of the
ecosystem can depend on it before any implementation exists.

The probe build is the shape the contract has to serve:

```json
{
  "_base-W1erjkBN.css": {
    "file": "assets/base-W1erjkBN.css",
    "src": "_base-W1erjkBN.css"
  },
  "_shared-ByledO34.js": {
    "file": "assets/shared-ByledO34.js",
    "name": "shared"
  },
  "src/admin.js": {
    "file": "assets/admin-B-vnwyjR.js",
    "name": "admin",
    "src": "src/admin.js",
    "isEntry": true,
    "imports": [
      "_shared-ByledO34.js"
    ],
    "css": [
      "assets/base-W1erjkBN.css"
    ]
  },
  "src/lazy.js": {
    "file": "assets/lazy-CwYpS8nK.js",
    "name": "lazy",
    "src": "src/lazy.js",
    "isDynamicEntry": true,
    "imports": [
      "_shared-ByledO34.js"
    ],
    "css": [
      "assets/lazy-DIfF02eI.css"
    ]
  },
  "src/logo.png": {
    "file": "assets/logo-D0rTaHjA.png",
    "src": "src/logo.png"
  },
  "src/main.js": {
    "file": "assets/main-AEXlUhJ2.js",
    "name": "main",
    "src": "src/main.js",
    "isEntry": true,
    "dynamicImports": [
      "src/lazy.js"
    ],
    "css": [
      "assets/base-W1erjkBN.css"
    ],
    "assets": [
      "assets/logo-D0rTaHjA.png"
    ]
  }
}
```

The probe established the facts the decisions below rely on:

| Probe | Result |
|---|---|
| Vite manifest contents | No integrity value. Keys starting with `_` contain a hash and change every build. `file` already starts with `assets/`. |
| Vite `base: '/app/'` | `file` stayed `assets/main-C_fczoMv.js`; the base option changes the URL prefix, not the manifest file path. |
| Shared and lazy files | `src/admin.js` imports `_shared-ByledO34.js`; `src/main.js` only dynamically imports `src/lazy.js`; CSS and assets can be shared by entries. |
| Monorepo and virtual keys | `d1` and `d2` have keys `../../packages/ui/lazy.js` and `virtual:lazy`, both `isDynamicEntry`. These are ordinary Vite keys, not file paths. |
| Stylesheet entry | `d1` has `src/print.css` with `isEntry: true` and `file: assets/print-Bz57l0-g.css`; it has no JavaScript file. |
| Imported CSS and preload order | `d2/admin.html` and `d2/index.html`: Vite writes the entry script first, then `modulepreload` for the imported `_button` chunk, then the imported `button-kMOTQdD0.css`, then the entry's own CSS. Vite 8.4.6's HTML plugin collects both imported chunks and CSS depth-first, imports before the importer (post-order). |
| CSS-only shared chunk | In `d1`, the shared button CSS chunk was removed as a JS chunk; `src/admin.js` and `src/main.js` list their own CSS first and `assets/button-kMOTQdD0.css` last, with no `imports` edge left in the manifest. |
| Embedding | `//go:embed dist` omits `.vite/manifest.json`; `//go:embed all:dist` includes it. |
| Libretto v0.2.0 | A plain string in `src` or `href` works for `https://cdn.example/a/x.js`, `/assets/a&b.js` and `//cdn/x.js`; `integrity`, `crossorigin` and `nonce` are ordinary static attributes; `javascript:` is refused; templates are fragments and reject a doctype. |
| HTML templates | `html/template` and Libretto may encode `+` in an integrity value as `&#43;`; the browser decodes the attribute to the same SRI string. |

## Decision

### 1. Manifests

v0.1.0 reads the Vite manifest JSON schema (the object of entry objects shown
above) from any path in an `fs.FS`. It reads the fields it uses: `file`,
`isEntry`, `isDynamicEntry`, `imports`, `dynamicImports`, `css` and `assets`.
`src` and `name` are informational and ignored; unknown fields are ignored so
a newer Vite release does not break loading. The same small JSON format is the
simple format for an application without a frontend build: a build script or a
hand-written file can provide the same entries, and `Config.Manifest` names it.
There is no second parser and no folder-scanning API in v0.1.0.

The other tools were checked and rejected for v0.1.0:

- **esbuild** writes a metafile with top-level `inputs` and `outputs`, keyed by
  build-graph paths, with no stable logical ID, no CSS list per entry, no
  integrity and a different shape for every output. It is build metadata, not
  an asset manifest.
- **webpack** itself writes statistics (`stats.json`), while the common
  `webpack-manifest-plugin` writes a flat `name -> file` map without the
  imports, dynamic imports, CSS or asset graph a page needs.
- Reading all three formats would add three untested parsers and still leave
  the other bundlers out. A small Vite-compatible manifest keeps one parser
  and one contract; a future adapter or generator can produce it without
  changing this package.

**Reason.** Vite's manifest is the one probed format that already has entries,
static imports, dynamic imports, CSS and assets. Accepting the same shape at
an arbitrary path covers the no-frontend-build case without a new format.
**Rejected alternative:** parsing esbuild's metafile or webpack's stats
natively, or adding a `ScanDir` manifest builder. Scanning a folder cannot
invent stable source names or the static/dynamic CSS graph, and it belongs to
a build tool, not to the runtime package.

### 2. Names, keys and paths

Two different things were called a "name" in the first draft; they have
different rules.

**Manifest keys** are lookup words. A key is never opened as a file and never
becomes part of a URL. A valid key is non-empty valid UTF-8 with no NUL or
other control character (U+0000 to U+001F, U+007F); everything else is
allowed: `/`, `.`, `..`, a leading slash, a backslash, a colon, spaces, `#`,
`?`, `&`, `%` and non-ASCII letters. Vite writes keys such as
`../../packages/ui/lazy.js` for monorepo files outside the project folder and
`virtual:lazy` for plugin modules; both are ordinary and accepted. `New`
validates every manifest key with this rule, and `Lookup` and `Entry` use the
same rule. An invalid manifest key is `ErrInvalidManifest` wrapping
`ErrInvalidName`; an invalid lookup key is `ErrInvalidName` from both
`Lookup` and `Entry`.

Keys starting with `_` are Vite's internal chunk names (for example
`_button-agmw9jWJ.js` or `_base-W1erjkBN.css`). They are valid inside the
manifest and are followed through `imports` and `dynamicImports`, but they are
not stable user names: their key contains a hash that changes on every build.
`Lookup` and `Entry` return `ErrReservedName` for any key starting with `_`,
even if the key exists; the manifest validation still accepts it.

**File paths** are the values of `file`, `css`, `assets` and
`Config.Manifest`. They are relative slash-separated paths that are opened in
the `fs.FS` and appended to the base URL. A valid file path is non-empty valid
UTF-8, has no leading or trailing `/`, no empty segment, no `.` or `..`
segment, no backslash, no colon (so no URL scheme or Windows drive) and no NUL
or control character. A percent sign is an ordinary file-name character, not
encoded text; section 4 gives the rule and the URL escaping. Invalid file
paths are `ErrInvalidManifest` wrapping `ErrInvalidFile` (or `ErrInvalidConfig`
for `Config.Manifest`).

Users get stable keys from source paths and Vite input names:

- an entry script is its Vite input name, such as `src/main.js`, or an HTML
  entry such as `admin.html` or `index.html`;
- an image or other imported asset is its source path when Vite emits an entry
  for it, such as `src/logo.png`;
- a stylesheet entry is its Vite input name, such as `src/print.css`; its file
  is returned in `Styles`, not in `Script` (section 7);
- an entry's CSS is reached through `Entry(name).Styles`, not through the
  hashed `assets/base-W1erjkBN.css` filename;
- a dynamic entry outside the project folder or from a plugin can be looked up
  by its manifest key, such as `../../packages/ui/lazy.js` or `virtual:lazy`;
- `File.Path` exposes the hashed output path for diagnostics and serving.

**Reason.** A key is only a word to look up; refusing traversal-shaped keys
stopped ordinary monorepo and plugin builds (`d1` failed `New` on
`../../packages/ui/lazy.js` although no key is ever opened). File paths stay
strict because they do reach the `fs.FS` and the URL. `_` keys remain reserved
because a page that depends on a hashed internal key breaks on every build.
**Rejected alternative:** applying path rules to keys, or allowing `_` lookups
because the key is technically present. Restricting keys to ASCII identifiers
was also rejected because Vite keys are module IDs, not file names.

### 3. Loading

The public entry point is:

```go
func New(cfg Config) (*Bundle, error)
```

`Config.FS` is required. The other zero values select defaults:

| Field | Default | Meaning |
|---|---|---|
| `Manifest` | `.vite/manifest.json` | manifest path in `FS` |
| `BaseURL` | `/` | public mount prefix, matching Vite's `base` |
| `MaxManifestBytes` | `4 << 20` | maximum manifest size in bytes |
| `MaxEntries` | `4096` | maximum number of manifest entries |

`New` reads the manifest with a bounded read, decodes it with
`encoding/json/v2` (which rejects duplicate object member names, top-level and
nested), validates every key, every file path and every cross-reference, checks
that every listed file exists and is not a directory, and hashes every listed
file with SHA-384 while streaming it from `FS`. Ordinary builds including
`d1` (monorepo keys, virtual modules, a CSS entry) and `d2` (HTML
entries) load without special cases. Nothing is lazy after `New` returns. A
negative limit is `ErrInvalidConfig`.

For an embedded Vite build, the right directive is `//go:embed all:dist`,
followed by `fs.Sub(embedded, "dist")`. `//go:embed dist` skips the directory
starting with `.` and therefore loses `.vite/manifest.json`; the prototype
tests both directives and confirms that plain `embed` fails `New` with
`ErrMissingManifest` while `all:dist` succeeds. `//go:embed
dist/.vite/manifest.json` is an alternative for the manifest alone, but it
does not include files whose names start with `_` if a build produces any;
`all:dist` includes both hidden and underscore names.

Every error is returned by `New` before a server starts:

| Condition | Error |
|---|---|
| nil `FS`, negative limit, invalid `Manifest` config path | `ErrInvalidConfig` |
| manifest missing (`fs.ErrNotExist` also matches) | `ErrMissingManifest` |
| manifest larger than `MaxManifestBytes` | `ErrManifestTooLarge` |
| broken JSON, wrong JSON shape, empty manifest, missing `file`, unknown import key | `ErrInvalidManifest` |
| duplicate key at any object level | `ErrDuplicateName` |
| more than `MaxEntries` entries | `ErrTooManyEntries` |
| invalid manifest key (empty, invalid UTF-8, control character) | `ErrInvalidManifest` wrapping `ErrInvalidName` |
| invalid `file`, `css` or `assets` path | `ErrInvalidManifest` wrapping `ErrInvalidFile` |
| listed file absent (`fs.ErrNotExist` also matches), a directory, or unreadable | `ErrMissingFile` |
| invalid `BaseURL` | `ErrInvalidBaseURL` |

**Reason.** All failures happen once at startup, and a `*Bundle` that exists
is complete and hashed. Streaming the hash avoids holding whole asset files in
memory. **Rejected alternative:** lazy loading or hashing at first request; a
missing file or bad manifest would then become a request-time failure.

### 4. Paths

Every manifest `file`, `css` and `assets` path is treated as untrusted input
even though a build produced it. The path rules are:

- `../`, `.`/`..` segments, a leading or trailing `/`, an empty segment, a
  backslash, a colon (including a scheme such as `https://`, `javascript:` or
  a Windows drive), NUL and other control characters are rejected;
- `%` is an ordinary file-name character. File paths are not percent-encoded
  text and are not decoded or rejected for having a literal percent sign:
  `assets/100%.png` is valid. A path named `assets/%2e%2e.png` is also just a
  literal file name (when it exists in the `fs.FS`), not an encoded dot;
- `path` is not cleaned or repaired. A bad path is an `ErrInvalidFile` error,
  never a silently normalized file.

URLs are made by copying the parsed base URL and appending the validated file
path to its `Path`, then calling `URL.String()`. Slashes remain separators;
spaces become `%20`, `#` becomes `%23`, `?` becomes `%3F`, `%` becomes `%25`,
non-ASCII letters become UTF-8 percent-encoding and `&` stays an ordinary path
character. For example, the manifest entry:

```json
{"src/logo #1?.é.png":{"file":"assets/logo #1?.é&x.png"}}
```

with base `/app/` produces:

```text
/app/assets/logo%20%231%3F.%C3%A9&x.png
```

`assets/100%.png` produces `/assets/100%25.png`, and the literal file name
`assets/%2e%2e.png` produces `/assets/%252e%252e.png`. A request for
`/assets/%2e%2e.png` decodes once to `/assets/..png` and does not match; the
Handler in section 10 matches the decoded request path exactly against the
manifest-listed paths, so it neither decodes twice nor treats any path as a
filesystem traversal.

**Reason.** File names are bytes on disk, not URL-encoded text; the first draft
rejected a legal `%` and refused `assets/100%.png`. `url.URL.String` escapes
the literal percent sign, so the browser and server see the same file name
while traversal shapes (literal `.` and `..` segments, backslashes, schemes)
are still refused. **Rejected alternative:** treating percent escapes in a
manifest path as encoded text and rejecting malformed or `%2e` sequences, or
trusting Vite output and calling `path.Clean`, or using `url.PathEscape` on the
whole path (it would escape the `/` separators and break the URL).

### 5. Base URL and CDN

`BaseURL` is the application's public mount prefix, the same value as Vite's
`base` option. Its default is `/`, not `/assets/`: the manifest `file` already
begins with `assets/`, so joining `/` with `assets/main-AEXlUhJ2.js` produces
`/assets/main-AEXlUhJ2.js`, matching the URL users expect.

| `BaseURL` | URL for `assets/main-AEXlUhJ2.js` |
|---|---|
| `/` (default) | `/assets/main-AEXlUhJ2.js` |
| `/app/` | `/app/assets/main-AEXlUhJ2.js` |
| `/assets/` | `/assets/assets/main-AEXlUhJ2.js` |
| `https://cdn.example/x/` | `https://cdn.example/x/assets/main-AEXlUhJ2.js` |

The `/assets/` row is intentional: passing a directory that already ends in
`assets` adds it to the manifest's own `assets/` path. To match Vite's base,
pass the same value to both places. The probe with `base: '/app/'` confirmed
that Vite leaves `file` as `assets/...`, so `assets` cannot infer the prefix
from the manifest; the caller supplies it.

A valid base URL is either:

- an absolute path beginning with `/`, not beginning with `//`, ending with
  `/`; or
- an absolute `http` or `https` URL with a non-empty host, a path beginning
  and ending with `/`, and no userinfo, query or fragment. The error for a
  value with `@`, `?` or `#` does not repeat the value, because these parts can
  hold credentials and startup errors are logged.

It rejects backslashes, control characters, empty path segments and dot
segments. A relative base (`./`, `app/`), a protocol-relative base
(`//cdn.example/x/`), another scheme (`ftp:`), and a base without a trailing
`/` are `ErrInvalidBaseURL`. Joining is always base path plus `file`; the
result is an absolute path or absolute URL, never dependent on the current
page URL.

For a cross-origin base, the serving host must send CORS headers (for example
`Access-Control-Allow-Origin: *`) and the page must put
`crossorigin="anonymous"` on script and link elements that carry integrity.
Always emitting `crossorigin="anonymous"` in the example works for same-origin
and CDN URLs. The package Handler (section 10) matches the URL path made by
this join: with `/app/` it serves `/app/assets/...`; with
`https://cdn.example/x/` it serves the path `/x/assets/...` on whatever host
it is mounted (the host is the CDN's or the application's).

**Reason.** One explicit prefix with one join rule is predictable, and the
probe proves the manifest does not carry Vite's base. **Rejected
alternative:** detecting Vite's base from the build or accepting relative
bases. A manifest is a build artifact relative to its output directory; a
relative URL would change meaning with the page path.

### 6. Integrity

The integrity algorithm is SHA-384, written as `sha384-` followed by standard
base64 with padding. `New` computes it from the exact bytes of every listed
file opened from `Config.FS`, using `crypto/sha512.New384` and streaming. It is
not read from the manifest: the probe manifest has no integrity field, and a
manifest-supplied value could disagree with the file that will be served.
Every `File` carries its value.

A file served byte-for-byte from the same build matches its integrity. A CDN
that recompresses with `Content-Encoding: br` or `gzip` still serves the same
decoded bytes, so SRI matches after decoding. A CDN or proxy that minifies,
rewrites, transcodes or serves a stale different file changes the bytes and
the browser refuses the resource; that is the purpose of SRI, not a bug to
work around. A cross-origin request with integrity must use CORS and
`crossorigin="anonymous"` (or `use-credentials`); without it browsers refuse
the no-cors integrity request.

The package Handler reads every listed file once when `Handler` is called,
recomputes SHA-384 and compares it with the value computed by `New`; if a file
changed or disappeared since `New` (possible with `os.DirFS`), `Handler`
returns an error at startup and no handler (section 10). After that the
handler serves those verified bytes from memory, so a later filesystem change
does not change what the handler serves.

**What SRI does not cover.** The `integrity` attribute verifies the element
it is on: `<script>` (including module scripts) and `<link>` with
`rel="stylesheet"`, `rel="preload"` or `rel="modulepreload"`. It does not
transitively verify a static `import` or `import()` inside JavaScript: those
fetches have no integrity metadata from the entry's attribute, even when the
imported chunk has its own integrity value in `Entry.Preloads`. Import maps
have an `integrity` key for module URLs, but browser support varies and v0.1.0
does not generate import maps or promise transitive integrity. An `<img>`
element has no `integrity` attribute either; `Lookup` still returns the
image's `Integrity` for a `<link rel="preload" as="image">`, a `fetch` check or
a server-side audit, but the image tag cannot enforce it. CSP and trusting the
origin remain part of the boundary.

**Reason.** SHA-384 is the SRI specification's recommended hash, is supported
by browsers and has a compact value; computing it from our own bytes is
honest about what the server holds. **Rejected alternative:** trusting a
manifest's `integrity` field if a tool adds one, SHA-256 (weaker for no useful
size gain), and promising to verify module imports through the entry's
attribute.

### 7. What a page needs

`Entry(name)` returns plain data and no HTML:

```go
type Entry struct {
    Script   File // zero File for a stylesheet entry
    Styles   []File
    Preloads []File
    Assets   []File
}
```

An entry whose `file` has a `.css` extension (case-insensitive) is a
**stylesheet entry**: `Entry("src/print.css")` in `d1` has `Script` equal to the
zero `File{}` (its `URL`, `Path` and `Integrity` are empty) and its own CSS
file in `Styles`. Any other entry has its `file` in `Script`. A template emits
a `<script>` tag only when `Script.URL` is non-empty.

Resolution is deterministic and follows Vite 8.4.6's own dependency-first
(post-order) order:

1. If the entry is not a stylesheet entry, `Script` is the entry's own `file`.
2. Walk the entry and its static `imports` depth-first in the order of each
   manifest `imports` array; for a node, visit its imports first and process
   the node itself after them. Mark a node visited before recursion; a node
   already visited is skipped, so a cycle terminates.
3. After a node's imports, append the node's `css` files in manifest order to
   `Styles`, skipping a file path already present (first occurrence wins). For
   a stylesheet entry, its own `file` is the node's own CSS, after any
   imported CSS. Imported CSS therefore comes first and the importer's own CSS
   last.
4. After a node's imports, for a node other than the entry, append the node's
   `file` to `Preloads`, skipping a file already present. This matches Vite's
   `modulepreload` order: dependencies before the chunk that imports them.
5. After a node's imports, append the node's `assets` files in manifest order
   to `Assets`, skipping duplicates. The `assets` list has no HTML tag order in
   Vite; the same dependency-first order is used.
6. Never traverse `dynamicImports` for the initial page: a lazy chunk, its CSS
   and its assets are not in `Script`, `Styles`, `Preloads` or `Assets`.
   Looking up a dynamic entry directly with `Entry("src/lazy.js")` or
   `Entry("virtual:lazy")` is allowed because it has `isDynamicEntry`.
7. Each returned slice is a fresh copy, so a caller cannot mutate the bundle
   through a result.

**Order evidence.** The tests compare `Entry` with the HTML Vite wrote in
`d2/admin.html` and `d2/index.html`: script entry first, then `modulepreload`
for the imported `_button-agmw9jWJ.js`, then the imported
`button-kMOTQdD0.css`, then the entry's own CSS (`admin-Ix2VQK1Y.css` or
`index-CCv7Ig94.css`). For the probe build, `Entry("src/admin.js")` has script
`assets/admin-B-vnwyjR.js`, style `assets/base-W1erjkBN.css` and preload
`assets/shared-ByledO34.js`. For `d2`, the order decides the cascade:
`button.css` sets `.b{color:red}` and `admin.css` sets `.b{color:blue}`; with
imported CSS first the button is blue as in Vite's page.

**The CSS-only chunk limit (`d1`).** When Vite removes a chunk that held only
CSS, it appends that CSS at the end of the entry's own `css` list and leaves no
`imports` edge in the manifest. In `d1`, `src/admin.js` and `src/main.js` list
their own CSS first and `assets/button-kMOTQdD0.css` last even though the
button stylesheet was imported. The manifest no longer says which CSS was
imported, so `assets` keeps the list order (`admin` then `button` for `admin`)
and cannot repair it; reversing the list would break builds where an entry
lists own CSS first legitimately. An application that needs a particular
cascade in this case should not rely on the order of a shared CSS-only chunk:
import the shared stylesheet from the entry's own CSS/source so Vite combines
it in source order, configure the build so CSS is not split into that chunk
(for example Vite's `build.cssCodeSplit: false`, giving one CSS file per HTML
entry), or make the rules independent of load order, and check the resulting
computed styles. This is a limit of Vite's manifest, not something `assets`
can recover.

The template in Libretto v0.2.0 is a fragment (templates are fragments and a
doctype is rejected):

```lbt
@import viewmodels.Page
@template Assets(page: Page)
@for style in page.Entry.Styles
<link rel="stylesheet" href="{{ style.URL }}" integrity="{{ style.Integrity }}" crossorigin="anonymous">
@end
@for preload in page.Entry.Preloads
<link rel="modulepreload" href="{{ preload.URL }}" integrity="{{ preload.Integrity }}" crossorigin="anonymous">
@end
<img src="{{ page.Logo.URL }}" alt="Logo">
@if page.Entry.Script.URL != ""
<script type="module" src="{{ page.Entry.Script.URL }}" integrity="{{ page.Entry.Script.Integrity }}" crossorigin="anonymous" nonce="{{ page.Nonce }}"></script>
@end
```

The same page in `html/template` is a complete document:

```html
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Assets example</title>
{{range .Entry.Styles}}<link rel="stylesheet" href="{{.URL}}" integrity="{{.Integrity}}" crossorigin="anonymous">
{{end}}{{range .Entry.Preloads}}<link rel="modulepreload" href="{{.URL}}" integrity="{{.Integrity}}" crossorigin="anonymous">
{{end}}</head>
<body>
<img src="{{.Logo.URL}}" alt="Logo">
{{if .Entry.Script.URL}}<script type="module" src="{{.Entry.Script.URL}}" integrity="{{.Entry.Script.Integrity}}" crossorigin="anonymous" nonce="{{.Nonce}}"></script>{{end}}
</body>
</html>
```

For a stylesheet entry (`Script.URL == ""`) both templates omit the `<script>`
tag and still write the stylesheet link from `Styles`; neither writes
`<script src="...css">`. The Libretto v0.2.0 condition above is compiled and
tested against `Entry("src/print.css")`.

Both templates receive only plain strings from `assets`. A plain string in
`src` or `href` is enough; no trusted URL wrapper is introduced by `assets`.
`crossorigin="anonymous"` is always present in these templates so the same
markup works on the default origin and on a CDN.

**CSP nonce.** `assets` does not create nonces. The application generates a
fresh unpredictable nonce per response (for example 16 random bytes encoded as
base64url), puts it in the response header
`Content-Security-Policy: default-src 'self'; script-src 'self' 'nonce-…'; …`,
and passes it as the plain string `Page.Nonce`. The template writes it as a
static attribute `nonce="{{ .Nonce }}"`, which is escaped in the attribute
context like any other string. The page response should not be cached with a
reused nonce; the example sends `Cache-Control: no-store`. For a CDN page,
add the CDN origin to the relevant CSP directives (`script-src`, `style-src`,
`img-src`).

**Reason.** One deterministic traversal produces every file a page needs,
with duplicates removed and cycles safe. Plain data lets every template engine
escape in its own context. **Rejected alternative:** returning HTML from
`assets` (it would duplicate Libretto and `html/template`, and could not know
the application's nonce or CSP), or following `dynamicImports` eagerly (it
would load the lazy chunk on every page).

### 8. Unknown names

Lookups return an error; there is no hidden global registry of application
names in v0.1.0. `Lookup(name)` and `Entry(name)` use the same key rule and
return a zero value and one of:

- `ErrInvalidName` for an invalid key (empty, invalid UTF-8 or a control
  character);
- `ErrReservedName` for a name starting with `_`;
- `ErrUnknownName` when no manifest entry has that name;
- `ErrNotEntry` when `Entry` is called on a stable name that is neither
  `isEntry` nor `isDynamicEntry` (for example an image).

They never panic, including on a nil `*Bundle` (which returns
`ErrInvalidConfig`); `(*Bundle).Handler` on a nil bundle returns
`ErrInvalidConfig` and a nil handler rather than panicking. `New` already verifies every reference inside the
manifest (import keys, `css` files, `assets` files, entry files), so a valid
bundle cannot have a dangling internal edge. The application is responsible
for resolving every name it uses during construction or startup, before it
serves requests, and failing startup on an error. Handlers should carry the
resolved `assets.Entry` and `assets.File` values or resolve during setup; they
must not ignore a lookup error and render a page with an empty URL. That makes
a missing name a startup failure with an error, not a broken page for a user.

**Reason.** Only the application knows which names its pages use; a lookup
error at startup is immediate and explicit. **Rejected alternative:** a
manifest cannot check the application's usage, and a lookup at request time
that logs and continues would still deliver a broken page. Panicking in a
handler is also unacceptable.

### 9. Development

v0.1.0 does **not** support the Vite development server. In development there
is no manifest and Vite serves transformed modules over its own server; a
development URL is not a built file with a content hash. `Config` has no dev
server URL, no dev mode flag and no auto-detection, so there is no switch that
can accidentally be enabled in production. `assets` opens no network
connection and starts no process; it only reads the `fs.FS` it is given.

An application that wants Vite's dev server uses Vite's own HTML transform or
a dev-only template/build-tag/proxy outside `assets`, with fixed development
paths such as `/@vite/client` and `/src/main.js`. Production code always
constructs a bundle from a manifest and fails startup if the manifest is
missing. A future dev adapter, if ever wanted, belongs in a separate optional
module or behind an explicit development-only type, not in this configuration.

**Reason.** A dev mode that silently fetches from another server would put
network I/O and production misconfiguration risk into a pure asset metadata
library. **Rejected alternative:** a `DevServerURL` field that proxies or
serves dev paths; it is impossible to make its accidental production use as
safe as simply not shipping it.

### 10. Serving files

v0.1.0 **includes a small HTTP handler** in the root module:

```go
type HandlerOptions struct {
    Immutable bool // explicit opt-in; false is the safe default
}

func (b *Bundle) Handler(opts HandlerOptions) (http.Handler, error)
```

`net/http` is part of the standard library, so the dependency rule is not a
reason against it. The handler serves only the files the manifest lists; the
bundle already knows every one of them and their SHA-384 integrity values.

**Read once at startup, not per request.** Calling `Handler` reads each listed
file from `Config.FS` once, checks its bytes against the `File.Integrity`
computed by `New`, and keeps the verified bytes in memory for the life of the
handler. A missing or unreadable file returns `ErrMissingFile`; bytes that no
longer match return `ErrIntegrityMismatch`; both are startup errors from
`Handler`, before any request is served. Requests then serve exactly the bytes
that were hashed and never touch `fs.FS` again, so a changed or deleted
`os.DirFS` file does not matter to an already-built handler and a new handler
is refused until the file is restored or a new bundle is built. This is the
reason for the returned error rather than a 500 per request: the check and the
cost happen once, at startup. Applications that never call `Handler` pay no
memory cost for the files; `New` still hashes by streaming.

**Memory cost.** The handler holds one in-memory copy of the sum of all
manifest-listed file sizes, including files reachable only through internal
chunks, entries or `assets` lists. With `os.DirFS` that is roughly the total
listed size in the heap. With `embed.FS` the files are already embedded in the
executable, and the handler adds a second copy in the heap, so budget about
twice the listed size across binary and heap (for example a 60 MB listed file
means about 60 MB in the binary plus about 60 MB of heap once `Handler` is
called). There are no per-request copies and no compressed variants in memory.
Small scripts, styles, fonts and icons fit comfortably; very large media
(video, large audio, multi-megabyte images) belong in `public/`, a CDN or an
application handler that streams them, not in the manifest-listed set passed
to this Handler. Calling `Handler` twice builds two independent snapshots and
doubles that memory, so call it once and mount the returned handler.

Its rules are:

- only `GET` and `HEAD`; other methods get `405` with `Allow: GET, HEAD`;
- it matches `r.URL.Path` (decoded once by `net/http`, with no second decode
  and no filesystem path construction) exactly against the map from public URL
  path (`basePath + manifest file path`) to a manifest-listed `File`. Only
  listed files exist in that map, so folder listings, `.vite/manifest.json`,
  source maps, dotfiles, `public/` files such as `robots.txt` and
  `favicon.ico`, unknown names, directory paths and traversal shapes all get
  `404`; there is no blocked-name list because no unlisted name can match.
  A literal percent name such as `assets/100%.png` matches the request
  `/assets/100%25.png`;
- `Handler` reads and verifies the listed files once when it is called (see
  above) and serves the in-memory verified snapshot. It never serves bytes
  that differ from the content that was hashed; a changed or missing file is
  an error from `Handler`, not a per-request 500. Range requests and `304`
  answers read only the in-memory bytes, never the file again, and a
  concurrent burst of small range requests allocates only the response, not
  the file size;
- explicit extension-to-`Content-Type` table instead of OS MIME files, so
  `.js`, `.css`, `.png` and others are the same on Linux, macOS and Windows,
  with `application/octet-stream` for an unknown extension. It covers the
  types Vite treats as assets by default: the existing scripts, styles, HTML,
  JSON, images (`.svg`, `.png`, `.jpg`/`.jpeg`/`.jpe`, `.jfif`, `.pjpeg`,
  `.pjp`, `.gif`, `.webp`, `.avif`, `.apng`, `.bmp`, `.ico`, `.cur`, `.jxl`),
  fonts (`.woff`, `.woff2`, `.ttf`, `.otf`, `.eot`), video (`.mp4`, `.webm`,
  `.mov`), audio (`.ogg`, `.mp3`, `.wav`, `.flac`, `.aac`, `.opus`, `.m4a`),
  WebVTT (`.vtt`), XML, wasm and text, plus `.webmanifest` as
  `application/manifest+json` and `.pdf` as `application/pdf`;
  `X-Content-Type-Options: nosniff` on every response;
- a strong ETag `"sha384-..."` made from `File.Integrity`; `http.ServeContent`
  supplies `HEAD`, byte ranges (`206`), `If-None-Match` (`304`) and
  `Content-Length`; no `Last-Modified` is sent because the bytes are verified
  rather than trusted by date;
- `Cache-Control: no-cache` on every listed file by default, so a cache
  revalidates and gets a cheap `304` from the ETag. The handler never guesses
  immutable from a filename: `apple-touch-icon-precomposed.png`,
  `app-manifest.json` and `my-component-library.js` all look like hashed names
  to a pattern, and Vite can be configured to write names without a hash
  (`entryFileNames` and `assetFileNames` are configurable; the default includes
  a hash). Long caching is an explicit opt-in:
  `b.Handler(assets.HandlerOptions{Immutable: true})` sends
  `Cache-Control: public, max-age=31536000, immutable` on every listed file.
  The flag lives on `HandlerOptions` rather than `Config` because it changes
  only how the HTTP handler labels responses, not what the bundle loads or
  resolves; an application that uses only `Lookup`/`Entry` never sees it, and
  the call site makes the declaration visible next to the handler. Switching
  it on without hashed names is a hazard: a browser will keep an old URL for
  a year without asking again, so a page can run mismatched HTML, script, CSS
  or images, and a fixed deploy is invisible until the cache expires or is
  purged. Turn it on only when the build configuration guarantees that every
  manifest-listed file name contains a content hash (Vite's default
  `entryFileNames` and `assetFileNames`); a deployment can also add a CDN or
  its own cache policy outside the handler;
- no prepared `.br` and `.gz` files in v0.1.0. The handler serves the original
  bytes only; a `.br` or `.gz` sibling is not listed in the manifest and gets
  `404`, and no `Content-Encoding` is set. Compression at the transport layer
  (a server or CDN gzip/br encoding the same decoded bytes) still matches SRI.
  Prepared variants need correct `Accept-Encoding` parsing (case-insensitive
  tokens, `q=0` refusals, wildcard rules), representation-specific ETags and
  `Vary`, and a stale variant breaks integrity; that is more than a small
  v0.1.0 handler should carry. An application or CDN that needs prepared
  variants can serve them outside this handler;
- files from `public/` (`robots.txt`, `favicon.ico` and the rest) stay the
  application's work, with `http.FileServerFS` over the public directory or
  its own route and code. The Handler does not serve them and does no
  directory listing.

**The file list is internal.** The handler needs the bundle's file map
internally and uses it directly. No `Files()` method is exported in v0.1.0:
an application already owns the build tree `fs.FS` it passed to `New` (or the
build output directory) for uploading or auditing, and a list limited to
manifest-listed files would omit `public/` files and build metadata such as
maps, which would make it a misleading upload list. Lookups by stable key are
the public way to get a `File`. If an application later needs the list, an
additive `Files() []File` can be proposed in another ADR.

**Compared with leaving the handler out.** The first draft left serving to the
application and claimed it cost "one small tested handler". The example was
about 190 lines and had two faults in the first example's code: `isHashed` answered true
for `apple-touch-icon-precomposed.png`, `app-manifest.json` and
`my-component-library.js`, so browsers would cache them for a year; and
`acceptsEncoding("br;q=0, *", "br")` answered true, `br;Q=0` was read as
accepted and `BR` was read as refused. Every application would repeat those
subtleties. A package handler is much smaller because it serves only the
manifest's listed files and verifies the integrity the bundle already
computed; it also makes "serve only hashed bytes" a single tested contract
rather than example code. Public-file policy, CDN cache lifetime, prepared
compression variants and large-media serving stay outside it. Applications
call `h, err := b.Handler(assets.HandlerOptions{})`, fail startup on the error,
mount `mux.Handle("/", h)` under their page mux and serve `public/`
separately. **Rejected alternative:** leaving the handler out (the
old example's faults), or shipping one that guesses cache policy from file
names or negotiates prepared encodings.

### 11. Deployment

A deployment may run old and new versions at the same time. `assets` cannot
keep an old file alive or purge a cache; it guarantees only that one
`*Bundle` came from one manifest and one `fs.FS`, and that every URL it returns
carries the integrity of the bytes it hashed. Vite's default output names
contain a content hash, but Vite can be configured to write names without one,
so the handler's safe default is `Cache-Control: no-cache`; long immutable
caching is an explicit `HandlerOptions{Immutable: true}` opt-in, right only when
the build configuration guarantees hashes in every name. The operator must:

- upload the new build's files before switching pages to the new bundle;
- keep the old build's hashed files reachable, at the same URLs, for at least
  as long as old pages or clients may request them (in-flight HTML responses,
  open tabs, cached pages and service workers);
- never replace a hashed filename with different bytes, which would break
  both immutable caching and integrity;
- coordinate HTML/template changes with the asset set (new pages get the new
  bundle; old pages keep using the old one), and keep both the old and new
  bundles available during the overlap, for example by serving both content-
  hashed sets from one stable origin or versioned origin/server;
- avoid purging new hashed names (they are new URLs) and plan rollback by
  keeping the previous set.

The package can fail startup for a missing manifest or missing file, can
hash what it has and can refuse a `Handler` whose files changed since `New`;
it cannot change deployment history. **Reason.** This is a
hosting concern, not a library concern. **Rejected alternative:** a built-in
asset server or retention manager in v0.1.0; it would not know the
deployment's storage anyway.

### 12. Reload and concurrency

`*Bundle` is immutable after `New` succeeds. `New` performs all validation,
file existence checks and hashing before returning; there is no reload method
and no mutation during `Entry`, `Lookup` or `Handler`. A bundle is safe for
many concurrent requests: lookups only read prebuilt maps and never write
shared state. `Handler` reads each listed file once at call time, verifies it
against the hash from `New` and stores the bytes in a read-only snapshot; after
that it performs no filesystem I/O, writes no shared state and keeps no
request state, so any number of range, `304`, `GET` and `HEAD` requests can run
concurrently under `-race`. Returned `Entry` slices are newly allocated on
every call, so caller mutation cannot race with another caller or mutate the
bundle. `File` values contain immutable strings. To deploy a new build,
construct a new `*Bundle` (and a new handler) and swap the application's
pointer atomically (for example with `atomic.Pointer`); old and new bundles
and their handlers can coexist for overlapping requests. Changing the
underlying `fs.FS` contents after `New` is not supported: the hashes describe
the bytes at load time. With a mutable `os.DirFS`, a handler already built
keeps serving its verified snapshot; calling `Handler` again on the same
bundle after a change or deletion returns `ErrIntegrityMismatch` or
`ErrMissingFile` instead of serving bytes that no longer match. Restore the
original bytes, or construct a new bundle for the new bytes. **Reason.**
Startup-only work gives race-free metadata, fail-fast validation and a
constant-cost handler whose bytes were verified once. **Rejected alternative:**
lazy hashing with mutable maps would need locks and could turn a file change
into a stale `File` value; per-request reading and hashing made every request
pay the file size; serving unverified bytes after `New` would break the
integrity promise.

### 13. Dependencies

The standard library is enough. The root module requires no third-party
module and in particular does not need `contracts`: there is no shared
cross-component schema in this contract yet, and adding one only for
constants would make every application download it. The prototype uses only
`bytes`, `crypto/sha512`, `encoding/base64`, `encoding/json/v2`,
`encoding/json/jsontext`, `errors`, `fmt`, `io`, `io/fs`, `net/http`,
`net/url`, `path`, `sort`, `strings`, `time` and `unicode/utf8`. `net/http`
is part of the standard library, so the tiny Handler adds no dependency; it
uses no Node, no JavaScript runtime, no network connection of its own and no
reflection. If a descriptor or contract schema is introduced later, it goes
through another ADR; `contracts` remains an allowed direct dependency but is
not imported in v0.1.0.

**Reason.** Small dependency-free root module matches the ecosystem rule and
lets every Go application use it without a bundler toolchain; including the
small verified Handler in the standard-library-only root avoids unsafe
copy-paste serving code in every application. **Rejected alternative:**
importing `contracts` for constants, adding a JS parser or Vite runner to read
richer manifests, or leaving the handler out after the first example failed.

### 14. Libretto and the intelligence graph

Before running, a tool can check:

- the manifest JSON syntax, shape, names, paths, references and file
  existence through the same `New` validation at build/startup time;
- names used as compile-time constants in Go calls (for example
  `b.Entry("src/main.js")`) if an analyzer has the manifest as an input and
  can resolve the literal; it could report an unknown name before deployment;
- Libretto's type checking of the template data: `Page.Entry`,
  `Page.Logo` and `Page.Nonce` are typed fields, URL fields go into URL
  positions, and the static `nonce` attribute is typed as an attribute value;
- the CSP header's nonce shape and the presence of an integrity attribute in
  the template source, if an application linter checks it.

What cannot be known statically:

- manifest names built at runtime, from configuration, loops or databases;
- the Vite manifest until the frontend build has produced it, and the final
  hashed filenames and integrity until the files exist;
- whether the application remembers to call every lookup at startup (a
  template can receive a `Page` whose values were never checked against the
  manifest);
- CDN behavior, CORS headers, prepared `.br`/`.gz` freshness, or a future
  browser's import-map integrity support;
- nonce values, which must be per response and random.

Descriptors are not part of v0.1.0. A future descriptor could export the
manifest names and entries to the intelligence graph, but it is left out
until the contract is accepted. **Reason.** Claiming compile-time proof of
runtime manifest compatibility would misrepresent what a library can know.
**Rejected alternative:** a reflection-based descriptor in v0.1.0.

## Public API

Package `assets`, module `github.com/concertalis/assets`. Every exported
identifier in v0.1.0 is listed here.

```go
package assets

const (
    DefaultManifestPath     = ".vite/manifest.json"
    DefaultBaseURL          = "/"
    DefaultMaxManifestBytes int64 = 4 << 20
    DefaultMaxEntries       = 4096
)

var (
    ErrInvalidConfig    = errors.New("assets: invalid configuration")
    ErrMissingManifest  = errors.New("assets: manifest not found")
    ErrManifestTooLarge = errors.New("assets: manifest too large")
    ErrInvalidManifest  = errors.New("assets: manifest is invalid")
    ErrDuplicateName    = errors.New("assets: duplicate manifest key")
    ErrTooManyEntries   = errors.New("assets: too many manifest entries")
    ErrInvalidName      = errors.New("assets: invalid asset name")
    ErrInvalidFile      = errors.New("assets: invalid asset file path")
    ErrMissingFile      = errors.New("assets: listed asset file is missing")
    ErrIntegrityMismatch = errors.New("assets: asset file does not match manifest integrity")
    ErrInvalidBaseURL   = errors.New("assets: invalid base URL")
    ErrReservedName     = errors.New("assets: internal chunk name cannot be looked up")
    ErrUnknownName      = errors.New("assets: unknown asset name")
    ErrNotEntry         = errors.New("assets: asset is not an entry")
)

type Config struct {
    FS               fs.FS
    Manifest         string
    BaseURL          string
    MaxManifestBytes int64
    MaxEntries       int
}

type File struct {
    Path      string
    URL       string
    Integrity string
}

type Entry struct {
    Script   File // zero File for a stylesheet entry
    Styles   []File
    Preloads []File
    Assets   []File
}

type Bundle struct { /* opaque, immutable after New; file list unexported */ }

type HandlerOptions struct {
    Immutable bool // all listed names contain a build hash; off by default
}

func New(cfg Config) (*Bundle, error)
func (b *Bundle) Lookup(name string) (File, error)
func (b *Bundle) Entry(name string) (Entry, error)
func (b *Bundle) Handler(opts HandlerOptions) (http.Handler, error)
```

`File.Path` is the slash-separated output path relative to the build output
root (the same string as the manifest `file`). `File.URL` is the base-joined
URL. `File.Integrity` is `sha384-…`. `Entry.Script` is the zero `File` for a
stylesheet entry; its stylesheet is in `Styles`. `New` returns the sentinel
errors listed in section 3, with contextual detail wrapped around them;
`Lookup` and `Entry` return the sentinel errors listed in section 8.
`errors.Is` works for every sentinel and for `fs.ErrNotExist` where a file is
missing. `Handler` reads and verifies every listed file once at call time,
returning `ErrInvalidConfig` for a nil bundle, `ErrMissingFile` for a missing
or unreadable file and `ErrIntegrityMismatch` for bytes that differ from the
integrity `New` computed; it then serves only those manifest-listed files from
memory, with `Cache-Control: no-cache` by default and
`Cache-Control: public, max-age=31536000, immutable` only when
`HandlerOptions{Immutable: true}` is passed (section 10). `Bundle` keeps its
file map unexported; there is no `Files` method in v0.1.0.

## Complete example

This is the program in the `example/` module. It embeds the probe
build with `//go:embed all:dist` and renders the admin entry (which has a
script, a stylesheet, a modulepreload and an image lookup) with both
`html/template` and Libretto. The main entry is also resolved at startup and
served at `/`. The response includes a fresh CSP nonce. Files are served by
`b.Handler(assets.HandlerOptions{})` from section 10; the example contains no
hand-written static handler and keeps the safe default cache policy. Both
templates omit `<script>` for a stylesheet entry. The server listens on
`127.0.0.1:8080`, not on every network interface.

```go
package main

import (
    "crypto/rand"
    "embed"
    "encoding/base64"
    "fmt"
    "html/template"
    "io/fs"
    "log"
    "net/http"

    "github.com/concertalis/assets"
    "github.com/concertalis/assets/example/viewmodels"
    "github.com/concertalis/assets/example/views"
)

// //go:embed dist would skip .vite/manifest.json; all: includes the dot dir.
//go:embed all:dist
var embedded embed.FS

const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Assets example</title>
{{range .Entry.Styles}}<link rel="stylesheet" href="{{.URL}}" integrity="{{.Integrity}}" crossorigin="anonymous">
{{end}}{{range .Entry.Preloads}}<link rel="modulepreload" href="{{.URL}}" integrity="{{.Integrity}}" crossorigin="anonymous">
{{end}}</head>
<body>
<img src="{{.Logo.URL}}" alt="Logo">
{{if .Entry.Script.URL}}<script type="module" src="{{.Entry.Script.URL}}" integrity="{{.Entry.Script.Integrity}}" crossorigin="anonymous" nonce="{{.Nonce}}"></script>{{end}}
</body>
</html>
`

type example struct {
    mainEntry  assets.Entry
    adminEntry assets.Entry
    logo       assets.File
    page       *template.Template
    static     http.Handler
}

func newExample(fsys fs.FS, baseURL string) (*example, error) {
    b, err := assets.New(assets.Config{FS: fsys, BaseURL: baseURL})
    if err != nil {
        return nil, err
    }
    // Resolve every name the application uses at startup.
    mainEntry, err := b.Entry("src/main.js")
    if err != nil {
        return nil, err
    }
    adminEntry, err := b.Entry("src/admin.js")
    if err != nil {
        return nil, err
    }
    logo, err := b.Lookup("src/logo.png")
    if err != nil {
        return nil, err
    }
    // Handler reads and verifies each listed file once at startup; the
    // Immutable opt-in stays off so names are never guessed to be hashed.
    static, err := b.Handler(assets.HandlerOptions{})
    if err != nil {
        return nil, err
    }
    return &example{
        mainEntry:  mainEntry,
        adminEntry: adminEntry,
        logo:       logo,
        page:       template.Must(template.New("index").Parse(pageHTML)),
        static:     static,
    }, nil
}

func newNonce() (string, error) {
    var b [16]byte
    if _, err := rand.Read(b[:]); err != nil {
        return "", err
    }
    return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func (e *example) newPage(entry assets.Entry) (viewmodels.Page, string, error) {
    nonce, err := newNonce()
    if err != nil {
        return viewmodels.Page{}, "", err
    }
    csp := fmt.Sprintf("default-src 'self'; script-src 'self' 'nonce-%s'; style-src 'self'; img-src 'self'; base-uri 'none'; object-src 'none'", nonce)
    return viewmodels.Page{Entry: entry, Logo: e.logo, Nonce: nonce}, csp, nil
}

func (e *example) handleHTML(w http.ResponseWriter, r *http.Request) {
    data, csp, err := e.newPage(e.mainEntry)
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "text/html; charset=utf-8")
    w.Header().Set("Cache-Control", "no-store")
    w.Header().Set("Content-Security-Policy", csp)
    if err := e.page.Execute(w, data); err != nil {
        log.Printf("render: %v", err)
    }
}

func (e *example) handleAdmin(w http.ResponseWriter, r *http.Request) {
    data, csp, err := e.newPage(e.adminEntry)
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "text/html; charset=utf-8")
    w.Header().Set("Cache-Control", "no-store")
    w.Header().Set("Content-Security-Policy", csp)
    if err := e.page.Execute(w, data); err != nil {
        log.Printf("render: %v", err)
    }
}

func (e *example) handleLibretto(w http.ResponseWriter, r *http.Request) {
    data, csp, err := e.newPage(e.adminEntry)
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "text/html; charset=utf-8")
    w.Header().Set("Cache-Control", "no-store")
    w.Header().Set("Content-Security-Policy", csp)
    if err := views.RenderAssets(r.Context(), w, views.AssetsProps{Page: data}); err != nil {
        log.Printf("render: %v", err)
    }
}

func main() {
    dist, err := fs.Sub(embedded, "dist")
    if err != nil {
        log.Fatal(err)
    }
    app, err := newExample(dist, "/")
    if err != nil {
        log.Fatal(err)
    }
    mux := http.NewServeMux()
    mux.HandleFunc("GET /{$}", app.handleHTML)
    mux.HandleFunc("GET /admin", app.handleAdmin)
    mux.HandleFunc("GET /libretto", app.handleLibretto)
    mux.Handle("/", app.static)
    log.Fatal(http.ListenAndServe("127.0.0.1:8080", mux))
}
```

The example module also compiles the Libretto template with Libretto v0.2.0
into `views.RenderAssets` and renders it behind `/libretto`; `viewmodels.Page`
is the typed package the template imports. The Handler reads and verifies every listed
file once at startup and serves that snapshot from memory; the tests exercise
`HEAD`, `Range`, `If-None-Match`, `405`, unknown files,
`/.vite/manifest.json`, `../`, `%2e%2e/`, `.map`, `public/` files, prepared
`.br`/`.gz` siblings, directory requests, an `os.DirFS` file changed after
`Handler` (old handler keeps serving the verified snapshot; a new `Handler`
returns `ErrIntegrityMismatch`; a missing file returns `ErrMissingFile`),
range and `304` requests that do not open the FS again or allocate the file
size, the opt-in immutable cache header and look-alike filenames that stay
`no-cache` by default. The root module's tests cover the builds `d1` and `d2`
in `testdata`: ordinary monorepo and `virtual:` keys load,
`Entry("src/print.css")` has a zero `Script`, and the `d2` script, preload and
stylesheet order matches the HTML Vite generated.

## What `assets` does not do and does not protect against

- It does not render HTML or escape templates; Libretto and `html/template`
  do that. It does not create CSP nonces or headers; the application does.
- It does not serve files outside the manifest's list: `public/` files
  (`robots.txt`, `favicon.ico`), directory listings, `.vite/manifest.json`,
  unlisted source maps, dotfiles and prepared `.br`/`.gz` variants are not
  served by `Handler`. It does not upload files, set CORS, purge a CDN,
  configure transport compression, keep old builds alive, or guess long cache
  lifetime from filenames. It does not stream manifest-listed very large
  media; `Handler` holds the listed files in memory, so large media belong in
  `public/`, a CDN or an application handler.
- It does not run Vite, Node, esbuild or any other build tool and does not
  generate or scan manifests for a folder. It does not support Vite's
  development server.
- It does not generate source maps; the Handler serves only manifest-listed
  files, so an unlisted `.map` is 404.
- It does not promise transitive Subresource Integrity for static or dynamic
  `import` statements, and `<img>` cannot enforce an integrity value.
- It does not protect against a compromised build that emits a manifest with
  an allowed-looking key or path, a compromised origin, a wrong base URL, a
  missing CSP, template injection elsewhere, or an operator replacing a hashed
  file with different bytes after `New` (a `Handler` built before the change
  keeps serving its verified snapshot, a `Handler` built after the change
  refuses with `ErrIntegrityMismatch`; a CDN or another server serving the
  changed bytes would fail SRI). SRI only detects bytes that differ from the
  computed hash.
- It does not update a `Bundle`'s metadata after `New` or reload automatically;
  with a mutable `os.DirFS`, `Handler` refuses a changed or missing file at
  startup until it is restored or a new bundle is constructed. It provides no
  global mutable bundle.
- It exports no descriptors or intelligence graph nodes in v0.1.0.

## Tests the implementation must have

1. **Vite manifests:** load the manifests of the original probe, `d1` and
   `d2` (including `_` chunks, two JS entries, the CSS entry, HTML
   entries, shared CSS, dynamic imports and an image); check metadata, URLs,
   integrity, and that no unknown fields break loading. Reject an esbuild
   metafile shape and a flat webpack-style map as `ErrInvalidManifest`.
2. **Keys and paths:** accept keys `../../packages/ui/lazy.js`,
   `virtual:lazy`, spaces, `#`, `?`, `&`, `%`, colon and non-ASCII; reject
   empty, invalid UTF-8 and control/NUL keys in `New`, and the same key rule
   applies to `Lookup` and `Entry`; `_` keys are valid in the manifest and
   followed through imports but `Lookup`/`Entry` return `ErrReservedName`.
   File paths reject empty, absolute, trailing slash, double slash, `.`, `..`,
   backslash, colon/scheme and control/NUL, while accepting literal `%` names
   such as `assets/100%.png`.
3. **Loading and limits:** missing manifest, broken JSON, top-level and nested
   duplicate keys, empty manifest, missing `file`, wrong field types, missing
   and non-regular listed files (entry, CSS, asset), over `MaxManifestBytes`,
   over `MaxEntries`, negative limits and nil `FS` each return the documented
   sentinel and context; `errors.Is` also sees `fs.ErrNotExist` where relevant.
4. **Paths and percent signs:** `../`, leading/trailing `/`, empty segments,
   backslash, `https://`/`javascript:` schemes, colons and NUL are rejected;
   `assets/100%.png` is accepted and produces `/assets/100%25.png`, and literal
   `assets/%2e%2e.png` produces `/assets/%252e%252e.png` and is served only on
   the double-escaped request; names with spaces, `#`, `?`, `&` and non-ASCII
   produce escaped URLs with `/` preserved; test at least `/`, `/app/`,
   `/assets/` and an absolute CDN base.
5. **Base URL:** valid path and `https` bases join correctly; relative,
   protocol-relative, unsupported scheme, userinfo, query, fragment, missing
   trailing `/`, empty/dot segments and backslash bases return
   `ErrInvalidBaseURL`.
6. **Integrity:** compute SHA-384 from the served bytes and compare with every
   `File.Integrity` and with the `integrity` attributes in rendered templates;
   changing one byte changes the hash; check the `sha384-` base64 format; a
   changed or deleted `os.DirFS` file after `New` makes a new `Handler` return
   `ErrIntegrityMismatch` or `ErrMissingFile` and never serves bytes that
   differ from the hashed content; a handler built before the change keeps
   serving the verified snapshot.
7. **Entry resolution and Vite order:** fixed order for `Script`, `Styles`,
   `Preloads`, `Assets`; static imports are processed before the importer
   (post-order), so imported CSS comes before the entry's own CSS and imported
   chunks' preloads come before the importing chunk; compare `d2/admin.html`
   and `d2/index.html` script, `modulepreload` and stylesheet tags in order
   with `Entry`; `d1` keeps its manifest CSS list order even when a CSS-only
   shared chunk was appended last; duplicates across entries and inside
   imports appear once; circular `imports` terminate in stable post-order;
   `dynamicImports` and their CSS/assets never appear in the initial entry;
   dynamic entries (including `../../packages/ui/lazy.js` and `virtual:lazy`)
   can be resolved directly; a `.css` entry has zero `Script` and its own file
   in `Styles`; returned slices are copies and caller mutation does not affect
   the bundle.
8. **Templates and nonce:** render the page with `html/template` and compiled
   Libretto v0.2.0 from the same `Entry`/`File`/nonce data; check script,
   stylesheet, modulepreload, image URL, integrity, `crossorigin`, `nonce`
   attribute (including encoded `+` in integrity), a fresh nonce per response,
   CSP header, `Cache-Control: no-store` and that Libretto rejects a doctype
   as a template fragment; a stylesheet entry's page from
   `Entry("src/print.css")` has its stylesheet link and no `<script>` tag in
   both templates.
9. **Unknown names:** `Entry`/`Lookup` return `ErrInvalidName`,
   `ErrReservedName`, `ErrUnknownName`, `ErrNotEntry` and never panic for
   unknown/non-entry/nil receiver; a startup lookup fails visibly before a
   handler is registered; nil `*Bundle` Handler returns `ErrInvalidConfig`
   and a nil handler.
10. **Development exclusion:** no dev-server field or outbound network client
    exists (`net/http` is imported only for the Handler's server side); a
    manifest loaded from a non-production path is just a manifest, and a
    missing manifest fails `New` rather than falling back to a dev URL.
11. **Serving handler (shipped):** real HTTP requests through `Bundle.Handler`
    for every manifest-listed file with integrity checked against served bytes;
    `Handler` opens and reads each listed file once at call time and returns
    `ErrMissingFile` or `ErrIntegrityMismatch` for a changed or missing
    `os.DirFS` file; many small `Range` requests for a large (8 MB in the
    prototype test) file do not allocate its size per request and a `304` (or
    any later request) does not open or read the file again; an already-built
    handler keeps serving the verified snapshot after the file changes or is
    deleted; only listed files are served: public `robots.txt`/`favicon.ico`,
    `/.vite/manifest.json`, unlisted `.map`, dotfiles, directories, unknown
    paths and `../`/`%2e%2e` are 404; only `GET`/`HEAD` (405 otherwise); `HEAD`
    headers without a body; `Range` returns 206 and the right bytes;
    `If-None-Match` returns 304; strong ETag equals the quoted `File.Integrity`;
    explicit `Content-Type` per extension on every platform plus
    `application/octet-stream` fallback, including `.webmanifest` as
    `application/manifest+json`, `.pdf` as `application/pdf`, Vite's default
    image/font/audio/video extensions and `.vtt`; `nosniff`; `Cache-Control:
    no-cache` by default on every listed file, including
    `apple-touch-icon-precomposed.png`, `app-manifest.json`,
    `my-component-library.js` and ordinary hashed names; `Handler` never sends
    `immutable` unless `HandlerOptions{Immutable: true}` is passed, in which
    case every listed file gets `public, max-age=31536000, immutable`;
    prepared `.br`/`.gz` siblings are ignored and get no
    `Content-Encoding`/`Vary` for `Accept-Encoding` values including `br, gzip`,
    `br;q=0, *`, `br;Q=0` and `BR`, and direct `.br`/`.gz` URLs are 404; base
    path `/app/` and CDN base path `/x/` map correctly; nil bundle returns
    `ErrInvalidConfig`.
12. **Deployment and concurrency:** two bundles from two builds coexist and
    old URLs still resolve on the old bundle while new pages use the new one;
    concurrent `Entry`, `Lookup` and `Handler` requests under `-race`;
    swapping an `atomic.Pointer[*Bundle]` while serving is race-free; `New`
    does not mutate an existing bundle.
13. **Dependencies:** the root module's `go.mod` requires no third-party
    module, production code imports only the standard library (including
    `net/http` for the Handler) and no `os/exec`, and no file mentions Node as
    a runtime requirement.
14. **Libretto and graph:** compile the Libretto template (including the
    `@if page.Entry.Script.URL != ""` condition) against typed
    `assets.Entry`/`File` data; a static-analysis check may report a constant
    name missing from a known manifest, while runtime-built names and missing
    CDN/browser promises are explicitly documented as unknown; no descriptor
    or graph node is exported in v0.1.0.
15. **Fuzzers:** fuzz manifest JSON decoding, key/path/base URL validation and
    Handler request paths with a no-panic invariant and with `New` always
    either returning a complete bundle or an error.

## Validation

The prototype and the complete example were built and run as temporary Go
modules outside the repository on 2026-12-27 with Go 1.27.5 and Libretto
v0.2.0. The original probe build was compiled by Vite 8.4.6 with
`build.manifest: true`, two entries, one lazy import, a shared chunk, CSS and
an image. The repaired prototype was also run against the Vite
8.4.6 builds `d1` (monorepo and virtual keys, a CSS entry, CSS-only shared
chunk) and `d2` (HTML entries; `Entry` was compared tag-by-tag with Vite's
generated `admin.html` and `index.html` for script, preload and stylesheet
order); Vite's own `getCssFilesForChunk` and `getImportedChunks` were read to
confirm the dependency-first (post-order) traversal. The tests sent real HTTP
requests through `Bundle.Handler` for every listed file, unknown/public/
manifest/traversal/directory/map/.br/.gz paths, `HEAD`, `Range`,
`If-None-Match`, `405`, the default `no-cache` header on look-alike names and
hashed names, the opt-in `Immutable` immutable header, 64 range requests plus
64 `304` requests for an 8 MB file with an open-counting `fs.FS` (no further
opens and allocation well under the file size), the verified startup snapshot
and `ErrIntegrityMismatch`/`ErrMissingFile` from a new `Handler` after a change
or deletion, the `Content-Type` table including `.webmanifest` and the other
Vite asset kinds, prepared compressed siblings under several
`Accept-Encoding` values, base path and CDN path mapping, a nil bundle,
percent file names, circular imports, broken manifests, the `d1`/`d2` order,
the stylesheet entry in both templates, and concurrency under `-race`. They
also confirmed `//go:embed dist` omits `.vite/manifest.json` while
`//go:embed all:dist` includes it. Restoring the old per-request handler and
ignoring `HandlerOptions.Immutable` temporarily made the snapshot,
no-read/no-allocation and immutable-cache tests fail. The ADR and the prototype agree on every API
name and error listed above.

## Consequences

- `assets` v0.1.0 remains a dependency-free library with one small public
  surface and no hidden I/O.
- Applications get deterministic page data, integrity values and a small
  Handler that reads and verifies manifest-listed files once at startup and
  serves them from memory; they still resolve lookups at startup and handle
  `public/` files, very large media, CORS and prepared compression variants
  outside the package, and long immutable caching is an explicit opt-in.
- Accepting the ADR commits the project to the Vite-compatible manifest shape,
  loose lookup keys with strict file paths (literal `%` allowed), reserved `_`
  names, default base `/`, SHA-384 integrity, dependency-first Vite order,
  stylesheet entries with zero `Script`, the small `Handler` with a verified
  startup snapshot, `no-cache` default and opt-in immutable caching, and the
  non-transitive SRI promise. Changing any of these later requires another
  ADR.
- No implementation is added to the repository by this design record;
  acceptance is Andy's decision.
