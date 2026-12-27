package assets_test

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/concertalis/assets"
)

var errBoom = errors.New("synthetic read failure")

func TestStartupErrors(t *testing.T) {
	t.Parallel()
	validFile := func(manifest string, extra ...string) fstest.MapFS {
		fsys := fstest.MapFS{".vite/manifest.json": {Data: []byte(manifest)}, "a.js": {Data: []byte("a")}}
		for _, p := range extra {
			fsys[p] = &fstest.MapFile{Data: []byte("x")}
		}
		return fsys
	}

	t.Run("nil FS", func(t *testing.T) {
		b, err := assets.New(assets.Config{})
		if !errors.Is(err, assets.ErrInvalidConfig) || b != nil {
			t.Fatalf("New(nil FS) = (%v, %v), want ErrInvalidConfig", b, err)
		}
	})
	t.Run("negative MaxManifestBytes", func(t *testing.T) {
		if _, err := assets.New(assets.Config{FS: probeFS(), MaxManifestBytes: -1}); !errors.Is(err, assets.ErrInvalidConfig) {
			t.Fatalf("err = %v, want ErrInvalidConfig", err)
		}
	})
	t.Run("negative MaxEntries", func(t *testing.T) {
		if _, err := assets.New(assets.Config{FS: probeFS(), MaxEntries: -1}); !errors.Is(err, assets.ErrInvalidConfig) {
			t.Fatalf("err = %v, want ErrInvalidConfig", err)
		}
	})
	t.Run("missing manifest", func(t *testing.T) {
		b, err := assets.New(assets.Config{FS: fstest.MapFS{}})
		if !errors.Is(err, assets.ErrMissingManifest) || !errors.Is(err, fs.ErrNotExist) || b != nil {
			t.Fatalf("err = %v, want ErrMissingManifest wrapping fs.ErrNotExist", err)
		}
	})
	t.Run("manifest open error", func(t *testing.T) {
		_, err := assets.New(assets.Config{FS: &openErrorFS{fsys: probeFS(), failPath: ".vite/manifest.json", err: errBoom}})
		if !errors.Is(err, assets.ErrInvalidManifest) || !errors.Is(err, errBoom) {
			t.Fatalf("err = %v, want ErrInvalidManifest wrapping errBoom", err)
		}
	})
	t.Run("manifest is a directory", func(t *testing.T) {
		fsys := fstest.MapFS{"dir/manifest.json": {Data: []byte("{}")}}
		_, err := assets.New(assets.Config{FS: fsys, Manifest: "dir"})
		if !errors.Is(err, assets.ErrInvalidManifest) {
			t.Fatalf("err = %v, want ErrInvalidManifest", err)
		}
	})
	t.Run("broken JSON", func(t *testing.T) {
		for _, raw := range []string{"{", `{"a":`, `{"a":{"file":"a.js"`} {
			if _, err := assets.New(assets.Config{FS: validFile(raw)}); !errors.Is(err, assets.ErrInvalidManifest) {
				t.Errorf("manifest %q err = %v, want ErrInvalidManifest", raw, err)
			}
		}
	})
	t.Run("empty and null manifests", func(t *testing.T) {
		for _, raw := range []string{`{}`, `null`, `[]`, `"x"`, ` `} {
			if _, err := assets.New(assets.Config{FS: validFile(raw)}); !errors.Is(err, assets.ErrInvalidManifest) {
				t.Errorf("manifest %q err = %v, want ErrInvalidManifest", raw, err)
			}
		}
	})
	t.Run("wrong field types", func(t *testing.T) {
		raws := []string{
			`{"a":{"file":1}}`,
			`{"a":{"file":null}}`,
			`{"a":null}`,
			`{"a":{"file":"a.js","isEntry":"yes"}}`,
			`{"a":{"file":"a.js","isDynamicEntry":1}}`,
			`{"a":{"file":"a.js","imports":"x"}}`,
			`{"a":{"file":"a.js","imports":1}}`,
			`{"a":{"file":"a.js","imports":[null]}}`,
			`{"a":{"file":"a.js","dynamicImports":{}}}`,
			`{"a":{"file":"a.js","css":"a.css"}}`,
			`{"a":{"file":"a.js","css":{"a":"b"}}}`,
			`{"a":{"file":"a.js","css":[null]}}`,
			`{"a":{"file":"a.js","assets":true}}`,
		}
		for _, raw := range raws {
			_, err := assets.New(assets.Config{FS: validFile(raw)})
			if !errors.Is(err, assets.ErrInvalidManifest) {
				t.Errorf("manifest %s err = %v, want ErrInvalidManifest", raw, err)
			}
		}
	})
	t.Run("duplicate keys", func(t *testing.T) {
		for name, raw := range map[string]string{
			"top-level":   `{"a":{"file":"a.js"},"a":{"file":"a.js"}}`,
			"nested":      `{"a":{"file":"a.js","file":"a.js"}}`,
			"nested bool": `{"a":{"file":"a.js","isEntry":true,"isEntry":false}}`,
		} {
			_, err := assets.New(assets.Config{FS: validFile(raw)})
			if !errors.Is(err, assets.ErrDuplicateName) {
				t.Errorf("%s duplicate err = %v, want ErrDuplicateName", name, err)
			}
		}
	})
	t.Run("unknown import keys", func(t *testing.T) {
		for name, raw := range map[string]string{
			"imports":        `{"a":{"file":"a.js","imports":["missing"]}}`,
			"dynamicImports": `{"a":{"file":"a.js","dynamicImports":["missing"]}}`,
		} {
			_, err := assets.New(assets.Config{FS: validFile(raw)})
			if !errors.Is(err, assets.ErrInvalidManifest) {
				t.Errorf("%s err = %v, want ErrInvalidManifest", name, err)
			}
		}
	})
	t.Run("missing listed files", func(t *testing.T) {
		cases := map[string]string{
			"entry": `{"a":{"file":"missing.js"}}`,
			"css":   `{"a":{"file":"a.js","css":["missing.css"]}}`,
			"asset": `{"a":{"file":"a.js","assets":["missing.png"]}}`,
		}
		for name, raw := range cases {
			_, err := assets.New(assets.Config{FS: validFile(raw)})
			if !errors.Is(err, assets.ErrMissingFile) || !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("missing %s err = %v, want ErrMissingFile wrapping fs.ErrNotExist", name, err)
			}
		}
	})
	t.Run("listed file is a directory", func(t *testing.T) {
		cases := map[string]struct {
			raw string
			dir string
		}{
			"entry": {`{"a":{"file":"dir"}}`, "dir/file.js"},
			"css":   {`{"a":{"file":"a.js","css":["dir"]}}`, "dir/file.css"},
			"asset": {`{"a":{"file":"a.js","assets":["dir"]}}`, "dir/file.png"},
		}
		for name, tc := range cases {
			fsys := fstest.MapFS{
				".vite/manifest.json": {Data: []byte(tc.raw)},
				"a.js":                {Data: []byte("a")},
				tc.dir:                {Data: []byte("inside")},
			}
			_, err := assets.New(assets.Config{FS: fsys})
			if !errors.Is(err, assets.ErrMissingFile) {
				t.Errorf("%s directory err = %v, want ErrMissingFile", name, err)
			}
		}
	})
	t.Run("listed file open error", func(t *testing.T) {
		fsys := &openErrorFS{fsys: validFile(`{"a":{"file":"a.js"}}`), failPath: "a.js", err: errBoom}
		_, err := assets.New(assets.Config{FS: fsys})
		if !errors.Is(err, assets.ErrMissingFile) || !errors.Is(err, errBoom) {
			t.Fatalf("err = %v, want ErrMissingFile wrapping errBoom", err)
		}
	})
	t.Run("manifest size limit", func(t *testing.T) {
		manifest := `{"a":{"file":"a.js"}}`
		fsys := validFile(manifest)
		if _, err := assets.New(assets.Config{FS: fsys, MaxManifestBytes: int64(len(manifest))}); err != nil {
			t.Fatalf("at exact limit: %v", err)
		}
		_, err := assets.New(assets.Config{FS: fsys, MaxManifestBytes: int64(len(manifest)) - 1})
		if !errors.Is(err, assets.ErrManifestTooLarge) {
			t.Fatalf("over limit err = %v, want ErrManifestTooLarge", err)
		}
	})
	t.Run("entry limit", func(t *testing.T) {
		raw := `{"a":{"file":"a.js"},"b":{"file":"b.js"}}`
		fsys := fstest.MapFS{
			".vite/manifest.json": {Data: []byte(raw)},
			"a.js":                {Data: []byte("a")},
			"b.js":                {Data: []byte("b")},
		}
		if _, err := assets.New(assets.Config{FS: fsys, MaxEntries: 2}); err != nil {
			t.Fatalf("at exact limit: %v", err)
		}
		_, err := assets.New(assets.Config{FS: fsys, MaxEntries: 1})
		if !errors.Is(err, assets.ErrTooManyEntries) {
			t.Fatalf("over limit err = %v, want ErrTooManyEntries", err)
		}
	})
	t.Run("default entry limit", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("{")
		for i := range assets.DefaultMaxEntries + 1 {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`"e` + itoa(i) + `":{"file":"a.js"}`)
		}
		b.WriteString("}")
		fsys := fstest.MapFS{
			".vite/manifest.json": {Data: []byte(b.String())},
			"a.js":                {Data: []byte("a")},
		}
		_, err := assets.New(assets.Config{FS: fsys})
		if !errors.Is(err, assets.ErrTooManyEntries) {
			t.Fatalf("err = %v, want ErrTooManyEntries", err)
		}
	})
}

