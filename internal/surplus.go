// surplus.go implements the surplus rule: a //declscope:shared or
// //declscope:shared(test) directive is reported when a narrower scope admits
// every use declscope can see of what it widens: none from another namespace,
// or only uses in test files under //declscope:shared. That strict never
// narrows a declaration below a use it can see is the property everything
// here serves.
//
// The rule is unlike the others in that it concludes from an absence. boundary
// needs a use to find and qualify reads a name, but this rule reports because
// it saw nothing — so every way a declaration can be reached without its name
// being spelled is a way for the rule to be wrong, and being wrong is
// expensive: the advice is to delete a directive, and deleting one that was
// holding something up breaks a package the analysis never saw. Every check
// below therefore silences the rule on a doubt, and there is no fix.
//
// Each way is a use from a test file or from another file. A use the rule
// cannot place counts as one from a non-test file, the side that keeps a
// directive wide.
//
// Every way a declaration is reached, and what answers for it:
//
//   - another namespace spells the name, or an unkeyed literal of an exact
//     type writes it -> c.refs
//   - a method set satisfies an interface contract in the package, counted
//     from the file that converts to the interface
//     (markContractMethodsForSurplus)
//   - an exported type carries an unexported method out of the package, where
//     an importer completes the satisfaction
//   - a struct conversion writes fields pairwise, spelling none of them
//   - an unkeyed literal may write a field through a guessed type set
//     -> c.unkeyedGuessed
//   - //go:linkname or //export names the declaration as text
//   - an importer reaches an exported name (strict never judges one)
//
// seesAllFiles is separate, and not per declaration: an unread in-package
// test file, a build-excluded file of this package, a generated or
// filtered-out file, cgo, or a non-Go file such as assembly holds reference
// sites the analysis never reads, and the rule switches off for the whole
// package rather than guess (surplusSeesEveryFile).
//
// Under rules.surplus: strict the rule also judges one declaration at a time.
// A directive stays quiet as a whole when any one thing under it is reached,
// so a file-level //declscope:shared over one helper another file calls and
// one it does not says nothing about the second. strict reports that one, on
// the same evidence, and offers //declscope:private above it. That fix cannot
// break a build: a directive is a comment. What it could do is turn a use
// nobody saw into a boundary report somewhere else, which is the harm the
// checks above exist to prevent, so they are the same checks.
package internal

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// surplusBook is surplus.go's half of the collection, embedded there.
//
//declscope:shared // collection embeds it, and collection lives in the core
type surplusBook struct {
	// surplus is the judgment over every //declscope:shared directive in the
	// package. It is computed on first use, so a run that asks nothing of this
	// rule, or one that cannot see every file, never pays for it.
	//
	//declscope:private // the type is widened only so the core can embed it
	surplus *surplusState

	// surplusDeclarations is the strict half of the judgment: each
	// declaration reported on its own, with whether its diagnostic carries the
	// fix. Computed on first use, and only under strict.
	//
	//declscope:private // the type is widened only so the core can embed it
	surplusDeclarations map[*target]surplusDeclaration

	// surplusMembers is every contained declaration, by the type that holds
	// it, in the order c.targets holds them. A boundary fix on each crossing type asks for its
	// members, so the index is built once, on the first such fix.
	//
	//declscope:private // the type is widened only so the core can embed it
	surplusMembers map[types.Object][]*target
}

// surplusDeclaration is one strict finding.
type surplusDeclaration struct {
	msg string
	// to is the scope the fix states: the narrowest that admits every use
	// of the entry, and for a type of every member it carries. It is read
	// only when fixed.
	to    scope.Scope
	fixed bool
	// settledBy is the reported type whose fix narrows this member too. The
	// member is reported only when that type's finding is not, which is
	// report.go's to decide: whether the baseline absorbs it is known there.
	settledBy *target
}

// surplusState is the judgment and the evidence it was made from.
//
// findings maps each fired directive to the target the finding is reported
// through: the first declaration the directive binds, in source order. The
// directive is judged as a whole — one physical comment, however many
// declarations take their scope from it — so one target answers for it.
//
// The rest is kept because strict asks the same questions of one
// declaration: fired says which directives the judgment condemned, and
// reached is the evidence that no name index holds, beside the linknames
// the collection reads. The evidence is gathered on the first question,
// never before: a package with no //declscope:shared asks none under loose,
// and interface satisfaction is the costly part of it.
type surplusState struct {
	pass     *analysis.Pass
	findings map[*target]string
	fired    map[token.Pos]bool
	gathered bool
	reached  map[types.Object]surplusReach
	// blind records that this pass does not read every file, so that nothing
	// above was computed and nothing may be concluded from it.
	blind bool
}

