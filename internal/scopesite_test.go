package internal

import (
	"errors"
	"fmt"
	"go/token"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// scopesiteRemovalPass is a pass over one file holding content, and the
// position of the directive written at the first "//declscope:" in it. The
// deletion is only a text edit, so nothing needs to parse.
func scopesiteRemovalPass(t testing.TB, content string) (*analysis.Pass, token.Pos) {
	t.Helper()
	off := strings.Index(content, "//declscope:")
	if off < 0 {
		t.Fatalf("no directive in %q", content)
	}
	fset := token.NewFileSet()
	tf := fset.AddFile("a.go", -1, len(content))
	tf.SetLinesForContent([]byte(content))
	pass := &analysis.Pass{
		Fset:     fset,
		ReadFile: func(string) ([]byte, error) { return []byte(content), nil },
		ResultOf: map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(nil)},
	}
	return pass, tf.Pos(off)
}

// TestScopesiteRemoval pins the text the strict fix leaves. The analysistest
// goldens compare after gofmt, which would hide a doubled blank line or a
// changed line ending, so the bytes are compared here.
func TestScopesiteRemoval(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{
			name: "the bare // separating it from a doc comment goes with it",
			in:   "package x\n\n// f does.\n//\n//declscope:private\nfunc f() {}\n",
			want: "package x\n\n// f does.\nfunc f() {}\n",
		},
		{
			name: "the separator stays when a directive follows",
			in:   "package x\n\n// f does.\n//\n//declscope:private\n//declscope:ignore qualify\nfunc f() {}\n",
			want: "package x\n\n// f does.\n//\n//declscope:ignore qualify\nfunc f() {}\n",
		},
		{
			name: "the separator stays when the doc goes on",
			in:   "package x\n\n// f does.\n//\n//declscope:private\n// And more.\nfunc f() {}\n",
			want: "package x\n\n// f does.\n//\n// And more.\nfunc f() {}\n",
		},
		{
			name: "alone above a declaration, the blank line before it stays",
			in:   "package x\n\n//declscope:private\nfunc f() {}\n",
			want: "package x\n\nfunc f() {}\n",
		},
		{
			name: "at the start of the file, the blank line after it goes",
			in:   "//declscope:private\n\npackage x\n",
			want: "package x\n",
		},
		{
			name: "between blank lines, one of them goes",
			in:   "//go:build linux\n\n//declscope:private\n\npackage x\n",
			want: "//go:build linux\n\npackage x\n",
		},
		{
			name: "flush against the package clause, only its line goes",
			in:   "// Package x does.\n//\n//declscope:private\npackage x\n",
			want: "// Package x does.\npackage x\n",
		},
		{
			name: "trailing code, the comment and the space before it go",
			in:   "package x\n\ntype t struct {\n\tside int //declscope:private // why\n}\n",
			want: "package x\n\ntype t struct {\n\tside int\n}\n",
		},
		{
			name: "trailing code at the end of a file with no final newline",
			in:   "package x\n\nvar v int //declscope:private",
			want: "package x\n\nvar v int",
		},
		{
			name: "trailing code in a CRLF file, the line ending stays",
			in:   "package x\r\n\r\nvar v int //declscope:private\r\n",
			want: "package x\r\n\r\nvar v int\r\n",
		},
		{
			name: "alone in a CRLF file, with its separator",
			in:   "package x\r\n\r\n// f does.\r\n//\r\n//declscope:private\r\nfunc f() {}\r\n",
			want: "package x\r\n\r\n// f does.\r\nfunc f() {}\r\n",
		},
		{
			name: "at the start of a CRLF file, with the blank line after it",
			in:   "//declscope:private\r\n\r\npackage x\r\n",
			want: "package x\r\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pass, pos := scopesiteRemovalPass(t, tc.in)
			edit, ok := (&collection{}).scopesiteRemoval(pass, pos)
			if !ok {
				t.Fatal("no edit")
			}
			tf := pass.Fset.File(pos)
			start, end := tf.Offset(edit.Pos), tf.Offset(edit.End)
			got := tc.in[:start] + string(edit.NewText) + tc.in[end:]
			if got != tc.want {
				t.Errorf("got\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// TestScopesiteRemovalFailsSafe pins that a file the pass cannot read as it
// was parsed yields no fix rather than a wrong one. A pass built by hand, as
// the survey builds one, has no ReadFile at all.
func TestScopesiteRemovalFailsSafe(t *testing.T) {
	const content = "package x\n\n//declscope:private\nfunc f() {}\n"
	for _, tc := range []struct {
		name  string
		setup func(*analysis.Pass, token.Pos) token.Pos
	}{
		{"no ReadFile", func(p *analysis.Pass, pos token.Pos) token.Pos {
			p.ReadFile = nil
			return pos
		}},
		{"a position in no file", func(_ *analysis.Pass, _ token.Pos) token.Pos {
			return token.NoPos
		}},
		{"a read error", func(p *analysis.Pass, pos token.Pos) token.Pos {
			p.ReadFile = func(string) ([]byte, error) { return nil, errors.New("gone") }
			return pos
		}},
		{"a file shorter than it was parsed", func(p *analysis.Pass, pos token.Pos) token.Pos {
			p.ReadFile = func(string) ([]byte, error) { return []byte("package x\n"), nil }
			return pos
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pass, pos := scopesiteRemovalPass(t, content)
			if edit, ok := (&collection{}).scopesiteRemoval(pass, tc.setup(pass, pos)); ok {
				t.Errorf("got an edit %+v, want none", edit)
			}
		})
	}
}

// TestScopesiteRemovalReadsOnce pins that the removal reads a file once per
// pass, through the cache the insertion fix fills, however many directives the
// file holds.
func TestScopesiteRemovalReadsOnce(t *testing.T) {
	const content = "package x\n\n//declscope:private\nfunc f() {}\n\n//declscope:private\nfunc g() {}\n"
	pass, first := scopesiteRemovalPass(t, content)
	reads := 0
	pass.ReadFile = func(string) ([]byte, error) {
		reads++
		return []byte(content), nil
	}
	second := first + token.Pos(strings.LastIndex(content, "//declscope:")-strings.Index(content, "//declscope:"))
	c := &collection{}
	for _, pos := range []token.Pos{first, second} {
		if _, ok := c.scopesiteRemoval(pass, pos); !ok {
			t.Fatalf("no edit at %d", pos)
		}
	}
	if reads != 1 {
		t.Errorf("read the file %d times, want 1", reads)
	}
}

// BenchmarkScopesiteRemoval removes every directive from one file holding
// 5,000 of them, as a strict pass over such a file does. The cost of one
// removal must not grow with the file.
func BenchmarkScopesiteRemoval(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("package x\n\n")
	var offs []int
	for i := range 5000 {
		offs = append(offs, sb.Len())
		fmt.Fprintf(&sb, "//declscope:private\nfunc f%d() {}\n\n", i)
	}
	content := sb.String()
	pass, first := scopesiteRemovalPass(b, content)
	b.ReportAllocs()
	for b.Loop() {
		c := &collection{}
		for _, off := range offs {
			if _, ok := c.scopesiteRemoval(pass, first+token.Pos(off-offs[0])); !ok {
				b.Fatalf("no edit at %d", off)
			}
		}
	}
}

// TestScopesiteFileVsContainerPrecedence pins that a type's directive outranks
// a file-level directive in both directions, and that the boundary diagnostic
// names the type when the type decided.
func TestScopesiteFileVsContainerPrecedence(t *testing.T) {
	t.Run("type private overrides file shared", func(t *testing.T) {
		var user fixtureSource
		user.add("//declscope:shared")
		user.add("")
		user.add("package p")
		user.add("")
		user.add("//declscope:private")
		user.add("type Box struct {")
		user.mark("field", "\tval int")
		user.add("}")
		files := map[string]string{
			"user.go":  user.text(),
			"order.go": "package p\n\nvar _ = Box{}.val\n",
		}
		diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, DefaultOptions())
		diag, ok := diags[string(rule.Boundary)][user.marks["field"]]
		if !ok {
			t.Fatal("expected boundary report on Box.val")
		}
		if !strings.Contains(diag.Message, "on Box") {
			t.Errorf("message = %q, want it to name Box (container) rather than file", diag.Message)
		}
	})

	t.Run("type shared overrides file private", func(t *testing.T) {
		var user fixtureSource
		user.add("//declscope:private")
		user.add("")
		user.add("package p")
		user.add("")
		user.add("//declscope:shared")
		user.add("type Box struct {")
		user.mark("field", "\tval int")
		user.add("}")
		files := map[string]string{
			"user.go":  user.text(),
			"order.go": "package p\n\nvar _ = Box{}.val\n",
		}
		diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, DefaultOptions())
		if got, _ := diags.at(string(rule.Boundary), user.marks["field"]); got {
			t.Errorf("unexpected boundary report on Box.val under type //declscope:shared")
		}
	})
}

// TestScopesiteNestedRedundantRemoval pins that scopesiteRemovals walks past
// outer directives deleted in the same run and stops at the first surviving
// outer directive.
func TestScopesiteNestedRedundantRemoval(t *testing.T) {
	t.Run("nested redundant shared deleted together in one pass", func(t *testing.T) {
		var user fixtureSource
		user.mark("file", "//declscope:shared")
		user.add("")
		user.add("package p")
		user.add("")
		user.mark("decl", "//declscope:shared")
		user.add("func helper() {}")
		files := map[string]string{
			"user.go":  user.text(),
			"order.go": "package p\n\nvar _ = helper\n",
		}
		opts := DefaultOptions()
		opts.Unexported = scope.Shared
		opts.Surplus = rule.SurplusModeStrict
		opts.Unused = rule.UnusedModeStrict
		diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, opts)
		for _, mark := range []string{"file", "decl"} {
			got, fixed := diags.at(string(rule.Unused), user.marks[mark])
			if !got || !fixed {
				t.Errorf("%s: unused=%v fixed=%v, want true/true", mark, got, fixed)
			}
		}
	})

	t.Run("inner shared withheld when outer shared survives", func(t *testing.T) {
		var user fixtureSource
		user.add("//declscope:shared")
		user.add("")
		user.add("package p")
		user.add("")
		user.add("func kept() {}")
		user.add("")
		user.mark("decl", "//declscope:shared")
		user.add("func helper() {}")
		files := map[string]string{
			"user.go":  user.text(),
			"order.go": "package p\n\nvar _ = kept\nvar _ = helper\n",
		}
		opts := DefaultOptions()
		opts.Unexported = scope.Private
		opts.Surplus = rule.SurplusModeStrict
		opts.Unused = rule.UnusedModeStrict
		diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, opts)
		got, fixed := diags.at(string(rule.Unused), user.marks["decl"])
		if !got || fixed {
			t.Errorf("decl: unused=%v fixed=%v, want true/false (outer shared survives)", got, fixed)
		}
	})

	t.Run("spec deleted with its block under a file directive whose report names nothing", func(t *testing.T) {
		var user fixtureSource
		user.mark("file", "//declscope:private")
		user.add("")
		user.add("package p")
		user.add("")
		user.add("func crossed() {}")
		user.add("")
		user.mark("block", "//declscope:private")
		user.add("var (")
		user.mark("spec", "\t//declscope:private")
		user.add("\tlocal = 1")
		user.add(")")
		files := map[string]string{
			"user.go":  user.text(),
			"order.go": "package p\n\nvar _ = crossed\n",
		}
		opts := DefaultOptions()
		opts.Unexported = scope.Private
		opts.Unused = rule.UnusedModeStrict
		diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, opts)
		if got, fixed := diags.at(string(rule.Unused), user.marks["file"]); !got || fixed {
			t.Errorf("file: unused=%v fixed=%v, want true/false", got, fixed)
		}
		if got, fixed := diags.at(string(rule.Unused), user.marks["block"]); !got || !fixed {
			t.Errorf("block: unused=%v fixed=%v, want true/true", got, fixed)
		}
		if got, fixed := diags.at(string(rule.Unused), user.marks["spec"]); !got || !fixed {
			t.Errorf("spec: unused=%v fixed=%v, want true/true (the file's report reads the same after)", got, fixed)
		}
	})

	t.Run("deletion follows whether the surviving outer report is reworded", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			lines []string
			fixed bool
		}{
			{
				name: "a function under the file directive",
				lines: []string{
					"//declscope:private", "", "package p", "",
					"func crossed() {}", "",
					"MARK//declscope:private", "func local() {}",
				},
				fixed: true,
			},
			{
				// Every declaration states its own scope, one of them the
				// other scope, so the file's report says only that they take
				// a nearer directive's. It would add "or already has". The
				// duplicate keeps the file's directive from being deleted.
				name: "a function that would be the first to take the file directive",
				lines: []string{
					"//declscope:private", "//declscope:private", "", "package p", "",
					"//declscope:shared", "func crossed() {}", "",
					"MARK//declscope:private", "func local() {}",
				},
				fixed: false,
			},
			{
				// The block goes in the same run, so the spec would join the
				// file's directive, as the function above would.
				name: "a spec across a deleted block, the first to take the file directive",
				lines: []string{
					"//declscope:private", "//declscope:private", "", "package p", "",
					"//declscope:shared", "func crossed() {}", "",
					"//declscope:private", "var (",
					"MARK\t//declscope:private", "\tlocal = 1", ")",
				},
				fixed: false,
			},
			{
				// The type's report names the type and never a field.
				name: "a field under its type's directive",
				lines: []string{
					"package p", "",
					"//declscope:private", "type crossed struct {",
					"MARK\t//declscope:private", "\tx int", "}",
				},
				fixed: true,
			},
			{
				name: "a spec under its block's directive",
				lines: []string{
					"package p", "",
					"//declscope:private", "var (",
					"\tcrossed = 1",
					"MARK\t//declscope:private", "\tlocal = 1", ")",
				},
				fixed: false,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var user fixtureSource
				for _, line := range tc.lines {
					if marked, ok := strings.CutPrefix(line, "MARK"); ok {
						user.mark("inner", marked)
					} else {
						user.add(line)
					}
				}
				use := "crossed"
				if strings.Contains(user.text(), "type crossed") {
					use = "crossed{}"
				}
				files := map[string]string{
					"user.go":  user.text(),
					"order.go": "package p\n\nvar _ = " + use + "\n",
				}
				opts := DefaultOptions()
				opts.Unexported = scope.Private
				opts.Unused = rule.UnusedModeStrict
				diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, opts)
				if got, fixed := diags.at(string(rule.Unused), user.marks["inner"]); !got || fixed != tc.fixed {
					t.Errorf("inner: unused=%v fixed=%v, want true/%v", got, fixed, tc.fixed)
				}
			})
		}
	})

	t.Run("inner shared withheld when redundant outer shared is kept by ignore unused", func(t *testing.T) {
		for _, mode := range []rule.SurplusMode{rule.SurplusModeLoose, rule.SurplusModeStrict} {
			t.Run(mode.String(), func(t *testing.T) {
				var user fixtureSource
				user.add("package p")
				user.add("")
				user.add("//declscope:shared")
				user.add("//declscope:ignore unused")
				user.add("type box struct {")
				user.mark("field", "\t//declscope:shared")
				user.add("\tx int")
				user.add("}")
				files := map[string]string{
					"user.go":  user.text(),
					"order.go": "package p\n",
				}
				opts := DefaultOptions()
				opts.Unexported = scope.Shared
				opts.Surplus = mode
				opts.Unused = rule.UnusedModeStrict
				diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, opts)
				if got, fixed := diags.at(string(rule.Unused), user.marks["field"]); !got || fixed {
					t.Errorf("field: unused=%v fixed=%v, want true/false (outer shared survives via ignore unused)", got, fixed)
				}
			})
		}
	})

	t.Run("conflicting or duplicate scope directives on same binding withhold deletion", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			build func(s *fixtureSource)
			mark  string
		}{
			{
				name: "file conflicting",
				build: func(s *fixtureSource) {
					s.mark("dir", "//declscope:shared")
					s.add("//declscope:private")
					s.add("//declscope:ignore directive")
					s.add("")
					s.add("package p")
					s.add("")
					s.add("func Helper() {}")
				},
				mark: "dir",
			},
			{
				name: "file duplicate",
				build: func(s *fixtureSource) {
					s.mark("dir", "//declscope:shared")
					s.add("//declscope:shared")
					s.add("//declscope:ignore directive")
					s.add("")
					s.add("package p")
					s.add("")
					s.add("func Helper() {}")
				},
				mark: "dir",
			},
			{
				name: "func conflicting under redundant file shared",
				build: func(s *fixtureSource) {
					s.add("//declscope:shared")
					s.add("")
					s.add("package p")
					s.add("")
					s.mark("dir", "//declscope:shared")
					s.add("//declscope:private")
					s.add("//declscope:ignore directive")
					s.add("func Helper() {}")
				},
				mark: "dir",
			},
			{
				name: "func duplicate",
				build: func(s *fixtureSource) {
					s.add("package p")
					s.add("")
					s.mark("dir", "//declscope:shared")
					s.add("//declscope:shared")
					s.add("//declscope:ignore directive")
					s.add("func Helper() {}")
				},
				mark: "dir",
			},
			{
				name: "block conflicting",
				build: func(s *fixtureSource) {
					s.add("package p")
					s.add("")
					s.mark("dir", "//declscope:private")
					s.add("//declscope:shared")
					s.add("//declscope:ignore directive")
					s.add("var (")
					s.add("\tlocal = 1")
					s.add(")")
				},
				mark: "dir",
			},
			{
				name: "spec duplicate inside block",
				build: func(s *fixtureSource) {
					s.add("package p")
					s.add("")
					s.add("var (")
					s.mark("dir", "\t//declscope:private")
					s.add("\t//declscope:private")
					s.add("\t//declscope:ignore directive")
					s.add("\tlocal = 1")
					s.add(")")
				},
				mark: "dir",
			},
			{
				name: "type conflicting",
				build: func(s *fixtureSource) {
					s.add("package p")
					s.add("")
					s.mark("dir", "//declscope:private")
					s.add("//declscope:shared")
					s.add("//declscope:ignore directive")
					s.add("type box struct{ x int }")
				},
				mark: "dir",
			},
			{
				name: "member conflicting",
				build: func(s *fixtureSource) {
					s.add("package p")
					s.add("")
					s.add("type Box struct {")
					s.mark("dir", "\t//declscope:shared")
					s.add("\t//declscope:private")
					s.add("\t//declscope:ignore directive")
					s.add("\tField int")
					s.add("}")
				},
				mark: "dir",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var user fixtureSource
				tc.build(&user)
				files := map[string]string{
					"user.go":  user.text(),
					"order.go": "package p\n",
				}
				opts := DefaultOptions()
				opts.Unused = rule.UnusedModeStrict
				diags := fixtureAnalyze(t, t.TempDir(), files, []string{"order.go", "user.go"}, opts)
				if got, fixed := diags.at(string(rule.Unused), user.marks[tc.mark]); !got || fixed {
					t.Errorf("%s: unused=%v fixed=%v, want true/false (extra scope directive on same binding)", tc.name, got, fixed)
				}
			})
		}
	})
}
