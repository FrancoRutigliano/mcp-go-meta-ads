package approvalweb

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestPaths_EveryRegisteredPageIsPublic lee el código: cada ruta que se
// registra con mux.HandleFunc tiene que estar en Paths(), o el servidor la
// deja detrás del login del MCP y el link de Franco da 401.
func TestPaths_EveryRegisteredPageIsPublic(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	consts := map[string]string{}
	var registered []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ValueSpec:
				for i, name := range x.Names {
					if i < len(x.Values) {
						if lit, ok := x.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							consts[name.Name], _ = strconv.Unquote(lit.Value)
						}
					}
				}
			case *ast.CallExpr:
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if ok && sel.Sel.Name == "HandleFunc" && len(x.Args) > 0 {
					if id, ok := x.Args[0].(*ast.Ident); ok {
						registered = append(registered, id.Name)
					}
				}
			}
			return true
		})
	}
	if len(registered) < 10 {
		t.Fatalf("encontré sólo %d rutas registradas: el test no está leyendo bien el código", len(registered))
	}
	public := Paths()
	for _, name := range registered {
		value, ok := consts[name]
		if !ok {
			t.Errorf("%s no es una constante de texto conocida", name)
			continue
		}
		if !slices.Contains(public, value) {
			t.Errorf("%s (%s) se registra pero no está en Paths(): quedaría detrás del login", name, value)
		}
	}
}