// checkSurplus reports whether t is the declaration a fired
// //declscope:shared directive is reported through, with the position of the
// directive and the message. report.go words nothing here: the judgment and
// its phrasing both belong to this rule.
//
//declscope:shared // report.go turns it into the finding it reports
func (c *collection) checkSurplus(pass *analysis.Pass, opts Options, t *target) (token.Pos, string, bool) {
	if !opts.Surplus.Reports() {
		return token.NoPos, "", false
	}
	msg, ok := c.surplusJudged(pass, opts).findings[t]
	if !ok {
		return token.NoPos, "", false
	}
	return t.boundBy.ScopePos, msg, true
}

// surplusJudged computes the judgment once per pass. It reads the
// configuration only for what the boundary fixes of the run move
// (surplusLeaving): the mode decides what is reported, never what is true,
// and the strict half is built on this one whatever the mode.
func (c *collection) surplusJudged(pass *analysis.Pass, opts Options) *surplusState {
	if c.surplus == nil {
		c.surplus = c.computeSurplus(pass, opts)
	}
	return c.surplus
}

// surplusReach says from which kind of file something reaches a declaration
// without spelling it.
type surplusReach struct {
	test, nonTest bool
}

// needs returns the narrowest scope that admits every use of t the rule
// counts, exportedness aside: another namespace spells it (crossings, the
// boundary rule's own evidence), something reaches it without spelling it,
// or a directive names it as text, which counts as a use from a non-test
// file. It is never asked of a blind state: a pass that does not read every
// file cannot rule anything out, and every caller returns before asking.
func (s *surplusState) needs(c *collection, t *target) scope.Scope {
	if !s.gathered {
		s.gathered = true
		s.reached = c.surplusReached(s.pass)
	}
	var uses []scope.Use
	for _, r := range c.crossings(t) {
		uses = append(uses, useOf(t, r))
	}
	reach := s.reached[t.obj]
	if reach.test {
		uses = append(uses, scope.Use{Test: true})
	}
	if reach.nonTest || c.linknamed(s.pass)[t.obj.Name()] {
		uses = append(uses, scope.Use{})
	}
	return t.narrowest(uses...)
}

// computeSurplus judges every //declscope:shared and //declscope:shared(test)
// directive in the package.
//
// A directive is judged per physical comment, never per declaration: a block's
// directive reaches every spec and a type's reaches its fields, and the advice
// is to delete the comment, or to narrow it, which is only safe when nothing
// that takes its scope from it needs it. A declaration that states its own
// scope does not depend on an outer directive, so it neither keeps that
// directive alive nor is reported under it.
func (c *collection) computeSurplus(pass *analysis.Pass, opts Options) *surplusState {
	s := &surplusState{pass: pass, findings: make(map[*target]string), fired: make(map[token.Pos]bool)}
	if !c.surplusSeesEveryFile(pass) {
		s.blind = true
		return s
	}

	groups := make(map[token.Pos][]*target)
	for _, t := range c.targets {
		if t.boundBy.HasScope && t.boundBy.Scope != scope.Private {
			groups[t.boundBy.ScopePos] = append(groups[t.boundBy.ScopePos], t)
		}
	}
	leaving := c.surplusLeaving(pass, opts)
	for pos, group := range groups {
		stated := group[0].boundBy.Scope
		need := scope.Private
		var kept, moved []*target
		for _, t := range group {
			// An exported name is reached by every importer, which no
			// single-package analysis can see, so it keeps a shared directive
			// and everything sharing the comment. shared(test) admits no
			// importer, so exportedness keeps nothing there.
			if stated == scope.Shared && isExported(t.obj.Name()) {
				need, kept = scope.Shared, group
				break
			}
			if leaving[t] {
				// A member moves with its type, which is named instead.
				if owner, ok := c.byObj[t.ownerObj]; !t.contained || !ok || !leaving[owner] {
					moved = append(moved, t)
				}
				continue
			}
			kept = append(kept, t)
			need = max(need, s.needs(c, t))
		}
		if need >= stated || len(kept) == 0 {
			continue
		}
		s.fired[pos] = true
		// The finding is keyed to the first declaration in source order, which
		// is c.targets order, so the report and the baseline name the same one.
		rep := kept[0]
		s.findings[rep] = surplusMessage(rep, kept, need) + surplusMovedClause(moved)
	}
	return s
}

// surplusMovedClause says which boundary fixes of the run the judgment
// counts as applied, when it counts any: the report exists before them
// because it is true after them, and without this the message would deny the
// uses the moved declarations still have. After the fixes the same report
// reads without it.
func surplusMovedClause(moved []*target) string {
	if len(moved) == 0 {
		return ""
	}
	on := fmt.Sprintf("%d declarations", len(moved))
	if len(moved) <= 3 {
		names := make([]string, 0, len(moved))
		for _, t := range moved {
			names = append(names, t.name())
		}
		on = strings.Join(names, ", ")
	}
	return ", once " + scope.Shared.Directive() + " is written on " + on
}

