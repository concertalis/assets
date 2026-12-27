package assets

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
)

// HandlerOptions configures Bundle.Handler.
type HandlerOptions struct {
	// Immutable declares that every manifest-listed file name contains a
	// build content hash. When true the handler sends
	// Cache-Control: public, max-age=31536000, immutable. The default false
	// sends no-cache.
	Immutable bool
}

// Handler returns a static handler for exactly the files the manifest lists.
// Calling Handler reads every listed file once, checks its bytes against the
// integrity computed by New and keeps those bytes in memory for the lifetime
// of the handler; requests never touch the fs.FS again. A missing or changed
// file is an error here, at startup. Files from public/, the manifest, source
// maps, directory listings and prepared compressed siblings are not served.
func (b *Bundle) Handler(opts HandlerOptions) (http.Handler, error) {
	if b == nil {
		return nil, fmt.Errorf("%w: nil bundle", ErrInvalidConfig)
	}

	paths := make([]string, 0, len(b.files))
	for p := range b.files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	served := make(map[string]servedAsset, len(paths))
	for _, p := range paths {
		f := b.files[p]
		data, err := fs.ReadFile(b.fsys, p)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrMissingFile, p, err)
		}
		if integrityOf(data) != f.Integrity {
			return nil, fmt.Errorf("%w: %s", ErrIntegrityMismatch, p)
		}
		served[b.basePath+p] = servedAsset{file: f, data: data}
	}

	cacheControl := "no-cache"
	if opts.Immutable {
		cacheControl = "public, max-age=31536000, immutable"
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		a, ok := served[r.URL.Path]
		if !ok {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentTypeFor(a.file.Path))
		w.Header().Set("ETag", `"`+a.file.Integrity+`"`)
		w.Header().Set("Cache-Control", cacheControl)
		http.ServeContent(w, r, a.file.Path, time.Time{}, bytes.NewReader(a.data))
	}), nil
}

type servedAsset struct {
	file File
	data []byte
}

// contentTypes covers the asset types Vite treats as static assets by default
// plus the manifest and PDF types an application may list. A fixed table keeps
// answers identical on Linux, macOS and Windows.
var contentTypes = map[string]string{
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".html":        "text/html; charset=utf-8",
	".json":        "application/json",
	".webmanifest": "application/manifest+json",
	".svg":         "image/svg+xml",
	".apng":        "image/apng",
	".png":         "image/png",
	".bmp":         "image/bmp",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".jpe":         "image/jpeg",
	".jfif":        "image/jpeg",
	".pjpeg":       "image/jpeg",
	".pjp":         "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".avif":        "image/avif",
	".jxl":         "image/jxl",
	".ico":         "image/x-icon",
	".cur":         "image/x-icon",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".eot":         "application/vnd.ms-fontobject",
	".wasm":        "application/wasm",
	".pdf":         "application/pdf",
	".txt":         "text/plain; charset=utf-8",
	".vtt":         "text/vtt; charset=utf-8",
	".xml":         "application/xml",
	".mp4":         "video/mp4",
	".webm":        "video/webm",
	".mov":         "video/quicktime",
	".ogg":         "audio/ogg",
	".mp3":         "audio/mpeg",
	".wav":         "audio/wav",
	".flac":        "audio/flac",
	".aac":         "audio/aac",
	".opus":        "audio/ogg",
	".m4a":         "audio/mp4",
}

func contentTypeFor(p string) string {
	if ct, ok := contentTypes[strings.ToLower(path.Ext(p))]; ok {
		return ct
	}
	return "application/octet-stream"
}
