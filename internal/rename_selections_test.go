// The tests here hold selectionsFree (through safeToRename and renameFix) to
// the real Go type checker and a reference oracle over both
// deterministic guard cases and randomized embedding DAGs (property-based
// tests): value and pointer embeddings, type alias embeddings, embedded type
// aliases, embedded interfaces, anonymous struct holders, value and pointer
// receivers, ambiguous sibling promotions, real selector/keyed-literal uses,
// and interfaces asking for the old or new name.
//
//declscope:namespace rename

package internal

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"pgregory.net/rapid"
)

// renameSelectionChance returns true with probability approximately num/denom
// (quantized to 1/128) using unbiased rapid.Bool draws so rapid's small-integer
// bias does not skew DAG shapes, while shrinking toward false.
func renameSelectionChance(t *rapid.T, num, denom int) bool {
	const bits = 7
	var u int
	for range bits {
		u <<= 1
		if rapid.Bool().Draw(t, "") {
			u |= 1
		}
	}
	return u*denom >= (denom-num)<<bits
}

type renameSelectionKind int

const (
	renameSelectionMethod renameSelectionKind = iota
	renameSelectionEmbedded
	renameSelectionEmbeddedAlias
)

type renameSelectionPkg struct {
	kind        renameSelectionKind
	methodOwner string // receiver type name when kind == renameSelectionMethod
	src         string
	namedTypes  []string // named struct types (besides stale)
	hasAnon     bool
	hasAlias    bool // whether an alias embedding was emitted
	hasPtr      bool // whether a pointer embedding or pointer receiver was emitted
	hasStale    bool // whether a named type "stale" exists
	hasIOld     bool
	hasINew     bool
	ifaces      []string
}

type renameUseKind int

const (
	renameUseSelector renameUseKind = iota
	renameUseKeyVal
)

// renameUseExpectation records one emitted selector expression or keyed
// composite literal in useSelectors(), pinned by line number.
type renameUseExpectation struct {
	line         int
	kind         renameUseKind
	origName     string
	origDeclLine int
	renamed      bool
}

// GoString renders the generated package for rapid failure logs.
func (p renameSelectionPkg) GoString() string {
	return p.src
}