// surplusLeaving is every declaration that does not keep the enclosing
// directive it takes its scope from: a boundary fix of this run moves it,
// and what moves with it, off that directive
// (boundaryFindingEnclosedWidenings). Judging the directive without them
// makes the judgment the same before and after the fix. A declaration whose
// fix is not offered, or that boundary never reports, such as an interface
// method reached only by a conversion, stays and counts.
func (c *collection) surplusLeaving(pass *analysis.Pass, opts Options) map[*target]bool {
	out := map[*target]bool{}
	for t := range c.boundaryFindingEnclosedWidenings(pass, opts) {
		out[t] = true
	}
	return out
}

// surplusMessage words one finding. The wording claims only what the analysis
// did: it saw no use, or none outside a test file, which is weaker than
// "unused" — a use it cannot see is exactly what the checks above could not
// rule out.
func surplusMessage(rep *target, group []*target, need scope.Scope) string {
	directive := rep.boundBy.Scope.Directive()
	why := surplusReason(need)
	if rep.boundAt == boundAtFile {
		return "the file's " + directive + ": " + why
	}
	names := make([]string, 0, len(group))
	for _, t := range group {
		names = append(names, t.name())
	}
	return directive + " on " + strings.Join(names, ", ") + ": " + why
}

// surplusReason says why a scope is wider than its uses need, from the
// narrowest scope that admits them.
func surplusReason(need scope.Scope) string {
	switch need {
	case scope.Private:
		return "no use from another namespace is visible to declscope"
	case scope.SharedTest:
		return "every use from another namespace visible to declscope is in a test file, which " +
			scope.SharedTest.Directive() + " admits"
	case scope.Shared:
		return "a use from another namespace outside a test file is visible to declscope"
	default:
		return "unknown scope"
	}
}

// surplusSeesEveryFile reports whether this pass reads every reference site the
// package has. Where it does not, the rule switches off for the package: an
// absence read from an incomplete view is not evidence.
//
//   - An in-package _test.go this pass does not collect, or a build-excluded
//     .go file of this package, may hold the one use (unseen — the same scan
//     the rename guard and the unused-ignore report defer on). Such a file is
//     read for its names only, and a name it writes may or may not be a use,
//     so any file read at all switches the rule off. A build-excluded file of
//     another package, the //go:build ignore generator declaring package main,
//     names nothing of this package, and unseen skips it.
//   - A generated or exclude'd file is in pass.Files but is deliberately not
//     read as a reference site.
//   - cgo and assembly reach declarations from sources the analysis never
//     parses at all. A non-Go file, in this build or another, is assembly or
//     C (unseenFiles.nonGo).
//
//declscope:shared // the survey reports whether the rule was asked at all
func (c *collection) surplusSeesEveryFile(pass *analysis.Pass) bool {
	return len(c.unseen(pass).names) == 0 && c.surplusSeesAllButExcluded(pass)
}

// surplusBlindOnlyToExcluded reports whether the rule stands down for this
// pass only because a build-excluded file of the package writes a name. A
// configuration that reads that file judges the rule, so what this pass
// cannot judge may be judged there.
//
//declscope:shared // ignore.go keeps an ignore of surplus that such a configuration may need
func (c *collection) surplusBlindOnlyToExcluded(pass *analysis.Pass) bool {
	return len(c.unseen(pass).names) > 0 && c.surplusSeesAllButExcluded(pass)
}

// surplusSeesAllButExcluded is surplusSeesEveryFile without the
// build-excluded files: every other source the rule cannot read is one that
// no configuration reads.
func (c *collection) surplusSeesAllButExcluded(pass *analysis.Pass) bool {
	if u := c.unseen(pass); u.all || u.nonGo {
		return false
	}
	for _, f := range pass.Files {
		if _, collected := c.byFile[f]; !collected {
			return false
		}
		for _, imp := range f.Imports {
			if imp.Path.Value == `"C"` {
				return false
			}
		}
	}
	return true
}

