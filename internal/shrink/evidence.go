package shrink

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
	"golang.org/x/tools/refactor/satisfy"

	"github.com/mpyw/declscope/internal/buildtag"
	"github.com/mpyw/declscope/internal/implicitfield"
	"github.com/mpyw/declscope/internal/shrink/module"
	"github.com/mpyw/declscope/internal/shrink/reach"
)

// evidence is everything the module says about who uses what. Every map is
// keyed by keyOf, so the variants of one package agree on a declaration.
//
// Each map records one reach or doubt path: outside and extTest record uses
// from another package or external tests, satisfied records static interface
// satisfaction, exposed records exposure through an exported signature,
// escaped records interface/type escapes (read as a use), guessed records
// guessed unkeyed-literal doubt, and generated records references in generated
// files.
//
//declscope:shared // the core judges from it, and rename.go reads its sites
type evidence struct {
	// outside is every declaration a package other than its own names,
	// external tests aside: spelled, written in an unkeyed literal, or
	// linked by name.
	outside map[string]bool
	// everywhere is every declaration in outside that one of those uses
	// names in every build configuration: from a file under no build
	// constraint. A linkname counts too, since its file is not kept.
	everywhere map[string]bool
	// constrained is every file read that is behind a build constraint, by
	// its package and the paths it imports. A configuration that leaves one
	// out reads it for names only.
	constrained []evidenceConstrained
	// extTest is every declaration an external test package names.
	extTest map[string]bool
	// generated is every declaration a generated file of its own package
	// names. The rename cannot keep that file renamed.
	generated map[string]bool
	// example is every declaration an example function of its own package
	// names by its own name: ExampleF, ExampleT_M. go vet checks that the
	// name resolves, and the rename cannot rename a function's name.
	example map[string]bool
	// skipped is every declaration that only a file under a directory ./...
	// skips links by name, by //go:linkname or from assembly. As with an
	// external test, that is no use, but the rename would break the file.
	skipped map[string]bool
	// satisfied is every method a static interface satisfaction needs.
	satisfied map[string]bool
	// paired is every field a struct conversion or an identical unnamed
	// struct type pairs by name with a field somewhere else.
	paired map[string]bool
	// escaped is every type a value that reflection may inspect reaches.
	escaped map[string]bool
	// guessed is every field an unkeyed literal or a struct conversion may
	// write, through a type parameter whose type set could not be computed.
	guessed map[string]bool
	// exposed is every method and field another module can reach through a
	// value that the exported API of an importable package hands out.
	exposed map[string]bool
	// sites is every identifier naming a declaration inside its own
	// package, which is everything a rename rewrites.
	sites map[string][]evidenceSite

	// inModule is every import path the module loads, external test
	// packages included. Only a declaration there can be judged.
	//
	//declscope:private // only the collection reads it
	inModule map[string]bool
	// keys caches keyOf per object, since record sees one object at every
	// use of it.
	//
	//declscope:private // only record reads it
	keys map[types.Object]string
	// typeSets is the type set of every type parameter a literal or a
	// conversion goes through, computed once per run.
	//
	//declscope:private // only structsOf reads it
	typeSets implicitfield.Sets
}

// evidenceSite is one identifier naming a declaration, in the package
// variant whose scopes it resolves in.
//
//declscope:shared // rename.go rewrites and checks each one
type evidenceSite struct {
	pkg   *packages.Package
	ident *ast.Ident
}

