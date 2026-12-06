package solution_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub/scrubtest"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// A writer puts text on disk. Each takes the fields of a corpus entry, as
// one write, in a project folder; logTo gets what the writer sends anywhere
// other than the project.
type writer func(t *testing.T, project string, environ []string, logTo io.Writer, fields []string)

// writers lists every function of the program that writes text that is not
// fixed in the code, by the name TestEveryWriteIsChecked finds it under.
// Each one must call the secret check, and each one gets the corpus.
var writers = map[string]writer{
	"state.(*ErrorLog).Write": func(t *testing.T, project string, environ []string, logTo io.Writer, fields []string) {
		t.Helper()
		// The program logs through slog, which puts a record on one line
		// and writes a line break in a value as \n.
		log := slog.New(slog.NewTextHandler(state.NewErrorLog(project, environ, logTo), nil))
		log.Error("a corpus entry", "text", strings.Join(fields, "\n"))
	},
	"state.(*Folder).save": func(t *testing.T, project string, environ []string, logTo io.Writer, fields []string) {
		t.Helper()
		f := state.NewFolder(project, environ, slog.New(slog.NewTextHandler(logTo, nil)))
		// A rejection is an error, and the test looks at what was written,
		// so the errors are not needed. A session holds the most free text:
		// failed commands and excerpts of their errors.
		_ = f.UpdateSession(t.Context(), "corpus", func(s *state.Session) {
			for _, field := range fields {
				s.Failures = append(s.Failures, state.Failure{Command: field})
			}
		})
		_ = f.UpdateState(t.Context(), func(s *state.State) {
			for _, field := range fields {
				s.Checked[field] = time.Time{}
			}
		})
	},
	"ledger.(*Store).save": func(t *testing.T, project string, environ []string, _ io.Writer, fields []string) {
		t.Helper()
		// The fields go into the text fields of one learning, so the check
		// reads them together, as it reads a learning. The store takes the
		// recorder from git's user.name, so the fourth field reaches it
		// through git, as the person's name does. A field the entry does not
		// fill keeps text of the test's own.
		e := ledger.Entry{
			Kind: ledger.Lesson, Statement: "A corpus entry.", Why: "The corpus goes through every writer.", SaidBy: "Ana",
		}
		user := "Sam"
		texts := []*string{&e.Statement, &e.Why, &e.SaidBy, &user, &e.Until.Arg}
		if len(fields) > len(texts) {
			t.Fatalf("a corpus entry has %d fields, and a learning takes %d", len(fields), len(texts))
		}
		for i, field := range fields {
			*texts[i] = field
		}
		if e.Until.Arg != "" {
			e.Until.Kind = ledger.UntilConfirmed
		}
		environ = append(slices.Clone(environ), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0="+user)
		// A rejection is an error, and the test looks at what was written,
		// so the error is not needed.
		_, _ = ledger.NewStore(project, environ).Add(t.Context(), e)
	},
}

// The secret check, as the program calls it.
const checkFunc = "(*github.com/sunderee/claude-continual-learning/solution/internal/scrub.Checker).Check"

// contentWrites are the calls that put bytes on disk, and which argument
// holds the bytes. Creating, moving and removing files and folders is
// left out: it adds no text of its own.
var contentWrites = map[string]int{
	"os.WriteFile":           1,
	"(*os.Root).WriteFile":   1,
	"(*os.File).Write":       0,
	"(*os.File).WriteString": 0,
	"(*os.File).WriteAt":     0,
	"(*os.File).ReadFrom":    0,
	"os.Symlink":             0,
	"(*os.Root).Symlink":     0,
	"os.CopyFS":              1,
	"syscall.Write":          1,
	"syscall.Pwrite":         1,
}

// standardStreams are *os.File values that are not files in the project.
var standardStreams = map[string]bool{"os.Stdin": true, "os.Stdout": true, "os.Stderr": true}

type goPackage struct {
	Dir        string
	ImportPath string
	GoFiles    []string
}

// programPackages lists the packages the program is built from: the module
// root and everything under cmd/ and internal/, for this platform.
func programPackages(t *testing.T) []goPackage {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-json", ".", "./cmd/...", "./internal/...")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []goPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p goPackage
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// checkedPackage is a package of the program, parsed and type-checked.
type checkedPackage struct {
	short string // its import path without the module path and internal/
	files []*ast.File
	info  *types.Info
}

// typeCheck parses and type-checks the packages the program is built from.
func typeCheck(t *testing.T) (*token.FileSet, []checkedPackage) {
	t.Helper()
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	var out []checkedPackage
	for _, p := range programPackages(t) {
		var files []*ast.File
		for _, name := range p.GoFiles {
			path := filepath.Join(p.Dir, name)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(fset, path, src, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		info := &types.Info{
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		conf := types.Config{Importer: imp.(types.ImporterFrom)}
		if _, err := conf.Check(p.ImportPath, fset, files, info); err != nil {
			t.Fatalf("type-checking %s: %v", p.ImportPath, err)
		}
		short := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, modulePath+"/"), "internal/")
		out = append(out, checkedPackage{short, files, info})
	}
	return fset, out
}

// writeSite is a place in the program that writes to disk.
type writeSite struct {
	pos      token.Position
	call     string
	constant bool // the bytes are fixed in the code
}

// TestEveryWriteIsChecked finds every function in the program that writes
// to disk, by type-checking the source, and shows that each one either
// writes only text fixed in the code or calls the secret check, and that
// each one that writes other text is in the writers list, so the corpus
// goes through it.
func TestEveryWriteIsChecked(t *testing.T) {
	fset, pkgs := typeCheck(t)
	sites := map[string][]writeSite{} // function: its writes
	checks := map[string]bool{}       // function: it calls the check
	for _, p := range pkgs {
		for _, f := range p.files {
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				name := funcName(p.short, fd)
				sig, _ := p.info.Defs[fd.Name].Type().(*types.Signature)
				found, calls := scanFunc(fset, p.info, fd.Body, sig)
				if len(found) > 0 {
					sites[name] = found
				}
				if calls {
					checks[name] = true
				}
			}
		}
	}

	var unchecked []string
	for _, name := range slices.Sorted(maps.Keys(sites)) {
		fixed := true
		for _, s := range sites[name] {
			fixed = fixed && s.constant
			t.Logf("%s: %s at %s (fixed text: %v)", name, s.call, s.pos, s.constant)
		}
		if fixed {
			continue
		}
		unchecked = append(unchecked, name)
		if !checks[name] {
			t.Errorf("%s writes text to disk without calling the secret check, %s", name, checkFunc)
		}
		if writers[name] == nil {
			t.Errorf("%s writes text to disk and is not in the writers list, so the corpus does not go through it", name)
		}
	}
	for name := range writers {
		if !slices.Contains(unchecked, name) {
			t.Errorf("the writers list names %s, which does not write text to disk", name)
		}
	}
	if len(sites) == 0 {
		t.Error("no function writes to disk: the test no longer recognises the calls")
	}
}

// TestOnlyTheStoreTouchesTheLedger: no function outside internal/ledger
// both names LEARNINGS.md in a constant and calls the os package, other
// than to look at a file without opening it, so every read and write of
// the file goes through the ledger store, which refuses a linked file and
// changes the file under the lock. The test does not see a name built at
// run time, or one a function is handed by another.
func TestOnlyTheStoreTouchesTheLedger(t *testing.T) {
	_, pkgs := typeCheck(t)
	seen := false
	for _, p := range pkgs {
		for _, f := range p.files {
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				var names, callsOS bool
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					e, ok := n.(ast.Expr)
					if !ok {
						return true
					}
					if id, ok := e.(*ast.Ident); ok {
						if fn, ok := p.info.Uses[id].(*types.Func); ok && fn.Pkg() != nil && fn.Pkg().Path() == "os" && !looksOnly[fn.FullName()] {
							callsOS = true
						}
					}
					if tv, ok := p.info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String &&
						strings.Contains(constant.StringVal(tv.Value), ledger.File) {
						names = true
					}
					return true
				})
				if !names || !callsOS {
					continue
				}
				if p.short != "ledger" {
					t.Errorf("%s names %s and calls the os package; only the ledger store may open the file", funcName(p.short, fd), ledger.File)
				}
				seen = true
			}
		}
	}
	if !seen {
		t.Errorf("no function names %s and calls the os package: the test no longer sees the store", ledger.File)
	}
}

