package flowztkconsume

type Options[T any, S any, R any] struct {
	NewResult func() (R, error)
	NewAcc    func(result R) (S, error)
	Consume   func(result R, acc S, consume func(elements []T) (int, error)) error
	Reduce    func(result R, splits []S) error
}
