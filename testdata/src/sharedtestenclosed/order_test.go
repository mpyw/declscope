package sharedtestenclosed

import "testing"

func TestOrder(t *testing.T) {
	_ = user{}.tag + userProbe() + itemRow()
}
