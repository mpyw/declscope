//go:build leanmodel

// The helper here stands in for subject.go's scan of the package directory,
// which is private to the core, so the file joins the core.
//
//declscope:core
//
//declscope:shared // the tests of finding, ignore, surplus and report set what their pass cannot see

package internal

// leanUnseen sets what c's pass does not see in place of the scan of the
// package directory: all is the partial pass, which reads no file beyond its
// own. The caller marks what else the pass cannot read on the scan returned.
func leanUnseen(c *collection, all bool) *unseenFiles {
	c.unseenScan = &unseenFiles{names: map[string]bool{}, linknamed: map[string]bool{}, all: all}
	return c.unseenScan
}
