// The generator here writes synthetic Go packages for whole_test.go: several
// namespaces, files that declare nothing, test files, a generated file, the
// core, file-level and declaration-level scope directives, struct constructors
// that expose fields without naming their type, foreign methods, and uses
// across files. It also keeps its own account of what it wrote so
// TestWholeNamespaceCounts can check collect.go's namespace counts
// independently. It belongs to the tests in whole_test.go, so it joins their
// namespace.
//
//declscope:namespace whole

package internal

import (
	"fmt"
	"slices"
	"strings"

	"pgregory.net/rapid"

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
	wholeProbe  = &wholeNamespace{key: "probe", canPrefix: true}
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
	// slot is the comment line above the declaration: "doc", or the scope
	// directive "shared", "shared(test)" or "private". Only a non-test file
	// writes "shared(test)", since a test file's would be malformed.
	slot  string
	file  *wholeFile
	owner *wholeDecl // the type of a field or a method
	// fields are a type's fields.
	fields []*wholeDecl
	// ctor names an optional helper `func <ctor>() <type>` declared in the
	// type's file so other files can reach a field without spelling the type.
	ctor string
	// uses are what a func's body names, or a var's initializer.
	uses []*wholeDecl
}

// wholeFile is one file the generator wrote.
type wholeFile struct {
	name      string
	ns        *wholeNamespace
	test      bool
	generated bool
	// named says the namespace comes from //declscope:namespace rather than
	// the file name.
	named bool
	// scope is an optional file-level scope directive ("", "shared",
	// "shared(test)", "private"); "shared(test)" only in a non-test file.
	scope   string
	imports bool
	decls   []*wholeDecl
	// tail are uses written as `var _ = ...` at the end of the file.
	tail []*wholeDecl
	// conversions are methods a test file reaches through an interface
	// alone: `var _ interface{ m() int } = owner{}` names the owner but not
	// the method, so surplus must count where the conversion is written.
	conversions []*wholeDecl
}

// declares is the collector's declaresSomething, from the generator's account:
// an import is a declaration, and a comment is not.
func (f *wholeFile) declares() bool {
	return f.imports || len(f.decls) > 0 || len(f.tail) > 0 || len(f.conversions) > 0
}

// GoString summarizes the generated file for rapid failure logs.
func (f *wholeFile) GoString() string {
	return f.name
}

type wholePackage struct {
	opts  Options
	files []*wholeFile
}

// GoString summarizes the generated package for rapid failure logs.
func (p *wholePackage) GoString() string {
	names := make([]string, len(p.files))
	for i, f := range p.files {
		names[i] = f.name
	}
	return fmt.Sprintf("wholePackage{files:%v, opts:{qualify:%v, nameExported:%v, namingFix:%v, boundary:%v, surplus:%v, unused:%v, unexported:%v}}",
		names, p.opts.Qualify, p.opts.NameExported, p.opts.NamingFix, p.opts.Boundary, p.opts.Surplus, p.opts.Unused, p.opts.Unexported)
}

// wholeWords are the words names are made of. None carries a namespace the
// generator writes.
var wholeWords = strings.Fields(`load save read keep list find form pick sum merge split join walk scan sort emit
bind wrap fold push pull drop fill mark tick seal grow trim clip dupe move turn spin wait send take give
lock open shut hold flip rest bump halt step ping`)

// wholeGen holds the state of one package being generated.
type wholeGen struct {
	t     *rapid.T
	words []string
	taken map[string]bool
	p     *wholePackage
}

// chance returns true with probability approximately percent/100 (quantized to
// 1/128) using unbiased rapid.Bool draws so rapid's small-integer bias does not
// skew package shapes, while shrinking toward false.
func (g *wholeGen) chance(percent int) bool {
	const bits = 7
	var u int
	for range bits {
		u <<= 1
		if rapid.Bool().Draw(g.t, "") {
			u |= 1
		}
	}
	return u*100 >= (100-percent)<<bits
}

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
	}
	w := g.words[0]
	g.words = g.words[1:]
	return w
}