// looksOnly are the functions of the os package that look at a file
// without opening it, which code that checks paths, such as the hook that
// refuses edits of the ledger, may call on it.
var looksOnly = map[string]bool{
	"os.Stat": true, "os.Lstat": true, "os.SameFile": true, "os.Readlink": true, "os.ReadDir": true,
}

// funcName names a function as pkg.Func, pkg.T.Method or pkg.(*T).Method.
func funcName(pkg string, fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return pkg + "." + fd.Name.Name
	}
	recv := fd.Recv.List[0].Type
	if idx, ok := recv.(*ast.IndexExpr); ok {
		recv = idx.X
	}
	if star, ok := recv.(*ast.StarExpr); ok {
		x := star.X
		if idx, ok := x.(*ast.IndexExpr); ok {
			x = idx.X
		}
		return pkg + ".(*" + types.ExprString(x) + ")." + fd.Name.Name
	}
	return pkg + "." + types.ExprString(recv) + "." + fd.Name.Name
}

// writable reports whether to is an interface that has a method writing
// bytes, or none at all.
func writable(to types.Type) bool {
	iface, ok := to.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	if iface.NumMethods() == 0 {
		return true
	}
	for m := range iface.Methods() {
		switch m.Name() {
		case "Write", "WriteString", "WriteAt", "ReadFrom":
			return true
		}
	}
	return false
}