// surplusReached collects every declaration reached by a path that spells no
// name, so that the index of references cannot hold it, with the kind of
// file each reach is from.
func (c *collection) surplusReached(pass *analysis.Pass) map[types.Object]surplusReach {
	reached := make(map[types.Object]surplusReach)
	mark := func(obj types.Object, test bool) {
		r := reached[obj]
		if test {
			r.test = true
		} else {
			r.nonTest = true
		}
		reached[obj] = r
	}
	tracked := c.surplusTrackedMethodNames()
	satisfied := make(map[types.Object]bool)
	interfaces, satisfiers := contractTypesForSurplus(pass)
	markContractMethodsForSurplus(pass, satisfied, tracked, interfaces, satisfiers)
	holdsTests := slices.ContainsFunc(pass.Files, func(f *ast.File) bool {
		return strings.HasSuffix(pass.Fset.PositionFor(f.Pos(), false).Filename, "_test.go")
	})
	if !holdsTests {
		for m := range satisfied {
			mark(m, false)
		}
	} else if len(satisfied) > 0 {
		// A satisfaction is placed by where the conversion is written. The
		// types each kind of file mentions are tested apart: a method the
		// types of non-test files satisfy is reached from one, and one only
		// the types of test files satisfy is reached from a test. One
		// neither side satisfies alone pairs an interface and a type
		// mentioned by different kinds of file, or a type only declared, and
		// counts as reached from a non-test file.
		byTest := map[bool]map[types.Object]bool{}
		for _, test := range []bool{false, true} {
			byTest[test] = make(map[types.Object]bool)
			interfaces, satisfiers := contractTypesMentionedForSurplus(pass, test)
			markContractMethodsForSurplus(pass, byTest[test], tracked, interfaces, satisfiers)
		}
		for m := range satisfied {
			mark(m, !byTest[false][m] && byTest[true][m])
		}
	}
	carried := make(map[types.Object]bool)
	markCarriedMethodsForSurplus(pass, carried)
	for m := range carried {
		mark(m, false)
	}
	c.markConvertedFieldsForSurplus(pass, mark)
	// A field an unkeyed literal may write, through a type set that had to
	// be guessed, is reached too, from where the literal is.
	for f, guesses := range c.unkeyedGuessed {
		for _, r := range guesses {
			mark(f, r.file.isTest())
		}
	}
	return reached
}

// contractTypesMentionedForSurplus gathers the interfaces and the possible
// satisfiers that the files of one kind mention, test files or the others,
// to place a satisfaction contractTypesForSurplus found.
//
// A conversion to an interface names it, or names something whose type
// mentions it, where the conversion is written, and so the type converted.
// So each kind of file contributes the type of every value it writes, every
// interface it writes as a type, and the instances it writes with their type
// arguments and their constraints. The type a declaration declares is left
// out: an interface is not converted to where it is declared.
func contractTypesMentionedForSurplus(pass *analysis.Pass, test bool) (interfaces []*types.Interface, satisfiers []types.Type) {
	ofKind := func(pos token.Pos) bool {
		return strings.HasSuffix(pass.Fset.PositionFor(pos, false).Filename, "_test.go") == test
	}
	declared := make(map[ast.Expr]bool)
	for _, f := range pass.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if spec, ok := n.(*ast.TypeSpec); ok {
				declared[spec.Type] = true
			}
			return true
		})
	}
	seen := make(map[types.Type]bool)
	add := func(t types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		satisfiers = append(satisfiers, t)
		if i, ok := t.Underlying().(*types.Interface); ok {
			interfaces = append(interfaces, i)
		}
	}
	for expr, tv := range pass.TypesInfo.Types {
		if declared[expr] || !ofKind(expr.Pos()) {
			continue
		}
		// A conversion converts a value, so a type is a satisfier only where
		// a value of it is written. A type written as a type, a receiver or
		// a parameter, is one only as an interface converted to.
		if tv.IsType() {
			if i, ok := tv.Type.Underlying().(*types.Interface); ok {
				interfaces = append(interfaces, i)
			}
			continue
		}
		add(tv.Type)
	}
	for ident, inst := range pass.TypesInfo.Instances {
		if !ofKind(ident.Pos()) {
			continue
		}
		add(inst.Type)
		for t := range inst.TypeArgs.Types() {
			add(t)
		}
		var params *types.TypeParamList
		switch obj := pass.TypesInfo.Uses[ident].(type) {
		case *types.Func:
			params = obj.Signature().TypeParams()
		case *types.TypeName:
			if named, ok := types.Unalias(obj.Type()).(*types.Named); ok {
				params = named.TypeParams()
			}
		}
		for tp := range params.TypeParams() {
			add(tp.Constraint())
		}
	}
	return interfaces, satisfiers
}

// contractTypesForSurplus gathers the interfaces of the package and every type that
// could satisfy one.
//
// Neither side may be read from the package scope alone. An anonymous
// interface in a type assertion, an anonymous struct, a type declared inside a
// function and an instantiated generic type never appear there, so both sides
// are collected from every type the AST mentions (TypesInfo.Types, values
// included — the type of a call's result is mentioned by no type expression),
// from every instantiation (TypesInfo.Instances) and from every defined type
// name, where a type parameter contributes its constraint.
func contractTypesForSurplus(pass *analysis.Pass) (interfaces []*types.Interface, satisfiers []types.Type) {
	seen := make(map[types.Type]bool)
	add := func(t types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		satisfiers = append(satisfiers, t)
		if i, ok := t.Underlying().(*types.Interface); ok {
			interfaces = append(interfaces, i)
		}
	}
	for _, tv := range pass.TypesInfo.Types {
		add(tv.Type)
	}
	for _, inst := range pass.TypesInfo.Instances {
		add(inst.Type)
	}
	for _, obj := range pass.TypesInfo.Defs {
		tn, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}
		add(tn.Type())
		if tp, ok := tn.Type().(*types.TypeParam); ok {
			add(tp.Constraint())
		}
	}
	return interfaces, satisfiers
}

