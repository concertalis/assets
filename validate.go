package assets

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// validateKey checks a manifest key used only as a lookup word. Keys are never
// opened and never become a URL path segment, so only emptiness, UTF-8 and
// control characters are rejected.
func validateKey(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty name", ErrInvalidName)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: name is not valid UTF-8", ErrInvalidName)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: %q contains a control character", ErrInvalidName, name)
		}
	}
	return nil
}

// validatePath checks a relative path in the fs.FS or in a URL. Percent signs
// are ordinary file-name characters and are not decoded here; url.URL escapes
// them as %25 when the URL is built.
func validatePath(p string) error {
	if p == "" {
		return errors.New("empty path")
	}
	if !utf8.ValidString(p) {
		return errors.New("path is not valid UTF-8")
	}
	if strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.Contains(p, "//") {
		return fmt.Errorf("%q is not a clean relative path", p)
	}
	if strings.ContainsAny(p, "\\:") {
		return fmt.Errorf("%q contains a forbidden character", p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%q contains a control character", p)
		}
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%q has an invalid path segment", p)
		}
	}
	return nil
}

// parseBaseURL validates a public mount prefix or absolute CDN base and returns
// the clean base and its decoded path, which Handler uses as the request-path
// prefix.
func parseBaseURL(raw string) (*url.URL, string, error) {
	// Userinfo, query and fragment can hold credentials, and startup errors are
	// logged. Such a value is refused without being repeated.
	hidden := strings.ContainsAny(raw, "@?#")
	shown := strconv.Quote(raw)
	if hidden {
		shown = "the configured value"
	}
	if strings.ContainsAny(raw, "\\\x00") {
		return nil, "", fmt.Errorf("%w: %s contains a forbidden character", ErrInvalidBaseURL, shown)
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return nil, "", fmt.Errorf("%w: %s contains a control character", ErrInvalidBaseURL, shown)
		}
	}
	if strings.HasPrefix(raw, "//") {
		return nil, "", fmt.Errorf("%w: %s must be a path or an absolute http(s) URL", ErrInvalidBaseURL, shown)
	}
	u, err := url.Parse(raw)
	if err != nil {
		if hidden {
			return nil, "", fmt.Errorf("%w: %s cannot be parsed", ErrInvalidBaseURL, shown)
		}
		return nil, "", fmt.Errorf("%w: %s: %w", ErrInvalidBaseURL, shown, err)
	}
	if u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil {
		return nil, "", fmt.Errorf("%w: %s must not have userinfo, query or fragment", ErrInvalidBaseURL, shown)
	}
	if u.Scheme == "" {
		if u.Host != "" {
			return nil, "", fmt.Errorf("%w: %s has a host without a scheme", ErrInvalidBaseURL, shown)
		}
	} else {
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return nil, "", fmt.Errorf("%w: %s must use http or https", ErrInvalidBaseURL, shown)
		}
		if u.Host == "" {
			return nil, "", fmt.Errorf("%w: %s has no host", ErrInvalidBaseURL, shown)
		}
	}
	if u.Path == "" || !strings.HasPrefix(u.Path, "/") || !strings.HasSuffix(u.Path, "/") {
		return nil, "", fmt.Errorf("%w: %s path must start and end with /", ErrInvalidBaseURL, shown)
	}
	for _, r := range u.Path {
		if r < 0x20 || r == 0x7f {
			return nil, "", fmt.Errorf("%w: %s contains a control character", ErrInvalidBaseURL, shown)
		}
	}
	if strings.Contains(u.Path, "//") {
		return nil, "", fmt.Errorf("%w: %s contains an empty path segment", ErrInvalidBaseURL, shown)
	}
	for seg := range strings.SplitSeq(strings.Trim(u.Path, "/"), "/") {
		if seg == "." || seg == ".." {
			return nil, "", fmt.Errorf("%w: %s contains a dot segment", ErrInvalidBaseURL, shown)
		}
		if strings.ContainsAny(seg, "\\") {
			return nil, "", fmt.Errorf("%w: %s contains a backslash", ErrInvalidBaseURL, shown)
		}
	}
	clean := &url.URL{Scheme: strings.ToLower(u.Scheme), Host: u.Host, Path: u.Path}
	return clean, clean.Path, nil
}

// joinURL appends a validated manifest file path to the base path. Slashes stay
// separators and URL.String escapes spaces, percent signs and other characters.
func joinURL(base *url.URL, basePath, file string) string {
	u := *base
	u.Path = basePath + file
	u.RawPath = ""
	return u.String()
}

// isStylesheetPath reports whether a manifest file is a CSS stylesheet entry.
func isStylesheetPath(p string) bool {
	return strings.EqualFold(path.Ext(p), ".css")
}