// collectEvidence gathers the evidence over every package of the module.
//
//declscope:shared // the core collects it once per run
func collectEvidence(m *module.Module) (ev *evidence, err error) {
	ev = &evidence{
		outside: map[string]bool{}, everywhere: map[string]bool{}, extTest: map[string]bool{}, generated: map[string]bool{}, example: map[string]bool{}, skipped: map[string]bool{},
		satisfied: map[string]bool{}, paired: map[string]bool{}, escaped: map[string]bool{}, guessed: map[string]bool{},
		exposed: map[string]bool{}, sites: map[string][]evidenceSite{},
		inModule: map[string]bool{}, keys: map[types.Object]string{},
	}
	for _, p := range m.Pkgs {
		ev.inModule[p.Types.Path()] = true
	}
	// One variant per import path: the widest holds every file the others
	// do, parsed once and shared, so reading the others would find the same
	// references, satisfactions and conversions again.
	var roots []types.Type
	for _, p := range m.Widest() {
		ev.examples(m, p)
	}
	// A nested module's packages are read the same way. Examples aside: they
	// name its own declarations, not these.
	read := m.Widest()
	for _, imp := range m.Importers {
		read = append(read, imp.Pkgs...)
	}
	for _, p := range read {
		ev.references(m, p)
		roots = append(roots, ev.instances(m, p)...)
		if err := ev.satisfactions(m, p); err != nil {
			return nil, err
		}
	}
	// What compares types runs within one nested module's load, since that
	// is where its types and the ones it imports are the same objects.
	for _, imp := range m.Importers {
		roots = append(roots, reach.Conversions(imp.Pkgs)...)
		roots = append(roots, reach.Tagged(imp.Pkgs)...)
		ev.unnamedStructs(m, slices.Concat(imp.Pkgs, imp.Imported))
	}
	if err := ev.linknames(m); err != nil {
		return nil, err
	}
	ev.unnamedStructs(m, m.Widest())
	// What escapes into an interface: every conversion SSA sees, every type
	// argument of a generic whose body it cannot see, and every struct type a
	// tag declares reflection reads.
	roots = append(roots, reach.Conversions(m.Widest())...)
	roots = append(roots, reach.Tagged(m.Widest())...)
	reach.Reflect(roots, func(obj types.Object) { ev.escaped[keyOf(m.Fset, obj)] = true })
	ev.exposure(m)
	return ev, nil
}

// evidenceConstrained is one file behind a build constraint.
//
//declscope:shared // shrink.go asks it whether a file reaches a candidate
type evidenceConstrained struct {
	pkg     string
	imports []string
}

// evidenceClass says where a reference stands relative to the package that
// declares what it names.
type evidenceClass int

const (
	evidenceSame evidenceClass = iota
	evidenceExtTest
	evidenceOutside
)

// evidenceClassOf returns where a reference in p stands relative to the
// package at declPath.
func evidenceClassOf(p *packages.Package, declPath string) evidenceClass {
	switch {
	case p.PkgPath == declPath:
		return evidenceSame
	case p.ForTest == declPath && p.PkgPath == declPath+"_test":
		return evidenceExtTest
	}
	return evidenceOutside
}

// record files one identifier naming obj under the reach path its place
// gives it. Every reader looks up the key of a declaration in the module's
// own syntax, so nothing is recorded for one outside the module: the
// standard library and dependencies are most of what code names. Inside
// the module every object has a position, so its key is never empty.
func (ev *evidence) record(m *module.Module, p *packages.Package, obj types.Object, id *ast.Ident, gen, free bool) {
	if obj == nil || obj.Pkg() == nil || !ev.inModule[obj.Pkg().Path()] {
		return
	}
	key, ok := ev.keys[obj]
	if !ok {
		key = keyOf(m.Fset, obj)
		ev.keys[obj] = key
	}
	switch evidenceClassOf(p, obj.Pkg().Path()) {
	case evidenceSame:
		ev.sites[key] = append(ev.sites[key], evidenceSite{pkg: p, ident: id})
		if gen {
			ev.generated[key] = true
		}
	case evidenceExtTest:
		ev.extTest[key] = true
	case evidenceOutside:
		ev.outside[key] = true
		if free {
			ev.everywhere[key] = true
		}
	}
}

// references records every identifier of one package variant, and
// every unkeyed literal and struct conversion in it.
func (ev *evidence) references(m *module.Module, p *packages.Package) {
	info := p.TypesInfo
	for _, file := range p.Syntax {
		gen := ast.IsGenerated(file)
		// A file no configuration leaves out holds its uses in every one.
		free := !buildtag.Constrained(m.Fset.File(file.Pos()).Name(), file)
		if !free {
			f := evidenceConstrained{pkg: p.PkgPath}
			for _, imp := range file.Imports {
				if path, err := strconv.Unquote(imp.Path.Value); err == nil {
					f.imports = append(f.imports, path)
				}
			}
			ev.constrained = append(ev.constrained, f)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				// An embedded field's identifier is a definition of the field
				// and a use of the type at once, so both maps are read.
				if obj := info.Defs[n]; obj != nil {
					ev.record(m, p, origin(obj), n, gen, free)
				}
				if obj := info.Uses[n]; obj != nil {
					obj = origin(obj)
					ev.record(m, p, obj, n, gen, free)
					// s.T selects an embedded field by the type's name.
					if _, isDef := info.Defs[n]; !isDef {
						if tn := embeddedTypeName(obj); tn != nil {
							ev.record(m, p, tn, n, gen, free)
						}
					}
				}
			case *ast.CompositeLit:
				ev.unkeyed(m, p, n, free)
			case *ast.CallExpr:
				ev.conversion(m, p, n)
			}
			return true
		})
	}
}