// surplusTrackedMethodNames returns the name of every tracked method,
// interface methods included. Only these can be read back from what
// markContractMethodsForSurplus marks: it marks methods alone, found by the name of a
// requirement, and reached is asked only of tracked objects. A function of
// the same name is never marked, so its name would only let more pairs by.
func (c *collection) surplusTrackedMethodNames() map[string]bool {
	names := make(map[string]bool)
	for _, t := range c.targets {
		if t.kind == kindMethod {
			names[t.obj.Name()] = true
		}
	}
	return names
}

// markContractMethodsForSurplus marks every method that participates in an interface
// contract of the package: an interface value built from the type reaches the
// method with the interface's name, not the method's, so the reference index
// holds nothing.
//
// The lookup passes addressable=true, because a method promoted from a
// pointer-receiver embedding is otherwise not found. The found method is a
// different object from the interface's own requirement — a type trivially
// implements its own interface, and marking a requirement from itself would
// suppress the rule on every interface method — and it goes through Origin,
// because on an instantiated generic type the found object is not the one the
// source declares.
//
// Each pair costs up to two satisfaction tests, so pairs that cannot mark a
// tracked method are dropped first, by checks cheaper than the test itself:
//
//   - A pair marks only methods named like the interface's requirements, and
//     reached is read only for tracked names. An interface asking for none of
//     them is skipped, which skips the empty ones too. Methods lists the
//     whole method set, embedded interfaces included.
//   - An unnamed type that is not a struct, a pointer or an interface has no
//     methods, and neither does its address, so it implements nothing that
//     asks for one. Alias names are looked through first.
//   - The address of a pointer or of an interface, type parameters included,
//     has no methods, so only the type itself is tested.
//   - Every &x yields a pointer type of its own, so one type T arrives as
//     many pointers, each with the same method set. Only the first pointer
//     to each T is kept. Most of a large package's candidates are these
//     copies, since the types seen are compared as pointers.
//   - A type implements an interface only if its method set, or its
//     address's, has a method of every name the interface requires. So each
//     candidate is indexed by the names in that method set, and an interface
//     is tested only against the candidates holding its rarest name. Without
//     the index every interface meets every type the package spells, which
//     is most of the time a large package spends in this rule.
func markContractMethodsForSurplus(pass *analysis.Pass, reached map[types.Object]bool, tracked map[string]bool, interfaces []*types.Interface, satisfiers []types.Type) {
	var asking []*types.Interface
	for _, iface := range interfaces {
		for want := range iface.Methods() {
			if tracked[want.Name()] {
				asking = append(asking, iface)
				break
			}
		}
	}
	if len(asking) == 0 {
		return
	}
	type candidate struct {
		t types.Type
		// viaAddress says whether *t may have methods t lacks.
		viaAddress bool
	}
	var candidates []candidate
	pointed := make(map[types.Type]bool)
	for _, t := range satisfiers {
		switch u := types.Unalias(t).(type) {
		case *types.Basic, *types.Tuple, *types.Signature, *types.Slice, *types.Array, *types.Map, *types.Chan:
			continue
		case *types.Pointer:
			if pointed[u.Elem()] {
				continue
			}
			pointed[u.Elem()] = true
		}
		viaAddress := true
		switch t.Underlying().(type) {
		case *types.Pointer, *types.Interface:
			viaAddress = false
		}
		candidates = append(candidates, candidate{t: t, viaAddress: viaAddress})
	}
	holding := make(map[string][]int)
	for i, c := range candidates {
		t := c.t
		if c.viaAddress {
			t = types.NewPointer(t)
		}
		for sel := range types.NewMethodSet(t).Methods() {
			holding[sel.Obj().Name()] = append(holding[sel.Obj().Name()], i)
		}
	}
	for _, iface := range asking {
		// asking holds only interfaces with a method, so Method(0) exists.
		rarest := holding[iface.Method(0).Name()]
		for want := range iface.Methods() {
			if held := holding[want.Name()]; len(held) < len(rarest) {
				rarest = held
			}
		}
		for _, i := range rarest {
			c := candidates[i]
			if !types.Implements(c.t, iface) && (!c.viaAddress || !types.Implements(types.NewPointer(c.t), iface)) {
				continue
			}
			for want := range iface.Methods() {
				obj, _, _ := types.LookupFieldOrMethod(c.t, true, pass.Pkg, want.Name())
				fn, ok := obj.(*types.Func)
				if !ok || fn == want {
					continue
				}
				reached[origin(fn)] = true
			}
		}
	}
}

