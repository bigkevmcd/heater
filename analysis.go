package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

type function struct {
	label    string
	pkg      string
	pkgName  string
	location string
	count    int
	selected bool
	exported bool
}

type edge struct {
	from, to *function
}

type unresolvedCall struct {
	caller, location, expression string
}

type report struct {
	dir           string
	filters       []string
	scope         string
	tests         bool
	exportedOnly  bool
	functions     []*function
	edges         map[edge]int
	unresolved    []unresolvedCall
	externalCalls int
}

type analyzer struct {
	report   *report
	named    map[string]*function
	literals map[*ast.FuncLit]*function
}

func matchesPackage(pkgPath, name string, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, filter := range filters {
		if filter == pkgPath || filter == name {
			return true
		}
		if strings.HasSuffix(filter, "/...") {
			prefix := strings.TrimSuffix(filter, "/...")
			if pkgPath == prefix || strings.HasPrefix(pkgPath, prefix+"/") {
				return true
			}
		}
	}
	return false
}

func loadPackages(dir string, tests bool) ([]*packages.Package, error) {
	cfg := &packages.Config{
		Dir:   dir,
		Tests: tests,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedForTest,
		// Avoid disclosing project dependency paths to a proxy during analysis.
		Env: append(os.Environ(), "GOPROXY=off", "GOSUMDB=off"),
	}
	loaded, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load Go packages: %w", err)
	}
	if len(loaded) == 0 {
		return nil, fmt.Errorf("no Go packages found in %s", dir)
	}
	var problems []string
	for _, pkg := range loaded {
		for _, problem := range pkg.Errors {
			problems = append(problems, problem.Error())
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("cannot analyze packages:\n%s", strings.Join(problems, "\n"))
	}

	// With tests enabled, prefer the package variant containing test files.
	variants := make(map[string]*packages.Package)
	for _, pkg := range loaded {
		if strings.HasSuffix(pkg.PkgPath, ".test") {
			continue
		}
		if current := variants[pkg.PkgPath]; current == nil || pkg.ForTest != "" {
			variants[pkg.PkgPath] = pkg
		}
	}
	result := make([]*packages.Package, 0, len(variants))
	for _, pkg := range variants {
		if pkg.TypesInfo == nil || pkg.Fset == nil {
			return nil, fmt.Errorf("package %s has no type information", pkg.PkgPath)
		}
		result = append(result, pkg)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].PkgPath < result[j].PkgPath })
	return result, nil
}

func functionKey(fn *types.Func) string {
	fn = fn.Origin()
	if fn.Pkg() == nil {
		return ""
	}
	receiver := ""
	if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
		t := types.Unalias(sig.Recv().Type())
		if ptr, ok := t.(*types.Pointer); ok {
			t = types.Unalias(ptr.Elem())
		}
		if named, ok := t.(*types.Named); ok {
			receiver = named.Origin().Obj().Name() + "."
		}
	}
	return fn.Pkg().Path() + "." + receiver + fn.Name()
}

func functionLabel(fn *types.Func) string {
	fn = fn.Origin()
	sig := fn.Type().(*types.Signature)
	if sig.Recv() == nil {
		return fn.Pkg().Path() + "." + fn.Name()
	}
	recv := types.TypeString(sig.Recv().Type(), func(pkg *types.Package) string {
		if pkg.Path() == fn.Pkg().Path() {
			return ""
		}
		return pkg.Path()
	})
	return fn.Pkg().Path() + ".(" + recv + ")." + fn.Name()
}

func relativePosition(dir string, fset *token.FileSet, pos token.Pos) string {
	position := fset.PositionFor(pos, false)
	name := position.Filename
	if rel, err := filepath.Rel(dir, name); err == nil {
		name = rel
	}
	return fmt.Sprintf("%s:%d:%d", filepath.ToSlash(name), position.Line, position.Column)
}

