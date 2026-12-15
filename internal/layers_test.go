package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// layerOf places every package under internal/ (subpackages by their
// path) in the layers of docs/CODE.md:
//
//   - 0 support: no Paddock feature; imports only other support packages
//   - 1 models and vendors
//   - 2 agent adapters
//   - 3 Paddock features
//   - 4 services and assembly: what runs the layers (may use them all;
//     in docs/CODE.md they come after the layers, beside cmd/paddock)
//
// A package not in it fails TestEveryPackageHasALayer.
var layerOf = map[string]int{
	"agents": 0, "applog": 0, "changed": 0, "claudetui": 0, "convfold": 0, "hubtext": 0, "approvalrule": 0, "checkcmd": 0, "claudeauth": 0, "config": 0, "config/hometest": 0, "masking": 0, "mux": 0, "netproxy": 0,
	"pairing": 0, "permmode": 0, "pricing": 0, "proc": 0, "relay": 0, "relay/relaytest": 0, "relver": 0, "secure": 0, "zdelta": 0,
	"shellenv": 0, "subagent": 0, "tempfiles": 0, "memtrim": 0, "translate": 0, "websearch": 0, "worktree": 0,

	"claudebridge": 1, "llm": 1, "claudebridge/fakeclaude": 1, "codexcat": 1, "gateway": 1, "poollend": 1, "modelinfo": 1,
	"pool": 1, "signinimport": 1, "providers": 1, "providers/providertest": 1, "signin": 1,

	"acp": 2, "acp/acptest": 2, "acp/acptest/fakeacp": 2, "agentcfg": 2, "agentcfg/edit": 2, "agentd": 2, "browser": 2,
	"library": 2, "mcpbus": 2, "native": 2, "native/claude": 2, "native/codex": 2, "profile": 2,

	"checkout": 3, "convimport": 3, "planner": 3, "store": 3, "team": 3, "team/advisor": 3, "team/parts": 3, "team/secretary": 3, "team/split": 3, "team/teamtest": 3, "workflow": 3,

	"hubserve": 4, "poollend/link": 4, "localhost": 4, "nodes": 4, "nodes/sshtest": 4, "remote": 4, "selfupdate": 4,
}

// internalImports is every package under internal/ (by its path there)
// with the packages under internal/ its non-test files import.
func internalImports(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir // not a package of the module
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		pkg := filepath.ToSlash(filepath.Dir(path))
		if pkg == "." {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		if _, ok := out[pkg]; !ok {
			out[pkg] = nil
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if rest, ok := strings.CutPrefix(p, "paddock/internal/"); ok && !slices.Contains(out[pkg], rest) {
				out[pkg] = append(out[pkg], rest)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestEveryPackageHasALayer: a new package says where it belongs.
func TestEveryPackageHasALayer(t *testing.T) {
	for pkg := range internalImports(t) {
		if _, ok := layerOf[pkg]; !ok {
			t.Errorf("internal/%s has no layer: add it to layerOf (and docs/CODE.md)", pkg)
		}
	}
}

// TestInternalLayers enforces the layers of docs/CODE.md over what each
// package uses directly or through others: nothing reaches a higher
// layer (a support package reaches only support packages).
func TestInternalLayers(t *testing.T) {
	imports := internalImports(t)
	for pkg := range imports {
		from, ok := layerOf[pkg]
		if !ok {
			continue // TestEveryPackageHasALayer says so
		}
		// breadth first, keeping the path to each package reached
		via := map[string]string{pkg: ""}
		queue := []string{pkg}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, dst := range imports[cur] {
				if _, seen := via[dst]; seen {
					continue
				}
				via[dst] = cur
				queue = append(queue, dst)
				if to, ok := layerOf[dst]; ok && to > from {
					chain := []string{dst}
					for p := cur; p != ""; p = via[p] {
						chain = append([]string{p}, chain...)
					}
					t.Errorf("internal/%s (layer %d) reaches internal/%s (layer %d): %s", pkg, from, dst, to, strings.Join(chain, " → "))
				}
			}
		}
	}
}

// TestSupportPackagesImportNoInternal: the pure support packages that both
// the Hub and the App (app/client) use import no paddock package, so either
// side can use them and they use neither. agents is the one Agent model and
// state derivation (docs/DESIGN-代码结构.md, B1).
// TestClaudeBridgeOnlyForTheGateway: the Claude bridge (Claude Code
// driven as a model provider) serves only requests that go through the
// gateway. Reading a Claude sign-in (who, which home, which models, the
// plan's usage) is internal/claudeauth's, for anyone.
func TestClaudeBridgeOnlyForTheGateway(t *testing.T) {
	for pkg, imps := range internalImports(t) {
		if !slices.Contains(imps, "claudebridge") {
			continue
		}
		switch pkg {
		case "gateway", "providers":
		default:
			t.Errorf("internal/%s imports internal/claudebridge: only the gateway's providers drive it (a sign-in is internal/claudeauth's)", pkg)
		}
	}
}

func TestSupportPackagesImportNoInternal(t *testing.T) {
	for _, pkg := range []string{"agents", "subagent", "hubtext"} {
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

// TestEveryPackageIsInCodeMd: docs/CODE.md names every package under
// internal/, so the layer table never falls behind the code.
func TestEveryPackageIsInCodeMd(t *testing.T) {
	doc, err := os.ReadFile("../docs/CODE.md")
	if err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.Contains(string(doc), "`"+name+"`") && !strings.Contains(string(doc), "internal/"+name) {
			t.Errorf("internal/%s is not named in docs/CODE.md: add it to the layer table or the support packages", name)
		}
	}
}
