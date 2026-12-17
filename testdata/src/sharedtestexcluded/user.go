package sharedtestexcluded

// userFixture is used by a test of another namespace, and named by
// other.go, a non-test file the build excludes. That file may use it from
// production code, which shared(test) would not admit, so the fix writes
// //declscope:shared.
func userFixture() int { return 1 }
