package sharedtestconversion

var _ interface{ value() int } = plain{}
