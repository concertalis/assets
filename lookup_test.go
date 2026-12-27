package assets_test

import (
	"errors"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func TestLookupAndEntryErrors(t *testing.T) {
	t.Parallel()
	b := loadTestdata(t, "probe")

	cases := []struct {
		look error
		ent  error
		name string
		key  string
	}{
		{assets.ErrInvalidName, assets.ErrInvalidName, "invalid empty", ""},
		{assets.ErrInvalidName, assets.ErrInvalidName, "invalid control", "bad\x01"},
		{assets.ErrReservedName, assets.ErrReservedName, "reserved internal", "_shared-ByledO34.js"},
		{assets.ErrReservedName, assets.ErrReservedName, "reserved missing", "_missing.js"},
		{assets.ErrUnknownName, assets.ErrUnknownName, "unknown", "src/missing.js"},
		{nil, assets.ErrNotEntry, "not an entry", "src/logo.png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := b.Lookup(tc.key)
			if tc.look == nil {
				if err != nil {
					t.Fatalf("Lookup(%q): %v", tc.key, err)
				}
				if f.Path == "" {
					t.Fatal("Lookup returned zero File with nil error")
				}
			} else {
				if !errors.Is(err, tc.look) {
					t.Errorf("Lookup(%q) err = %v, want %v", tc.key, err, tc.look)
				}
				if f != (assets.File{}) {
					t.Errorf("Lookup(%q) returned %+v with error", tc.key, f)
				}
			}
			e, err := b.Entry(tc.key)
			if tc.ent == nil {
				if err != nil {
					t.Fatalf("Entry(%q): %v", tc.key, err)
				}
				return
			}
			if !errors.Is(err, tc.ent) {
				t.Errorf("Entry(%q) err = %v, want %v", tc.key, err, tc.ent)
			}
			if e.Script != (assets.File{}) || len(e.Styles) != 0 || len(e.Preloads) != 0 || len(e.Assets) != 0 {
				t.Errorf("Entry(%q) returned %+v with error", tc.key, e)
			}
		})
	}
}

func TestNilBundleMethodsNeverPanic(t *testing.T) {
	t.Parallel()
	var b *assets.Bundle
	if f, err := b.Lookup("src/main.js"); !errors.Is(err, assets.ErrInvalidConfig) || f != (assets.File{}) {
		t.Errorf("nil Lookup = (%+v, %v), want ErrInvalidConfig", f, err)
	}
	if e, err := b.Entry("src/main.js"); !errors.Is(err, assets.ErrInvalidConfig) || e.Script != (assets.File{}) {
		t.Errorf("nil Entry = (%+v, %v), want ErrInvalidConfig", e, err)
	}
	h, err := b.Handler(assets.HandlerOptions{})
	if !errors.Is(err, assets.ErrInvalidConfig) {
		t.Errorf("nil Handler err = %v, want ErrInvalidConfig", err)
	}
	if h != nil {
		t.Errorf("nil Handler returned %T, want nil", h)
	}
}

// TestStartupLookupFailsBeforeHandler shows the intended application setup:
// resolving a name fails construction so no handler is registered.
func TestStartupLookupFailsBeforeHandler(t *testing.T) {
	t.Parallel()
	build := func(name string) (http.Handler, error) {
		b, err := assets.New(assets.Config{FS: probeFS()})
		if err != nil {
			return nil, err
		}
		if _, err := b.Entry(name); err != nil {
			return nil, err
		}
		return b.Handler(assets.HandlerOptions{})
	}
	if h, err := build("src/missing.js"); !errors.Is(err, assets.ErrUnknownName) || h != nil {
		t.Errorf("setup with missing name = (%v, %v), want ErrUnknownName and no handler", h, err)
	}
	if h, err := build("src/logo.png"); !errors.Is(err, assets.ErrNotEntry) || h != nil {
		t.Errorf("setup with non-entry = (%v, %v), want ErrNotEntry and no handler", h, err)
	}
	if h, err := build("src/main.js"); err != nil || h == nil {
		t.Errorf("setup with valid name = (%v, %v)", h, err)
	}
}

func TestCustomManifestPathWorks(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"custom/other.json": {Data: []byte(`{"src/main.js":{"file":"assets/app.js","isEntry":true}}`)},
		"assets/app.js":     {Data: []byte("app")},
	}
	b, err := assets.New(assets.Config{FS: fsys, Manifest: "custom/other.json"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := b.Lookup("src/main.js")
	if err != nil {
		t.Fatal(err)
	}
	if f.URL != "/assets/app.js" {
		t.Errorf("URL = %q, want /assets/app.js", f.URL)
	}
	if _, err := assets.New(assets.Config{FS: fstest.MapFS{}}); !errors.Is(err, assets.ErrMissingManifest) {
		t.Errorf("missing manifest err = %v, want ErrMissingManifest", err)
	}
}
