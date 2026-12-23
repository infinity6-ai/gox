// Package cmdflowz provides command-line interface definitions and commands for flowz.
package cmdflowz

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/infinity6-ai/gox/flowz/cluster"
	"github.com/infinity6-ai/gox/flowz/registry"
	"github.com/infinity6-ai/gox/flowz/version"
	"github.com/spf13/cobra"
)

// PrepareOptions configures root command I/O streams and execution options.
type PrepareOptions struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Prepare initializes and returns the root cobra command for flowz using default streams.
func Prepare(ctx context.Context) *cobra.Command {
	return PrepareWithOptions(ctx, PrepareOptions{})
}

// PrepareWithOptions initializes and returns the root cobra command for flowz with explicit stream options.
func PrepareWithOptions(ctx context.Context, opts PrepareOptions) *cobra.Command {
	var rootCmd = &cobra.Command{
		Version: version.Version(),
		Use:     "flowz",
		Short:   "flowz pipes, tasks and multiprocessing orchestrator",
	}

	if opts.In != nil {
		rootCmd.SetIn(opts.In)
	}
	if opts.Out != nil {
		rootCmd.SetOut(opts.Out)
	}
	if opts.Err != nil {
		rootCmd.SetErr(opts.Err)
	}

	rootCmd.AddCommand(newVersionCmd(opts))
	rootCmd.AddCommand(newWorkerCmd(opts))
	rootCmd.AddCommand(newInspectCmd(opts))
	rootCmd.AddCommand(newRunCmd(opts))

	return rootCmd
}

// Execute executes the given root cobra command with the provided context and terminates the process on error.
func Execute(ctx context.Context, rootCmd *cobra.Command) {
	if err := rootCmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newVersionCmd(opts PrepareOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the current version",
		Run: func(cmd *cobra.Command, args []string) {
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, version.Version())
		},
	}
}

func newWorkerCmd(opts PrepareOptions) *cobra.Command {
	var addr string
	var readTimeout time.Duration
	var writeTimeout time.Duration

	cmd := &cobra.Command{
		Use:   "worker",
		Short: "Start HTTP/2 cluster worker service",
		RunE: func(cmd *cobra.Command, args []string) error {
			targetAddr := addr
			if targetAddr == "" {
				if port := os.Getenv("PORT"); port != "" {
					targetAddr = ":" + port
				} else {
					targetAddr = ":8080"
				}
			}

			handler := cluster.NewWorkerHandler(cluster.WorkerOptions{
				ReadTimeout:  readTimeout,
				WriteTimeout: writeTimeout,
			})

			server := &http.Server{
				Addr:         targetAddr,
				Handler:      handler,
				ReadTimeout:  readTimeout,
				WriteTimeout: writeTimeout,
			}

			ln, err := net.Listen("tcp", targetAddr)
			if err != nil {
				return fmt.Errorf("cmdflowz worker listen on %s: %w", targetAddr, err)
			}
			defer ln.Close()

			go func() {
				<-cmd.Context().Done()
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = server.Shutdown(shutdownCtx)
			}()

			fmt.Fprintf(cmd.OutOrStdout(), "flowz worker listening on %s\n", ln.Addr().String())

			if sErr := server.Serve(ln); sErr != nil && sErr != http.ErrServerClosed {
				return fmt.Errorf("cmdflowz worker serve: %w", sErr)
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&addr, "addr", "a", "", "Server listen address (default ':8080' or '$PORT')")
	cmd.Flags().DurationVar(&readTimeout, "read-timeout", 30*time.Second, "Max duration for reading request stream")
	cmd.Flags().DurationVar(&writeTimeout, "write-timeout", 30*time.Second, "Max duration for writing response stream")

	return cmd
}

func newInspectCmd(opts PrepareOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "inspect [task-name]",
		Aliases: []string{"tasks", "list-tasks"},
		Short:   "Inspect registered pipeline tasks",
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

			if len(args) == 0 {
				tasks := registry.ListTasks()
				if len(tasks) == 0 {
					fmt.Fprintln(out, "No tasks registered")
					return nil
				}
				fmt.Fprintln(out, "Registered tasks:")
				for _, name := range tasks {
					desc, err := registry.GetDescriptor(name)
					if err != nil {
						continue
					}
					sig := fmt.Sprintf("Pipe[%v] -> Pipe[%v]", desc.InType, desc.OutType)
					if desc.Description != "" {
						fmt.Fprintf(out, "  - %s: %s (%s)\n", desc.Name, sig, desc.Description)
					} else {
						fmt.Fprintf(out, "  - %s: %s\n", desc.Name, sig)
					}
				}
				return nil
			}

			taskName := args[0]
			desc, err := registry.GetDescriptor(taskName)
			if err != nil {
				return fmt.Errorf("inspect task: %w", err)
			}

			fmt.Fprintf(out, "Task:        %s\n", desc.Name)
			if desc.Description != "" {
				fmt.Fprintf(out, "Description: %s\n", desc.Description)
			}
			fmt.Fprintf(out, "Signature:   Pipe[%v] -> Pipe[%v]\n", desc.InType, desc.OutType)
			return nil
		},
	}
}

func newRunCmd(opts PrepareOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "run <task-name>",
		Short: "Run a registered task locally against standard input/output streams",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskName := args[0]
			if !registry.HasTask(taskName) {
				return fmt.Errorf("cmdflowz run: task %q not found", taskName)
			}

			in := cmd.InOrStdin()
			out := cmd.OutOrStdout()

			if err := registry.InvokeStream(taskName, cmd.Context(), in, out, cluster.ReadFrame, cluster.WriteFrame); err != nil {
				return fmt.Errorf("cmdflowz run task %q: %w", taskName, err)
			}
			return nil
		},
	}
}
