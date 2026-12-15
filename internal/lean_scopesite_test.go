//go:build leanmodel

// The tests here hold scopesite.go to the Lean model: how a scope is bound,
// the unused rule on scope directives, and the guards of its strict deletion.
//
//declscope:namespace scopesite

package internal

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mpyw/declscope/internal/directive"
	"github.com/mpyw/declscope/internal/rule"
)

// leanScopeSiteRow is one row of Scope.Input.all with its verdicts.
type leanScopeSiteRow struct {
	Kind              string `json:"kind"`
	Exported          bool   `json:"exported"`
	UnexportedDefault string `json:"unexportedDefault"`
	Decl              string `json:"decl"`
	Block             string `json:"block"`
	Type              string `json:"type"`
	File              string `json:"file"`
	Scope             string `json:"scope"`
	BoundAt           string `json:"boundAt"`
	Decided           bool   `json:"decided"`
}

const leanScopeSiteInputs = 3 * 2 * 2 * 3 * 3 * 3 * 3

// leanScopeSiteKinds are the Go kinds a row's kind stands for. A function is never
// in a block, so it stands only for rows without one.
func leanScopeSiteKinds(r leanScopeSiteRow) []kind {
	switch r.Kind {
	case "packageLevel":
		if r.Block == "none" {
			return []kind{kindVar, kindConst, kindType, kindFunc}
		}
		return []kind{kindVar, kindConst, kindType}
	case "member":
		return []kind{kindField, kindMethod}
	}
	return []kind{kindMethod}
}

// leanScopeSiteBoundLevel is how Go names the level the model names. A block is
// merged into the directive of the spec it holds, and into the container of a
// member.
func leanScopeSiteBoundLevel(kindName, level string) boundLevel {
	switch level {
	case "decl":
		return boundAtDecl
	case "block":
		if kindName == "member" {
			return boundAtContainer
		}
		return boundAtDecl
	case "type":
		return boundAtContainer
	case "file":
		return boundAtFile
	}
	return boundAtDefault
}

func TestScopeAgreesWithLean(t *testing.T) {
	rows := leanTable[leanScopeSiteRow](t, "scope")
	if len(rows) != leanScopeSiteInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanScopeSiteInputs)
	}
	seen := make(map[leanScopeSiteRow]bool)
	realized, unrealized := map[string]int{}, 0
	for _, r := range rows {
		key := r
		key.Scope, key.BoundAt, key.Decided = "", "", false
		if seen[key] {
			t.Fatalf("the Lean model gave %+v twice", key)
		}
		seen[key] = true
		// A level that does not reach the kind has nowhere to be written in
		// Go: no type holds a package-level declaration or a method, and no
		// block holds a method. Scope.unreached_level_unread says the model
		// does not read it either.
		if r.Kind != "member" && r.Type != "none" || r.Kind == "method" && r.Block != "none" {
			unrealized++
			continue
		}
		own, block, typ, file := leanDirective(r.Decl, 1), leanDirective(r.Block, 2), leanDirective(r.Type, 3), leanDirective(r.File, 4)
		dir, container := own, directive.Decl{}
		switch r.Kind {
		case "packageLevel":
			dir = block.Merge(own)
		case "member":
			container = block.Merge(typ)
		}
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		name := leanName("load", r.Exported)
		for _, k := range leanScopeSiteKinds(r) {
			c := &collection{}
			sc, _, at, decided := c.bindAtScopeSite(opts, name, dir, container, file)
			if sc != leanScopes[r.Scope] || at != leanScopeSiteBoundLevel(r.Kind, r.BoundAt) || decided != r.Decided {
				t.Errorf("%s %s, row %+v: Go scope %v bound at %v decided %v", k, name, r, sc, at, decided)
			}
			realized["kind "+r.Kind]++
			realized["boundAt "+r.BoundAt]++
			if decided {
				realized["decided"]++
			}
		}
	}
	for _, k := range []string{"kind packageLevel", "kind member", "kind method", "boundAt decl", "boundAt block", "boundAt type", "boundAt file", "boundAt default", "decided"} {
		if realized[k] == 0 {
			t.Errorf("no input with %s was written as Go", k)
		}
	}
	t.Logf("%d inputs, %d that no Go declaration holds", len(rows), unrealized)
}

// leanScopeSiteVerdict is the model's verdict on one directive: reported, and offered
// the fix. Null where no directive is written.
type leanScopeSiteVerdict struct {
	Unused bool `json:"unused"`
	Fix    bool `json:"fix"`
}

