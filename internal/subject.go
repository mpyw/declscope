// subject.go is the subject the stages share: the file and declaration
// model, the index built over it, and the problem sink. collect.go fills
// the index, every later stage reads it, and each stage appends what it
// finds to the one problem list, so the model is deliberately
// package-wide; what states its own scope below is the exception. The
// file joins the core namespace so the model keeps its bare names: in a
// named namespace every type here would need that namespace's prefix,
// and a collectTarget would spell the builder's name into the model that
// every other file reads.
//
//declscope:core
//declscope:shared

package internal

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/implicitfield"
	"github.com/mpyw/declscope/internal/namespace"
	"github.com/mpyw/declscope/internal/scope"
)

// fileInfo is a source file together with the namespace it belongs to.
type fileInfo struct {
	file *ast.File
	path string
	ns   string

	// binder finds the comment groups each declaration takes its directives
	// from, the rule declscope shrink shares.
	binder *directive.Binder

	// ignores stands the whole file outside a naming rule. They apply on top
	// of whatever each declaration says for itself. Whether each one silenced
	// anything is accounted for in collection.ignores.
	ignores []directive.Ignore

	// scope is the file-level scope directive, if any. It is a default for what
	// the file declares, not a blanket: any declaration may still state its own,
	// and a field takes its type's before the file is consulted.
	scope directive.Decl

	// core marks the file as part of the package's core namespace, whose prefix
	// is empty. Several files may carry it and they share the one namespace.
	core bool
}

// isTest reports whether the file is a _test.go file, by the go/build rule.
func (f *fileInfo) isTest() bool {
	return strings.HasSuffix(f.path, "_test.go")
}

// key identifies the namespace for comparison.
//
// The core namespace has no name, and every core file shares it, so they share
// one key. A file whose name has no stem at all also has no namespace, but must
// not be treated as sharing one with every other such file, so it falls back to
// its own path.
func (f *fileInfo) key() string {
	if f.core {
		return "\x00core"
	}
	if f.ns != "" {
		return f.ns
	}
	return "\x00" + f.path
}

// spelledNamespace spells the namespace for the baseline and the survey, the
// way namespace.Spell spells it for declscope shrink too.
func (f *fileInfo) spelledNamespace() string {
	return namespace.Spell(namespace.Resolved{Core: f.core, Name: f.ns}, f.path)
}

// kind describes what a target declares, for diagnostic wording.
type kind string

const (
	kindFunc   kind = "func"
	kindType   kind = "type"
	kindVar    kind = "var"
	kindConst  kind = "const"
	kindMethod kind = "method"
	kindField  kind = "field"
)

// boundLevel names which level supplied a scope. A diagnostic that
// inferred it from the kind instead would tell a reader to look for a comment
// that is not there: a field takes its type's directive and its file's alike,
// and only the level knows which one decided.
type boundLevel int

const (
	boundAtDefault boundLevel = iota
	boundAtDecl
	boundAtContainer
	boundAtFile
)

// target is a declaration whose scope declscope enforces.
type target struct {
	obj   types.Object
	ident *ast.Ident
	kind  kind

	// file is where the declaration is written, and so the file whose
	// namespace bounds it. A member is written inside its type's declaration,
	// so for a member this is the type's file; a method with a receiver is an
	// ordinary top-level declaration and takes its own file's, like a func.
	// The two can never differ, which is why there is one field and not two.
	file *fileInfo
	// contained marks a member written inside its type's declaration: a struct
	// field, and an interface's method name. The type's directives reach it,
	// the way a var (...) block reaches its specs. A method with a receiver is
	// not contained, however much it looks like a member: it is an ordinary
	// top-level declaration that happens to name one.
	contained bool

	// owner names the type a member belongs to, empty for package-level.
	owner string
	// ownerFile is the file declaring the receiver's type, for a method with a
	// receiver. It is nil for everything else, and nil when the receiver names
	// no type this pass indexed. Comparing it with the method's own file is
	// what tells a foreign method from a local one.
	ownerFile *fileInfo
	// ownerObj is that type's object, through which a member inherits the
	// ignore directives written on its type.
	ownerObj types.Object

	scope scope.Scope
	// boundBy is the directive that supplied the scope, zero when the configured
	// default did. It is not always t.dir: a field takes its type's and any
	// declaration takes its file's, and a diagnostic that named the declaration's
	// own directive in those cases would point at a comment that is not there.
	boundBy directive.Decl
	// boundAt names which level that was.
	boundAt boundLevel
	// decided records whether that directive settled anything for THIS
	// declaration: a scope it could not have had under any configuration.
	// An exported name resolves to shared scope whatever the config says, so
	// a file-level //declscope:shared above it decides nothing, however many
	// of its neighbours the same directive does decide for. The accounting
	// behind the unused-directive report is per directive and cannot answer
	// this: one unexported declaration in reach marks the whole site used.
	decided bool
	// dir holds the directives reaching the declaration. Its Ignores may be
	// shared with sibling targets — a block's directive reaches every spec —
	// so whether one silenced anything is tracked per physical directive in
	// collection.ignores, never per target.
	dir directive.Decl

	// anchor is where a scope directive would be inserted.
	anchor token.Pos
	// doc is the doc comment an inserted directive lands under, nil when there
	// is none. Several targets can share an anchor — a, b int, or var x, y —
	// and a directive written there binds every one of them.
	doc *ast.CommentGroup
	// fromBlock records that the scope directive in dir was written on the
	// enclosing var, const or type block rather than on this spec. dir holds
	// the two merged, and only here is the difference still known.
	fromBlock bool
}

