package assets_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func TestManifestKeys(t *testing.T) {
	t.Parallel()
	valid := []string{
		"../../packages/ui/lazy.js",
		"virtual:lazy",
		"src/my asset.js",
		"src/c#1.js",
		"src/what?.js",
		"src/a&b.js",
		"src/100%.js",
		"a:b",
		"src/été.js",
		"/leading/slash.js",
		`src\backslash.js`,
		"src/..dots.js",
		"_internal-name",
		"#",
		"?",
		"&",
		"%",
		":",
	}
	for _, key := range valid {
		t.Run("valid "+key, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{
				"m.json": {Data: []byte(`{` + quoteJSON(key) + `:{"file":"a.js"}}`)},
				"a.js":   {Data: []byte("a")},
			}
			b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
			if err != nil {
				t.Fatalf("New key %q: %v", key, err)
			}
			f, err := b.Lookup(key)
			if key[0] == '_' {
				if !errors.Is(err, assets.ErrReservedName) {
					t.Errorf("Lookup(%q) err = %v, want ErrReservedName", key, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Lookup(%q): %v", key, err)
			}
			if f.Path != "a.js" {
				t.Errorf("Lookup(%q).Path = %q", key, f.Path)
			}
		})
	}

	invalidJSON := map[string]string{
		"empty":             `{"":{"file":"a.js"}}`,
		"control character": `{"bad\u0001key":{"file":"a.js"}}`,
		"NUL":               `{"bad\u0000key":{"file":"a.js"}}`,
		"DEL":               `{"bad\u007fkey":{"file":"a.js"}}`,
		"invalid UTF-8":     "{\"bad\xffkey\":{\"file\":\"a.js\"}}",
	}
	for name, manifest := range invalidJSON {
		t.Run("manifest "+name, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{
				"m.json": {Data: []byte(manifest)},
				"a.js":   {Data: []byte("a")},
			}
			_, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
			if !errors.Is(err, assets.ErrInvalidManifest) && !errors.Is(err, assets.ErrInvalidName) {
				t.Fatalf("New key %s err = %v, want ErrInvalidManifest wrapping ErrInvalidName", name, err)
			}
			if !errors.Is(err, assets.ErrInvalidManifest) || !errors.Is(err, assets.ErrInvalidName) {
				t.Fatalf("New key %s err = %v, want both ErrInvalidManifest and ErrInvalidName", name, err)
			}
		})
	}

	b := loadTestdata(t, "probe")
	invalidLookups := []string{"", "\x01", "bad\x00key", "\x7f", string([]byte{'b', 0xff})}
	for _, key := range invalidLookups {
		if _, err := b.Lookup(key); !errors.Is(err, assets.ErrInvalidName) {
			t.Errorf("Lookup(%q) err = %v, want ErrInvalidName", key, err)
		}
		if _, err := b.Entry(key); !errors.Is(err, assets.ErrInvalidName) {
			t.Errorf("Entry(%q) err = %v, want ErrInvalidName", key, err)
		}
	}
	for _, key := range []string{"_shared-ByledO34.js", "_not-there.js"} {
		if _, err := b.Lookup(key); !errors.Is(err, assets.ErrReservedName) {
			t.Errorf("Lookup(%q) err = %v, want ErrReservedName", key, err)
		}
		if _, err := b.Entry(key); !errors.Is(err, assets.ErrReservedName) {
			t.Errorf("Entry(%q) err = %v, want ErrReservedName", key, err)
		}
	}
}

func TestInternalKeysAreFollowedThroughImports(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "probe")
	admin, err := b.Entry("src/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(admin.Preloads) != 1 || admin.Preloads[0].Path != "assets/shared-ByledO34.js" {
		t.Errorf("admin Preloads = %+v, want internal shared chunk followed", admin.Preloads)
	}
	lazy, err := b.Entry("src/lazy.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(lazy.Preloads) != 1 || lazy.Preloads[0].Path != "assets/shared-ByledO34.js" {
		t.Errorf("lazy Preloads = %+v", lazy.Preloads)
	}
}

