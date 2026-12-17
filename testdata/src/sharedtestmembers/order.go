package sharedtestmembers

func orderRun() int {
	w, o := MakeUserWide(), MakeUserOpen()
	return w.plain + w.both + o.plain + o.both
}

var _ = orderRun