// enclosed reports whether t takes its scope from a directive it did not
// write itself: its type's, its block's, or its file's. A fix that writes a
// directive on t states an exception to that directive rather than
// overwriting an author's decision about t.
func (t *target) enclosed() bool {
	return t.boundAt == boundAtContainer || t.boundAt == boundAtFile ||
		t.boundAt == boundAtDecl && t.fromBlock
}

// foreignMethod reports whether this is a method with a receiver whose type is
// declared in another namespace. A local method is read through a receiver that
// names the unit holding it, so the namespace is already at the call site. A
// foreign one is read through a receiver that names a different unit.
//
// A method whose receiver names no type this pass indexed is not foreign. There
// is no second namespace to disagree with.
func (t *target) foreignMethod() bool {
	if t.kind != kindMethod || t.contained || t.ownerFile == nil {
		return false
	}
	return t.ownerFile.core != t.file.core || t.ownerFile.ns != t.file.ns
}

// namedByToolchain reports whether the toolchain finds this declaration by its
// name: main in package main, and a test, benchmark, fuzz target or example in
// a _test.go file, which `go test` collects by name. No rename can be asked of
// such a name, since renaming TestLoad to userTestLoad leaves a function
// nothing runs. Nor does a scope directive on it say anything: the toolchain,
// not another namespace, is what reaches it.
//
// The match for a test is looser than the toolchain's own, which also reads
// the signature and requires that TestXxx's Xxx not begin with a lowercase
// letter. Erring toward exempting is the safe direction here: exempting one
// name too many costs a rename nobody asked for, and exempting one too few is
// advice that breaks the build.
func (t *target) namedByToolchain(pkg *types.Package) bool {
	if t.kind != kindFunc {
		return false
	}
	name := t.obj.Name()
	if name == "main" && pkg.Name() == "main" {
		return true
	}
	if !t.file.isTest() {
		return false
	}
	return slices.ContainsFunc([]string{"Test", "Benchmark", "Fuzz", "Example"}, func(prefix string) bool {
		return strings.HasPrefix(name, prefix)
	})
}

// fileAt finds the file a position falls in. A directive problem is not
// attached to any declaration — a stray comment belongs to nothing — so the
// file is the only level that can answer for it.
func (c *collection) fileAt(pass *analysis.Pass, pos token.Pos) *fileInfo {
	if !pos.IsValid() {
		return nil
	}
	// Unadjusted, as fileInfo.path is. A //line directive would otherwise
	// name the file a generator read for every position below it.
	path := pass.Fset.PositionFor(pos, false).Filename
	for _, fi := range c.files {
		if fi.path == path {
			return fi
		}
	}
	return nil
}

// crossings returns the uses of t from another namespace, in index order:
// the crossings the boundary rule reports, the survey draws as edges, and
// surplus and the directive removal count as a use. Reading them from one
// place keeps the four from disagreeing about what crosses, a composite
// literal without keys and a selection on a generic type included.
func (c *collection) crossings(t *target) []ref {
	var out []ref
	for _, r := range c.refs[t.obj] {
		if r.file.key() != t.file.key() {
			out = append(out, r)
		}
	}
	return out
}

