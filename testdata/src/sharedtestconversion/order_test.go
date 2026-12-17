package sharedtestconversion

import "testing"

func TestOrder(t *testing.T) {
	var v interface{ value() int } = probe{}
	_ = v
}
