package nui_test

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"paddock/app/nui"
)

// An icon name without a symbol draws an empty box of the icon's size
// (iconOf): beside a button's label it leaves a gap, and the hover shade
// sits off the text. Every name in the table has its symbol in the three
// weights the pages draw.
func TestIconTableHasItsSymbols(t *testing.T) {
	for _, name := range nui.IconNames() {
		for _, v := range []string{"", "light", "fill"} {
			if nui.Glyph(name, v) == nil {
				t.Errorf("the icon %q has no symbol in the weight %q", name, v)
			}
		}
	}
}

// Every icon name the sources under app/nui give to Icon or IconFill has a
// symbol: the names written at the call, and those that reach it through
// a helper's parameter (Btn, IconBtn), a field (DropdownOpts.Icon), a
// variable, a table or what a function returns. Names that come from the
// Hub's data are not in the sources and are not checked here.
func TestIconNamesInTheSourcesResolve(t *testing.T) {
	src := loadNUISources(t)
	for _, entry := range []struct {
		fn       string
		variants []string
	}{
		{"Icon", []string{"", "light"}}, // light at 13 and under
		{"IconFill", []string{"fill"}},
	} {
		names := src.namesReaching(t, entry.fn)
		if len(names) < 20 && entry.fn == "Icon" {
			t.Fatalf("only %d icon names found reaching %s: the walk is broken", len(names), entry.fn)
		}
		var sorted []string
		for n := range names {
			sorted = append(sorted, n)
		}
		sort.Strings(sorted)
		for _, n := range sorted {
			if n == "" {
				continue // no icon
			}
			if n == nui.WidgetSecretaryIcon {
				continue // drawn by kit.SecretaryAvatar, not a symbol
			}
			for _, v := range entry.variants {
				if nui.Glyph(n, v) == nil {
					t.Errorf("%s: the icon %q has no symbol (weight %q): it draws an empty box. Add it to iconNames (icons_gen.go) or symbols/",
						strings.Join(names[n], ", "), n, v)
				}
			}
		}
		t.Logf("%s: %d names", entry.fn, len(sorted))
	}
}

// nuiSources is the packages under app/nui, type-checked far enough to
// tell which variable, parameter or field a name is.
type nuiSources struct {
	fset  *token.FileSet
	pkgs  map[string]*types.Package
	infos []*types.Info
	files []*ast.File
	info  map[*ast.File]*types.Info
	root  *types.Package
}

const nuiPath = "paddock/app/nui"

