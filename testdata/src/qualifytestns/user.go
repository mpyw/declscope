package qualifytestns

// The non-test files form one namespace, so nothing is asked here, even in
// the test variant, where helpers_test.go makes a second.
func load() int { return 1 }
