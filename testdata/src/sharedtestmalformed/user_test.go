//declscope:shared(test) // want `malformed //declscope:shared\(test\) in a test file`

package sharedtestmalformed

import "testing"

// A test file's declaration can only be used from a test file, so
// shared(test) on it would say nothing that private and shared do not.
// Every placement is malformed.

//declscope:shared(test) // want `malformed //declscope:shared\(test\) in a test file`
func userFixture() int { return 7 }

//declscope:shared(test) // want `malformed //declscope:shared\(test\) in a test file`
var (
	userSeed = 8
)

type userCase struct {
	//declscope:shared(test) // want `malformed //declscope:shared\(test\) in a test file`
	name string
}

func TestUser(t *testing.T) {
	//declscope:shared(test) // want `malformed //declscope:shared\(test\) in a test file`
	_ = userFixture() + userSeed + len(userCase{}.name)
	_ = userSpacedInside() + userSpacedBefore() + userEmpty() + userOther() + userPrivate()
}
