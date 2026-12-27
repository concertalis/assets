package assets

import "errors"

// Sentinel errors returned by New, Lookup, Entry and Handler. Errors wrap them
// with context, so callers test them with errors.Is.
var (
	ErrInvalidConfig     = errors.New("assets: invalid configuration")
	ErrMissingManifest   = errors.New("assets: manifest not found")
	ErrManifestTooLarge  = errors.New("assets: manifest too large")
	ErrInvalidManifest   = errors.New("assets: manifest is invalid")
	ErrDuplicateName     = errors.New("assets: duplicate manifest key")
	ErrTooManyEntries    = errors.New("assets: too many manifest entries")
	ErrInvalidName       = errors.New("assets: invalid asset name")
	ErrInvalidFile       = errors.New("assets: invalid asset file path")
	ErrMissingFile       = errors.New("assets: listed asset file is missing")
	ErrIntegrityMismatch = errors.New("assets: asset file does not match manifest integrity")
	ErrInvalidBaseURL    = errors.New("assets: invalid base URL")
	ErrReservedName      = errors.New("assets: internal chunk name cannot be looked up")
	ErrUnknownName       = errors.New("assets: unknown asset name")
	ErrNotEntry          = errors.New("assets: asset is not an entry")
)
