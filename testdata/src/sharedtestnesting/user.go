//declscope:shared(test)

package sharedtestnesting

// The file's shared(test) reaches every declaration here that does not
// state its own scope.

// userProbe is used by a test file alone, which the file's directive admits.
func userProbe() int { return 1 }

// userLoad is used from a non-test file, which the file's directive does not
// admit: the fix writes //declscope:shared above it.
func userLoad() int { return 2 }

// userBase is embedded by order.go's type, and its field is promoted there.
//
//declscope:shared
type userBase struct {
	//declscope:shared(test)
	seq int
}
