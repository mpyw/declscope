package qualifytestsubject

import "testing"

func TestLoad(t *testing.T) { _ = load() + fixture() }

// user_test.go joins the namespace of user.go, so the package still has one
// namespace, and nothing is asked of either file.
func fixture() int { return 1 }
