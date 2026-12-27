package assets

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"unicode/utf8"
)

// New loads and validates a manifest and hashes every file it names.
func New(cfg Config) (*Bundle, error) {
	if cfg.FS == nil {
		return nil, fmt.Errorf("%w: FS is required", ErrInvalidConfig)
	}
	if cfg.MaxManifestBytes < 0 {
		return nil, fmt.Errorf("%w: MaxManifestBytes must not be negative", ErrInvalidConfig)
	}
	if cfg.MaxEntries < 0 {
		return nil, fmt.Errorf("%w: MaxEntries must not be negative", ErrInvalidConfig)
	}

	manifestPath := cfg.Manifest
	if manifestPath == "" {
		manifestPath = DefaultManifestPath
	}
	if err := validatePath(manifestPath); err != nil {
		return nil, fmt.Errorf("%w: Manifest %q: %w", ErrInvalidConfig, manifestPath, err)
	}

	baseRaw := cfg.BaseURL
	if baseRaw == "" {
		baseRaw = DefaultBaseURL
	}
	baseURL, basePath, err := parseBaseURL(baseRaw)
	if err != nil {
		return nil, err
	}

	maxBytes := cfg.MaxManifestBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxManifestBytes
	}
	maxEntries := cfg.MaxEntries
	if maxEntries == 0 {
		maxEntries = DefaultMaxEntries
	}

	data, err := readManifest(cfg.FS, manifestPath, maxBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: %s is not valid UTF-8: %w", ErrInvalidManifest, manifestPath, ErrInvalidName)
	}

	var entries map[string]manifestEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		if errors.Is(err, jsontext.ErrDuplicateName) {
			return nil, fmt.Errorf("%w: %s: %w", ErrDuplicateName, manifestPath, err)
		}
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalidManifest, manifestPath, err)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%w: %s has no entries", ErrInvalidManifest, manifestPath)
	}
	if len(entries) > maxEntries {
		return nil, fmt.Errorf("%w: %d entries exceeds %d", ErrTooManyEntries, len(entries), maxEntries)
	}

	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)

	filesNeeded := make(map[string]struct{})
	for _, name := range names {
		entry := entries[name]
		if err := validateKey(name); err != nil {
			return nil, fmt.Errorf("%w: key %q: %w", ErrInvalidManifest, name, err)
		}
		if entry.File == "" {
			return nil, fmt.Errorf("%w: entry %q has no file", ErrInvalidManifest, name)
		}
		if err := validatePath(entry.File); err != nil {
			return nil, fmt.Errorf("%w: entry %q: %w: %w", ErrInvalidManifest, name, ErrInvalidFile, err)
		}
		filesNeeded[entry.File] = struct{}{}
		for _, ref := range entry.Imports {
			if _, ok := entries[ref]; !ok {
				return nil, fmt.Errorf("%w: entry %q imports unknown key %q", ErrInvalidManifest, name, ref)
			}
		}
		for _, ref := range entry.DynamicImports {
			if _, ok := entries[ref]; !ok {
				return nil, fmt.Errorf("%w: entry %q dynamically imports unknown key %q", ErrInvalidManifest, name, ref)
			}
		}
		for _, ref := range entry.CSS {
			if err := validatePath(ref); err != nil {
				return nil, fmt.Errorf("%w: entry %q css: %w: %w", ErrInvalidManifest, name, ErrInvalidFile, err)
			}
			filesNeeded[ref] = struct{}{}
		}
		for _, ref := range entry.Assets {
			if err := validatePath(ref); err != nil {
				return nil, fmt.Errorf("%w: entry %q assets: %w: %w", ErrInvalidManifest, name, ErrInvalidFile, err)
			}
			filesNeeded[ref] = struct{}{}
		}
	}

	filePaths := make([]string, 0, len(filesNeeded))
	for p := range filesNeeded {
		filePaths = append(filePaths, p)
	}
	sort.Strings(filePaths)

	files := make(map[string]File, len(filePaths))
	for _, p := range filePaths {
		integrity, err := hashFile(cfg.FS, p)
		if err != nil {
			return nil, err
		}
		files[p] = File{Path: p, URL: joinURL(baseURL, basePath, p), Integrity: integrity}
	}
	return &Bundle{fsys: cfg.FS, basePath: basePath, entries: entries, files: files}, nil
}

// readManifest opens the manifest and reads at most maxBytes+1 bytes so an
// oversized manifest fails before it is held in memory.
func readManifest(fsys fs.FS, path string, maxBytes int64) ([]byte, error) {
	f, err := fsys.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s: %w", ErrMissingManifest, path, err)
		}
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalidManifest, path, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalidManifest, path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: %s is a directory", ErrInvalidManifest, path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalidManifest, path, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrManifestTooLarge, path, maxBytes)
	}
	return data, nil
}