// itoa avoids importing strconv just for test manifest names.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

type openErrorFS struct {
	fsys     fs.FS
	err      error
	failPath string
}

func (f *openErrorFS) Open(name string) (fs.File, error) {
	if name == f.failPath {
		return nil, f.err
	}
	return f.fsys.Open(name)
}

type shortReadFS struct {
	fsys fs.FS
	max  int
}

func (f *shortReadFS) Open(name string) (fs.File, error) {
	file, err := f.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	return &shortReadFile{File: file, max: f.max}, nil
}

type shortReadFile struct {
	fs.File
	max int
}

func (f *shortReadFile) Read(p []byte) (int, error) {
	if len(p) > f.max {
		p = p[:f.max]
	}
	return f.File.Read(p)
}

type failingReadFS struct {
	fsys       fs.FS
	err        error
	failPath   string
	afterBytes int
	enabled    bool
}

func (f *failingReadFS) Open(name string) (fs.File, error) {
	file, err := f.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	if f.enabled && name == f.failPath {
		return &failingReadFile{File: file, remaining: f.afterBytes, err: f.err}, nil
	}
	return file, nil
}

type failingReadFile struct {
	fs.File
	err       error
	remaining int
}

func (f *failingReadFile) Read(p []byte) (int, error) {
	if f.remaining <= 0 {
		return 0, f.err
	}
	if len(p) > f.remaining {
		p = p[:f.remaining]
	}
	n, err := f.File.Read(p)
	f.remaining -= n
	if err != nil {
		return n, err
	}
	if f.remaining <= 0 {
		return n, nil
	}
	return n, nil
}

