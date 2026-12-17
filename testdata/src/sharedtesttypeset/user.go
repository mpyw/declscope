package sharedtesttypeset

// count is written by position through orderMake's type parameter, whose
// type set holds userRow, from a test file, so the use counts from it.
//
//declscope:shared
type userRow struct{ count int }
