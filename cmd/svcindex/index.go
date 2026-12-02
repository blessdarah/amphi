package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"
)

const (
	module   = "unisys"
	startTag = "// Service index: who calls each method from outside the package."
	endTag   = "// End of service index."
)

// serviceTypes are the types whose exported methods are indexed.
var serviceTypes = map[string]bool{"Service": true, "Admin": true, "Directory": true}

// modulePrefixes are the packages that hold modules (services live there).
var modulePrefixes = []string{module + "/internal/foundation/", module + "/internal/finance/", module + "/internal/lifecycle/", module + "/internal/comms/", module + "/internal/operations/"}

type method struct {
	key, name, file string
	pos             token.Pos
	callers         map[string]bool
}

type index struct {
	fset    *token.FileSet
	pkgs    []*packages.Package
	methods map[string]*method // key: pkgpath.Type.Method
	routes  map[string]*webPkg // web package path → its call graph and routes
	ops     map[string]string  // operation id → "POST /v1/…", from api/openapi.yaml
	root    string             // the module's directory
}

// Generate computes every service file's index; write saves the changed files. It returns the
// files whose index changed (or would change).
func Generate(root string, write bool) ([]string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
			packages.NeedTypesInfo | packages.NeedImports,
		Dir: abs,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, err
	}
	for _, p := range pkgs {
		if len(p.Errors) > 0 {
			return nil, fmt.Errorf("%s: %v", p.PkgPath, p.Errors[0])
		}
	}
	ops, err := operations(filepath.Join(abs, "api", "openapi.yaml"))
	if err != nil {
		return nil, err
	}
	ix := &index{fset: pkgs[0].Fset, pkgs: pkgs, methods: map[string]*method{}, routes: map[string]*webPkg{}, ops: ops, root: abs}
	ix.collectMethods()
	for _, p := range pkgs {
		if strings.HasPrefix(p.PkgPath, module+"/web") {
			ix.routes[p.PkgPath] = newWebPkg(p)
		}
	}
	for _, p := range pkgs {
		ix.collectUses(p)
		ix.collectPorts(p)
	}
	return ix.writeFiles(write)
}

func isModule(path string) bool {
	for _, pre := range modulePrefixes {
		if strings.HasPrefix(path, pre) {
			return true
		}
	}
	return false
}

func key(fn *types.Func) (string, bool) {
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Recv() == nil || fn.Pkg() == nil {
		return "", false
	}
	t := sig.Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	if !ok {
		return "", false
	}
	return fn.Pkg().Path() + "." + n.Obj().Name() + "." + fn.Name(), true
}

func (ix *index) collectMethods() {
	for _, p := range ix.pkgs {
		if !isModule(p.PkgPath) {
			continue
		}
		for _, name := range p.Types.Scope().Names() {
			tn, ok := p.Types.Scope().Lookup(name).(*types.TypeName)
			if !ok || !serviceTypes[name] {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			for i := 0; i < named.NumMethods(); i++ {
				fn := named.Method(i)
				if !fn.Exported() {
					continue
				}
				k, _ := key(fn)
				ix.methods[k] = &method{key: k, name: fn.Name(), pos: fn.Pos(),
					file: ix.fset.Position(fn.Pos()).Filename, callers: map[string]bool{}}
			}
		}
	}
}

// collectUses records every reference to a service method from another package.
func (ix *index) collectUses(p *packages.Package) {
	for id, obj := range p.TypesInfo.Uses {
		fn, ok := obj.(*types.Func)
		if !ok {
			continue
		}
		k, ok := key(fn)
		if !ok {
			continue
		}
		m := ix.methods[k]
		if m == nil || fn.Pkg().Path() == p.PkgPath {
			continue
		}
		file := fileOf(p, id.Pos())
		if file == nil {
			continue
		}
		path, _ := astutil.PathEnclosingInterval(file, id.Pos(), id.End())
		for _, label := range ix.label(p, path) {
			m.callers[label] = true
		}
	}
}

// collectPorts: a service passed as a whole where another module expects an interface (a port)
// is called through it — every method of the interface counts.
func (ix *index) collectPorts(p *packages.Package) {
	for _, f := range p.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			kid, ok := kv.Key.(*ast.Ident)
			if !ok {
				return true
			}
			field, ok := p.TypesInfo.Uses[kid].(*types.Var)
			if !ok || !field.IsField() {
				return true
			}
			iface, ok := field.Type().Underlying().(*types.Interface)
			if !ok {
				return true
			}
			tv, ok := p.TypesInfo.Types[kv.Value]
			if !ok {
				return true
			}
			ms := types.NewMethodSet(tv.Type)
			port := portName(field.Type())
			for i := 0; i < iface.NumMethods(); i++ {
				sel := ms.Lookup(iface.Method(i).Pkg(), iface.Method(i).Name())
				if sel == nil {
					continue
				}
				fn, _ := sel.Obj().(*types.Func)
				if fn == nil {
					continue
				}
				if k, ok := key(fn); ok && ix.methods[k] != nil {
					ix.methods[k].callers["port "+port] = true
				}
			}
			return true
		})
	}
}