// scanFunc finds the writes to disk in the body of a function with the
// signature sig, function literals included, and whether it calls the
// secret check.
func scanFunc(fset *token.FileSet, info *types.Info, body *ast.BlockStmt, sig *types.Signature) (found []writeSite, callsCheck bool) {
	isFile := func(e ast.Expr) bool {
		tv, ok := info.Types[e]
		if !ok {
			return false
		}
		ptr, ok := tv.Type.(*types.Pointer)
		if !ok {
			return false
		}
		named, ok := ptr.Elem().(*types.Named)
		return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "os" && named.Obj().Name() == "File"
	}
	isStream := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		obj, ok := info.Uses[sel.Sel].(*types.Var)
		return ok && obj.Pkg() != nil && standardStreams[obj.Pkg().Path()+"."+obj.Name()]
	}
	constant := func(e ast.Expr) bool {
		if tv, ok := info.Types[e]; ok && tv.Value != nil {
			return true
		}
		// []byte("fixed")
		if call, ok := e.(*ast.CallExpr); ok && len(call.Args) == 1 {
			if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
				if tv, ok := info.Types[call.Args[0]]; ok && tv.Value != nil {
					return true
				}
			}
		}
		return false
	}
	// A *os.File handed on as an interface that can write, such as an
	// io.Writer, or as any, which can be turned back into a file, can be
	// written to by whoever gets it. Handed on as an io.Reader, it is only
	// read.
	asInterface := func(e ast.Expr, to types.Type) {
		if to == nil || !writable(to) || !isFile(e) || isStream(e) {
			return
		}
		found = append(found, writeSite{fset.Position(e.Pos()), "an *os.File passed on as " + to.String(), false})
	}
	// fixed holds the selectors of write calls whose bytes are fixed in the
	// code. A call is visited before its selector, so it is filled in first.
	fixed := map[*ast.SelectorExpr]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			fn, ok := info.Uses[n.Sel].(*types.Func)
			if !ok {
				return true
			}
			name := fn.FullName()
			if name == checkFunc {
				callsCheck = true
			}
			if _, ok := contentWrites[name]; ok {
				found = append(found, writeSite{fset.Position(n.Pos()), name, fixed[n]})
			}
		case *ast.CallExpr:
			if sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr); ok {
				if fn, ok := info.Uses[sel.Sel].(*types.Func); ok {
					if arg, ok := contentWrites[fn.FullName()]; ok && arg < len(n.Args) && constant(n.Args[arg]) {
						fixed[sel] = true
					}
				}
			}
			callee, ok := info.TypeOf(n.Fun).(*types.Signature)
			if !ok {
				return true
			}
			params := callee.Params()
			for i, a := range n.Args {
				var to types.Type
				switch {
				case callee.Variadic() && i >= params.Len()-1 && !n.Ellipsis.IsValid():
					if s, ok := params.At(params.Len() - 1).Type().(*types.Slice); ok {
						to = s.Elem()
					}
				case i < params.Len():
					to = params.At(i).Type()
				}
				asInterface(a, to)
			}
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, r := range n.Rhs {
					asInterface(r, info.TypeOf(n.Lhs[i]))
				}
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				for _, v := range n.Values {
					asInterface(v, info.TypeOf(n.Type))
				}
			}
		case *ast.FuncLit:
			// A function literal returns by its own signature.
			lit, calls := scanFunc(fset, info, n.Body, info.TypeOf(n).(*types.Signature))
			found = append(found, lit...)
			callsCheck = callsCheck || calls
			return false
		case *ast.ReturnStmt:
			if sig != nil && len(n.Results) == sig.Results().Len() {
				for i, r := range n.Results {
					asInterface(r, sig.Results().At(i).Type())
				}
			}
		case *ast.CompositeLit:
			t := info.TypeOf(n)
			if t == nil {
				return true
			}
			st, ok := t.Underlying().(*types.Struct)
			if !ok {
				return true
			}
			for i, el := range n.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok {
						if v, ok := info.Uses[key].(*types.Var); ok {
							asInterface(kv.Value, v.Type())
						}
					}
				} else if i < st.NumFields() {
					asInterface(el, st.Field(i).Type())
				}
			}
		}
		return true
	})
	return found, callsCheck
}

