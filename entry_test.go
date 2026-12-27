package assets_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func filePaths(files []assets.File) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

func TestEntryResolutionFixedOrder(t *testing.T) {
	t.Parallel()
	manifest := `{
	  "src/main.js": {"file":"assets/main.js","isEntry":true,"imports":["_a.js","_b.js"],"css":["assets/main.css","assets/shared.css"],"assets":["assets/main.png","assets/shared.png"],"dynamicImports":["src/lazy.js"]},
	  "_a.js": {"file":"assets/a.js","imports":["_shared.js"],"css":["assets/a.css","assets/shared.css"],"assets":["assets/a.png","assets/shared.png"]},
	  "_b.js": {"file":"assets/b.js","imports":["_shared.js","_a.js"],"css":["assets/b.css"],"assets":["assets/b.png"]},
	  "_shared.js": {"file":"assets/shared.js","css":["assets/shared.css","assets/deep.css"],"assets":["assets/shared.png"]},
	  "src/lazy.js": {"file":"assets/lazy.js","isDynamicEntry":true,"css":["assets/lazy.css"],"assets":["assets/lazy.png"]}
	}`
	fsys := fstest.MapFS{".vite/manifest.json": {Data: []byte(manifest)}}
	for _, p := range []string{
		"assets/main.js", "assets/a.js", "assets/b.js", "assets/shared.js", "assets/lazy.js",
		"assets/main.css", "assets/shared.css", "assets/a.css", "assets/b.css", "assets/deep.css", "assets/lazy.css",
		"assets/main.png", "assets/shared.png", "assets/a.png", "assets/b.png", "assets/lazy.png",
	} {
		fsys[p] = &fstest.MapFile{Data: []byte(p)}
	}
	b, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	e, err := b.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	if e.Script.Path != "assets/main.js" {
		t.Errorf("Script = %q, want assets/main.js", e.Script.Path)
	}
	// Depth-first post-order: shared's CSS comes before a's, then b's, then
	// the entry's own; duplicates keep their first position.
	wantStyles := []string{"assets/shared.css", "assets/deep.css", "assets/a.css", "assets/b.css", "assets/main.css"}
	if got := strings.Join(filePaths(e.Styles), ","); got != strings.Join(wantStyles, ",") {
		t.Errorf("Styles = %v, want %v", filePaths(e.Styles), wantStyles)
	}
	wantPreloads := []string{"assets/shared.js", "assets/a.js", "assets/b.js"}
	if got := strings.Join(filePaths(e.Preloads), ","); got != strings.Join(wantPreloads, ",") {
		t.Errorf("Preloads = %v, want %v", filePaths(e.Preloads), wantPreloads)
	}
	wantAssets := []string{"assets/shared.png", "assets/a.png", "assets/b.png", "assets/main.png"}
	if got := strings.Join(filePaths(e.Assets), ","); got != strings.Join(wantAssets, ",") {
		t.Errorf("Assets = %v, want %v", filePaths(e.Assets), wantAssets)
	}
	for _, list := range [][]assets.File{e.Styles, e.Preloads, e.Assets} {
		for _, f := range list {
			if strings.Contains(f.Path, "lazy") {
				t.Errorf("dynamic import leaked into initial entry: %+v", f)
			}
		}
	}

	lazy, err := b.Entry("src/lazy.js")
	if err != nil {
		t.Fatal(err)
	}
	if lazy.Script.Path != "assets/lazy.js" || len(lazy.Styles) != 1 || lazy.Styles[0].Path != "assets/lazy.css" || len(lazy.Assets) != 1 {
		t.Errorf("direct dynamic Entry = %+v", lazy)
	}
}

