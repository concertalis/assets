package assets_test

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func TestProbeManifest(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "probe")

	mainEntry, err := b.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	if mainEntry.Script.Path != "assets/main-AEXlUhJ2.js" || mainEntry.Script.URL != "/assets/main-AEXlUhJ2.js" {
		t.Fatalf("main Script = %+v", mainEntry.Script)
	}
	if mainEntry.Script.Integrity != wantIntegrity(testdataFile(t, "probe", "assets/main-AEXlUhJ2.js")) {
		t.Errorf("main Script.Integrity = %q", mainEntry.Script.Integrity)
	}
	if len(mainEntry.Styles) != 1 || mainEntry.Styles[0].Path != "assets/base-W1erjkBN.css" {
		t.Errorf("main Styles = %+v", mainEntry.Styles)
	} else if mainEntry.Styles[0].Integrity != wantIntegrity(testdataFile(t, "probe", "assets/base-W1erjkBN.css")) {
		t.Errorf("main style integrity = %q", mainEntry.Styles[0].Integrity)
	}
	if len(mainEntry.Preloads) != 0 {
		t.Errorf("main Preloads = %+v, want none: shared is behind the dynamic import", mainEntry.Preloads)
	}
	if len(mainEntry.Assets) != 1 || mainEntry.Assets[0].Path != "assets/logo-D0rTaHjA.png" {
		t.Errorf("main Assets = %+v", mainEntry.Assets)
	} else if mainEntry.Assets[0].Integrity != wantIntegrity(testdataFile(t, "probe", "assets/logo-D0rTaHjA.png")) {
		t.Errorf("main asset integrity = %q", mainEntry.Assets[0].Integrity)
	}
	for _, f := range append(append(append([]assets.File{mainEntry.Script}, mainEntry.Styles...), mainEntry.Preloads...), mainEntry.Assets...) {
		if f.Path == "assets/lazy-CwYpS8nK.js" || f.Path == "assets/lazy-DIfF02eI.css" {
			t.Errorf("dynamic import leaked into main page: %+v", f)
		}
	}

	adminEntry, err := b.Entry("src/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(adminEntry.Styles) != 1 || adminEntry.Styles[0].Path != "assets/base-W1erjkBN.css" {
		t.Errorf("admin Styles = %+v", adminEntry.Styles)
	}
	if len(adminEntry.Preloads) != 1 || adminEntry.Preloads[0].Path != "assets/shared-ByledO34.js" {
		t.Errorf("admin Preloads = %+v", adminEntry.Preloads)
	}
	if len(adminEntry.Assets) != 0 {
		t.Errorf("admin Assets = %+v, want none", adminEntry.Assets)
	}

	logo, err := b.Lookup("src/logo.png")
	if err != nil {
		t.Fatal(err)
	}
	if logo.Path != "assets/logo-D0rTaHjA.png" || logo.URL != "/assets/logo-D0rTaHjA.png" {
		t.Errorf("logo = %+v", logo)
	}
	if logo.Integrity != wantIntegrity(testdataFile(t, "probe", "assets/logo-D0rTaHjA.png")) {
		t.Errorf("logo Integrity = %q", logo.Integrity)
	}
	if _, err := b.Entry("src/logo.png"); !errors.Is(err, assets.ErrNotEntry) {
		t.Errorf("Entry(logo) err = %v, want ErrNotEntry", err)
	}
	if _, err := b.Entry("src/missing.js"); !errors.Is(err, assets.ErrUnknownName) {
		t.Errorf("Entry(missing) err = %v, want ErrUnknownName", err)
	}
	if _, err := b.Lookup("_shared-ByledO34.js"); !errors.Is(err, assets.ErrReservedName) {
		t.Errorf("Lookup(internal) err = %v, want ErrReservedName", err)
	}
}

