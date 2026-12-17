package fixunusedprivateouter

func orderAge(u User) int { return u.age }

var _ = orderAge