type lyingStatFS struct {
	fsys     fs.FS
	fakeSize int64
}

func (f *lyingStatFS) Open(name string) (fs.File, error) {
	file, err := f.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	return &lyingStatFile{File: file, fakeSize: f.fakeSize}, nil
}

type lyingStatFile struct {
	fs.File
	fakeSize int64
}

func (f *lyingStatFile) Stat() (fs.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return lyingFileInfo{FileInfo: info, size: f.fakeSize}, nil
}

type lyingFileInfo struct {
	fs.FileInfo
	size int64
}

func (i lyingFileInfo) Size() int64 { return i.size }

type endlessFS struct{}

func (endlessFS) Open(name string) (fs.File, error) {
	return &endlFile{}, nil
}

type endlFile struct{}

func (*endlFile) Stat() (fs.FileInfo, error) { return endlessInfo{name: "manifest.json"}, nil }
func (*endlFile) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}
func (*endlFile) Close() error { return nil }

type endlessInfo struct{ name string }

func (i endlessInfo) Name() string       { return i.name }
func (i endlessInfo) Size() int64        { return 0 }
func (i endlessInfo) Mode() fs.FileMode  { return 0o444 }
func (i endlessInfo) ModTime() time.Time { return time.Time{} }
func (i endlessInfo) IsDir() bool        { return false }
func (i endlessInfo) Sys() any           { return nil }

