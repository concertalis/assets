package assets_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDocsAreCurrentAndPublic(t *testing.T) {
	t.Parallel()
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return string(data)
	}

	readme := read("README.md")
	for _, want := range []string{"github.com/concertalis/assets", "docs/adr/0001-public-contract.md", "docs/guide.md"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not contain %q", want)
		}
	}
	for _, stale := range []string{"No code yet", "Status: design"} {
		for _, path := range []string{"README.md", "docs/index.md", "docs/llms.txt"} {
			if strings.Contains(read(path), stale) {
				t.Errorf("%s still contains stale text %q", path, stale)
			}
		}
	}

	guide := read(filepath.Join("docs", "guide.md"))
	smallest := strings.Index(guide, "## Smallest useful program")
	nextSection := strings.Index(guide, "\n## ")
	if smallest < 0 || (nextSection >= 0 && smallest != nextSection+1) {
		t.Error("docs/guide.md must start its sections with ## Smallest useful program")
	}
	for _, want := range []string{
		"adr/0001-public-contract.md",
		"New(", "Lookup(", "Entry(", "Handler(",
		"StripPrefix", "ServeMux", "Immutable",
	} {
		if !strings.Contains(guide, want) {
			t.Errorf("docs/guide.md does not cover %q", want)
		}
	}

	index := read(filepath.Join("docs", "index.md"))
	if !strings.Contains(index, "guide.md") {
		t.Error("docs/index.md does not link the guide")
	}
	if nav := read("zensical.toml"); !strings.Contains(nav, `"Guide" = "guide.md"`) {
		t.Error("zensical.toml does not list the guide page in navigation")
	}

	changelog := read("CHANGELOG.md")
	if _, first, ok := strings.Cut(changelog, "## [0.1.0]"); !ok || !strings.Contains(first, "New") {
		t.Error("CHANGELOG.md has no [0.1.0] entries for the first implementation")
	}

	linkPattern := regexp.MustCompile(`(?i)\]\([^)]*documentation`)
	paths := []string{
		"README.md", "AGENTS.md", "SCAFFOLDING.md", "CHANGELOG.md", "SECURITY.md", "zensical.toml",
		filepath.Join("docs", "index.md"),
		filepath.Join("docs", "guide.md"),
		filepath.Join("docs", "glossary.md"),
		filepath.Join("docs", "llms.txt"),
		filepath.Join("docs", "adr", "0001-public-contract.md"),
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		body := string(data)
		for _, forbidden := range []string{"github.com/concertalis/documentation", "../documentation"} {
			if strings.Contains(body, forbidden) {
				t.Errorf("%s contains a private documentation reference %q", path, forbidden)
			}
		}
		if linkPattern.MatchString(body) {
			t.Errorf("%s contains a Markdown link to the private documentation repository", path)
		}
	}
}
