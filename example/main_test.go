package main

import (
	"bytes"
	"crypto/sha512"
	"embed"
	"encoding/base64"
	"errors"
	"html"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/concertalis/assets"
	"github.com/concertalis/assets/example/viewmodels"
	"github.com/concertalis/assets/example/views"
	"github.com/concertalis/libretto/source"
	"github.com/concertalis/libretto/syntax"
)

// //go:embed dist skips .vite because embed omits dot directories.
//
//go:embed dist
var embeddedPlain embed.FS

func testDist(t *testing.T) fs.FS {
	t.Helper()
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		t.Fatal(err)
	}
	return dist
}

func testMux(app *example) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", app.handleHTML)
	mux.HandleFunc("GET /admin", app.handleAdmin)
	mux.HandleFunc("GET /libretto", app.handleLibretto)
	mux.Handle("/", app.static)
	return mux
}

func integrity(data []byte) string {
	sum := sha512.Sum384(data)
	return "sha384-" + base64.StdEncoding.EncodeToString(sum[:])
}

func TestEmbedDirectives(t *testing.T) {
	plain, err := fs.Sub(embeddedPlain, "dist")
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := fs.Stat(plain, ".vite/manifest.json"); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("//go:embed dist unexpectedly contains .vite/manifest.json: %v", statErr)
	}
	if _, newErr := assets.New(assets.Config{FS: plain}); !errors.Is(newErr, assets.ErrMissingManifest) {
		t.Fatalf("plain embed New err = %v, want ErrMissingManifest", newErr)
	}
	all, err := fs.Sub(embedded, "dist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(all, ".vite/manifest.json"); err != nil {
		t.Fatalf("//go:embed all:dist is missing .vite/manifest.json: %v", err)
	}
	if _, err := assets.New(assets.Config{FS: all}); err != nil {
		t.Fatalf("all embed New: %v", err)
	}
}

type htmlAddress struct {
	url       string
	integrity string
	cross     string
	tag       string
}

func htmlAddresses(markup string) []htmlAddress {
	decoded := html.UnescapeString(markup)
	tagRE := regexp.MustCompile(`<(?:script|link|img)\b[^>]*>`)
	attrRE := regexp.MustCompile(`\b(src|href|integrity|crossorigin|rel)="([^"]*)"`)
	var out []htmlAddress
	for _, tag := range tagRE.FindAllString(decoded, -1) {
		attrs := map[string]string{}
		for _, m := range attrRE.FindAllStringSubmatch(tag, -1) {
			attrs[m[1]] = m[2]
		}
		addr := attrs["src"]
		if addr == "" && attrs["rel"] != "" {
			addr = attrs["href"]
		}
		if addr == "" {
			continue
		}
		out = append(out, htmlAddress{
			url:       addr,
			integrity: attrs["integrity"],
			cross:     attrs["crossorigin"],
			tag:       tag,
		})
	}
	return out
}

// verifyAddresses fetches every address found in an HTML page and checks that
// it answers 200 and that its integrity attribute matches the received bytes.
func verifyAddresses(t *testing.T, client *http.Client, pageURL string, body []byte, app *example) {
	t.Helper()
	base, err := url.Parse(pageURL)
	if err != nil {
		t.Fatal(err)
	}
	addresses := htmlAddresses(string(body))
	if len(addresses) == 0 {
		t.Fatalf("page %s has no asset addresses", pageURL)
	}
	seen := map[string]bool{}
	for _, a := range addresses {
		ref, err := url.Parse(a.url)
		if err != nil {
			t.Fatalf("page %s address %q: %v", pageURL, a.url, err)
		}
		full := base.ResolveReference(ref).String()
		if seen[full] {
			continue
		}
		seen[full] = true
		req, err := http.NewRequest(http.MethodGet, full, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", "identity")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", full, err)
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("address %s from %s answered %d, want 200", a.url, pageURL, resp.StatusCode)
			continue
		}
		got := integrity(data)
		if a.integrity != "" {
			if got != a.integrity {
				t.Errorf("address %s integrity attribute %q does not match bytes %q", a.url, a.integrity, got)
			}
			if a.cross != "anonymous" {
				t.Errorf("address %s crossorigin = %q, want anonymous", a.url, a.cross)
			}
		} else {
			if !strings.HasPrefix(a.tag, "<img") {
				t.Errorf("address %s in %s has no integrity attribute: %s", a.url, pageURL, a.tag)
			}
			if strings.HasPrefix(a.tag, "<img") && a.url == app.logo.URL && got != app.logo.Integrity {
				t.Errorf("logo bytes integrity %q, want %q", got, app.logo.Integrity)
			}
		}
	}
}

