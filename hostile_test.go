package assets_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/concertalis/assets"
)

func TestHostileManifestShapes(t *testing.T) {
	t.Parallel()

	t.Run("repeated keys", func(t *testing.T) {
		var b strings.Builder
		b.WriteByte('{')
		for i := range 2000 {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`"src/main.js":{"file":"assets/main.js"}`)
		}
		b.WriteByte('}')
		fsys := fstest.MapFS{
			".vite/manifest.json": {Data: []byte(b.String())},
			"assets/main.js":      {Data: []byte("main")},
		}
		start := time.Now()
		_, err := assets.New(assets.Config{FS: fsys})
		elapsed := time.Since(start)
		if !errors.Is(err, assets.ErrDuplicateName) {
			t.Fatalf("err = %v, want ErrDuplicateName", err)
		}
		t.Logf("2000 repeated keys rejected in %v", elapsed)
	})

	t.Run("deep chain of 4096 entries", func(t *testing.T) {
		const n = 4096
		fsys := makeHostileFS(t, buildGraphManifest(n, func(i int) []int {
			if i+1 < n {
				return []int{i + 1}
			}
			return nil
		}, true))
		start := time.Now()
		b, err := assets.New(assets.Config{FS: fsys})
		newElapsed := time.Since(start)
		if err != nil {
			t.Fatalf("New deep chain: %v", err)
		}
		start = time.Now()
		e, err := b.Entry("e0000")
		entryElapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Entry deep chain: %v", err)
		}
		if len(e.Preloads) != n-1 {
			t.Fatalf("deep chain Preloads = %d, want %d", len(e.Preloads), n-1)
		}
		if e.Preloads[0].Path != "f/e4095.js" || e.Preloads[len(e.Preloads)-1].Path != "f/e0001.js" {
			t.Errorf("deep chain order first=%q last=%q", e.Preloads[0].Path, e.Preloads[len(e.Preloads)-1].Path)
		}
		t.Logf("deep chain entries=%d New=%v Entry=%v", n, newElapsed, entryElapsed)
		if newElapsed > 10*time.Second || entryElapsed > 10*time.Second {
			t.Errorf("deep chain too slow: New=%v Entry=%v", newElapsed, entryElapsed)
		}
	})

	t.Run("wide fan-out of 4096 entries", func(t *testing.T) {
		const n = 4096
		imports := make([]int, 0, n-1)
		for i := 1; i < n; i++ {
			imports = append(imports, i)
		}
		fsys := makeHostileFS(t, buildGraphManifest(n, func(i int) []int {
			if i == 0 {
				return imports
			}
			return nil
		}, true))
		start := time.Now()
		b, err := assets.New(assets.Config{FS: fsys})
		if err != nil {
			t.Fatalf("New wide graph: %v", err)
		}
		newElapsed := time.Since(start)
		start = time.Now()
		e, err := b.Entry("e0000")
		entryElapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Entry wide graph: %v", err)
		}
		if len(e.Preloads) != n-1 {
			t.Fatalf("wide graph Preloads = %d, want %d", len(e.Preloads), n-1)
		}
		if e.Preloads[0].Path != "f/e0001.js" || e.Preloads[n-2].Path != "f/e4095.js" {
			t.Errorf("wide graph order first=%q last=%q", e.Preloads[0].Path, e.Preloads[n-2].Path)
		}
		t.Logf("wide graph entries=%d New=%v Entry=%v", n, newElapsed, entryElapsed)
		if newElapsed > 10*time.Second || entryElapsed > 10*time.Second {
			t.Errorf("wide graph too slow: New=%v Entry=%v", newElapsed, entryElapsed)
		}
	})

	t.Run("very deep chain of 10000 entries", func(t *testing.T) {
		const n = 10000
		manifest := buildGraphManifest(n, func(i int) []int {
			if i+1 < n {
				return []int{i + 1}
			}
			return nil
		}, false)
		fsys := fstest.MapFS{
			".vite/manifest.json": {Data: []byte(manifest)},
			"f/shared.js":         {Data: []byte("shared")},
		}
		start := time.Now()
		b, err := assets.New(assets.Config{FS: fsys, MaxEntries: n})
		if err != nil {
			t.Fatalf("New 10000 chain: %v", err)
		}
		newElapsed := time.Since(start)
		start = time.Now()
		e, err := b.Entry("e0000")
		entryElapsed := time.Since(start)
		if err != nil {
			t.Fatalf("Entry 10000 chain: %v", err)
		}
		if len(e.Preloads) != 1 || e.Preloads[0].Path != "f/shared.js" {
			t.Errorf("shared-file deep chain Preloads = %+v, want deduplicated shared file", e.Preloads)
		}
		t.Logf("very deep chain entries=%d manifestBytes=%d New=%v Entry=%v", n, len(manifest), newElapsed, entryElapsed)
		if newElapsed > 10*time.Second || entryElapsed > 10*time.Second {
			t.Errorf("very deep chain too slow: New=%v Entry=%v", newElapsed, entryElapsed)
		}
	})

	t.Run("largest dense graph under default limits", func(t *testing.T) {
		const n = assets.DefaultMaxEntries
		names := make([]string, n)
		for i := range n {
			names[i] = entryName(i)
		}
		build := func(edgesPerNode int) string {
			var b strings.Builder
			b.Grow(len(names) * 40)
			b.WriteByte('{')
			for i, name := range names {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(strconv.Quote(name))
				b.WriteString(`:{"file":"f/`)
				b.WriteString(name)
				b.WriteString(`.js","isEntry":true,"imports":[`)
				if edgesPerNode > 0 {
					first := true
					for step := 1; step <= edgesPerNode; step++ {
						target := names[(i+step)%n]
						if !first {
							b.WriteByte(',')
						}
						first = false
						b.WriteString(strconv.Quote(target))
					}
				}
				b.WriteString(`]}`)
			}
			b.WriteByte('}')
			return b.String()
		}
		lo, hi := 0, 200
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if int64(len(build(mid))) <= assets.DefaultMaxManifestBytes {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		edgesPerNode := lo
		manifest := build(edgesPerNode)
		if int64(len(manifest)) > assets.DefaultMaxManifestBytes {
			t.Fatalf("manifest %d bytes exceeds default limit %d", len(manifest), assets.DefaultMaxManifestBytes)
		}
		if next := len(build(edgesPerNode + 1)); int64(next) <= assets.DefaultMaxManifestBytes {
			t.Fatalf("edgesPerNode %d is not maximal: next manifest is %d bytes", edgesPerNode, next)
		}
		fsys := fstest.MapFS{".vite/manifest.json": {Data: []byte(manifest)}}
		for _, name := range names {
			fsys["f/"+name+".js"] = &fstest.MapFile{Data: []byte("x")}
		}
		start := time.Now()
		b, err := assets.New(assets.Config{FS: fsys})
		if err != nil {
			t.Fatalf("New largest graph: %v", err)
		}
		newElapsed := time.Since(start)
		start = time.Now()
		e, err := b.Entry(names[0])
		if err != nil {
			t.Fatalf("Entry largest graph: %v", err)
		}
		entryElapsed := time.Since(start)
		if len(e.Preloads) != n-1 {
			t.Fatalf("largest graph Preloads = %d, want %d", len(e.Preloads), n-1)
		}
		if len(e.Styles) != 0 || len(e.Assets) != 0 {
			t.Errorf("largest graph Styles=%d Assets=%d, want 0", len(e.Styles), len(e.Assets))
		}
		t.Logf("largest graph entries=%d edges=%d edgesPerNode=%d manifestBytes=%d files=%d New=%v Entry=%v",
			n, n*edgesPerNode, edgesPerNode, len(manifest), n, newElapsed, entryElapsed)
		if newElapsed > 10*time.Second || entryElapsed > 10*time.Second {
			t.Errorf("largest graph too slow: New=%v Entry=%v", newElapsed, entryElapsed)
		}
	})

	t.Run("many listed files on one entry", func(t *testing.T) {
		const files = 5000
		var b strings.Builder
		b.WriteString(`{"src/main.js":{"file":"f/main.js","isEntry":true,"assets":[`)
		fsys := fstest.MapFS{"f/main.js": {Data: []byte("main")}}
		for i := range files {
			if i > 0 {
				b.WriteByte(',')
			}
			name := "f/a" + strconv.Itoa(i) + ".png"
			b.WriteString(strconv.Quote(name))
			fsys[name] = &fstest.MapFile{Data: []byte("x")}
		}
		b.WriteString(`]}}`)
		fsys[".vite/manifest.json"] = &fstest.MapFile{Data: []byte(b.String())}
		start := time.Now()
		bundle, err := assets.New(assets.Config{FS: fsys})
		if err != nil {
			t.Fatalf("New many files: %v", err)
		}
		newElapsed := time.Since(start)
		e, err := bundle.Entry("src/main.js")
		if err != nil {
			t.Fatal(err)
		}
		if len(e.Assets) != files {
			t.Fatalf("Assets = %d, want %d", len(e.Assets), files)
		}
		start = time.Now()
		h, err := bundle.Handler(assets.HandlerOptions{})
		if err != nil {
			t.Fatal(err)
		}
		handlerElapsed := time.Since(start)
		if rec := newRecorder(h, "/f/a0.png"); rec.Code != 200 {
			t.Errorf("GET first file = %d", rec.Code)
		}
		if rec := newRecorder(h, "/f/a4999.png"); rec.Code != 200 {
			t.Errorf("GET last file = %d", rec.Code)
		}
		t.Logf("many files count=%d manifestBytes=%d New=%v Handler=%v", files+1, len(fsys[".vite/manifest.json"].Data), newElapsed, handlerElapsed)
	})
}

