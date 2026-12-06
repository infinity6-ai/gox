# Execllel: Technical Edge Cases & Enhancements

This document tracks identified edge cases and proposed architectural enhancements for the `execllel` project.

---

## 1. Windows Subprocess Tree Termination (Job Objects)

- **Context:**
  On Unix and Linux systems (`execllel_unix.go`, `execllel_linux.go`), processes are assigned their own process groups via `Setpgid: true`, and signals (`SIGTERM`, `SIGKILL`) target `-pgid`. This ensures that all descendant subprocesses (e.g., shell scripts, compilers, child worker processes) are terminated together without leaving orphans.
  
- **Current Limitation:**
  On Windows (`execllel_windows.go`), `Process.Kill()` only terminates the immediate parent process PID. Grandchild processes spawned by that command may continue running orphaned in the background.

- **Proposed Solution:**
  Use Windows Job Objects via `syscall` / Windows API:
  - Create a Job Object using `CreateJobObjectW`.
  - Set `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` via `SetInformationJobObject`.
  - Assign the newly created process handle to the job object using `AssignProcessToJobObject`.
  - Closing the job object handle will automatically terminate the entire descendant process tree on Windows.

---

## 2. Event-Driven Dispatcher for Ultra-Large Scale DAGs

- **Context:**
  In `plannedllel/plannedllel.go`, the scheduler launches a dedicated goroutine for every node in the DAG:
  ```go
  for _, node := range dag.Nodes {
      wg.Add(1)
      go func(n *Node) {
          // waits on doneChans[depID]
          ...
      }(node)
  }
  ```

- **Current Limitation:**
  For typical plans (hundreds to thousands of commands), goroutine overhead is negligible (~2KB per goroutine). However, for extreme plans containing tens or hundreds of thousands of tasks, allocating a persistent blocked goroutine for every node increases memory usage and Go runtime scheduler overhead.

- **Proposed Solution:**
  Replace the goroutine-per-node wait pattern with an event-driven scheduler loop:
  - Track in-memory remaining in-degrees for each task.
  - Maintain an active queue of ready tasks (in-degree == 0).
  - Only spawn or dispatch workers when a task is ready to run.
  - When a task completes, decrement the in-degree of its dependents and enqueue newly ready tasks.

---

## 3. Operational Signal Forwarding in CLI

- **Context:**
  In `cmdexecllel/cmdexecllel.go`, `SIGUSR1` and `SIGUSR2` (on non-Windows platforms) are caught by the CLI signal listener:
  ```go
  if len(userSignals) > 0 {
      userChan := make(chan os.Signal, 4)
      signal.Notify(userChan, userSignals...)
      ...
  }
  ```

- **Current Limitation:**
  Currently, receiving `SIGUSR1` or `SIGUSR2` logs a message to `os.Stderr`, but does not forward the signal to running commands.

- **Proposed Solution:**
  Hook the operational signal channel into the active plan runner / pool instance via `pool.Signal(sig)`:
  - Allow the root command context or runner options to register an operational signal handler.
  - Forward `SIGUSR1` / `SIGUSR2` to all active child process groups so long-running tasks can perform user-defined actions (e.g. log rotation, metrics dump, reload config) without stopping the pool.
