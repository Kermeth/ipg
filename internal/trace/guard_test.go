package trace

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The trace is story-free because its fields take no free text. These rules keep it so as the
// app grows: keys are literals, closed sets are named lists, Env stays at startup and the
// probe, nobody makes an Op or logs through slog directly.

// envFiles may use Env: the environment, at startup and the probe.
var envFiles = map[string]bool{
	"main.go":                         true,
	"internal/app/settingsservice.go": true,
	"internal/app/trace.go":           true,
}

// guarded are the folders whose code may write to the trace.
var guarded = []string{".", "internal/app", "internal/llm", "internal/store", "internal/session",
	"internal/capture", "internal/prompt", "internal/memory"}

// keyed are the field constructors whose first argument is the key.
var keyed = map[string]bool{"N": true, "N64": true, "B": true, "Ms": true, "ID": true, "OneOf": true,
	"Word": true, "Env": true, "Host": true, "ErrCode": true, "Sizes": true, "Caller": true}

func TestTraceGuard(t *testing.T) {
	root := filepath.Join("..", "..")
	traced := 0
	for _, dir := range guarded {
		paths, _ := filepath.Glob(filepath.Join(root, dir, "*.go"))
		for _, p := range paths {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if checkFile(t, p, rel) {
				traced++
			}
		}
	}
	// A guard that finds nothing guards nothing.
	if traced < 6 {
		t.Fatalf("only %d files write to the trace: is the guard reading the right folders?", traced)
	}
}

func checkFile(t *testing.T, path, rel string) bool {
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	traceName := ""
	for _, imp := range f.Imports {
		switch strings.Trim(imp.Path.Value, `"`) {
		case "log/slog":
			t.Errorf("%s imports log/slog: write through internal/trace", rel)
		case "ipg/internal/trace":
			traceName = "trace"
			if imp.Name != nil {
				traceName = imp.Name.Name
			}
		}
	}
	if traceName == "" {
		return false
	}
	at := func(n ast.Node) string { return rel + ":" + itoa(fset.Position(n.Pos()).Line) }
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != traceName {
			return true
		}
		name := sel.Sel.Name
		if name == "Op" {
			t.Errorf("%s makes a trace.Op: add a constant to internal/trace", at(call))
		}
		if name == "Env" && !envFiles[rel] {
			t.Errorf("%s uses trace.Env outside startup and the probe", at(call))
		}
		if keyed[name] {
			if len(call.Args) == 0 {
				return true
			}
			if lit, ok := call.Args[0].(*ast.BasicLit); !ok || lit.Kind != token.STRING {
				t.Errorf("%s: a trace key must be a string literal", at(call))
			}
		}
		if name == "OneOf" || name == "Sizes" {
			// The allowed words: literals, named constants or a named list.
			for _, a := range call.Args[2:] {
				if !named(a) {
					t.Errorf("%s: trace.%s's allowed words must be literals or named lists", at(call), name)
				}
			}
		}
		return true
	})
	return true
}

// named is a literal, a name, pkg.Name or name[:].
func named(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.BasicLit:
		return v.Kind == token.STRING
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		_, ok := v.X.(*ast.Ident)
		return ok
	case *ast.SliceExpr:
		return v.Low == nil && v.High == nil && named(v.X)
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
