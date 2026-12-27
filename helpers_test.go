package assets_test

import (
	"crypto/sha512"
	"encoding/base64"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

// wantIntegrity computes the expected SRI value for test data.
func wantIntegrity(data []byte) string {
	sum := sha512.Sum384(data)
	return "sha384-" + base64.StdEncoding.EncodeToString(sum[:])
}

func mustIntegrity(t *testing.T, data string) string {
	t.Helper()
	return wantIntegrity([]byte(data))
}

func newRecorder(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// testdataFS opens one of the Vite builds stored beside the tests.
func testdataFS(t *testing.T, name string) fs.FS {
	t.Helper()
	path := filepath.Join("testdata", name)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("testdata %s: %v", name, err)
	}
	return os.DirFS(path)
}

func testdataFile(t *testing.T, build, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", build, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read testdata/%s/%s: %v", build, name, err)
	}
	return data
}

func loadTestdata(t *testing.T, build string, opts ...func(*assets.Config)) *assets.Bundle {
	t.Helper()
	cfg := assets.Config{FS: testdataFS(t, build)}
	for _, opt := range opts {
		opt(&cfg)
	}
	b, err := assets.New(cfg)
	if err != nil {
		t.Fatalf("New(%s): %v", build, err)
	}
	return b
}

// probeFS is the in-memory shape of testdata/probe for small API tests.
func probeFS() fstest.MapFS {
	return fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{
  "_base-W1erjkBN.css": {"file": "assets/base-W1erjkBN.css", "src": "_base-W1erjkBN.css"},
  "_shared-ByledO34.js": {"file": "assets/shared-ByledO34.js", "name": "shared"},
  "src/admin.js": {"file": "assets/admin-B-vnwyjR.js", "name": "admin", "src": "src/admin.js", "isEntry": true, "imports": ["_shared-ByledO34.js"], "css": ["assets/base-W1erjkBN.css"]},
  "src/lazy.js": {"file": "assets/lazy-CwYpS8nK.js", "name": "lazy", "src": "src/lazy.js", "isDynamicEntry": true, "imports": ["_shared-ByledO34.js"], "css": ["assets/lazy-DIfF02eI.css"]},
  "src/logo.png": {"file": "assets/logo-D0rTaHjA.png", "src": "src/logo.png"},
  "src/main.js": {"file": "assets/main-AEXlUhJ2.js", "name": "main", "src": "src/main.js", "isEntry": true, "dynamicImports": ["src/lazy.js"], "css": ["assets/base-W1erjkBN.css"], "assets": ["assets/logo-D0rTaHjA.png"]}
}`)},
		"assets/base-W1erjkBN.css":  {Data: []byte("body{color:red}\n")},
		"assets/shared-ByledO34.js": {Data: []byte("shared")},
		"assets/admin-B-vnwyjR.js":  {Data: []byte("admin")},
		"assets/lazy-CwYpS8nK.js":   {Data: []byte("lazy")},
		"assets/lazy-DIfF02eI.css":  {Data: []byte("lazy css")},
		"assets/logo-D0rTaHjA.png":  {Data: []byte("png")},
		"assets/main-AEXlUhJ2.js":   {Data: []byte("main")},
	}
}

// singleFileFS builds a manifest with one entry backed by one file.
func singleFileFS(file, content string) fstest.MapFS {
	return fstest.MapFS{
		"m.json": {Data: []byte(`{"a.js":{"file":` + quoteJSON(file) + `,"isEntry":true}}`)},
		file:     {Data: []byte(content)},
	}
}

func quoteJSON(s string) string {
	// EncodeJSONString from encoding/json/v2 would escape slashes; tests need a
	// small helper that escapes backslashes, quotes and control characters.
	out := []byte{'"'}
	for _, r := range s {
		switch r {
		case '\\', '"':
			out = append(out, '\\', byte(r))
		case '\n':
			out = append(out, '\\', 'n')
		case '\r':
			out = append(out, '\\', 'r')
		case '\t':
			out = append(out, '\\', 't')
		default:
			if r < 0x20 || r == 0x7f {
				out = append(out, []byte(`\u00`)...)
				const hex = "0123456789abcdef"
				out = append(out, hex[r>>4], hex[r&0xf])
			} else {
				out = append(out, string(r)...)
			}
		}
	}
	out = append(out, '"')
	return string(out)
}
