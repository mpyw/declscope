//declscope:shared(test)

package sharedtestenclosed

// shapeSquare's method is reached from order.go only through the conversion
// written there: no name of this file is spelled outside it but shapeNew's.
// Boundary reports no such reach, so no fix moves the method off the file's
// directive, and it keeps the directive in use.
type shapeSquare struct{}

func (shapeSquare) area() int { return 4 }

//declscope:shared // order.go converts its squares
func shapeNew() shapeSquare { return shapeSquare{} }