// examples records what the example functions of a test file name.
// ExampleF names F, ExampleT names T, and ExampleT_M names T's method or
// field M, each with an optional _suffix starting with a lower-case letter.
// An example in the package itself stops the rename; one in the external
// test package is a use by external tests, like any other reference there.
func (ev *evidence) examples(m *module.Module, p *packages.Package) {
	// go vet resolves an external test's example against the package under
	// test, whether or not the file imports it. Every variant of that package
	// keys its declarations alike, so any of them answers.
	subject := p.Types
	if p.ForTest != "" && p.PkgPath != p.ForTest {
		variants := m.Variants(p.ForTest)
		if len(variants) == 0 {
			return
		}
		subject = variants[0].Types
	}
	for _, file := range p.Syntax {
		if !strings.HasSuffix(m.Fset.File(file.Pos()).Name(), "_test.go") {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			rest, ok := strings.CutPrefix(fn.Name.Name, "Example")
			if !ok || rest == "" {
				continue
			}
			parts := strings.Split(rest, "_")
			obj := subject.Scope().Lookup(parts[0])
			if obj == nil {
				continue
			}
			named := []types.Object{obj}
			if len(parts) > 1 && ast.IsExported(parts[1]) {
				if found, _, _ := types.LookupFieldOrMethod(obj.Type(), true, subject, parts[1]); found != nil {
					named = append(named, origin(found))
				}
			}
			for _, o := range named {
				if subject == p.Types {
					ev.example[keyOf(m.Fset, o)] = true
				} else {
					ev.extTest[keyOf(m.Fset, o)] = true
				}
			}
		}
	}
}

// unkeyed records the fields an unkeyed composite literal writes by
// position. Another package can write one only while every field is
// exported, so the literal is a use of each.
func (ev *evidence) unkeyed(m *module.Module, p *packages.Package, lit *ast.CompositeLit, free bool) {
	if len(lit.Elts) == 0 {
		return
	}
	if _, keyed := lit.Elts[0].(*ast.KeyValueExpr); keyed {
		return
	}
	structs, exact := ev.structsOf(p.TypesInfo.TypeOf(lit), true)
	for _, s := range structs {
		if s.owner == nil || s.owner.Pkg() == nil {
			continue
		}
		class := evidenceClassOf(p, s.owner.Pkg().Path())
		if class == evidenceSame {
			continue
		}
		uses := []map[string]bool{ev.outside}
		switch {
		case !exact:
			// The type set was guessed, and holds more than the literal may
			// write: a possible use, which keeps the report and withholds
			// the fix.
			uses = []map[string]bool{ev.guessed}
		case class == evidenceExtTest:
			uses = []map[string]bool{ev.extTest}
		case free:
			uses = append(uses, ev.everywhere)
		}
		for i := range min(len(lit.Elts), s.st.NumFields()) {
			for _, u := range uses {
				u[keyOf(m.Fset, s.st.Field(i))] = true
				// An embedded field is named by its type, and a literal
				// writing it by position would write an unexported field
				// once the type is fixed.
				if tn := embeddedTypeName(s.st.Field(i)); tn != nil {
					u[keyOf(m.Fset, tn)] = true
				}
			}
		}
	}
}

// conversion records the fields a struct conversion pairs. The two
// struct types must name their fields alike, so renaming one side breaks it
// wherever it is written.
func (ev *evidence) conversion(m *module.Module, p *packages.Package, call *ast.CallExpr) {
	tv, ok := p.TypesInfo.Types[call.Fun]
	if !ok || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	to, toExact := ev.structsOf(tv.Type, false)
	from, fromExact := ev.structsOf(p.TypesInfo.TypeOf(call.Args[0]), false)
	// A struct converted to itself pairs nothing.
	if len(to) == 0 || len(from) == 0 || len(to) == 1 && len(from) == 1 && to[0].st == from[0].st {
		return
	}
	pairs := ev.paired
	if !toExact || !fromExact {
		pairs = ev.guessed
	}
	for _, s := range slices.Concat(to, from) {
		for i := range s.st.NumFields() {
			pairs[keyOf(m.Fset, s.st.Field(i))] = true
		}
	}
}

