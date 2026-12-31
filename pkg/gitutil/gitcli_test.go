package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestBuildGitEnv(t *testing.T) {
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LC_MESSAGES", "ja_JP.UTF-8")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_DIRSTAT_TEST_UNRELATED", "keep-me=value")

	env := buildGitEnv()
	counts := make(map[string]int, len(env))
	values := make(map[string]string, len(env))
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		counts[k]++
		values[k] = v
	}

	if counts["LC_ALL"] != 0 {
		t.Errorf("expected LC_ALL to be stripped, got %q", values["LC_ALL"])
	}
	wantOverrides := map[string]string{
		"GIT_OPTIONAL_LOCKS":         "0",
		"LC_MESSAGES":                "C",
		"GIT_TERMINAL_PROMPT":        "0",
		"GIT_DIRSTAT_TEST_UNRELATED": "keep-me=value",
	}
	for k, want := range wantOverrides {
		if counts[k] != 1 {
			t.Errorf("env key %q appeared %d times, want 1", k, counts[k])
		}
		if values[k] != want {
			t.Errorf("env[%q] = %q, want %q", k, values[k], want)
		}
	}
}

func TestRunGitCommand_ContextCanceledAndDeadline(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	_ = commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

	t.Run("runGitCommand canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := runGitCommand(ctx, dir, nil, "rev-parse", "--git-dir")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %T: %v", err, err)
		}
	})

	t.Run("runGitCommand deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		_, err := runGitCommand(ctx, dir, nil, "rev-parse", "--git-dir")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %T: %v", err, err)
		}
	})

	t.Run("runGitCommandWithStream canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		called := false
		err := runGitCommandWithStream(ctx, dir, []string{"cat-file", "blob", "HEAD:a.txt"}, func(io.Reader) error {
			called = true
			return nil
		})
		if called {
			t.Errorf("callback should not be invoked when context is already canceled")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %T: %v", err, err)
		}
	})

	t.Run("runGitCommandWithStream deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		called := false
		err := runGitCommandWithStream(ctx, dir, []string{"cat-file", "blob", "HEAD:a.txt"}, func(io.Reader) error {
			called = true
			return nil
		})
		if called {
			t.Errorf("callback should not be invoked when deadline is already exceeded")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %T: %v", err, err)
		}
	})
}

func TestRunGitCommand_MissingGitInPath(t *testing.T) {
	emptyDir := t.TempDir()
	t.Setenv("PATH", emptyDir)
	repoDir := t.TempDir()

	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "runGitCommand",
			run: func() error {
				_, err := runGitCommand(context.Background(), repoDir, nil, "rev-parse", "--git-dir")
				return err
			},
		},
		{
			name: "runGitCommandWithStream",
			run: func() error {
				return runGitCommandWithStream(context.Background(), repoDir, []string{"rev-parse", "--git-dir"}, func(io.Reader) error {
					return nil
				})
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if err == nil {
				t.Fatalf("expected error when git is missing from PATH, got nil")
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
			}
			if !strings.Contains(err.Error(), "git executable not found in PATH") {
				t.Errorf("error %q does not mention missing git executable in PATH", err.Error())
			}
			if !errors.Is(err, exec.ErrNotFound) {
				t.Errorf("expected wrapped exec.ErrNotFound, got %T: %v", err, err)
			}
		})
	}
}

func TestRunGitCommandWithStream_CallbackErrorAndGitError(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	largeContent := bytes.Repeat([]byte("0123456789abcdef\n"), 16*1024) // ~272 KiB (larger than typical pipe buffer)
	_ = commitTestFile(t, dir, "big.txt", largeContent, "add big file")

	t.Run("early callback error stops child cleanly and propagates error", func(t *testing.T) {
		sentinel := errors.New("early callback stop")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		err := runGitCommandWithStream(ctx, dir, []string{"cat-file", "blob", "HEAD:big.txt"}, func(r io.Reader) error {
			buf := make([]byte, 16)
			if _, readErr := io.ReadFull(r, buf); readErr != nil {
				return readErr
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected sentinel error %v, got %T: %v", sentinel, err, err)
		}
		if ctx.Err() != nil {
			t.Fatalf("parent context unexpectedly terminated: %v", ctx.Err())
		}
	})

	t.Run("non-existent repo returns gitCommandError", func(t *testing.T) {
		missingRepo := filepath.Join(t.TempDir(), "does-not-exist")
		err := runGitCommandWithStream(context.Background(), missingRepo, []string{"cat-file", "blob", "HEAD:big.txt"}, func(r io.Reader) error {
			_, copyErr := io.Copy(io.Discard, r)
			return copyErr
		})
		var cmdErr *gitCommandError
		if !errors.As(err, &cmdErr) {
			t.Fatalf("expected *gitCommandError, got %T: %v", err, err)
		}
		if cmdErr.exitCode == 0 {
			t.Errorf("expected non-zero exitCode, got 0")
		}
		if cmdErr.stderr == "" {
			t.Errorf("expected non-empty stderr")
		}
		if !strings.Contains(cmdErr.Error(), "git cat-file failed") {
			t.Errorf("unexpected error message: %q", cmdErr.Error())
		}
		var execExit *exec.ExitError
		if !errors.As(err, &execExit) {
			t.Errorf("expected wrapped *exec.ExitError, got %T", cmdErr.Unwrap())
		}
	})

	t.Run("bad object returns gitCommandError for stream and buffered commands", func(t *testing.T) {
		badSpec := "HEAD:nonexistent-file.txt"

		streamErr := runGitCommandWithStream(context.Background(), dir, []string{"cat-file", "blob", badSpec}, func(r io.Reader) error {
			_, copyErr := io.Copy(io.Discard, r)
			return copyErr
		})
		var streamCmdErr *gitCommandError
		if !errors.As(streamErr, &streamCmdErr) {
			t.Fatalf("stream: expected *gitCommandError, got %T: %v", streamErr, streamErr)
		}
		if streamCmdErr.exitCode == 0 || streamCmdErr.stderr == "" {
			t.Errorf("stream: expected non-zero exit code and stderr, got code=%d stderr=%q", streamCmdErr.exitCode, streamCmdErr.stderr)
		}

		_, bufErr := runGitCommand(context.Background(), dir, nil, "cat-file", "blob", badSpec)
		var bufCmdErr *gitCommandError
		if !errors.As(bufErr, &bufCmdErr) {
			t.Fatalf("buffered: expected *gitCommandError, got %T: %v", bufErr, bufErr)
		}
		if bufCmdErr.exitCode == 0 || bufCmdErr.stderr == "" {
			t.Errorf("buffered: expected non-zero exit code and stderr, got code=%d stderr=%q", bufCmdErr.exitCode, bufCmdErr.stderr)
		}
	})
}

func TestProviderBase_LifecycleAndZeroValue(t *testing.T) {
	t.Parallel()

	t.Run("named provider lifecycle and cancellation", func(t *testing.T) {
		b := newProviderBase("sample")
		reqCtx, cancel, err := b.requestContext(context.Background())
		if err != nil {
			t.Fatalf("requestContext failed: %v", err)
		}
		defer cancel()

		preCanceled, preCancel := context.WithCancel(context.Background())
		preCancel()
		if _, _, err := b.requestContext(preCanceled); !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled for pre-canceled ctx, got %v", err)
		}

		if err := b.Close(); err != nil {
			t.Fatalf("first Close failed: %v", err)
		}
		if err := b.Close(); err != nil {
			t.Fatalf("second Close failed: %v", err)
		}
		select {
		case <-reqCtx.Done():
			if !errors.Is(reqCtx.Err(), context.Canceled) {
				t.Errorf("expected active reqCtx to be canceled on Close, got %v", reqCtx.Err())
			}
		case <-time.After(time.Second):
			t.Errorf("timed out waiting for active reqCtx to be canceled on Close")
		}

		_, _, err = b.requestContext(context.Background())
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 || err.Error() != "sample provider is closed" {
			t.Errorf("got (%v), want ExitCodeError(1) %q", err, "sample provider is closed")
		}
	})

	t.Run("zero value Close and closed error", func(t *testing.T) {
		var zero providerBase
		// Open zero-value providerBase with nil ctx delegates safely to combineContexts.
		reqCtx, cancel, err := zero.requestContext(nil)
		if err != nil {
			t.Fatalf("open zero requestContext(nil) failed: %v", err)
		}
		if reqCtx.Err() != nil {
			t.Errorf("expected open zero reqCtx to be active, got %v", reqCtx.Err())
		}
		cancel()

		if err := zero.Close(); err != nil {
			t.Fatalf("zero Close failed: %v", err)
		}
		if err := zero.Close(); err != nil {
			t.Fatalf("second zero Close failed: %v", err)
		}
		_, _, err = zero.requestContext(context.Background())
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 || err.Error() != "provider is closed" {
			t.Errorf("got (%v), want ExitCodeError(1) %q", err, "provider is closed")
		}
	})
}

func TestRunGitCommand_UnicodeAndSpacePathsWithNoQuotepath(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	relPath := "dir with spaces/日本語 ファイル.txt"
	content := "こんにちは 世界\nsecond line\n"
	_ = commitTestFile(t, dir, relPath, []byte(content), "add unicode path")

	out, err := runGitCommand(context.Background(), dir, nil, "ls-files")
	if err != nil {
		t.Fatalf("ls-files failed: %v", err)
	}
	got := strings.TrimSpace(string(out))
	if got != relPath {
		t.Fatalf("ls-files output = %q, want unquoted %q", got, relPath)
	}

	var streamed bytes.Buffer
	err = runGitCommandWithStream(context.Background(), dir, []string{"cat-file", "blob", "HEAD:" + relPath}, func(r io.Reader) error {
		_, copyErr := io.Copy(&streamed, r)
		return copyErr
	})
	if err != nil {
		t.Fatalf("cat-file stream failed: %v", err)
	}
	if streamed.String() != content {
		t.Fatalf("streamed content = %q, want %q", streamed.String(), content)
	}
}

func TestGitCommandError_FormattingFallback(t *testing.T) {
	t.Parallel()
	baseErr := errors.New("boom")

	tests := []struct {
		name string
		err  *gitCommandError
		want string
	}{
		{
			name: "with subcmd and stderr",
			err:  &gitCommandError{args: []string{"log", "-n", "1"}, exitCode: 128, stderr: "fatal: bad", err: baseErr},
			want: "git log failed (exit 128): fatal: bad",
		},
		{
			name: "without subcmd with stderr",
			err:  &gitCommandError{exitCode: 128, stderr: "fatal: bad", err: baseErr},
			want: "git failed (exit 128): fatal: bad",
		},
		{
			name: "with subcmd without stderr",
			err:  &gitCommandError{args: []string{"blame"}, exitCode: 2, err: baseErr},
			want: "git blame failed (exit 2): boom",
		},
		{
			name: "without subcmd or stderr",
			err:  &gitCommandError{exitCode: -1, err: baseErr},
			want: "git failed (exit -1): boom",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.err.Error(); got != tc.want {
				t.Errorf("Error() = %q, want %q", got, tc.want)
			}
			if !errors.Is(tc.err, baseErr) {
				t.Errorf("expected Unwrap() to expose baseErr")
			}
		})
	}
}