// useOf is a use of t from r, as a scope admits it: whether r is in a
// _test.go file, and whether that file is in t's namespace. Nothing else
// about a use decides it: not the namespace's name, its subject, a GOOS
// suffix, or the form of the use.
func useOf(t *target, r ref) scope.Use {
	return scope.Use{Test: r.file.isTest(), SameNamespace: r.file.key() == t.file.key()}
}

// violations returns the crossings of t that its scope does not admit: the
// uses the boundary rule reports. A private declaration admits none of its
// crossings, a shared(test) one admits those written in a _test.go file, and
// a shared one admits all of them.
func (c *collection) violations(t *target) []ref {
	var out []ref
	for _, r := range c.crossings(t) {
		if !t.scope.Admits(useOf(t, r)) {
			out = append(out, r)
		}
	}
	return out
}

// crossingsNeed is the narrowest scope that admits every crossing of t, the
// scope a fix states when it widens t for them.
func (c *collection) crossingsNeed(t *target) scope.Scope {
	var uses []scope.Use
	for _, r := range c.crossings(t) {
		uses = append(uses, useOf(t, r))
	}
	return t.narrowest(uses...)
}

// narrowest is the narrowest scope t can state that admits every use in
// uses. A test file's declaration cannot state shared(test): only a test
// file can use it, so a use from another test file needs shared there, as it
// always has.
func (t *target) narrowest(uses ...scope.Use) scope.Scope {
	s := scope.Narrowest(uses...)
	if s == scope.SharedTest && t.file.isTest() {
		return scope.Shared
	}
	return s
}

// declaresSomething reports whether the file holds anything at all beyond its
// package clause and comments. A doc.go carrying only a package comment does
// not, and counting it would answer "does this package hold a second unit?"
// with a file that holds none. The count decides when `ondemand` asks for the
// namespace, so a package laid out as one implementation file plus doc.go
// would be asked for a prefix that distinguishes nothing.
//
// An import is a declaration here, deliberately. A file whose only content is
// `import _ "..."` registers a driver, and that is something the package does.
func (f *fileInfo) declaresSomething() bool {
	return len(f.file.Decls) > 0
}

func (t *target) name() string {
	if t.owner != "" {
		return t.owner + "." + t.obj.Name()
	}
	return t.obj.Name()
}

// methodOwner returns the object of the type a method is declared on, nil
// when the receiver names no type in the package. It fills ownerObj for a
// method, the way the enclosing TypeSpec fills it for a member.
func methodOwner(fn *types.Func) types.Object {
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return nil
	}
	t := sig.Recv().Type()
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil
	}
	// A method on a generic type receives List[T], an instantiation of List
	// with its own type parameters. Obj() already names the origin's type name,
	// which is the object collectTargets registered.
	return named.Obj()
}

// ref is a use of a target from somewhere in the package.
// ref is one use site. It holds a node rather than an identifier because a
// composite literal with no keys writes a field without naming it, and that
// use has to be reported at the element that writes it.
type ref struct {
	node ast.Node
	file *fileInfo
}