// genRenameSelectionPkg builds a compiling Go package with a random embedding
// DAG of structs, optional type aliases, pointer embeddings, anonymous struct
// holders, fields, value/pointer-receiver methods, and interfaces, targeting a
// single unexported member ("stale") to rename to "fresh".
func genRenameSelectionPkg(t *rapid.T) renameSelectionPkg {
	var out renameSelectionPkg
	n := rapid.IntRange(3, 6).Draw(t, "numTypes") // 3..6 named structs t0..t{n-1}
	out.namedTypes = make([]string, n)
	for i := range n {
		out.namedTypes[i] = fmt.Sprintf("t%d", i)
	}

	out.kind = rapid.SampledFrom([]renameSelectionKind{
		renameSelectionMethod,
		renameSelectionEmbedded,
		renameSelectionEmbeddedAlias,
	}).Draw(t, "kind")
	out.hasStale = out.kind == renameSelectionEmbedded

	fields := make([][]string, n)
	depth0 := make([]map[string]bool, n)
	for i := range n {
		depth0[i] = map[string]bool{}
	}
	var decls []string

	// Optional type aliases a{i} = t{i} so embeddings can go through aliases.
	aliases := make([]bool, n)
	for i := range n - 1 {
		if renameSelectionChance(t, 1, 3) {
			aliases[i] = true
			decls = append(decls, fmt.Sprintf("type a%d = t%d", i, i))
		}
	}

	// Build a DAG: each t{i} may embed earlier t{j} (j < i) by value, pointer, or alias.
	for i := 1; i < n; i++ {
		for j := range i {
			if !renameSelectionChance(t, 1, 3) {
				continue
			}
			useAlias := aliases[j] && rapid.Bool().Draw(t, "embedAlias")
			usePtr := renameSelectionChance(t, 1, 3)
			name := fmt.Sprintf("t%d", j)
			if useAlias {
				name = fmt.Sprintf("a%d", j)
				out.hasAlias = true
			}
			if depth0[i][name] {
				continue
			}
			depth0[i][name] = true
			if usePtr {
				fields[i] = append(fields[i], "*"+name)
				out.hasPtr = true
			} else {
				fields[i] = append(fields[i], name)
			}
		}
	}

	// Declare the target "stale".
	switch out.kind {
	case renameSelectionMethod:
		owner := rapid.IntRange(0, n-1).Draw(t, "methodOwner")
		out.methodOwner = fmt.Sprintf("t%d", owner)
		depth0[owner]["stale"] = true
		if renameSelectionChance(t, 1, 3) {
			decls = append(decls, fmt.Sprintf("func (*t%d) stale() {}", owner))
			out.hasPtr = true
		} else {
			decls = append(decls, fmt.Sprintf("func (t%d) stale() {}", owner))
		}
	case renameSelectionEmbedded:
		decls = append(decls, "type stale struct{}")
		// Optionally declare an alias to stale so some embedders spell it via the alias.
		hasStaleAlias := renameSelectionChance(t, 1, 3)
		if hasStaleAlias {
			decls = append(decls, "type staleAlias = stale")
		}
		embedded := false
		for i := range n {
			if renameSelectionChance(t, 1, 3) {
				depth0[i]["stale"] = true
				if renameSelectionChance(t, 1, 3) {
					fields[i] = append(fields[i], "*stale")
					out.hasPtr = true
				} else {
					fields[i] = append(fields[i], "stale")
				}
				embedded = true
			} else if hasStaleAlias && rapid.Bool().Draw(t, "embedStaleAlias") {
				depth0[i]["staleAlias"] = true
				fields[i] = append(fields[i], "staleAlias")
				out.hasAlias = true
			}
		}
		if !embedded && renameSelectionChance(t, 3, 4) {
			k := rapid.IntRange(0, n-1).Draw(t, "forceEmbedTarget")
			depth0[k]["stale"] = true
			fields[k] = append(fields[k], "stale")
		}
	case renameSelectionEmbeddedAlias:
		aliasBase := rapid.IntRange(0, n-2).Draw(t, "aliasBase")
		decls = append(decls, fmt.Sprintf("type stale = t%d", aliasBase))
		out.hasAlias = true
		embedded := false
		for i := aliasBase + 1; i < n; i++ {
			if rapid.Bool().Draw(t, "embedAliasStale") {
				depth0[i]["stale"] = true
				if renameSelectionChance(t, 1, 3) {
					fields[i] = append(fields[i], "*stale")
					out.hasPtr = true
				} else {
					fields[i] = append(fields[i], "stale")
				}
				embedded = true
			}
		}
		if !embedded {
			k := rapid.IntRange(aliasBase+1, n-1).Draw(t, "forceEmbedAliasTarget")
			depth0[k]["stale"] = true
			fields[k] = append(fields[k], "stale")
		}
	}

	// Extra "stale" and "fresh" fields or methods on random types in the DAG.
	extra := rapid.IntRange(1, 4).Draw(t, "extraCount")
	for range extra {
		k := rapid.IntRange(0, n-1).Draw(t, "extraOwner")
		name := rapid.SampledFrom([]string{"fresh", "stale"}).Draw(t, "extraName")
		if depth0[k][name] {
			continue
		}
		depth0[k][name] = true
		switch rapid.IntRange(0, 2).Draw(t, "extraKind") {
		case 0:
			fields[k] = append(fields[k], name+" int")
		case 1:
			decls = append(decls, fmt.Sprintf("func (t%d) %s() {}", k, name))
		default:
			decls = append(decls, fmt.Sprintf("func (*t%d) %s() {}", k, name))
			out.hasPtr = true
		}
	}

	// Optional interfaces asking for stale and/or fresh.
	if renameSelectionChance(t, 1, 3) {
		decls = append(decls, "type iOld interface{ stale() }")
		out.hasIOld = true
		out.ifaces = append(out.ifaces, "iOld")
		if renameSelectionChance(t, 1, 3) {
			k := rapid.IntRange(0, n-1).Draw(t, "embedIOldOwner")
			if !depth0[k]["iOld"] {
				depth0[k]["iOld"] = true
				fields[k] = append(fields[k], "iOld")
			}
		}
	}
	if renameSelectionChance(t, 1, 3) {
		decls = append(decls, "type iNew interface{ fresh() }")
		out.hasINew = true
		out.ifaces = append(out.ifaces, "iNew")
		if renameSelectionChance(t, 1, 3) {
			k := rapid.IntRange(0, n-1).Draw(t, "embedINewOwner")
			if !depth0[k]["iNew"] {
				depth0[k]["iNew"] = true
				fields[k] = append(fields[k], "iNew")
			}
		}
	}

	// Emit each struct with one field per line so line numbers uniquely identify declarations.
	for i := range n {
		var b strings.Builder
		fmt.Fprintf(&b, "type t%d struct {\n", i)
		for _, f := range fields[i] {
			fmt.Fprintf(&b, "\t%s\n", f)
		}
		b.WriteString("}")
		decls = append(decls, b.String())
	}

	// Optionally emit an anonymous struct variable embedding 1..2 structs.
	if renameSelectionChance(t, 1, 3) {
		out.hasAnon = true
		anonDepth0 := map[string]bool{}
		var b strings.Builder
		b.WriteString("var anon = struct {\n")
		picks := rapid.IntRange(1, 2).Draw(t, "anonPicks")
		for range picks {
			k := rapid.IntRange(0, n-1).Draw(t, "anonEmbed")
			name := fmt.Sprintf("t%d", k)
			if anonDepth0[name] {
				continue
			}
			anonDepth0[name] = true
			if renameSelectionChance(t, 1, 3) {
				fmt.Fprintf(&b, "\t*%s\n", name)
				out.hasPtr = true
			} else {
				fmt.Fprintf(&b, "\t%s\n", name)
			}
		}
		if out.kind == renameSelectionEmbedded && renameSelectionChance(t, 1, 3) && !anonDepth0["stale"] {
			anonDepth0["stale"] = true
			b.WriteString("\tstale\n")
		}
		if renameSelectionChance(t, 1, 3) && !anonDepth0["fresh"] {
			anonDepth0["fresh"] = true
			b.WriteString("\tfresh int\n")
		}
		b.WriteString("}{}")
		decls = append(decls, b.String())
	}

	out.src = "package p\n\n" + strings.Join(decls, "\n\n") + "\n"
	return out
}

