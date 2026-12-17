package internal

import (
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/mpyw/declscope/internal/baseline"
	"github.com/mpyw/declscope/internal/namespace"
	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// finding is a diagnostic that a target would produce, held back until
// its ignore directives and the baseline have been consulted.
//
// This file decides the findings; report.go reports them and survey.go counts
// them, both from findingsOf, so the two cannot disagree about what is a
// violation.
//
//declscope:shared // report.go reports it and survey.go counts it
type finding struct {
	rule    rule.Rule
	decl    string
	pos     token.Pos
	msg     string
	related []analysis.RelatedInformation
	fixes   []analysis.SuggestedFix
	// renamable records that the naming rule's rename passed its guard, whether
	// or not rules.naming.fix lets -fix apply it. The survey reports it, so a
	// repository can see what opting in would rename before it does.
	renamable bool
	// insert is the scope a boundary finding's fix states, when it carries
	// one. report.go reads it to tell which member fixes a type's fix in the
	// same run makes redundant. A finding with no fix leaves it at the zero
	// Scope, private, and nothing reads it then.
	insert scope.Scope
	// settledBy is the type whose own finding stands in for this one, when
	// that finding is not absorbed by the baseline. See settled.
	//
	//declscope:private // only settled reads it
	settledBy *target
}

// settled reports whether f is strict's finding on a member whose
// type is reported in its place: the type's fix narrows the member too, so a
// second report would say the same thing.
//
// The type stands in only while its finding is not absorbed by the baseline.
// A baselined type offers no fix, and a member added to it since must be
// reported, since a baseline records what a codebase already has and still
// reports what is new. An ignore needs no test: every ignore that silences the
// type's finding is on the member's chain too, and silences it there.
//
// Regeneration does not ask. It records the members with their type, because
// the baseline it writes is what absorbs the type.
//
//declscope:shared // report.go and survey.go both drop what a type settles
func (f finding) settled(pass *analysis.Pass, opts Options) bool {
	o := f.settledBy
	if o == nil {
		return false
	}
	return !opts.Baseline.Has(finding{rule: rule.Surplus, decl: o.name()}.key(pass, o))
}

// key identifies the finding for the baseline, independently of position.
//
//declscope:shared // report.go and survey.go both look the finding up in the baseline
func (f finding) key(pass *analysis.Pass, t *target) baseline.Key {
	return baseline.Key{
		Package:   pass.Pkg.Path(),
		Rule:      f.rule,
		Namespace: t.file.spelledNamespace(),
		Decl:      f.decl,
	}
}

// widens reports whether this finding's fix widens the declaration to
// f.insert, and with it every member the declaration contains. Only a type
// contains members, and only an inserted directive widens: a rename changes
// no reach at all.
//
//declscope:shared // report.go records the types a fix in this run widens
func (f finding) widens(t *target) bool {
	return f.rule == rule.Boundary && len(f.fixes) > 0 && t.kind == kindType && !t.contained
}

// findingsOf returns every finding of one target, before any ignore or the
// baseline is consulted.
//
//declscope:shared // report.go reports them, and survey.go counts them
func (c *collection) findingsOf(pass *analysis.Pass, opts Options, t *target) []finding {
	var out []finding
	// An exported declaration resolves to shared scope unless a directive
	// narrows it, so the one test below covers both: what is reachable from
	// outside carries no boundary, and what an author narrowed does.
	if c.boundaryFindingFires(opts, t) {
		out = append(out, c.boundaryFinding(pass, opts, t))
	}
	if f, ok := c.qualifyFinding(pass, opts, t); ok {
		out = append(out, f)
	}
	// The judgment and the wording both live in surplus.go; only the finding
	// is assembled here, so that the ignore chain and the baseline treat the
	// rule like any other.
	if pos, msg, ok := c.checkSurplus(pass, opts, t); ok {
		out = append(out, finding{rule: rule.Surplus, decl: t.name(), pos: pos, msg: msg})
	}
	// strict's finding on one declaration shares the rule's name, so the same
	// ignore and the same baseline key answer for it. surplus.go words it and
	// decides the fix.
	if msg, fix, settledBy, ok := c.checkSurplusDeclaration(pass, opts, t); ok {
		f := finding{rule: rule.Surplus, decl: t.name(), pos: t.ident.Pos(), msg: msg, settledBy: settledBy}
		if fix != nil {
			f.fixes = append(f.fixes, *fix)
		}
		out = append(out, f)
	}
	return out
}

// boundaryFindingFires reports whether the boundary rule reports t: the rule
// is on, and another namespace uses t where its scope does not admit the use
// (violations). It is the whole gate, and it reads no other rule's switch.
func (c *collection) boundaryFindingFires(opts Options, t *target) bool {
	return opts.Boundary.Reports() && len(c.violations(t)) > 0
}

// boundaryFinding words the boundary rule's finding on t, and offers its fix.
// boundaryFindingFires decides whether there is one.
func (c *collection) boundaryFinding(pass *analysis.Pass, opts Options, t *target) finding {
	offenders := c.violations(t)
	f := finding{rule: rule.Boundary, decl: t.name(), pos: t.ident.Pos()}
	// A shared(test) declaration admits a test file, so the use it is
	// reported for is in a non-test file, and the message says so: the
	// namespace named holds test files too.
	from := fileInFinding(offenders[0].file)
	if t.scope == scope.SharedTest {
		from += " outside its tests"
	}
	// The message names the level that decided, not the level a reader might
	// assume: a field takes its type's directive and any declaration takes its
	// file's, and naming the declaration's own would point at a comment that is
	// not there.
	switch t.boundAt {
	case boundAtDecl:
		f.msg = fmt.Sprintf("%s %s is declared %s by %s, but is used from %s",
			t.kind, t.name(), t.scope, t.scope.Directive(), from)
	case boundAtContainer:
		f.msg = fmt.Sprintf("%s %s is declared %s by %s on %s, but is used from %s",
			t.kind, t.name(), t.scope, t.scope.Directive(), t.owner, from)
	case boundAtFile:
		f.msg = fmt.Sprintf("%s %s is declared %s by the file's %s, but is used from %s",
			t.kind, t.name(), t.scope, t.scope.Directive(), from)
	default:
		f.msg = fmt.Sprintf("%s %s is private to %s, but is used from %s",
			t.kind, t.name(), fileInFinding(t.file), from)
	}
	for _, r := range offenders {
		f.related = append(f.related, analysis.RelatedInformation{
			Pos:     r.node.Pos(),
			End:     r.node.End(),
			Message: fmt.Sprintf("used here, in %s", fileInFinding(r.file)),
		})
	}

	to, ok := c.boundaryFindingFix(pass, opts, t)
	if !ok {
		return f
	}
	fix := c.directiveInsertionFix(pass, t, to)
	f.insert = to
	// The directive reaches the type's members too, so under strict a member
	// no other namespace reads, or only tests read, would come out of this fix
	// wider than it needs, and surplus would report what -fix had just
	// written. The fix narrows those members in the same edit, which is the
	// state the two rules agree on; surplus.go decides which members they are
	// and to what.
	if t.kind == kindType {
		byScope := map[scope.Scope][]string{}
		for _, n := range c.surplusNarrowedByTypeFix(pass, opts, t, to) {
			fix.TextEdits = append(fix.TextEdits, c.directiveInsertion(pass, n.t, n.to, n.t.doc))
			byScope[n.to] = append(byScope[n.to], n.t.name())
		}
		for _, s := range scope.All {
			if names := byScope[s]; len(names) > 0 {
				fix.Message += ", and " + s.Directive() + " to " + strings.Join(names, ", ")
			}
		}
	}
	f.fixes = append(f.fixes, fix)
	return f
}

// boundaryFindingFix returns the scope the fix on the boundary finding on t
// states, when the finding carries one. It is the whole guard, apart from
// what report.go drops (subsumedByReport).
//
// The scope is the narrowest that admits every crossing: shared(test) when
// every use from another namespace is in a test file, shared otherwise.
// Writing shared for a test would widen production code for nobody's sake.
func (c *collection) boundaryFindingFix(pass *analysis.Pass, opts Options, t *target) (scope.Scope, bool) {
	// When the author stated the scope ON THE DECLARATION, the conflict is
	// between two explicit decisions and only they can resolve it: surplus
	// would have -fix silently overwrite the directive they wrote. An own
	// //declscope:shared(test) that a non-test file uses is such a decision
	// too, and is reported with no fix, as an own //declscope:private is.
	switch {
	case t.boundAt == boundAtDefault:
		return c.boundaryFindingDefaultFix(pass, opts, t)
	case t.enclosed() && t.scope == scope.SharedTest:
		return scope.Shared, c.boundaryFindingEnclosedFixOffered(pass, opts, t)
	default:
		// A private scope inherited from the containing type or from the file
		// is a default, and a directive inserted on the declaration would
		// state an exception to it rather than overwrite a decision — but it
		// would also leave the outer directive binding one declaration fewer,
		// which can make it unused. Offering the fix there would produce a
		// diagnostic that did not exist before, so it is withheld at every
		// level that stated private.
		return 0, false
	}
}

// boundaryFindingDefaultFix is the fix on a declaration whose scope the configured
// default decided.
func (c *collection) boundaryFindingDefaultFix(pass *analysis.Pass, opts Options, t *target) (scope.Scope, bool) {
	to := c.crossingsNeed(t)
	// A file the build excludes is read for its names alone. One that is not
	// a test file and writes t's name may use it from production code, which
	// shared(test) would not admit in the build that reads it.
	if to == scope.SharedTest && c.mayCrossUnseenOutsideTests(pass, t) {
		to = scope.Shared
	}
	// An exported member of the type that states no scope takes the type's
	// once the type has one, where its exportedness made it shared before.
	// The boundary rule never judged it, so a use outside the tests would be
	// a new report. The type's scope must admit its uses too.
	if to == scope.SharedTest && t.kind == kindType && slices.ContainsFunc(c.targets, func(m *target) bool {
		return m.contained && m.ownerObj == t.obj && m.boundAt == boundAtDefault && isExported(m.obj.Name()) &&
			c.crossingsNeed(m) == scope.Shared
	}) {
		to = scope.Shared
	}
	// Widening a type also decides what its members' own directives bind. A
	// member's directive naming the new scope, which the widened type would
	// leave binding nothing, withholds the fix for the same reason, and
	// nothing then subsumes the fix of a member that crosses, so each such
	// member gets its own.
	if t.kind == kindType && c.unboundAtScopeSite(opts, t, to) {
		return 0, false
	}
	return to, true
}

// boundaryFindingEnclosedFixOffered reports whether a declaration that takes
// shared(test) from its type, its block or its file, and that a non-test
// file of another namespace uses, gets //declscope:shared written on it. That
// states an exception to the enclosing directive, which stays the author's
// decision for everything else it reaches. boundaryFindingEnclosedOffers
// decides which ones.
func (c *collection) boundaryFindingEnclosedFixOffered(pass *analysis.Pass, opts Options, t *target) bool {
	// A type's fix narrows its members in the same edit, and which ones
	// turns on their uses from test files (surplusNarrowedByTypeFix); a
	// member's fix is subsumed by its type's. The pass without the test
	// files would offer a type's fix without the narrowing, and the driver
	// applies what either variant offers. The test variant, which sees every
	// file, decides those alone.
	if c.unseen(pass).all && (t.kind == kindType || t.contained) {
		return false
	}
	return c.boundaryFindingEnclosedOffers(pass, opts)[t]
}

// boundaryFindingEnclosedOffers is every declaration under an enclosing
// shared(test) whose boundary fix is offered. It reads no test file, so each
// variant computes the same set.
//
// A fix is not offered where its report is silenced by an ignore or the
// baseline, since nothing then applies it, or where widening a type would
// leave a member's own directive binding nothing. Nor is it offered where it
// would leave the enclosing directive binding nothing, or reword its unused
// report: the unused rule would then report what -fix had just made. Every
// fix of the run under one directive is counted together, since each is
// decided against the source before any of them.
func (c *collection) boundaryFindingEnclosedOffers(pass *analysis.Pass, opts Options) map[*target]bool {
	candidate := func(t *target) bool {
		// boundaryFindingFix asks only of a declaration that takes
		// shared(test) from an enclosing directive, and
		// findingMovedOffSharedTest moves only those.
		if t.scope != scope.SharedTest || !c.boundaryFindingFires(opts, t) {
			return false
		}
		if c.ignoreWouldSilence(t, rule.Boundary) || opts.Baseline.Has(finding{rule: rule.Boundary, decl: t.name()}.key(pass, t)) {
			return false
		}
		return t.kind != kindType || !c.unboundAtScopeSite(opts, t, scope.Shared)
	}
	moved := map[*target]scope.Scope{}
	for t := range c.findingMovedOffSharedTest(candidate) {
		moved[t] = scope.Shared
	}
	boundBefore, boundAfter := map[token.Pos]bool{}, map[token.Pos]bool{}
	for _, o := range c.targets {
		if !o.decided {
			continue
		}
		boundBefore[o.boundBy.ScopePos] = true
		if _, ok := moved[o]; !ok {
			boundAfter[o.boundBy.ScopePos] = true
		}
	}
	out := map[*target]bool{}
	for _, t := range c.targets {
		pos := t.boundBy.ScopePos
		if candidate(t) && (boundAfter[pos] || !boundBefore[pos] && !c.rewordedAtScopeSite(opts, t.boundBy, moved)) {
			out[t] = true
		}
	}
	return out
}

// boundaryFindingEnclosedWidenings is every declaration a boundary fix in this
// run widens to shared from an enclosing //declscope:shared(test), with what
// moves with it (findingMovedOffSharedTest).
//
//declscope:shared // surplus.go counts them with what strict narrows under the same directive
func (c *collection) boundaryFindingEnclosedWidenings(pass *analysis.Pass, opts Options) map[*target]scope.Scope {
	offers := c.boundaryFindingEnclosedOffers(pass, opts)
	out := map[*target]scope.Scope{}
	for t := range c.findingMovedOffSharedTest(func(t *target) bool { return offers[t] }) {
		out[t] = scope.Shared
	}
	return out
}

// findingMovedOffSharedTest is every declaration a //declscope:shared written above
// an outgrown declaration would move off the enclosing directive it takes
// its scope from. An outgrown declaration takes shared(test) from a directive
// it did not write itself, and outgrown says it needs more. The directive
// written above it reaches the names that share its line, and a type's
// members that state no scope of their own then take it from the type.
func (c *collection) findingMovedOffSharedTest(outgrown func(*target) bool) map[*target]bool {
	anchors := map[token.Pos]bool{}
	for _, t := range c.targets {
		if t.scope == scope.SharedTest && t.enclosed() && outgrown(t) {
			anchors[t.anchor] = true
		}
	}
	out := map[*target]bool{}
	widenedTypes := map[types.Object]bool{}
	for _, t := range c.targets {
		if anchors[t.anchor] {
			out[t] = true
			if t.kind == kindType {
				widenedTypes[t.obj] = true
			}
		}
	}
	for _, m := range c.targets {
		if m.contained && widenedTypes[m.ownerObj] && m.boundAt != boundAtDecl {
			out[m] = true
		}
	}
	return out
}

// qualifyFinding requires a package-level declaration to carry its namespace
// somewhere in its name. It offers a prefix as a fix only under
// rules.naming.fix, since a rename can choose a name but not a place: a prefix
// that reads badly usually means the declaration belongs in another file.
//
// The namespace grants nothing — reach is stated with a directive — so this is
// purely an ownership mark, making the owning unit legible at every use site
// and in every stack trace and grep result. It need not lead the name: Go puts
// a type's category last (statementReducer) and spells a constructor NewTracer,
// and demanding a prefix there doubled the word the name already carried.
// namespace.Contains is the test.
//
// Whether it applies at all depends on rules.naming.qualify, which defaults
// to never: the convention is opt-in. See rule.QualifyMode and DefaultOptions.
func (c *collection) qualifyFinding(pass *analysis.Pass, opts Options, t *target) (finding, bool) {
	if !c.qualifyFindingFires(pass, opts, t) {
		return finding{}, false
	}
	name := t.obj.Name()
	// The merged rename can be taken where the plain prefix is not: in
	// userRepository, load and repositoryLoad both merge to userRepositoryLoad,
	// and repository merges to the namespace, which often names a type of the
	// file already. The plain prefix is then offered instead, so the
	// declaration still gets a fix, and the message names the rename the fix
	// makes. An exported name gets no fix either way, so its message names the
	// merged form.
	rename := namespace.Qualify(name, t.file.ns)
	fix, fixed := c.renameFix(pass, t, rename, "make it carry its namespace")
	if prefixed := namespace.Prefix(name, t.file.ns); !fixed && prefixed != rename {
		if fix, fixed = c.renameFix(pass, t, prefixed, "prefix it with its namespace"); fixed {
			rename = prefixed
		}
	}
	// A baseline entry holds the old name, so after the rename it would match
	// nothing and its finding would be reported again. The name claimed above
	// stays claimed, so no other rename depends on the baseline.
	if fixed && renameBaselined(pass, opts, t) {
		fixed = false
	}
	f := finding{
		rule: rule.Qualify,
		// The key names a method with its receiver, as the other rules do:
		// two types' help methods in one namespace are two findings.
		decl: t.name(),
		pos:  t.ident.Pos(),
		// The rename is one example, not the requirement, and moving the
		// declaration is the other answer. Naming only the prefixed form as
		// the answer would restate the prefix rule that containment replaced,
		// and push the author away from normalizeUserEmail and userEmailFrom,
		// which settle the rule just as well, and from the file the
		// declaration belongs in. The wording is the same whether or not the
		// fix is on, so turning it on changes no message.
		msg: fmt.Sprintf("%s %s does not carry %s anywhere in its name; move it to the file it belongs to, or give it a name that carries %q (%s is one candidate, not necessarily the best)",
			t.kind, name, namespaceInFinding(t.file.ns, t.file.path),
			t.file.ns, rename),
		renamable: fixed,
	}
	// An inflected namespace is not carried by its stem (see
	// namespace.LooksInflected), and the rename would stutter: tracingTraceValue.
	// The vocabulary is the answer, so the message names the key to add.
	if namespace.LooksInflected(t.file.ns) {
		f.msg += fmt.Sprintf("; if the name spells %q in another form, list that form under rules.naming.vocabulary.%s",
			t.file.ns, t.file.ns)
	}
	// The guard runs, and claims its name, whether or not the fix is on, so
	// the names claimed and the survey's answer do not depend on the switch.
	if fixed && opts.NamingFix {
		f.fixes = append(f.fixes, fix)
	}
	return f, true
}

// qualifyFindingFires reports whether the naming rule reports t: the rule
// asks something of t, and t's name does not carry its namespace. It reads
// neither rules.naming.fix nor another rule's switch.
func (c *collection) qualifyFindingFires(pass *analysis.Pass, opts Options, t *target) bool {
	if !c.qualifyFindingApplies(pass, opts, t) {
		return false
	}
	name := t.obj.Name()
	if namespace.Contains(name, t.file.ns) {
		return false
	}
	// A configured vocabulary word carries the namespace the way its own
	// spelling would, under the same test: word boundary on the left, free
	// right edge. It widens what counts as carrying, never what is asked.
	return !slices.ContainsFunc(opts.Vocabulary[namespace.Key(t.file.ns)], func(word string) bool { return namespace.Contains(name, word) })
}

// qualifyFindingApplies reports whether the naming rule asks anything of a
// declaration at all. It is the whole gate, in one place, because it is also
// the denominator every saturation divides by: a survey that counted one of
// these conjuncts would move a number without a diagnostic moving with it.
//
// A namespace is always an identity, but not always a prefix: 2fa.go bounds
// its declarations like any other file, yet no identifier can start with a
// digit. Containment alone could be satisfied there, by spelling the namespace
// later in the name, but the fix could not be, so the rule stays out rather
// than report what it cannot remedy.
//
// The toolchain finds some declarations by name, main and a test among them
// (namedByToolchain), so nothing can be asked of those.
//
//declscope:shared // the survey divides by it, and must divide by this one
func (c *collection) qualifyFindingApplies(pass *analysis.Pass, opts Options, t *target) bool {
	if !opts.Qualify.Applies(c.namespacesForFinding(t.file)) || !t.qualifyFindingReaches(opts) {
		return false
	}
	if !namespace.CanPrefix(t.file.ns) {
		return false
	}
	return !t.namedByToolchain(pass.Pkg)
}

// namespacesForFinding is the namespace count that rules.naming.qualify:
// ondemand reads for a declaration of f. A non-test declaration counts the
// non-test files alone: adding helpers_test.go beside user.go must not ask
// user.go for a rename, and a report on production code must not appear in
// the test variant only. A test declaration counts every file of the pass,
// since the test files hold boundaries of their own, and an external test
// package has nothing else to count.
func (c *collection) namespacesForFinding(f *fileInfo) int {
	if f.isTest() {
		return c.namespacesWithTests
	}
	return c.namespaces
}

// namespaceInFinding names a file's namespace, or the file itself when its stem
// yields none (★.go). Every file has a path, taken from the file set.
func namespaceInFinding(ns, path string) string {
	if ns != "" {
		return fmt.Sprintf("namespace %q", ns)
	}
	return fmt.Sprintf("file %s", filepath.Base(path))
}

func fileInFinding(f *fileInfo) string {
	// The core namespace has no name, and the "file X.go" fallback in
	// namespaceInFinding was written for a file with no stem at all. Letting the
	// core fall into it would say "private to file client.go" about a
	// declaration every other core file may use — telling the reader something
	// the analyzer does not believe.
	if f.core {
		return "the core namespace"
	}
	return namespaceInFinding(f.ns, f.path)
}

// qualifyFindingReaches reports whether the naming rule reaches a declaration at all.
//
// It reaches an exported declaration when rules.naming.exported says so —
// inside the package an exported name is read as bare as any other, which is
// the reading the namespace mark exists for — and never reaches the core
// namespace, whose prefix is empty and so has nothing to require.
//
// A member never carries a namespace: it is written inside its type and read
// through it. A method with a receiver is read through the receiver too, which
// names the unit its type belongs to. That answers the ownership question only
// while the two are the same unit. A method filed away from its type points the
// reader at a namespace that does not hold it, so the rule reaches it and asks
// for the namespace it is actually written in.
func (t *target) qualifyFindingReaches(opts Options) bool {
	if t.file.core {
		return false
	}
	switch {
	case t.contained:
		return false
	case t.kind == kindMethod:
		if !t.foreignMethod() {
			return false
		}
	}
	return !isExported(t.obj.Name()) || opts.NameExported
}
