//declscope:shared(test)

package sharedtestenclosed

// user is used from order.go, which the file's directive does not admit, so
// the fix writes //declscope:shared on it. Each field that would then be
// wider than its uses is narrowed in the same edit: name, which nothing
// else reads, to private, and tag, which a test reads, to shared(test).
type user struct {
	name string
	tag  int
	id   int
}

// userProbe is used by a test alone, and keeps the file's directive bound.
func userProbe() int { return 1 }