// markCarriedMethodsForSurplus marks every unexported method an exported type carries out
// of the package. An importer that embeds the type inherits the method — or,
// for an interface, the requirement — and can complete an interface
// satisfaction this analysis never sees, so such a method keeps its directive.
//
// The carrier must be spellable from outside: an exported type name or alias
// in package scope. A method promoted into it from an unexported embedded type
// travels with it, which is why the whole method set is read rather than the
// declared methods.
func markCarriedMethodsForSurplus(pass *analysis.Pass, reached map[types.Object]bool) {
	pkgScope := pass.Pkg.Scope()
	for _, name := range pkgScope.Names() {
		if !isExported(name) {
			continue
		}
		tn, ok := pkgScope.Lookup(name).(*types.TypeName)
		if !ok {
			continue
		}
		t := types.Unalias(tn.Type())
		for _, ms := range []*types.MethodSet{types.NewMethodSet(t), types.NewMethodSet(types.NewPointer(t))} {
			for method := range ms.Methods() {
				fn := method.Obj()
				if !isExported(fn.Name()) {
					reached[origin(fn)] = true
				}
			}
		}
	}
}

// markConvertedFieldsForSurplus marks the unexported fields a struct conversion writes.
// snapshot(user) pairs every field of both types by name and spells none of
// them, so a field reached only this way looks unused to the reference index.
// Both sides are marked: the conversion reads one and writes the other, and
// either type's fields may be the ones another namespace declared. An
// instantiated generic struct holds the instantiated fields, which origin maps
// back to the declared ones byObj is keyed by.
func (c *collection) markConvertedFieldsForSurplus(pass *analysis.Pass, reach func(obj types.Object, test bool)) {
	mark := func(t types.Type, fi *fileInfo) {
		// (*snapshot)(&user) converts between pointers to the two struct
		// types, and pairs their fields the same way. So does P(&user) with
		// P ~*snapshot, for every struct in the type set of P
		// (implicitfield.Sets.Conversion). A guessed set only marks more.
		holders, _ := c.typeSets.Conversion(t)
		for _, h := range holders {
			for field := range h.Underlying().(*types.Struct).Fields() {
				f := origin(field)
				target, tracked := c.byObj[f]
				if tracked && target.file.key() != fi.key() {
					reach(f, fi.isTest())
				}
			}
		}
	}
	// Every collected file is one of pass.Files, so each has a cursor.
	cursors := make(map[*ast.File]inspector.Cursor)
	for fc := range pass.ResultOf[inspect.Analyzer].(*inspector.Inspector).Root().Children() {
		cursors[fc.Node().(*ast.File)] = fc
	}
	for _, fi := range c.files {
		for cur := range cursors[fi.file].Preorder((*ast.CallExpr)(nil)) {
			call := cur.Node().(*ast.CallExpr)
			if len(call.Args) != 1 {
				continue
			}
			tv, ok := pass.TypesInfo.Types[call.Fun]
			if !ok || !tv.IsType() {
				continue
			}
			src := pass.TypesInfo.Types[call.Args[0]]
			if types.Identical(tv.Type, src.Type) {
				continue
			}
			mark(tv.Type, fi)
			mark(src.Type, fi)
		}
	}
}

// checkSurplusDeclaration reports whether t is a declaration strict reports on
// its own, with the message, the fix, and the type whose finding settles it
// (see surplusDeclaration.settledBy).
//
//declscope:shared // report.go turns it into the finding it reports
func (c *collection) checkSurplusDeclaration(pass *analysis.Pass, opts Options, t *target) (string, *analysis.SuggestedFix, *target, bool) {
	if !opts.Surplus.ReportsDeclarations() {
		return "", nil, nil, false
	}
	if c.surplusDeclarations == nil {
		c.surplusDeclarations = c.computeSurplusDeclarations(pass, opts)
	}
	f, ok := c.surplusDeclarations[t]
	if !ok {
		return "", nil, nil, false
	}
	if !f.fixed {
		return f.msg, nil, f.settledBy, true
	}
	fix := analysis.SuggestedFix{
		Message:   fmt.Sprintf("add %s to %s", f.to.Directive(), t.name()),
		TextEdits: []analysis.TextEdit{c.directiveInsertion(pass, t, f.to, t.doc)},
	}
	return f.msg, &fix, f.settledBy, true
}

// surplusEnclosed reports whether t takes a scope wider than
// defaults.unexported, shared or shared(test), from a directive it did not
// write itself — its type's, its block's, or its file's — under the
// configuration in force.
//
// Four things each settle it the other way, and none of them is an enclosing
// directive's doing:
//
//   - An exported declaration is shared by exportedness alone.
//   - A declaration that states its own scope answers for itself. A redundant
//     //declscope:shared there is the unused rule's report, not this one.
//   - A declaration whose scope comes from defaults.unexported took no
//     directive.
//   - Under defaults.unexported: shared it would be shared with no
//     directive at all, so the directive widened nothing. A shared(test)
//     there narrows, and narrowing is not this rule's to judge.
//
// The last one reads the configuration, which the unused rule's binding
// test under loose deliberately does not. The two questions differ. That test
// decides whether a comment is unused under every configuration, because the
// comment outlives any one of them. This one asks whether the
// directive is what widened the declaration today. The fix binds under every
// configuration regardless: the enclosing directive fixes the scope the
// declaration would otherwise take, so a narrower directive under it differs.
func surplusEnclosed(opts Options, t *target) bool {
	if isExported(t.obj.Name()) || t.scope <= opts.Unexported {
		return false
	}
	// A scope wider than the default on an unexported name came from a
	// directive, so the level is never the default here.
	return t.enclosed()
}

