// Package fixunusedprivateouter pins that a redundant directive under an
// outer //declscope:private is still deleted while other takers of the outer
// directive cross into another namespace: their boundary reports carry no fix,
// so nothing waits on the outer directive (#471 review).
package fixunusedprivateouter

//declscope:private
type User struct { // want `type User is declared private by //declscope:private, but is used from namespace "order"`
	//declscope:private // want `unused //declscope:private on User.name: it already has private scope`
	name string
	age  int // want `field User.age is declared private by //declscope:private on User, but is used from namespace "order"`
}
