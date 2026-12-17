//declscope:shared(test)

package sharedtestrestated

// userCard's directive restates the file's, so unused strict deletes it.
// Its field note, which takes the type's scope, is used from order.go, and
// note's boundary fix moves it off the directive in the same run: it does
// not keep the deletion back.
//
//declscope:shared(test)
type userCard struct {
	id   int
	note int
}

//declscope:shared // order.go reads its notes
func userMake() userCard { return userCard{} }

// userProbe keeps the file's directive in use.
func userProbe() int { return 1 }
