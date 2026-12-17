package sharedtestmembers

// Under surplus strict, each field a type's directive widens beyond its
// uses is narrowed to the narrowest scope its uses need: private, or
// shared(test) beneath a shared type. A field that needs more than a
// shared(test) type gives it is the boundary rule's, which writes shared.

//declscope:shared
type userWide struct {
	none  int
	tests int
	plain int
	both  int
}

//declscope:shared(test)
type userOpen struct {
	none  int
	tests int
	plain int
	both  int
}

func MakeUserWide() userWide { return userWide{} }

func MakeUserOpen() userOpen { return userOpen{} }