// enrichRenameSelectorUses type-checks spec.src, discovers every unambiguous
// "stale" and "fresh" selection across all named structs and anon, and appends
// a useSelectors() function exercising direct/promoted method calls, method
// values, method expressions, embedded/plain field selections, and keyed
// composite literals so renameFix actually rewrites live references.
func enrichRenameSelectorUses(t rapid.TB, spec renameSelectionPkg) (renameSelectionPkg, []renameUseExpectation) {
	t.Helper()
	fset, pkg, _, _, err := checkRenameSource(spec.src)
	if err != nil {
		t.Fatalf("base package failed to type-check: %v\n%s", err, spec.src)
	}

	// Find the target object in the base package.
	var targetObj types.Object
	switch spec.kind {
	case renameSelectionMethod:
		for _, name := range spec.namedTypes {
			if spec.methodOwner != "" && name != spec.methodOwner {
				continue
			}
			named := pkg.Scope().Lookup(name).Type().(*types.Named)
			for fn := range named.Methods() {
				if fn.Name() == "stale" {
					targetObj = fn
					break
				}
			}
			if targetObj != nil {
				break
			}
		}
	default:
		targetObj = pkg.Scope().Lookup("stale")
	}
	if targetObj == nil {
		t.Fatalf("base package has no stale target\n%s", spec.src)
	}

	isRenamed := func(obj types.Object) bool {
		if spec.kind == renameSelectionMethod {
			return obj == targetObj
		}
		return embeddedTypeName(obj) == targetObj
	}

	type holderEntry struct {
		name   string
		typ    types.Type
		isAnon bool
	}
	var holders []holderEntry
	for _, name := range spec.namedTypes {
		holders = append(holders, holderEntry{name: name, typ: pkg.Scope().Lookup(name).Type()})
	}
	if spec.hasAnon {
		holders = append(holders, holderEntry{name: "anon", typ: pkg.Scope().Lookup("anon").Type(), isAnon: true})
	}

	var body []string
	var exps []renameUseExpectation
	baseLines := strings.Count(spec.src, "\n")
	// Next line number after "\nfunc useSelectors() {\n".
	nextLine := baseLines + 3
	emit := func(stmt string, exp *renameUseExpectation) {
		body = append(body, "\t"+stmt)
		if exp != nil {
			exp.line = nextLine
			exps = append(exps, *exp)
		}
		nextLine++
	}

	varIdx := 0
	for _, h := range holders {
		for _, selName := range []string{"stale", "fresh"} {
			obj, idx, _ := types.LookupFieldOrMethod(h.typ, true, pkg, selName)
			if obj == nil {
				continue
			}
			declLine := fset.PositionFor(obj.Pos(), false).Line
			ren := selName == "stale" && isRenamed(obj)

			switch v := obj.(type) {
			case *types.Func:
				if h.isAnon {
					emit(fmt.Sprintf("anon.%s()", selName), &renameUseExpectation{
						kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
					})
					emit(fmt.Sprintf("_ = anon.%s", selName), &renameUseExpectation{
						kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
					})
				} else {
					vn := fmt.Sprintf("v%d", varIdx)
					varIdx++
					emit(fmt.Sprintf("var %s %s", vn, h.name), nil)
					emit(fmt.Sprintf("%s.%s()", vn, selName), &renameUseExpectation{
						kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
					})
					emit(fmt.Sprintf("_ = %s.%s", vn, selName), &renameUseExpectation{
						kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
					})
					// Value method expression when addressable=false also resolves to the same method.
					if valObj, _, _ := types.LookupFieldOrMethod(h.typ, false, pkg, selName); valObj == obj {
						emit(fmt.Sprintf("_ = (%s).%s", h.name, selName), &renameUseExpectation{
							kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
						})
					}
					// Pointer method expression when *T resolves to the same method.
					if ptrObj, _, _ := types.LookupFieldOrMethod(types.NewPointer(h.typ), false, pkg, selName); ptrObj == obj {
						emit(fmt.Sprintf("_ = (*%s).%s", h.name, selName), &renameUseExpectation{
							kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
						})
					}
				}
			case *types.Var:
				if h.isAnon {
					emit(fmt.Sprintf("_ = anon.%s", selName), &renameUseExpectation{
						kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
					})
				} else {
					vn := fmt.Sprintf("v%d", varIdx)
					varIdx++
					emit(fmt.Sprintf("var %s %s", vn, h.name), nil)
					emit(fmt.Sprintf("_ = %s.%s", vn, selName), &renameUseExpectation{
						kind: renameUseSelector, origName: selName, origDeclLine: declLine, renamed: ren,
					})
					// Keyed composite literal for depth-0 fields.
					if len(idx) == 1 {
						switch ft := v.Type().(type) {
						case *types.Basic:
							emit(fmt.Sprintf("_ = %s{%s: 0}", h.name, selName), &renameUseExpectation{
								kind: renameUseKeyVal, origName: selName, origDeclLine: declLine, renamed: ren,
							})
						case *types.Pointer:
							emit(fmt.Sprintf("_ = %s{%s: nil}", h.name, selName), &renameUseExpectation{
								kind: renameUseKeyVal, origName: selName, origDeclLine: declLine, renamed: ren,
							})
						case *types.Named:
							z := fmt.Sprintf("z%d", varIdx)
							varIdx++
							emit(fmt.Sprintf("var %s %s", z, ft.Obj().Name()), nil)
							emit(fmt.Sprintf("_ = %s{%s: %s}", h.name, selName, z), &renameUseExpectation{
								kind: renameUseKeyVal, origName: selName, origDeclLine: declLine, renamed: ren,
							})
						case *types.Alias:
							z := fmt.Sprintf("z%d", varIdx)
							varIdx++
							emit(fmt.Sprintf("var %s %s", z, ft.Obj().Name()), nil)
							emit(fmt.Sprintf("_ = %s{%s: %s}", h.name, selName, z), &renameUseExpectation{
								kind: renameUseKeyVal, origName: selName, origDeclLine: declLine, renamed: ren,
							})
						}
					}
				}
			}
		}
	}

	if len(body) > 0 {
		spec.src = spec.src + "\nfunc useSelectors() {\n" + strings.Join(body, "\n") + "\n}\n"
	}
	return spec, exps
}

