//go:build leanmodel

// The builders here write declarations as the collector resolves them, so
// they reach collect.go's addToCollection and join its namespace.
//
//declscope:namespace collect
//
//declscope:shared // the tests of finding, surplus and report build their types here

package internal

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/mpyw/declscope/internal/directive"
)

// leanCollectType writes a type t in user.go and its members as Go structures,
// each resolved as the collector resolves it. A member is a struct field, or
// with asInterface the method name of an interface.
type leanCollectMember struct {
	exported bool
	own      string
}

func leanCollectType(opts Options, typeExported bool, typeOwn, block, file string, members []leanCollectMember, asInterface bool) (*collection, *target, []*target) {
	pkg := types.NewPackage("example.com/p", "p")
	user := &fileInfo{path: "/p/user.go", ns: "user", scope: leanDirective(file, 4)}
	typeName := leanName("thing", typeExported)
	typeObj := types.NewTypeName(token.NoPos, pkg, typeName, nil)
	c := &collection{byObj: map[types.Object]*target{}, byFile: map[*ast.File]*fileInfo{}, refs: map[types.Object][]ref{}}
	typ := &target{obj: typeObj, ident: ast.NewIdent(typeName), kind: kindType, file: user, dir: leanDirective(block, 2).Merge(leanDirective(typeOwn, 3)), anchor: 50}
	c.addToCollection(opts, typ, directive.Decl{})
	var out []*target
	for i, m := range members {
		name := leanName(string(rune('a'+i)), m.exported)
		k, obj := kindField, types.Object(types.NewField(token.NoPos, pkg, name, types.Typ[types.Int], false))
		if asInterface {
			k, obj = kindMethod, types.NewFunc(token.NoPos, pkg, name, types.NewSignatureType(nil, nil, nil, nil, nil, false))
		}
		mt := &target{
			obj: obj, ident: ast.NewIdent(name), kind: k, file: user, contained: true,
			owner: typeName, ownerObj: typeObj, dir: leanDirective(m.own, token.Pos(10+i)), anchor: token.Pos(100 + i),
		}
		c.addToCollection(opts, mt, typ.dir)
		out = append(out, mt)
	}
	return c, typ, out
}

// leanCollectSibling adds an exported field declared on mt's line, beside it
// in typ, as the collector would collect it.
func leanCollectSibling(c *collection, opts Options, typ, mt *target) {
	sibling := &target{
		obj: types.NewField(token.NoPos, typ.obj.Pkg(), "Z"+mt.obj.Name(), types.Typ[types.Int], false), kind: kindField,
		file: mt.file, contained: true, owner: mt.owner, ownerObj: mt.ownerObj, anchor: mt.anchor,
	}
	sibling.ident = ast.NewIdent(sibling.obj.Name())
	c.addToCollection(opts, sibling, typ.dir)
}
