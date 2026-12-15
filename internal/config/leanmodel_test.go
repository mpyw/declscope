//go:build leanmodel

// The tests read config.go's private resolve and configNames, so they join
// config.go's namespace by name, as sections_test.go does.
//
//declscope:namespace config

package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal"
	"github.com/mpyw/declscope/internal/namespace"
)

// The tests here hold resolve, which applies every config file of the chain
// in turn, to the Lean model in proof/Declscope/Config.lean and Filter.lean.
// Each row of the model's tables is written as real config files in a module
// with three nested directories, and resolve reads them from disk. They need
// DECLSCOPE_LEAN_MODEL set to the built declscopemodel binary, as the tests in
// internal/lean_test.go do. A missing binary fails the test.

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
	seen := make(map[string]bool)
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if seen[sc.Text()] {
			t.Fatalf("declscopemodel %s printed %q twice", table, sc.Text())
		}
		seen[sc.Text()] = true
		var r R
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("declscopemodel %s printed %q: %v", table, sc.Text(), err)
		}
		rows = append(rows, r)
	}
	return rows
}

// leanChain is a module whose root holds two nested directories, outermost
// first, and the config file body last written in each, nil for none. The
// package is the innermost directory.
type leanChain struct {
	dirs    []string
	written []*string
}

func newLeanChain(t *testing.T) *leanChain {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirs := []string{root, filepath.Join(root, "a"), filepath.Join(root, "a", "b")}
	if err := os.MkdirAll(dirs[2], 0o700); err != nil {
		t.Fatal(err)
	}
	return &leanChain{dirs: dirs, written: make([]*string, len(dirs))}
}

// resolve writes one config file per body, from the module root down, and
// resolves the package. A directory past the last body holds no config file.
// A file already holding its body is not written again.
func (c *leanChain) resolve(t *testing.T, bodies []string) internal.Options {
	t.Helper()
	for i, d := range c.dirs {
		path := filepath.Join(d, configNames[0])
		switch {
		case i < len(bodies) && (c.written[i] == nil || *c.written[i] != bodies[i]):
			if err := os.WriteFile(path, []byte(bodies[i]), 0o600); err != nil {
				t.Fatal(err)
			}
			c.written[i] = &bodies[i]
		case i >= len(bodies) && c.written[i] != nil:
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			c.written[i] = nil
		}
	}
	opts, chain, err := resolve(c.dirs[2], "")
	if err != nil {
		t.Fatalf("resolve with %q: %v", bodies, err)
	}
	if len(chain) != len(bodies) {
		t.Fatalf("resolve with %q read %d config files, want %d", bodies, len(chain), len(bodies))
	}
	return opts
}

// leanYAML states one key, given by its path of sections, as YAML.
func leanYAML(path []string, value string) string {
	var b strings.Builder
	for i, key := range path {
		b.WriteString(strings.Repeat("  ", i) + key + ":")
		if i < len(path)-1 {
			b.WriteString("\n")
		}
	}
	b.WriteString(" " + value + "\n")
	return b.String()
}

// leanValueKey is one value key of the config, with the two values the model's
// first and second stand for.
type leanValueKey struct {
	path          []string
	first, second string
	read          func(internal.Options) string
}

var leanValueKeys = []leanValueKey{
	{[]string{"defaults", "unexported"}, "shared", "private", func(o internal.Options) string { return o.Unexported.String() }},
	{[]string{"rules", "naming", "qualify"}, "always", "ondemand", func(o internal.Options) string { return o.Qualify.String() }},
	{[]string{"rules", "naming", "exported"}, "true", "false", func(o internal.Options) string { return strconv.FormatBool(o.NameExported) }},
	{[]string{"rules", "naming", "fix"}, "true", "false", func(o internal.Options) string { return strconv.FormatBool(o.NamingFix) }},
	{[]string{"rules", "boundary"}, "off", "on", func(o internal.Options) string { return o.Boundary.String() }},
	{[]string{"rules", "surplus"}, "off", "loose", func(o internal.Options) string { return o.Surplus.String() }},
	{[]string{"rules", "unused"}, "off", "loose", func(o internal.Options) string { return o.Unused.String() }},
	// An absolute path, so that where a relative one is resolved stays out of
	// the comparison.
	{[]string{"baseline"}, "/first.yaml", "/second.yaml", func(o internal.Options) string { return o.BaselinePath }},
}

