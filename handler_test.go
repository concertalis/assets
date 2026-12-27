package assets_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func handlerFS() fstest.MapFS {
	const manifest = `{
	  "src/main.js":{"file":"assets/my-component-library.js","isEntry":true,"css":["assets/site.css"],"assets":["assets/logo.png"]},
	  "src/touch.png":{"file":"apple-touch-icon-precomposed.png","isEntry":true},
	  "src/site.webmanifest":{"file":"app-manifest.json","isEntry":true},
	  "src/hashed.js":{"file":"assets/app-12345678.js","isEntry":true},
	  "src/upper.PNG":{"file":"assets/LOGO-UPPER.PNG","isEntry":true}
	}`
	return fstest.MapFS{
		".vite/manifest.json":               {Data: []byte(manifest)},
		".env":                              {Data: []byte("SECRET=1\n")},
		"assets/my-component-library.js":    {Data: []byte("console.log('main');\n")},
		"assets/my-component-library.js.gz": {Data: []byte("fake-gzip")},
		"assets/my-component-library.js.br": {Data: []byte("fake-br")},
		"assets/site.css":                   {Data: []byte("body{color:red}\n")},
		"assets/logo.png":                   {Data: []byte("png")},
		"assets/app-12345678.js":            {Data: []byte("hashed")},
		"assets/app-12345678.js.map":        {Data: []byte("{}")},
		"assets/LOGO-UPPER.PNG":             {Data: []byte("upper")},
		"apple-touch-icon-precomposed.png":  {Data: []byte("touch")},
		"app-manifest.json":                 {Data: []byte("{}")},
		"robots.txt":                        {Data: []byte("User-agent: *\n")},
		"favicon.ico":                       {Data: []byte("ico")},
		"public/extra.txt":                  {Data: []byte("extra")},
	}
}

func mustHandler(t *testing.T, fsys fs.FS, opts assets.HandlerOptions, cfg ...func(*assets.Config)) http.Handler {
	t.Helper()
	c := assets.Config{FS: fsys}
	for _, opt := range cfg {
		opt(&c)
	}
	b, err := assets.New(c)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h, err := b.Handler(opts)
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	return h
}

func TestHandlerServesListedFilesWithIntegrity(t *testing.T) {
	t.Parallel()
	fsys := handlerFS()
	b, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]assets.File{}
	add := func(f assets.File) { files[f.Path] = f }
	mainEntry, err := b.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	add(mainEntry.Script)
	for _, f := range append(append([]assets.File{}, mainEntry.Styles...), mainEntry.Assets...) {
		add(f)
	}
	for _, key := range []string{"src/touch.png", "src/site.webmanifest", "src/hashed.js", "src/upper.PNG"} {
		f, err := b.Lookup(key)
		if err != nil {
			t.Fatal(err)
		}
		add(f)
	}
	for path, f := range files {
		rec := newRecorder(h, "/"+path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET /%s = %d, want 200", path, rec.Code)
			continue
		}
		body := rec.Body.Bytes()
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(body, data) {
			t.Errorf("GET /%s body = %q, want %q", path, body, data)
		}
		if got := wantIntegrity(body); got != f.Integrity {
			t.Errorf("GET /%s served integrity = %q, want %q", path, got, f.Integrity)
		}
		if got := rec.Header().Get("ETag"); got != `"`+f.Integrity+`"` {
			t.Errorf("GET /%s ETag = %q, want quoted %q", path, got, f.Integrity)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET /%s nosniff = %q", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET /%s Cache-Control = %q, want no-cache", path, got)
		}
		if got := rec.Header().Get("Content-Length"); got != itoa(len(body)) {
			t.Errorf("GET /%s Content-Length = %q, want %d", path, got, len(body))
		}
		if got := rec.Header().Get("Last-Modified"); got != "" {
			t.Errorf("GET /%s Last-Modified = %q, want none", path, got)
		}
	}
}

