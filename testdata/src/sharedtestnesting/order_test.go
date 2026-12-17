package sharedtestnesting

import "testing"

func TestOrder(t *testing.T) {
	_ = userProbe() + cardLimit + MakeCard().id + orderLine{}.seq
}