// collection is the working state of one pass. collect.go builds the index
// half, which every later stage reads, so it lives here and is package-wide.
//
// Each stage's own working state is embedded instead, from a struct declared
// in the file that owns it. Embedding rather than nesting keeps the call sites
// spelling c.ignores, while the field itself belongs to ignore.go's namespace
// and is private to it. Reaching one from the wrong stage is a boundary
// crossing, which is the thing this package was split up to be able to say.
type collection struct {
	files  []*fileInfo
	byFile map[*ast.File]*fileInfo
	// targets is every checked declaration, in source order. collectTargets
	// sorts it once, and every stage reads it in that order, the baseline
	// regeneration included. After collectTargets it is read-only: a stage
	// that needs another order, or fewer targets, works on a copy.
	targets []*target
	byObj   map[types.Object]*target
	refs    map[types.Object][]ref
	// idents holds every ident naming a target, definition included, so a
	// rename can rewrite all of them. Like refs, it has no other keys.
	idents   map[types.Object][]*ast.Ident
	problems []directive.Problem

	// filterWarning is the one report a package gets about its configuration
	// rather than its code. At most one: the question is whether the package
	// could be read at all.
	filterWarning *directive.Problem

	// The stage-owned halves. Each is declared in the file that owns it.
	ignoreBook
	scopesiteBook
	collectingBook
	renameBook
	surplusBook

	// namespaces is how many distinct namespaces the package's non-test files
	// declare, which is how many boundaries there are to enforce.
	// namespacesWithTests counts the _test.go files of the pass too. The
	// naming rule reads the first for a non-test declaration, so that a test
	// file never decides what production code is asked, and the second for a
	// test declaration, so that an external test package, which holds only
	// _test.go files, is asked anything at all. See namespacesForFinding.
	namespaces          int
	namespacesWithTests int

	// literalNames maps a field to the type names of the package scope an
	// unkeyed literal can fill it through. mayCrossUnseen fills it on first
	// use.
	//
	//declscope:private
	literalNames map[types.Object][]string

	// unseenScan is what the package directory holds that this pass does not
	// see: in-package _test.go files under the non-test variant, and files the
	// build configuration excluded. The rename fix and the unused-ignore
	// report both consult it. It is filled on first use.
	//
	//declscope:private
	unseenScan *unseenFiles

	// linknamedScan is every local name a //go:linkname or //export directive
	// in the package binds. The surplus evidence and the rename guard both
	// ask it, so the comments are scanned once per pass. It is filled on
	// first use.
	//
	//declscope:private
	linknamedScan map[string]bool

	// sources holds each file a fix has read, by name. Every directive
	// insertion on an indented declaration reads the file around it, a
	// directive removal reads the line it deletes, and one file can hold
	// hundreds of either. A file that could not be read is held as nil.
	//
	//declscope:private
	sources map[string][]byte

	// typeSets is the type set of every type parameter an unkeyed literal or
	// a struct conversion goes through. The reference collection and the
	// surplus evidence both ask it, so each is computed once per pass.
	typeSets implicitfield.Sets
	// unkeyedGuessed is every field an unkeyed literal in another namespace
	// may write, through a type parameter whose type set could not be
	// computed, with where each such literal is. It is not in refs: the guess
	// may name a struct the literal does not write, so it reports no
	// crossing, and surplus counts it as reach from the file it is in.
	unkeyedGuessed map[types.Object][]ref
}

// origin maps an instantiated field or method back to the object declared in
// the source. go/types records the instantiated object in Uses for a selection
// on a generic type — List[int].items, and List[T].items inside List's own
// methods — while byObj is keyed by the declaration, so without this every
// member of a generic type would go unchecked. Anything else is returned as is.
func origin(obj types.Object) types.Object {
	switch o := obj.(type) {
	case *types.Var:
		return o.Origin()
	case *types.Func:
		return o.Origin()
	}
	return obj
}

// embeddedTypeName returns the type name an embedded field is spelled with,
// and nil for any other object. Such a field has no name of its own: u.count
// is written with the type's name, so a rename of the type has to rewrite the
// selection as well as the embedding. The alias is deliberately not resolved:
// a field embedding an alias is spelled with the alias's name.
func embeddedTypeName(obj types.Object) types.Object {
	v, ok := obj.(*types.Var)
	if !ok || !v.Embedded() {
		return nil
	}
	t := v.Type()
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	switch t := t.(type) {
	case *types.Named:
		return t.Obj()
	case *types.Alias:
		return t.Obj()
	}
	return nil
}

// comparePos orders positions by file name, then by offset within the file.
// The name is the one on disk, as everywhere else: a //line directive does not
// move a declaration to the file it names.
func comparePos(fset *token.FileSet, a, b token.Pos) int {
	pa, pb := fset.PositionFor(a, false), fset.PositionFor(b, false)
	return cmp.Or(strings.Compare(pa.Filename, pb.Filename), cmp.Compare(pa.Offset, pb.Offset))
}

// isExported is Go's own rule, not an ASCII approximation of it. name[0] is the
// first *byte*: for Äpfel that is 0xC3, so a byte-range test answers
// "unexported" for a name Go exports — which gave the declaration
// defaults.unexported instead of shared scope, reported a boundary on
// published API, and let -fix rename it with in-package edits only, breaking
// every importer.
func isExported(name string) bool { return ast.IsExported(name) }

