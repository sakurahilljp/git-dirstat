//go:build unix

package cmd

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func startSingleReadExcludeFIFO(t *testing.T, content string) (fifoPath string, stop func() int32) {
	t.Helper()
	fifoPath = filepath.Join(t.TempDir(), "exclude.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("syscall.Mkfifo(%q) failed: %v", fifoPath, err)
	}

	var openCount atomic.Int32
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			fd, err := syscall.Open(fifoPath, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				if errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.EINTR) {
					select {
					case <-done:
						return
					case <-time.After(2 * time.Millisecond):
						continue
					}
				}
				return
			}
			n := openCount.Add(1)
			if n == 1 {
				_, _ = syscall.Write(fd, []byte(content))
			}
			_ = syscall.Close(fd)

			// Wait briefly before polling again so the first reader can close its fd after EOF,
			// while still detecting and unblocking a buggy second open without hanging.
			select {
			case <-done:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()

	var once sync.Once
	stop = func() int32 {
		once.Do(func() {
			close(done)
			wg.Wait()
		})
		return openCount.Load()
	}
	t.Cleanup(func() {
		_ = stop()
	})
	return fifoPath, stop
}

func openTestPTY(t *testing.T) *os.File {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available to allocate test PTY")
	}

	cmd := exec.Command(py, "-c", "import os, pty, sys; m, s = pty.openpty(); print(os.ttyname(s), flush=True); sys.stdin.read()")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe failed: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		t.Fatalf("StdoutPipe failed: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		t.Fatalf("failed to start python3 PTY helper: %v", err)
	}

	var waitOnce sync.Once
	waitHelper := func() {
		waitOnce.Do(func() {
			_ = stdin.Close()
			_ = stdout.Close()
			_ = cmd.Wait()
		})
	}
	t.Cleanup(waitHelper)

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		waitHelper()
		t.Skipf("test PTY unavailable: %v (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}
	slavePath := strings.TrimSpace(line)
	slave, err := os.OpenFile(slavePath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("cannot open PTY slave %q: %v", slavePath, err)
	}
	t.Cleanup(func() {
		_ = slave.Close()
	})
	if !isatty.IsTerminal(slave.Fd()) {
		t.Skipf("opened slave %q is not reported as a terminal", slavePath)
	}
	return slave
}

func executeRootWithTimeout(t *testing.T, ctx context.Context, args []string) error {
	t.Helper()
	c := NewRootCommand()
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	c.SetArgs(args)

	errCh := make(chan error, 1)
	go func() {
		errCh <- c.ExecuteContext(ctx)
	}()
	select {
	case err := <-errCh:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("root.ExecuteContext(%v) timed out (possible hanging FIFO)", args)
		return io.EOF
	}
}

func TestRootCommand_InteractiveSingleReadExcludeFromFIFO(t *testing.T) {
	t.Run("non_tty_reads_fifo_once", func(t *testing.T) {
		setNonTTYStdin(t)
		fifoPath, stop := startSingleReadExcludeFIFO(t, "vendor/\n")

		err := executeRootWithTimeout(t, context.Background(), []string{"-i", "--exclude-from", fifoPath})
		opens := stop()
		if opens != 1 {
			t.Errorf("FIFO opened %d times, want 1", opens)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "non-terminal environment") {
			t.Errorf("error %q missing non-terminal message", err.Error())
		}
	})

	t.Run("canceled_context_reads_fifo_once", func(t *testing.T) {
		setNonTTYStdin(t)
		fifoPath, stop := startSingleReadExcludeFIFO(t, "vendor/\n")

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := executeRootWithTimeout(t, ctx, []string{"-i", "--exclude-from", fifoPath})
		opens := stop()
		if opens != 1 {
			t.Errorf("FIFO opened %d times, want 1", opens)
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, got ExitCodeError: %v", err)
		}
	})

	t.Run("tty_non_git_dir_reads_fifo_once", func(t *testing.T) {
		slave := openTestPTY(t)
		origStdin := os.Stdin
		os.Stdin = slave
		t.Cleanup(func() {
			os.Stdin = origStdin
		})

		t.Chdir(t.TempDir())
		fifoPath, stop := startSingleReadExcludeFIFO(t, "vendor/\n")

		err := executeRootWithTimeout(t, context.Background(), []string{"-i", "--exclude-from", fifoPath})
		opens := stop()
		if opens != 1 {
			t.Errorf("FIFO opened %d times, want 1 (root must not re-run ParseAndValidate)", opens)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected ExitCodeError(1) from non-git dir, got %T (%v)", err, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "git repository") {
			t.Errorf("error %q does not mention git repository", err.Error())
		}
	})
}