// computeSurplusDeclarations judges each declaration under a directive that is
// otherwise in use. A directive nothing needs is loose's finding, reported
// once through the directive, and one finding per declaration under it would
// say the same thing again.
//
// Declarations are judged per anchor, never per name. var a, b and a, b int
// are one entry each, and the only directive that can narrow b is one written
// above it, which narrows a too. So the entry is reported only when every name
// in it is: a report on b alone could be cleared only by splitting the
// declaration, which is the author's call. Each name still gets its own
// diagnostic, so that a baseline or an ignore can name it, and the first
// carries the one fix.
//
// A type is judged with what it contains. Narrowing it narrows every member
// that takes its scope through it, so a type is reported only when each such
// member is unexported and unreached as well, and those members are then not
// reported again: the type's fix settles them.
func (c *collection) computeSurplusDeclarations(pass *analysis.Pass, opts Options) map[*target]surplusDeclaration {
	out := make(map[*target]surplusDeclaration)
	s := c.surplusJudged(pass, opts)
	if s.blind {
		return out
	}
	inheriting := make(map[types.Object][]*target)
	for _, t := range c.targets {
		if t.contained && t.boundAt != boundAtDecl {
			inheriting[t.ownerObj] = append(inheriting[t.ownerObj], t)
		}
	}
	// A declaration the boundary fix moves off its enclosing shared(test)
	// is judged by none of it: not on its own, and not with its type.
	leaving := c.surplusLeaving(pass, opts)
	// need is the narrowest scope that admits every use of t, and for a type
	// every use of each member that takes its scope through it: narrowing
	// the type narrows them too. An exported member is shared by its
	// exportedness, which the type's scope must not narrow.
	need := func(t *target) scope.Scope {
		n := s.needs(c, t)
		if t.kind != kindType {
			return n
		}
		for _, m := range inheriting[t.obj] {
			if leaving[m] {
				continue
			}
			if isExported(m.obj.Name()) {
				return scope.Shared
			}
			n = max(n, s.needs(c, m))
		}
		return n
	}
	wide := func(t *target) bool {
		return surplusEnclosed(opts, t) && !leaving[t] && !s.fired[t.boundBy.ScopePos] &&
			need(t) < t.scope && !t.namedByToolchain(pass.Pkg)
	}

	// An entry is reported when every name in it is, and its fix states the
	// narrowest scope that admits every use of each name: one directive
	// above the line reaches them all.
	to := make(map[*target]scope.Scope)
	var groups [][]*target
	for _, names := range surplusEntries(c.targets) {
		if slices.ContainsFunc(names, func(t *target) bool { return !wide(t) }) {
			continue
		}
		groups = append(groups, names)
		entry := scope.Private
		for _, t := range names {
			entry = max(entry, need(t))
		}
		for _, t := range names {
			to[t] = entry
		}
	}

	// Members of a reported type that its fix gives the scope they need are
	// settled by it, and join what the run moves. They stay findings, marked
	// with the type: a baseline that absorbs the type's finding offers no fix
	// to settle them, and a member added since must then be reported in its
	// own right. A member that needs less than the type's new scope keeps its
	// own fix, which narrows it beneath the type.
	moved := c.boundaryFindingEnclosedWidenings(pass, opts)
	settledBy := make(map[*target]*target)
	for _, names := range groups {
		for _, t := range names {
			moved[t] = to[t]
			for _, m := range inheriting[t.obj] {
				if _, own := to[m]; !own {
					moved[m] = to[t]
				}
			}
		}
		if owner, ok := c.byObj[names[0].ownerObj]; ok && names[0].contained {
			if ownerTo, reported := to[owner]; reported && ownerTo == to[names[0]] {
				for _, t := range names {
					settledBy[t] = owner
				}
			}
		}
	}

	// A directive that decides something today and would decide nothing once
	// everything it widens is narrowed is one the fixes would leave unused,
	// and the unused rule would report what -fix had just written. Its
	// advice is to delete the directive, which no fix does, so what is under
	// it is reported without one.
	//
	// A directive that already decides nothing is already the unused rule's
	// report. Where narrowing under it would reword that report, as it does
	// for a block's, which names each spec that takes its scope, the fix is
	// withheld too: the advice there is the same deletion. A type's report
	// names the type and never its fields, so narrowing a field leaves it
	// reading the same, and the fix is offered.
	boundBefore, boundAfter := make(map[token.Pos]bool), make(map[token.Pos]bool)
	for _, t := range c.targets {
		if !t.decided {
			continue
		}
		boundBefore[t.boundBy.ScopePos] = true
		if _, isMoved := moved[t]; !isMoved {
			boundAfter[t.boundBy.ScopePos] = true
		}
	}
	reworded := make(map[token.Pos]bool)
	for _, names := range groups {
		pos := names[0].boundBy.ScopePos
		if _, seen := reworded[pos]; !seen && !boundBefore[pos] {
			reworded[pos] = c.rewordedAtScopeSite(opts, names[0].boundBy, moved)
		}
		fixed := boundAfter[pos] || !boundBefore[pos] && !reworded[pos]
		// Narrowing a type also decides what its members' own directives
		// bind. A member's directive naming the type's new scope binds only
		// while the type is wider, so the narrowed type would leave it
		// binding nothing, and the unused rule would report what -fix had
		// just made redundant. The directive records the author's decision,
		// so the fix is withheld rather than deleting it, and the report
		// stays.
		if names[0].kind == kindType && c.unboundAtScopeSite(opts, names[0], to[names[0]]) {
			fixed = false
		}
		for i, t := range names {
			out[t] = surplusDeclaration{msg: surplusDeclarationMessage(t, to[t]), to: to[t], fixed: fixed && i == 0, settledBy: settledBy[t]}
		}
	}
	return out
}

