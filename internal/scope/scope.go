// Package scope defines the pseudo visibility levels that declscope layers on
// top of Go's exported/unexported distinction.
package scope

// Scope is a pseudo visibility level.
//
// Go only distinguishes exported from unexported, which means every unexported
// package-level identifier is visible to the whole package. Scope narrows that
// to a namespace, the way an unmodified item is narrow to its module in Rust.
// The name of a declaration never decides its scope: a directive states it, and
// the configured default applies otherwise.
//
// The levels are ordered by who may use the declaration, narrowest first, so
// that each admits every use the one before it admits (Admits). Code that
// picks a level picks it over that order (Narrowest), and code that compares
// two levels compares their order, never "is it private".
//
// There is no public level. Everything is checked within a single package, so a
// use beyond the package edge is never seen, and a scope that says "visible
// outside" would name a distinction the analysis cannot make. What is reachable
// from outside the package is simply not declscope's subject.
type Scope int

const (
	// Private is visible only within its own namespace. It is the default,
	// and the zero value: the order puts it first. A Scope that holds no
	// decision is never read as one (a Decl without HasScope, a finding with
	// no fix), so the zero value carries no meaning of its own.
	Private Scope = iota

	// SharedTest is visible within its own namespace and to every _test.go
	// file of the package. It is selected with //declscope:shared(test), and
	// is never a default: it records that tests, and only tests, look into a
	// declaration of another namespace.
	SharedTest

	// Shared is visible anywhere in the package — what Go's unexported
	// already means. It is selected with //declscope:shared, or by configuring
	// it as the default.
	Shared
)

// All lists every level, narrowest first. A new level must be added here, in
// its place in the order; TestScopeAllIsEveryLevel fails otherwise.
var All = []Scope{Private, SharedTest, Shared}

// Use is one use of a declaration, as the scope sees it: whether it is written
// in a _test.go file, and whether that file is in the declaration's own
// namespace. Nothing else about the use decides whether a scope admits it.
type Use struct {
	Test          bool
	SameNamespace bool
}

// Admits reports whether a declaration of this scope may be used from u.
func (s Scope) Admits(u Use) bool {
	switch s {
	case Private:
		return u.SameNamespace
	case SharedTest:
		return u.SameNamespace || u.Test
	case Shared:
		return true
	default:
		return false
	}
}

// Narrowest returns the narrowest scope that admits every use in uses. With no
// use it is Private.
func Narrowest(uses ...Use) Scope {
	// Shared, the last, admits every use.
	for _, s := range All[:len(All)-1] {
		admitsAll := true
		for _, u := range uses {
			if !s.Admits(u) {
				admitsAll = false
				break
			}
		}
		if admitsAll {
			return s
		}
	}
	return Shared
}

func (s Scope) String() string {
	switch s {
	case Private:
		return "private"
	case SharedTest:
		return "shared(test)"
	case Shared:
		return "shared"
	default:
		return "unknown"
	}
}

// Directive returns the comment directive that selects s explicitly.
func (s Scope) Directive() string {
	switch s {
	case Private, SharedTest, Shared:
		return "//declscope:" + s.String()
	default:
		return ""
	}
}

// Parse resolves a directive keyword to its scope. The keyword is the whole
// name of the directive, so shared(test) is one keyword: a spelling with a
// space or another argument is no scope.
func Parse(keyword string) (Scope, bool) {
	for _, s := range All {
		if keyword == s.String() {
			return s, true
		}
	}
	return 0, false
}