// expectedRenameSelectionsFree computes the guard verdict directly from go/types
// without calling selectionsFree, gatherTyped, indexHolders, or selects. It
// states the same rule a second time, so agreeing with it shows the code does
// what the rule says, not that the rule withholds nothing it need not.
// Soundness is checked separately: verifyRenameSelectionsSoundness type-checks
// every offered fix.
func expectedRenameSelectionsFree(pass *analysis.Pass, tg *target, newName string) bool {
	asked := map[string]bool{}
	addIface := func(iface *types.Interface) {
		for fn := range iface.Methods() {
			asked[fn.Name()] = true
		}
	}
	var allTypes []types.Type
	seenType := map[types.Type]bool{}
	addType := func(t types.Type) {
		if !seenType[t] {
			seenType[t] = true
			allTypes = append(allTypes, t)
		}
	}
	for _, obj := range pass.TypesInfo.Defs {
		tn, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}
		if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
			addIface(iface)
			continue
		}
		addType(tn.Type())
	}
	for _, tv := range pass.TypesInfo.Types {
		switch u := types.Unalias(tv.Type).(type) {
		case *types.Interface:
			addIface(u)
		case *types.Struct:
			addType(u)
		}
	}

	selectsNew := func(t types.Type) bool {
		found, index, _ := types.LookupFieldOrMethod(t, true, pass.Pkg, newName)
		return found != nil || index != nil
	}

	var embedsNamed func(t types.Type, want *types.Named, seen map[types.Type]bool) bool
	embedsNamed = func(t types.Type, want *types.Named, seen map[types.Type]bool) bool {
		u := types.Unalias(t)
		if ptr, ok := u.(*types.Pointer); ok {
			u = types.Unalias(ptr.Elem())
		}
		if named, ok := u.(*types.Named); ok {
			u = named.Origin()
		}
		if seen[u] {
			return false
		}
		seen[u] = true
		st, ok := u.Underlying().(*types.Struct)
		if !ok {
			return false
		}
		for f := range st.Fields() {
			if !f.Embedded() {
				continue
			}
			ft := types.Unalias(f.Type())
			if ptr, ok := ft.(*types.Pointer); ok {
				ft = types.Unalias(ptr.Elem())
			}
			if named, ok := ft.(*types.Named); ok && named.Origin() == want {
				return true
			}
			if embedsNamed(f.Type(), want, seen) {
				return true
			}
		}
		return false
	}

	var embedsSpelled func(t types.Type, want *types.TypeName, seen map[types.Type]bool) bool
	embedsSpelled = func(t types.Type, want *types.TypeName, seen map[types.Type]bool) bool {
		u := types.Unalias(t)
		if ptr, ok := u.(*types.Pointer); ok {
			u = types.Unalias(ptr.Elem())
		}
		if named, ok := u.(*types.Named); ok {
			u = named.Origin()
		}
		if seen[u] {
			return false
		}
		seen[u] = true
		st, ok := u.Underlying().(*types.Struct)
		if !ok {
			return false
		}
		for f := range st.Fields() {
			if !f.Embedded() {
				continue
			}
			ft := f.Type()
			if ptr, ok := ft.(*types.Pointer); ok {
				ft = ptr.Elem()
			}
			switch ft := ft.(type) {
			case *types.Named:
				if ft.Origin().Obj() == want {
					return true
				}
			case *types.Alias:
				if ft.Obj() == want {
					return true
				}
			}
			if embedsSpelled(f.Type(), want, seen) {
				return true
			}
		}
		return false
	}

	switch obj := tg.obj.(type) {
	case *types.Func:
		recv := obj.Signature().Recv()
		if recv == nil {
			return true
		}
		if asked[obj.Name()] || asked[newName] {
			return false
		}
		rt := types.Unalias(recv.Type())
		if ptr, ok := rt.(*types.Pointer); ok {
			rt = types.Unalias(ptr.Elem())
		}
		owner, ok := rt.(*types.Named)
		if !ok {
			return false
		}
		owner = owner.Origin()
		if selectsNew(owner) {
			return false
		}
		for _, typ := range allTypes {
			if embedsNamed(typ, owner, map[types.Type]bool{}) && selectsNew(typ) {
				return false
			}
		}
		return true
	case *types.TypeName:
		var holders []types.Type
		for _, typ := range allTypes {
			if embedsSpelled(typ, obj, map[types.Type]bool{}) {
				holders = append(holders, typ)
			}
		}
		if len(holders) > 0 && asked[obj.Name()] {
			return false
		}
		for _, typ := range holders {
			if selectsNew(typ) {
				return false
			}
		}
		return true
	default:
		return true
	}
}

// applyRenameTextEdits applies a single-file renameFix edit set to src.
func applyRenameTextEdits(t rapid.TB, fset *token.FileSet, src string, edits []analysis.TextEdit) string {
	t.Helper()
	type span struct {
		start, end int
		text       string
	}
	spans := make([]span, 0, len(edits))
	for _, e := range edits {
		s := fset.PositionFor(e.Pos, false).Offset
		end := fset.PositionFor(e.End, false).Offset
		spans = append(spans, span{start: s, end: end, text: string(e.NewText)})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(b.start, a.start) })
	out := src
	for _, sp := range spans {
		if sp.start < 0 || sp.end > len(out) || sp.start > sp.end {
			t.Fatalf("invalid edit span [%d:%d] on len %d", sp.start, sp.end, len(out))
		}
		out = out[:sp.start] + sp.text + out[sp.end:]
	}
	return out
}

