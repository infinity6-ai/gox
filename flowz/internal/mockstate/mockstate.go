// Package mockstate provides a test double for task.State to support isolated unit testing.
package mockstate

import (
	"sync/atomic"

	"github.com/infinity6-ai/gox/flowz/task"
)

// Options configures a MockState instance.
type Options struct {
	Status         task.Status
	ActiveRoutines int
}

// MockState provides a mock implementation of task.State for testing.
type MockState struct {
	status         atomic.Int32
	activeRoutines atomic.Int32
}

// New creates a new MockState configured with the given options.
func New(opts Options) *MockState {
	m := &MockState{}
	m.status.Store(int32(opts.Status))
	m.activeRoutines.Store(int32(opts.ActiveRoutines))
	return m
}

// Status returns the configured lifecycle status.
func (m *MockState) Status() task.Status {
	return task.Status(m.status.Load())
}

// SetStatus updates the lifecycle status.
func (m *MockState) SetStatus(s task.Status) {
	m.status.Store(int32(s))
}

// ActiveRoutines returns the configured active in-flight worker count.
func (m *MockState) ActiveRoutines() int {
	return int(m.activeRoutines.Load())
}

// SetActiveRoutines updates the active in-flight worker count.
func (m *MockState) SetActiveRoutines(n int) {
	m.activeRoutines.Store(int32(n))
}
