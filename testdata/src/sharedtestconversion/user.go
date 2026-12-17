package sharedtestconversion

// probe's method is reached only through the interface conversion in
// order_test.go, which spells neither the method nor its name in a call.
//
//declscope:shared
type probe struct{}

//declscope:shared
func (probe) value() int { return 1 }

// plain's method is reached through a conversion in order.go, a non-test
// file, so shared stays.
//
//declscope:shared
type plain struct{}

//declscope:shared
func (plain) value() int { return 2 }
