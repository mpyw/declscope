package sharedtestcells

func orderRun() int {
	return userPlain() + userBoth() + userOpenPlain() + userOpenBoth() + userSharedPlain() + userSharedBoth()
}

var _ = orderRun
