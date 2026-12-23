package flowztkconsume

type Options[T any, S any, R any] struct {
	NewAcc  func() (S, R)
	Consume func(acc S, consume func(elements []T))
	Reduce  func(splits []S, result R)
}