func TestCompleteExampleOverHTTP(t *testing.T) {
	dist := testDist(t)
	app, err := newExample(dist, "/")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(testMux(app))
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second

	nonceRE := regexp.MustCompile(`'nonce-([A-Za-z0-9_-]+)'`)

	resp, err := client.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	mainBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("page Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("page Content-Type = %q", ct)
	}
	m := nonceRE.FindStringSubmatch(resp.Header.Get("Content-Security-Policy"))
	if len(m) != 2 {
		t.Fatalf("CSP = %q", resp.Header.Get("Content-Security-Policy"))
	}
	if !strings.Contains(string(mainBody), `nonce="`+m[1]+`"`) {
		t.Errorf("main page missing nonce %q", m[1])
	}
	mainHTML := html.UnescapeString(string(mainBody))
	for _, want := range []string{
		`<link rel="stylesheet" href="/assets/base-W1erjkBN.css" integrity="` + app.mainEntry.Styles[0].Integrity + `" crossorigin="anonymous">`,
		`<img src="/assets/logo-D0rTaHjA.png" alt="Logo">`,
		`<script type="module" src="/assets/main-AEXlUhJ2.js" integrity="` + app.mainEntry.Script.Integrity + `" crossorigin="anonymous" nonce="` + m[1] + `"></script>`,
	} {
		if !strings.Contains(mainHTML, want) {
			t.Errorf("main page missing %q\n%s", want, mainHTML)
		}
	}
	if strings.Contains(mainHTML, "modulepreload") {
		t.Errorf("main page unexpectedly has a preload: %s", mainHTML)
	}
	for _, bad := range []string{"lazy", "admin"} {
		if strings.Contains(mainHTML, bad) {
			t.Errorf("main page leaked %q", bad)
		}
	}
	verifyAddresses(t, client, server.URL+"/", mainBody, app)

	var nonces []string
	for _, path := range []string{"/admin", "/libretto"} {
		resp, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", path, resp.StatusCode)
		}
		markup := html.UnescapeString(string(body))
		m := nonceRE.FindStringSubmatch(resp.Header.Get("Content-Security-Policy"))
		if len(m) != 2 {
			t.Fatalf("%s CSP = %q", path, resp.Header.Get("Content-Security-Policy"))
		}
		if resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s Cache-Control = %q", path, resp.Header.Get("Cache-Control"))
		}
		if resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("%s Content-Type = %q", path, resp.Header.Get("Content-Type"))
		}
		nonces = append(nonces, m[1])
		if !strings.Contains(markup, `nonce="`+m[1]+`"`) {
			t.Errorf("%s missing nonce %q\n%s", path, m[1], markup)
		}
		for _, want := range []string{
			`<link rel="stylesheet" href="/assets/base-W1erjkBN.css" integrity="` + app.adminEntry.Styles[0].Integrity + `" crossorigin="anonymous">`,
			`<link rel="modulepreload" href="/assets/shared-ByledO34.js" integrity="` + app.adminEntry.Preloads[0].Integrity + `" crossorigin="anonymous">`,
			`<img src="/assets/logo-D0rTaHjA.png" alt="Logo">`,
			`<script type="module" src="/assets/admin-B-vnwyjR.js" integrity="` + app.adminEntry.Script.Integrity + `" crossorigin="anonymous" nonce="` + m[1] + `"></script>`,
		} {
			if !strings.Contains(markup, want) {
				t.Errorf("%s missing %q\n%s", path, want, markup)
			}
		}
		if strings.Contains(markup, "lazy") {
			t.Errorf("%s leaked the dynamic import", path)
		}
		verifyAddresses(t, client, server.URL+path, body, app)
	}
	if nonces[0] == nonces[1] {
		t.Errorf("nonce reused between responses: %q", nonces[0])
	}

	files := []struct {
		url, ctype, integrity string
	}{
		{"/assets/main-AEXlUhJ2.js", "text/javascript; charset=utf-8", app.mainEntry.Script.Integrity},
		{"/assets/admin-B-vnwyjR.js", "text/javascript; charset=utf-8", app.adminEntry.Script.Integrity},
		{"/assets/shared-ByledO34.js", "text/javascript; charset=utf-8", app.adminEntry.Preloads[0].Integrity},
		{"/assets/base-W1erjkBN.css", "text/css; charset=utf-8", app.adminEntry.Styles[0].Integrity},
		{"/assets/logo-D0rTaHjA.png", "image/png", app.logo.Integrity},
	}
	for _, tc := range files {
		req, _ := http.NewRequest(http.MethodGet, server.URL+tc.url, nil)
		req.Header.Set("Accept-Encoding", "identity")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", tc.url, resp.StatusCode)
		}
		if got := integrity(body); got != tc.integrity {
			t.Errorf("%s served integrity = %s, want %s", tc.url, got, tc.integrity)
		}
		if got := resp.Header.Get("Content-Type"); got != tc.ctype {
			t.Errorf("%s Content-Type = %q, want %q", tc.url, got, tc.ctype)
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s X-Content-Type-Options = %q", tc.url, got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", tc.url, got)
		}
		etag := resp.Header.Get("ETag")
		if etag != `"`+tc.integrity+`"` {
			t.Errorf("%s ETag = %q, want quoted integrity", tc.url, etag)
		}
		if resp.Header.Get("Content-Length") == "" {
			t.Errorf("%s has no Content-Length", tc.url)
		}

		headReq, _ := http.NewRequest(http.MethodHead, server.URL+tc.url, nil)
		headResp, err := client.Do(headReq)
		if err != nil {
			t.Fatal(err)
		}
		headBody, _ := io.ReadAll(headResp.Body)
		_ = headResp.Body.Close()
		if headResp.StatusCode != http.StatusOK || len(headBody) != 0 {
			t.Errorf("HEAD %s status=%d bodyLen=%d", tc.url, headResp.StatusCode, len(headBody))
		}
		if headResp.Header.Get("Content-Length") != resp.Header.Get("Content-Length") || headResp.Header.Get("ETag") != etag {
			t.Errorf("HEAD %s headers differ from GET", tc.url)
		}

		rangeReq, _ := http.NewRequest(http.MethodGet, server.URL+tc.url, nil)
		rangeReq.Header.Set("Range", "bytes=0-3")
		rangeResp, err := client.Do(rangeReq)
		if err != nil {
			t.Fatal(err)
		}
		rangeBody, _ := io.ReadAll(rangeResp.Body)
		_ = rangeResp.Body.Close()
		if rangeResp.StatusCode != http.StatusPartialContent || !bytes.Equal(rangeBody, body[:4]) {
			t.Errorf("Range %s status=%d body=%q want %q", tc.url, rangeResp.StatusCode, rangeBody, body[:4])
		}
		if !strings.HasPrefix(rangeResp.Header.Get("Content-Range"), "bytes 0-3/") {
			t.Errorf("Range %s Content-Range = %q", tc.url, rangeResp.Header.Get("Content-Range"))
		}

		cacheReq, _ := http.NewRequest(http.MethodGet, server.URL+tc.url, nil)
		cacheReq.Header.Set("If-None-Match", etag)
		cacheResp, err := client.Do(cacheReq)
		if err != nil {
			t.Fatal(err)
		}
		cacheBody, _ := io.ReadAll(cacheResp.Body)
		_ = cacheResp.Body.Close()
		if cacheResp.StatusCode != http.StatusNotModified || len(cacheBody) != 0 {
			t.Errorf("If-None-Match %s status=%d bodyLen=%d", tc.url, cacheResp.StatusCode, len(cacheBody))
		}
	}

	for _, path := range []string{
		"/assets/missing.js",
		"/.vite/manifest.json",
		"/assets/../.vite/manifest.json",
		"/assets/%2e%2e/.vite/manifest.json",
		"/assets/",
		"/assets/main-AEXlUhJ2.js.map",
		"/robots.txt",
	} {
		resp, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/assets/main-AEXlUhJ2.js", nil)
	rec := httptest.NewRecorder()
	app.static.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST status=%d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestCDNBase(t *testing.T) {
	dist := testDist(t)
	app, err := newExample(dist, "https://cdn.example/x/")
	if err != nil {
		t.Fatal(err)
	}
	for _, render := range []struct {
		page func(viewmodels.Page) ([]byte, error)
		name string
	}{
		{func(page viewmodels.Page) ([]byte, error) {
			var buf bytes.Buffer
			err := app.page.Execute(&buf, page)
			return buf.Bytes(), err
		}, "html/template"},
		{func(page viewmodels.Page) ([]byte, error) {
			var buf bytes.Buffer
			err := views.RenderAssets(t.Context(), &buf, views.AssetsProps{Page: page})
			return buf.Bytes(), err
		}, "libretto"},
	} {
		data, csp, err := app.newPage(app.adminEntry)
		if err != nil {
			t.Fatal(err)
		}
		body, err := render.page(data)
		if err != nil {
			t.Fatal(err)
		}
		markup := html.UnescapeString(string(body))
		if !strings.Contains(markup, `src="https://cdn.example/x/assets/admin-B-vnwyjR.js"`) {
			t.Errorf("%s CDN page missing script:\n%s", render.name, markup)
		}
		if !strings.Contains(markup, `href="https://cdn.example/x/assets/base-W1erjkBN.css"`) {
			t.Errorf("%s CDN page missing stylesheet:\n%s", render.name, markup)
		}
		if !strings.Contains(markup, `https://cdn.example/x/assets/logo-D0rTaHjA.png`) {
			t.Errorf("%s CDN page missing logo:\n%s", render.name, markup)
		}
		if !strings.Contains(csp, "'self'") {
			t.Errorf("%s CSP = %q", render.name, csp)
		}
		if !strings.Contains(markup, `crossorigin="anonymous"`) {
			t.Errorf("%s CDN page lacks crossorigin:\n%s", render.name, markup)
		}
		addresses := htmlAddresses(string(body))
		if len(addresses) != 4 {
			t.Fatalf("%s addresses = %d, want 4", render.name, len(addresses))
		}
		for _, a := range addresses {
			u, err := url.Parse(a.url)
			if err != nil {
				t.Fatal(err)
			}
			if u.Host != "cdn.example" || !strings.HasPrefix(u.Path, "/x/assets/") {
				t.Errorf("%s address = %q, want CDN path", render.name, a.url)
				continue
			}
			rec := httptest.NewRecorder()
			app.static.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u.Path, nil))
			if rec.Code != http.StatusOK {
				t.Errorf("%s GET %s = %d, want 200", render.name, u.Path, rec.Code)
				continue
			}
			got := integrity(rec.Body.Bytes())
			if a.integrity != "" && got != a.integrity {
				t.Errorf("%s %s integrity %q, want %q", render.name, a.url, a.integrity, got)
			}
		}
	}
}

