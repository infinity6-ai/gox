package execllel

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// JobStatus describes the current lifecycle state of a job.
type JobStatus string

const (
	StatusPending   JobStatus = "pending"
	StatusRunning   JobStatus = "running"
	StatusCompleted JobStatus = "completed"
	StatusFailed    JobStatus = "failed"
	StatusStopped   JobStatus = "stopped"
	StatusKilled    JobStatus = "killed"
)

func (s JobStatus) String() string {
	return string(s)
}

// Command defines a single command to be executed.
type Command struct {
	ID          string        `json:"id,omitempty"`
	Name        string        `json:"name,omitempty"`
	Cmd         []string      `json:"cmd"`
	Dir         string        `json:"dir,omitempty"`
	Env         []string      `json:"env,omitempty"`
	Stdout      io.Writer     `json:"-"`
	Stderr      io.Writer     `json:"-"`
	Timeout     time.Duration `json:"timeout,omitempty"`
	IgnoreError bool          `json:"ignore_error,omitempty"`
}

// CommandResult stores the execution outcome of a job.
type CommandResult struct {
	Command    *Command   `json:"command"`
	Status     JobStatus  `json:"status"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	ErrMessage string     `json:"err_message,omitempty"`
	StartTime  *time.Time `json:"start_time,omitempty"`
	EndTime    *time.Time `json:"end_time,omitempty"`
}

// Job represents a single command execution handle (Future/Promise).
type Job struct {
	id     string
	cmd    Command
	pool   *Execllel
	status JobStatus
	mu     sync.RWMutex

	doneChan chan struct{}
	result   *CommandResult
	err      error

	osCmd     *exec.Cmd
	pgid      int
	cancelCmd context.CancelFunc
}

func newJob(id string, cmd Command, pool *Execllel) *Job {
	j := &Job{
		id:       id,
		cmd:      cmd,
		pool:     pool,
		status:   StatusPending,
		doneChan: make(chan struct{}),
	}
	j.result = &CommandResult{
		Command: &j.cmd,
		Status:  StatusPending,
	}
	return j
}

// ID returns the job's identifier.
func (j *Job) ID() string {
	return j.id
}

// Status returns the current lifecycle status of the job.
func (j *Job) Status() JobStatus {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.status
}

// Result returns a thread-safe snapshot of the execution outcome and any error encountered.
// It is valid and safe to call at any lifecycle stage (never returns a nil *CommandResult).
func (j *Job) Result() (*CommandResult, error) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	res := *j.result
	return &res, j.err
}

// Wait blocks until the job finishes or is terminated, returning any error.
func (j *Job) Wait() error {
	<-j.doneChan
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.err
}

// Stop gracefully terminates the job (sending SIGTERM to its process group).
func (j *Job) Stop() error {
	j.mu.Lock()
	defer j.mu.Unlock()

	switch j.status {
	case StatusPending:
		j.status = StatusStopped
		j.err = fmt.Errorf("job %s stopped before starting", j.id)
		j.result.Status = StatusStopped
		j.result.ErrMessage = j.err.Error()
		close(j.doneChan)
		return nil

	case StatusRunning:
		j.status = StatusStopped
		if j.pgid > 0 {
			if err := syscall.Kill(-j.pgid, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
				return fmt.Errorf("failed to send SIGTERM to pgid %d: %w", j.pgid, err)
			}
		} else if j.osCmd != nil && j.osCmd.Process != nil {
			if err := j.osCmd.Process.Signal(syscall.SIGTERM); err != nil && err != syscall.ESRCH {
				return fmt.Errorf("failed to send SIGTERM to pid %d: %w", j.osCmd.Process.Pid, err)
			}
		}
		return nil

	default:
		return nil
	}
}

// Kill forcefully terminates the job (sending SIGKILL to its process group).
func (j *Job) Kill() error {
	j.mu.Lock()
	defer j.mu.Unlock()

	switch j.status {
	case StatusPending:
		j.status = StatusKilled
		j.err = fmt.Errorf("job %s killed before starting", j.id)
		j.result.Status = StatusKilled
		j.result.ErrMessage = j.err.Error()
		close(j.doneChan)
		return nil

	case StatusRunning:
		j.status = StatusKilled
		if j.pgid > 0 {
			if err := syscall.Kill(-j.pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
				return fmt.Errorf("failed to send SIGKILL to pgid %d: %w", j.pgid, err)
			}
		} else if j.osCmd != nil && j.osCmd.Process != nil {
			if err := j.osCmd.Process.Kill(); err != nil && err != syscall.ESRCH {
				return fmt.Errorf("failed to kill pid %d: %w", j.osCmd.Process.Pid, err)
			}
		}
		if j.cancelCmd != nil {
			j.cancelCmd()
		}
		return nil

	default:
		return nil
	}
}

// WaitAll blocks until all specified jobs complete and returns the first error encountered.
func WaitAll(jobs ...*Job) error {
	var firstErr error
	for _, j := range jobs {
		if err := j.Wait(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// StopAll sends SIGTERM to all specified jobs and returns the first error encountered.
func StopAll(jobs ...*Job) error {
	var firstErr error
	for _, j := range jobs {
		if err := j.Stop(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// KillAll sends SIGKILL to all specified jobs and returns the first error encountered.
func KillAll(jobs ...*Job) error {
	var firstErr error
	for _, j := range jobs {
		if err := j.Kill(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
