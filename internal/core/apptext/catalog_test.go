package apptext

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func TestCatalogCoversDesktopSources(t *testing.T) {
	data, err := catalogs.ReadFile("locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var translations map[string]string
	if err := json.Unmarshal(data, &translations); err != nil {
		t.Fatal(err)
	}
	files := token.NewFileSet()
	audit := func(path string) {
		source, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(source, func(n ast.Node) bool {
			literal, ok := n.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(literal.Value)
			if err != nil || !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				return true
			}
			// Display each language's own name in the preference menu.
			if text == "简体中文" {
				return true
			}
			if strings.TrimSpace(translations[text]) == "" {
				t.Errorf("%s: missing English entry for %q", files.Position(literal.Pos()), text)
			}
			return true
		})
	}
	const root = "../../.."
	audit(filepath.Join(root, "main.go"))
	for _, dir := range []string{"internal/core/edit", "internal/core/engine", "internal/core/storage", "internal/ui/desktop", "internal/ui/editor"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
				audit(path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
