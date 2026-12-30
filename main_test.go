package main

import (
	"bytes"
	"context"
	"os"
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
