//go:build leanmodel

// The generator here writes whole packages for the tests in
// lean_whole_test.go: several namespaces, files that declare nothing, test
// files, a generated file, the core, scope directives and uses across files.
// It also keeps its own account of what it wrote, from which those tests
// compute what the analyzer reads (the namespace counts, the scopes, the
// crossings) a second way, without the collector. The tests hold the whole
// analyzer, run over each package, to the Lean model, so the file joins the
// core with Run and build.
//
//declscope:core

package internal

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/mpyw/declscope/internal/rule"
	"github.com/mpyw/declscope/internal/scope"
)

// wholeNamespace is a namespace a generated package may hold. key is how the
// tests tell two apart, the core included.
type wholeNamespace struct {
	key       string
	core      bool
	canPrefix bool
}

var (
	wholeUser   = &wholeNamespace{key: "user", canPrefix: true}
	wholeOrder  = &wholeNamespace{key: "order", canPrefix: true}
	whole2fa    = &wholeNamespace{key: "2fa"}
	wholeCore   = &wholeNamespace{key: "(core)", core: true}
	wholeHelper = &wholeNamespace{key: "helper", canPrefix: true}
	wholeExtra  = &wholeNamespace{key: "zzextra", canPrefix: true}
)

type wholeKind int

const (
	wholeFunc wholeKind = iota
	wholeVar
	wholeConst
	wholeType
	wholeField
	wholeMethod
	// wholeTest is a TestXxx func in a _test.go file, which the toolchain
	// finds by its name.
	wholeTest
)

// wholeDecl is one declaration the generator wrote.
type wholeDecl struct {
	kind     wholeKind
	name     string
	exported bool
	// inName is where the namespace of the declaration's file sits in its
	// name, as Naming.InName spells it.
	inName string
	// slot is the comment line above the declaration: "doc", or the scope
	// directive "shared" or "private".
	slot  string
	file  *wholeFile
	owner *wholeDecl // the type of a field or a method
	// fields are a type's fields.
	fields []*wholeDecl
	// uses are what a func's body names, or a var's initializer.
	uses []*wholeDecl
	line int // set by render
}

// wholeFile is one file the generator wrote.
type wholeFile struct {
	name      string
	ns        *wholeNamespace
	test      bool
	generated bool
	// named says the namespace comes from //declscope:namespace rather than
	// the file name.
	named   bool
	imports bool
	decls   []*wholeDecl
	// tail are uses written as `var _ = ...` at the end of the file.
	tail []*wholeDecl
}

// declares is the collector's declaresSomething, from the generator's account:
// an import is a declaration, and a comment is not.
func (f *wholeFile) declares() bool {
	return f.imports || len(f.decls) > 0 || len(f.tail) > 0
}

type wholePackage struct {
	seed  uint64
	opts  Options
	files []*wholeFile
}

// wholeWords are the words names are made of. None carries a namespace the
// generator writes.
var wholeWords = strings.Fields(`load save read keep list find form pick sum merge split join walk scan sort emit
bind wrap fold push pull drop fill mark tick seal grow trim clip dupe move turn spin wait send take give
lock open shut hold flip rest bump halt step ping`)

// wholeGen holds the state of one package being generated.
type wholeGen struct {
	r     *rand.Rand
	words []string
	taken map[string]bool
	p     *wholePackage
}

func (g *wholeGen) chance(percent int) bool { return g.r.IntN(100) < percent }

// word takes a word no name of the package has used. Once the list runs out,
// it joins two.
func (g *wholeGen) word() string {
	if len(g.words) == 0 {
		for _, a := range wholeWords {
			for _, b := range wholeWords {
				if a != b {
					g.words = append(g.words, a+wholeTitle(b))
				}
			}
		}
		g.r.Shuffle(len(g.words), func(i, j int) { g.words[i], g.words[j] = g.words[j], g.words[i] })
	}
	w := g.words[0]
	g.words = g.words[1:]
	return w
}

