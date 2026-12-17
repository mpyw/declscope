package fixtypeownshared

// entry crosses, and so does key. note states //declscope:shared of its own,
// which binds only while entry states no scope: widened, entry would give note
// that scope anyway, and the unused rule would report the directive the author
// wrote. So entry's fix is withheld, and key, which nothing widens now, takes
// its own. Tag's directive binds nothing, as Label's below, and goes: entry
// is not widened, so Tag stays shared by its exportedness.
type entry struct { // want `type entry is private to namespace "user", but is used from namespace "order"`
	key string // want `field entry.key is private to namespace "user", but is used from namespace "order"`
	//declscope:shared // order.go reads it
	note string
	//declscope:shared // want `unused //declscope:shared on entry.Tag: it already has shared scope`
	Tag string
}

// Label states //declscope:shared too, but it is exported, so the directive
// binds nothing before the fix either. The fix on pair is offered, and
// Label's directive is deleted in the same run.
type pair struct { // want `type pair is private to namespace "user", but is used from namespace "order"`
	//declscope:shared // want `unused //declscope:shared on pair.Label: it already has shared scope`
	Label string
}