func loadNUISources(t *testing.T) *nuiSources {
	t.Helper()
	s := &nuiSources{fset: token.NewFileSet(), pkgs: map[string]*types.Package{}, info: map[*ast.File]*types.Info{}}
	dirs := map[string]string{} // import path → folder
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if n := d.Name(); n == "testdata" || n == "symbols" {
			return filepath.SkipDir
		}
		if bp, err := build.Default.ImportDir(p, 0); err == nil && len(bp.GoFiles)+len(bp.CgoFiles) > 0 && !unconverted(p, bp.GoFiles) {
			dirs[path.Join(nuiPath, filepath.ToSlash(p))] = p
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var load func(ip string) *types.Package
	load = func(ip string) *types.Package {
		if p, ok := s.pkgs[ip]; ok {
			return p
		}
		dir, ok := dirs[ip]
		if !ok {
			// A package outside app/nui: its names are not needed, and
			// what uses them is left untyped.
			p := types.NewPackage(ip, path.Base(ip))
			p.MarkComplete()
			s.pkgs[ip] = p
			return p
		}
		s.pkgs[ip] = nil // (a cycle would not compile)
		bp, err := build.Default.ImportDir(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		var files []*ast.File
		for _, name := range append(append([]string{}, bp.GoFiles...), bp.CgoFiles...) {
			f, err := parser.ParseFile(s.fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
		conf := types.Config{Importer: importerFunc(func(p string) (*types.Package, error) { return load(p), nil }),
			Error: func(error) {}, FakeImportC: true}
		p, _ := conf.Check(ip, s.fset, files, info)
		s.pkgs[ip] = p
		s.infos = append(s.infos, info)
		for _, f := range files {
			s.files = append(s.files, f)
			s.info[f] = info
		}
		return p
	}
	var ips []string
	for ip := range dirs {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	for _, ip := range ips {
		load(ip)
	}
	if s.root = s.pkgs[nuiPath]; s.root == nil {
		t.Fatal("app/nui did not load")
	}
	return s
}

// unconverted reports a package still to be written for mygo 1.0, whose
// calls do not type-check: it is walked once it is.
func unconverted(dir string, files []string) bool {
	for _, name := range files {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && strings.Contains(string(b), "TODO(mygo"+" 1.0)") {
			return true
		}
	}
	return false
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(p string) (*types.Package, error) { return f(p) }

// flow is a value going into a variable, a parameter, a field or a
// function's result: expr, or result res of the call expr when res >= 0.
type flow struct {
	to   types.Object
	expr ast.Expr
	res  int
	info *types.Info
}

// namesReaching returns the string literals that reach the name parameter
// of nui's function fn, each with where it is written.
func (s *nuiSources) namesReaching(t *testing.T, fn string) map[string][]string {
	t.Helper()
	f, _ := s.root.Scope().Lookup(fn).(*types.Func)
	if f == nil {
		t.Fatalf("no nui.%s", fn)
	}
	params := f.Type().(*types.Signature).Params()
	var seed types.Object
	for i := range params.Len() {
		if params.At(i).Name() == "name" {
			seed = params.At(i)
		}
	}
	if seed == nil {
		t.Fatalf("nui.%s has no name parameter", fn)
	}
	flows := s.flows()
	is := map[types.Object]bool{seed: true}
	names := map[string][]string{}
	seen := map[ast.Expr]bool{}
	changed := true
	var mark func(e ast.Expr, info *types.Info)
	mark = func(e ast.Expr, info *types.Info) {
		add := func(o types.Object) {
			if o != nil && !is[o] {
				is[o], changed = true, true
			}
		}
		switch e := e.(type) {
		case *ast.ParenExpr:
			mark(e.X, info)
		case *ast.BasicLit:
			if e.Kind == token.STRING && !seen[e] {
				seen[e] = true
				if v, err := strconv.Unquote(e.Value); err == nil {
					pos := s.fset.Position(e.Pos())
					names[v] = append(names[v], pos.Filename+":"+strconv.Itoa(pos.Line))
				}
			}
		case *ast.Ident:
			add(info.Uses[e])
		case *ast.SelectorExpr:
			add(info.Uses[e.Sel])
		case *ast.IndexExpr: // a table of names
			mark(e.X, info)
		case *ast.CompositeLit:
			if _, ok := types.Unalias(typeOf(info, e)).Underlying().(*types.Struct); ok {
				return
			}
			elts := e.Elts
			// A fixed-size array literal is a tuple ({icon, title, body}):
			// only its first field is an icon.
			if _, ok := types.Unalias(typeOf(info, e)).Underlying().(*types.Array); ok && len(elts) > 1 {
				elts = elts[:1]
			}
			for _, el := range elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				mark(el, info)
			}
		case *ast.FuncLit: // a name that is followed
			if sig := sigOf(info, e); sig != nil && sig.Results().Len() == 1 {
				add(sig.Results().At(0))
			}
		case *ast.CallExpr:
			if named(e.Fun, "StringOf") && len(e.Args) == 1 {
				mark(e.Args[0], info) // the same text, as a function
				return
			}
			if tv, ok := info.Types[e.Fun]; ok && tv.IsType() && len(e.Args) == 1 { // string(x)
				mark(e.Args[0], info)
				return
			}
			if sig := sigOf(info, e.Fun); sig != nil && sig.Results().Len() > 0 {
				add(sig.Results().At(0))
			}
		}
	}
	for changed {
		changed = false
		for _, fl := range flows {
			if !is[fl.to] {
				continue
			}
			if fl.res < 0 {
				mark(fl.expr, fl.info)
			} else if sig := sigOf(fl.info, fl.expr.(*ast.CallExpr).Fun); sig != nil && fl.res < sig.Results().Len() {
				if o := sig.Results().At(fl.res); !is[o] {
					is[o], changed = true, true
				}
			}
		}
	}
	return names
}

// named reports whether fun is the function name, of any package.
func named(fun ast.Expr, name string) bool {
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		return sel.Sel.Name == name
	}
	id, ok := fun.(*ast.Ident)
	return ok && id.Name == name
}

func typeOf(info *types.Info, e ast.Expr) types.Type {
	if tv, ok := info.Types[e]; ok && tv.Type != nil {
		return tv.Type
	}
	return types.Typ[types.Invalid]
}

func sigOf(info *types.Info, fun ast.Expr) *types.Signature {
	// A function by name has its declared signature: a generic one's, whose
	// parameters are the same objects at every call.
	name := fun
	if ix, ok := name.(*ast.IndexExpr); ok {
		name = ix.X
	}
	if sel, ok := name.(*ast.SelectorExpr); ok {
		name = sel.Sel
	}
	if id, ok := name.(*ast.Ident); ok {
		if f, ok := info.Uses[id].(*types.Func); ok {
			return f.Origin().Signature()
		}
	}
	sig, _ := types.Unalias(typeOf(info, fun)).Underlying().(*types.Signature)
	return sig
}

// flows lists where the sources put a value: assignments, declarations,
// arguments, fields of a literal, returns, and a range's variable (which
// takes what its table holds, so it flows back to the table).
func (s *nuiSources) flows() []flow {
	var out []flow
	for _, f := range s.files {
		info := s.info[f]
		target := func(e ast.Expr) types.Object {
			for {
				switch x := e.(type) {
				case *ast.ParenExpr:
					e = x.X
					continue
				case *ast.IndexExpr: // table[k] = name
					e = x.X
					continue
				case *ast.Ident:
					if o := info.Defs[x]; o != nil {
						return o
					}
					return info.Uses[x]
				case *ast.SelectorExpr:
					return info.Uses[x.Sel]
				}
				return nil
			}
		}
		assign := func(lhs, rhs []ast.Expr) {
			if len(lhs) == len(rhs) {
				for i := range lhs {
					if o := target(lhs[i]); o != nil {
						out = append(out, flow{o, rhs[i], -1, info})
					}
				}
			} else if len(rhs) == 1 {
				if call, ok := rhs[0].(*ast.CallExpr); ok {
					for i := range lhs {
						if o := target(lhs[i]); o != nil {
							out = append(out, flow{o, call, i, info})
						}
					}
				}
			}
		}
		var sigs []*types.Signature // the functions around the node
		var walk func(n ast.Node)
		walk = func(n ast.Node) {
			ast.Inspect(n, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncDecl:
					if n.Body == nil {
						return false
					}
					sig, _ := info.Defs[n.Name].Type().(*types.Signature)
					sigs = append(sigs, sig)
					walk(n.Body)
					sigs = sigs[:len(sigs)-1]
					return false
				case *ast.FuncLit:
					sigs = append(sigs, sigOf(info, n))
					walk(n.Body)
					sigs = sigs[:len(sigs)-1]
					return false
				case *ast.ReturnStmt:
					if len(sigs) == 0 || sigs[len(sigs)-1] == nil {
						return true
					}
					res := sigs[len(sigs)-1].Results()
					if len(n.Results) == res.Len() {
						for i, e := range n.Results {
							out = append(out, flow{res.At(i), e, -1, info})
						}
					} else if len(n.Results) == 1 {
						if call, ok := n.Results[0].(*ast.CallExpr); ok {
							for i := range res.Len() {
								out = append(out, flow{res.At(i), call, i, info})
							}
						}
					}
				case *ast.AssignStmt:
					assign(n.Lhs, n.Rhs)
				case *ast.ValueSpec:
					lhs := make([]ast.Expr, len(n.Names))
					for i, id := range n.Names {
						lhs[i] = id
					}
					assign(lhs, n.Values)
				case *ast.RangeStmt:
					if n.Value != nil {
						if o := target(n.Value); o != nil {
							out = append(out, flow{o, n.X, -1, info})
						}
					}
				case *ast.CallExpr:
					sig := sigOf(info, n.Fun)
					if sig == nil {
						return true
					}
					ps := sig.Params()
					for i, a := range n.Args {
						j := i
						if j >= ps.Len() {
							if !sig.Variadic() {
								break
							}
							j = ps.Len() - 1
						}
						out = append(out, flow{ps.At(j), a, -1, info})
					}
				case *ast.CompositeLit:
					st, ok := types.Unalias(typeOf(info, n)).Underlying().(*types.Struct)
					if !ok {
						return true
					}
					for i, el := range n.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok {
							if id, ok := kv.Key.(*ast.Ident); ok {
								if o := info.Uses[id]; o != nil {
									out = append(out, flow{o, kv.Value, -1, info})
								}
							}
						} else if i < st.NumFields() {
							out = append(out, flow{st.Field(i), el, -1, info})
						}
					}
				}
				return true
			})
		}
		walk(f)
	}
	return out
}
