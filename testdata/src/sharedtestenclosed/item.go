//declscope:shared(test)

package sharedtestenclosed

// itemRow is used from order.go and from a test. Its fix moves it off the
// file's directive, which nothing else here needs, so the directive is
// reported now, and the report names the fix it counts as applied.
func itemRow() int { return 1 }

func itemHelper() int { return 2 }
