package sharedtestvariant

// userFixture is used from a test file of another namespace alone. Only the
// test variant sees that use: it reports and writes shared(test). The
// non-test variant sees no use and says nothing.
func userFixture() int { return 1 }

// userProbe states shared(test) and is used from a non-test file of another
// namespace. The non-test variant reads shared(test) as private there, and
// both variants report the same use with the same wording and no fix, since
// the directive is the author's.
//
//declscope:shared(test)
func userProbe() int { return 2 }
