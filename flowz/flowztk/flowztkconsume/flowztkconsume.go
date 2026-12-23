package flowztkconsume

type Options[T any, S any, R any] struct {
	NewResult func() (*R, func() (*S, error), error) // create only in DAG runtime
	Consume   func(acc *S, consume func(elements []T) (int, error)) error
	Reduce    func(result *R, splits []*S) error // can be called several times
}
