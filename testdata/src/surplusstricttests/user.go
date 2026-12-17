package surplusstricttests

// note's only outside use is in integration_test.go, a namespace of its own.
// The test variant sees it and stays quiet. The ordinary variant does not see
// every file, so the rule switches off there instead of reporting the
// directive on note, whose use it does not see.
//
//declscope:shared
type userCard struct {
	id int
	//declscope:shared(test)
	note int
}
