package flowztkconsume

type Options[T any, S any, R any] struct {
	MaxConcurrency int
	BeginResult    func() (R, error)
	BeginSlice     func() (S, error)
	Consume        func(acc S, consume func(elements []T) (int, error)) error
	FinalizeSlice  func(acc S) error
	Reduce         func(result R, splits []S) error
	FinalizeResult func(result R) error
}