// evidenceStruct is a declared struct type, and the type name declaring it.
type evidenceStruct struct {
	st    *types.Struct
	owner *types.TypeName
}

// structsOf returns the declared struct types an unkeyed literal of type t
// writes, or a conversion to or from t pairs, through a pointer in any of its
// forms, the type set of a type parameter, and an instantiation
// (implicitfield.Sets), and whether that is exact.
func (ev *evidence) structsOf(t types.Type, literal bool) ([]evidenceStruct, bool) {
	if t == nil {
		return nil, true
	}
	read := ev.typeSets.Conversion
	if literal {
		read = ev.typeSets.Literal
	}
	holders, exact := read(t)
	var out []evidenceStruct
	for _, h := range holders {
		switch h := types.Unalias(h).(type) {
		case *types.Named:
			st, _ := h.Origin().Underlying().(*types.Struct)
			out = append(out, evidenceStruct{st, h.Origin().Obj()})
		case *types.Struct:
			out = append(out, evidenceStruct{h, nil})
		}
	}
	return out, exact
}

// unnamedStructs pairs the fields of every named struct type whose
// struct is identical to an unnamed struct type written somewhere: a value
// of one is assignable to the other only while the field names agree.
//
// An unnamed struct is looked for inside every type an expression has, not
// only at the top. One in a parameter of a dependency's function, loaded
// from export data, appears only inside the type of the expression naming
// that function. Identical ones are kept once, so a table-driven test
// writing the same struct in every row costs one comparison.
func (ev *evidence) unnamedStructs(m *module.Module, pkgs []*packages.Package) {
	var unnamed typeutil.Map
	var named []*types.Struct
	seenNamed := map[*types.Struct]bool{}
	// One seen map for the run: a type already walked has already put every
	// unnamed struct inside it into unnamed, so walking it again adds nothing.
	seen := map[types.Type]bool{}
	// addUnnamed adds every unnamed struct type inside t. A named type is not
	// entered: its struct is its own, and its fields are declared where it is.
	var addUnnamed func(t types.Type)
	addUnnamed = func(t types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		switch t := types.Unalias(t).(type) {
		case *types.Struct:
			if t.NumFields() > 0 {
				unnamed.Set(t, true)
			}
			for i := range t.NumFields() {
				addUnnamed(t.Field(i).Type())
			}
		case *types.Pointer:
			addUnnamed(t.Elem())
		case *types.Slice:
			addUnnamed(t.Elem())
		case *types.Array:
			addUnnamed(t.Elem())
		case *types.Chan:
			addUnnamed(t.Elem())
		case *types.Map:
			addUnnamed(t.Key())
			addUnnamed(t.Elem())
		case *types.Signature:
			addUnnamed(t.Params())
			addUnnamed(t.Results())
		case *types.Tuple:
			for i := range t.Len() {
				addUnnamed(t.At(i).Type())
			}
		}
	}
	for _, p := range pkgs {
		// The struct literal a defined type is declared with is recorded as a
		// type expression too, but it is that type's own struct, not an
		// unnamed one it could be assigned to.
		defining := map[ast.Expr]bool{}
		for _, file := range p.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				if ts, ok := n.(*ast.TypeSpec); ok && !ts.Assign.IsValid() {
					defining[ts.Type] = true
				}
				return true
			})
		}
		for expr, tv := range p.TypesInfo.Types {
			if !defining[expr] {
				addUnnamed(tv.Type)
			}
		}
		for _, obj := range p.TypesInfo.Defs {
			tn, ok := obj.(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			if st, ok := tn.Type().Underlying().(*types.Struct); ok && !seenNamed[st] {
				seenNamed[st] = true
				named = append(named, st)
			}
		}
	}
	// Only structs with the same field names in the same order can be
	// identical, so each named struct is compared with its bucket alone,
	// keyed by its field names spelled in order.
	fieldNames := func(st *types.Struct) string {
		names := make([]string, st.NumFields())
		for i := range st.NumFields() {
			names[i] = st.Field(i).Name()
		}
		return strings.Join(names, ",")
	}
	buckets := map[string][]*types.Struct{}
	unnamed.Iterate(func(t types.Type, _ any) {
		u := t.(*types.Struct)
		buckets[fieldNames(u)] = append(buckets[fieldNames(u)], u)
	})
	for _, st := range named {
		identical := func(u *types.Struct) bool { return u != st && types.IdenticalIgnoreTags(st, u) }
		if !slices.ContainsFunc(buckets[fieldNames(st)], identical) {
			continue
		}
		for i := range st.NumFields() {
			ev.paired[keyOf(m.Fset, st.Field(i))] = true
		}
	}
}

