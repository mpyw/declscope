package qualifyxtest_test

// An external test package holds only _test.go files. Its own files form two
// namespaces, add and fixture, so the rule asks.
//
//declscope:shared
func counted() int { return 3 } // want `func counted does not carry namespace "fixture" anywhere in its name; move it to the file it belongs to, or give it a name that carries "fixture" \(fixtureCounted is one candidate, not necessarily the best\)`
