package assets_test

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func TestIntegrityFormatAndValues(t *testing.T) {
	t.Parallel()
	format := regexp.MustCompile(`^sha384-[A-Za-z0-9+/]+=*$`)
	for _, build := range []string{"probe", "d1", "d2"} {
		b := loadTestdata(t, build)
		files := listedFiles(t, b, build)
		entries, err := os.ReadDir(filepath.Join("testdata", build, "assets"))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			rel := "assets/" + entry.Name()
			f, ok := files[rel]
			if !ok {
				t.Errorf("%s: %s was not returned by any Lookup or Entry", build, rel)
				continue
			}
			want := wantIntegrity(testdataFile(t, build, rel))
			checkIntegrityFile(t, f, want, format)
		}
	}
}

// listedFiles gathers every File reachable through public lookups and entries.
func listedFiles(t *testing.T, b *assets.Bundle, build string) map[string]assets.File {
	t.Helper()
	files := map[string]assets.File{}
	raw := testdataFile(t, build, ".vite/manifest.json")
	re := regexp.MustCompile(`(?m)^  "([^"]+)": \{`)
	keys := re.FindAllStringSubmatch(string(raw), -1)
	if len(keys) == 0 {
		t.Fatal("no manifest keys extracted")
	}
	add := func(f assets.File) {
		if f.Path != "" {
			files[f.Path] = f
		}
	}
	for _, m := range keys {
		key := m[1]
		if strings.HasPrefix(key, "_") {
			continue
		}
		if f, err := b.Lookup(key); err == nil {
			add(f)
		}
		if e, err := b.Entry(key); err == nil {
			add(e.Script)
			for _, f := range e.Styles {
				add(f)
			}
			for _, f := range e.Preloads {
				add(f)
			}
			for _, f := range e.Assets {
				add(f)
			}
		}
	}
	return files
}

func checkIntegrityFile(t *testing.T, f assets.File, want string, format *regexp.Regexp) {
	t.Helper()
	if f.Integrity != want {
		t.Errorf("%s integrity = %q, want %q", f.Path, f.Integrity, want)
	}
	if !format.MatchString(f.Integrity) || !strings.HasPrefix(f.Integrity, "sha384-") {
		t.Errorf("%s integrity %q is not sha384 base64", f.Path, f.Integrity)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(f.Integrity, "sha384-"))
	if err != nil || len(raw) != 48 {
		t.Errorf("%s integrity %q does not decode to 48 bytes: %v", f.Path, f.Integrity, err)
	}
}

func TestChangingOneByteChangesIntegrity(t *testing.T) {
	t.Parallel()
	makeBundle := func(content string) (assets.File, *assets.Bundle) {
		fsys := singleFileFS("assets/a.js", content)
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
		if err != nil {
			t.Fatal(err)
		}
		f, err := b.Lookup("a.js")
		if err != nil {
			t.Fatal(err)
		}
		return f, b
	}
	original, oldBundle := makeBundle("hello")
	changed, newBundle := makeBundle("hellp")
	if original.Integrity == changed.Integrity {
		t.Fatal("one-byte change did not change the integrity value")
	}
	if original.Integrity != mustIntegrity(t, "hello") || changed.Integrity != mustIntegrity(t, "hellp") {
		t.Errorf("integrity values = %q, %q", original.Integrity, changed.Integrity)
	}
	_ = newBundle
	oldHandler, err := oldBundle.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rec := newRecorder(oldHandler, "/assets/a.js")
	if rec.Body.String() != "hello" || rec.Header().Get("ETag") != `"`+original.Integrity+`"` {
		t.Errorf("old handler body=%q ETag=%q", rec.Body.String(), rec.Header().Get("ETag"))
	}
}

func TestDirFSChangeDetection(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".vite/manifest.json", `{"a.js":{"file":"assets/a.js","isEntry":true}}`)
	write("assets/a.js", "original")
	b, err := assets.New(assets.Config{FS: os.DirFS(dir)})
	if err != nil {
		t.Fatal(err)
	}
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rec := newRecorder(h, "/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "original" {
		t.Fatalf("before change status=%d body=%q", rec.Code, rec.Body.String())
	}
	write("assets/a.js", "changed!")
	rec = newRecorder(h, "/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "original" {
		t.Errorf("old handler after change status=%d body=%q, want verified snapshot", rec.Code, rec.Body.String())
	}
	if _, err := b.Handler(assets.HandlerOptions{}); !errors.Is(err, assets.ErrIntegrityMismatch) {
		t.Errorf("new Handler after change err = %v, want ErrIntegrityMismatch", err)
	}
	write("assets/a.js", "original")
	if _, err := b.Handler(assets.HandlerOptions{}); err != nil {
		t.Errorf("new Handler after restore: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "assets", "a.js")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Handler(assets.HandlerOptions{}); !errors.Is(err, assets.ErrMissingFile) {
		t.Errorf("new Handler after delete err = %v, want ErrMissingFile", err)
	}
	rec = newRecorder(h, "/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "original" {
		t.Errorf("old handler after delete status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestHandlerMissingFileAtStartup(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "probe")
	if b == nil {
		t.Fatal("nil bundle")
	}
	fsys := fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{"a.js":{"file":"assets/a.js","isEntry":true}}`)},
		"assets/a.js":         {Data: []byte("a")},
	}
	live, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	delete(fsys, "assets/a.js")
	if _, err := live.Handler(assets.HandlerOptions{}); !errors.Is(err, assets.ErrMissingFile) {
		t.Errorf("Handler after file removal err = %v, want ErrMissingFile", err)
	}
}
