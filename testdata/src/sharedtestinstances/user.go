package sharedtestinstances

// value is reached only by instantiating orderRead and orderBox with
// userProbe in a test file, which satisfies their constraints. No value of
// userProbe is written, so the instances alone place the reach in a test.
//
//declscope:shared
type userProbe struct{}

//declscope:shared
func (userProbe) value() int { return 1 }