// leanValueRow is one row of Config.valueTable: what each file of the chain
// states, outermost first, and the value Config.pick gives.
type leanValueRow struct {
	Chain []string `json:"chain"`
	Value string   `json:"value"`
}

// leanValueInputs is the size of Config.valueTable: chains of up to three
// files, each leaving the key unset or stating one of two values.
const leanValueInputs = 1 + 3 + 9 + 27

// TestValuesAgreeWithLean holds every value key to Config.pick. A file that
// leaves the key unset is written both ways YAML can say so: without the key,
// and with the key null.
func TestValuesAgreeWithLean(t *testing.T) {
	rows := leanTable[leanValueRow](t, "values")
	if len(rows) != leanValueInputs {
		t.Fatalf("declscopemodel values printed %d rows, want %d", len(rows), leanValueInputs)
	}
	chain := newLeanChain(t)
	builtin := internal.DefaultOptions()
	for _, k := range leanValueKeys {
		want := map[string]string{"builtin": k.read(builtin), "first": k.first, "second": k.second}
		for _, unset := range []string{"absent", "~"} {
			for _, r := range rows {
				bodies := make([]string, len(r.Chain))
				for i, s := range r.Chain {
					switch {
					case s == "first":
						bodies[i] = leanYAML(k.path, k.first)
					case s == "second":
						bodies[i] = leanYAML(k.path, k.second)
					case unset == "~":
						bodies[i] = leanYAML(k.path, unset)
					}
				}
				if got := k.read(chain.resolve(t, bodies)); got != want[r.Value] {
					t.Errorf("%s over %v (unset written %s): Go gives %q, the model %s (%q)",
						strings.Join(k.path, "."), r.Chain, unset, got, r.Value, want[r.Value])
				}
			}
		}
	}
}

// leanVocabularyFile is one file of a row of Config.vocabTable: its entry for
// each of two namespaces. Nil is an absent key, and an empty list is one
// written empty.
type leanVocabularyFile struct {
	A *[]string `json:"a"`
	B *[]string `json:"b"`
}

type leanVocabularyRow struct {
	Chain []leanVocabularyFile `json:"chain"`
	A     []string             `json:"a"`
	B     []string             `json:"b"`
}

// leanVocabularyInputs is the size of Config.vocabTable: chains of up to three
// files, each with one of four entries for each of two namespaces.
const leanVocabularyInputs = 1 + 16 + 256 + 4096

// leanVocabularySpellings are the ways each file may spell the key of the
// model's two namespaces. Each spelling names the same namespace (#437).
var leanVocabularySpellings = [2][]string{
	{"user_id", "userId", "User-ID"},
	{"mouse", "Mouse"},
}

// leanVocabularyEmpty are the three ways YAML writes an empty list, all of
// which state nothing (#435).
var leanVocabularyEmpty = []string{" []", " ~", ""}

// TestVocabularyAgreesWithLean holds the vocabulary merge to
// Config.vocabulary. Each row is written three times. Each time an empty entry
// is written another way, and each file spells each key another way.
func TestVocabularyAgreesWithLean(t *testing.T) {
	rows := leanTable[leanVocabularyRow](t, "vocabulary")
	if len(rows) != leanVocabularyInputs {
		t.Fatalf("declscopemodel vocabulary printed %d rows, want %d", len(rows), leanVocabularyInputs)
	}
	chain := newLeanChain(t)
	keys := [2]string{namespace.Key("userID"), namespace.Key("mouse")}
	for v, empty := range leanVocabularyEmpty {
		for _, r := range rows {
			bodies := make([]string, len(r.Chain))
			for i, f := range r.Chain {
				var b strings.Builder
				for n, entry := range []*[]string{f.A, f.B} {
					if entry == nil {
						continue
					}
					spellings := leanVocabularySpellings[n]
					b.WriteString("      " + spellings[(v+i)%len(spellings)] + ":")
					if len(*entry) == 0 {
						b.WriteString(empty + "\n")
					} else {
						b.WriteString(" [" + strings.Join(*entry, ", ") + "]\n")
					}
				}
				if b.Len() > 0 {
					bodies[i] = "rules:\n  naming:\n    vocabulary:\n" + b.String()
				}
			}
			opts := chain.resolve(t, bodies)
			for n, want := range [][]string{r.A, r.B} {
				if got := opts.Vocabulary[keys[n]]; !slices.Equal(got, want) {
					t.Errorf("namespace %s over %q: Go gives %v, the model %v", keys[n], bodies, got, want)
				}
			}
		}
	}
}

