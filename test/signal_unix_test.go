//go:build unix

package test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestE2E_SignalCancellation(t *testing.T) {
	t.Parallel()

	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not available in PATH")
	}

	binPath := buildTestBinary(t)
	dir := setupTestRepo(t)
	commitFile(t, dir, "a.txt", "line1\n", "c1")
	commitFile(t, dir, "a.txt", "line1\nline2\n", "c2")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatalf("failed to modify tracked file: %v", err)
	}

	buildEnvWithFakeGit := func(t *testing.T, readyFile string) []string {
		t.Helper()
		fakeDir := t.TempDir()
		scriptPath := filepath.Join(fakeDir, "git")
		script := fmt.Sprintf(`#!/bin/sh
REAL_GIT=%q
for arg in "$@"; do
  case "$arg" in
    diff|diff-tree|log)
      : > %q
      exec sleep 30
      ;;
  esac
done
exec "$REAL_GIT" "$@"
`, realGit, readyFile)
		if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
			t.Fatalf("failed to write fake git script: %v", err)
		}

		base := os.Environ()
		env := make([]string, 0, len(base)+1)
		pathSet := false
		for _, kv := range base {
			if strings.HasPrefix(kv, "PATH=") {
				env = append(env, "PATH="+fakeDir+string(os.PathListSeparator)+strings.TrimPrefix(kv, "PATH="))
				pathSet = true
				continue
			}
			env = append(env, kv)
		}
		if !pathSet {
			env = append(env, "PATH="+fakeDir)
		}
		return env
	}

	cases := []struct {
		name string
		args []string
		sig  os.Signal
	}{
		{name: "root_SIGINT", args: []string{}, sig: os.Interrupt},
		{name: "root_SIGTERM", args: []string{}, sig: syscall.SIGTERM},
		{name: "root_diff_tree_SIGTERM", args: []string{"HEAD~1..HEAD"}, sig: syscall.SIGTERM},
		{name: "churn_SIGINT", args: []string{"churn"}, sig: os.Interrupt},
		{name: "churn_SIGTERM", args: []string{"churn"}, sig: syscall.SIGTERM},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			readyFile := filepath.Join(t.TempDir(), "git-ready")
			c := exec.Command(binPath, tc.args...)
			c.Dir = dir
			c.Env = buildEnvWithFakeGit(t, readyFile)
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			var stdout, stderr bytes.Buffer
			c.Stdout = &stdout
			c.Stderr = &stderr

			if err := c.Start(); err != nil {
				t.Fatalf("failed to start binary: %v", err)
			}

			waitCh := make(chan error, 1)
			go func() {
				waitCh <- c.Wait()
			}()

			killGroup := func() {
				if c.Process != nil {
					_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
				}
				select {
				case <-waitCh:
				case <-time.After(2 * time.Second):
				}
			}

			deadline := time.Now().Add(10 * time.Second)
			for {
				if _, statErr := os.Stat(readyFile); statErr == nil {
					break
				}
				if time.Now().After(deadline) {
					killGroup()
					t.Fatalf("timed out waiting for fake git script to start (stdout=%q, stderr=%q)", stdout.String(), stderr.String())
				}
				time.Sleep(10 * time.Millisecond)
			}

			if err := c.Process.Signal(tc.sig); err != nil {
				killGroup()
				t.Fatalf("failed to send signal %v: %v", tc.sig, err)
			}

			select {
			case err := <-waitCh:
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) {
					t.Fatalf("expected ExitError with code 130, got %v (stdout=%q, stderr=%q)", err, stdout.String(), stderr.String())
				}
				if exitErr.ExitCode() != 130 {
					t.Errorf("exit code = %d, want 130 (stdout=%q, stderr=%q)", exitErr.ExitCode(), stdout.String(), stderr.String())
				}
				if stdout.Len() != 0 {
					t.Errorf("expected empty stdout on signal cancellation, got %q", stdout.String())
				}
				if stderr.Len() != 0 {
					t.Errorf("expected empty stderr on signal cancellation, got %q", stderr.String())
				}
			case <-time.After(10 * time.Second):
				killGroup()
				t.Fatalf("process did not exit promptly after %v", tc.sig)
			}
		})
	}
}