func entryName(i int) string {
	s := strconv.Itoa(i)
	for len(s) < 4 {
		s = "0" + s
	}
	return "e" + s
}

func buildGraphManifest(n int, edges func(int) []int, uniqueFiles bool) string {
	var b strings.Builder
	b.Grow(n * 80)
	b.WriteByte('{')
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		name := entryName(i)
		file := "f/shared.js"
		if uniqueFiles {
			file = "f/" + name + ".js"
		}
		b.WriteString(strconv.Quote(name))
		b.WriteString(`:{"file":`)
		b.WriteString(strconv.Quote(file))
		b.WriteString(`,"isEntry":true`)
		if imp := edges(i); len(imp) > 0 {
			b.WriteString(`,"imports":[`)
			for j, target := range imp {
				if j > 0 {
					b.WriteByte(',')
				}
				b.WriteString(strconv.Quote(entryName(target)))
			}
			b.WriteByte(']')
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
	return b.String()
}

func makeHostileFS(t *testing.T, manifest string) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{".vite/manifest.json": {Data: []byte(manifest)}}
	// Entries name files f/eNNNN.js; add every one that the manifest mentions.
	for i := range assets.DefaultMaxEntries {
		name := "f/" + entryName(i) + ".js"
		fsys[name] = &fstest.MapFile{Data: []byte("x")}
	}
	return fsys
}