func wholeTitle(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// name writes a name for a declaration of ns.
func (g *wholeGen) name(ns *wholeNamespace, exported, member bool) string {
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
	place := rapid.SampledFrom(places).Draw(g.t, "place")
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
	return name
}

func wholeCase(name string, exported bool) string {
	if exported {
		return wholeTitle(name)
	}
	return name
}

func (g *wholeGen) slot(f *wholeFile) string {
	if !g.chance(30) {
		return "doc"
	}
	if g.chance(33) {
		return "private"
	}
	if !f.test && g.chance(35) {
		return "shared(test)"
	}
	return "shared"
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
	if !f.ns.core && g.chance(20) {
		switch {
		case !f.test && g.chance(25):
			f.scope = "shared(test)"
		case g.chance(65):
			f.scope = "shared"
		default:
			f.scope = "private"
		}
	}
	f.imports = g.chance(15)
	for range rapid.IntRange(1, max).Draw(g.t, "declCount") {
		g.decl(f)
	}
}

func (g *wholeGen) decl(f *wholeFile) {
	kinds := []wholeKind{wholeFunc, wholeType, wholeVar, wholeConst, wholeFunc, wholeType}
	if f.test {
		kinds = append(kinds, wholeTest)
	}
	k := rapid.SampledFrom(kinds).Draw(g.t, "declKind")
	d := &wholeDecl{kind: k, file: f, exported: g.chance(25), slot: g.slot(f)}
	if k == wholeTest {
		// A test is exported, and a scope directive on it says nothing.
		w := g.word()
		d.exported, d.slot, d.name = true, "doc", "Test"+wholeTitle(w)
		if g.chance(40) && !f.ns.core {
			d.name += wholeTitle(f.ns.key)
		}
	} else {
		d.name = g.name(f.ns, d.exported, false)
	}
	if k == wholeType {
		for range rapid.IntRange(0, 2).Draw(g.t, "fieldCount") {
			m := &wholeDecl{kind: wholeField, file: f, owner: d, exported: g.chance(25), slot: g.slot(f)}
			m.name = g.name(f.ns, m.exported, true)
			d.fields = append(d.fields, m)
		}
		if len(d.fields) > 0 && g.chance(40) {
			ctor := "Make" + wholeTitle(d.name)
			if !d.file.ns.core && d.file.ns.canPrefix {
				ctor = "Make" + wholeTitle(d.file.ns.key) + wholeTitle(d.name)
			}
			if !g.taken[ctor] {
				g.taken[ctor] = true
				d.ctor = ctor
			}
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
	owner := rapid.SampledFrom(types).Draw(g.t, "methodOwner")
	var hosts []*wholeFile
	for _, f := range files {
		// A method of a type a test file declares is declared in a test file.
		if !f.generated && (f.test || !owner.file.test) {
			hosts = append(hosts, f)
		}
	}
	f := rapid.SampledFrom(hosts).Draw(g.t, "methodHost")
	m := &wholeDecl{kind: wholeMethod, file: f, owner: owner, exported: g.chance(25), slot: g.slot(f)}
	m.name = g.name(f.ns, m.exported, false)
	// A method must not share a name with a field of its type.
	if slices.ContainsFunc(owner.fields, func(x *wholeDecl) bool { return x.name == m.name }) {
		return
	}
	f.decls = append(f.decls, m)
}

// wholePackageGen returns a rapid generator for synthetic Go packages.
func wholePackageGen() *rapid.Generator[*wholePackage] {
	return rapid.Custom(wholeGenerate)
}

// wholeGenerate draws one synthetic package: the namespaces, the files of each,
// the declarations, the uses and the options.
func wholeGenerate(t *rapid.T) *wholePackage {
	g := &wholeGen{t: t, words: slices.Clone(wholeWords), taken: map[string]bool{}, p: &wholePackage{}}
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
	if g.chance(20) {
		// A test file whose namespace a directive states.
		probe := g.file("zz_test.go", wholeProbe, true)
		probe.named = true
		g.fill(probe, 2)
	}
	if len(g.p.files) == 0 {
		g.fill(g.file("user.go", wholeUser, false), 4)
	}
	for range rapid.IntRange(0, 2).Draw(g.t, "methodCount") {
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
	opts.Qualify = rapid.SampledFrom([]rule.QualifyMode{
		rule.QualifyModeNever, rule.QualifyModeOnDemand, rule.QualifyModeOnDemand, rule.QualifyModeAlways,
	}).Draw(g.t, "qualify")
	opts.NameExported = g.chance(30)
	opts.NamingFix = g.chance(50)
	if g.chance(10) {
		opts.Boundary = rule.BoundaryModeOff
	}
	opts.Surplus = rapid.SampledFrom([]rule.SurplusMode{
		rule.SurplusModeOff, rule.SurplusModeLoose, rule.SurplusModeStrict, rule.SurplusModeStrict,
	}).Draw(g.t, "surplus")
	opts.Unused = rapid.SampledFrom([]rule.UnusedMode{
		rule.UnusedModeOff, rule.UnusedModeLoose, rule.UnusedModeStrict, rule.UnusedModeStrict,
	}).Draw(g.t, "unused")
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
			out = append(out, rapid.SampledFrom(cands).Draw(g.t, "use"))
		}
		return out
	}
	everything := func(*wholeDecl) bool { return true }
	for _, f := range g.p.files {
		for _, d := range f.decls {
			switch d.kind {
			case wholeFunc, wholeMethod, wholeTest:
				d.uses = pick(f, rapid.IntRange(0, 3).Draw(g.t, "funcUses"), everything)
			case wholeVar:
				d.uses = pick(f, rapid.IntRange(0, 1).Draw(g.t, "varUses"), func(u *wholeDecl) bool { return u.kind == wholeConst })
			}
		}
		if !f.generated && g.chance(30) {
			f.tail = pick(f, rapid.IntRange(1, 2).Draw(g.t, "tailUses"), everything)
		}
		if f.test && g.chance(40) {
			f.conversions = pick(f, 1, func(d *wholeDecl) bool { return d.kind == wholeMethod })
		}
	}
}

// expr writes a use of d as an expression. When d is a field whose type has a
// constructor helper, the use goes through the constructor so the caller does
// not also spell the type's name.
func (d *wholeDecl) expr() string {
	switch d.kind {
	case wholeFunc, wholeTest:
		return d.name + "()"
	case wholeType:
		return d.name + "{}"
	case wholeField:
		if d.owner.ctor != "" {
			return d.owner.ctor + "()." + d.name
		}
		return d.owner.name + "{}." + d.name
	case wholeMethod:
		return d.owner.name + "{}." + d.name + "()"
	default:
		return d.name
	}
}

// render writes every file of the package.
func (p *wholePackage) render() map[string]string {
	out := make(map[string]string, len(p.files))
	for _, f := range p.files {
		out[f.name] = f.render()
	}
	return out
}

func (f *wholeFile) render() string {
	var s fixtureSource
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
	if !f.generated && f.scope != "" {
		s.add("//declscope:" + f.scope)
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
			s.add(fmt.Sprintf("func %s() int {", d.name))
			body(d)
		case wholeMethod:
			s.add(fmt.Sprintf("func (%s) %s() int {", d.owner.name, d.name))
			body(d)
		case wholeVar:
			init := "1"
			for _, u := range d.uses {
				init += " + " + u.expr()
			}
			s.add(fmt.Sprintf("var %s = %s", d.name, init))
		case wholeConst:
			s.add(fmt.Sprintf("const %s = 1", d.name))
		case wholeType:
			if len(d.fields) == 0 {
				s.add(fmt.Sprintf("type %s struct{}", d.name))
			} else {
				s.add(fmt.Sprintf("type %s struct {", d.name))
				for _, m := range d.fields {
					slot(m, "\t")
					s.add(fmt.Sprintf("\t%s int", m.name))
				}
				s.add("}")
			}
			if d.ctor != "" {
				s.add("")
				s.add(fmt.Sprintf("func %s() %s { return %s{} }", d.ctor, d.name, d.name))
			}
		}
	}
	for _, u := range f.tail {
		s.add("")
		s.add("var _ = " + u.expr())
	}
	for _, m := range f.conversions {
		s.add("")
		s.add(fmt.Sprintf("var _ interface{ %s() int } = %s{}", m.name, m.owner.name))
	}
	return s.text()
}