// checkRenameSource parses and type-checks src in memory, returning AST and
// types.Info so emitted selector uses can be inspected directly.
func checkRenameSource(src string) (*token.FileSet, *types.Package, *ast.File, *types.Info, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.ParseComments)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{f}, info)
	return fset, pkg, f, info, err
}

// findRenameTarget finds the "stale" target of the requested kind (and owner
// when methodOwner is set) in c.
func findRenameTarget(t rapid.TB, c *collection, spec renameSelectionPkg) *target {
	t.Helper()
	for _, tg := range c.targets {
		switch obj := tg.obj.(type) {
		case *types.Func:
			if spec.kind == renameSelectionMethod && obj.Name() == "stale" && obj.Signature().Recv() != nil {
				if spec.methodOwner == "" || namedOriginForRename(obj.Signature().Recv().Type()).Obj().Name() == spec.methodOwner {
					return tg
				}
			}
		case *types.TypeName:
			if spec.kind != renameSelectionMethod && obj.Name() == "stale" {
				return tg
			}
		}
	}
	t.Fatal("stale target not found")
	return nil
}

// isRenamedSelection reports whether obj in the pre-rename package is the
// renamed member itself (the method, or an embedded field spelled with the
// renamed type/alias name).
func isRenamedSelection(kind renameSelectionKind, tg *target, obj types.Object) bool {
	if obj == nil {
		return false
	}
	if kind == renameSelectionMethod {
		return obj == tg.obj
	}
	return embeddedTypeName(obj) == tg.obj
}