func TestHandlerServesEveryRealBuildFile(t *testing.T) {
	t.Parallel()
	for _, build := range []string{"probe", "d1", "d2"} {
		b := loadTestdata(t, build)
		h, err := b.Handler(assets.HandlerOptions{})
		if err != nil {
			t.Fatalf("%s Handler: %v", build, err)
		}
		for _, rel := range assetFiles(t, build) {
			rec := newRecorder(h, "/"+rel)
			if rec.Code != http.StatusOK {
				t.Errorf("%s GET /%s = %d, want 200", build, rel, rec.Code)
				continue
			}
			want := testdataFile(t, build, rel)
			if !bytes.Equal(rec.Body.Bytes(), want) {
				t.Errorf("%s GET /%s served different bytes", build, rel)
			}
			etag := rec.Header().Get("ETag")
			if etag != `"`+wantIntegrity(want)+`"` {
				t.Errorf("%s GET /%s ETag = %q, want quoted served-byte integrity", build, rel, etag)
			}
			if rec.Header().Get("Content-Type") == "" {
				t.Errorf("%s GET /%s has no Content-Type", build, rel)
			}
		}
	}
}

func assetFiles(t *testing.T, build string) []string {
	t.Helper()
	dir := filepath.Join("testdata", build, "assets")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, "assets/"+e.Name())
		}
	}
	return out
}

func TestHandlerCachePolicyDoesNotGuessFromNames(t *testing.T) {
	t.Parallel()
	h := mustHandler(t, handlerFS(), assets.HandlerOptions{})
	for _, path := range []string{
		"/apple-touch-icon-precomposed.png",
		"/app-manifest.json",
		"/assets/my-component-library.js",
		"/assets/app-12345678.js",
		"/assets/LOGO-UPPER.PNG",
	} {
		rec := newRecorder(h, path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", path, got)
		}
		if strings.Contains(strings.ToLower(rec.Header().Get("Cache-Control")), "immutable") {
			t.Errorf("%s was marked immutable: %q", path, rec.Header().Get("Cache-Control"))
		}
	}
}

func TestHandlerImmutableOptIn(t *testing.T) {
	t.Parallel()
	const immutable = "public, max-age=31536000, immutable"
	h := mustHandler(t, handlerFS(), assets.HandlerOptions{Immutable: true})
	for _, path := range []string{
		"/apple-touch-icon-precomposed.png",
		"/app-manifest.json",
		"/assets/my-component-library.js",
		"/assets/app-12345678.js",
	} {
		rec := newRecorder(h, path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != immutable {
			t.Errorf("%s Cache-Control = %q, want %q with Immutable opt-in", path, got, immutable)
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Range", "bytes=0-1")
		rangeRec := httptest.NewRecorder()
		h.ServeHTTP(rangeRec, req)
		if rangeRec.Code != http.StatusPartialContent {
			t.Errorf("Range %s = %d", path, rangeRec.Code)
		}
		if got := rangeRec.Header().Get("Cache-Control"); got != immutable {
			t.Errorf("Range %s Cache-Control = %q, want %q", path, got, immutable)
		}
	}
	def := mustHandler(t, handlerFS(), assets.HandlerOptions{})
	rec := newRecorder(def, "/assets/app-12345678.js")
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("default Cache-Control = %q, want no-cache", got)
	}
}

func TestHandlerMethodsRangeHeadETag(t *testing.T) {
	t.Parallel()
	h := mustHandler(t, handlerFS(), assets.HandlerOptions{})
	do := func(method, path string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
		rec := do(method, "/assets/site.css", nil)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s status=%d Allow=%q, want 405 GET, HEAD", method, rec.Code, rec.Header().Get("Allow"))
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s Cache-Control = %q, want no-store", method, rec.Header().Get("Cache-Control"))
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s nosniff = %q", method, rec.Header().Get("X-Content-Type-Options"))
		}
	}

	get := do(http.MethodGet, "/assets/site.css", nil)
	if get.Code != http.StatusOK || get.Body.String() != "body{color:red}\n" {
		t.Fatalf("GET status=%d body=%q", get.Code, get.Body.String())
	}
	etag := get.Header().Get("ETag")
	if etag != `"`+mustIntegrity(t, "body{color:red}\n")+`"` {
		t.Errorf("ETag = %q", etag)
	}
	if get.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("GET nosniff = %q", get.Header().Get("X-Content-Type-Options"))
	}

	head := do(http.MethodHead, "/assets/site.css", nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Errorf("HEAD status=%d len=%d", head.Code, head.Body.Len())
	}
	if head.Header().Get("Content-Length") != itoa(get.Body.Len()) || head.Header().Get("ETag") != etag {
		t.Errorf("HEAD Content-Length=%q ETag=%q, want %d and %q", head.Header().Get("Content-Length"), head.Header().Get("ETag"), get.Body.Len(), etag)
	}
	if head.Header().Get("Last-Modified") != "" {
		t.Errorf("HEAD Last-Modified = %q, want none", head.Header().Get("Last-Modified"))
	}

	rng := do(http.MethodGet, "/assets/site.css", map[string]string{"Range": "bytes=0-3"})
	if rng.Code != http.StatusPartialContent || rng.Body.String() != "body" {
		t.Errorf("Range status=%d body=%q, want 206 body", rng.Code, rng.Body.String())
	}
	if !strings.HasPrefix(rng.Header().Get("Content-Range"), "bytes 0-3/") {
		t.Errorf("Range Content-Range = %q", rng.Header().Get("Content-Range"))
	}

	notModified := do(http.MethodGet, "/assets/site.css", map[string]string{"If-None-Match": etag})
	if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 {
		t.Errorf("If-None-Match status=%d len=%d, want 304 empty", notModified.Code, notModified.Body.Len())
	}
	if notModified.Header().Get("ETag") != etag || notModified.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("304 ETag=%q Cache-Control=%q", notModified.Header().Get("ETag"), notModified.Header().Get("Cache-Control"))
	}
	if notModified.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("304 nosniff = %q", notModified.Header().Get("X-Content-Type-Options"))
	}

	otherEtag := do(http.MethodGet, "/assets/site.css", map[string]string{"If-None-Match": `"sha384-other"`})
	if otherEtag.Code != http.StatusOK {
		t.Errorf("If-None-Match mismatch status = %d, want 200", otherEtag.Code)
	}
}

