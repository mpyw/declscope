package sharedtestinstances

import "testing"

func orderRead[T interface{ value() int }]() int {
	var v T
	return v.value()
}

type orderBox[T interface{ value() int }] struct{ n int }

func TestOrder(t *testing.T) {
	_ = orderRead[userProbe]() + orderBox[userProbe]{}.n
}