func TestD1KeepsManifestCSSOrder(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "d1")
	admin, err := b.Entry("src/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	wantAdmin := []string{"assets/admin-Ix2VQK1Y.css", "assets/button-kMOTQdD0.css"}
	if got := strings.Join(filePaths(admin.Styles), ","); got != strings.Join(wantAdmin, ",") {
		t.Errorf("d1 admin Styles = %v, want manifest list order %v", filePaths(admin.Styles), wantAdmin)
	}
	if len(admin.Preloads) != 0 {
		t.Errorf("d1 admin Preloads = %+v, want none (the CSS-only chunk is not an import)", admin.Preloads)
	}
	main, err := b.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	wantMain := []string{"assets/main-CCv7Ig94.css", "assets/button-kMOTQdD0.css"}
	if got := strings.Join(filePaths(main.Styles), ","); got != strings.Join(wantMain, ",") {
		t.Errorf("d1 main Styles = %v, want %v", filePaths(main.Styles), wantMain)
	}
	if len(main.Preloads) != 0 || len(main.Assets) != 0 {
		t.Errorf("d1 main Preloads=%+v Assets=%+v, want none", main.Preloads, main.Assets)
	}
	for _, f := range admin.Styles {
		if f.Integrity != wantIntegrity(testdataFile(t, "d1", f.Path)) {
			t.Errorf("d1 admin style %s integrity = %q", f.Path, f.Integrity)
		}
	}
}

func pageTags(t *testing.T, file string) (script string, preloads, styles []string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	tagRE := regexp.MustCompile(`<(?:script|link)\b[^>]*>`)
	attrRE := regexp.MustCompile(`\b(src|href|rel)="([^"]*)"`)
	for _, tag := range tagRE.FindAllString(string(data), -1) {
		attrs := map[string]string{}
		for _, m := range attrRE.FindAllStringSubmatch(tag, -1) {
			attrs[m[1]] = m[2]
		}
		switch {
		case strings.HasPrefix(tag, "<script"):
			script = attrs["src"]
		case attrs["rel"] == "modulepreload":
			preloads = append(preloads, attrs["href"])
		case attrs["rel"] == "stylesheet":
			styles = append(styles, attrs["href"])
		}
	}
	return script, preloads, styles
}

func TestD2MatchesViteHTMLOrder(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "d2")
	for _, page := range []string{"index.html", "admin.html"} {
		e, err := b.Entry(page)
		if err != nil {
			t.Fatalf("Entry(%q): %v", page, err)
		}
		script, preloads, styles := pageTags(t, filepath.Join("testdata", "d2", page))
		if e.Script.URL != script {
			t.Errorf("%s Script = %q, Vite HTML has %q", page, e.Script.URL, script)
		}
		gotPreloads := make([]string, len(e.Preloads))
		for i, f := range e.Preloads {
			gotPreloads[i] = f.URL
		}
		if strings.Join(gotPreloads, ",") != strings.Join(preloads, ",") {
			t.Errorf("%s Preloads = %v, Vite HTML has %v", page, gotPreloads, preloads)
		}
		gotStyles := make([]string, len(e.Styles))
		for i, f := range e.Styles {
			gotStyles[i] = f.URL
		}
		if strings.Join(gotStyles, ",") != strings.Join(styles, ",") {
			t.Errorf("%s Styles = %v, Vite HTML has %v", page, gotStyles, styles)
		}
	}
	admin, err := b.Entry("admin.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := admin.Styles[0].Path; got != "assets/button-kMOTQdD0.css" {
		t.Errorf("admin first style = %q, want imported button CSS first", got)
	}
	if got := admin.Styles[1].Path; got != "assets/admin-Ix2VQK1Y.css" {
		t.Errorf("admin second style = %q, want entry CSS last", got)
	}
	index, err := b.Entry("index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]assets.File{index.Styles, index.Preloads, index.Assets} {
		for _, f := range list {
			if strings.Contains(f.Path, "lazy") {
				t.Errorf("d2 index initial entry leaked dynamic import: %+v", f)
			}
		}
	}
}

