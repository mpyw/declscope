//declscope:shared (test) // want `malformed scope directive //declscope:shared \(test\): the only scope with a parenthesis is //declscope:shared\(test\), written without spaces`

package sharedtestmalformedfile

// A malformed spelling before the package clause states nothing either.
func userLoad() int { return 1 }