func portName(t types.Type) string {
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
		return n.Obj().Pkg().Name() + "." + n.Obj().Name()
	}
	return t.String()
}

// label says who a use is: an API operation, web routes, an adapter, or another module.
func (ix *index) label(p *packages.Package, path []ast.Node) []string {
	switch {
	case strings.HasSuffix(p.PkgPath, "http") && strings.Contains(p.PkgPath, "/internal/server/"):
		return []string{"API " + ix.apiOperation(path)}
	case p.PkgPath == module+"/internal/server":
		if fd := enclosingFunc(path); fd != nil && fd.Recv != nil {
			return []string{"adapter " + recvName(fd)}
		}
		return []string{"server"}
	case ix.routes[p.PkgPath] != nil:
		fd := enclosingFunc(path)
		if fd == nil {
			return []string{"web " + p.Name}
		}
		routes := ix.routes[p.PkgPath].reaching(funcKey(fd))
		if len(routes) == 0 {
			return []string{"web " + p.Name + " (" + fd.Name.Name + ")"}
		}
		out := make([]string, 0, len(routes))
		for _, r := range routes {
			out = append(out, "web "+r)
		}
		return out
	case isModule(p.PkgPath):
		return []string{"module " + p.Name}
	}
	return []string{p.PkgPath[len(module)+1:]}
}

// apiOperation finds the operation a use belongs to: the huma.Operation literal of the
// huma.Register call around it (through any wrapper), or, inside a helper that registers
// several, the operation id it was given. Ids resolve to "POST /v1/…" through the spec.
func (ix *index) apiOperation(path []ast.Node) string {
	for _, n := range path {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			continue
		}
		if isSel(call.Fun, "huma", "Register") && len(call.Args) >= 2 {
			if id := operationID(call.Args[1]); id != "" {
				return ix.route(id)
			}
		}
		if len(call.Args) > 0 {
			if s, ok := stringLit(call.Args[0]); ok && ix.ops[s] != "" {
				return ix.route(s)
			}
		}
	}
	if fd := enclosingFunc(path); fd != nil {
		return "(" + fd.Name.Name + ")"
	}
	return "(?)"
}

func (ix *index) route(id string) string {
	if r := ix.ops[id]; r != "" {
		return r
	}
	return "op " + id
}

// operationID finds OperationID in the huma.Operation literal inside e.
func operationID(e ast.Expr) string {
	id := ""
	ast.Inspect(e, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok || id != "" {
			return id == ""
		}
		if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "OperationID" {
			id, _ = stringLit(kv.Value)
		}
		return true
	})
	return id
}

