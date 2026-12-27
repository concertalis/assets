package assets

import (
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
)

// integrityOf returns the Subresource Integrity value for data.
func integrityOf(data []byte) string {
	sum := sha512.Sum384(data)
	return "sha384-" + base64.StdEncoding.EncodeToString(sum[:])
}

// hashFile streams one listed file through SHA-384 so New does not hold whole
// assets in memory. A missing, unreadable or directory entry is ErrMissingFile.
func hashFile(fsys fs.FS, p string) (string, error) {
	f, err := fsys.Open(p)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrMissingFile, p, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrMissingFile, p, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%w: %s is a directory", ErrMissingFile, p)
	}

	h := sha512.New384()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrMissingFile, p, err)
	}
	return "sha384-" + base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}
