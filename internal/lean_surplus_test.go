//go:build leanmodel

// The tests here hold surplus.go to the Lean model: the members a type's
// boundary fix narrows, and both surplus findings with the strict fix.
//
//declscope:namespace surplus

package internal

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/rule"
)

// leanSurplusNarrowRow is one row of Scope.Run.narrowTable with its verdicts.
type leanSurplusNarrowRow struct {
	Pass              string                    `json:"pass"`
	Surplus           string                    `json:"surplus"`
	UnexportedDefault string                    `json:"unexportedDefault"`
	Blind             bool                      `json:"blind"`
	Members           []leanSurplusNarrowMember `json:"members"`
}

type leanSurplusNarrowMember struct {
	Exported bool   `json:"exported"`
	Own      string `json:"own"`
	Reach    string `json:"reach"`
	Excused  bool   `json:"excused"`
	Narrowed bool   `json:"narrowed"`
}

const leanSurplusNarrowInputs = 2 * 3 * 2 * 2 * (1 + 48 + 48*48)

func TestNarrowAgreesWithLean(t *testing.T) {
	rows := leanTable[leanSurplusNarrowRow](t, "narrow")
	if len(rows) != leanSurplusNarrowInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanSurplusNarrowInputs)
	}
	seen := make(map[string]bool)
	narrowed := map[bool]int{}
	for _, r := range rows {
		key := r
		key.Members = slices.Clone(r.Members)
		for i := range key.Members {
			key.Members[i].Narrowed = false
		}
		k, _ := json.Marshal(key)
		if seen[string(k)] {
			t.Fatalf("the Lean model gave %s twice", k)
		}
		seen[string(k)] = true
		excused := slices.ContainsFunc(r.Members, func(m leanSurplusNarrowMember) bool { return m.Excused })
		// An excuse is an ignore of the surplus rule on the member, or an
		// exported name declared on its line. A pass that cannot read every
		// file is the partial pass (unseenFiles.all), or one where an
		// excluded file writes a name, or where a file is not Go.
		excuses := []bool{false}
		if excused {
			excuses = []bool{false, true}
		}
		blinds := []string{""}
		if r.Blind {
			blinds = []string{"names", "nonGo"}
		}
		for _, bySibling := range excuses {
			for _, blind := range blinds {
				opts := DefaultOptions()
				opts.Unexported = leanScopes[r.UnexportedDefault]
				opts.Surplus = leanSurplusModes[r.Surplus]
				var members []leanCollectMember
				for _, m := range r.Members {
					members = append(members, leanCollectMember{exported: m.Exported, own: m.Own})
				}
				c, typ, mts := leanSurplusNarrowBuild(opts, members, r.Pass == "partial", blind)
				order := &fileInfo{path: "/p/order.go", ns: "order"}
				orderTest := &fileInfo{path: "/p/order_test.go", ns: "order"}
				var unspelled []*target
				for i, m := range r.Members {
					mt := mts[i]
					switch m.Reach {
					case "spelled":
						c.refs[mt.obj] = []ref{{node: ast.NewIdent(mt.obj.Name()), file: order}}
					case "spelledInTest":
						c.refs[mt.obj] = []ref{{node: ast.NewIdent(mt.obj.Name()), file: orderTest}}
					case "unspelled":
						unspelled = append(unspelled, mt)
					}
					if m.Excused && bySibling {
						leanCollectSibling(c, opts, typ, mt)
					} else if m.Excused {
						mt.dir.Ignores = []directive.Ignore{{Pos: token.Pos(200 + i), Rules: []rule.Rule{rule.Surplus}}}
					}
				}
				pass := leanSurplusPass(typ.obj.Pkg())
				if s := c.surplusJudged(pass); !s.blind {
					if !s.gathered {
						s.gathered, s.reached = true, c.surplusReached(pass)
					}
					for _, mt := range unspelled {
						s.reached[mt.obj] = true
					}
				}
				got := c.surplusNarrowedByTypeFix(pass, opts, typ)
				for i, m := range r.Members {
					if slices.Contains(got, mts[i]) != m.Narrowed {
						t.Errorf("excused by a sibling %v, blind by %q, member %d of row %+v: Go narrowed %v, Lean %v", bySibling, blind, i, r, !m.Narrowed, m.Narrowed)
					}
					narrowed[m.Narrowed]++
				}
			}
		}
	}
	if narrowed[true] == 0 || narrowed[false] == 0 {
		t.Errorf("%d members narrowed and %d not: want both", narrowed[true], narrowed[false])
	}
}

