//declscope:shared(test)

package sharedtestmemberleaving

// right is read from order.go, and its fix writes //declscope:shared on it.
// Nothing else reaches userPair or left from another namespace, so strict
// narrows userPair to private, judged without right, which the fix moves.
type userPair struct {
	left  int
	right int
}

//declscope:shared // order.go reads its pairs
func userMake() userPair { return userPair{} }

// userProbe keeps the file's directive in use.
func userProbe() int { return 1 }
