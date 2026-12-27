package assets

import (
	"fmt"
	"strings"
)

// Lookup returns the hashed file for a stable manifest key.
func (b *Bundle) Lookup(name string) (File, error) {
	if b == nil {
		return File{}, fmt.Errorf("%w: nil bundle", ErrInvalidConfig)
	}
	if err := validateKey(name); err != nil {
		return File{}, err
	}
	if strings.HasPrefix(name, "_") {
		return File{}, fmt.Errorf("%w: %q", ErrReservedName, name)
	}
	entry, ok := b.entries[name]
	if !ok {
		return File{}, fmt.Errorf("%w: %q", ErrUnknownName, name)
	}
	return b.files[entry.File], nil
}

// Entry returns the script, stylesheets, preloads and assets for a page entry.
// The walk is iterative and follows static imports depth-first, processing
// each node after its imports (Vite's dependency-first order); an explicit
// stack keeps very deep manifests from growing the call stack.
func (b *Bundle) Entry(name string) (Entry, error) {
	if b == nil {
		return Entry{}, fmt.Errorf("%w: nil bundle", ErrInvalidConfig)
	}
	if err := validateKey(name); err != nil {
		return Entry{}, err
	}
	if strings.HasPrefix(name, "_") {
		return Entry{}, fmt.Errorf("%w: %q", ErrReservedName, name)
	}
	root, ok := b.entries[name]
	if !ok {
		return Entry{}, fmt.Errorf("%w: %q", ErrUnknownName, name)
	}
	if !root.IsEntry && !root.IsDynamicEntry {
		return Entry{}, fmt.Errorf("%w: %q", ErrNotEntry, name)
	}

	rootIsCSS := isStylesheetPath(root.File)
	result := Entry{}
	if !rootIsCSS {
		result.Script = b.files[root.File]
	}

	type frame struct {
		name   string
		next   int
		isRoot bool
	}
	seenNodes := map[string]bool{name: true}
	seenStyles := make(map[string]bool)
	seenPreloads := make(map[string]bool)
	seenAssets := make(map[string]bool)
	stack := []frame{{name: name, isRoot: true}}

	for len(stack) > 0 {
		top := len(stack) - 1
		entry := b.entries[stack[top].name]
		pushed := false
		for stack[top].next < len(entry.Imports) {
			imp := entry.Imports[stack[top].next]
			stack[top].next++
			if seenNodes[imp] {
				continue
			}
			seenNodes[imp] = true
			stack = append(stack, frame{name: imp})
			pushed = true
			break
		}
		if pushed {
			continue
		}

		isRoot := stack[top].isRoot
		ownStyles := entry.CSS
		if isRoot && rootIsCSS {
			ownStyles = append([]string{entry.File}, ownStyles...)
		}
		for _, css := range ownStyles {
			if !seenStyles[css] {
				seenStyles[css] = true
				result.Styles = append(result.Styles, b.files[css])
			}
		}
		if !isRoot && !seenPreloads[entry.File] {
			seenPreloads[entry.File] = true
			result.Preloads = append(result.Preloads, b.files[entry.File])
		}
		for _, asset := range entry.Assets {
			if !seenAssets[asset] {
				seenAssets[asset] = true
				result.Assets = append(result.Assets, b.files[asset])
			}
		}
		stack = stack[:top]
	}
	return result, nil
}