func TestFilePaths(t *testing.T) {
	t.Parallel()
	valid := []string{
		"assets/a.js",
		"assets/100%.png",
		"assets/%2e%2e.png",
		"assets/logo #1?.é&x.png",
		"file.txt",
		"assets/UPPER.PNG",
	}
	for _, p := range valid {
		t.Run("valid "+p, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{
				"m.json": {Data: []byte(`{"src/x":{"file":` + quoteJSON(p) + `}}`)},
				p:        {Data: []byte("x")},
			}
			if _, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"}); err != nil {
				t.Fatalf("New path %q: %v", p, err)
			}
		})
	}

	invalid := []string{
		"",
		"/assets/a.js",
		"assets/a.js/",
		"assets//a.js",
		".",
		"..",
		"assets/./a.js",
		"assets/../a.js",
		`assets\a.js`,
		":",
		"a:b.js",
		"https://example.com/a.js",
		"javascript:alert(1)",
		"C:/a.js",
		"assets/a\x00.js",
		"assets/a\x01.js",
		"assets/a\x7f.js",
	}
	for _, p := range invalid {
		t.Run("entry file "+p, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{
				"m.json": {Data: []byte(`{"src/x":{"file":` + quoteJSON(p) + `,"isEntry":true}}`)},
				"a.js":   {Data: []byte("a")},
			}
			_, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
			if p == "" {
				if !errors.Is(err, assets.ErrInvalidManifest) || errors.Is(err, assets.ErrInvalidFile) {
					t.Fatalf("New empty file err = %v, want ErrInvalidManifest without ErrInvalidFile", err)
				}
				return
			}
			if !errors.Is(err, assets.ErrInvalidManifest) || !errors.Is(err, assets.ErrInvalidFile) {
				t.Fatalf("New file %q err = %v, want ErrInvalidManifest wrapping ErrInvalidFile", p, err)
			}
		})
	}

	badLists := []struct {
		name, field, manifest string
	}{
		{"css", "css", `{"src/x":{"file":"a.js","css":[%q]}}`},
		{"assets", "assets", `{"src/x":{"file":"a.js","assets":[%q]}}`},
	}
	for _, tc := range badLists {
		for _, p := range []string{"../x.css", "/abs.css", "a//b.css", `a\b.css`, "a:b.css", "a\x00b.css", ""} {
			fsys := fstest.MapFS{
				"m.json": {Data: []byte(replaceQuote(tc.manifest, p))},
				"a.js":   {Data: []byte("a")},
			}
			_, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
			if !errors.Is(err, assets.ErrInvalidManifest) || !errors.Is(err, assets.ErrInvalidFile) {
				t.Errorf("%s path %q err = %v, want ErrInvalidManifest wrapping ErrInvalidFile", tc.name, p, err)
			}
		}
	}

	badConfig := []string{
		"../m.json", "/m.json", `a\b.json`, "a//b.json", "a/./b.json", "a/../b.json",
		"https://x/y.json", "javascript:m.json", "C:/m.json", "a\x00b.json", "a:b.json",
	}
	for _, p := range badConfig {
		_, err := assets.New(assets.Config{FS: bFS(t), Manifest: p})
		if !errors.Is(err, assets.ErrInvalidConfig) {
			t.Errorf("Config.Manifest %q err = %v, want ErrInvalidConfig", p, err)
		}
	}
}

func replaceQuote(pattern, value string) string {
	out := []byte{}
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '%' && i+1 < len(pattern) && pattern[i+1] == 'q' {
			out = append(out, quoteJSON(value)...)
			i++
			continue
		}
		out = append(out, pattern[i])
	}
	return string(out)
}

func bFS(t *testing.T) fstest.MapFS {
	t.Helper()
	return probeFS()
}

