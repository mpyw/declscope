//go:build leanmodel

// leanCollection builds a pass's collection, which calls the core-private
// build, so this bridge joins the core.
//
//declscope:core
//
//declscope:shared // lean_rename_test.go builds a collection for safeToRename

package internal

import "golang.org/x/tools/go/analysis"

// leanCollection builds the collection of a pass, as Run does before it
// reports, so that a test can ask the rename guard directly.
func leanCollection(pass *analysis.Pass) *collection {
	return build(pass, DefaultOptions())
}
