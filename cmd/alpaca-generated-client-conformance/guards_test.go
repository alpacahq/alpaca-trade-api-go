package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCommandDependencyAndHTTPFallbackGuards(t *testing.T) {
	findings, err := guardCommandSources(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatal(strings.Join(findings, "\n"))
	}
}

func TestSourceOverlayMutantsAreKilled(t *testing.T) {
	for name, source := range map[string]string{
		"facade-import":         "package mutant\nimport _ \"github.com/alpacahq/alpaca-trade-api-go/v3/alpaca\"\n",
		"http-fallback":         "package mutant\nimport \"net/http\"\nfunc f(){ _, _ = http.Get(\"http://127.0.0.1:1\") }\n",
		"aliased-http-fallback": "package mutant\nimport raw \"net/http\"\nvar _ = raw.Get\n",
		"default-http-fallback": "package mutant\nimport h \"net/http\"\nvar _ = h.DefaultClient\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "mutant.go"), []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			findings, err := guardCommandSources(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) == 0 {
				t.Fatal("source overlay mutant survived")
			}
		})
	}
}

//nolint:gocognit // AST checks stay together for auditability.
func guardCommandSources(root string) ([]string, error) {
	var findings []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		httpAliases := map[string]bool{}
		for _, imported := range file.Imports {
			value, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				return err
			}
			if value == "net/http" {
				name := "http"
				if imported.Name != nil {
					name = imported.Name.Name
				}
				httpAliases[name] = true
			}
			if !strings.HasPrefix(value, "github.com/alpacahq/alpaca-trade-api-go/v3") {
				continue
			}
			if strings.HasPrefix(value, "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/") ||
				strings.HasPrefix(
					value,
					"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/",
				) {
				continue
			}
			findings = append(findings, fmt.Sprintf("%s imports forbidden repository package %s", path, value))
		}
		if strings.Contains(path, string(filepath.Separator)+"safety"+string(filepath.Separator)) {
			return nil
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			packageName, packageCall := selector.X.(*ast.Ident)
			if !packageCall || !httpAliases[packageName.Name] {
				return true
			}
			switch selector.Sel.Name {
			case "Get", "Post", "NewRequest", "NewRequestWithContext":
				findings = append(findings, fmt.Sprintf(
					"%s contains forbidden direct HTTP fallback call %s",
					path,
					selector.Sel.Name,
				))
			case "DefaultClient", "DefaultTransport":
				findings = append(findings, fmt.Sprintf("%s contains forbidden default HTTP fallback %s", path, selector.Sel.Name))
			}
			return true
		})
		return nil
	})
	return findings, err
}