func TestIsGitSilentExitCode1(t *testing.T) {
	t.Parallel()
	baseErr := errors.New("exit status 1")
	var typedNil *gitCommandError

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil error",
			err:  nil,
			want: false,
		},
		{
			name: "plain error",
			err:  errors.New("plain error"),
			want: false,
		},
		{
			name: "model.ExitCodeError",
			err:  model.NewRuntimeError("runtime failure"),
			want: false,
		},
		{
			name: "context.Canceled",
			err:  context.Canceled,
			want: false,
		},
		{
			name: "direct gitCommandError exit 1 empty stderr",
			err:  &gitCommandError{args: []string{"rev-parse"}, exitCode: 1, stderr: "", err: baseErr},
			want: true,
		},
		{
			name: "wrapped gitCommandError exit 1 empty stderr",
			err:  fmt.Errorf("wrap: %w", &gitCommandError{args: []string{"merge-base"}, exitCode: 1, stderr: "", err: baseErr}),
			want: true,
		},
		{
			name: "gitCommandError exit 1 non-empty stderr",
			err:  &gitCommandError{args: []string{"rev-parse"}, exitCode: 1, stderr: "fatal: bad revision", err: baseErr},
			want: false,
		},
		{
			name: "wrapped gitCommandError exit 1 non-empty stderr",
			err:  fmt.Errorf("wrap: %w", &gitCommandError{args: []string{"rev-parse"}, exitCode: 1, stderr: "fatal: bad revision", err: baseErr}),
			want: false,
		},
		{
			name: "gitCommandError exit 1 whitespace-only stderr",
			err:  &gitCommandError{args: []string{"show-ref"}, exitCode: 1, stderr: " ", err: baseErr},
			want: false,
		},
		{
			name: "gitCommandError exit 0 empty stderr",
			err:  &gitCommandError{args: []string{"rev-parse"}, exitCode: 0, stderr: "", err: baseErr},
			want: false,
		},
		{
			name: "gitCommandError exit 2 empty stderr",
			err:  &gitCommandError{args: []string{"rev-parse"}, exitCode: 2, stderr: "", err: baseErr},
			want: false,
		},
		{
			name: "gitCommandError exit 128 empty stderr",
			err:  &gitCommandError{args: []string{"rev-parse"}, exitCode: 128, stderr: "", err: baseErr},
			want: false,
		},
		{
			name: "gitCommandError exit -1 empty stderr",
			err:  &gitCommandError{args: []string{"rev-parse"}, exitCode: -1, stderr: "", err: baseErr},
			want: false,
		},
		{
			name: "typed nil *gitCommandError",
			err:  typedNil,
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("isGitSilentExitCode1 panicked: %v", r)
				}
			}()
			if got := isGitSilentExitCode1(tc.err); got != tc.want {
				t.Errorf("isGitSilentExitCode1(%T: %v) = %v, want %v", tc.err, tc.err, got, tc.want)
			}
		})
	}
}

func TestRunGitCommandWithStream_EarlyStopReturnsNil(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	large := bytes.Repeat([]byte("line of stream data for early stop test\n"), 8000)
	_ = commitTestFile(t, dir, "large.txt", large, "large")

	readAny := false
	err := runGitCommandWithStream(context.Background(), dir, []string{"cat-file", "blob", "HEAD:large.txt"}, func(r io.Reader) error {
		var buf [64]byte
		n, rErr := r.Read(buf[:])
		if n == 0 && rErr != nil {
			return rErr
		}
		readAny = true
		return errStreamStop
	})
	if err != nil {
		t.Fatalf("expected nil on intentional errStreamStop before EOF, got %v", err)
	}
	if !readAny {
		t.Errorf("expected callback to read data before returning errStreamStop")
	}
}

func TestBuildGitDirEnv(t *testing.T) {
	strippedKeys := []string{
		"GIT_DIR",
		"GIT_WORK_TREE",
		"GIT_COMMON_DIR",
		"GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	}
	for _, k := range strippedKeys {
		t.Setenv(k, "/bogus/"+strings.ToLower(k))
	}
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LC_MESSAGES", "ja_JP.UTF-8")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_DIRSTAT_TEST_UNRELATED", "keep-me=value")

	env := buildGitEnv()
	counts := make(map[string]int, len(env))
	values := make(map[string]string, len(env))
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		counts[k]++
		values[k] = v
	}

	for _, k := range strippedKeys {
		if counts[k] != 0 {
			t.Errorf("expected %s to be stripped, got %q (count=%d)", k, values[k], counts[k])
		}
	}
	if counts["LC_ALL"] != 0 {
		t.Errorf("expected LC_ALL to be stripped, got %q", values["LC_ALL"])
	}

	wantPreserved := map[string]string{
		"GIT_OPTIONAL_LOCKS":         "0",
		"LC_MESSAGES":                "C",
		"GIT_TERMINAL_PROMPT":        "0",
		"GIT_DIRSTAT_TEST_UNRELATED": "keep-me=value",
	}
	for k, want := range wantPreserved {
		if counts[k] != 1 {
			t.Errorf("env key %q appeared %d times, want 1", k, counts[k])
		}
		if values[k] != want {
			t.Errorf("env[%q] = %q, want %q", k, values[k], want)
		}
	}
}