// verifyRenameSelectionsSoundness asserts that applying fix to src leaves the
// package compiling, preserves every emitted selector/keyed-literal use (both
// AST spelling and types.Info.Selections / Uses), preserves every
// LookupFieldOrMethod result across T and *T, and preserves every interface
// satisfaction across all value and pointer types of the package.
func verifyRenameSelectionsSoundness(
	t rapid.TB,
	label string,
	spec renameSelectionPkg,
	exps []renameUseExpectation,
	pass *analysis.Pass,
	tg *target,
	fix analysis.SuggestedFix,
) {
	t.Helper()
	afterSrc := applyRenameTextEdits(t, pass.Fset, spec.src, fix.TextEdits)
	afterFset, afterPkg, afterFile, afterInfo, err := checkRenameSource(afterSrc)
	if err != nil {
		t.Fatalf("%s: renamed package failed to type-check: %v\n--- before ---\n%s\n--- after ---\n%s",
			label, err, spec.src, afterSrc)
	}

	lineBefore := func(o types.Object) int { return pass.Fset.PositionFor(o.Pos(), false).Line }
	lineAfter := func(o types.Object) int { return afterFset.PositionFor(o.Pos(), false).Line }

	// 1. Verify every emitted selector expression and keyed composite literal in useSelectors().
	beforeSelByLine := map[int]*ast.SelectorExpr{}
	beforeKVByLine := map[int]*ast.KeyValueExpr{}
	for _, f := range pass.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				beforeSelByLine[pass.Fset.PositionFor(n.Sel.Pos(), false).Line] = n
			case *ast.KeyValueExpr:
				beforeKVByLine[pass.Fset.PositionFor(n.Key.Pos(), false).Line] = n
			}
			return true
		})
	}
	afterSelByLine := map[int]*ast.SelectorExpr{}
	afterKVByLine := map[int]*ast.KeyValueExpr{}
	ast.Inspect(afterFile, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			afterSelByLine[afterFset.PositionFor(n.Sel.Pos(), false).Line] = n
		case *ast.KeyValueExpr:
			afterKVByLine[afterFset.PositionFor(n.Key.Pos(), false).Line] = n
		}
		return true
	})

	for _, exp := range exps {
		wantName := exp.origName
		if exp.renamed {
			wantName = "fresh"
		}
		switch exp.kind {
		case renameUseSelector:
			bSel := beforeSelByLine[exp.line]
			aSel := afterSelByLine[exp.line]
			if bSel == nil || aSel == nil {
				t.Fatalf("%s: missing selector at line %d\n--- before ---\n%s\n--- after ---\n%s", label, exp.line, spec.src, afterSrc)
			}
			if aSel.Sel.Name != wantName {
				t.Fatalf("%s: line %d selector spelling = %q, want %q\n--- before ---\n%s\n--- after ---\n%s",
					label, exp.line, aSel.Sel.Name, wantName, spec.src, afterSrc)
			}
			bInfoSel := pass.TypesInfo.Selections[bSel]
			aInfoSel := afterInfo.Selections[aSel]
			if bInfoSel == nil || aInfoSel == nil {
				t.Fatalf("%s: line %d missing types.Selection (before=%v, after=%v)\n--- after ---\n%s",
					label, exp.line, bInfoSel, aInfoSel, afterSrc)
			}
			if aInfoSel.Kind() != bInfoSel.Kind() ||
				aInfoSel.Indirect() != bInfoSel.Indirect() ||
				!slices.Equal(aInfoSel.Index(), bInfoSel.Index()) ||
				lineAfter(aInfoSel.Obj()) != exp.origDeclLine {
				t.Fatalf("%s: line %d selection changed from (kind=%v, line=%d, idx=%v, ind=%v) to (kind=%v, line=%d, idx=%v, ind=%v)\n--- before ---\n%s\n--- after ---\n%s",
					label, exp.line,
					bInfoSel.Kind(), exp.origDeclLine, bInfoSel.Index(), bInfoSel.Indirect(),
					aInfoSel.Kind(), lineAfter(aInfoSel.Obj()), aInfoSel.Index(), aInfoSel.Indirect(),
					spec.src, afterSrc)
			}
		case renameUseKeyVal:
			aKV := afterKVByLine[exp.line]
			if aKV == nil {
				t.Fatalf("%s: missing keyed composite literal at line %d\n--- after ---\n%s", label, exp.line, afterSrc)
			}
			keyID, ok := aKV.Key.(*ast.Ident)
			if !ok || keyID.Name != wantName {
				t.Fatalf("%s: line %d keyed literal key = %v, want %q\n--- after ---\n%s", label, exp.line, aKV.Key, wantName, afterSrc)
			}
			aObj := afterInfo.Uses[keyID]
			if aObj == nil || lineAfter(aObj) != exp.origDeclLine {
				t.Fatalf("%s: line %d keyed literal resolved to %v, want decl line %d\n--- after ---\n%s",
					label, exp.line, aObj, exp.origDeclLine, afterSrc)
			}
		}
	}

	// 2. Verify every LookupFieldOrMethod and types.Implements across all value and pointer types.
	type typePair struct {
		label  string
		before types.Type
		after  types.Type
	}
	var pairs []typePair
	for _, name := range spec.namedTypes {
		bObj := pass.Pkg.Scope().Lookup(name)
		aObj := afterPkg.Scope().Lookup(name)
		pairs = append(pairs, typePair{name, bObj.Type(), aObj.Type()})
	}
	if spec.hasStale {
		bObj := pass.Pkg.Scope().Lookup("stale")
		aObj := afterPkg.Scope().Lookup("fresh")
		pairs = append(pairs, typePair{"stale->fresh", bObj.Type(), aObj.Type()})
	}
	if spec.hasAnon {
		bObj := pass.Pkg.Scope().Lookup("anon")
		aObj := afterPkg.Scope().Lookup("anon")
		pairs = append(pairs, typePair{"anon", bObj.Type(), aObj.Type()})
	}

	checkLookup := func(holderLabel string, tBefore, tAfter types.Type, addr bool) {
		bOld, bOldIdx, bOldInd := types.LookupFieldOrMethod(tBefore, addr, pass.Pkg, "stale")
		aOld, aOldIdx, aOldInd := types.LookupFieldOrMethod(tAfter, addr, afterPkg, "stale")
		bNew, bNewIdx, bNewInd := types.LookupFieldOrMethod(tBefore, addr, pass.Pkg, "fresh")
		aNew, aNewIdx, aNewInd := types.LookupFieldOrMethod(tAfter, addr, afterPkg, "fresh")

		if bOld != nil {
			if isRenamedSelection(spec.kind, tg, bOld) {
				if aNew == nil || lineAfter(aNew) != lineBefore(bOld) || aNewInd != bOldInd || !slices.Equal(aNewIdx, bOldIdx) {
					t.Fatalf("%s: on %s (addr=%v), renamed selector stale -> fresh changed from (%v, line %d, idx %v, ind %v) to (%v, idx %v, ind %v)\n--- before ---\n%s\n--- after ---\n%s",
						label, holderLabel, addr, bOld, lineBefore(bOld), bOldIdx, bOldInd, aNew, aNewIdx, aNewInd, spec.src, afterSrc)
				}
			} else {
				if aOld == nil || lineAfter(aOld) != lineBefore(bOld) || aOldInd != bOldInd || !slices.Equal(aOldIdx, bOldIdx) {
					t.Fatalf("%s: on %s (addr=%v), untouched selector stale changed from (%v, line %d, idx %v, ind %v) to (%v, idx %v, ind %v)\n--- before ---\n%s\n--- after ---\n%s",
						label, holderLabel, addr, bOld, lineBefore(bOld), bOldIdx, bOldInd, aOld, aOldIdx, aOldInd, spec.src, afterSrc)
				}
			}
		}
		if bNew != nil {
			if aNew == nil || lineAfter(aNew) != lineBefore(bNew) || aNewInd != bNewInd || !slices.Equal(aNewIdx, bNewIdx) {
				t.Fatalf("%s: on %s (addr=%v), existing selector fresh changed from (%v, line %d, idx %v, ind %v) to (%v, idx %v, ind %v)\n--- before ---\n%s\n--- after ---\n%s",
					label, holderLabel, addr, bNew, lineBefore(bNew), bNewIdx, bNewInd, aNew, aNewIdx, aNewInd, spec.src, afterSrc)
			}
		}
	}

	for _, tp := range pairs {
		for _, addr := range []bool{false, true} {
			checkLookup(tp.label, tp.before, tp.after, addr)
			checkLookup("*"+tp.label, types.NewPointer(tp.before), types.NewPointer(tp.after), addr)
		}
		for _, iname := range spec.ifaces {
			bIface := pass.Pkg.Scope().Lookup(iname).Type().Underlying().(*types.Interface)
			aIface := afterPkg.Scope().Lookup(iname).Type().Underlying().(*types.Interface)
			if types.Implements(tp.before, bIface) != types.Implements(tp.after, aIface) {
				t.Fatalf("%s: %s implements %s changed from %v to %v\n--- before ---\n%s\n--- after ---\n%s",
					label, tp.label, iname, types.Implements(tp.before, bIface), types.Implements(tp.after, aIface), spec.src, afterSrc)
			}
			bPtr, aPtr := types.NewPointer(tp.before), types.NewPointer(tp.after)
			if types.Implements(bPtr, bIface) != types.Implements(aPtr, aIface) {
				t.Fatalf("%s: *%s implements %s changed from %v to %v\n--- before ---\n%s\n--- after ---\n%s",
					label, tp.label, iname, types.Implements(bPtr, bIface), types.Implements(aPtr, aIface), spec.src, afterSrc)
			}
		}
	}
}