// operations reads operation ids and their method and path from the OpenAPI spec.
func operations(spec string) (map[string]string, error) {
	b, err := os.ReadFile(spec)
	if err != nil {
		return nil, err
	}
	out, route, method := map[string]string{}, "", ""
	for _, l := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(l, "  /") && strings.HasSuffix(l, ":"):
			route = strings.TrimSuffix(strings.TrimSpace(l), ":")
		case strings.HasPrefix(l, "    ") && !strings.HasPrefix(l, "     ") && strings.HasSuffix(l, ":"):
			method = strings.ToUpper(strings.TrimSuffix(strings.TrimSpace(l), ":"))
		case strings.HasPrefix(l, "      operationId: "):
			out[strings.TrimSpace(strings.TrimPrefix(l, "      operationId: "))] = method + " " + route
		}
	}
	return out, nil
}

// ---------- web: which routes reach a function ----------

type webPkg struct {
	callers map[string]map[string]bool // function → functions that reference it
	routes  map[string][]string        // function → route patterns registered with it
}

func newWebPkg(p *packages.Package) *webPkg {
	w := &webPkg{callers: map[string]map[string]bool{}, routes: map[string][]string{}}
	for _, f := range p.Syntax {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			from := funcKey(fd)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					if isMethodCall(x.Fun, "HandleFunc") && len(x.Args) == 2 {
						pattern := render(x.Args[0])
						for _, h := range localFuncs(p, x.Args[1]) {
							w.routes[h] = append(w.routes[h], pattern)
						}
					}
				case *ast.Ident:
					if fn, ok := p.TypesInfo.Uses[x].(*types.Func); ok && fn.Pkg() == p.Types {
						to := objKey(fn)
						if w.callers[to] == nil {
							w.callers[to] = map[string]bool{}
						}
						w.callers[to][from] = true
					}
				}
				return true
			})
		}
	}
	return w
}

// reaching lists the routes whose handler is fn or calls it, directly or not.
func (w *webPkg) reaching(fn string) []string {
	seen, queue, out := map[string]bool{fn: true}, []string{fn}, map[string]bool{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, r := range w.routes[cur] {
			out[r] = true
		}
		for c := range w.callers[cur] {
			if !seen[c] {
				seen[c] = true
				queue = append(queue, c)
			}
		}
	}
	list := make([]string, 0, len(out))
	for r := range out {
		list = append(list, r)
	}
	sort.Strings(list)
	return list
}

func localFuncs(p *packages.Package, e ast.Expr) []string {
	var out []string
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if fn, ok := p.TypesInfo.Uses[id].(*types.Func); ok && fn.Pkg() == p.Types {
				out = append(out, objKey(fn))
			}
		}
		return true
	})
	return out
}

func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv != nil {
		return recvName(fd) + "." + fd.Name.Name
	}
	return fd.Name.Name
}

func objKey(fn *types.Func) string {
	if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
		t := sig.Recv().Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			return n.Obj().Name() + "." + fn.Name()
		}
	}
	return fn.Name()
}

// ---------- writing ----------

func (ix *index) writeFiles(write bool) ([]string, error) {
	byFile := map[string][]*method{}
	for _, m := range ix.methods {
		byFile[m.file] = append(byFile[m.file], m)
	}
	// A file that no longer declares an indexed method loses its block.
	for _, p := range ix.pkgs {
		if !isModule(p.PkgPath) {
			continue
		}
		for _, f := range p.GoFiles {
			if _, ok := byFile[f]; ok {
				continue
			}
			if b, err := os.ReadFile(f); err == nil && bytes.Contains(b, []byte(startTag)) {
				byFile[f] = nil
			}
		}
	}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)
	var stale []string
	for _, f := range files {
		ms := byFile[f]
		sort.Slice(ms, func(i, j int) bool { return ms[i].pos < ms[j].pos })
		src, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		blk := ""
		if len(ms) > 0 {
			blk = block(ms)
		}
		out, err := withIndex(src, blk)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if bytes.Equal(out, src) {
			continue
		}
		rel, _ := filepath.Rel(ix.root, f)
		stale = append(stale, rel)
		if write {
			if err := os.WriteFile(f, out, 0o644); err != nil {
				return nil, err
			}
		}
	}
	return stale, nil
}

