package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestInternalLayers enforces the five-layer architecture in docs/CODE.md:
// lower layers under internal/ must never import higher layers.
//
//   - Layer 1 (models & vendors): modelinfo, providers, pool, gateway, claudebridge, codexcat, netproxy
//   - Layer 2 (agent adapters):   agentcfg, acp, native, agentd, mcpbus, library, browser
//   - Layer 3 (Paddock features): team, workflow, store
func TestInternalLayers(t *testing.T) {
	layerOf := map[string]int{
		"modelinfo": 1, "providers": 1, "pool": 1, "gateway": 1, "claudebridge": 1, "codexcat": 1, "netproxy": 1,
		"agentcfg": 2, "acp": 2, "native": 2, "agentd": 2, "mcpbus": 2, "library": 2, "browser": 2,
		"team": 3, "workflow": 3, "store": 3, "planner": 3,
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		parts := strings.Split(filepath.ToSlash(path), "/")
		if len(parts) < 2 {
			return nil
		}
		srcPkg := parts[0]
		srcLayer := layerOf[srcPkg]
		if srcLayer == 0 {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			rest, ok := strings.CutPrefix(p, "paddock/internal/")
			if !ok {
				continue
			}
			dstPkg := strings.Split(rest, "/")[0]
			dstLayer := layerOf[dstPkg]
			if dstLayer > srcLayer {
				t.Errorf("internal/%s (layer %d) imports paddock/internal/%s (layer %d): lower layers may not import higher layers", path, srcLayer, rest, dstLayer)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestSupportPackagesImportNoInternal: the pure support packages that both
// the Hub and the App (app/client) use import no paddock package, so either
// side can use them and they use neither. agents is the one Agent model and
// state derivation (docs/DESIGN-代码结构.md, B1).
func TestSupportPackagesImportNoInternal(t *testing.T) {
	for _, pkg := range []string{"agents", "subagent"} {
		err := filepath.WalkDir(pkg, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if p == "paddock" || strings.HasPrefix(p, "paddock/") {
					t.Errorf("internal/%s imports %s: support packages import no paddock package", path, p)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
