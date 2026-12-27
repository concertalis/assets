# Glossary

## Bundle

An immutable, concurrency-safe view of one loaded manifest and its verified file
metadata. `assets.New` returns it; `Lookup`, `Entry` and `Handler` read it.

## Drun task

A named step in `.drun/spec.drun`, run with `xdrun <task>`. The `ci` task is
the gate every change runs before it is committed.

## Entry

The plain data a page needs for one manifest key: `Script`, `Styles`,
`Preloads` and `Assets`, in dependency-first order. A stylesheet entry has a
zero `Script`.

## Handler

`Bundle.Handler` returns an `http.Handler` that reads and verifies every
manifest-listed file once at startup, serves only those files from memory and
defaults to `Cache-Control: no-cache`.

## Integrity

The SHA-384 Subresource Integrity value of a file's exact bytes, formatted as
`sha384-` followed by standard base64. `New` computes it; `Handler` checks it
again at startup.

## Manifest

A Vite-compatible JSON object mapping stable keys to built files, their imports,
CSS and assets. It is read from an `fs.FS` and never served by `Handler`.

## Strict build

`uv run zensical build --clean --strict`. The strict flag turns a broken link or
a page missing from the navigation into a build failure instead of a published
mistake.
