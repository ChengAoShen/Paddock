package nui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The interface reads its data through app/client only: no file of the
// pages imports a package under internal/. Tests may (they build their
// fixtures: a fake browser, a proxy setting, an agentd); allowed lists
// any other file that must, with why.
func TestInterfaceImportsNoInternal(t *testing.T) {
	allowed := map[string]string{
		// none: every page reaches the data layer through app/client
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(p, "paddock/internal/") {
				if _, ok := allowed[path]; !ok {
					t.Errorf("app/nui/%s imports %s: read it through app/client", path, p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestPagesUseUnifiedPictureDecoder ensures pages decode images (bitmaps
// and SVGs) exclusively through nui.DecodePicture so conversation cards,
// zoom viewers, and deliverables never diverge on SVG/bitmap support.
func TestPagesUseUnifiedPictureDecoder(t *testing.T) {
	forbidden := map[string]bool{
		"DecodeBitmap":       true,
		"DecodeBitmapScaled": true,
		"DecodeImage":        true,
	}
	err := filepath.WalkDir("pages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && id.Name == "ui" && forbidden[sel.Sel.Name] {
				pos := fset.Position(sel.Pos())
				t.Errorf("%s:%d calls ui.%s directly: use nui.DecodePicture instead", path, pos.Line, sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// maxPageVarSpecs ratchets down as page-level globals are moved onto
// nui.StateOf[T]. New code under app/nui/pages/ must not raise this cap.
const maxPageVarSpecs = 108

// TestPagesPackageVarCap guards against adding new package-level globals
// under app/nui/pages/.
func TestPagesPackageVarCap(t *testing.T) {
	count := 0
	err := filepath.WalkDir("pages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					count += len(vs.Names)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("app/nui/pages package-level var count: %d (cap %d)", count, maxPageVarSpecs)
	if count > maxPageVarSpecs {
		t.Errorf("app/nui/pages has %d package-level vars (cap %d): store page state in nui.StateOf instead of globals", count, maxPageVarSpecs)
	}
}
