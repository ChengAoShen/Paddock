package nui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"paddock/app/nui"
)

// Read icon-bearing arguments and fields so new call sites are checked
// even when the sample workspace cannot render their state.
func TestIconNamesInSource(t *testing.T) {
	args := map[string]int{
		"Icon": 1, "IconFill": 1, "IconBtn": 1, "Btn": 2, "MenuLine": 1,
		"navItem": 5, "railFlyout": 3, "roundBtn": 1, "headButton": 0,
		"quietToggle": 3, "quietLine": 1, "iconOr": 2,
	}
	iconMaps := map[string]bool{
		"toolIcon": true, "kindIcon": true, "sysIcon": true,
		"noteIcon": true, "liveKindIcon": true, "regionIcons": true,
	}
	fset := token.NewFileSet()
	var check func(ast.Expr, ...string)
	check = func(expr ast.Expr, variants ...string) {
		if index, ok := expr.(*ast.IndexExpr); ok {
			if table, ok := index.X.(*ast.CompositeLit); ok {
				for _, entry := range table.Elts {
					if pair, ok := entry.(*ast.KeyValueExpr); ok {
						check(pair.Value, variants...)
					}
				}
			}
			return
		}
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		name, err := strconv.Unquote(lit.Value)
		if err != nil || name == "" {
			return
		}
		for _, variant := range variants {
			if nui.Glyph(name, variant) == nil {
				t.Errorf("%s: Glyph(%q, %q) could not resolve", fset.Position(lit.Pos()), name, variant)
			}
		}
	}
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.CallExpr:
				id, _ := n.Fun.(*ast.Ident)
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
					pkg, _ := sel.X.(*ast.Ident)
					if pkg != nil && pkg.Name == "nui" || sel.Sel.Name == "navItem" || sel.Sel.Name == "railFlyout" || sel.Sel.Name == "headButton" {
						id = sel.Sel
					}
				}
				if id == nil {
					return true
				}
				if i, ok := args[id.Name]; ok && i < len(n.Args) {
					switch id.Name {
					case "IconFill":
						check(n.Args[i], "fill")
					case "navItem", "railFlyout", "headButton":
						check(n.Args[i], "", "light", "fill")
					default:
						check(n.Args[i], "", "light")
					}
				}
			case *ast.CompositeLit:
				kind := ""
				switch typ := n.Type.(type) {
				case *ast.Ident:
					kind = typ.Name
				case *ast.SelectorExpr:
					if pkg, ok := typ.X.(*ast.Ident); ok && pkg.Name == "nui" {
						kind = typ.Sel.Name
					}
				}
				switch kind {
				case "Option", "DropdownOpts", "paletteItem", "metaPart":
					for _, el := range n.Elts {
						if field, ok := el.(*ast.KeyValueExpr); ok {
							if key, ok := field.Key.(*ast.Ident); ok && (key.Name == "Icon" || key.Name == "icon") {
								check(field.Value, "", "light")
							}
						}
					}
				}
			case *ast.ValueSpec:
				for i, name := range n.Names {
					if column, ok := map[string]int{"views": 2, "palettePages": 1}[name.Name]; ok && i < len(n.Values) {
						if rows, ok := n.Values[i].(*ast.CompositeLit); ok {
							for _, entry := range rows.Elts {
								if row, ok := entry.(*ast.CompositeLit); ok && column < len(row.Elts) {
									check(row.Elts[column], "", "light")
								}
							}
						}
					}
					if iconMaps[name.Name] && i < len(n.Values) {
						if values, ok := n.Values[i].(*ast.CompositeLit); ok {
							for _, el := range values.Elts {
								if pair, ok := el.(*ast.KeyValueExpr); ok {
									check(pair.Value, "", "light")
								}
							}
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
