package flowztkconsume

type Options[T any, S any, R any] struct {
	NewAcc  func() (S, R, error)
	Consume func(acc S, consume func(elements []T) (int, error)) error
	Reduce  func(splits []S, result R) error
}
