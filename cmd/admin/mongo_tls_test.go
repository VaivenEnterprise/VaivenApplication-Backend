package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryMongoConnectUsesTLSCA evita que un comando de admin se conecte a
// MongoDB sin la CA privada (spec 024, fase 1): en staging y producción el
// servidor exige TLS, y un comando sin WithTLSCAFile falla con un error de
// selección de servidor que no dice la causa (pasó con audit-provision y
// audit-verify).
func TestEveryMongoConnectUsesTLSCA(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Connect" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "mongodb" {
				return true
			}
			checked++
			text := string(src[fset.Position(call.Pos()).Offset:fset.Position(call.End()).Offset])
			if !strings.Contains(text, "WithTLSCAFile") {
				t.Errorf("%s: mongodb.Connect sin mongodb.WithTLSCAFile(cfg.MongoTLSCAFile)", fset.Position(call.Pos()))
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no se encontró ninguna llamada a mongodb.Connect: la prueba quedó obsoleta")
	}
}
