//go:build leanmodel

// The helpers here serve every test of this package that holds shrink to the
// Lean model in proof/, on every input the model enumerates. It is a copy of
// the reader in internal/lean_test.go, which another package cannot import.
// The tests need DECLSCOPE_LEAN_MODEL set to the built declscopemodel binary
// (cd proof && lake build). A missing binary fails the test: a differential
// test that skips proves nothing.
//
//declscope:shared // every lean_*_test.go file of the package reads the model through it

package shrink_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
)

// leanTable runs declscopemodel and decodes one row per line.
func leanTable[R any](t *testing.T, table string) []R {
	t.Helper()
	bin := os.Getenv("DECLSCOPE_LEAN_MODEL")
	if bin == "" {
		t.Fatal("DECLSCOPE_LEAN_MODEL is not set: run `lake build` in proof/ and set it to proof/.lake/build/bin/declscopemodel")
	}
	out, err := exec.Command(bin, table).Output()
	if err != nil {
		t.Fatalf("declscopemodel %s: %v", table, err)
	}
	var rows []R
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		var r R
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("declscopemodel %s printed %q: %v", table, sc.Text(), err)
		}
		rows = append(rows, r)
	}
	return rows
}
