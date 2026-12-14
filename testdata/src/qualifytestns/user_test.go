package qualifytestns

import "testing"

func TestLoad(t *testing.T) { _ = load() + fixture() + userSeed() }

// The test files hold a second namespace, helpers, so a test declaration
// must carry its own, though load in user.go need not.
func fixture() int { return build() } // want `func fixture does not carry namespace "user" anywhere in its name; move it to the file it belongs to, or give it a name that carries "user" \(userFixture is one candidate, not necessarily the best\)`

func userSeed() int { return 2 }