// instances records the methods a type argument supplies to a
// constraint, and returns the type arguments given to a generic declared
// outside the module. Its body is not built here, so what it does with the
// value is unknown, and the value is taken to escape.
func (ev *evidence) instances(m *module.Module, p *packages.Package) []types.Type {
	var roots []types.Type
	for id, inst := range p.TypesInfo.Instances {
		obj := p.TypesInfo.Uses[id]
		var tparams *types.TypeParamList
		switch o := obj.(type) {
		case *types.Func:
			tparams = o.Signature().TypeParams()
		case *types.TypeName:
			if named, ok := o.Type().(*types.Named); ok {
				tparams = named.Origin().TypeParams()
			}
		}
		external := obj == nil || obj.Pkg() == nil || !ev.inModule[obj.Pkg().Path()]
		for i := range inst.TypeArgs.Len() {
			targ := inst.TypeArgs.At(i)
			if external {
				roots = append(roots, targ)
			}
			if tparams == nil || i >= tparams.Len() {
				continue
			}
			if iface, ok := tparams.At(i).Constraint().Underlying().(*types.Interface); ok {
				ev.markRequired(m, iface, targ)
			}
		}
	}
	return roots
}

// satisfactions records every method a static interface satisfaction
// in the package variant needs: an assignment, an argument, a return, a
// comparison, a type assertion, anywhere the compiler checks that a type
// implements an interface.
func (ev *evidence) satisfactions(m *module.Module, p *packages.Package) (err error) {
	// satisfy requires well-typed input and may panic otherwise. The load
	// refuses a package with errors, so a panic here is a bug to report
	// rather than a finding to guess past.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("finding interface satisfactions in %s: %v", p.ID, r)
		}
	}()
	f := satisfy.Finder{Result: map[satisfy.Constraint]bool{}}
	f.Find(p.TypesInfo, p.Syntax)
	for c := range f.Result {
		if iface, ok := c.LHS.Underlying().(*types.Interface); ok {
			ev.markRequired(m, iface, c.RHS)
		}
	}
	return nil
}

// markRequired records the methods of t that iface requires.
func (ev *evidence) markRequired(m *module.Module, iface *types.Interface, t types.Type) {
	for i := range iface.NumMethods() {
		want := iface.Method(i)
		obj, _, _ := types.LookupFieldOrMethod(t, true, want.Pkg(), want.Name())
		if fn, ok := obj.(*types.Func); ok && fn != want {
			ev.satisfied[keyOf(m.Fset, origin(fn))] = true
		}
	}
}

// linknames records every declaration a //go:linkname anywhere in the
// module pulls by its import path, compiled or not, and every one an
// assembly file of the module names (evidenceAssembly). A name that only
// files under a directory ./... skips link goes to skipped instead.
func (ev *evidence) linknames(m *module.Module) error {
	// byPath holds, per path and name, whether a file outside the skipped
	// directories links it.
	byPath := map[string]map[string]bool{}
	adder := func(skipped bool) func(path, name string) {
		return func(path, name string) {
			if byPath[path] == nil {
				byPath[path] = map[string]bool{}
			}
			byPath[path][name] = byPath[path][name] || !skipped
		}
	}
	addFile := func(file *ast.File, add func(path, name string)) {
		for _, g := range file.Comments {
			for _, c := range g.List {
				d, ok := ast.ParseDirective(c.Pos(), c.Text)
				if !ok || d.Tool != "go" || d.Name != "linkname" {
					continue
				}
				fields := strings.Fields(d.Args)
				if len(fields) < 2 {
					continue
				}
				target := fields[1]
				slash := strings.LastIndex(target, "/")
				last, name, ok := strings.Cut(target[slash+1:], ".")
				if !ok {
					continue
				}
				add(target[:slash+1]+last, name)
			}
		}
	}
	for _, p := range m.Widest() {
		for _, f := range p.Syntax {
			addFile(f, adder(false))
		}
	}
	for _, imp := range m.Importers {
		for _, p := range imp.Pkgs {
			for _, f := range p.Syntax {
				addFile(f, adder(false))
			}
		}
	}
	for _, x := range m.Excluded {
		addFile(x.Syntax, adder(x.Skipped))
	}
	for _, a := range m.Assembly {
		src, err := os.ReadFile(a.Path)
		if err != nil {
			return err
		}
		evidenceAssembly(string(src), adder(a.Skipped))
	}
	for path, names := range byPath {
		for _, p := range m.Variants(path) {
			scope := p.Types.Scope()
			for name, used := range names {
				typ, member, isMember := evidenceLinknameMember(name)
				obj := scope.Lookup(typ)
				if obj == nil {
					continue
				}
				// Which file writes a linkname is not kept, so it counts as
				// a use in every configuration.
				mark := func(key string) {
					if used {
						ev.outside[key], ev.everywhere[key] = true, true
					} else {
						ev.skipped[key] = true
					}
				}
				mark(keyOf(m.Fset, obj))
				if !isMember {
					continue
				}
				// path.T.M spells T as well, so the type keeps its name too.
				if found, _, _ := types.LookupFieldOrMethod(obj.Type(), true, p.Types, member); found != nil {
					mark(keyOf(m.Fset, origin(found)))
				}
			}
		}
	}
	return nil
}