func TestRealViteBuilds(t *testing.T) {
	t.Parallel()
	for _, build := range []string{"d1", "d2"} {
		b := loadTestdata(t, build)
		if _, err := b.Entry("src/admin.js"); build == "d1" && err != nil {
			t.Fatalf("d1 Entry(src/admin.js): %v", err)
		}
		if _, err := b.Entry("src/main.js"); build == "d1" && err != nil {
			t.Fatalf("d1 Entry(src/main.js): %v", err)
		}
		if _, err := b.Entry("admin.html"); build == "d2" && err != nil {
			t.Fatalf("d2 Entry(admin.html): %v", err)
		}
		if _, err := b.Entry("index.html"); build == "d2" && err != nil {
			t.Fatalf("d2 Entry(index.html): %v", err)
		}
	}

	d1 := loadTestdata(t, "d1")
	for _, tc := range []struct{ key, wantURL, file string }{
		{"../../packages/ui/lazy.js", "/assets/lazy-Bj12qUeY.js", "assets/lazy-Bj12qUeY.js"},
		{"virtual:lazy", "/assets/_virtual_lazy-1YULZDf6.js", "assets/_virtual_lazy-1YULZDf6.js"},
	} {
		f, err := d1.Lookup(tc.key)
		if err != nil {
			t.Errorf("d1 Lookup(%q): %v", tc.key, err)
			continue
		}
		if f.URL != tc.wantURL || f.Path != tc.file {
			t.Errorf("d1 Lookup(%q) = %+v, want URL %q", tc.key, f, tc.wantURL)
		}
		if f.Integrity != wantIntegrity(testdataFile(t, "d1", tc.file)) {
			t.Errorf("d1 Lookup(%q) integrity = %q", tc.key, f.Integrity)
		}
		e, err := d1.Entry(tc.key)
		if err != nil {
			t.Errorf("d1 Entry(%q): %v", tc.key, err)
			continue
		}
		if e.Script.URL != tc.wantURL {
			t.Errorf("d1 Entry(%q).Script.URL = %q, want %q", tc.key, e.Script.URL, tc.wantURL)
		}
	}
	if _, err := d1.Lookup("_button-kMOTQdD0.css"); !errors.Is(err, assets.ErrReservedName) {
		t.Errorf("d1 Lookup internal css err = %v, want ErrReservedName", err)
	}
	if _, err := d1.Entry("_button-kMOTQdD0.css"); !errors.Is(err, assets.ErrReservedName) {
		t.Errorf("d1 Entry internal css err = %v, want ErrReservedName", err)
	}

	d2 := loadTestdata(t, "d2")
	f, err := d2.Lookup("admin.html")
	if err != nil {
		t.Fatal(err)
	}
	if f.Path != "assets/admin-DZbg2C8o.js" || f.URL != "/assets/admin-DZbg2C8o.js" {
		t.Errorf("d2 Lookup(admin.html) = %+v", f)
	}
	if f.Integrity != wantIntegrity(testdataFile(t, "d2", "assets/admin-DZbg2C8o.js")) {
		t.Errorf("d2 admin integrity = %q", f.Integrity)
	}
}

func TestUnknownManifestFieldsIgnored(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{
		  "src/main.js": {
		    "file": "assets/main-abc.js",
		    "name": "main",
		    "src": "src/main.js",
		    "isEntry": true,
		    "names": ["main.js"],
		    "future": {"nested": [1, 2, 3]},
		    "extra": null
		  }
		}`)},
		"assets/main-abc.js": {Data: []byte("main")},
	}
	b, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatalf("New with unknown fields: %v", err)
	}
	if _, err := b.Lookup("src/main.js"); err != nil {
		t.Fatalf("Lookup(src/main.js): %v", err)
	}
}

func TestRejectsOtherManifestShapes(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"esbuild metafile":   `{"inputs":{"src/main.js":{"bytes":10}},"outputs":{"dist/main.js":{"bytes":20,"inputs":{}}}}`,
		"flat webpack map":   `{"main.js":"static/js/main.js","main.css":"static/css/main.css"}`,
		"top-level array":    `[{"file":"assets/a.js"}]`,
		"top-level string":   `"assets/a.js"`,
		"top-level null":     `null`,
		"entry string value": `{"src/main.js":"assets/main.js"}`,
		"entry array value":  `{"src/main.js":["assets/main.js"]}`,
		"entry null value":   `{"src/main.js":null}`,
		"entry missing file": `{"src/main.js":{"isEntry":true}}`,
		"empty manifest":     `{}`,
	}
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{
				".vite/manifest.json": {Data: []byte(manifest)},
				"assets/main.js":      {Data: []byte("main")},
			}
			b, err := assets.New(assets.Config{FS: fsys})
			if !errors.Is(err, assets.ErrInvalidManifest) {
				t.Fatalf("New(%s) err = %v, want ErrInvalidManifest", name, err)
			}
			if b != nil {
				t.Fatalf("New(%s) returned a bundle with an error", name)
			}
		})
	}
}