// TestCorpusThroughEveryWriter pushes each corpus entry through each
// writer. A secret never reaches a file in the project or anything the
// writer sends elsewhere, and text the check lets through is written whole.
func TestCorpusThroughEveryWriter(t *testing.T) {
	entries, err := scrubtest.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	filler, err := scrubtest.NewFiller(1)
	if err != nil {
		t.Fatal(err)
	}
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			for _, e := range entries {
				project := t.TempDir()
				for file, content := range filler.Files() {
					if err := os.WriteFile(filepath.Join(project, file), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				fields, secrets, err := filler.Fill(e, 1)
				if err != nil {
					t.Fatal(err)
				}
				var elsewhere bytes.Buffer
				write(t, project, filler.Environ(), &elsewhere, fields)
				written := elsewhere.String() + filesUnder(t, project, filler.Files())
				switch e.Expect {
				case scrubtest.Reject:
					for _, s := range secrets {
						if strings.Contains(written, s) {
							t.Errorf("%v: the secret %q was written", e, s)
						}
					}
				case scrubtest.Pass, scrubtest.Gap:
					for _, f := range fields {
						// A writer may quote the text, as slog does.
						if q := strconv.Quote(f); !strings.Contains(written, f) && !strings.Contains(written, q[1:len(q)-1]) {
							t.Errorf("%v: the field %q was not written whole; wrote:\n%s", e, f, written)
						}
					}
				}
			}
		})
	}
}

// filesUnder returns the content of every file in the project except the
// .env files the test put there.
func filesUnder(t *testing.T, project string, skip map[string]string) string {
	t.Helper()
	var b strings.Builder
	files := os.DirFS(project)
	err := fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if _, ok := skip[path]; ok {
			return nil
		}
		data, err := fs.ReadFile(files, path)
		b.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
