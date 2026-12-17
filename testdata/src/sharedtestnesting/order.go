package sharedtestnesting

type orderLine struct {
	userBase
}

func orderRun() int {
	return userLoad() + cardFloor + MakeCard().note + orderLine{}.id()
}

func (l orderLine) id() int { return 0 }

var _ = orderRun
