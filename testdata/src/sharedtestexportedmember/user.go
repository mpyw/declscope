package sharedtestexportedmember

// userBox is spelled from another namespace by a test alone, but its
// exported field Value, which states no scope, is read from order.go. A
// directive on userBox would reach Value, so the fix writes
// //declscope:shared, not //declscope:shared(test).
type userBox struct {
	Value int
}

//declscope:shared // order.go reads its values
func userNew() userBox { return userBox{} }