// leanScopeSiteUnusedRow is one row of Unused.Layout.all with its verdicts.
type leanScopeSiteUnusedRow struct {
	UnexportedDefault string `json:"unexportedDefault"`
	Unused            string `json:"unused"`
	Surplus           bool   `json:"surplus"`
	File              string `json:"file"`
	Block             string `json:"block"`
	TypeOwn           string `json:"typeOwn"`
	TypeExported      bool   `json:"typeExported"`
	Fields            []struct {
		Exported bool                  `json:"exported"`
		Own      string                `json:"own"`
		Verdict  *leanScopeSiteVerdict `json:"verdict"`
	} `json:"fields"`
	FileVerdict  *leanScopeSiteVerdict `json:"fileVerdict"`
	BlockVerdict *leanScopeSiteVerdict `json:"blockVerdict"`
	TypeVerdict  *leanScopeSiteVerdict `json:"typeVerdict"`
}

const leanScopeSiteUnusedInputs = 2 * 4 * 3 * 3 * 3 * 2 * (1 + 6 + 36)

// TestUnusedAgreesWithLean holds the unused rule on scope directives and the
// deletion it offers under strict (judgeAtScopeSite, reportUnusedScopeSites,
// scopesiteRemovals.decide) to Unused.Layout: a file directive, a type block,
// the type's directive and its fields' own directives.
func TestUnusedAgreesWithLean(t *testing.T) {
	rows := leanTable[leanScopeSiteUnusedRow](t, "unused")
	if len(rows) != leanScopeSiteUnusedInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanScopeSiteUnusedInputs)
	}
	dir := t.TempDir()
	seen := map[[2]bool]int{}
	for _, r := range rows {
		var src leanSource
		if r.File != "none" {
			src.directive("file", r.File, "")
			src.add("")
		}
		src.add("package p")
		src.add("")
		src.directive("block", r.Block, "")
		src.add("type (")
		src.directive("type", r.TypeOwn, "\t")
		src.add("\t" + leanName("thing", r.TypeExported) + " struct {")
		for i, f := range r.Fields {
			src.directive(fmt.Sprint("field", i), f.Own, "\t\t")
			src.add("\t\t" + leanName(string(rune('a'+i)), f.Exported) + " int")
		}
		src.add("\t}")
		src.add(")")
		opts := DefaultOptions()
		opts.Unexported = leanScopes[r.UnexportedDefault]
		opts.Unused = leanUnusedModes[r.Unused]
		opts.Surplus = rule.SurplusModeOff
		if r.Surplus {
			opts.Surplus = rule.SurplusModeStrict
		}
		diags := leanAnalyze(t, dir, map[string]string{"user.go": src.text()}, []string{"user.go"}, opts)
		check := func(key string, want *leanScopeSiteVerdict) {
			line, written := src.marks[key]
			if written != (want != nil) {
				t.Fatalf("row %+v: the %s directive is written %v, but the model's verdict is %v", r, key, written, want)
			}
			if !written {
				return
			}
			reported, fixed := diags.at(string(rule.Unused), line)
			if reported != want.Unused || fixed != want.Fix {
				t.Errorf("%s directive, row %+v:\n%sGo reported %v with a fix %v, Lean %+v", key, r, src.text(), reported, fixed, *want)
			}
			seen[[2]bool{want.Unused, want.Fix}]++
		}
		check("file", r.FileVerdict)
		check("block", r.BlockVerdict)
		check("type", r.TypeVerdict)
		for i, f := range r.Fields {
			check(fmt.Sprint("field", i), f.Verdict)
		}
	}
	for _, v := range [][2]bool{{false, false}, {true, false}, {true, true}} {
		if seen[v] == 0 {
			t.Errorf("no directive was reported %v with a fix %v", v[0], v[1])
		}
	}
}

// leanScopeSiteRemovalRow is one row of Unused.Guarded.all with the passes' verdicts.
type leanScopeSiteRemovalRow struct {
	Stated            string `json:"stated"`
	UnexportedDefault string `json:"unexportedDefault"`
	FieldExported     bool   `json:"fieldExported"`
	FieldReach        string `json:"fieldReach"`
	TypeReach         string `json:"typeReach"`
	TestFiles         bool   `json:"testFiles"`
	Boundary          bool   `json:"boundary"`
	Surplus           bool   `json:"surplus"`
	SurplusIgnored    bool   `json:"surplusIgnored"`
	Full              bool   `json:"full"`
	Partial           bool   `json:"partial"`
}