// checkRenameSelectionCase runs safeToRename/renameFix against the oracle and
// verifies soundness whenever a rename is offered.
func checkRenameSelectionCase(t rapid.TB, dir, label string, raw renameSelectionPkg) (renameSelectionPkg, []renameUseExpectation, bool) {
	t.Helper()
	spec, exps := enrichRenameSelectorUses(t, raw)
	pass := fixturePass(t, dir, map[string]string{"a.go": spec.src}, []string{"a.go"})
	opts := DefaultOptions()
	c := collectFiles(pass, opts)
	c.collectTargets(pass, opts)
	c.collectRefs(pass)
	tg := findRenameTarget(t, c, spec)
	want := expectedRenameSelectionsFree(pass, tg, "fresh")
	fix, ok := c.renameFix(pass, tg, "fresh", "pbt")
	if ok != want {
		t.Fatalf("%s: renameFix offered = %v, oracle wants %v\n%s", label, ok, want, spec.src)
	}
	if ok {
		verifyRenameSelectionsSoundness(t, label, spec, exps, pass, tg, fix)
	}
	return spec, exps, ok
}

// TestRenameSelectionsPBT generates randomized Go embedding DAGs with live
// selector and keyed-literal uses, checks that safeToRename agrees with the
// reference oracle (which states the same rule a second time),
// and whenever a fix is offered, applies renameFix and verifies compilation,
// rewritten selector resolution, LookupFieldOrMethod, and types.Implements.
func TestRenameSelectionsPBT(t *testing.T) {
	dir := t.TempDir()
	pkgGen := rapid.Custom(genRenameSelectionPkg)

	rapid.Check(t, func(rt *rapid.T) {
		checkRenameSelectionCase(rt, dir, "rapid", pkgGen.Draw(rt, "pkg"))
	})
}

// TestRenameSelectionsGeneratorCoverage pins the generator's shape distribution
// against a deterministic seed corpus so coverage floors never flake under
// rapid's random seeds or produce false catches of the bugs in mutants/.
func TestRenameSelectionsGeneratorCoverage(t *testing.T) {
	const corpus = 200
	dir := t.TempDir()
	pkgGen := rapid.Custom(genRenameSelectionPkg)
	offeredByKind := map[renameSelectionKind]map[bool]int{
		renameSelectionMethod:        {},
		renameSelectionEmbedded:      {},
		renameSelectionEmbeddedAlias: {},
	}
	var sawPtr, sawAlias, sawAnon, sawRenamedSel, sawKeyVal int

	for seed := 1; seed <= corpus; seed++ {
		spec, exps, ok := checkRenameSelectionCase(t, dir, fmt.Sprintf("seed %d", seed), pkgGen.Example(seed))
		offeredByKind[spec.kind][ok]++
		if ok {
			if spec.hasPtr {
				sawPtr++
			}
			if spec.hasAlias {
				sawAlias++
			}
			if spec.hasAnon {
				sawAnon++
			}
			for _, exp := range exps {
				if exp.renamed && exp.kind == renameUseSelector {
					sawRenamedSel++
				}
				if exp.renamed && exp.kind == renameUseKeyVal {
					sawKeyVal++
				}
			}
		}
	}

	for _, k := range []renameSelectionKind{renameSelectionMethod, renameSelectionEmbedded, renameSelectionEmbeddedAlias} {
		if offeredByKind[k][true] == 0 || offeredByKind[k][false] == 0 {
			t.Errorf("kind %d had %d offered and %d withheld: want both", k, offeredByKind[k][true], offeredByKind[k][false])
		}
	}
	if sawPtr == 0 || sawAlias == 0 || sawAnon == 0 {
		t.Errorf("offered renames missed shapes: ptr=%d alias=%d anon=%d", sawPtr, sawAlias, sawAnon)
	}
	if sawRenamedSel == 0 || sawKeyVal == 0 {
		t.Errorf("offered renames missed live uses: renamedSelectors=%d renamedKeyedLiterals=%d", sawRenamedSel, sawKeyVal)
	}
}