// unseenFiles is what the package directory holds that this pass does not see.
// Two things put a .go file of this package outside pass.Files: it is an
// in-package _test.go and this is the non-test variant, or the build
// configuration excluded it — a _GOOS suffix, a //go:build line. Either way it
// may declare or name the same identifiers, and this pass can neither see that
// nor rewrite it.
//
// The two are not equally hopeless. The test variant sees every test file the
// build includes and decides on its own, and its fix rewrites the non-test
// files too, so under -test (the default) deferring wholesale costs nothing.
// No variant ever sees a build-excluded file, test files among them, so
// deferring wholesale there would mean no rename is ever offered in a package
// that carries a _GOOS suffix. Those files are read instead for the
// identifiers they write, and only a rename that disturbs one of them is
// withheld.
//
//declscope:private // only unseen hands it out, and no caller spells the type
type unseenFiles struct {
	// all withholds every rename: an in-package test file the test variant
	// sees and this pass does not, or something in the directory that could
	// not be read or parsed.
	//
	//declscope:shared // rename.go, ignore.go, surplus.go and scopesite.go defer wholesale on it
	all bool

	// names is every identifier written in an unseen file that was read. A
	// rename is withheld when it takes one of these names away or claims one:
	// the excluded file would otherwise still spell the old name, or would
	// find the new one declared twice. It is complete only while all is
	// false, since the scan stops once all is set, so read it after all.
	//
	//declscope:shared // rename.go and scopesite.go check names against it; surplus.go defers on any
	names map[string]bool

	// nonTestNames is the part of names written in a file that is not a
	// _test.go file. A shared(test) declaration admits a use from an unseen
	// test file, and not one from these.
	nonTestNames map[string]bool

	// linknamed is every local name a //go:linkname or //export directive in
	// an unseen file that was read binds. names misses it, since a directive
	// is a comment. A rename of such a name is withheld: the build that keeps
	// the file would fail, as the directive would name a declaration that is
	// gone. Like names, it is complete only while all is false.
	//
	//declscope:shared // rename.go withholds the rename on it
	linknamed map[string]bool

	// nonGo is whether the package holds a source file that is not Go, in
	// this build or in another. Assembly for another GOARCH is in
	// IgnoredFiles, and names the package's symbols in the build that holds
	// it. It is read from the folder, since the drivers list such files
	// differently: go/packages puts .h and .syso files in OtherFiles, and go
	// vet passes only .s and .c files, and none in a cgo package. It is set
	// before the scan, so it holds even when all is set. declscope shrink
	// makes the same test before judging a package.
	//
	//declscope:shared // rename.go withholds every rename on it, and surplus.go stands down on it
	nonGo bool
}

// mayCrossUnseen reports whether a file this pass does not read may cross into
// t. Such a file is read for its names alone, so it may wherever it writes
// t's name. A field is crossed into by position too, by an unkeyed literal
// that names only a type: the field's struct, an alias of it, a type defined
// over it, a named pointer to it, or a constraint whose type set holds it,
// written as P{1}. So is one that names a slice, array or map type holding
// the struct, written as Items{{1}}: the inner literal leaves its type out.
// Those names come from implicitfield.Sets, the reading the
// reference index takes, so the two cannot disagree about which literal
// reaches a field. A guessed type set counts, since this errs toward a
// crossing.
func (c *collection) mayCrossUnseen(pass *analysis.Pass, t *target) bool {
	return c.mayCrossUnseenFrom(pass, t, c.unseen(pass).names)
}

// mayViolateUnseen reports whether a file this pass does not read may use t
// where its scope does not admit the use: mayCrossUnseen, with a name in an
// unseen test file admitted by shared(test), and every name admitted by
// shared.
func (c *collection) mayViolateUnseen(pass *analysis.Pass, t *target) bool {
	switch t.scope {
	case scope.Private:
		return c.mayCrossUnseen(pass, t)
	case scope.SharedTest:
		return c.mayCrossUnseenFrom(pass, t, c.unseen(pass).nonTestNames)
	case scope.Shared:
		// It admits every use.
	}
	return false
}

// mayCrossUnseenOutsideTests reports whether an unseen file that is not a
// _test.go file may cross into t, which shared(test) would not admit.
func (c *collection) mayCrossUnseenOutsideTests(pass *analysis.Pass, t *target) bool {
	return c.mayCrossUnseenFrom(pass, t, c.unseen(pass).nonTestNames)
}

