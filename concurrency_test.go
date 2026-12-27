package assets_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func buildTagged(t *testing.T, tag string) *assets.Bundle {
	t.Helper()
	fsys := fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{
		  "src/main.js":{"file":"assets/main-` + tag + `.js","isEntry":true,"css":["assets/site-` + tag + `.css"]},
		  "src/shared.js":{"file":"assets/shared-` + tag + `.js","isEntry":true}
		}`)},
		"assets/main-" + tag + ".js":   {Data: []byte("main-" + tag)},
		"assets/shared-" + tag + ".js": {Data: []byte("shared-" + tag)},
		"assets/site-" + tag + ".css":  {Data: []byte("css-" + tag)},
	}
	b, err := assets.New(assets.Config{FS: fsys})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type handlerCheck struct {
	h    http.Handler
	etag string
	tag  string
}

func TestTwoBundlesCoexistAndNewDoesNotMutateOld(t *testing.T) {
	t.Parallel()
	oldBundle := buildTagged(t, "old")
	oldEntry, err := oldBundle.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	newBundle := buildTagged(t, "new")
	newEntry, err := newBundle.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	if oldEntry.Script.URL != "/assets/main-old.js" || newEntry.Script.URL != "/assets/main-new.js" {
		t.Errorf("old/new URLs = %q / %q", oldEntry.Script.URL, newEntry.Script.URL)
	}
	if oldEntry.Styles[0].URL != "/assets/site-old.css" || newEntry.Styles[0].URL != "/assets/site-new.css" {
		t.Errorf("old/new style URLs = %q / %q", oldEntry.Styles[0].URL, newEntry.Styles[0].URL)
	}
	after, err := oldBundle.Entry("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	if after.Script.Path != oldEntry.Script.Path || after.Styles[0].Path != oldEntry.Styles[0].Path || after.Script.Integrity != oldEntry.Script.Integrity {
		t.Errorf("old bundle changed after new bundle was built: %+v", after)
	}
	oldHandler, err := oldBundle.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	newHandler, err := newBundle.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rec := newRecorder(oldHandler, "/assets/main-old.js"); rec.Code != 200 || rec.Body.String() != "main-old" {
		t.Errorf("old handler status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := newRecorder(newHandler, "/assets/main-new.js"); rec.Code != 200 || rec.Body.String() != "main-new" {
		t.Errorf("new handler status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := newRecorder(newHandler, "/assets/main-old.js"); rec.Code != 404 {
		t.Errorf("new handler served old URL with status %d", rec.Code)
	}
}

func TestConcurrentAccessAndAtomicSwap(t *testing.T) {
	t.Parallel()
	oldBundle := buildTagged(t, "old")
	newBundle := buildTagged(t, "new")
	oldHandler, err := oldBundle.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	newHandler, err := newBundle.Handler(assets.HandlerOptions{})
	if err != nil {
		t.Fatal(err)
	}

	var current atomic.Pointer[assets.Bundle]
	current.Store(oldBundle)
	var stop atomic.Bool

	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	report := func(err error) {
		select {
		case errCh <- err:
		default:
		}
	}

	// Writer swaps the active bundle while readers and handlers work.
	wg.Go(func() {
		for i := range 200 {
			if i%2 == 0 {
				current.Store(newBundle)
			} else {
				current.Store(oldBundle)
			}
		}
		stop.Store(true)
	})

	for range 8 {
		wg.Go(func() {
			for !stop.Load() {
				b := current.Load()
				e, err := b.Entry("src/main.js")
				if err != nil {
					report(fmt.Errorf("Entry: %w", err))
					return
				}
				if e.Script.URL != "/assets/main-old.js" && e.Script.URL != "/assets/main-new.js" {
					report(fmt.Errorf("unexpected URL %q", e.Script.URL))
					return
				}
				if _, err := b.Lookup("src/shared.js"); err != nil {
					report(fmt.Errorf("Lookup: %w", err))
					return
				}
			}
		})
	}

	// The same handler serves concurrent GETs, ranges, HEADs and 304s.
	handlerChecks := []handlerCheck{
		{h: oldHandler, tag: "old"},
		{h: newHandler, tag: "new"},
	}
	for i := range handlerChecks {
		b := oldBundle
		if handlerChecks[i].tag == "new" {
			b = newBundle
		}
		f, err := b.Lookup("src/main.js")
		if err != nil {
			t.Fatal(err)
		}
		handlerChecks[i].etag = `"` + f.Integrity + `"`
	}

	for _, hc := range handlerChecks {
		for range 8 {
			wg.Go(func() {
				path := "/assets/main-" + hc.tag + ".js"
				for range 50 {
					rec := httptest.NewRecorder()
					req := httptest.NewRequest(http.MethodGet, path, nil)
					hc.h.ServeHTTP(rec, req)
					if rec.Code != 200 || rec.Body.String() != "main-"+hc.tag {
						report(fmt.Errorf("GET %s status=%d body=%q", path, rec.Code, rec.Body.String()))
						return
					}
					req = httptest.NewRequest(http.MethodGet, path, nil)
					req.Header.Set("Range", "bytes=0-3")
					rec = httptest.NewRecorder()
					hc.h.ServeHTTP(rec, req)
					if rec.Code != http.StatusPartialContent || rec.Body.String() != "main" {
						report(fmt.Errorf("Range %s status=%d body=%q", path, rec.Code, rec.Body.String()))
						return
					}
					req = httptest.NewRequest(http.MethodGet, path, nil)
					req.Header.Set("If-None-Match", hc.etag)
					rec = httptest.NewRecorder()
					hc.h.ServeHTTP(rec, req)
					if rec.Code != http.StatusNotModified {
						report(fmt.Errorf("If-None-Match %s status=%d", path, rec.Code))
						return
					}
					req = httptest.NewRequest(http.MethodHead, path, nil)
					rec = httptest.NewRecorder()
					hc.h.ServeHTTP(rec, req)
					if rec.Code != 200 || rec.Body.Len() != 0 {
						report(fmt.Errorf("HEAD %s status=%d len=%d", path, rec.Code, rec.Body.Len()))
						return
					}
				}
			})
		}
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}