// leanSurplusNarrowBuild writes a type that states nothing, with its members, for a
// pass that is partial or blind for the reason named.
func leanSurplusNarrowBuild(opts Options, members []leanCollectMember, partial bool, blind string) (*collection, *target, []*target) {
	c, typ, mts := leanCollectType(opts, false, "none", "none", "none", members, false)
	unseen := leanUnseen(c, partial)
	switch blind {
	case "names":
		unseen.names["gen"] = true
	case "nonGo":
		unseen.nonGo = true
	}
	return c, typ, mts
}

func leanSurplusPass(pkg *types.Package) *analysis.Pass {
	return &analysis.Pass{
		Pkg:       pkg,
		TypesInfo: &types.Info{},
		Fset:      token.NewFileSet(),
		ResultOf:  map[*analysis.Analyzer]any{inspect.Analyzer: inspector.New(nil)},
	}
}

// leanSurplusRow is one row of Surplus.Layout.all with its verdicts.
type leanSurplusRow struct {
	UnexportedDefault string `json:"unexportedDefault"`
	Surplus           string `json:"surplus"`
	Unused            string `json:"unused"`
	SeesAll           bool   `json:"seesAll"`
	File              string `json:"file"`
	Block             string `json:"block"`
	Specs             []struct {
		Exported bool   `json:"exported"`
		Own      string `json:"own"`
		Reached  bool   `json:"reached"`
		OwnLoose bool   `json:"ownLoose"`
		Strict   bool   `json:"strict"`
		Fix      bool   `json:"fix"`
	} `json:"specs"`
	FileLoose  bool `json:"fileLoose"`
	BlockLoose bool `json:"blockLoose"`
}

const leanSurplusInputs = 2 * 4 * 2 * 3 * 3 * (1 + 12 + 144)

// TestSurplusAgreesWithLean holds both surplus findings and the strict fix
// (computeSurplus, computeSurplusDeclarations) to Surplus.Layout: a file
// directive, and a var block with its directive and its specs, each spelled
// from another namespace or not. A pass that does not read every file has a
// file the build excludes beside it.
func TestSurplusAgreesWithLean(t *testing.T) {
	rows := leanTable[leanSurplusRow](t, "surplus")
	if len(rows) != leanSurplusInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanSurplusInputs)
	}
	dir := t.TempDir()
	seen := map[string]int{}
	for _, r := range rows {
		var user leanSource
		if r.File != "none" {
			user.directive("file", r.File, "")
			user.add("")
		}
		user.add("package p")
		user.add("")
		user.directive("block", r.Block, "")
		user.add("var (")
		var uses []string
		for i, x := range r.Specs {
			name := leanName([]string{"load", "seed"}[i], x.Exported)
			user.directive(fmt.Sprint("own", i), x.Own, "\t")
			user.mark(fmt.Sprint("spec", i), "\t"+name+" = 1")
			if x.Reached {
				uses = append(uses, "var _ = "+name)
			}
		}
		user.add(")")
		files := map[string]string{"user.go": user.text()}
		variant := []string{"user.go"}
		if len(uses) > 0 {
			files["order.go"] = "package p\n\n" + strings.Join(uses, "\n") + "\n"
			variant = append(variant, "order.go")
		}
		if !r.SeesAll {
			files["gen.go"] = "//go:build ignore\n\npackage p\n\nvar generated = 1\n"
		}
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		opts.Surplus = leanSurplusModes[r.Surplus]
		opts.Unused = leanUnusedModes[r.Unused]
		diags := leanAnalyze(t, dir, files, variant, opts)
		category := string(rule.Surplus)
		loose := func(key string, want bool) {
			line, written := user.marks[key]
			got := false
			if written {
				got, _ = diags.at(category, line)
			}
			if got != want {
				t.Errorf("loose finding on the %s directive, row %+v:\n%sGo %v, Lean %v", key, r, user.text(), got, want)
			}
			if want {
				seen["loose"]++
			}
		}
		loose("file", r.FileLoose)
		loose("block", r.BlockLoose)
		for i, x := range r.Specs {
			loose(fmt.Sprint("own", i), x.OwnLoose)
			reported, fixed := diags.at(category, user.marks[fmt.Sprint("spec", i)])
			if reported != x.Strict || fixed != x.Fix {
				t.Errorf("strict finding on spec %d, row %+v:\n%sGo reported %v with a fix %v, Lean %v with %v", i, r, user.text(), reported, fixed, x.Strict, x.Fix)
			}
			seen[fmt.Sprint("strict ", x.Strict, " fix ", x.Fix)]++
		}
	}
	for _, k := range []string{"loose", "strict true fix true", "strict true fix false", "strict false fix false"} {
		if seen[k] == 0 {
			t.Errorf("no row gave %s", k)
		}
	}
}