// mayCrossUnseenFrom is mayCrossUnseen over the names of some of the unseen
// files.
//
//declscope:private // the three questions above share it
func (c *collection) mayCrossUnseenFrom(pass *analysis.Pass, t *target, names map[string]bool) bool {
	if names[t.obj.Name()] {
		return true
	}
	v, ok := t.obj.(*types.Var)
	if !ok || !v.IsField() || t.ownerObj == nil {
		return false
	}
	if names[t.ownerObj.Name()] {
		return true
	}
	if c.literalNames == nil {
		c.literalNames = map[types.Object][]string{}
		scope := pass.Pkg.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			holders, _ := c.typeSets.Literal(tn.Type())
			elided := c.typeSets.Elided(tn.Type())
			if _, isIface := tn.Type().Underlying().(*types.Interface); isIface {
				holders, _ = c.typeSets.Constrained(tn.Type())
				elided = c.typeSets.ElidedConstrained(tn.Type())
			}
			holders = append(holders, elided...)
			for _, h := range holders {
				st := h.Underlying().(*types.Struct)
				for i := range st.NumFields() {
					f := origin(st.Field(i))
					c.literalNames[f] = append(c.literalNames[f], name)
				}
			}
		}
	}
	return slices.ContainsFunc(c.literalNames[origin(v)], func(n string) bool { return names[n] })
}

// unseen scans the package directory, once per pass. It lives here rather
// than with the rename guard because three features ask it: the rename fix
// (rename.go), the unused-ignore report (ignore.go) and the surplus rule
// (surplus.go) all defer to the pass that sees every file.
//
// Every file is parsed for its package clause first: an external test package
// (package x_test) declares into its own scope and can only name the package's
// exported identifiers, which are never renamed. An in-package test file the
// test variant sees stops the scan there. Every other file whose package
// clause matches is parsed in full, since its identifiers are the point.
// Files are read from disk rather than through pass.ReadFile, whose access
// policy admits only the files of the pass itself; the config lookup already
// reads the filesystem, so this adds no new assumption about the driver.
// Anything that cannot be read or parsed withholds everything, which withholds
// rather than risks.
func (c *collection) unseen(pass *analysis.Pass) *unseenFiles {
	if c.unseenScan != nil {
		return c.unseenScan
	}
	u := &unseenFiles{names: make(map[string]bool), nonTestNames: make(map[string]bool), linknamed: make(map[string]bool)}
	c.unseenScan = u

	dir, inPass, holdsTests, onlyTests := "", make(map[string]bool), false, true
	for _, f := range pass.Files {
		// The file on disk, even under a //line directive above the package
		// clause. The adjusted name would leave the file out of inPass.
		name := pass.Fset.PositionFor(f.Pos(), false).Filename
		if name == "" {
			continue
		}
		inPass[name] = true
		holdsTests = holdsTests || strings.HasSuffix(name, "_test.go")
		onlyTests = onlyTests && strings.HasSuffix(name, "_test.go")
		// The directory is taken from a source file. Under go/packages, a
		// file the go command produced lives in the build cache, named
		// without the .go extension: cgo's output, which go list puts after
		// the plain files, and the whole of a synthesized test main. That
		// folder holds thousands of cache entries and none of the package's
		// files. Under go vet, cgo's output does end in .go
		// ($WORK/b001/x.cgo1.go), but vet also puts it after the plain
		// files, and never analyzes a test main.
		if dir == "" && filepath.Ext(name) == ".go" {
			dir = filepath.Dir(name)
		}
	}
	// The build configuration left these out, test files among them, so no
	// variant of the package sees them.
	ignored := make(map[string]bool, len(pass.IgnoredFiles))
	for _, name := range pass.IgnoredFiles {
		ignored[name] = true
	}
	// The driver's lists are read as well as the folder, which holds every
	// file they name.
	u.nonGo = len(pass.OtherFiles) > 0 || slices.ContainsFunc(pass.IgnoredFiles, func(f string) bool { return !strings.HasSuffix(f, ".go") })
	// No source file: a test main, or a package whose every file uses cgo.
	// Under go vet, such a package takes the directory of cgo's output
	// instead: the work folder of its own build, which is small. Either way
	// each file is generated and collects nothing, so no rename, directive or
	// ignore of this pass waits on the answer.
	if dir == "" {
		return u
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		u.all = true
		return u
	}
	// Before the scan, which stops early: the answer needs every entry.
	//
	// An external test package shares the folder with the package under
	// test, and the go command builds the folder's non-Go files into that
	// package only. They can name its symbols, never the external test's
	// (#323). The go command also skips a name that starts with _ or ., such
	// as _old.s or an editor's lock file, as matchFile in go/build does
	// (#324).
	if !strings.HasSuffix(pass.Pkg.Name(), "_test") || !onlyTests {
		u.nonGo = u.nonGo || slices.ContainsFunc(entries, func(e os.DirEntry) bool {
			name := e.Name()
			return !e.IsDir() && !strings.HasPrefix(name, "_") && !strings.HasPrefix(name, ".") && nonGoExts[filepath.Ext(name)]
		})
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if inPass[p] {
			continue
		}
		// The package clause is read first and decides the rest. A file of
		// another package — a //go:build ignore generator declaring package
		// main is the common one — writes nothing this package can name. In
		// the external test variant that clause check skips every file of the
		// package under test, which is the whole directory.
		//
		// Once all is set, nothing later in the directory can change the
		// answer: every reader checks all before names. So the scan stops.
		f, err := parser.ParseFile(fset, p, nil, parser.PackageClauseOnly)
		if err != nil {
			u.all = true
			return u
		}
		if f.Name.Name != pass.Pkg.Name() {
			continue
		}
		// An in-package test file is left to the test variant, which sees
		// it, unless the build excluded it. Then no variant sees it, and it
		// is read for its names like any other excluded file. A pass holding
		// a test file is the test variant, so a test file it lacks is
		// excluded. The non-test variant knows that only from IgnoredFiles,
		// and that is the case where there may be no test variant at all.
		if strings.HasSuffix(e.Name(), "_test.go") && !holdsTests && !ignored[p] {
			u.all = true
			return u
		}
		// Only the names are read, so the parser need not resolve them. The
		// comments are read for the //go:linkname and //export directives,
		// which name a declaration as text.
		if f, err = parser.ParseFile(fset, p, nil, parser.SkipObjectResolution|parser.ParseComments); err != nil {
			u.all = true
			return u
		}
		test := strings.HasSuffix(e.Name(), "_test.go")
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				u.names[id.Name] = true
				if !test {
					u.nonTestNames[id.Name] = true
				}
			}
			return true
		})
		maps.Copy(u.linknamed, directive.Linknamed([]*ast.File{f}))
	}
	return u
}