func TestBuildGitDirArgs(t *testing.T) {
	t.Parallel()
	gitDir := "/path/with spaces/repo/.git"
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "with subcommand args",
			args: []string{"merge-base", "abc123", "def456"},
			want: []string{
				"--no-pager",
				"-C", gitDir,
				"--git-dir=.",
				"--work-tree=.",
				"-c", "core.quotepath=false",
				"-c", "i18n.logOutputEncoding=UTF-8",
				"-c", "log.showSignature=false",
				"merge-base", "abc123", "def456",
			},
		},
		{
			name: "without subcommand args",
			args: nil,
			want: []string{
				"--no-pager",
				"-C", gitDir,
				"--git-dir=.",
				"--work-tree=.",
				"-c", "core.quotepath=false",
				"-c", "i18n.logOutputEncoding=UTF-8",
				"-c", "log.showSignature=false",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildGitDirArgs(gitDir, tc.args)
			if len(got) != len(tc.want) {
				t.Fatalf("len(buildGitDirArgs) = %d (%v), want %d (%v)", len(got), got, len(tc.want), tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("arg[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestRunGitCommandWithGitDir_ContextCanceledAndDeadline(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	_ = commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	gitDir := filepath.Join(dir, ".git")

	t.Run("runGitCommandWithGitDir canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := runGitCommandWithGitDir(ctx, gitDir, nil, "rev-parse", "--git-dir")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %T: %v", err, err)
		}
	})

	t.Run("runGitCommandWithGitDir deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		_, err := runGitCommandWithGitDir(ctx, gitDir, nil, "rev-parse", "--git-dir")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %T: %v", err, err)
		}
	})

	t.Run("runGitCommandWithGitDirStream canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		called := false
		err := runGitCommandWithGitDirStream(ctx, gitDir, []string{"cat-file", "blob", "HEAD:a.txt"}, func(io.Reader) error {
			called = true
			return nil
		})
		if called {
			t.Errorf("callback should not be invoked when context is already canceled")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %T: %v", err, err)
		}
	})

	t.Run("runGitCommandWithGitDirStream deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		called := false
		err := runGitCommandWithGitDirStream(ctx, gitDir, []string{"cat-file", "blob", "HEAD:a.txt"}, func(io.Reader) error {
			called = true
			return nil
		})
		if called {
			t.Errorf("callback should not be invoked when deadline is already exceeded")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %T: %v", err, err)
		}
	})
}

func TestRunGitCommandWithGitDir_MissingGitInPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	gitDir := filepath.Join(t.TempDir(), ".git")

	tests := []struct {
		name string
		run  func() error
	}{
		{
			name: "runGitCommandWithGitDir",
			run: func() error {
				_, err := runGitCommandWithGitDir(context.Background(), gitDir, nil, "rev-parse", "--git-dir")
				return err
			},
		},
		{
			name: "runGitCommandWithGitDirStream",
			run: func() error {
				return runGitCommandWithGitDirStream(context.Background(), gitDir, []string{"rev-parse", "--git-dir"}, func(io.Reader) error {
					return nil
				})
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			if err == nil {
				t.Fatalf("expected error when git is missing from PATH, got nil")
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
			}
			if !strings.Contains(err.Error(), "git executable not found in PATH") {
				t.Errorf("error %q does not mention missing git executable in PATH", err.Error())
			}
			if !errors.Is(err, exec.ErrNotFound) {
				t.Errorf("expected wrapped exec.ErrNotFound, got %T: %v", err, err)
			}
		})
	}
}