func TestHandlerUnlistedAndTraversalAre404(t *testing.T) {
	t.Parallel()
	h := mustHandler(t, handlerFS(), assets.HandlerOptions{})
	bad := []string{
		"/", "/assets", "/assets/", "/robots.txt", "/favicon.ico", "/public/extra.txt",
		"/.vite/manifest.json", "/assets/app-12345678.js.map",
		"/assets/my-component-library.js.gz", "/assets/my-component-library.js.br",
		"/assets/missing.js", "/.env", "/assets/../.vite/manifest.json",
		"/assets/./my-component-library.js",
	}
	for _, p := range bad {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL = &url.URL{Path: p}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("404 %s Cache-Control = %q, want no-store", p, rec.Header().Get("Cache-Control"))
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("404 %s nosniff = %q", p, rec.Header().Get("X-Content-Type-Options"))
		}
	}
}

func TestHandlerIgnoresPreparedCompressedFiles(t *testing.T) {
	t.Parallel()
	h := mustHandler(t, handlerFS(), assets.HandlerOptions{})
	for _, accept := range []string{"br, gzip", "br;q=0, *", "br;Q=0", "BR", "gzip", "*"} {
		req := httptest.NewRequest(http.MethodGet, "/assets/my-component-library.js", nil)
		req.Header.Set("Accept-Encoding", accept)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("Accept-Encoding %q status = %d", accept, rec.Code)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Accept-Encoding %q got Content-Encoding %q, want identity", accept, got)
		}
		if got := rec.Header().Get("Vary"); got != "" {
			t.Errorf("Accept-Encoding %q got Vary %q, want none", accept, got)
		}
		if rec.Body.String() != "console.log('main');\n" {
			t.Errorf("Accept-Encoding %q body = %q, want original bytes", accept, rec.Body.String())
		}
	}
	for _, p := range []string{"/assets/my-component-library.js.gz", "/assets/my-component-library.js.br"} {
		rec := newRecorder(h, p)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}

