package assets_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func mountBundle(t *testing.T, base string) (assets.Config, *assets.Bundle) {
	t.Helper()
	fsys := fstest.MapFS{
		"m.json":      {Data: []byte(`{"a.js":{"file":"assets/a.js","isEntry":true}}`)},
		"assets/a.js": {Data: []byte("a")},
	}
	cfg := assets.Config{FS: fsys, Manifest: "m.json", BaseURL: base}
	b, err := assets.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, b
}

func TestHandlerInServeMuxAtRoot(t *testing.T) {
	t.Parallel()
	_, b := mountBundle(t, "/")
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("page"))
	})
	mux.Handle("/", h)

	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := srv.Client()
	for path, want := range map[string]struct {
		body string
		code int
	}{
		"/":                    {"page", 200},
		"/assets/a.js":         {"a", 200},
		"/assets/none":         {"", 404},
		"/.vite/manifest.json": {"", 404},
	} {
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 512)
		n, _ := resp.Body.Read(buf)
		_ = resp.Body.Close()
		if resp.StatusCode != want.code {
			t.Errorf("GET %s = %d, want %d", path, resp.StatusCode, want.code)
		}
		if want.body != "" && string(buf[:n]) != want.body {
			t.Errorf("GET %s body = %q, want %q", path, buf[:n], want.body)
		}
	}
}

func TestHandlerInServeMuxWithAppBase(t *testing.T) {
	t.Parallel()
	_, b := mountBundle(t, "/app/")
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/app/", h)
	rec := newRecorder(mux, "/app/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "a" {
		t.Errorf("GET /app/assets/a.js status=%d body=%q", rec.Code, rec.Body.String())
	}
	rec = newRecorder(mux, "/assets/a.js")
	if rec.Code != 404 {
		t.Errorf("GET /assets/a.js status=%d, want 404", rec.Code)
	}
}

func TestHandlerBehindStripPrefix(t *testing.T) {
	t.Parallel()
	_, b := mountBundle(t, "/")
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// StripPrefix removes its prefix from the path without adding a slash,
	// so stripping "/static" (not "/static/") leaves the public path
	// "/assets/a.js" intact.
	mux := http.NewServeMux()
	mux.Handle("/static/", http.StripPrefix("/static", h))
	rec := newRecorder(mux, "/static/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "a" {
		t.Errorf("GET /static/assets/a.js status=%d body=%q", rec.Code, rec.Body.String())
	}
	strippedSlash := http.StripPrefix("/static/", h)
	rec = newRecorder(strippedSlash, "/static/assets/a.js")
	if rec.Code != 404 {
		t.Errorf("StripPrefix with a trailing slash status=%d, want 404 (path lost its leading slash)", rec.Code)
	}

	// Stripping the base path itself leaves a path that does not include the
	// public base prefix, so the handler must not match it.
	_, appBundle := mountBundle(t, "/app/")
	appHandler, err := appBundle.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	strippedBase := http.StripPrefix("/app", appHandler)
	rec = newRecorder(strippedBase, "/app/assets/a.js")
	if rec.Code != 404 {
		t.Errorf("StripPrefix of the base path status=%d, want 404", rec.Code)
	}
}

func TestHandlerWithCDNBase(t *testing.T) {
	t.Parallel()
	_, b := mountBundle(t, "https://cdn.example/x/")
	f, err := b.Lookup("a.js")
	if err != nil {
		t.Fatal(err)
	}
	if f.URL != "https://cdn.example/x/assets/a.js" {
		t.Errorf("CDN URL = %q", f.URL)
	}
	h, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// The handler matches the path of the CDN URL on whatever host serves it.
	rec := newRecorder(h, "/x/assets/a.js")
	if rec.Code != 200 || rec.Body.String() != "a" {
		t.Errorf("GET /x/assets/a.js status=%d body=%q", rec.Code, rec.Body.String())
	}
	rec = newRecorder(h, "/assets/a.js")
	if rec.Code != 404 {
		t.Errorf("GET /assets/a.js status=%d, want 404", rec.Code)
	}
}