func TestWeirdFilesystems(t *testing.T) {
	t.Parallel()

	t.Run("short reads in New and Handler", func(t *testing.T) {
		fsys := &shortReadFS{fsys: singleFileFS("assets/a.js", "hello world"), max: 1}
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
		if err != nil {
			t.Fatal(err)
		}
		f, err := b.Lookup("a.js")
		if err != nil {
			t.Fatal(err)
		}
		if f.Integrity != mustIntegrity(t, "hello world") {
			t.Errorf("integrity = %q, want %q", f.Integrity, mustIntegrity(t, "hello world"))
		}
		h, err := b.Handler(assets.HandlerOptions{})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/a.js", nil))
		if rec.Code != 200 || rec.Body.String() != "hello world" {
			t.Errorf("GET status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("error in the middle of the manifest", func(t *testing.T) {
		fsys := &failingReadFS{fsys: probeMap(), failPath: ".vite/manifest.json", afterBytes: 10, err: errBoom, enabled: true}
		_, err := assets.New(assets.Config{FS: fsys})
		if !errors.Is(err, assets.ErrInvalidManifest) || !errors.Is(err, errBoom) {
			t.Fatalf("err = %v, want ErrInvalidManifest wrapping errBoom", err)
		}
	})

	t.Run("error in the middle of a listed file", func(t *testing.T) {
		fsys := &failingReadFS{fsys: probeMap(), failPath: "assets/main-AEXlUhJ2.js", afterBytes: 2, err: errBoom, enabled: true}
		_, err := assets.New(assets.Config{FS: fsys})
		if !errors.Is(err, assets.ErrMissingFile) || !errors.Is(err, errBoom) {
			t.Fatalf("err = %v, want ErrMissingFile wrapping errBoom", err)
		}
	})

	t.Run("error in the middle during Handler", func(t *testing.T) {
		fsys := &failingReadFS{fsys: probeMap(), failPath: "assets/main-AEXlUhJ2.js", afterBytes: 2, err: errBoom}
		b, err := assets.New(assets.Config{FS: fsys})
		if err != nil {
			t.Fatal(err)
		}
		fsys.enabled = true
		_, err = b.Handler(assets.HandlerOptions{})
		if !errors.Is(err, assets.ErrMissingFile) || !errors.Is(err, errBoom) {
			t.Fatalf("Handler err = %v, want ErrMissingFile wrapping errBoom", err)
		}
	})

	t.Run("more bytes than Stat says", func(t *testing.T) {
		fsys := &lyingStatFS{fsys: singleFileFS("assets/a.js", "more bytes than stat"), fakeSize: 1}
		b, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json"})
		if err != nil {
			t.Fatal(err)
		}
		f, err := b.Lookup("a.js")
		if err != nil {
			t.Fatal(err)
		}
		if f.Integrity != mustIntegrity(t, "more bytes than stat") {
			t.Errorf("integrity = %q, want hash of all bytes", f.Integrity)
		}
		h, err := b.Handler(assets.HandlerOptions{})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/a.js", nil))
		if rec.Code != 200 || rec.Body.String() != "more bytes than stat" {
			t.Errorf("GET status=%d body=%q", rec.Code, rec.Body.String())
		}
		if wantIntegrity(rec.Body.Bytes()) != strings.Trim(rec.Header().Get("ETag"), `"`) {
			t.Errorf("ETag = %q, want hash of served bytes", rec.Header().Get("ETag"))
		}
	})

	t.Run("oversized manifest does not need Stat size", func(t *testing.T) {
		fsys := &lyingStatFS{fsys: singleFileFS("assets/a.js", "x"), fakeSize: 1}
		_, err := assets.New(assets.Config{FS: fsys, Manifest: "m.json", MaxManifestBytes: 5})
		if !errors.Is(err, assets.ErrManifestTooLarge) {
			t.Fatalf("err = %v, want ErrManifestTooLarge", err)
		}
	})

	t.Run("bounded manifest read stops an endless file", func(t *testing.T) {
		_, err := assets.New(assets.Config{FS: endlessFS{}, MaxManifestBytes: 32})
		if !errors.Is(err, assets.ErrManifestTooLarge) {
			t.Fatalf("err = %v, want ErrManifestTooLarge", err)
		}
	})
}

func probeMap() fstest.MapFS { return probeFS() }
