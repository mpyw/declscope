package fixunusedstrictwidened

// The boundary fix widens item. Name's directive goes in the same run: with
// it deleted, Name takes the type's new //declscope:shared.
type item struct { // want `type item is private to namespace "user", but is used from namespace "order"`
	//declscope:shared // want `unused //declscope:shared on item.Name: it already has shared scope`
	Name int
}