func analyze(dir string, filters []string, scope string, tests bool) (*report, error) {
	pkgs, err := loadPackages(dir, tests)
	if err != nil {
		return nil, err
	}
	r := &report{dir: dir, filters: filters, scope: scope, tests: tests, edges: make(map[edge]int)}
	a := &analyzer{report: r, named: make(map[string]*function), literals: make(map[*ast.FuncLit]*function)}
	matched := false
	for _, pkg := range pkgs {
		selected := matchesPackage(pkg.PkgPath, pkg.Name, filters)
		matched = matched || selected
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				obj, ok := pkg.TypesInfo.Defs[fd.Name].(*types.Func)
				if !ok {
					return nil, fmt.Errorf("missing type information for %s", relativePosition(dir, pkg.Fset, fd.Pos()))
				}
				location := relativePosition(dir, pkg.Fset, fd.Pos())
				label := functionLabel(obj)
				if fd.Name.Name == "init" && fd.Recv == nil {
					label += "@" + location
				}
				f := &function{label: label, pkg: pkg.PkgPath, pkgName: pkg.Name, location: location, selected: selected, exported: obj.Exported()}
				r.functions = append(r.functions, f)
				if fd.Name.Name != "init" || fd.Recv != nil {
					key := functionKey(obj)
					if _, exists := a.named[key]; exists {
						return nil, fmt.Errorf("duplicate function identity %s", key)
					}
					a.named[key] = f
				}
			}
		}
	}
	if !matched {
		return nil, fmt.Errorf("package filter matched no packages: %s", strings.Join(filters, ", "))
	}
	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				switch decl := decl.(type) {
				case *ast.FuncDecl:
					if decl.Body == nil {
						continue
					}
					location := relativePosition(dir, pkg.Fset, decl.Pos())
					var owner *function
					if decl.Name.Name == "init" && decl.Recv == nil {
						for _, f := range r.functions {
							if f.pkg == pkg.PkgPath && f.location == location {
								owner = f
								break
							}
						}
					} else {
						owner = a.named[functionKey(pkg.TypesInfo.Defs[decl.Name].(*types.Func))]
					}
					a.scan(pkg, owner, decl.Body)
				case *ast.GenDecl:
					if decl.Tok != token.VAR {
						continue
					}
					for _, spec := range decl.Specs {
						value := spec.(*ast.ValueSpec)
						if len(value.Values) == 0 {
							continue
						}
						owner := a.packageInitializer(pkg)
						for _, expr := range value.Values {
							a.scan(pkg, owner, expr)
						}
					}
				}
			}
		}
	}
	sort.Slice(r.functions, func(i, j int) bool {
		if r.functions[i].label != r.functions[j].label {
			return r.functions[i].label < r.functions[j].label
		}
		return r.functions[i].location < r.functions[j].location
	})
	sort.Slice(r.unresolved, func(i, j int) bool {
		if r.unresolved[i].location != r.unresolved[j].location {
			return r.unresolved[i].location < r.unresolved[j].location
		}
		return r.unresolved[i].caller < r.unresolved[j].caller
	})
	return r, nil
}

func (a *analyzer) packageInitializer(pkg *packages.Package) *function {
	label := pkg.PkgPath + ".<package-init>"
	for _, f := range a.report.functions {
		if f.label == label {
			return f
		}
	}
	f := &function{label: label, pkg: pkg.PkgPath, pkgName: pkg.Name, location: "package-level initializers", selected: matchesPackage(pkg.PkgPath, pkg.Name, a.report.filters)}
	a.report.functions = append(a.report.functions, f)
	return f
}

func (a *analyzer) literal(pkg *packages.Package, lit *ast.FuncLit) *function {
	if f := a.literals[lit]; f != nil {
		return f
	}
	location := relativePosition(a.report.dir, pkg.Fset, lit.Pos())
	f := &function{label: pkg.PkgPath + ".<func@" + location + ">", pkg: pkg.PkgPath, pkgName: pkg.Name, location: location, selected: matchesPackage(pkg.PkgPath, pkg.Name, a.report.filters)}
	a.literals[lit] = f
	a.report.functions = append(a.report.functions, f)
	return f
}

func unwrapCall(expr ast.Expr) ast.Expr {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		default:
			return expr
		}
	}
}

func (a *analyzer) scan(pkg *packages.Package, owner *function, node ast.Node) {
	ast.Inspect(node, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncLit:
			a.scan(pkg, a.literal(pkg, n), n.Body)
			return false
		case *ast.CallExpr:
			a.call(pkg, owner, n)
		}
		return true
	})
}

func (a *analyzer) call(pkg *packages.Package, owner *function, call *ast.CallExpr) {
	if a.report.scope == "selected" && !owner.selected {
		return
	}
	if tv, ok := pkg.TypesInfo.Types[call.Fun]; ok && tv.IsType() {
		return
	}
	expr := unwrapCall(call.Fun)
	var obj types.Object
	switch expr := expr.(type) {
	case *ast.FuncLit:
		a.addCall(owner, a.literal(pkg, expr))
		return
	case *ast.Ident:
		obj = pkg.TypesInfo.Uses[expr]
	case *ast.SelectorExpr:
		if selection := pkg.TypesInfo.Selections[expr]; selection != nil {
			if method, ok := selection.Obj().(*types.Func); ok {
				signature := method.Type().(*types.Signature)
				if signature.Recv() != nil {
					if _, dynamic := signature.Recv().Type().Underlying().(*types.Interface); dynamic {
						a.addUnresolved(pkg, owner, call)
						return
					}
				}
			}
			obj = selection.Obj()
		} else {
			obj = pkg.TypesInfo.Uses[expr.Sel]
		}
	}
	if _, ok := obj.(*types.Builtin); ok {
		return
	}
	if fn, ok := obj.(*types.Func); ok {
		if target := a.named[functionKey(fn)]; target != nil {
			a.addCall(owner, target)
		} else {
			a.report.externalCalls++
		}
		return
	}
	a.addUnresolved(pkg, owner, call)
}

func (a *analyzer) addCall(caller, target *function) {
	if target.selected {
		target.count++
	}
	if caller.selected && target.selected {
		a.report.edges[edge{caller, target}]++
	}
}

func (a *analyzer) addUnresolved(pkg *packages.Package, owner *function, call *ast.CallExpr) {
	var expression bytes.Buffer
	if err := format.Node(&expression, pkg.Fset, call.Fun); err != nil {
		expression.WriteString("<unprintable call>")
	}
	a.report.unresolved = append(a.report.unresolved, unresolvedCall{
		caller: owner.label, location: relativePosition(a.report.dir, pkg.Fset, call.Pos()), expression: expression.String(),
	})
}
