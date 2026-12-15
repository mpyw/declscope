//go:build leanmodel

// The test here holds ignore.go's report of an unused ignore to the Lean
// model.
//
//declscope:namespace ignore

package internal

import (
	"encoding/json"
	"go/token"
	"slices"
	"testing"

	"golang.org/x/tools/go/analysis"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/rule"
)

// leanIgnore is one ignore of UnusedIgnore.File with its verdict.
type leanIgnore struct {
	Names    string `json:"names"`
	Silenced bool   `json:"silenced"`
	Reported bool   `json:"reported"`
}

// leanIgnoreRow is one row of UnusedIgnore.File.all with its verdicts.
type leanIgnoreRow struct {
	FileLevel []leanIgnore   `json:"fileLevel"`
	Groups    [][]leanIgnore `json:"groups"`
}

const leanIgnoreInputs = 43 * 43 * 7

// leanIgnoreRules is a rule list for each way an ignore can speak of the
// unused rule. The two lists of other rules differ, so that two such ignores
// in one group are not a duplicate.
func leanIgnoreRules(names string, nth int) []rule.Rule {
	switch names {
	case "unused":
		return []rule.Rule{rule.Unused}
	case "bare":
		return nil
	}
	return [][]rule.Rule{{rule.Boundary}, {rule.Directive}}[nth%2]
}

// TestUnusedIgnoreAgreesWithLean holds the unused-ignore report
// (reportUnusedIgnores, then problemsLeftByIgnores, as report runs them) to
// UnusedIgnore.reported, under every mode and in both orders of the ignores.
// An ignore that silenced something is one already marked used.
func TestUnusedIgnoreAgreesWithLean(t *testing.T) {
	rows := leanTable[leanIgnoreRow](t, "ignore")
	if len(rows) != leanIgnoreInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanIgnoreInputs)
	}
	seen := make(map[string]bool)
	reported := map[bool]int{}
	for _, r := range rows {
		key, _ := json.Marshal(r)
		if seen[string(key)] {
			t.Fatalf("the Lean model gave %s twice", key)
		}
		seen[string(key)] = true
		type placed struct {
			want     leanIgnore
			fileWide bool
			group    int
		}
		var all []placed
		for _, ig := range r.FileLevel {
			all = append(all, placed{want: ig, fileWide: true})
		}
		for g, group := range r.Groups {
			for _, ig := range group {
				all = append(all, placed{want: ig, group: g})
			}
		}
		for _, reversed := range []bool{false, true} {
			for _, mode := range []string{"off", "loose", "strict"} {
				fset := token.NewFileSet()
				tf := fset.AddFile("/p/user.go", -1, 1000)
				fi := &fileInfo{path: "/p/user.go", ns: "user"}
				c := &collection{files: []*fileInfo{fi}}
				leanUnseen(c, false)
				groups := make([][]directive.Ignore, len(r.Groups))
				var igs []directive.Ignore
				for i, p := range all {
					off := 10 + 10*i
					if reversed {
						off = 10 + 10*(len(all)-1-i)
					}
					ig := directive.Ignore{Pos: tf.Pos(off), Rules: leanIgnoreRules(p.want.Names, i)}
					igs = append(igs, ig)
					if p.fileWide {
						fi.ignores = append(fi.ignores, ig)
					} else {
						groups[p.group] = append(groups[p.group], ig)
					}
				}
				for i, p := range all {
					s := c.siteOfIgnore(igs[i])
					s.fileLevel = p.fileWide
					s.used = p.want.Silenced
					if !p.fileWide {
						s.siblings = groups[p.group]
						s.decls = []string{"load"}
					}
				}
				opts := DefaultOptions()
				opts.Unused = leanUnusedModes[mode]
				pass := &analysis.Pass{Fset: fset}
				c.reportUnusedIgnores(pass, opts)
				c.problems = c.problemsLeftByIgnores(pass)
				for i, p := range all {
					got := slices.ContainsFunc(c.problems, func(pr directive.Problem) bool {
						return pr.Pos == igs[i].Pos && pr.Rule == rule.Unused
					})
					want := p.want.Reported && mode != "off"
					if got != want {
						t.Errorf("mode %s, reversed %v, ignore %d of row %s: Go reported %v, Lean %v", mode, reversed, i, key, got, want)
					}
					reported[want]++
				}
			}
		}
	}
	if reported[true] == 0 || reported[false] == 0 {
		t.Errorf("%d ignores reported and %d not: want both", reported[true], reported[false])
	}
}