func block(ms []*method) string {
	width := 0
	for _, m := range ms {
		width = max(width, len(m.name))
	}
	var b strings.Builder
	b.WriteString(startTag + "\n")
	b.WriteString("// Generated by `make gen-index`; don't edit by hand. API: the operation; web: the routes\n")
	b.WriteString("// that reach it; adapter or port: another module (internal/server); —: only used inside\n")
	b.WriteString("// this package, or not yet.\n//\n")
	for _, m := range ms {
		labels := make([]string, 0, len(m.callers))
		for l := range m.callers {
			labels = append(labels, l)
		}
		sort.Strings(labels)
		if len(labels) == 0 {
			labels = []string{"—"}
		}
		for i, line := range wrap(labels, 90) {
			if i == 0 {
				fmt.Fprintf(&b, "//\t%-*s  %s\n", width, m.name, line)
			} else {
				fmt.Fprintf(&b, "//\t%-*s    %s\n", width, "", line)
			}
		}
	}
	b.WriteString("//\n" + endTag + "\n")
	return b.String()
}

// wrap joins labels with " · ", starting a new line before one would pass width.
func wrap(labels []string, width int) []string {
	var lines []string
	cur := ""
	for _, l := range labels {
		switch {
		case cur == "":
			cur = l
		case len(cur)+3+len(l) > width:
			lines = append(lines, cur+" ·")
			cur = l
		default:
			cur += " · " + l
		}
	}
	return append(lines, cur)
}

// withIndex puts the block under the imports, replacing an earlier one.
func withIndex(src []byte, blk string) ([]byte, error) {
	s := string(src)
	if i := strings.Index(s, startTag); i >= 0 {
		j := strings.Index(s[i:], endTag)
		if j < 0 {
			return nil, fmt.Errorf("index without %q", endTag)
		}
		end := i + j + len(endTag) + 1
		if blk == "" { // drop the block and the blank line before it
			return []byte(strings.TrimRight(s[:i], "\n") + "\n" + s[end:]), nil
		}
		return []byte(s[:i] + blk + s[end:]), nil
	}
	if blk == "" {
		return src, nil
	}
	at, err := afterImports(s)
	if err != nil {
		return nil, err
	}
	return []byte(s[:at] + "\n" + blk + s[at:]), nil
}

// afterImports is the offset just after the import declaration's line (or the package clause).
func afterImports(s string) (int, error) {
	lines := strings.SplitAfter(s, "\n")
	off, inImport, last := 0, false, -1
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "package "):
			last = off + len(l)
		case t == "import (":
			inImport = true
		case inImport && t == ")":
			inImport = false
			last = off + len(l)
		case strings.HasPrefix(t, "import \""):
			last = off + len(l)
		}
		off += len(l)
	}
	if last < 0 {
		return 0, fmt.Errorf("no package clause")
	}
	return last, nil
}

// ---------- AST helpers ----------

func fileOf(p *packages.Package, pos token.Pos) *ast.File {
	for _, f := range p.Syntax {
		if f.Pos() <= pos && pos <= f.End() {
			return f
		}
	}
	return nil
}

func enclosingFunc(path []ast.Node) *ast.FuncDecl {
	for _, n := range path {
		if fd, ok := n.(*ast.FuncDecl); ok {
			return fd
		}
	}
	return nil
}

func recvName(fd *ast.FuncDecl) string {
	t := fd.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return "?"
}

func isSel(e ast.Expr, pkg, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func isMethodCall(e ast.Expr, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	return ok && s.Sel.Name == name
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// render turns a route expression into text: literals as they are, anything else as {name}.
func render(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		s, _ := stringLit(x)
		return s
	case *ast.BinaryExpr:
		return render(x.X) + render(x.Y)
	case *ast.Ident:
		return "{" + x.Name + "}"
	case *ast.SelectorExpr:
		return "{" + x.Sel.Name + "}"
	case *ast.ParenExpr:
		return render(x.X)
	}
	return "{…}"
}
