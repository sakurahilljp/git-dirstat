package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRun_ExitCodesAndCancellation(t *testing.T) {
	t.Run("version flag returns 0", func(t *testing.T) {
		var stderr bytes.Buffer
		origStdout := os.Stdout
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatalf("open devnull: %v", err)
		}
		os.Stdout = devNull
		code := run(context.Background(), []string{"--version"}, &stderr)
		os.Stdout = origStdout
		_ = devNull.Close()

		if code != 0 {
			t.Errorf("got exit code %d, want 0 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("expected empty stderr, got %q", stderr.String())
		}
	})

	t.Run("unknown flag returns 2", func(t *testing.T) {
		var stderr bytes.Buffer
		code := run(context.Background(), []string{"--no-such-flag"}, &stderr)
		if code != 2 {
			t.Errorf("got exit code %d, want 2 (stderr=%q)", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "unknown flag") {
			t.Errorf("expected unknown flag message in stderr, got %q", stderr.String())
		}
	})

	t.Run("bad flag syntax returns 2", func(t *testing.T) {
		var stderr bytes.Buffer
		code := run(context.Background(), []string{"---bad"}, &stderr)
		if code != 2 {
			t.Errorf("got exit code %d, want 2 (stderr=%q)", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "bad flag syntax") {
			t.Errorf("expected bad flag syntax message in stderr, got %q", stderr.String())
		}
	})

	t.Run("invalid input ExitCodeError returns 2", func(t *testing.T) {
		var stderr bytes.Buffer
		code := run(context.Background(), []string{"--depth", "0"}, &stderr)
		if code != 2 {
			t.Errorf("got exit code %d, want 2 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() == 0 {
			t.Errorf("expected error message in stderr")
		}
	})

	t.Run("non-git runtime error returns 1", func(t *testing.T) {
		t.Chdir(t.TempDir())
		var stderr bytes.Buffer
		code := run(context.Background(), []string{}, &stderr)
		if code != 1 {
			t.Errorf("got exit code %d, want 1 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() == 0 {
			t.Errorf("expected error message in stderr")
		}
	})

	t.Run("pre-canceled context returns 130 with empty stderr", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var stderr bytes.Buffer
		code := run(ctx, []string{}, &stderr)
		if code != 130 {
			t.Errorf("got exit code %d, want 130 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("expected empty stderr on cancellation, got %q", stderr.String())
		}
	})

	t.Run("pre-canceled context on churn returns 130 with empty stderr", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var stderr bytes.Buffer
		code := run(ctx, []string{"churn"}, &stderr)
		if code != 130 {
			t.Errorf("got exit code %d, want 130 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("expected empty stderr on cancellation, got %q", stderr.String())
		}
	})

	t.Run("deadline exceeded context returns 130 with empty stderr", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		var stderr bytes.Buffer
		code := run(ctx, []string{}, &stderr)
		if code != 130 {
			t.Errorf("got exit code %d, want 130 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("expected empty stderr on deadline exceeded, got %q", stderr.String())
		}
	})

	t.Run("nil context succeeds on version flag", func(t *testing.T) {
		var stderr bytes.Buffer
		origStdout := os.Stdout
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatalf("open devnull: %v", err)
		}
		os.Stdout = devNull
		//nolint:staticcheck // intentionally verifying nil ctx normalization
		code := run(nil, []string{"--version"}, &stderr)
		os.Stdout = origStdout
		_ = devNull.Close()

		if code != 0 {
			t.Errorf("got exit code %d, want 0 (stderr=%q)", code, stderr.String())
		}
	})

	t.Run("canceled context does not mask unrelated input error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var stderr bytes.Buffer
		code := run(ctx, []string{"--depth", "0"}, &stderr)
		if code != 2 {
			t.Errorf("got exit code %d, want 2 (stderr=%q)", code, stderr.String())
		}
		if stderr.Len() == 0 {
			t.Errorf("expected error message in stderr for input validation error")
		}
	})
}

func TestRun_FlagParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "root unknown flag", args: []string{"--no-such-flag"}, wantErr: "unknown flag"},
		{name: "root unknown shorthand flag", args: []string{"-Z"}, wantErr: "unknown shorthand flag"},
		{name: "root flag needs an argument long", args: []string{"--depth"}, wantErr: "flag needs an argument"},
		{name: "root flag needs an argument short", args: []string{"-d"}, wantErr: "flag needs an argument"},
		{name: "root invalid argument", args: []string{"--depth", "abc"}, wantErr: "invalid argument"},
		{name: "root bad flag syntax", args: []string{"---bad"}, wantErr: "bad flag syntax"},
		{name: "churn unknown flag", args: []string{"churn", "--no-such-flag"}, wantErr: "unknown flag"},
		{name: "churn unknown shorthand flag", args: []string{"churn", "-Z"}, wantErr: "unknown shorthand flag"},
		{name: "churn flag needs an argument long", args: []string{"churn", "--depth"}, wantErr: "flag needs an argument"},
		{name: "churn flag needs an argument short", args: []string{"churn", "-d"}, wantErr: "flag needs an argument"},
		{name: "churn invalid argument", args: []string{"churn", "--depth", "abc"}, wantErr: "invalid argument"},
		{name: "churn bad flag syntax", args: []string{"churn", "---bad"}, wantErr: "bad flag syntax"},
		{name: "hotspot unknown flag", args: []string{"hotspot", "--no-such-flag"}, wantErr: "unknown flag"},
		{name: "tui unknown flag", args: []string{"tui", "--no-such-flag"}, wantErr: "unknown flag"},
		{name: "tui undefined format flag", args: []string{"tui", "--format", "json"}, wantErr: "unknown flag"},
		{name: "tui unknown shorthand flag", args: []string{"tui", "-Z"}, wantErr: "unknown shorthand flag"},
		{name: "tui flag needs an argument long", args: []string{"tui", "--depth"}, wantErr: "flag needs an argument"},
		{name: "tui flag needs an argument short", args: []string{"tui", "-d"}, wantErr: "flag needs an argument"},
		{name: "tui invalid argument", args: []string{"tui", "--depth", "abc"}, wantErr: "invalid argument"},
		{name: "tui bad flag syntax", args: []string{"tui", "---bad"}, wantErr: "bad flag syntax"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(context.Background(), tc.args, &stderr)
			if code != 2 {
				t.Errorf("run(%v) got exit code %d, want 2 (stderr=%q)", tc.args, code, stderr.String())
			}
			if stderr.Len() == 0 {
				t.Fatalf("run(%v) expected non-empty stderr", tc.args)
			}
			if !strings.Contains(stderr.String(), tc.wantErr) {
				t.Errorf("run(%v) stderr = %q, want substring %q", tc.args, stderr.String(), tc.wantErr)
			}
		})
	}

	t.Run("canceled context does not mask flag parse error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var stderr bytes.Buffer
		code := run(ctx, []string{"--no-such-flag"}, &stderr)
		if code != 2 {
			t.Errorf("got exit code %d, want 2 (stderr=%q)", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "unknown flag") {
			t.Errorf("stderr = %q, want substring %q", stderr.String(), "unknown flag")
		}
	})
}

func runIsolatedGitForMainTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available in PATH")
	}
	fullArgs := []string{"--no-pager", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}
	if dir != "" {
		fullArgs = append(fullArgs, "-C", dir)
	}
	fullArgs = append(fullArgs, args...)
	c := exec.Command("git", fullArgs...)
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "LC_ALL=") {
			continue
		}
		env = append(env, kv)
	}
	c.Env = append(env,
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"LC_MESSAGES=C",
	)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

// TestRun_RuntimeErrorWithFlagErrorPhrases verifies that runtime errors whose messages
// happen to contain removed pflag match phrases still return exit code 1.
// Note: run() has no command-injection seam, and pkg/gitutil wraps non-context errors in
// *model.ExitCodeError{Code: 1}, so this exercises the observable CLI contract via a real
// revision resolution failure rather than an unwrapped error.
func TestRun_RuntimeErrorWithFlagErrorPhrases(t *testing.T) {
	repoDir := t.TempDir()
	runIsolatedGitForMainTest(t, "", "init", "-q", repoDir)
	runIsolatedGitForMainTest(t, repoDir, "symbolic-ref", "HEAD", "refs/heads/main")
	if err := os.WriteFile(filepath.Join(repoDir, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write a.txt: %v", err)
	}
	runIsolatedGitForMainTest(t, repoDir, "add", "a.txt")
	runIsolatedGitForMainTest(t, repoDir, "commit", "-q", "-m", "init")

	t.Chdir(repoDir)

	for _, phrase := range []string{
		"unknown flag",
		"unknown shorthand flag",
		"flag needs an argument",
		"invalid argument",
		"bad flag syntax",
	} {
		t.Run(phrase, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(context.Background(), []string{phrase}, &stderr)
			if code != 1 {
				t.Errorf("run(%q) got exit code %d, want 1 (stderr=%q)", phrase, code, stderr.String())
			}
			if !strings.Contains(stderr.String(), phrase) {
				t.Errorf("run(%q) stderr = %q, want substring %q", phrase, stderr.String(), phrase)
			}
		})
	}
}
