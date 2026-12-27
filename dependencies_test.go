package assets_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func productionGoFiles(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") || filepath.Base(path) == "doc.go" {
			continue
		}
		out = append(out, path)
	}
	return out
}

func TestRootGoModRequiresOnlyStandardLibrary(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "module github.com/concertalis/assets") {
		t.Errorf("go.mod module line missing:\n%s", text)
	}
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.HasPrefix(trimmed, "module ") || strings.HasPrefix(trimmed, "go ") {
			continue
		}
		t.Errorf("unexpected go.mod line %q; the root module must require nothing", trimmed)
	}
}

func TestProductionImportsOnlyStandardLibrary(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	seen := 0
	for _, path := range productionGoFiles(t) {
		seen++
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		base := filepath.Base(path)
		for _, imp := range file.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			first, _, _ := strings.Cut(impPath, "/")
			if strings.Contains(first, ".") {
				t.Errorf("%s imports third-party package %q", path, impPath)
			}
			switch impPath {
			case "os/exec":
				t.Errorf("%s imports os/exec", path)
			case "net":
				t.Errorf("%s imports net (no outbound network client is allowed)", path)
			case "reflect":
				t.Errorf("%s imports reflect", path)
			case "net/http":
				if base != "handler.go" {
					t.Errorf("%s imports net/http; only handler.go may use the server side", path)
				}
			}
		}
		if base == "handler.go" {
			ast.Inspect(file, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok || ident.Name != "http" {
					return true
				}
				switch sel.Sel.Name {
				case "Get", "Post", "PostForm", "Head", "Client", "DefaultClient", "DefaultTransport", "Transport", "NewRequest", "NewRequestWithContext":
					t.Errorf("handler.go uses outbound client symbol http.%s", sel.Sel.Name)
				}
				return true
			})
		}
	}
	if seen == 0 {
		t.Fatal("no production Go files found")
	}
}

func TestNoOutboundNetworkOrExecCalls(t *testing.T) {
	t.Parallel()
	for _, path := range productionGoFiles(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, forbidden := range []string{"os/exec", "net.Dial", "http.Get(", "http.DefaultClient", "exec.Command"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s contains forbidden production text %q", path, forbidden)
			}
		}
	}
}

func TestNoFileClaimsNodeRuntimeRequirement(t *testing.T) {
	t.Parallel()
	paths := []string{
		"README.md",
		"CHANGELOG.md",
		"docs/index.md",
		"docs/guide.md",
		"docs/llms.txt",
		"docs/adr/0001-public-contract.md",
	}
	// Only check files that exist, and require the two main ones to exist.
	for _, required := range []string{"README.md", "docs/guide.md"} {
		if _, err := os.Stat(required); err != nil {
			t.Fatalf("%s: %v", required, err)
		}
	}
	forbidden := []string{
		"requires node",
		"requires node.js",
		"needs node",
		"install node",
		"node is required",
		"node.js is required",
		"npm install",
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lower := strings.ToLower(string(data))
		for _, phrase := range forbidden {
			if strings.Contains(lower, phrase) {
				t.Errorf("%s claims a Node runtime requirement (%q)", path, phrase)
			}
		}
	}
}
