package sharedtesttypeset

import "testing"

type orderRow struct{ count int }

func orderMake[T userRow | orderRow]() T { return T{1} }

func TestOrder(t *testing.T) { _ = orderMake[orderRow]() }
