package qualifyxtest_test

import (
	"testing"

	"qualifyxtest"
)

func TestAdd(t *testing.T) {
	if qualifyxtest.Add(1, 2) != counted() {
		t.Fail()
	}
}
