package assets

import "io/fs"

const (
	// DefaultManifestPath is the manifest path used when Config.Manifest is empty.
	DefaultManifestPath = ".vite/manifest.json"
	// DefaultBaseURL is the public mount prefix used when Config.BaseURL is empty.
	DefaultBaseURL = "/"
	// DefaultMaxManifestBytes bounds the manifest read.
	DefaultMaxManifestBytes int64 = 4 << 20
	// DefaultMaxEntries bounds the number of manifest entries.
	DefaultMaxEntries = 4096
)

// Config configures a Bundle. FS is required. Zero values select defaults.
type Config struct {
	FS               fs.FS
	Manifest         string
	BaseURL          string
	MaxManifestBytes int64
	MaxEntries       int
}

// File is one built output file and the metadata a page needs for it.
type File struct {
	Path      string
	URL       string
	Integrity string
}

// Entry is everything a page needs for one manifest entry. Script is the zero
// File for a stylesheet entry; its file is in Styles instead.
type Entry struct {
	Script   File
	Styles   []File
	Preloads []File
	Assets   []File
}

// Bundle is an immutable, concurrency-safe view of one loaded manifest.
type Bundle struct {
	fsys     fs.FS
	entries  map[string]manifestEntry
	files    map[string]File
	basePath string
}

// manifestEntry is the subset of a Vite manifest entry this package uses.
// Unknown fields are ignored so newer Vite releases do not break loading.
type manifestEntry struct {
	File           string   `json:"file"`
	Imports        []string `json:"imports"`
	DynamicImports []string `json:"dynamicImports"`
	CSS            []string `json:"css"`
	Assets         []string `json:"assets"`
	IsEntry        bool     `json:"isEntry"`
	IsDynamicEntry bool     `json:"isDynamicEntry"`
}
