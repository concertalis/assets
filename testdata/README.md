# Vite test builds

These directories are complete, small outputs of Vite 8.4.6 builds with
`build.manifest: true`. The tests load them from disk, so they need neither
Node nor a network connection.

- `probe/`: the two-entry probe build. Configuration:
  `build.manifest: true` with Rollup inputs `src/main.js` and `src/admin.js`;
  `src/main.js` imports `src/base.css`, an image (`src/logo.png`) and a lazy
  import (`src/lazy.js`, which imports `src/lazy.css` and `src/shared.js`),
  while `src/admin.js` imports `src/shared.js` and `src/base.css`.
- `d1/`: monorepo and virtual modules with a stylesheet entry. The Vite config
  registered a small plugin resolving `virtual:` modules and used
  `build: { manifest: true, outDir: 'd1', rollupOptions: { input:
  ['src/main.js', 'src/admin.js', 'src/print.css'] } }`. Both scripts import a
  button component outside the app folder (`../../packages/ui/button.js`) and
  dynamically import `../../packages/ui/lazy.js` and `virtual:lazy`.
- `d2/`: HTML entries with nested imports. The same plugin was used with
  `build: { manifest: true, outDir: 'd2', rollupOptions: { input:
  ['index.html', 'admin.html'] } }`. `admin.html` and `index.html`, and the
  files they reference, are Vite's own output.

The PNG in `probe/` is a small test image; the scripts and styles are verbatim
Vite output.