// evidenceAssemblySymbol is a symbol name in Go assembly: a package path
// with each . spelled · and each / spelled ∕, then · and the name, such as
// example·com∕m∕internal∕cpu·HasFast. A name of its own package starts with
// a bare ·, which names no other package.
var evidenceAssemblySymbol = regexp.MustCompile(`[\p{L}\p{N}_\-~·∕]+`)

// evidenceAssembly passes every package path and name an assembly source
// may name a symbol of to add, spelled as a linkname target spells them.
// The linker resolves such a symbol in any package linked into the
// program, so go/types never sees the use, and the rename would fail the
// link. The path ends at some ·, and which one is not known from the text,
// so every split is passed: only a path the module loads is looked up.
func evidenceAssembly(src string, add func(path, name string)) {
	for _, symbol := range evidenceAssemblySymbol.FindAllString(src, -1) {
		for i := range len(symbol) {
			rest, ok := strings.CutPrefix(symbol[i:], "·")
			if !ok || i == 0 || rest == "" {
				continue
			}
			path := strings.NewReplacer("·", ".", "∕", "/").Replace(symbol[:i])
			add(path, strings.ReplaceAll(rest, "·", "."))
		}
	}
}

// evidenceLinknameMember splits the part of a linkname target after the
// package path: F, T.M, or (*T).M for a method on a pointer receiver.
func evidenceLinknameMember(name string) (typ, member string, isMember bool) {
	if rest, ok := strings.CutPrefix(name, "(*"); ok {
		typ, member, isMember = strings.Cut(rest, ").")
		return typ, member, isMember
	}
	return strings.Cut(name, ".")
}

// exposure marks every method and field another module can reach, and every
// embedded type it can name as a field.
//
// The roots are the exported declarations of every package a module this run
// does not load may import: every package whose range the module cannot vouch
// for. That is a package outside internal/, and also an internal package
// whose parent lies above the module or holds a nested module that may import
// it. "No internal element in its path" is not the test: such a package can
// hand a value out to another module just the same. package main is always
// among the roots, inside internal/ or not, since -buildmode=plugin looks its
// exported symbols up.
func (ev *evidence) exposure(m *module.Module) {
	var roots []types.Type
	exported := func(p *packages.Package) {
		// An external test package is imported by nothing.
		if p.ForTest != "" && p.PkgPath != p.ForTest {
			return
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			if obj := scope.Lookup(name); obj.Exported() {
				roots = append(roots, obj.Type())
			}
		}
	}
	for _, p := range m.Widest() {
		if _, why := m.Range(p.PkgPath); why != "" || p.Name == "main" {
			exported(p)
		}
	}
	// A nested module is a module of its own, and others may import it: its
	// API may hand out a value of a type of this one. Its internal packages
	// are roots too. Only it could import them, but vouching for that would
	// take judging it, which this run does not.
	for _, imp := range m.Importers {
		for _, p := range imp.Pkgs {
			exported(p)
		}
	}
	reach.ByName(roots, nil, func(obj types.Object) bool {
		ev.exposed[keyOf(m.Fset, obj)] = true
		// An embedded field is named by its type, so another module selecting
		// it (v.Inner, or Inner: in a literal) spells the type's name.
		if tn := embeddedTypeName(obj); tn != nil {
			ev.exposed[keyOf(m.Fset, tn)] = true
		}
		return true
	}, func(*types.TypeName) {})
}
