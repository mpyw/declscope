package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// binary is the linter under test, built once per process: every test here
// drives the same binary, and a build per test multiplies the memory that a
// full `go test ./...` peaks at.
//
//declscope:shared // TestMain builds it for every test in the package, version_test.go included
var binary string

func TestMain(m *testing.M) {
	if err := coverSetUp(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dir, err := os.MkdirTemp("", "declscope-baseline-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "declscope")
	if out, err := coverBuild("-o", binary).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building the linter: %v\n%s", err, out)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// runBinary executes the binary in dir and returns its combined output and exit
// code. Diagnostics and refusals both exit non-zero, so only a failure to
// start is fatal.
//
//declscope:shared // every subcommand's tests drive the same binary through it
func runBinary(t *testing.T, bin, dir string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	coverEnv(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("running declscope %v: %v\n%s", args, err, out)
		}
		return string(out), exit.ExitCode()
	}
	return string(out), 0
}
