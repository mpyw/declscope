package main_test

import (
	"os"
	"path/filepath"
	"testing"
)

// testModule is the go.mod every temporary module here is built around.
//
//declscope:shared // every subcommand's tests lay out a module with it
const testModule = "module example.com/declscopetest\n\ngo 1.25\n"

// writeModuleFile writes one file of a temporary module, creating its
// directories.
//
//declscope:shared // every subcommand's tests lay out a module with it
func writeModuleFile(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readModuleFile returns the content of a file in a temporary module, failing
// the test if it cannot be read.
//
//declscope:shared // baseline_test.go reads back what a subcommand wrote
func readModuleFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
