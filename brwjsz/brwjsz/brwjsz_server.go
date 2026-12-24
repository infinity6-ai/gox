package brwjsz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"

	"github.com/infinity6-ai/execllel/execpool"
	"github.com/infinity6-ai/gox/brwjsz/brwclient"
	"github.com/infinity6-ai/gox/brwjsz/internal/handlers"
	"github.com/infinity6-ai/gox/commonz/configz"
	"github.com/infinity6-ai/gox/commonz/constraintz/linez"
	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz"
	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz/linewriterchannelz"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
)

// BrwjszDisableHeadless configures whether to disable headless mode regardless of options.
var BrwjszDisableHeadless = configz.Create("BRWJSZ_DISABLE_HEADLESS", "false")

// Site configures serving static files from a disk directory on the internal server.
type Site = handlers.Site

// Line represents a single captured output line.
type Line = linez.Line

// ProcessHandle wraps the underlying execpool.Job and provides streaming stderr access.
type ProcessHandle struct {
	*execpool.Job
	stderrChan <-chan linez.Line
}

// GetStderr returns the receive-only channel of captured stderr lines.
func (p *ProcessHandle) GetStderr() <-chan linez.Line {
	if p == nil {
		return nil
	}
	return p.stderrChan
}

// CommandOptions configures the browser execution binary, arguments, and stderr handling.
type CommandOptions struct {
	Bin           string
	Args          []string
	Stderr        io.Writer
	CaptureStderr int
}

// Options configures the Browser instance, command arguments, and HTTP server.
type Options struct {
	Site            *Site
	Command         CommandOptions
	Server          httpzserver.Options
	tempUserDataDir string
}

func findChrome() string {
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return "google-chrome"
}

// Chrome configures default browser flags, logging, headless mode, and isolated user profile.
// If binPath is empty, it discovers google-chrome/chromium in PATH.
// If userDataDir is empty, a temporary profile directory is created and cleaned up on Browser.Close().
func (o *Options) Chrome(binPath string, headless bool, userDataDir string) *Options {
	if binPath == "" {
		binPath = findChrome()
	}
	o.Command.Bin = binPath

	if userDataDir == "" {
		tmp, err := os.MkdirTemp("", "brwjsz-profile-*")
		errorz.Check(err)
		o.tempUserDataDir = tmp
		userDataDir = tmp
	}

	flags := []string{
		"--user-data-dir=" + userDataDir,
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--disable-gpu",
		"--enable-logging=stderr",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--disable-component-update",
		"--disable-features=Translate,OptimizationHints",
	}
	if headless {
		disable, _ := strconv.ParseBool(BrwjszDisableHeadless.Req(context.Background()))
		if !disable {
			flags = append(flags, "--headless", "--ozone-platform=headless")
		}
	}

	o.Command.Args = append(flags, o.Command.Args...)
	return o
}

// Browser manages an HTTP server, a spawned browser OS process, and controller IPC.
type Browser struct {
	tempUserDataDir string
	originalArgs    []string
	cmdOpts         CommandOptions
	server          *httpzserver.Server
	hub             *handlers.Hub
	pool            *execpool.Pool
	prc             *ProcessHandle
	lineChannel     *linewriterchannelz.LineWriterChannel[string]
	lineWriter      *linewriterz.LineWriter
	lineWg          sync.WaitGroup
	stderrBuf       bytes.Buffer
}

// New creates and configures a Browser instance.
func New(ctx context.Context, opts Options) *Browser {
	hub := handlers.NewHub()
	srv := httpzserver.New(ctx, opts.Server)
	handlers.AddHandlers(ctx, srv, hub, opts.Site)

	ret := &Browser{
		tempUserDataDir: opts.tempUserDataDir,
		server:          srv,
		hub:             hub,
		cmdOpts:         opts.Command,
		originalArgs:    opts.Command.Args,
	}
	return ret
}

// Close gracefully terminates the browser process, stops the HTTP server, and cleans up temporary profiles.
func (b *Browser) Close() error {
	var jobErr, serverErr, cleanErr error
	if b.prc != nil && b.prc.Job != nil {
		jobErr = b.prc.Job.Stop()
		_ = b.prc.Job.Wait()
	}
	if b.lineWriter != nil {
		_ = b.lineWriter.Close()
	}
	if b.lineChannel != nil {
		_ = b.lineChannel.Close()
		b.lineWg.Wait()
	}
	if b.pool != nil {
		b.pool.Close()
	}
	if b.server != nil {
		serverErr = b.server.Close()
	}
	if b.tempUserDataDir != "" {
		cleanErr = os.RemoveAll(b.tempUserDataDir)
		b.tempUserDataDir = ""
	}
	err := errors.Join(jobErr, serverErr, cleanErr)
	if err != nil {
		return fmt.Errorf("error closing browser: %w", err)
	}
	return nil
}