type leanFilterLevel struct {
	Only []bool `json:"only"`
	Omit []bool `json:"omit"`
}

type leanFilterRow struct {
	Chain       []leanFilterLevel `json:"chain"`
	Skips       bool              `json:"skips"`
	Cancelled   bool              `json:"cancelled"`
	NearestOnly int               `json:"nearestOnly"`
}

// leanFilterInputs is the size of Filter.table: chains of up to two files with
// up to two patterns per list, and chains of three with up to one.
const leanFilterInputs = 1 + 49 + 49*49 + 9*9*9

// leanFilterPattern writes the j-th pattern of a list in the file in dir, one
// that matches path or one that does not. The first is anchored to dir, so it
// matches only from the right file. The second floats.
func leanFilterPattern(t *testing.T, dir, path string, j int, matches bool) string {
	t.Helper()
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	rel = filepath.ToSlash(rel)
	switch {
	case j == 0 && matches:
		return "/" + rel
	case j == 0:
		return "/" + rel + ".bak"
	case matches:
		return "**/" + filepath.Base(path)
	default:
		return "**/other.go"
	}
}

// TestFilterAgreesWithLean holds Skips, CancelledAbove and NearestOnly, over
// the options resolve builds, to Filter.lean. An empty list is written both
// ways: without the key, and as [].
func TestFilterAgreesWithLean(t *testing.T) {
	rows := leanTable[leanFilterRow](t, "filter")
	if len(rows) != leanFilterInputs {
		t.Fatalf("declscopemodel filter printed %d rows, want %d", len(rows), leanFilterInputs)
	}
	chain := newLeanChain(t)
	dirs := chain.dirs
	path := filepath.Join(dirs[2], "f.go")
	var cancelled int
	for _, emptyAbsent := range []bool{true, false} {
		for _, r := range rows {
			bodies := make([]string, len(r.Chain))
			for i, l := range r.Chain {
				var b strings.Builder
				for _, list := range []struct {
					key     string
					matches []bool
				}{{"only", l.Only}, {"omit", l.Omit}} {
					if len(list.matches) == 0 && emptyAbsent {
						continue
					}
					patterns := make([]string, len(list.matches))
					for j, m := range list.matches {
						patterns[j] = strconv.Quote(leanFilterPattern(t, dirs[i], path, j, m))
					}
					fmt.Fprintf(&b, "  %s: [%s]\n", list.key, strings.Join(patterns, ", "))
				}
				if b.Len() > 0 {
					bodies[i] = "filter:\n" + b.String()
				}
			}
			opts := chain.resolve(t, bodies)
			if got := opts.Skips(path); got != r.Skips {
				t.Errorf("Skips over %q: Go gives %v, the model %v", bodies, got, r.Skips)
			}
			if got := opts.CancelledAbove(path); got != r.Cancelled {
				t.Errorf("CancelledAbove over %q: Go gives %v, the model %v", bodies, got, r.Cancelled)
			}
			if r.Cancelled {
				cancelled++
			}
			p, ok := opts.NearestOnly()
			switch {
			case ok != (r.NearestOnly >= 0):
				t.Errorf("NearestOnly over %q: Go finds one %v, the model %v", bodies, ok, r.NearestOnly >= 0)
			case ok && p.Base != dirs[r.NearestOnly]:
				t.Errorf("NearestOnly over %q: Go names %s, the model %s", bodies, p.Base, dirs[r.NearestOnly])
			}
		}
	}
	// The blame is the claim the report rests on, so the table must reach it.
	if cancelled == 0 {
		t.Error("no row of the table is CancelledAbove")
	}
}
