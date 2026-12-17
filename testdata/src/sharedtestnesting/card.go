package sharedtestnesting

// A block's shared(test) reaches each spec; a spec a non-test file reads
// states shared beneath it.
//
//declscope:shared(test)
const (
	cardLimit = 3
	cardFloor = 4
)

// A type's shared(test) reaches its fields; note is read outside the tests.
//
//declscope:shared(test)
type card struct {
	id   int
	note int
}

func MakeCard() card { return card{} }