func TestPercentSignsInPaths(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"m.json":            {Data: []byte(`{"src/logo%.png":{"file":"assets/100%.png"},"src/dots.png":{"file":"assets/%2e%2e.png"}}`)},
		"assets/100%.png":   {Data: []byte("100")},
		"assets/%2e%2e.png": {Data: []byte("literal name")},
	}
	b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
	if err != nil {
		t.Fatal(err)
	}
	hundred, err := b.Lookup("src/logo%.png")
	if err != nil {
		t.Fatal(err)
	}
	if hundred.URL != "/assets/100%25.png" {
		t.Errorf("100%% URL = %q, want /assets/100%%25.png", hundred.URL)
	}
	dots, err := b.Lookup("src/dots.png")
	if err != nil {
		t.Fatal(err)
	}
	if dots.URL != "/assets/%252e%252e.png" {
		t.Errorf("%%2e%%2e URL = %q, want /assets/%%252e%%252e.png", dots.URL)
	}

	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if rec := get("/assets/100%25.png"); rec.Code != http.StatusOK || rec.Body.String() != "100" {
		t.Errorf("GET /assets/100%%25.png status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := get("/assets/%252e%252e.png"); rec.Code != http.StatusOK || rec.Body.String() != "literal name" {
		t.Errorf("GET literal %%252e status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := get("/assets/%2e%2e.png"); rec.Code != http.StatusNotFound {
		t.Errorf("GET decoded %%2e%%2e status=%d, want 404", rec.Code)
	}
}

func TestBaseURLJoinsAndEscaping(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"manifest.json":           {Data: []byte(`{"src/logo #1?.é.png":{"file":"assets/logo #1?.é&x.png"}}`)},
		"assets/logo #1?.é&x.png": {Data: []byte("png")},
	}
	cases := []struct{ base, want string }{
		{"/", "/assets/logo%20%231%3F.%C3%A9&x.png"},
		{"/app/", "/app/assets/logo%20%231%3F.%C3%A9&x.png"},
		{"/assets/", "/assets/assets/logo%20%231%3F.%C3%A9&x.png"},
		{"https://cdn.example/x/", "https://cdn.example/x/assets/logo%20%231%3F.%C3%A9&x.png"},
	}
	for _, tc := range cases {
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "manifest.json", BaseURL: tc.base})
		if err != nil {
			t.Fatalf("base %q: %v", tc.base, err)
		}
		f, err := b.Lookup("src/logo #1?.é.png")
		if err != nil {
			t.Fatalf("base %q: %v", tc.base, err)
		}
		if f.URL != tc.want {
			t.Errorf("base %q URL = %q, want %q", tc.base, f.URL, tc.want)
		}
	}
}

func TestInvalidBaseURLs(t *testing.T) {
	t.Parallel()
	fsys := singleFileFS("a.js", "a")
	bad := []string{
		"./", "app/", "assets", "/assets",
		"//cdn.example/x/",
		"ftp://cdn.example/x/",
		"file:///tmp/",
		"cdn.example/x/",
		"https://cdn.example",
		"https://cdn.example/x",
		"https://cdn.example/x?y=/",
		"https://cdn.example/x/?",
		"https://cdn.example/x/#/",
		"https://user@cdn.example/x/",
		"https://user:pass@cdn.example/x/",
		"https://cdn.example//x/",
		"https:///x/",
		"https:cdn.example/x/",
		"/a/../b/",
		"/a/./b/",
		"/a//b/",
		`/a\b/`,
		"https://cdn.example/x\\y/",
		"/a/\x00/",
		"/a/\x01/",
		"/a/\x7f/",
		"/a/%2e%2e/",
		"/a/%2E%2E/",
		"/a/%2e/",
		"/a/%00/",
		"/a/%5cb/",
	}
	for _, base := range bad {
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json", BaseURL: base})
		if !errors.Is(err, assets.ErrInvalidBaseURL) || b != nil {
			t.Errorf("base %q = (%v, %v), want ErrInvalidBaseURL", base, b, err)
		}
	}
}

func TestValidBaseURLs(t *testing.T) {
	t.Parallel()
	fsys := singleFileFS("assets/a.js", "a")
	cases := []struct{ base, want string }{
		{"/", "/assets/a.js"},
		{"/app/", "/app/assets/a.js"},
		{"/app/sub/", "/app/sub/assets/a.js"},
		{"/assets/", "/assets/assets/a.js"},
		{"http://cdn.example/", "http://cdn.example/assets/a.js"},
		{"https://cdn.example/x/", "https://cdn.example/x/assets/a.js"},
		{"https://cdn.example/x/y/", "https://cdn.example/x/y/assets/a.js"},
	}
	for _, tc := range cases {
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json", BaseURL: tc.base})
		if err != nil {
			t.Fatalf("base %q: %v", tc.base, err)
		}
		f, err := b.Lookup("a.js")
		if err != nil {
			t.Fatal(err)
		}
		if f.URL != tc.want {
			t.Errorf("base %q URL = %q, want %q", tc.base, f.URL, tc.want)
		}
	}
}