func TestBrokenManifestAndCircularImports(t *testing.T) {
	broken := fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{"src/main.js":`)},
	}
	if _, err := newExample(broken, "/"); !errors.Is(err, assets.ErrInvalidManifest) {
		t.Fatalf("broken manifest err = %v, want ErrInvalidManifest", err)
	}
	if _, err := assets.New(assets.Config{FS: fstest.MapFS{}}); !errors.Is(err, assets.ErrMissingManifest) {
		t.Fatalf("missing manifest err = %v, want ErrMissingManifest", err)
	}
	fsys := fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{
		  "a.js":{"file":"a.js","isEntry":true,"imports":["b.js"],"css":["a.css"]},
		  "b.js":{"file":"b.js","imports":["a.js"],"css":["b.css"]}
		}`)},
		"a.js":  {Data: []byte("a")},
		"b.js":  {Data: []byte("b")},
		"a.css": {Data: []byte("a")},
		"b.css": {Data: []byte("b")},
	}
	b, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	e, err := b.Entry("a.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Styles) != 2 || e.Styles[0].Path != "b.css" || e.Styles[1].Path != "a.css" {
		t.Fatalf("circular Entry Styles = %+v, want imported b.css first", e.Styles)
	}
	if len(e.Preloads) != 1 || e.Preloads[0].URL != "/b.js" {
		t.Fatalf("circular Entry Preloads = %+v", e.Preloads)
	}
}