func TestRunGitCommandWithGitDirStream_EarlyStopAndCallbackError(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	large := bytes.Repeat([]byte("line of stream data for git-dir early stop\n"), 8000)
	_ = commitTestFile(t, dir, "large.txt", large, "large")
	gitDir := filepath.Join(dir, ".git")

	t.Run("errStreamStop returns nil", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		readAny := false
		err := runGitCommandWithGitDirStream(ctx, gitDir, []string{"cat-file", "blob", "HEAD:large.txt"}, func(r io.Reader) error {
			var buf [64]byte
			n, rErr := r.Read(buf[:])
			if n == 0 && rErr != nil {
				return rErr
			}
			readAny = true
			return errStreamStop
		})
		if err != nil {
			t.Fatalf("expected nil on intentional errStreamStop before EOF, got %v", err)
		}
		if !readAny {
			t.Errorf("expected callback to read data before returning errStreamStop")
		}
		if ctx.Err() != nil {
			t.Fatalf("parent context unexpectedly terminated: %v", ctx.Err())
		}
	})

	t.Run("callback error propagates", func(t *testing.T) {
		sentinel := errors.New("git-dir callback stop")
		err := runGitCommandWithGitDirStream(context.Background(), gitDir, []string{"cat-file", "blob", "HEAD:large.txt"}, func(r io.Reader) error {
			var buf [16]byte
			if _, rErr := io.ReadFull(r, buf[:]); rErr != nil {
				return rErr
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected sentinel %v, got %T: %v", sentinel, err, err)
		}
	})
}

func TestRunGitCommandWithGitDir_IgnoresBogusParentGitEnv(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	content := "isolated git-dir content\n"
	c1 := commitTestFile(t, dir, "a.txt", []byte(content), "init")
	gitDir := filepath.Join(dir, ".git")

	bogusBase := t.TempDir()
	for _, k := range []string{
		"GIT_DIR",
		"GIT_WORK_TREE",
		"GIT_COMMON_DIR",
		"GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	} {
		t.Setenv(k, filepath.Join(bogusBase, strings.ToLower(k)))
	}

	out, err := runGitCommandWithGitDir(context.Background(), gitDir, nil, "cat-file", "blob", "HEAD:a.txt")
	if err != nil {
		t.Fatalf("runGitCommandWithGitDir failed with bogus parent GIT_* env: %v", err)
	}
	if string(out) != content {
		t.Errorf("got %q, want %q", string(out), content)
	}

	stdinOut, err := runGitCommandWithGitDir(context.Background(), gitDir, strings.NewReader(c1+"\n"), "cat-file", "--batch-check")
	if err != nil {
		t.Fatalf("runGitCommandWithGitDir with stdin failed: %v", err)
	}
	if !strings.HasPrefix(string(stdinOut), c1+" commit ") {
		t.Errorf("unexpected batch-check output: %q", string(stdinOut))
	}

	var streamed bytes.Buffer
	err = runGitCommandWithGitDirStream(context.Background(), gitDir, []string{"cat-file", "blob", "HEAD:a.txt"}, func(r io.Reader) error {
		_, copyErr := io.Copy(&streamed, r)
		return copyErr
	})
	if err != nil {
		t.Fatalf("runGitCommandWithGitDirStream failed with bogus parent GIT_* env: %v", err)
	}
	if streamed.String() != content {
		t.Errorf("streamed = %q, want %q", streamed.String(), content)
	}
}

func TestBuildGitEnv_IsolatesRepoOverrideVarsAndLCAll(t *testing.T) {
	overrideKeys := []string{
		"GIT_DIR",
		"GIT_WORK_TREE",
		"GIT_COMMON_DIR",
		"GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	}
	for _, k := range overrideKeys {
		t.Setenv(k, "/bogus/"+strings.ToLower(k))
	}
	t.Setenv("LC_ALL", "ja_JP.UTF-8")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LC_MESSAGES", "ja_JP.UTF-8")
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "1")

	envMap := make(map[string]string)
	for _, entry := range buildGitEnv() {
		k, v, ok := strings.Cut(entry, "=")
		if ok {
			envMap[k] = v
		}
	}

	for _, k := range overrideKeys {
		if v, exists := envMap[k]; exists {
			t.Errorf("buildGitEnv must strip %s, got %q", k, v)
		}
	}
	if _, exists := envMap["LC_ALL"]; exists {
		t.Errorf("buildGitEnv must strip LC_ALL")
	}
	if envMap["LC_CTYPE"] != "ja_JP.UTF-8" {
		t.Errorf("LC_CTYPE = %q, want ja_JP.UTF-8", envMap["LC_CTYPE"])
	}
	if envMap["LC_MESSAGES"] != "C" {
		t.Errorf("LC_MESSAGES = %q, want C", envMap["LC_MESSAGES"])
	}
	if envMap["GIT_OPTIONAL_LOCKS"] != "0" {
		t.Errorf("GIT_OPTIONAL_LOCKS = %q, want 0", envMap["GIT_OPTIONAL_LOCKS"])
	}
	if envMap["GIT_TERMINAL_PROMPT"] != "0" {
		t.Errorf("GIT_TERMINAL_PROMPT = %q, want 0", envMap["GIT_TERMINAL_PROMPT"])
	}
}

func TestExtractGitSubcommandAndDiffConfigArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "simple", args: []string{"log", "-n", "1"}, want: "log"},
		{name: "with leading -c and -C", args: []string{"--no-pager", "-C", "/repo", "-c", "diff.algorithm=myers", "diff-tree", "-r"}, want: "diff-tree"},
		{name: "with --git-dir=", args: []string{"--git-dir=/tmp/repo.git", "-c", "core.quotepath=false", "rev-parse", "--git-dir"}, want: "rev-parse"},
		{name: "with space-separated global flags", args: []string{"--git-dir", "/tmp/repo.git", "--work-tree", "/tmp/wt", "status"}, want: "status"},
		{name: "only flags", args: []string{"--no-pager", "-c", "a=b"}, want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractGitSubcommand(tc.args); got != tc.want {
				t.Errorf("extractGitSubcommand(%v) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}

	gotDiffArgs := withGitDiffConfigArgs("diff", "--numstat")
	wantDiffArgs := []string{
		"-c", "diff.algorithm=myers",
		"-c", "diff.noprefix=false",
		"-c", "diff.mnemonicPrefix=false",
		"-c", "diff.relative=false",
		"-c", "diff.renames=false",
		"-c", "diff.interHunkContext=0",
		"diff", "--numstat",
	}
	if !reflect.DeepEqual(gotDiffArgs, wantDiffArgs) {
		t.Errorf("withGitDiffConfigArgs = %v, want %v", gotDiffArgs, wantDiffArgs)
	}
}

func TestObjectHashHelpers(t *testing.T) {
	t.Parallel()
	sha1 := "0123456789abcdef0123456789abcdef01234567"
	sha256 := strings.Repeat("a1b2c3d4", 8)
	zero40 := strings.Repeat("0", 40)
	zero64 := strings.Repeat("0", 64)

	valid := []string{sha1, strings.ToUpper(sha1), sha256, strings.ToUpper(sha256), zero40, zero64}
	for _, h := range valid {
		if !isValidObjectHash(h) {
			t.Errorf("isValidObjectHash(%q) = false, want true", h)
		}
	}

	invalid := []string{"", "12345", sha1[:39], sha1 + "0", strings.Repeat("g", 40), sha256[:63], sha256 + "0"}
	for _, h := range invalid {
		if isValidObjectHash(h) {
			t.Errorf("isValidObjectHash(%q) = true, want false", h)
		}
	}

	if !isZeroObjectHash("") || !isZeroObjectHash("  ") || !isZeroObjectHash(zero40) || !isZeroObjectHash(zero64) {
		t.Errorf("expected empty/zero40/zero64 to be zero hashes")
	}
	if isZeroObjectHash(sha1) || isZeroObjectHash(sha256) || isZeroObjectHash("000") {
		t.Errorf("expected non-zero/invalid hashes not to be zero hashes")
	}
}

func TestBinaryDetectionHelpers(t *testing.T) {
	t.Parallel()
	if isBinaryBytes(nil) || isBinaryBytes([]byte("")) || isBinaryBytes([]byte("plain utf-8 テスト\n")) {
		t.Errorf("expected text/empty inputs to be non-binary")
	}
	if !isBinaryBytes([]byte{'a', 0, 'b'}) {
		t.Errorf("expected NUL byte in first 8000 bytes to be binary")
	}

	// NUL byte at exact included boundary index binarySniffLen-1 must be binary.
	boundaryBin := append(bytes.Repeat([]byte("x"), binarySniffLen-1), 0)
	if !isBinaryBytes(boundaryBin) {
		t.Errorf("expected NUL at index %d to be detected as binary", binarySniffLen-1)
	}
	// NUL byte strictly beyond binarySniffLen must be ignored.
	longText := append(bytes.Repeat([]byte("x"), binarySniffLen), 0)
	if isBinaryBytes(longText) {
		t.Errorf("expected NUL after %d bytes not to be detected as binary", binarySniffLen)
	}

	if bin, err := isBinaryReader(nil); err != nil || bin {
		t.Errorf("isBinaryReader(nil) = (%v, %v), want (false, nil)", bin, err)
	}
	if bin, err := isBinaryReader(bytes.NewReader(longText)); err != nil || bin {
		t.Errorf("isBinaryReader(longText) = (%v, %v), want (false, nil)", bin, err)
	}
	if bin, err := isBinaryReader(bytes.NewReader([]byte{1, 2, 0, 3})); err != nil || !bin {
		t.Errorf("isBinaryReader(binary) = (%v, %v), want (true, nil)", bin, err)
	}

	dir := t.TempDir()
	binFile := filepath.Join(dir, "b.bin")
	if err := os.WriteFile(binFile, []byte{0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	if bin, err := isFileBinary(binFile); err != nil || !bin {
		t.Errorf("isFileBinary(binFile) = (%v, %v), want (true, nil)", bin, err)
	}
}

func TestParseGitRawNumstatZStream(t *testing.T) {
	t.Parallel()
	t.Run("empty stream", func(t *testing.T) {
		var got []model.FileDiff
		if err := parseGitRawNumstatZStream(bytes.NewReader(nil), func(d model.FileDiff) error {
			got = append(got, d)
			return nil
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("got %v, want empty", got)
		}
	})

	t.Run("A M D T binary special paths and leading newlines", func(t *testing.T) {
		var buf bytes.Buffer
		// Leading empty/newline boundary (like after `git log --format=... -z`).
		buf.WriteString("\x00\n")
		// Raw entries
		buf.WriteString(":000000 100644 0000000 aaaaaaa A\x00new file.txt\x00")
		buf.WriteString(":100644 100644 aaaaaaa bbbbbbb M\x00dir/tab\tname 日本語.txt\x00")
		buf.WriteString(":100644 000000 bbbbbbb 0000000 D\x00removed.txt\x00")
		buf.WriteString(":100644 120000 ccccccc ddddddd T\x00typechange.txt\x00")
		buf.WriteString(":100644 100644 eeeeeee fffffff M\x00assets/img.png\x00")
		// Numstat entries
		buf.WriteString("10\t0\tnew file.txt\x00")
		buf.WriteString("3\t2\tdir/tab\tname 日本語.txt\x00")
		buf.WriteString("0\t7\tremoved.txt\x00")
		buf.WriteString("1\t1\ttypechange.txt\x00")
		buf.WriteString("-\t-\tassets/img.png\x00")

		var got []model.FileDiff
		if err := parseGitRawNumstatZStream(&buf, func(d model.FileDiff) error {
			got = append(got, d)
			return nil
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := []model.FileDiff{
			{Path: "new file.txt", Added: 10, Deleted: 0, Status: model.FileStatusAdded},
			{Path: "dir/tab\tname 日本語.txt", Added: 3, Deleted: 2, Status: model.FileStatusModified},
			{Path: "removed.txt", Added: 0, Deleted: 7, Status: model.FileStatusDeleted},
			{Path: "typechange.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
			{Path: "assets/img.png", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("stops early on callback error", func(t *testing.T) {
		var buf bytes.Buffer
		buf.WriteString("1\t0\ta.txt\x002\t0\tb.txt\x00")
		calls := 0
		err := parseGitRawNumstatZStream(&buf, func(d model.FileDiff) error {
			calls++
			return errStreamStop
		})
		if !errors.Is(err, errStreamStop) {
			t.Fatalf("got err=%v, want errStreamStop", err)
		}
		if calls != 1 {
			t.Fatalf("callback called %d times, want 1", calls)
		}
	})

	t.Run("unterminated final token returns unexpected EOF", func(t *testing.T) {
		err := parseGitRawNumstatZStream(bytes.NewReader([]byte("1\t0\ta.txt")), func(d model.FileDiff) error {
			t.Fatalf("unexpected callback invocation on truncated stream: %+v", d)
			return nil
		})
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("got err=%v, want io.ErrUnexpectedEOF", err)
		}
	})

	t.Run("nil callback is a safe no-op", func(t *testing.T) {
		if err := parseGitRawNumstatZStream(bytes.NewReader([]byte("1\t0\ta.txt\x00")), nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("defensive rename and copy records", func(t *testing.T) {
		var buf bytes.Buffer
		buf.WriteString(":100644 100644 aaa bbb R100\x00old.txt\x00new.txt\x00")
		buf.WriteString(":100644 100644 aaa ccc C100\x00src.txt\x00copy.txt\x00")
		buf.WriteString("0\t0\t\x00old.txt\x00new.txt\x00")
		buf.WriteString("5\t0\t\x00src.txt\x00copy.txt\x00")
		var got []model.FileDiff
		if err := parseGitRawNumstatZStream(&buf, func(d model.FileDiff) error {
			got = append(got, d)
			return nil
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []model.FileDiff{
			{Path: "new.txt", Added: 0, Deleted: 0, Status: model.FileStatusModified},
			{Path: "copy.txt", Added: 5, Deleted: 0, Status: model.FileStatusAdded},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestIsFileBinary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	textFile := filepath.Join(dir, "text.txt")
	os.WriteFile(textFile, []byte("hello world\n"), 0644)

	binFile := filepath.Join(dir, "bin.dat")
	os.WriteFile(binFile, append([]byte("hello"), 0, 0, 0), 0644)

	emptyFile := filepath.Join(dir, "empty.txt")
	os.WriteFile(emptyFile, []byte(""), 0644)

	tests := []struct {
		name string
		path string
		want bool
	}{
		{"text", textFile, false},
		{"binary", binFile, true},
		{"empty", emptyFile, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := isFileBinary(tt.path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("isFileBinary() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGitTargetPathspec(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		pf       *filter.PathFilter
		wantSpec string
		wantOK   bool
	}{
		{name: "nil filter", pf: nil, wantSpec: "", wantOK: false},
		{name: "empty target", pf: filter.NewPathFilter("", nil), wantSpec: "", wantOK: false},
		{name: "dot target", pf: filter.NewPathFilter(".", nil), wantSpec: "", wantOK: false},
		{name: "simple dir without slash", pf: filter.NewPathFilter("src", nil), wantSpec: "src/", wantOK: true},
		{name: "nested dir with slash", pf: filter.NewPathFilter("src/api/", nil), wantSpec: "src/api/", wantOK: true},
		{name: "unicode spaces hash braces", pf: filter.NewPathFilter("a b/日本語/-dash/#hash/{a,b}", nil), wantSpec: "a b/日本語/-dash/#hash/{a,b}/", wantOK: true},
		{name: "bracket glob", pf: filter.NewPathFilter("dir[1]", nil), wantSpec: "", wantOK: false},
		{name: "closing bracket", pf: filter.NewPathFilter("a]b", nil), wantSpec: "", wantOK: false},
		{name: "star glob", pf: filter.NewPathFilter("a*b", nil), wantSpec: "", wantOK: false},
		{name: "question glob", pf: filter.NewPathFilter("q?mark", nil), wantSpec: "", wantOK: false},
		{name: "colon magic", pf: filter.NewPathFilter("col:on", nil), wantSpec: "", wantOK: false},
		{name: "backslash escape", pf: filter.NewPathFilter(`back\slash`, nil), wantSpec: "", wantOK: false},
		{name: "leading slash", pf: filter.NewPathFilter("/abs", nil), wantSpec: "", wantOK: false},
		{name: "leading dash", pf: filter.NewPathFilter("-dash", nil), wantSpec: "-dash/", wantOK: true},
		{name: "dot slash", pf: filter.NewPathFilter("./", nil), wantSpec: "./", wantOK: true},
		{name: "dot slash subdir", pf: filter.NewPathFilter("./src/", nil), wantSpec: "./src/", wantOK: true},
		{name: "dotdot prefix", pf: filter.NewPathFilter("../up", nil), wantSpec: "", wantOK: false},
		{name: "internal dotdot", pf: filter.NewPathFilter("a/../b", nil), wantSpec: "", wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotSpec, gotOK := gitTargetPathspec(tc.pf)
			if gotSpec != tc.wantSpec || gotOK != tc.wantOK {
				t.Errorf("gitTargetPathspec() = (%q, %v), want (%q, %v)", gotSpec, gotOK, tc.wantSpec, tc.wantOK)
			}
		})
	}
}

func envSliceToMapAndCounts(t *testing.T, env []string) (map[string]string, map[string]int) {
	t.Helper()
	vals := make(map[string]string, len(env))
	counts := make(map[string]int, len(env))
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		vals[k] = v
		counts[k]++
	}
	return vals, counts
}

func TestGitExecOptionsFromContext(t *testing.T) {
	t.Parallel()

	t.Run("nil context returns zero value", func(t *testing.T) {
		var nilCtx context.Context
		got := gitExecOptionsFromContext(nilCtx)
		if got.gitBin != "" || got.gitErr != nil || got.baseEnv != nil {
			t.Fatalf("gitExecOptionsFromContext(nil) = %+v, want zero value", got)
		}
	})

	t.Run("context without override returns zero value", func(t *testing.T) {
		got := gitExecOptionsFromContext(context.Background())
		if got.gitBin != "" || got.gitErr != nil || got.baseEnv != nil {
			t.Fatalf("gitExecOptionsFromContext(Background) = %+v, want zero value", got)
		}
	})

	t.Run("context with unrelated value returns zero value", func(t *testing.T) {
		type otherKey struct{}
		ctx := context.WithValue(context.Background(), otherKey{}, gitExecOverride{gitBin: "/wrong"})
		got := gitExecOptionsFromContext(ctx)
		if got.gitBin != "" || got.gitErr != nil || got.baseEnv != nil {
			t.Fatalf("gitExecOptionsFromContext(otherKey) = %+v, want zero value", got)
		}
	})

	t.Run("context with override returns stored override", func(t *testing.T) {
		wantErr := errors.New("boom")
		wantEnv := []string{"FOO=bar"}
		ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.gitBin = "/fake/git"
			ov.gitErr = wantErr
			ov.baseEnv = wantEnv
		})
		got := gitExecOptionsFromContext(ctx)
		if got.gitBin != "/fake/git" || !errors.Is(got.gitErr, wantErr) || !reflect.DeepEqual(got.baseEnv, wantEnv) {
			t.Fatalf("gitExecOptionsFromContext(override) = %+v, want gitBin=/fake/git gitErr=%v baseEnv=%v", got, wantErr, wantEnv)
		}
	})
}

func TestBuildGitEnvFromAndForContext(t *testing.T) {
	t.Parallel()
	strippedGitKeys := []string{
		"GIT_DIR",
		"GIT_WORK_TREE",
		"GIT_COMMON_DIR",
		"GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	}

	t.Run("buildGitEnvFrom", func(t *testing.T) {
		cases := []struct {
			name         string
			base         []string
			wantPresent  map[string]string
			wantAbsent   []string
			wantRaw      []string
			allowDupKeys []string
		}{
			{
				name: "strips LC_ALL and falls back to LC_CTYPE when missing",
				base: []string{
					"LC_ALL=ja_JP.UTF-8",
					"LC_MESSAGES=ja_JP.UTF-8",
					"GIT_OPTIONAL_LOCKS=1",
					"GIT_TERMINAL_PROMPT=1",
					"UNRELATED=keep=value",
				},
				wantPresent: map[string]string{
					"LC_CTYPE":            "ja_JP.UTF-8",
					"LC_MESSAGES":         "C",
					"GIT_OPTIONAL_LOCKS":  "0",
					"GIT_TERMINAL_PROMPT": "0",
					"UNRELATED":           "keep=value",
				},
				wantAbsent: []string{"LC_ALL"},
			},
			{
				name: "strips LC_ALL and falls back to LC_CTYPE when LC_CTYPE is empty",
				base: []string{
					"LC_ALL=fr_FR.UTF-8",
					"LC_CTYPE=",
				},
				wantPresent: map[string]string{
					"LC_CTYPE":            "fr_FR.UTF-8",
					"LC_MESSAGES":         "C",
					"GIT_OPTIONAL_LOCKS":  "0",
					"GIT_TERMINAL_PROMPT": "0",
				},
				wantAbsent: []string{"LC_ALL"},
				// Current buildGitEnvFrom retains the empty LC_CTYPE= entry and appends
				// LC_CTYPE=<LC_ALL> after it (last entry wins in os/exec dedupEnv).
				allowDupKeys: []string{"LC_CTYPE"},
			},
			{
				name: "strips LC_ALL and preserves non-empty LC_CTYPE",
				base: []string{
					"LC_ALL=ja_JP.UTF-8",
					"LC_CTYPE=en_US.UTF-8",
				},
				wantPresent: map[string]string{
					"LC_CTYPE":            "en_US.UTF-8",
					"LC_MESSAGES":         "C",
					"GIT_OPTIONAL_LOCKS":  "0",
					"GIT_TERMINAL_PROMPT": "0",
				},
				wantAbsent: []string{"LC_ALL"},
			},
			{
				name: "empty LC_ALL does not synthesize LC_CTYPE",
				base: []string{
					"LC_ALL=",
				},
				wantPresent: map[string]string{
					"LC_MESSAGES":         "C",
					"GIT_OPTIONAL_LOCKS":  "0",
					"GIT_TERMINAL_PROMPT": "0",
				},
				wantAbsent: []string{"LC_ALL", "LC_CTYPE"},
			},
			{
				name: "strips all six GIT repo override keys and deduplicates overrides",
				base: []string{
					"GIT_DIR=/bad/dir",
					"GIT_WORK_TREE=/bad/wt",
					"GIT_COMMON_DIR=/bad/common",
					"GIT_INDEX_FILE=/bad/index",
					"GIT_OBJECT_DIRECTORY=/bad/objects",
					"GIT_ALTERNATE_OBJECT_DIRECTORIES=/bad/alt",
					"GIT_DIR=/bad/dir2",
					"GIT_OPTIONAL_LOCKS=1",
					"GIT_OPTIONAL_LOCKS=true",
					"LC_MESSAGES=de_DE.UTF-8",
					"LC_MESSAGES=ja_JP.UTF-8",
					"GIT_TERMINAL_PROMPT=1",
					"NO_EQUALS_ENTRY",
					"KEEP=a=b=c",
				},
				wantPresent: map[string]string{
					"GIT_OPTIONAL_LOCKS":  "0",
					"LC_MESSAGES":         "C",
					"GIT_TERMINAL_PROMPT": "0",
					"KEEP":                "a=b=c",
				},
				wantAbsent: strippedGitKeys,
				wantRaw:    []string{"NO_EQUALS_ENTRY"},
			},
			{
				name: "nil base emits required overrides",
				base: nil,
				wantPresent: map[string]string{
					"GIT_OPTIONAL_LOCKS":  "0",
					"LC_MESSAGES":         "C",
					"GIT_TERMINAL_PROMPT": "0",
				},
				wantAbsent: strippedGitKeys,
			},
			{
				name: "empty base emits required overrides",
				base: []string{},
				wantPresent: map[string]string{
					"GIT_OPTIONAL_LOCKS":  "0",
					"LC_MESSAGES":         "C",
					"GIT_TERMINAL_PROMPT": "0",
				},
				wantAbsent: strippedGitKeys,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var baseCopy []string
				if tc.base != nil {
					baseCopy = make([]string, len(tc.base))
					copy(baseCopy, tc.base)
				}
				got := buildGitEnvFrom(tc.base)
				if !reflect.DeepEqual(tc.base, baseCopy) {
					t.Fatalf("buildGitEnvFrom mutated caller slice: got %v, want %v", tc.base, baseCopy)
				}
				vals, counts := envSliceToMapAndCounts(t, got)
				for _, k := range tc.wantAbsent {
					if counts[k] != 0 {
						t.Errorf("key %q present %d times (%q), want stripped", k, counts[k], vals[k])
					}
				}
				allowDup := make(map[string]bool, len(tc.allowDupKeys))
				for _, k := range tc.allowDupKeys {
					allowDup[k] = true
				}
				for k, want := range tc.wantPresent {
					if !allowDup[k] && counts[k] != 1 {
						t.Errorf("key %q appeared %d times, want 1", k, counts[k])
					}
					if vals[k] != want {
						t.Errorf("env[%q] = %q, want %q", k, vals[k], want)
					}
				}
				for _, raw := range tc.wantRaw {
					found := false
					for _, entry := range got {
						if entry == raw {
							found = true
							break
						}
					}
					if !found {
						t.Errorf("expected raw entry %q to be preserved in %v", raw, got)
					}
				}
			})
		}
	})

	t.Run("buildGitEnvForContext", func(t *testing.T) {
		wantDefaultVals, wantDefaultCounts := envSliceToMapAndCounts(t, buildGitEnv())

		for _, tc := range []struct {
			name string
			ctx  context.Context
		}{
			{name: "nil context falls back to process env", ctx: nil},
			{name: "background context falls back to process env", ctx: context.Background()},
			{name: "override with nil baseEnv falls back to process env", ctx: withMissingGit(context.Background())},
		} {
			t.Run(tc.name, func(t *testing.T) {
				gotVals, gotCounts := envSliceToMapAndCounts(t, buildGitEnvForContext(tc.ctx))
				if !reflect.DeepEqual(gotVals, wantDefaultVals) || !reflect.DeepEqual(gotCounts, wantDefaultCounts) {
					t.Errorf("buildGitEnvForContext differed from buildGitEnv")
				}
			})
		}

		t.Run("non-nil empty baseEnv does not inherit process env", func(t *testing.T) {
			ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
				ov.baseEnv = []string{}
			})
			for _, tc := range []struct {
				name string
				ctx  context.Context
			}{
				{name: "direct", ctx: ctx},
				{name: "derived via withFakeGitBin", ctx: withFakeGitBin(ctx, "/fake/git")},
				{name: "derived via withBogusParentGitEnv", ctx: withBogusParentGitEnv(t, ctx)},
			} {
				t.Run(tc.name, func(t *testing.T) {
					got := buildGitEnvForContext(tc.ctx)
					if len(got) != 3 {
						t.Fatalf("len(buildGitEnvForContext(empty)) = %d (%v), want 3", len(got), got)
					}
					vals, counts := envSliceToMapAndCounts(t, got)
					for k, want := range map[string]string{
						"GIT_OPTIONAL_LOCKS":  "0",
						"LC_MESSAGES":         "C",
						"GIT_TERMINAL_PROMPT": "0",
					} {
						if counts[k] != 1 || vals[k] != want {
							t.Errorf("env[%q] = (%q, count=%d), want (%q, 1)", k, vals[k], counts[k], want)
						}
					}
				})
			}
		})

		t.Run("custom baseEnv overrides process env and subsequent overrides clone slice", func(t *testing.T) {
			callerEnv := []string{
				"LC_ALL=ja_JP.UTF-8",
				"GIT_DIR=/custom/dir",
				"CUSTOM_KEY=original",
			}
			ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
				ov.baseEnv = callerEnv
			})
			// withGitExecOverride clones the existing ov.baseEnv before running mutate,
			// so a derived override is isolated from later mutations to callerEnv.
			callerEnv[2] = "CUSTOM_KEY=mutated"
			derived := withGitExecOverride(ctx, func(ov *gitExecOverride) {})
			callerEnv[2] = "CUSTOM_KEY=mutated-again"

			vals, counts := envSliceToMapAndCounts(t, buildGitEnvForContext(derived))
			if vals["CUSTOM_KEY"] != "mutated" {
				t.Errorf("derived CUSTOM_KEY = %q, want %q (clone on subsequent override)", vals["CUSTOM_KEY"], "mutated")
			}
			if counts["LC_ALL"] != 0 || vals["LC_CTYPE"] != "ja_JP.UTF-8" {
				t.Errorf("unexpected locale handling: LC_ALL count=%d LC_CTYPE=%q", counts["LC_ALL"], vals["LC_CTYPE"])
			}
			if counts["GIT_DIR"] != 0 {
				t.Errorf("expected GIT_DIR to be stripped, got %q", vals["GIT_DIR"])
			}
		})
	})

	t.Run("withBogusParentGitEnv isolation and cloning", func(t *testing.T) {
		beforeProcEnv := make(map[string]string, len(strippedGitKeys))
		beforeProcSet := make(map[string]bool, len(strippedGitKeys))
		for _, k := range strippedGitKeys {
			beforeProcEnv[k], beforeProcSet[k] = os.LookupEnv(k)
		}

		// Calling with nil context succeeds and populates all six GIT_* keys.
		var nilCtx context.Context
		bogusFromNil := withBogusParentGitEnv(t, nilCtx)
		nilOv := gitExecOptionsFromContext(bogusFromNil)
		nilVals, nilCounts := envSliceToMapAndCounts(t, nilOv.baseEnv)
		for _, k := range strippedGitKeys {
			if nilCounts[k] != 1 || nilVals[k] == "" {
				t.Errorf("withBogusParentGitEnv(nil): %s = (%q, count=%d), want single non-empty bogus path", k, nilVals[k], nilCounts[k])
			}
		}

		// Verify process environment was not mutated.
		for _, k := range strippedGitKeys {
			gotVal, gotSet := os.LookupEnv(k)
			if gotSet != beforeProcSet[k] || gotVal != beforeProcEnv[k] {
				t.Errorf("process env %s mutated: got (%q, %v), want (%q, %v)", k, gotVal, gotSet, beforeProcEnv[k], beforeProcSet[k])
			}
		}

		// Verify custom baseEnv slice is not mutated, existing GIT_* keys are replaced
		// without duplication, unrelated vars and LC_ALL fallback are preserved, and
		// existing gitBin/gitErr are preserved.
		callerSlice := []string{
			"GIT_DIR=/orig/dir",
			"GIT_WORK_TREE=/orig/wt",
			"GIT_DIR=/orig/dir-dup",
			"LC_ALL=ja_JP.UTF-8",
			"UNRELATED=keep-me=1",
		}
		snapshot := append([]string(nil), callerSlice...)
		sentinelErr := errors.New("sentinel")
		baseCtx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.gitBin = "/custom/git"
			ov.gitErr = sentinelErr
			ov.baseEnv = callerSlice
		})
		bogusCtx := withBogusParentGitEnv(t, baseCtx)

		if !reflect.DeepEqual(callerSlice, snapshot) {
			t.Fatalf("withBogusParentGitEnv mutated caller slice: got %v, want %v", callerSlice, snapshot)
		}

		bogusOv := gitExecOptionsFromContext(bogusCtx)
		if bogusOv.gitBin != "/custom/git" || !errors.Is(bogusOv.gitErr, sentinelErr) {
			t.Errorf("withBogusParentGitEnv lost gitBin/gitErr: got (%q, %v)", bogusOv.gitBin, bogusOv.gitErr)
		}
		rawVals, rawCounts := envSliceToMapAndCounts(t, bogusOv.baseEnv)
		for _, k := range strippedGitKeys {
			if rawCounts[k] != 1 || strings.HasPrefix(rawVals[k], "/orig/") {
				t.Errorf("bogusOv.baseEnv[%s] = (%q, count=%d), want single bogus path", k, rawVals[k], rawCounts[k])
			}
		}
		if rawVals["UNRELATED"] != "keep-me=1" || rawCounts["UNRELATED"] != 1 {
			t.Errorf("bogusOv.baseEnv[UNRELATED] = (%q, count=%d), want (keep-me=1, 1)", rawVals["UNRELATED"], rawCounts["UNRELATED"])
		}

		// Mutating callerSlice afterwards must not affect bogusCtx.
		callerSlice[4] = "UNRELATED=changed"
		filteredVals, filteredCounts := envSliceToMapAndCounts(t, buildGitEnvForContext(bogusCtx))
		for _, k := range strippedGitKeys {
			if filteredCounts[k] != 0 {
				t.Errorf("buildGitEnvForContext(bogusCtx) leaked %s=%q", k, filteredVals[k])
			}
		}
		if filteredCounts["LC_ALL"] != 0 || filteredVals["LC_CTYPE"] != "ja_JP.UTF-8" {
			t.Errorf("unexpected locale filtering: LC_ALL count=%d LC_CTYPE=%q", filteredCounts["LC_ALL"], filteredVals["LC_CTYPE"])
		}
		if filteredVals["UNRELATED"] != "keep-me=1" {
			t.Errorf("filtered UNRELATED = %q, want keep-me=1", filteredVals["UNRELATED"])
		}
		if filteredVals["GIT_OPTIONAL_LOCKS"] != "0" || filteredVals["LC_MESSAGES"] != "C" || filteredVals["GIT_TERMINAL_PROMPT"] != "0" {
			t.Errorf("unexpected isolation overrides: %+v", filteredVals)
		}
	})
}

func TestGitExecOverrideHelpers_PrecedenceAndIsolation(t *testing.T) {
	t.Parallel()

	t.Run("withFakeGitBin clears prior withMissingGit error and preserves baseEnv", func(t *testing.T) {
		baseEnv := []string{"CUSTOM_ENV=alpha"}
		ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.baseEnv = baseEnv
		})
		missingCtx := withMissingGit(ctx)
		fakeCtx := withFakeGitBin(missingCtx, "/fake/git")

		ov := gitExecOptionsFromContext(fakeCtx)
		if ov.gitBin != "/fake/git" || ov.gitErr != nil {
			t.Fatalf("got (gitBin=%q, gitErr=%v), want (/fake/git, nil)", ov.gitBin, ov.gitErr)
		}
		if !reflect.DeepEqual(ov.baseEnv, baseEnv) {
			t.Fatalf("baseEnv = %v, want %v", ov.baseEnv, baseEnv)
		}
		// Ensure prior context was not mutated.
		prevOv := gitExecOptionsFromContext(missingCtx)
		if prevOv.gitBin != "" || !errors.Is(prevOv.gitErr, exec.ErrNotFound) {
			t.Fatalf("missingCtx mutated: %+v", prevOv)
		}
	})

	t.Run("withMissingGit clears prior withFakeGitBin path and preserves baseEnv", func(t *testing.T) {
		baseEnv := []string{"CUSTOM_ENV=beta"}
		ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.baseEnv = baseEnv
		})
		fakeCtx := withFakeGitBin(ctx, "/fake/git")
		missingCtx := withMissingGit(fakeCtx)

		ov := gitExecOptionsFromContext(missingCtx)
		if ov.gitBin != "" || !errors.Is(ov.gitErr, exec.ErrNotFound) {
			t.Fatalf("got (gitBin=%q, gitErr=%v), want (\"\", exec.ErrNotFound)", ov.gitBin, ov.gitErr)
		}
		if !reflect.DeepEqual(ov.baseEnv, baseEnv) {
			t.Fatalf("baseEnv = %v, want %v", ov.baseEnv, baseEnv)
		}
		// Ensure prior context was not mutated.
		prevOv := gitExecOptionsFromContext(fakeCtx)
		if prevOv.gitBin != "/fake/git" || prevOv.gitErr != nil {
			t.Fatalf("fakeCtx mutated: %+v", prevOv)
		}
	})

	t.Run("withFakeGitScript clears prior withMissingGit error and delivers filtered baseEnv", func(t *testing.T) {
		baseCtx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.baseEnv = []string{
				"LC_ALL=ja_JP.UTF-8",
				"LC_MESSAGES=ja_JP.UTF-8",
				"GIT_OPTIONAL_LOCKS=1",
				"GIT_TERMINAL_PROMPT=1",
				"UNRELATED=keep=me",
			}
		})
		ctx := withFakeGitScript(t, withMissingGit(withBogusParentGitEnv(t, baseCtx)), `
for k in GIT_DIR GIT_WORK_TREE GIT_COMMON_DIR GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_OPTIONAL_LOCKS GIT_TERMINAL_PROMPT LC_ALL LC_CTYPE LC_MESSAGES UNRELATED; do
  eval "is_set=\${$k+SET}"
  eval "val=\${$k-}"
  if [ "$is_set" = "SET" ]; then
    printf '%s=%s\n' "$k" "$val"
  else
    printf '%s=<UNSET>\n' "$k"
  fi
done
`)
		out, err := runGitCommand(ctx, t.TempDir(), nil, "status")
		if err != nil {
			t.Fatalf("runGitCommand with fake script after withMissingGit failed: %v", err)
		}
		vals, _ := envSliceToMapAndCounts(t, strings.Split(strings.TrimSpace(string(out)), "\n"))
		want := map[string]string{
			"GIT_DIR":                          "<UNSET>",
			"GIT_WORK_TREE":                    "<UNSET>",
			"GIT_COMMON_DIR":                   "<UNSET>",
			"GIT_INDEX_FILE":                   "<UNSET>",
			"GIT_OBJECT_DIRECTORY":             "<UNSET>",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES": "<UNSET>",
			"GIT_OPTIONAL_LOCKS":               "0",
			"GIT_TERMINAL_PROMPT":              "0",
			"LC_ALL":                           "<UNSET>",
			"LC_CTYPE":                         "ja_JP.UTF-8",
			"LC_MESSAGES":                      "C",
			"UNRELATED":                        "keep=me",
		}
		if !reflect.DeepEqual(vals, want) {
			t.Fatalf("script env = %+v, want %+v", vals, want)
		}
	})

	t.Run("withMissingGit overrides prior withFakeGitScript without executing script", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "should-not-exist")
		scriptCtx := withFakeGitScript(t, context.Background(), fmt.Sprintf(": > %q\nexit 0", marker))
		ctx := withMissingGit(scriptCtx)

		_, err := runGitCommand(ctx, t.TempDir(), nil, "status")
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("got %T (%v), want ExitCodeError(1)", err, err)
		}
		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("error %v does not wrap exec.ErrNotFound", err)
		}
		if !strings.Contains(err.Error(), "git executable not found in PATH") {
			t.Errorf("error %q missing expected message", err.Error())
		}
		if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
			t.Errorf("fake git script unexpectedly ran (marker stat err=%v)", statErr)
		}
	})
}

func TestNewGitCommand_OverridesAndErrors(t *testing.T) {
	t.Parallel()
	fullArgs := []string{"--no-pager", "rev-parse", "--git-dir"}
	rawArgs := []string{"rev-parse", "--git-dir"}
	env := []string{"LC_MESSAGES=C", "GIT_OPTIONAL_LOCKS=0"}

	t.Run("gitErr exec.ErrNotFound returns wrapped ExitCodeError", func(t *testing.T) {
		ctx := withMissingGit(context.Background())
		cmd, err := newGitCommand(ctx, ctx, fullArgs, env, rawArgs)
		if cmd != nil {
			t.Fatalf("expected nil cmd, got %v", cmd)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("got %T (%v), want ExitCodeError(1)", err, err)
		}
		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("error %v does not wrap exec.ErrNotFound", err)
		}
		if !strings.Contains(err.Error(), "git executable not found in PATH") {
			t.Errorf("error %q missing %q", err.Error(), "git executable not found in PATH")
		}
	})

	t.Run("gitErr takes precedence over gitBin", func(t *testing.T) {
		ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.gitBin = "/custom/git"
			ov.gitErr = exec.ErrNotFound
		})
		cmd, err := newGitCommand(ctx, ctx, fullArgs, env, rawArgs)
		if cmd != nil || !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("got (%v, %v), want (nil, wrapped exec.ErrNotFound)", cmd, err)
		}
	})

	t.Run("canceled overrideCtx takes precedence over gitErr", func(t *testing.T) {
		overrideCtx, cancel := context.WithCancel(withMissingGit(context.Background()))
		cancel()

		cmd, err := newGitCommand(context.Background(), overrideCtx, fullArgs, env, rawArgs)
		if cmd != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("got (%v, %v), want (nil, context.Canceled)", cmd, err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) || errors.Is(err, exec.ErrNotFound) {
			t.Errorf("expected raw context.Canceled, got %T: %v", err, err)
		}
	})

	t.Run("non-ErrNotFound gitErr wraps gitCommandError", func(t *testing.T) {
		customErr := errors.New("permission denied")
		ctx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.gitErr = customErr
		})
		cmd, err := newGitCommand(ctx, ctx, fullArgs, env, rawArgs)
		if cmd != nil {
			t.Fatalf("expected nil cmd, got %v", cmd)
		}
		var cmdErr *gitCommandError
		if !errors.As(err, &cmdErr) {
			t.Fatalf("got %T (%v), want *gitCommandError", err, err)
		}
		if cmdErr.exitCode != -1 || !reflect.DeepEqual(cmdErr.args, rawArgs) || !errors.Is(cmdErr, customErr) {
			t.Errorf("unexpected gitCommandError: %+v", cmdErr)
		}
	})

	t.Run("empty gitBin defaults to git", func(t *testing.T) {
		cmd, err := newGitCommand(context.Background(), context.Background(), fullArgs, env, rawArgs)
		if err != nil {
			t.Fatalf("newGitCommand failed: %v", err)
		}
		if cmd.Args[0] != "git" {
			t.Errorf("cmd.Args[0] = %q, want %q", cmd.Args[0], "git")
		}
		if !reflect.DeepEqual(cmd.Args[1:], fullArgs) {
			t.Errorf("cmd.Args[1:] = %v, want %v", cmd.Args[1:], fullArgs)
		}
		if !reflect.DeepEqual(cmd.Env, env) {
			t.Errorf("cmd.Env = %v, want %v", cmd.Env, env)
		}
	})

	t.Run("custom gitBin overrides executable", func(t *testing.T) {
		fakeBin := filepath.Join(t.TempDir(), "custom-git")
		ctx := withFakeGitBin(context.Background(), fakeBin)
		cmd, err := newGitCommand(ctx, ctx, fullArgs, env, rawArgs)
		if err != nil {
			t.Fatalf("newGitCommand failed: %v", err)
		}
		if cmd.Path != fakeBin {
			t.Errorf("cmd.Path = %q, want %q", cmd.Path, fakeBin)
		}
		if !reflect.DeepEqual(cmd.Args[1:], fullArgs) {
			t.Errorf("cmd.Args[1:] = %v, want %v", cmd.Args[1:], fullArgs)
		}
		if !reflect.DeepEqual(cmd.Env, env) {
			t.Errorf("cmd.Env = %v, want %v", cmd.Env, env)
		}
	})
}

