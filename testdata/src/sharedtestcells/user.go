package sharedtestcells

// Each row of the Uses × scope table (#471): no use from another namespace,
// a use from a test file, a use from a non-test file, and both.

func userNone() int { return 0 }

func userTest() int { return 1 }

func userPlain() int { return 2 }

func userBoth() int { return 3 }

//declscope:shared(test)
func userOpenNone() int { return 4 }

//declscope:shared(test)
func userOpenTest() int { return 5 }

//declscope:shared(test)
func userOpenPlain() int { return 6 }

//declscope:shared(test)
func userOpenBoth() int { return 7 }

//declscope:shared
func userSharedNone() int { return 8 }

//declscope:shared
func userSharedTest() int { return 9 }

//declscope:shared
func userSharedPlain() int { return 10 }

//declscope:shared
func userSharedBoth() int { return 11 }

// UserExported is shared by exportedness, so a test-only use is no report.
func UserExported() int { return 12 }
