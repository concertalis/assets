package assets_test

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func FuzzManifestReader(f *testing.F) {
	f.Add([]byte(`{"src/main.js":{"file":"assets/main.js","isEntry":true,"css":["assets/main.css"]}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"a":{"file":"a.js"},"a":{"file":"b.js"}}`))
	f.Add([]byte(`{"a":{"file":"a.js","imports":["b.js"]},"b":{"file":"b.js","imports":["a.js"]}}`))
	f.Add([]byte(`{"a":{"file":1}}`))
	f.Add([]byte(`{`))
	f.Add(readFuzzFile(f, "testdata/probe/.vite/manifest.json"))
	f.Add(readFuzzFile(f, "testdata/d1/.vite/manifest.json"))
	f.Add(readFuzzFile(f, "testdata/d2/.vite/manifest.json"))

	commonFiles := fstest.MapFS{
		"assets/main.js":  {Data: []byte("main")},
		"assets/main.css": {Data: []byte("css")},
		"assets/a.js":     {Data: []byte("a")},
		"assets/b.js":     {Data: []byte("b")},
		"assets/a.css":    {Data: []byte("a")},
		"assets/100%.png": {Data: []byte("100")},
		"a.js":            {Data: []byte("a")},
		"b.js":            {Data: []byte("b")},
		"b.css":           {Data: []byte("b")},
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		fsys := fstest.MapFS{".vite/manifest.json": {Data: raw}}
		maps.Copy(fsys, commonFiles)
		b, err := assets.New(assets.Config{FS: fsys, MaxEntries: 64})
		if err != nil {
			if b != nil {
				t.Fatalf("New returned bundle with error: %v", err)
			}
			if !errors.Is(err, assets.ErrInvalidConfig) &&
				!errors.Is(err, assets.ErrMissingManifest) &&
				!errors.Is(err, assets.ErrManifestTooLarge) &&
				!errors.Is(err, assets.ErrInvalidManifest) &&
				!errors.Is(err, assets.ErrDuplicateName) &&
				!errors.Is(err, assets.ErrTooManyEntries) &&
				!errors.Is(err, assets.ErrInvalidName) &&
				!errors.Is(err, assets.ErrInvalidFile) &&
				!errors.Is(err, assets.ErrMissingFile) &&
				!errors.Is(err, assets.ErrInvalidBaseURL) {
				t.Fatalf("New returned non-sentinel error: %v", err)
			}
			return
		}
		if b == nil {
			t.Fatal("New returned nil bundle and nil error")
		}
		for _, key := range []string{"src/main.js", "a.js", "b.js", "_internal", "", "missing"} {
			_, _ = b.Lookup(key)
			_, _ = b.Entry(key)
		}
		h, err := b.Handler(assets.HandlerOptions{})
		if err != nil {
			return
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	})
}

func FuzzBaseURL(f *testing.F) {
	seeds := []string{
		"/", "/app/", "/assets/", "https://cdn.example/x/", "http://cdn.example/",
		"./", "app/", "//cdn.example/x/", "ftp://cdn.example/x/",
		"https://user@cdn.example/x/", "https://cdn.example/x?y=/",
		"https://cdn.example/x/#/", "/a/../b/", "/a//b/", `/a\b/`,
		"/a/%2e%2e/", "/a/\x00/", "/a/%00/", "https://cdn.example",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	fsys := fstest.MapFS{
		"m.json":      {Data: []byte(`{"a.js":{"file":"assets/a.js","isEntry":true}}`)},
		"assets/a.js": {Data: []byte("a")},
	}
	f.Fuzz(func(t *testing.T, base string) {
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json", BaseURL: base})
		if err != nil {
			if b != nil {
				t.Fatalf("New returned bundle with error %v", err)
			}
			if !errors.Is(err, assets.ErrInvalidBaseURL) {
				t.Fatalf("New(base=%q) err = %v, want ErrInvalidBaseURL", base, err)
			}
			return
		}
		if b == nil {
			t.Fatal("New returned nil bundle and nil error")
		}
		f, err := b.Lookup("a.js")
		if err != nil {
			t.Fatalf("Lookup: %v", err)
		}
		u, err := url.Parse(f.URL)
		if err != nil {
			t.Fatalf("Lookup URL %q does not parse: %v", f.URL, err)
		}
		if !u.IsAbs() && u.Host != "" {
			t.Fatalf("URL %q has host without absolute URL", f.URL)
		}
		if !strings.HasSuffix(u.Path, "/assets/a.js") {
			t.Fatalf("URL %q does not end in /assets/a.js", f.URL)
		}
		h, err := b.Handler(assets.HandlerOptions{})
		if err != nil {
			t.Fatalf("Handler: %v", err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL = &url.URL{Path: u.Path}
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "a" {
			t.Fatalf("GET %q = (%d, %q), want 200/a", u.Path, rec.Code, rec.Body.String())
		}
	})
}

func readFuzzFile(f *testing.F, path string) []byte {
	f.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		f.Fatalf("read %s: %v", path, err)
	}
	return data
}

func FuzzHandlerRequestPath(f *testing.F) {
	seeds := []string{
		"/assets/a.js", "/assets/a.js/", "/assets/../.vite/manifest.json",
		"/assets/%2e%2e.png", "/assets/100%25.png", "/", "", "/assets/a.js\x00",
		"//assets/a.js", "/assets/./a.js",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	fsys := fstest.MapFS{
		"m.json":      {Data: []byte(`{"a.js":{"file":"assets/a.js","isEntry":true}}`)},
		"assets/a.js": {Data: []byte("a")},
	}
	b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
	if err != nil {
		f.Fatal(err)
	}
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, requestPath string) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL = &url.URL{Path: requestPath}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusNotFound && rec.Code != http.StatusMovedPermanently && rec.Code != http.StatusBadRequest {
			t.Fatalf("GET path %q status = %d", requestPath, rec.Code)
		}
		if requestPath == "/assets/a.js" {
			if rec.Code != http.StatusOK || rec.Body.String() != "a" {
				t.Fatalf("listed path status=%d body=%q", rec.Code, rec.Body.String())
			}
		} else if rec.Code == http.StatusOK {
			t.Fatalf("unlisted path %q answered 200", requestPath)
		}
	})
}
