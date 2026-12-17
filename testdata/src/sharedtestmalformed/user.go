package sharedtestmalformed

// Only //declscope:shared(test), written without spaces, is a scope with a
// parenthesis. Each spelling below is malformed and states nothing, so each
// declaration keeps its default, private, and no unused report follows.

//declscope:shared( test ) // want `malformed scope directive //declscope:shared\( test \): the only scope with a parenthesis is //declscope:shared\(test\), written without spaces`
func userSpacedInside() int { return 1 }

//declscope:shared (test) // want `malformed scope directive //declscope:shared \(test\)`
func userSpacedBefore() int { return 2 }

//declscope:shared() // want `malformed scope directive //declscope:shared\(\)`
func userEmpty() int { return 3 }

//declscope:shared(x) // want `malformed scope directive //declscope:shared\(x\)`
func userOther() int { return 4 }

//declscope:private(test) // want `malformed scope directive //declscope:private\(test\)`
func userPrivate() int { return 5 }