func TestLibrettoRejectsDoctypeFragment(t *testing.T) {
	_, diags := syntax.Parse(source.File{
		Name:    "page.lbt",
		Content: []byte("<!doctype html>\n@template Page()\n<p>hi</p>\n"),
	})
	if !diags.HasErrors() {
		t.Fatal("Libretto accepted a doctype as a template fragment")
	}
	_, okDiags := syntax.Parse(source.File{
		Name:    "page.lbt",
		Content: []byte("@template Page()\n<p>hi</p>\n"),
	})
	if okDiags.HasErrors() {
		t.Fatalf("Libretto rejected a valid fragment: %+v", okDiags)
	}
}

func TestStylesheetEntryTemplates(t *testing.T) {
	fsys := fstest.MapFS{
		"m.json":                    {Data: []byte(`{"src/print.css":{"file":"assets/print-Bz57l0-g.css","isEntry":true}}`)},
		"assets/print-Bz57l0-g.css": {Data: []byte("p{margin:0}\n")},
	}
	b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
	if err != nil {
		t.Fatal(err)
	}
	printEntry, err := b.Entry("src/print.css")
	if err != nil {
		t.Fatal(err)
	}
	if printEntry.Script.URL != "" {
		t.Fatalf("print Script = %+v, want zero", printEntry.Script)
	}
	if len(printEntry.Styles) != 1 || printEntry.Styles[0].URL != "/assets/print-Bz57l0-g.css" {
		t.Fatalf("print Styles = %+v", printEntry.Styles)
	}
	logo := assets.File{Path: "assets/logo.png", URL: "/assets/logo.png", Integrity: integrity([]byte("logo"))}
	page := viewmodels.Page{Entry: printEntry, Logo: logo, Nonce: "fixed"}
	tmpl := template.Must(template.New("index").Parse(pageHTML))
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, page); err != nil {
		t.Fatal(err)
	}
	markup := html.UnescapeString(buf.String())
	if !strings.Contains(markup, `<link rel="stylesheet" href="/assets/print-Bz57l0-g.css" integrity="`+printEntry.Styles[0].Integrity+`" crossorigin="anonymous">`) {
		t.Errorf("html/template missing print stylesheet:\n%s", markup)
	}
	if strings.Contains(markup, "<script") {
		t.Errorf("html/template wrote a script tag for a stylesheet entry:\n%s", markup)
	}
	buf.Reset()
	if err := views.RenderAssets(t.Context(), &buf, views.AssetsProps{Page: page}); err != nil {
		t.Fatal(err)
	}
	librettoMarkup := html.UnescapeString(buf.String())
	if !strings.Contains(librettoMarkup, `<link rel="stylesheet" href="/assets/print-Bz57l0-g.css" integrity="`+printEntry.Styles[0].Integrity+`" crossorigin="anonymous">`) {
		t.Errorf("Libretto missing print stylesheet:\n%s", librettoMarkup)
	}
	if strings.Contains(librettoMarkup, "<script") {
		t.Errorf("Libretto wrote a script tag for a stylesheet entry:\n%s", librettoMarkup)
	}
}

