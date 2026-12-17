package sharedtestmembers

import "testing"

func TestOrder(t *testing.T) {
	w, o := MakeUserWide(), MakeUserOpen()
	_ = w.tests + w.both + o.tests + o.both
	_ = userWide{} // the types themselves are used from a test file
	_ = userOpen{}
}
