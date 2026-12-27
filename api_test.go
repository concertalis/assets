package assets_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type apiSummary struct {
	names  map[string]bool
	errors map[string]string
}

func extractAPI(t *testing.T, file *ast.File) apiSummary {
	t.Helper()
	out := apiSummary{names: map[string]bool{}, errors: map[string]string{}}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for i, ident := range s.Names {
						if !ident.IsExported() {
							continue
						}
						switch d.Tok {
						case token.CONST:
							out.names["const."+ident.Name] = true
						case token.VAR:
							out.names["var."+ident.Name] = true
							if i < len(s.Values) {
								if call, ok := s.Values[i].(*ast.CallExpr); ok && len(call.Args) == 1 {
									if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "New" {
										if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
											out.errors[ident.Name] = lit.Value
										}
									}
								}
							}
						}
					}
				case *ast.TypeSpec:
					if !s.Name.IsExported() {
						continue
					}
					out.names["type."+s.Name.Name] = true
					if st, ok := s.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							for _, ident := range field.Names {
								if ident.IsExported() {
									out.names["field."+s.Name.Name+"."+ident.Name] = true
								}
							}
						}
					}
				}
			}
		case *ast.FuncDecl:
			if !d.Name.IsExported() {
				continue
			}
			if d.Recv == nil || len(d.Recv.List) == 0 {
				out.names["func."+d.Name.Name] = true
				continue
			}
			recv := receiverName(d.Recv.List[0].Type)
			out.names["method."+recv+"."+d.Name.Name] = true
		}
	}
	return out
}

func receiverName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiverName(e.X)
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return receiverName(e.X)
	default:
		return ""
	}
}

func adrPublicAPIBlock(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("docs", "adr", "0001-public-contract.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	_, rest, ok := strings.Cut(text, "## Public API\n")
	if !ok {
		t.Fatal("ADR has no Public API section")
	}
	_, after, ok := strings.Cut(rest, "```go\n")
	if !ok {
		t.Fatal("ADR Public API section has no go block")
	}
	block, _, ok := strings.Cut(after, "```")
	if !ok {
		t.Fatal("ADR Public API go block is not closed")
	}
	return block
}

func TestExportedAPIMatchesADR(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	actual := apiSummary{names: map[string]bool{}, errors: map[string]string{}}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	parsed := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", path, parseErr)
		}
		if file.Name.Name != "assets" {
			continue
		}
		parsed++
		summary := extractAPI(t, file)
		maps.Copy(actual.names, summary.names)
		maps.Copy(actual.errors, summary.errors)
	}
	if parsed == 0 {
		t.Fatal("no package assets source files found")
	}

	block := adrPublicAPIBlock(t)
	if !strings.HasPrefix(block, "package ") {
		block = "package assets\n\n" + block
	}
	adrFile, err := parser.ParseFile(fset, "ADR-public-api", block, 0)
	if err != nil {
		t.Fatalf("parse ADR Public API block: %v", err)
	}
	adr := extractAPI(t, adrFile)

	var missingInADR, missingInCode []string
	for name := range actual.names {
		if !adr.names[name] {
			missingInADR = append(missingInADR, name)
		}
	}
	for name := range adr.names {
		if !actual.names[name] {
			missingInCode = append(missingInCode, name)
		}
	}
	sort.Strings(missingInADR)
	sort.Strings(missingInCode)
	if len(missingInADR) > 0 {
		t.Errorf("exported names in code but not in ADR Public API: %v", missingInADR)
	}
	if len(missingInCode) > 0 {
		t.Errorf("names in ADR Public API but not in code: %v", missingInCode)
	}

	var errorDiffs []string
	for name, msg := range actual.errors {
		if adrMsg, ok := adr.errors[name]; !ok || adrMsg != msg {
			errorDiffs = append(errorDiffs, name)
		}
	}
	for name := range adr.errors {
		if _, ok := actual.errors[name]; !ok {
			errorDiffs = append(errorDiffs, name)
		}
	}
	sort.Strings(errorDiffs)
	if len(errorDiffs) > 0 {
		t.Errorf("error values differ between code and ADR: %v", errorDiffs)
	}
}
