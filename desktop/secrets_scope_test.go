package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const secretsPkg = "github.com/anandprtp/Antra/desktop/internal/secrets"

// storeUses type-checks one package directory (its non-test files for this platform) and lists every use of
// the secrets store: a call to Open, or any method call whose receiver is a *secrets.Store, whatever the
// variable, field, import name or key is called. Each entry is "file:Name". imp is shared, so each dependency
// is type-checked once for the whole sweep.
func storeUses(t *testing.T, imp types.Importer, fset *token.FileSet, dir string) []string {
	t.Helper()
	bp, err := build.ImportDir(dir, 0)
	if err != nil {
		if _, ok := err.(*build.NoGoError); ok {
			return nil
		}
		t.Fatal(err)
	}
	var files []*ast.File
	for _, n := range bp.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: imp}
	if _, err := conf.Check(dir, fset, files, info); err != nil {
		t.Fatalf("type-check %s: %v", dir, err)
	}
	var out []string
	for _, f := range files {
		name := filepath.Base(fset.Position(f.Pos()).Filename)
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if s := info.Selections[sel]; s != nil && isStore(s.Recv()) {
				out = append(out, name+":"+sel.Sel.Name)
			} else if o := info.Uses[sel.Sel]; o != nil && o.Pkg() != nil && o.Pkg().Path() == secretsPkg && o.Name() == "Open" {
				out = append(out, name+":Open")
			}
			return true
		})
	}
	sort.Strings(out)
	return out
}

// exportImporter reads compiled export data that `go list -export` leaves in the build cache: much faster than
// type-checking every dependency (wails, the standard library) from source.
func exportImporter(t *testing.T, fset *token.FileSet) types.Importer {
	t.Helper()
	out, err := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}}={{.Export}}", "./...").Output()
	if err != nil {
		t.Fatalf("go list -export: %v", err)
	}
	exports := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && v != "" {
			exports[k] = v
		}
	}
	return importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		p, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(p)
	})
}

func isStore(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == secretsPkg && n.Obj().Name() == "Store"
}

// TestSecretReadsConfined (Task 13 sweep, widened in fix round 1): only the My Library code touches the
// credential store. Allowed: internal/secrets, internal/mylib, internal/podcast, internal/legacycfg and
// app_mylibrary.go. app_import.go may open it to write what it imports (Set/Has), never Get. The check
// follows types, not names, so a renamed import, constant, variable key or field does not hide a read.
func TestSecretReadsConfined(t *testing.T) {
	allowedDir := map[string]bool{"internal/secrets": true, "internal/mylib": true, "internal/podcast": true, "internal/legacycfg": true}
	var dirs []string
	filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		p = filepath.ToSlash(p)
		if d.IsDir() && (p == "frontend" || p == "testdata" || p == "build" || strings.HasPrefix(d.Name(), ".")) && p != "." {
			return filepath.SkipDir
		}
		if d.IsDir() && !allowedDir[p] {
			dirs = append(dirs, p)
		}
		return nil
	})
	if len(dirs) < 30 {
		t.Fatalf("walk found %d dirs", len(dirs))
	}
	fset := token.NewFileSet()
	imp := exportImporter(t, fset)
	for _, d := range dirs {
		for _, u := range storeUses(t, imp, fset, d) {
			file, method, _ := strings.Cut(u, ":")
			switch {
			case d == "." && file == "app_mylibrary.go":
			case d == "." && file == "app_import.go" && (method == "Open" || method == "Set" || method == "Has"):
			default:
				t.Errorf("%s/%s uses the credential store (%s)", d, file, method)
			}
		}
	}

	// negative control: a read through a renamed import, a constant built from parts, a variable key and a field
	if got := strings.Join(storeUses(t, imp, fset, "testdata/secretleak"), ","); got != "leak.go:Get,leak.go:Open" {
		t.Fatalf("the checker missed a disguised read: %q", got)
	}
}
