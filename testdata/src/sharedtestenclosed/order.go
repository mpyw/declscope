package sharedtestenclosed

type orderArea interface{ area() int }

var orderShape orderArea = shapeNew()

func orderRun() int {
	return user{}.id + cardHeld() + cardRun() + itemRow() + orderShape.area()
}

var _ = orderRun