func TestStylesheetEntry(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "d1")
	e, err := b.Entry("src/print.css")
	if err != nil {
		t.Fatal(err)
	}
	if e.Script != (assets.File{}) {
		t.Errorf("stylesheet entry Script = %+v, want zero File", e.Script)
	}
	if len(e.Styles) != 1 || e.Styles[0].Path != "assets/print-Bz57l0-g.css" || e.Styles[0].URL != "/assets/print-Bz57l0-g.css" {
		t.Errorf("stylesheet entry Styles = %+v", e.Styles)
	} else if e.Styles[0].Integrity != wantIntegrity(testdataFile(t, "d1", "assets/print-Bz57l0-g.css")) {
		t.Errorf("stylesheet integrity = %q", e.Styles[0].Integrity)
	}
	if len(e.Preloads) != 0 || len(e.Assets) != 0 {
		t.Errorf("stylesheet entry Preloads=%+v Assets=%+v", e.Preloads, e.Assets)
	}

	fsys := fstest.MapFS{
		"m.json":           {Data: []byte(`{"src/UPPER.CSS":{"file":"assets/UPPER.CSS","isEntry":true,"css":["assets/extra.css"]}}`)},
		"assets/UPPER.CSS": {Data: []byte("p{}")},
		"assets/extra.css": {Data: []byte("q{}")},
	}
	ub, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
	if err != nil {
		t.Fatal(err)
	}
	upper, err := ub.Entry("src/UPPER.CSS")
	if err != nil {
		t.Fatal(err)
	}
	if upper.Script != (assets.File{}) {
		t.Errorf("uppercase .CSS entry Script = %+v, want zero File", upper.Script)
	}
	if len(upper.Styles) != 2 || upper.Styles[0].Path != "assets/UPPER.CSS" || upper.Styles[1].Path != "assets/extra.css" {
		t.Errorf("uppercase .CSS Styles = %+v", upper.Styles)
	}
}

func TestCircularImportsTerminate(t *testing.T) {
	t.Parallel()
	raw := `{
	  "a.js":{"file":"a.js","isEntry":true,"imports":["b.js"],"css":["a.css"]},
	  "b.js":{"file":"b.js","imports":["c.js","a.js","b.js"],"css":["b.css"]},
	  "c.js":{"file":"c.js","imports":["b.js"],"css":["a.css","c.css"]}
	}`
	fsys := fstest.MapFS{"m.json": {Data: []byte(raw)}}
	for _, p := range []string{"a.js", "b.js", "c.js", "a.css", "b.css", "c.css"} {
		fsys[p] = &fstest.MapFile{Data: []byte(p)}
	}
	b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
	if err != nil {
		t.Fatal(err)
	}
	e, err := b.Entry("a.js")
	if err != nil {
		t.Fatal(err)
	}
	wantStyles := []string{"a.css", "c.css", "b.css"}
	if got := strings.Join(filePaths(e.Styles), ","); got != strings.Join(wantStyles, ",") {
		t.Errorf("styles = %v, want Vite post-order %v", filePaths(e.Styles), wantStyles)
	}
	wantPreloads := []string{"c.js", "b.js"}
	if got := strings.Join(filePaths(e.Preloads), ","); got != strings.Join(wantPreloads, ",") {
		t.Errorf("preloads = %v, want Vite post-order %v", filePaths(e.Preloads), wantPreloads)
	}

	selfFS := fstest.MapFS{
		"m.json": {Data: []byte(`{"a.js":{"file":"a.js","isEntry":true,"imports":["a.js"],"css":["a.css"]}}`)},
		"a.js":   {Data: []byte("a")},
		"a.css":  {Data: []byte("a")},
	}
	sb, err := assets.New(assets.Config{FS: selfFS, Manifest: "m.json"})
	if err != nil {
		t.Fatal(err)
	}
	self, err := sb.Entry("a.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(self.Preloads) != 0 || len(self.Styles) != 1 || self.Styles[0].Path != "a.css" {
		t.Errorf("self-import Entry = %+v", self)
	}
}

func TestEntrySlicesAreCopies(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "probe")
	before, err := b.Entry("src/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	before.Styles[0].Path = "mutated"
	before.Preloads[0].URL = "/mutated"
	before.Assets = append(before.Assets, assets.File{Path: "mutated"})
	again, err := b.Entry("src/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	if again.Styles[0].Path != "assets/base-W1erjkBN.css" || again.Preloads[0].URL != "/assets/shared-ByledO34.js" || len(again.Assets) != 0 {
		t.Errorf("bundle changed through returned slice: %+v", again)
	}
}

func TestLookupErrorNotEntry(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "probe")
	if _, err := b.Entry("src/logo.png"); !errors.Is(err, assets.ErrNotEntry) {
		t.Errorf("Entry(logo) err = %v, want ErrNotEntry", err)
	}
}