// nonGoExts is every extension other than .go that the go command builds a
// file of: the files go list reports in OtherFiles, or in IgnoredOtherFiles
// for another target. A README or a go.sum blocks nothing.
//
//declscope:private // only unseen reads it
var nonGoExts = map[string]bool{
	".c": true, ".cc": true, ".cxx": true, ".cpp": true, ".m": true,
	".h": true, ".hh": true, ".hpp": true, ".hxx": true,
	".f": true, ".F": true, ".for": true, ".f90": true,
	".s": true, ".S": true, ".sx": true,
	".swig": true, ".swigcxx": true, ".syso": true,
}

// linknamed returns every local name bound by a //go:linkname or //export
// directive in any file of the pass, collected or not. A file the pass does
// not see is read by unseen (unseenFiles.linknamed). The directive names
// the object as text, from code the analysis does not read, so the surplus
// rule cannot call it unused and a rename cannot follow it.
func (c *collection) linknamed(pass *analysis.Pass) map[string]bool {
	if c.linknamedScan == nil {
		c.linknamedScan = directive.Linknamed(pass.Files)
	}
	return c.linknamedScan
}

// fileSource reads a file once per pass, for the fixes that edit around a
// position: insert.go's directive insertion and scopesite.go's directive
// removal. A read error is held as nil. Both read the content only at a
// position inside the file, and every such position overruns nil, so the
// error fails safe: no fix, or an extra line break.
func (c *collection) fileSource(pass *analysis.Pass, name string) []byte {
	if content, ok := c.sources[name]; ok {
		return content
	}
	if c.sources == nil {
		c.sources = make(map[string][]byte)
	}
	content, err := pass.ReadFile(name)
	if err != nil {
		content = nil
	}
	c.sources[name] = content
	return content
}
