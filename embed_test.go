package assets_test

import (
	"embed"
	"errors"
	"io/fs"
	"testing"

	"github.com/concertalis/assets"
)

// //go:embed testdata/probe skips .vite because embed omits dot directories.
//
//go:embed testdata/probe
var embeddedPlainProbe embed.FS

// //go:embed all:testdata/probe includes the .vite manifest and its files.
//
//go:embed all:testdata/probe
var embeddedAllProbe embed.FS

func TestEmbedDirectivesIncludeViteManifest(t *testing.T) {
	t.Parallel()
	plain, err := fs.Sub(embeddedPlainProbe, "testdata/probe")
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := fs.Stat(plain, ".vite/manifest.json"); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("//go:embed testdata/probe unexpectedly contains .vite/manifest.json: %v", statErr)
	}
	if b, newErr := assets.New(assets.Config{FS: plain}); !errors.Is(newErr, assets.ErrMissingManifest) || b != nil {
		t.Fatalf("plain embed New = (%v, %v), want ErrMissingManifest", b, newErr)
	}

	all, err := fs.Sub(embeddedAllProbe, "testdata/probe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(all, ".vite/manifest.json"); err != nil {
		t.Fatalf("//go:embed all:testdata/probe is missing .vite/manifest.json: %v", err)
	}
	if _, err := assets.New(assets.Config{FS: all}); err != nil {
		t.Fatalf("all embed New: %v", err)
	}
}