func wholeTitle(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// name writes a name for a declaration of ns, and returns where ns sits in it.
// A member and the core carry no namespace a test reads, so theirs is absent.
func (g *wholeGen) name(ns *wholeNamespace, exported, member bool) (string, string) {
	w := g.word()
	places := []string{"absent"}
	if !member && !ns.core {
		places = append(places, "inside")
		if ns.canPrefix {
			places = append(places, "atStart")
			if !g.taken[wholeCase(ns.key, exported)] {
				places = append(places, "equal")
			}
		}
	}
	place := places[g.r.IntN(len(places))]
	var name string
	switch place {
	case "absent":
		name = w
	case "inside":
		name = w + wholeTitle(ns.key)
		if !ns.canPrefix {
			name = w + ns.key
		}
	case "atStart":
		name = ns.key + wholeTitle(w)
	case "equal":
		name = ns.key
	}
	name = wholeCase(name, exported)
	g.taken[name] = true
	return name, place
}

func wholeCase(name string, exported bool) string {
	if exported {
		return wholeTitle(name)
	}
	return name
}

func (g *wholeGen) slot() string {
	switch n := g.r.IntN(10); {
	case n < 7:
		return "doc"
	case n < 9:
		return "shared"
	default:
		return "private"
	}
}

func (g *wholeGen) file(name string, ns *wholeNamespace, test bool) *wholeFile {
	f := &wholeFile{name: name, ns: ns, test: test}
	g.p.files = append(g.p.files, f)
	return f
}

// fill gives f up to max declarations, or none, or an import alone.
func (g *wholeGen) fill(f *wholeFile, max int) {
	switch {
	case g.chance(12):
		return
	case g.chance(10):
		f.imports = true
		return
	}
	f.imports = g.chance(15)
	for range 1 + g.r.IntN(max) {
		g.decl(f)
	}
}

func (g *wholeGen) decl(f *wholeFile) {
	kinds := []wholeKind{wholeFunc, wholeFunc, wholeVar, wholeConst, wholeType, wholeType}
	if f.test {
		kinds = append(kinds, wholeTest)
	}
	k := kinds[g.r.IntN(len(kinds))]
	d := &wholeDecl{kind: k, file: f, exported: g.chance(25), slot: g.slot()}
	if k == wholeTest {
		// A test is exported, and a scope directive on it says nothing.
		w := g.word()
		d.exported, d.slot, d.inName, d.name = true, "doc", "absent", "Test"+wholeTitle(w)
		if g.chance(40) && !f.ns.core {
			d.inName, d.name = "inside", d.name+wholeTitle(f.ns.key)
		}
	} else {
		d.name, d.inName = g.name(f.ns, d.exported, false)
	}
	if k == wholeType {
		for range g.r.IntN(3) {
			m := &wholeDecl{kind: wholeField, file: f, owner: d, exported: g.chance(25), slot: g.slot()}
			m.name, m.inName = g.name(f.ns, m.exported, true)
			d.fields = append(d.fields, m)
		}
	}
	f.decls = append(f.decls, d)
}

// method declares a method on a type, in a file of the type's namespace or
// of another.
func (g *wholeGen) method(files []*wholeFile) {
	var types []*wholeDecl
	for _, f := range files {
		for _, d := range f.decls {
			if d.kind == wholeType {
				types = append(types, d)
			}
		}
	}
	if len(types) == 0 {
		return
	}
	owner := types[g.r.IntN(len(types))]
	var hosts []*wholeFile
	for _, f := range files {
		// A method of a type a test file declares is declared in a test file.
		if !f.generated && (f.test || !owner.file.test) {
			hosts = append(hosts, f)
		}
	}
	f := hosts[g.r.IntN(len(hosts))]
	m := &wholeDecl{kind: wholeMethod, file: f, owner: owner, exported: g.chance(25), slot: g.slot()}
	m.name, m.inName = g.name(f.ns, m.exported, false)
	// A method must not share a name with a field of its type.
	if slices.ContainsFunc(owner.fields, func(x *wholeDecl) bool { return x.name == m.name }) {
		return
	}
	f.decls = append(f.decls, m)
}

// wholeGenerate writes package seed: the namespaces, the files of each, the
// declarations, the uses and the options are all drawn from seed.
func wholeGenerate(seed uint64) *wholePackage {
	r := rand.New(rand.NewPCG(seed, 0x5eed))
	words := slices.Clone(wholeWords)
	r.Shuffle(len(words), func(i, j int) { words[i], words[j] = words[j], words[i] })
	g := &wholeGen{r: r, words: words, taken: map[string]bool{}, p: &wholePackage{seed: seed}}
	g.p.opts = g.options()

	for _, ns := range []*wholeNamespace{wholeUser, wholeOrder, whole2fa} {
		if !g.chance(70) {
			continue
		}
		name := ns.key + ".go"
		if ns != whole2fa && g.chance(30) {
			name = "misc" + ns.key + ".go"
		}
		f := g.file(name, ns, false)
		f.named = name != ns.key+".go"
		g.fill(f, 4)
		if ns != whole2fa && g.chance(30) {
			second := g.file("more"+ns.key+".go", ns, false)
			second.named = true
			g.fill(second, 2)
		}
		if g.chance(40) {
			g.fill(g.file(ns.key+"_test.go", ns, true), 3)
		}
	}
	if g.chance(30) {
		g.fill(g.file("base.go", wholeCore, false), 3)
		if g.chance(50) {
			// base_test.go joins the core because base.go is its subject.
			g.fill(g.file("base_test.go", wholeCore, true), 2)
		}
	}
	if g.chance(30) {
		g.fill(g.file("helper_test.go", wholeHelper, true), 3)
	}
	if len(g.p.files) == 0 {
		g.fill(g.file("user.go", wholeUser, false), 4)
	}
	for range g.r.IntN(3) {
		g.method(g.p.files)
	}
	if g.chance(20) {
		gen := g.file("zz_gen.go", wholeUser, false)
		gen.generated = true
		gen.decls = append(gen.decls, &wholeDecl{kind: wholeFunc, name: "generated" + wholeTitle(g.word()), file: gen, slot: "doc"})
	}
	g.uses()
	return g.p
}

func (g *wholeGen) options() Options {
	opts := DefaultOptions()
	opts.Qualify = []rule.QualifyMode{rule.QualifyModeNever, rule.QualifyModeOnDemand, rule.QualifyModeOnDemand, rule.QualifyModeAlways}[g.r.IntN(4)]
	opts.NameExported = g.chance(30)
	opts.NamingFix = g.chance(50)
	if g.chance(10) {
		opts.Boundary = rule.BoundaryModeOff
	}
	opts.Surplus = []rule.SurplusMode{rule.SurplusModeOff, rule.SurplusModeLoose, rule.SurplusModeStrict, rule.SurplusModeStrict}[g.r.IntN(4)]
	opts.Unused = []rule.UnusedMode{rule.UnusedModeOff, rule.UnusedModeLoose, rule.UnusedModeStrict, rule.UnusedModeStrict}[g.r.IntN(4)]
	if g.chance(15) {
		opts.Unexported = scope.Shared
	}
	return opts
}

// uses gives each func and method body, and each file's tail, a few uses.
// A non-test file names nothing a test file declares, and a var names only
// consts, so that no initialization cycle forms.
func (g *wholeGen) uses() {
	var all []*wholeDecl
	for _, f := range g.p.files {
		if f.generated {
			continue
		}
		for _, d := range f.decls {
			all = append(all, d)
			all = append(all, d.fields...)
		}
	}
	visible := func(from *wholeFile) []*wholeDecl {
		return slices.DeleteFunc(slices.Clone(all), func(d *wholeDecl) bool {
			return d.kind == wholeTest || (d.file.test && !from.test)
		})
	}
	pick := func(from *wholeFile, n int, keep func(*wholeDecl) bool) []*wholeDecl {
		cands := slices.DeleteFunc(visible(from), func(d *wholeDecl) bool { return !keep(d) })
		var out []*wholeDecl
		for range n {
			if len(cands) == 0 {
				break
			}
			out = append(out, cands[g.r.IntN(len(cands))])
		}
		return out
	}
	everything := func(*wholeDecl) bool { return true }
	for _, f := range g.p.files {
		for _, d := range f.decls {
			switch d.kind {
			case wholeFunc, wholeMethod, wholeTest:
				d.uses = pick(f, g.r.IntN(4), everything)
			case wholeVar:
				d.uses = pick(f, g.r.IntN(2), func(u *wholeDecl) bool { return u.kind == wholeConst })
			}
		}
		if !f.generated && g.chance(30) {
			f.tail = pick(f, 1+g.r.IntN(2), everything)
		}
	}
}

// expr writes a use of d as an expression.
func (d *wholeDecl) expr() string {
	switch d.kind {
	case wholeFunc, wholeTest:
		return d.name + "()"
	case wholeType:
		return d.name + "{}"
	case wholeField:
		return d.owner.name + "{}." + d.name
	case wholeMethod:
		return d.owner.name + "{}." + d.name + "()"
	default:
		return d.name
	}
}

// used is what a use of d names: a field and a method name their type too.
func (d *wholeDecl) used() []*wholeDecl {
	if d.owner != nil {
		return []*wholeDecl{d, d.owner}
	}
	return []*wholeDecl{d}
}

// render writes every file, and records the line of each declaration.
func (p *wholePackage) render() map[string]string {
	out := make(map[string]string, len(p.files))
	for _, f := range p.files {
		out[f.name] = f.render()
	}
	return out
}

func (f *wholeFile) render() string {
	var s leanSource
	switch {
	case f.generated:
		s.add("// Code generated by the whole-package test. DO NOT EDIT.")
	case f.ns.core:
		s.add("//declscope:core")
	case f.named:
		s.add("//declscope:namespace " + f.ns.key)
	default:
		s.add("// The whole-package test wrote this file.")
	}
	s.add("")
	s.add("package p")
	if f.imports {
		s.add("")
		s.add(`import _ "unsafe"`)
	}
	slot := func(d *wholeDecl, indent string) {
		if d.slot == "doc" {
			s.add(indent + "// " + d.name + " is generated.")
		} else {
			s.add(indent + "//declscope:" + d.slot)
		}
	}
	// at adds a declaration's line and returns its number.
	at := func(line string) int {
		s.mark("decl", line)
		return s.marks["decl"]
	}
	body := func(d *wholeDecl) {
		for _, u := range d.uses {
			s.add("\t_ = " + u.expr())
		}
		s.add("\treturn 0")
		s.add("}")
	}
	for _, d := range f.decls {
		s.add("")
		slot(d, "")
		switch d.kind {
		case wholeFunc, wholeTest:
			d.line = at(fmt.Sprintf("func %s() int {", d.name))
			body(d)
		case wholeMethod:
			d.line = at(fmt.Sprintf("func (%s) %s() int {", d.owner.name, d.name))
			body(d)
		case wholeVar:
			init := "1"
			for _, u := range d.uses {
				init += " + " + u.expr()
			}
			d.line = at(fmt.Sprintf("var %s = %s", d.name, init))
		case wholeConst:
			d.line = at(fmt.Sprintf("const %s = 1", d.name))
		case wholeType:
			if len(d.fields) == 0 {
				d.line = at(fmt.Sprintf("type %s struct{}", d.name))
				continue
			}
			d.line = at(fmt.Sprintf("type %s struct {", d.name))
			for _, m := range d.fields {
				slot(m, "\t")
				m.line = at(fmt.Sprintf("\t%s int", m.name))
			}
			s.add("}")
		}
	}
	for _, u := range f.tail {
		s.add("")
		s.add("var _ = " + u.expr())
	}
	return s.text()
}