// surplusDeclarationMessage names the level that supplied the scope, as the
// boundary report does, and claims only what the analysis did: it saw no use,
// or none outside a test file.
func surplusDeclarationMessage(t *target, need scope.Scope) string {
	d := t.scope.Directive()
	var from string
	switch t.boundAt {
	case boundAtFile:
		from = "the file's " + d
	case boundAtContainer:
		from = d + " on " + t.owner
	default:
		from = "the " + d + " on its block"
	}
	if need == scope.Private {
		return fmt.Sprintf("%s %s takes %s scope from %s, but no use from another namespace is visible to declscope",
			t.kind, t.name(), t.scope, from)
	}
	return fmt.Sprintf("%s %s takes %s scope from %s, but %s",
		t.kind, t.name(), t.scope, from, surplusReason(need))
}

// surplusNarrowedByTypeFix names the members a boundary fix on typ has to
// narrow in the same edit, under strict.
//
// That fix writes //declscope:shared on a type that took its private scope
// from defaults.unexported, and the directive reaches every member. A member
// no other namespace reads would then be exactly what strict reports, so the
// run would end with a diagnostic it did not start with. The answer is the one
// the two rules agree on: the type widens, and each such member is narrowed.
//
// The judgment is the one computeSurplusDeclarations would make of the fixed
// source, predicted from this one. The type's new directive decides for the
// type itself, which is unexported, so it can never be left binding nothing,
// and the type crosses, so loose can never condemn it. What is left is the
// per-entry test, and an ignore the author already wrote for this rule, which
// is consulted without being marked used: nothing in this run is silenced by
// it.
//
//declscope:shared // finding.go's boundary fix on a type asks it
func (c *collection) surplusNarrowedByTypeFix(pass *analysis.Pass, opts Options, typ *target, to scope.Scope) []surplusNarrowing {
	if !opts.Surplus.ReportsDeclarations() || opts.Unexported != scope.Private {
		return nil
	}
	s := c.surplusJudged(pass, opts)
	if s.blind {
		return nil
	}
	if c.surplusMembers == nil {
		c.surplusMembers = make(map[types.Object][]*target)
		for _, t := range c.targets {
			if t.contained {
				c.surplusMembers[t.ownerObj] = append(c.surplusMembers[t.ownerObj], t)
			}
		}
	}
	wide := func(t *target) bool {
		return !isExported(t.obj.Name()) && t.boundAt != boundAtDecl &&
			s.needs(c, t) < to && !c.ignoreWouldSilence(t, rule.Surplus)
	}
	var out []surplusNarrowing
	for _, names := range surplusEntries(c.surplusMembers[typ.obj]) {
		if slices.ContainsFunc(names, func(t *target) bool { return !wide(t) }) {
			continue
		}
		entry := scope.Private
		for _, t := range names {
			entry = max(entry, s.needs(c, t))
		}
		out = append(out, surplusNarrowing{t: names[0], to: entry})
	}
	return out
}

// surplusNarrowing is one member a type's boundary fix narrows, and the
// scope it states on it.
type surplusNarrowing struct {
	//declscope:shared // finding.go writes the directive above it
	t *target
	//declscope:shared // finding.go writes this scope
	to scope.Scope
}

// surplusEntries groups targets by anchor, in the order each anchor is first
// seen. An entry is what one directive written above it would reach: var a, b
// is one entry, and so is a, b int.
func surplusEntries(targets []*target) [][]*target {
	var entries [][]*target
	at := make(map[token.Pos]int)
	for _, t := range targets {
		i, seen := at[t.anchor]
		if !seen {
			i = len(entries)
			at[t.anchor] = i
			entries = append(entries, nil)
		}
		entries[i] = append(entries[i], t)
	}
	return entries
}