func TestMutableFSThroughExample(t *testing.T) {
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
	write(".vite/manifest.json", []byte(`{
	  "src/main.js":{"file":"assets/main.js","isEntry":true,"css":["assets/main.css"]},
	  "src/admin.js":{"file":"assets/admin.js","isEntry":true},
	  "src/logo.png":{"file":"assets/logo.png"},
	  "src/lookalike.js":{"file":"apple-touch-icon-precomposed.png","isEntry":true}
	}`))
	write("assets/main.js", []byte("main"))
	write("assets/main.css", []byte("css"))
	write("assets/admin.js", []byte("admin"))
	write("assets/logo.png", []byte("logo"))
	write("apple-touch-icon-precomposed.png", []byte("icon"))
	write("robots.txt", []byte("User-agent: *\n"))
	write("assets/main.js.gz", []byte("not-served"))
	app, err := newExample(os.DirFS(dir), "/")
	if err != nil {
		t.Fatal(err)
	}
	h := testMux(app)
	check := func(method, path string, wantCode int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		if rec.Code != wantCode {
			t.Errorf("%s %s = %d, want %d", method, path, rec.Code, wantCode)
		}
		return rec
	}
	rec := check(http.MethodGet, "/assets/main.js", 200)
	if rec.Body.String() != "main" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("main body=%q cache=%q", rec.Body.String(), rec.Header().Get("Cache-Control"))
	}
	rec = check(http.MethodGet, "/apple-touch-icon-precomposed.png", 200)
	if strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("lookalike name was immutable: %q", rec.Header().Get("Cache-Control"))
	}
	check(http.MethodGet, "/robots.txt", 404)
	check(http.MethodGet, "/assets/main.js.gz", 404)
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/assets/main.js", nil)
	req.Header.Set("Accept-Encoding", "br, gzip")
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "main" {
		t.Errorf("compressed request got encoding=%q body=%q", rec.Header().Get("Content-Encoding"), rec.Body.String())
	}
	write("assets/main.js", []byte("changed"))
	rec = check(http.MethodGet, "/assets/main.js", 200)
	if rec.Body.String() != "main" {
		t.Errorf("after change body=%q, want cached original", rec.Body.String())
	}
}