func TestHandlerContentTypes(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"a.js":          "text/javascript; charset=utf-8",
		"a.mjs":         "text/javascript; charset=utf-8",
		"a.css":         "text/css; charset=utf-8",
		"a.html":        "text/html; charset=utf-8",
		"a.json":        "application/json",
		"a.webmanifest": "application/manifest+json",
		"a.svg":         "image/svg+xml",
		"a.apng":        "image/apng",
		"a.png":         "image/png",
		"a.bmp":         "image/bmp",
		"a.jpg":         "image/jpeg",
		"a.jpeg":        "image/jpeg",
		"a.jpe":         "image/jpeg",
		"a.jfif":        "image/jpeg",
		"a.pjpeg":       "image/jpeg",
		"a.pjp":         "image/jpeg",
		"a.gif":         "image/gif",
		"a.webp":        "image/webp",
		"a.avif":        "image/avif",
		"a.jxl":         "image/jxl",
		"a.ico":         "image/x-icon",
		"a.cur":         "image/x-icon",
		"a.woff":        "font/woff",
		"a.woff2":       "font/woff2",
		"a.ttf":         "font/ttf",
		"a.otf":         "font/otf",
		"a.eot":         "application/vnd.ms-fontobject",
		"a.wasm":        "application/wasm",
		"a.pdf":         "application/pdf",
		"a.txt":         "text/plain; charset=utf-8",
		"a.vtt":         "text/vtt; charset=utf-8",
		"a.xml":         "application/xml",
		"a.mp4":         "video/mp4",
		"a.webm":        "video/webm",
		"a.mov":         "video/quicktime",
		"a.ogg":         "audio/ogg",
		"a.mp3":         "audio/mpeg",
		"a.wav":         "audio/wav",
		"a.flac":        "audio/flac",
		"a.aac":         "audio/aac",
		"a.opus":        "audio/ogg",
		"a.m4a":         "audio/mp4",
		"a.unknown":     "application/octet-stream",
		"A.PNG":         "image/png",
	}
	fsys := fstest.MapFS{}
	var manifest strings.Builder
	manifest.WriteString("{")
	first := true
	for name := range cases {
		fsys["assets/"+name] = &fstest.MapFile{Data: []byte("x")}
		if !first {
			manifest.WriteString(",")
		}
		first = false
		manifest.WriteString(quoteJSON(name) + `:{"file":` + quoteJSON("assets/"+name) + `}`)
	}
	manifest.WriteString("}")
	fsys[".vite/manifest.json"] = &fstest.MapFile{Data: []byte(manifest.String())}
	b, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range cases {
		rec := newRecorder(h, "/assets/"+name)
		if rec.Code != http.StatusOK {
			t.Errorf("GET /assets/%s = %d", name, rec.Code)
			continue
		}
		if got := rec.Header().Get("Content-Type"); got != want {
			t.Errorf("%s Content-Type = %q, want %q", name, got, want)
		}
	}
}

func TestHandlerBasePaths(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		base, url, okPath string
	}{
		{"/app/", "/app/assets/a.js", "/app/assets/a.js"},
		{"/assets/", "/assets/assets/a.js", "/assets/assets/a.js"},
		{"https://cdn.example/x/", "https://cdn.example/x/assets/a.js", "/x/assets/a.js"},
	} {
		fsys := fstest.MapFS{
			"m.json":      {Data: []byte(`{"a.js":{"file":"assets/a.js","isEntry":true}}`)},
			"assets/a.js": {Data: []byte("a")},
		}
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json", BaseURL: tc.base})
		if err != nil {
			t.Fatalf("base %q: %v", tc.base, err)
		}
		f, err := b.Lookup("a.js")
		if err != nil {
			t.Fatal(err)
		}
		if f.URL != tc.url {
			t.Errorf("base %q URL = %q, want %q", tc.base, f.URL, tc.url)
		}
		h, err := b.Handler(assets.HandlerOptions{})
		if err != nil {
			t.Fatal(err)
		}
		rec := newRecorder(h, tc.okPath)
		if rec.Code != http.StatusOK || rec.Body.String() != "a" {
			t.Errorf("base %q handler GET %s status=%d body=%q", tc.base, tc.okPath, rec.Code, rec.Body.String())
		}
		rec = newRecorder(h, "/assets/a.js")
		if rec.Code != http.StatusNotFound {
			t.Errorf("base %q handler GET /assets/a.js = %d, want 404", tc.base, rec.Code)
		}
	}
}

func TestHandlerSnapshotAndImmutableCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".vite/manifest.json", []byte(`{"a.js":{"file":"assets/a.js","isEntry":true}}`))
	write("assets/a.js", []byte("original"))
	b, err := assets.New(assets.Config{FS: os.DirFS(dir)})
	if err != nil {
		t.Fatal(err)
	}
	h, err := b.Handler(assets.HandlerOptions{Immutable: true})
	if err != nil {
		t.Fatal(err)
	}
	rec := newRecorder(h, "/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "original" {
		t.Fatalf("before change status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	write("assets/a.js", []byte("changed!"))
	rec = newRecorder(h, "/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "original" {
		t.Errorf("old handler after change status=%d body=%q, want verified snapshot", rec.Code, rec.Body.String())
	}
	if _, err := b.Handler(assets.HandlerOptions{}); !errors.Is(err, assets.ErrIntegrityMismatch) {
		t.Errorf("new Handler after change err = %v, want ErrIntegrityMismatch", err)
	}
	write("assets/a.js", []byte("original"))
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

type countingFS struct {
	fsys  fs.FS
	opens atomic.Int64
}

func (c *countingFS) Open(name string) (fs.File, error) {
	c.opens.Add(1)
	return c.fsys.Open(name)
}

// Not parallel: runtime.MemStats counts the whole process, so tests running
// at the same time would add their own memory to the measurement.
func TestHandlerReadsOnceAndDoesNotAllocateFileSizePerRequest(t *testing.T) {
	const size = 8 << 20
	cfs := &countingFS{fsys: fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{"big.js":{"file":"assets/big.js","isEntry":true}}`)},
		"assets/big.js":       {Data: bytes.Repeat([]byte("a"), size)},
	}}
	b, err := assets.New(assets.Config{FS: cfs})
	if err != nil {
		t.Fatal(err)
	}
	opensBefore := cfs.opens.Load()
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opensAfter := cfs.opens.Load()
	if got := opensAfter - opensBefore; got != 1 {
		t.Fatalf("Handler opened files %d times, want 1", got)
	}
	f, err := b.Lookup("big.js")
	if err != nil {
		t.Fatal(err)
	}
	etag := `"` + f.Integrity + `"`
	rangeReq := httptest.NewRequest(http.MethodGet, "/assets/big.js", nil)
	rangeReq.Header.Set("Range", "bytes=0-0")
	condReq := httptest.NewRequest(http.MethodGet, "/assets/big.js", nil)
	condReq.Header.Set("If-None-Match", etag)
	sink := &sinkResponseWriter{header: make(http.Header)}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := range 64 {
		sink.reset()
		h.ServeHTTP(sink, rangeReq)
		if sink.status != http.StatusPartialContent || sink.written != 1 {
			t.Fatalf("range request %d status=%d written=%d", i, sink.status, sink.written)
		}
	}
	for i := range 64 {
		sink.reset()
		h.ServeHTTP(sink, condReq)
		if sink.status != http.StatusNotModified || sink.written != 0 {
			t.Fatalf("conditional request %d status=%d written=%d", i, sink.status, sink.written)
		}
	}
	runtime.ReadMemStats(&after)
	if got := cfs.opens.Load(); got != opensAfter {
		t.Errorf("requests opened the fs: opens %d -> %d, want no reads after Handler", opensAfter, got)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > size/2 {
		t.Errorf("128 range/304 requests allocated %d bytes for a %d-byte file, want well under its size", allocated, size)
	}
}

// sinkResponseWriter counts the response without buffering the body, so the
// allocation test measures the handler rather than the test recorder.
type sinkResponseWriter struct {
	header  http.Header
	status  int
	written int64
}

func (s *sinkResponseWriter) reset() {
	clear(s.header)
	s.status = 0
	s.written = 0
}

func (s *sinkResponseWriter) Header() http.Header { return s.header }

func (s *sinkResponseWriter) WriteHeader(status int) { s.status = status }

func (s *sinkResponseWriter) Write(p []byte) (int, error) {
	s.written += int64(len(p))
	return len(p), nil
}

func (s *sinkResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	var buf [4096]byte
	var total int64
	for {
		n, err := r.Read(buf[:])
		if n > 0 {
			total += int64(n)
			s.written += int64(n)
		}
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

func TestHandlerReadsEveryListedFileOnce(t *testing.T) {
	t.Parallel()
	cfs := &countingFS{fsys: handlerFS()}
	b, err := assets.New(assets.Config{FS: cfs})
	if err != nil {
		t.Fatal(err)
	}
	// Five manifest entries list seven distinct files.
	before := cfs.opens.Load()
	if _, err := b.Handler(assets.HandlerOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := cfs.opens.Load() - before; got != 7 {
		t.Errorf("Handler opens = %d, want 7 (one per listed file)", got)
	}
}