// TestRenameSelectionsGuards pins each individual guard condition of
// selectionsFree (both soundness rejections and precision acceptances):
// deeper new member, embedder conflict, ambiguous destination name, interfaces
// asking for old/new names, alias/pointer/anonymous holders, and an embedded
// type not blocked by an interface asking for the new name.
func TestRenameSelectionsGuards(t *testing.T) {
	cases := []struct {
		name       string
		kind       renameSelectionKind
		want       bool
		namedTypes []string
		hasAnon    bool
		src        string
	}{
		{
			name:       "deeper_new_member_rejected",
			kind:       renameSelectionMethod,
			want:       false,
			namedTypes: []string{"inner", "h"},
			src: `package p

type inner struct{}
func (inner) fresh() {}
type h struct{ inner }
func (h) stale() {}
`,
		},
		{
			name:       "embedder_field_of_new_name_rejected",
			kind:       renameSelectionMethod,
			want:       false,
			namedTypes: []string{"owner", "h"},
			src: `package p

type owner struct{}
func (owner) stale() {}
type h struct {
	owner
	fresh int
}
`,
		},
		{
			name:       "ambiguous_new_member_rejected",
			kind:       renameSelectionMethod,
			want:       false,
			namedTypes: []string{"left", "right", "h"},
			src: `package p

type left struct{ fresh int }
type right struct{ fresh int }
type h struct {
	left
	right
}
func (h) stale() {}
`,
		},
		{
			name:       "method_asked_old_interface_rejected",
			kind:       renameSelectionMethod,
			want:       false,
			namedTypes: []string{"h"},
			src: `package p

type h struct{}
func (h) stale() {}
type iOld interface{ stale() }
`,
		},
		{
			name:       "method_asked_new_interface_rejected",
			kind:       renameSelectionMethod,
			want:       false,
			namedTypes: []string{"h"},
			src: `package p

type h struct{}
func (h) stale() {}
type iNew interface{ fresh() }
`,
		},
		{
			name:       "embedded_asked_old_interface_rejected",
			kind:       renameSelectionEmbedded,
			want:       false,
			namedTypes: []string{"inner", "h"},
			src: `package p

type stale struct{}
type inner struct{}
func (inner) stale() {}
type h struct {
	stale
	inner
}
type iOld interface{ stale() }
`,
		},
		{
			name:       "embedded_asked_new_interface_offered",
			kind:       renameSelectionEmbedded,
			want:       true,
			namedTypes: []string{"h"},
			src: `package p

type stale struct{}
type h struct{ stale }
type iNew interface{ fresh() }
`,
		},
		{
			name:       "unembedded_type_asked_old_interface_offered",
			kind:       renameSelectionEmbedded,
			want:       true,
			namedTypes: nil,
			src: `package p

type stale struct{}
type iOld interface{ stale() }
`,
		},
		{
			name:       "method_promoted_through_alias_rejected",
			kind:       renameSelectionMethod,
			want:       false,
			namedTypes: []string{"owner", "h"},
			src: `package p

type owner struct{}
type alias = owner
func (owner) stale() {}
type h struct {
	alias
	fresh int
}
`,
		},
		{
			name:       "method_promoted_through_alias_offered",
			kind:       renameSelectionMethod,
			want:       true,
			namedTypes: []string{"owner", "h"},
			src: `package p

type owner struct{}
type alias = owner
func (owner) stale() {}
type h struct{ alias }
`,
		},
		{
			name:       "method_promoted_through_pointer_embedding_offered",
			kind:       renameSelectionMethod,
			want:       true,
			namedTypes: []string{"owner", "h"},
			src: `package p

type owner struct{}
func (*owner) stale() {}
type h struct{ *owner }
`,
		},
		{
			name:       "method_in_anonymous_holder_offered",
			kind:       renameSelectionMethod,
			want:       true,
			namedTypes: []string{"owner"},
			hasAnon:    true,
			src: `package p

type owner struct{}
func (owner) stale() {}
var anon = struct{ owner }{}
`,
		},
		{
			name:       "method_with_unrelated_interface_offered",
			kind:       renameSelectionMethod,
			want:       true,
			namedTypes: []string{"h"},
			src: `package p

type h struct{}
func (h) stale() {}
type iOther interface{ other() }
`,
		},
		{
			name:       "type_embedded_only_via_alias_offered",
			kind:       renameSelectionEmbedded,
			want:       true,
			namedTypes: []string{"h"},
			src: `package p

type stale struct{}
type alias = stale
type h struct {
	alias
	fresh int
}
`,
		},
		{
			name:       "embedded_alias_renamed_with_new_conflict_rejected",
			kind:       renameSelectionEmbeddedAlias,
			want:       false,
			namedTypes: []string{"base", "h"},
			src: `package p

type base struct{}
type stale = base
type h struct {
	stale
	fresh int
}
`,
		},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := renameSelectionPkg{
				kind:       tc.kind,
				src:        tc.src,
				namedTypes: tc.namedTypes,
				hasAnon:    tc.hasAnon,
				hasStale:   tc.kind == renameSelectionEmbedded,
			}
			spec, exps := enrichRenameSelectorUses(t, spec)
			pass := fixturePass(t, dir, map[string]string{"a.go": spec.src}, []string{"a.go"})
			for _, iname := range []string{"iOld", "iNew", "iOther"} {
				if pass.Pkg.Scope().Lookup(iname) != nil {
					spec.ifaces = append(spec.ifaces, iname)
				}
			}
			opts := DefaultOptions()
			c := collectFiles(pass, opts)
			c.collectTargets(pass, opts)
			c.collectRefs(pass)
			tg := findRenameTarget(t, c, spec)
			if oracle := expectedRenameSelectionsFree(pass, tg, "fresh"); oracle != tc.want {
				t.Fatalf("oracle = %v, want %v", oracle, tc.want)
			}
			fix, ok := c.renameFix(pass, tg, "fresh", tc.name)
			if ok != tc.want {
				t.Fatalf("renameFix offered = %v, want %v", ok, tc.want)
			}
			if ok {
				verifyRenameSelectionsSoundness(t, tc.name, spec, exps, pass, tg, fix)
			}
		})
	}
}
