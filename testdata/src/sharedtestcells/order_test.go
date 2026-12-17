package sharedtestcells

import "testing"

func TestOrder(t *testing.T) {
	_ = userTest() + userBoth() + userOpenTest() + userOpenBoth() + userSharedTest() + userSharedBoth() + UserExported()
	_ = orderFixture()
}

// orderFixture is a test file's declaration. Another test file's use needs
// //declscope:shared, since a test file cannot state shared(test).
func orderFixture() int { return 13 }

// A use from the same namespace, in a test file, is admitted by every scope.
var _ = orderRun()