// Start launches the internal HTTP server, starts the browser process, and waits for the controller to report ready.
func (b *Browser) Start(ctx context.Context) error {
	b.server.Listen()
	b.server.Start()

	b.fixArgs()

	bin := b.cmdOpts.Bin
	if bin == "" {
		bin = findChrome()
	}

	var stderrWriters []io.Writer
	stderrWriters = append(stderrWriters, &b.stderrBuf)

	if b.cmdOpts.Stderr != nil {
		stderrWriters = append(stderrWriters, b.cmdOpts.Stderr)
	}

	var stderrChan chan linez.Line
	if b.cmdOpts.CaptureStderr > 0 {
		b.lineChannel = linewriterchannelz.New[string](b.cmdOpts.CaptureStderr)
		w, err := b.lineChannel.NewWriter("chrome")
		if err != nil {
			_ = b.Close()
			return fmt.Errorf("failed to create line writer for chrome stderr: %w", err)
		}
		b.lineWriter = w
		stderrWriters = append(stderrWriters, w)

		stderrChan = make(chan linez.Line, b.cmdOpts.CaptureStderr)
		b.lineWg.Add(1)
		go func() {
			defer b.lineWg.Done()
			defer close(stderrChan)
			for ev := range b.lineChannel.Channel() {
				if ev.Type == linewriterchannelz.EventLine && ev.Line != nil {
					stderrChan <- *ev.Line
				}
			}
		}()
	}

	b.pool = execpool.New(ctx, execpool.Options{})
	job := b.pool.Push(execpool.Command{
		ID:     "browser",
		Cmd:    append([]string{bin}, b.cmdOpts.Args...),
		Stderr: io.MultiWriter(stderrWriters...),
	})

	b.prc = &ProcessHandle{
		Job:        job,
		stderrChan: stderrChan,
	}

	err := b.hub.WaitReady(ctx)
	if err != nil {
		_ = b.Close()
		return fmt.Errorf("error waiting for browser controller ready: %w (stderr: %s)", err, b.stderrBuf.String())
	}

	return nil
}

func (b *Browser) fixArgs() {
	u := b.server.Base().Clone()
	u.Path = pathz.MustParse(handlers.ControllerPath)
	urlStr := u.String()

	b.cmdOpts.Args = make([]string, 0, len(b.originalArgs)+1)
	urlReplaced := false
	for _, arg := range b.originalArgs {
		if arg == "URL" {
			b.cmdOpts.Args = append(b.cmdOpts.Args, urlStr)
			urlReplaced = true
		} else {
			b.cmdOpts.Args = append(b.cmdOpts.Args, arg)
		}
	}
	if !urlReplaced {
		b.cmdOpts.Args = append(b.cmdOpts.Args, urlStr)
	}
}

// Process returns the process handle with job control and streaming stderr access.
func (b *Browser) Process() *ProcessHandle {
	return b.prc
}

// Job returns the underlying execpool.Job handle.
func (b *Browser) Job() *execpool.Job {
	if b.prc != nil {
		return b.prc.Job
	}
	return nil
}

// GetStderr returns the receive-only channel of captured stderr lines.
func (b *Browser) GetStderr() <-chan linez.Line {
	if b.prc != nil {
		return b.prc.GetStderr()
	}
	return nil
}

// Stderr returns the full captured stderr text as a string.
func (b *Browser) Stderr() string {
	return b.stderrBuf.String()
}

// Server returns the underlying HTTP server instance.
func (b *Browser) Server() *httpzserver.Server {
	return b.server
}

// WaitStop returns a channel that is closed when a stop request is received by the server.
func (b *Browser) WaitStop() <-chan struct{} {
	return b.hub.WaitStop()
}

// Client returns a Client handle to communicate with the browser controller.
func (b *Browser) Client() *brwclient.Client {
	u := b.server.Base().Clone()
	u.Path = pathz.MustParse(handlers.BasePath)
	return &brwclient.Client{
		BaseUrl:    u,
		Dispatcher: b.hub,
	}
}