func TestRunGitCommandExec_MissingGitAndCancellationPrecedence(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	fullArgs := buildGitArgs(dir, []string{"rev-parse", "--git-dir"})
	rawArgs := []string{"rev-parse", "--git-dir"}
	env := buildGitEnv()

	runFns := []struct {
		name string
		run  func(ctx context.Context) error
	}{
		{
			name: "runGitCommandExec",
			run: func(ctx context.Context) error {
				_, err := runGitCommandExec(ctx, fullArgs, env, nil, rawArgs)
				return err
			},
		},
		{
			name: "runGitCommandWithStreamExec",
			run: func(ctx context.Context) error {
				called := false
				err := runGitCommandWithStreamExec(ctx, fullArgs, env, rawArgs, func(io.Reader) error {
					called = true
					return nil
				})
				if called {
					t.Errorf("stream callback should not be invoked")
				}
				return err
			},
		},
	}

	for _, fn := range runFns {
		t.Run(fn.name, func(t *testing.T) {
			t.Run("pre-canceled context takes precedence over withMissingGit", func(t *testing.T) {
				ctx, cancel := context.WithCancel(withMissingGit(context.Background()))
				cancel()

				err := fn.run(ctx)
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %T (%v), want context.Canceled", err, err)
				}
				var exitErr *model.ExitCodeError
				if errors.As(err, &exitErr) || errors.Is(err, exec.ErrNotFound) {
					t.Errorf("expected raw context.Canceled, not ExitCodeError/ErrNotFound: %v", err)
				}
			})

			t.Run("deadline exceeded context takes precedence over withMissingGit", func(t *testing.T) {
				ctx, cancel := context.WithDeadline(withMissingGit(context.Background()), time.Now().Add(-time.Second))
				defer cancel()

				err := fn.run(ctx)
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("got %T (%v), want context.DeadlineExceeded", err, err)
				}
				var exitErr *model.ExitCodeError
				if errors.As(err, &exitErr) || errors.Is(err, exec.ErrNotFound) {
					t.Errorf("expected raw context.DeadlineExceeded, not ExitCodeError/ErrNotFound: %v", err)
				}
			})

			t.Run("non-canceled context returns wrapped exec.ErrNotFound", func(t *testing.T) {
				err := fn.run(withMissingGit(context.Background()))
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 1 {
					t.Fatalf("got %T (%v), want ExitCodeError(1)", err, err)
				}
				if !errors.Is(err, exec.ErrNotFound) {
					t.Errorf("error %v does not wrap exec.ErrNotFound", err)
				}
				if !strings.Contains(err.Error(), "git executable not found in PATH") {
					t.Errorf("error %q missing %q", err.Error(), "git executable not found in PATH")
				}
			})
		})
	}
}

