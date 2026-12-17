//declscope:shared(test)

package sharedtestenclosed

// cardHeld is used from order.go, and the ignore silences its report, so no
// fix moves it: it keeps the file's directive bound, and cardRun's fix is
// offered.
//
//declscope:ignore boundary
func cardHeld() int { return 1 }

func cardRun() int { return 2 }