const leanScopeSiteRemovalInputs = 832

// TestRemovalAgreesWithLean holds the guards of the strict deletion that read
// uses (scopesiteRemovals.decide and crosses) to Unused.Removal: a field that
// states its own scope, spelled from another namespace or not, in a file
// every pass reads, in a test file only one pass reads, or in a file the build
// excludes, under a type a boundary fix may widen.
func TestRemovalAgreesWithLean(t *testing.T) {
	rows := leanTable[leanScopeSiteRemovalRow](t, "removal")
	if len(rows) != leanScopeSiteRemovalInputs {
		t.Fatalf("the Lean model gave %d inputs, want %d", len(rows), leanScopeSiteRemovalInputs)
	}
	dir := t.TempDir()
	offered := map[bool]int{}
	for _, r := range rows {
		field := leanName("a", r.FieldExported)
		var user leanSource
		user.add("package p")
		user.add("")
		user.add("type thing struct {")
		user.mark("field", "\t//declscope:"+r.Stated)
		if r.SurplusIgnored {
			user.add("\t//declscope:ignore surplus")
		}
		user.add("\t" + field + " int")
		user.add("}")
		user.add("")
		user.add("func get() thing { return thing{} }")
		// A name written in a file the build excludes counts as a crossing in
		// every pass, as one in a file every pass reads does. Both are spelled.
		ways := []string{"order.go"}
		if r.FieldReach == "spelled" {
			ways = append(ways, "gen.go")
		}
		for _, way := range ways {
			uses := map[string][]string{}
			put := func(reach, use string) {
				switch reach {
				case "spelled":
					uses[way] = append(uses[way], use)
				case "spelledInTest":
					uses["order_test.go"] = append(uses["order_test.go"], use)
				}
			}
			put(r.FieldReach, "var _ = get()."+field)
			// The type is spelled from a file every pass reads, never from an
			// excluded one: the boundary rule reports what it reads.
			typeReach := r.TypeReach
			if typeReach == "spelled" {
				uses["order.go"] = append(uses["order.go"], "var _ thing")
				typeReach = ""
			}
			put(typeReach, "var _ thing")
			files := map[string]string{"user.go": user.text()}
			variant := []string{"user.go"}
			for name, lines := range uses {
				head := "package p\n\n"
				if name == "gen.go" {
					head = "//go:build ignore\n\n" + head
				}
				files[name] = head + strings.Join(lines, "\n") + "\n"
			}
			if r.TestFiles {
				if _, ok := files["order_test.go"]; !ok {
					files["order_test.go"] = "package p\n"
				}
			}
			for name := range files {
				if name != "user.go" && name != "gen.go" && !strings.HasSuffix(name, "_test.go") {
					variant = append(variant, name)
				}
			}
			slices.Sort(variant)
			opts := DefaultOptions()
			opts.Unexported = leanScopes[r.UnexportedDefault]
			opts.Unused = rule.UnusedModeStrict
			opts.Boundary = rule.BoundaryModeOff
			if r.Boundary {
				opts.Boundary = rule.BoundaryModeOn
			}
			opts.Surplus = rule.SurplusModeOff
			if r.Surplus {
				opts.Surplus = rule.SurplusModeStrict
			}
			// The full pass is the test variant when there are test files.
			full := variant
			if r.TestFiles {
				full = append(slices.Clone(variant), "order_test.go")
			}
			passes := []struct {
				name    string
				variant []string
				want    bool
			}{{"full", full, r.Full}}
			if r.TestFiles {
				passes = append(passes, struct {
					name    string
					variant []string
					want    bool
				}{"partial", variant, r.Partial})
			}
			for _, p := range passes {
				diags := leanAnalyze(t, dir, files, p.variant, opts)
				_, fixed := diags.at(string(rule.Unused), user.marks["field"])
				if fixed != p.want {
					t.Errorf("%s pass, spelled in %s, row %+v: Go offers the deletion %v, Lean %v\n%v", p.name, way, r, fixed, p.want, files)
				}
				offered[p.want]++
			}
		}
	}
	if offered[true] == 0 || offered[false] == 0 {
		t.Errorf("the deletion was offered %d times and withheld %d times: want both", offered[true], offered[false])
	}
}