func TestRunGitCommandWithStreamExec_OverridePreservationAndCancel(t *testing.T) {
	t.Parallel()

	t.Run("preserves fake git override across streamCtx and cancels cleanly", func(t *testing.T) {
		readyFile := filepath.Join(t.TempDir(), "stream-ready")
		baseCtx := withFakeGitScript(t, context.Background(), fmt.Sprintf(`
: > %q
exec sleep 30
`, readyFile))
		ctx, cancel := context.WithCancel(baseCtx)
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- runGitCommandWithStreamExec(ctx, []string{"log"}, buildGitEnvForContext(ctx), []string{"log"}, func(r io.Reader) error {
				_, readErr := io.Copy(io.Discard, r)
				return readErr
			})
		}()

		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, statErr := os.Stat(readyFile); statErr == nil {
				break
			}
			if time.Now().After(deadline) {
				cancel()
				select {
				case <-errCh:
				case <-time.After(2 * time.Second):
				}
				t.Fatalf("timed out waiting for overridden fake git script to start")
			}
			time.Sleep(10 * time.Millisecond)
		}

		cancel()

		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got %T (%v), want context.Canceled", err, err)
			}
			var exitErr *model.ExitCodeError
			var cmdErr *gitCommandError
			if errors.As(err, &exitErr) || errors.As(err, &cmdErr) {
				t.Errorf("expected raw context.Canceled, got %T: %v", err, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for stream exec to exit after cancel")
		}
	})

	t.Run("early errStreamStop cancels fake git script and keeps parent context active", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(
			withFakeGitScript(t, context.Background(), `while printf 'chunk\n'; do :; done`),
			5*time.Second,
		)
		defer cancel()

		readAny := false
		err := runGitCommandWithStreamExec(ctx, []string{"log"}, buildGitEnvForContext(ctx), []string{"log"}, func(r io.Reader) error {
			var buf [16]byte
			n, readErr := r.Read(buf[:])
			if n == 0 && readErr != nil {
				return readErr
			}
			readAny = true
			return errStreamStop
		})
		if err != nil {
			t.Fatalf("expected nil on errStreamStop, got %v", err)
		}
		if !readAny {
			t.Errorf("expected callback to read from fake git stream")
		}
		if ctx.Err() != nil {
			t.Errorf("parent context unexpectedly canceled: %v", ctx.Err())
		}
	})

	t.Run("stream exec forwards overridden env to fake git script", func(t *testing.T) {
		baseCtx := withGitExecOverride(context.Background(), func(ov *gitExecOverride) {
			ov.baseEnv = []string{
				"STREAM_SENTINEL=present=ok",
			}
		})
		ctx := withFakeGitScript(t, baseCtx, `printf '%s|%s|%s\n' "$STREAM_SENTINEL" "$LC_MESSAGES" "$GIT_OPTIONAL_LOCKS"`)

		var got bytes.Buffer
		err := runGitCommandWithStream(ctx, t.TempDir(), []string{"status"}, func(r io.Reader) error {
			_, copyErr := io.Copy(&got, r)
			return copyErr
		})
		if err != nil {
			t.Fatalf("runGitCommandWithStream failed: %v", err)
		}
		if strings.TrimSpace(got.String()) != "present=ok|C|0" {
			t.Fatalf("got %q, want %q", strings.TrimSpace(got.String()), "present=ok|C|0")
		}
	})
}
