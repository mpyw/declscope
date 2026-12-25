package internal

import (
	"bytes"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// scopesiteBook is scopesite.go's half of the collection, embedded there.
//
//declscope:shared // collection embeds it, and collection lives in the core
type scopesiteBook struct {
	// scopes is the accounting for scope directives: one entry per physical
	// comment, marked when something in its reach takes its scope.
	//
	//declscope:private // the type is widened only so the core can embed it
	scopes map[token.Pos]*scopeSite
}

// scopeSite is one physical scope directive, however many declarations it
// reaches: a block's is copied into every spec, a type's reaches every field,
// and a file's reaches everything the file declares. It is judged once, like an
// ignore, and for the same reason — judged per target it would be reported
// whenever any sibling did not take it.
//
// A directive binds a declaration when the scope it names is one that
// declaration could not have had anyway — under ANY configuration. That
// quantifier is what rules.unused: loose judges by. Comparing
// against defaults.unexported instead changes the judgment of every directive
// in a tree when one line of YAML changes, or when a config file appears two
// directories up, and reports a directive recording a deliberate private.
// rules.unused: strict is the default that makes that comparison
// (judgeAtScopeSite) and accepts the trade.
//
// Quantified, the answer cannot depend on configuration at all:
//
//   - An UNEXPORTED declaration takes defaults.unexported, which may be either
//     scope, so neither //declscope:private nor //declscope:shared is ever
//     inert on one. Under loose, recording an intent that matches today's
//     default is not reported, because tomorrow's default may differ.
//   - An EXPORTED declaration has no boundary unless a directive gives it one,
//     under every configuration. //declscope:shared is the scope it already
//     has, so it is provably inert; //declscope:private narrows it, so it is
//     not.
type scopeSite struct {
	// decls names the declarations in its reach, in source order, for the
	// report. Empty for a file-level directive.
	//
	//declscope:shared // collect.go names each target on it as it adds them
	decls []string
	//declscope:shared // collect.go marks it when the directive is the file's
	fileLevel bool

	dir   directive.Decl
	bound bool

	// shadowed records that something in its reach took a nearer directive's
	// scope instead. A block's directive that every spec overrides reaches no
	// declaration, exactly as one written on an init function does, and the
	// report has to separate the two: one line is redundant, the other is
	// written somewhere it can never bind.
	shadowed bool

	// taken records that something in its reach took this directive's scope,
	// and overridden that something took the other scope from a nearer one.
	// They keep a report from saying a declaration has a scope it does not.
	// A file-level report names no declaration, so it reads these alone.
	taken      bool
	overridden bool

	// reached and needed are the strict judgment, made over everything in the
	// directive's reach, shadowed or not. reached records that anything was
	// judged; needed that something would take another scope without the
	// directive, under the configuration in force. See judgeAtScopeSite.
	reached bool
	needed  bool

	// outerChains holds, for each declaration that takes its scope from this
	// directive, the stated directives further out in its chain (nearest
	// first). A deletion skips any outer directive that this same run deletes
	// and checks the first surviving one it would hand the declaration to.
	outerChains [][]token.Pos
}

// scopeSite returns the accounting entry for a scope directive, keyed by where
// it is written.
//
//declscope:shared // the collector registers every directive it parses
func (c *collection) scopeSite(d directive.Decl) *scopeSite {
	if c.scopes == nil {
		c.scopes = make(map[token.Pos]*scopeSite)
	}
	s, ok := c.scopes[d.ScopePos]
	if !ok {
		s = &scopeSite{dir: d}
		c.scopes[d.ScopePos] = s
	}
	return s
}

// markScopeSiteShadowed records that a nearer directive supplied the scope of something outer
// reaches. Called where the two are merged, since after the merge only the
// winner's position survives.
//
//declscope:shared // the collector merges directives, so it reports these
func (c *collection) markScopeSiteShadowed(outer, merged directive.Decl) {
	if outer.HasScope && merged.HasScope && merged.ScopePos != outer.ScopePos {
		c.scopeSite(outer).shadowed = true
	}
}

// bindAtScopeSite resolves a declaration's scope and records which directive supplied it.
//
// The second result is the directive that supplied the scope, zero when the
// configured default did. A caller needs it to say which level decided, and to
// know whether inserting a directive on the declaration would overwrite an
// author's decision or merely state an exception to a default.
//
//declscope:shared // the one scope resolution, shared with the collector
func (c *collection) bindAtScopeSite(opts Options, name string, dir, container, file directive.Decl) (scope.Scope, directive.Decl, boundLevel, bool) {
	// The chain as written: a merge hides the block's directive beneath a spec
	// that states its own, and both judgments need it back. Without it, a
	// spec's //declscope:private under a //declscope:shared block would be
	// judged against the file, and called inert where deleting it widens the
	// spec. Resolution is unaffected: a hidden directive is never the first.
	chain := []directive.Decl{dir, dir.BeneathScope(), container, container.BeneathScope(), file}
	levels := []boundLevel{boundAtDecl, boundAtDecl, boundAtContainer, boundAtContainer, boundAtFile}
	c.judgeAtScopeSite(opts, name, chain)
	for i, d := range chain {
		if !d.HasScope {
			continue
		}
		decided := !isInertScopeSite(opts, name, d.Scope, chain[i+1:])
		if decided {
			c.scopeSite(d).bound = true
		}
		return d.Scope, d, levels[i], decided
	}
	outer, _ := outerScopeOfScopeSite(opts, name, nil)
	return outer, directive.Decl{}, boundAtDefault, false
}

// outerScopeOfScopeSite is the scope a declaration would take from the levels outside the
// one being judged. The second result says whether that scope is the same under
// every configuration — it is not when it came from defaults.unexported, which
// is the whole reason the inert test can be asked at all.
//
// Exportedness decides the default and nothing else. An exported declaration is
// reached by every importer already, so the analysis has no line around it that
// it could also check; an author who states one is stating it, not guessing, and
// the directive binds.
func outerScopeOfScopeSite(opts Options, name string, rest []directive.Decl) (scope.Scope, bool) {
	if d, ok := nextScopeSite(rest); ok {
		return d.Scope, true
	}
	if isExported(name) {
		return scope.Shared, true
	}
	return opts.Unexported, false
}

// isInertScopeSite reports whether stating a scope decides nothing, under every
// configuration: the declaration would have had that very scope anyway, and no
// setting could have made it otherwise.
//
// Asking only "is the name exported" would be wrong in both directions. It
// would call //declscope:shared inert on an exported field whose type says
// private — where it is the only thing that makes the field shared again, so a codebase
// could narrow an exported declaration and never widen it again without a
// permanent false report. And it would miss a directive that restates an
// enclosing one, which decides nothing for the same reason a redundant default
// does not: nothing about it could have gone another way.
func isInertScopeSite(opts Options, name string, stated scope.Scope, rest []directive.Decl) bool {
	outer, fixed := outerScopeOfScopeSite(opts, name, rest)
	return fixed && stated == outer
}

// judgeAtScopeSite makes the strict judgment for one declaration: each
// directive in its chain, the one that decided and every one it shadows, is
// asked whether it names the scope the declaration would take without it,
// under the configuration in force. The resolution is bindAtScopeSite's: the
// first directive in the chain decides, and outerScopeOfScopeSite answers what
// would decide in its absence.
//
// The chain is the one bindAtScopeSite walks, with what a merge hid put back:
// a block's directive beneath a spec that states its own, for the spec and for
// a field of the type the spec declares. Without it, a spec's
// //declscope:private under a //declscope:shared block would be judged
// against the file, and deleting it would widen the spec.
//
// A shadowed declaration is judged as well, against the levels beyond the
// directive. The nearer directive that shadows it is judged against this one's
// scope today and against those levels once this one is deleted, so the two
// must agree for the deletion to leave that judgment where it was.
func (c *collection) judgeAtScopeSite(opts Options, name string, chain []directive.Decl) {
	var first *directive.Decl
	for i, d := range chain {
		if !d.HasScope {
			continue
		}
		s := c.scopeSite(d)
		s.reached = true
		outer, _ := outerScopeOfScopeSite(opts, name, chain[i+1:])
		if d.Scope != outer {
			s.needed = true
		}
		if first != nil {
			s.shadowed = true
			s.overridden = s.overridden || first.Scope != d.Scope
			continue
		}
		first = &chain[i]
		s.taken = true
		var outers []token.Pos
		for _, o := range chain[i+1:] {
			if o.HasScope {
				outers = append(outers, o.ScopePos)
			}
		}
		if len(outers) > 0 {
			s.outerChains = append(s.outerChains, outers)
		}
	}
}

// nextScopeSite is the first directive in rest that states a scope.
func nextScopeSite(rest []directive.Decl) (directive.Decl, bool) {
	for _, d := range rest {
		if d.HasScope {
			return d, true
		}
	}
	return directive.Decl{}, false
}

// redundant reports whether the strict judgment found the directive deciding
// nothing today: something was judged, and nothing would take another scope
// without it.
func (s *scopeSite) redundant() bool { return s.reached && !s.needed }

// reportUnusedScopeSites reports every scope directive that bound nothing.
//
// Unlike an unused ignore this needs no complete view of the package's
// references: what a scope directive binds is decided by the declarations it
// reaches and the levels above them, never by who uses them. So it is reported
// in every variant, where an unused ignore defers to the one that sees every
// file.
//
// Under rules.unused: strict it also reports a directive that is redundant
// today (judgeAtScopeSite), and offers to delete it. Under off it reports
// nothing, and so offers nothing. widened names the types a boundary fix in
// this run widens, and restated the declarations a boundary fix in this run
// gives a directive of their own; both nil when no fix is made.
//
//declscope:shared // report.go drains it after every finding has been seen
func (c *collection) reportUnusedScopeSites(pass *analysis.Pass, opts Options, widened map[types.Object]scope.Scope, restated map[*target]bool) {
	if !opts.Unused.Reports() {
		return
	}
	strict := opts.Unused.ReportsRedundant()
	unused := func(s *scopeSite) bool { return !s.bound || strict && s.redundant() }
	sites := make([]*scopeSite, 0, len(c.scopes))
	for _, s := range c.scopes {
		if !unused(s) {
			continue
		}
		// A declaration-level ignore reaches this report through the directive
		// that carries it: the scope directive and the ignore were written on
		// the same declaration, so the author already answered.
		if c.ignored(s.dir.Ignores, rule.Unused) {
			continue
		}
		sites = append(sites, s)
	}
	slices.SortFunc(sites, func(a, b *scopeSite) int {
		return comparePos(pass.Fset, a.dir.ScopePos, b.dir.ScopePos)
	})
	var removals *scopesiteRemovals
	if strict {
		reported := make(map[*scopeSite]bool, len(sites))
		for _, s := range sites {
			reported[s] = true
		}
		removals = &scopesiteRemovals{c: c, pass: pass, opts: opts, widened: widened, restated: restated, unused: unused, reported: reported}
	}
	for _, s := range sites {
		redundant := strict && s.redundant()
		var fixes []analysis.SuggestedFix
		if redundant {
			if fix, ok := removals.fix(s); ok {
				fixes = []analysis.SuggestedFix{fix}
			}
		}
		msg := messageOfScopeSite(s, redundant)
		c.problems = append(c.problems, directive.Problem{Pos: s.dir.ScopePos, Msg: msg, Rule: rule.Unused, Fixes: fixes})
	}
}

// messageOfScopeSite words the report on an unused scope directive, under
// either mode. redundant says that strict reports it, where loose may not.
//
// Each reason is chosen to be true of everything the directive reaches. A
// declaration that states its own scope is never said to have the directive's:
// it may name the other scope. Only the declarations that take the directive's
// scope are named, and a file-level report, which names none, says which of
// the two kinds it reached.
//
// A strict reason says what the declarations already have and not where it
// comes from: deleting an outer directive in the same run can move the source,
// and a report that survives the run must read the same after it.
func messageOfScopeSite(s *scopeSite, redundant bool) string {
	d := s.dir.Scope.Directive()
	has := "already has " + strings.TrimPrefix(d, "//declscope:") + " scope"
	if s.fileLevel {
		const nearer = "takes a nearer directive's scope"
		switch {
		case !redundant:
			return "unused file-level " + d
		case !s.overridden:
			return "unused file-level " + d + ": every declaration it reaches " + has
		case !s.taken:
			return "unused file-level " + d + ": every declaration it reaches " + nearer
		default:
			return "unused file-level " + d + ": every declaration it reaches " + nearer + " or " + has
		}
	}
	if len(s.decls) == 0 {
		// No declaration is named, which is not the same as none taking the
		// scope: a field of a type that declares no name takes it through its
		// type, and is never named. So taken, not the names, decides whether
		// "states its own scope" is true of everything reached.
		switch {
		case !s.taken && !s.shadowed:
			return "unused " + d + ": no checked declaration carries it"
		// A spec restating its block, or a field of an unnamed type.
		case redundant && !s.overridden:
			return "unused " + d + ": every declaration it reaches " + has
		case !s.taken:
			return "unused " + d + ": every declaration it reaches states its own scope"
		case !redundant:
			return "unused " + d + ": nothing it reaches takes a scope"
		default:
			return "unused " + d + ": every declaration it reaches states its own scope or " + has
		}
	}
	switch {
	case !redundant:
		return "unused " + d + " on " + strings.Join(s.decls, ", ") + ": nothing it reaches takes a scope"
	case len(s.decls) == 1:
		return "unused " + d + " on " + s.decls[0] + ": it " + has
	default:
		return "unused " + d + " on " + strings.Join(s.decls, ", ") + ": each " + has
	}
}

// rewordedAtScopeSite reports whether giving each declaration in moved the
// scope moved names, by a directive written on it, would change the unused
// report on d, a directive that binds nothing and so is reported whenever the
// rule is on, or on a redundant outer directive in d's chain.
//
// A moved declaration that took d's scope states another one instead: it
// leaves the names on the report and joins what overrides d. What d decides
// does not move, since each moved declaration is judged against the same
// levels beyond it, so the report is only reworded, never dropped.
//
//declscope:shared // surplus.go and finding.go withhold a fix that would reword it
func (c *collection) rewordedAtScopeSite(opts Options, d directive.Decl, moved map[*target]scope.Scope) bool {
	if !opts.Unused.Reports() {
		return false
	}
	s := c.scopeSite(d)
	after := *s
	after.decls, after.taken = nil, false
	var stated []scope.Scope
	for _, t := range c.targets {
		to, isMoved := moved[t]
		switch {
		case t.boundBy.ScopePos != d.ScopePos:
		case isMoved:
			stated = append(stated, to)
			after.shadowed, after.overridden = true, true
		default:
			after.taken = true
			if t.dir.ScopePos == d.ScopePos {
				after.decls = append(after.decls, t.name())
			}
		}
	}
	redundant := opts.Unused.ReportsRedundant() && s.redundant()
	if messageOfScopeSite(s, redundant) != messageOfScopeSite(&after, redundant) {
		return true
	}
	if len(stated) == 0 || !opts.Unused.ReportsRedundant() {
		return false
	}
	// Under unused: strict, a directive written on a declaration beneath s
	// flips overridden on any enclosing directive naming another scope. Its
	// unused wording would then change, unless the run deletes it. Every such
	// directive is treated as surviving: a redundant one restates a level
	// beyond it, so the outermost one is needed and stays.
	for _, chain := range s.outerChains {
		for _, pos := range chain {
			outer := c.scopes[pos]
			if !slices.ContainsFunc(stated, func(to scope.Scope) bool { return to != outer.dir.Scope }) {
				continue
			}
			ignored := slices.ContainsFunc(outer.dir.Ignores, func(ig directive.Ignore) bool { return ig.Covers(rule.Unused) })
			if !outer.redundant() || outer.overridden || ignored {
				continue
			}
			outerAfter := *outer
			outerAfter.shadowed, outerAfter.overridden = true, true
			if messageOfScopeSite(outer, true) != messageOfScopeSite(&outerAfter, true) {
				return true
			}
		}
	}
	return false
}

// unboundAtScopeSite reports whether giving typ the scope to, as a boundary
// fix on it (shared) or surplus strict's fix (private) does, would leave a
// directive one of its members states binding nothing.
//
// Either fix is offered only where the type does not have to already, so a
// member's own directive naming to binds only because the member would
// otherwise take the type's scope. A //declscope:shared on a member binds
// while the type takes private from defaults.unexported, and a
// //declscope:private on a member binds while the type takes shared from an
// enclosing directive. Once the type carries to, the member has that scope
// without its directive, and the unused rule reports it under either mode.
// Deleting it is not the fix's to do: it records the author's decision. A
// directive naming the other scope keeps binding, and a directive that binds
// nothing today, such as an exported member's //declscope:shared, is
// reported the same after.
//
//declscope:shared // finding.go and surplus.go withhold a type's fix that would unbind one
func (c *collection) unboundAtScopeSite(opts Options, typ *target, to scope.Scope) bool {
	if !opts.Unused.Reports() {
		return false
	}
	return slices.ContainsFunc(c.targets, func(m *target) bool {
		return m.contained && m.ownerObj == typ.obj && m.boundAt == boundAtDecl && m.decided && m.scope == to
	})
}

// scopesiteRemovals decides which strict reports carry the fix that deletes
// the directive, once per run, and builds it.
//
// Deleting a redundant directive leaves every declaration's scope where it was
// (judgeAtScopeSite), and deleting several in one run does too: each names
// the scope the levels beyond it give, and those levels keep giving it. What
// can still move is another report, and the fix is withheld wherever one
// would, since -fix must not produce a diagnostic the run did not start with:
//
//   - A declaration taking its scope from the directive is used from another
//     namespace. The boundary message names the level that decided, and that
//     level moves.
//   - It is a field whose type a boundary fix in this run widens, and the
//     directive is //declscope:private. The field would take the type's new
//     //declscope:shared instead of the level beyond this one. A
//     //declscope:shared keeps its scope either way.
//   - Another valid scope directive (conflicting or duplicate) sits on the
//     same binding. Deleting the active directive would promote the discarded
//     one on the next run.
//   - The directive is //declscope:shared and surplus reads it: a declaration
//     would join a surviving enclosing //declscope:shared directive's
//     dependents (even if that enclosing directive's own unused report is
//     silenced by an ignore), or an ignore answering the surplus rule covers
//     it and could be left answering nothing.
//   - The first surviving directive beyond it is reported unused, and its
//     report would read differently once the declaration joins it
//     (rewordedByTakers).
//   - The first surviving directive beyond it is unused but not redundant.
//     Gaining a declaration would make it bound, and leave an ignore that
//     silences it answering nothing.
//   - The pass does not read every file: the ordinary variant of a package
//     with in-package tests, or a file the build excludes. A crossing may sit
//     where it cannot look, and the driver applies what any variant offers.
type scopesiteRemovalResult struct {
	edit analysis.TextEdit
	ok   bool
}

type scopesiteRemovals struct {
	c        *collection
	pass     *analysis.Pass
	opts     Options
	widened  map[types.Object]scope.Scope
	restated map[*target]bool
	unused   func(*scopeSite) bool
	reported map[*scopeSite]bool
	takers   map[token.Pos][]*target
	memo     map[*scopeSite]scopesiteRemovalResult
}

// fix returns the deletion for a strict report, when it may be offered.
func (r *scopesiteRemovals) fix(s *scopeSite) (analysis.SuggestedFix, bool) {
	edit, ok := r.edit(s)
	if !ok {
		return analysis.SuggestedFix{}, false
	}
	return analysis.SuggestedFix{
		Message:   "remove " + s.dir.Scope.Directive(),
		TextEdits: []analysis.TextEdit{edit},
	}, true
}

// edit returns the text edit deleting s, when s is actually reported in this
// run, may be deleted, and its comment can be removed from source. Memoized so
// fix and inner directives walking outerChains agree on whether s goes.
func (r *scopesiteRemovals) edit(s *scopeSite) (analysis.TextEdit, bool) {
	if r.memo == nil {
		r.memo = make(map[*scopeSite]scopesiteRemovalResult)
		r.takers = make(map[token.Pos][]*target)
		for _, t := range r.c.targets {
			if t.boundBy.HasScope {
				r.takers[t.boundBy.ScopePos] = append(r.takers[t.boundBy.ScopePos], t)
			}
		}
	}
	if res, seen := r.memo[s]; seen {
		return res.edit, res.ok
	}
	// A cycle is impossible, since an outer directive is always further out,
	// but a false entry first makes one terminate rather than recurse.
	r.memo[s] = scopesiteRemovalResult{}
	if !r.reported[s] || !r.decide(s) {
		return analysis.TextEdit{}, false
	}
	ed, ok := r.c.scopesiteRemoval(r.pass, s.dir.ScopePos)
	r.memo[s] = scopesiteRemovalResult{edit: ed, ok: ok}
	return ed, ok
}

func (r *scopesiteRemovals) decide(s *scopeSite) bool {
	if !s.redundant() || s.dir.HasExtraScope {
		return false
	}
	// A pass that does not read every file cannot see every crossing, and the
	// driver applies what any variant offers. The test variant decides.
	if r.c.unseen(r.pass).all {
		return false
	}
	// surplus judges every directive that shares a declaration beyond its
	// namespace, shared(test) as well as shared.
	surplusReads := s.dir.Scope != scope.Private && r.opts.Surplus.Reports()
	for _, t := range r.takers[s.dir.ScopePos] {
		// A taker the boundary fix restates leaves the directive in the same
		// run, whether or not the directive is deleted.
		if r.restated[t] {
			continue
		}
		if r.opts.Boundary.Reports() && r.violates(t) {
			return false
		}
		if to, ok := r.widened[t.ownerObj]; ok && t.contained && to != s.dir.Scope {
			return false
		}
		if surplusReads && r.c.ignoreWouldSilence(t, rule.Surplus) {
			return false
		}
	}
	for _, chain := range s.outerChains {
		for _, pos := range chain {
			outer, ok := r.c.scopes[pos]
			if !ok {
				continue
			}
			if _, deleted := r.edit(outer); deleted {
				continue
			}
			// outer survives this run, so deleting s would hand the taker to it.
			if surplusReads && outer.dir.Scope != scope.Private {
				return false
			}
			// A boundary fix on a declaration that takes its scope from an
			// outer shared(test) is withheld while outer would bind nothing
			// after it; a taker handed over would offer it in the next run.
			// Only shared(test) has such a fix: under an outer private, the
			// boundary report carries none, and nothing waits on outer.
			if outer.dir.Scope == scope.SharedTest && slices.ContainsFunc(r.takers[outer.dir.ScopePos], func(o *target) bool {
				return !r.restated[o] && r.opts.Boundary.Reports() && r.violates(o)
			}) {
				return false
			}
			if r.unused(outer) && (!outer.redundant() || r.reported[outer] && r.rewordedByTakers(s, outer)) {
				return false
			}
			break
		}
	}
	return true
}

// rewordedByTakers reports whether deleting s would change the wording of the
// unused report on outer, the redundant directive that s's takers would join.
//
// outer names the same scope as s, since s is redundant and so is every
// directive between them that this run deletes. So a taker that joins outer
// makes it taken and leaves overridden as it was. Only a spec that states s
// inside the block that states outer adds its name to the report: a field is
// never named by its type's directive, and a file-level report names nothing.
func (r *scopesiteRemovals) rewordedByTakers(s, outer *scopeSite) bool {
	after := *outer
	after.taken = true
	after.decls = slices.Clone(outer.decls)
	for _, t := range r.takers[s.dir.ScopePos] {
		if beneath := t.dir.BeneathScope(); t.boundAt == boundAtDecl && beneath.HasScope && beneath.ScopePos == outer.dir.ScopePos {
			after.decls = append(after.decls, t.name())
		}
	}
	return messageOfScopeSite(outer, true) != messageOfScopeSite(&after, true)
}

// violates reports whether another namespace uses t where its scope does not
// admit the use, the test the boundary rule reports on. A file the build
// excludes may spell it from anywhere, and is read for its names alone, so a
// name it writes counts as such a use unless the scope admits every use that
// file could make (mayViolateUnseen).
func (r *scopesiteRemovals) violates(t *target) bool {
	if r.c.mayViolateUnseen(r.pass, t) {
		return true
	}
	return len(r.c.violations(t)) > 0
}

// scopesiteRemoval deletes the directive comment at pos: its whole line when it
// stands alone, or the comment and the space before it when it trails code.
//
// A doc comment is left without the bare // that separated it from the
// directive, since the separator would otherwise end the comment. A directive
// standing between blank lines, as a file-level one often does, takes one of
// them along, so that no double blank line is left.
//
// The file is read through fileSource, once per pass however many
// directives it holds.
//
// It fails safe: an unreadable file is held as nil and yields no fix. The
// directive starts at pos, so a file read as it was parsed always extends past
// pos.
func (c *collection) scopesiteRemoval(pass *analysis.Pass, pos token.Pos) (analysis.TextEdit, bool) {
	if pass.ReadFile == nil {
		return analysis.TextEdit{}, false
	}
	tf := pass.Fset.File(pos)
	if tf == nil {
		return analysis.TextEdit{}, false
	}
	content := c.fileSource(pass, tf.Name())
	off := tf.Offset(pos)
	if off >= len(content) {
		return analysis.TextEdit{}, false
	}
	lineStart := bytes.LastIndexByte(content[:off], '\n') + 1
	lineEnd := len(content)
	if i := bytes.IndexByte(content[off:], '\n'); i >= 0 {
		lineEnd = off + i
	}
	if lead := bytes.TrimRight(content[lineStart:off], " \t"); len(lead) > 0 {
		// Trailing a declaration: the comment goes, the code and the line
		// ending stay, a CRLF one included.
		end := lineEnd
		if end > off && content[end-1] == '\r' {
			end--
		}
		return analysis.TextEdit{Pos: tf.Pos(lineStart + len(lead)), End: tf.Pos(end)}, true
	}
	start, end := lineStart, min(lineEnd+1, len(content))
	prevStart, prev := lineBesideScopeSite(content, lineStart, -1)
	_, next := lineBesideScopeSite(content, end, +1)
	switch {
	case prev == "//" && !strings.HasPrefix(next, "//"):
		start = prevStart
	case prev == "" && next == "" && end < len(content):
		// Between blank lines, or at the top of the file above one.
		if nl := bytes.IndexByte(content[end:], '\n'); nl >= 0 {
			end += nl + 1
		}
	}
	return analysis.TextEdit{Pos: tf.Pos(start), End: tf.Pos(end)}, true
}

// lineBesideScopeSite returns the line before the one starting at off (dir -1), or
// the one starting at off (dir +1), trimmed of spaces, with the offset it
// starts at. At either edge of the file it returns "".
func lineBesideScopeSite(content []byte, off, dir int) (int, string) {
	if dir < 0 {
		if off == 0 {
			return 0, ""
		}
		start := bytes.LastIndexByte(content[:off-1], '\n') + 1
		return start, string(bytes.TrimSpace(content[start : off-1]))
	}
	end := len(content)
	if i := bytes.IndexByte(content[off:], '\n'); i >= 0 {
		end = off + i
	}
	return off, string(bytes.TrimSpace(content[off:end]))
}
