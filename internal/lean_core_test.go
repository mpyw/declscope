//go:build leanmodel

// The helpers here stand in for subject.go's scan of the package directory,
// and build a pass's collection, both private to the core, so the file joins
// the core.
//
//declscope:core
//
//declscope:shared // the tests of finding, ignore, surplus and report set what their pass cannot see, and rename's build a collection

package internal

import "golang.org/x/tools/go/analysis"

// leanUnseen sets what c's pass does not see in place of the scan of the
// package directory: all is the partial pass, which reads no file beyond its
// own. The caller marks what else the pass cannot read on the scan returned.
func leanUnseen(c *collection, all bool) *unseenFiles {
	c.unseenScan = &unseenFiles{names: map[string]bool{}, linknamed: map[string]bool{}, all: all}
	return c.unseenScan
}

// leanCollection builds the collection of a pass, as Run does before it
// reports, so that a test can ask the rename guards directly.
func leanCollection(pass *analysis.Pass) *collection {
	return build(pass, DefaultOptions())
}
