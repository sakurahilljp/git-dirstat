package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

func TestResolveVersion(t *testing.T) {
	tests := []struct {
		name string
		base string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "ldflags version takes precedence over build info",
			base: "v0.6.1",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.0"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890"},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: "v0.6.1",
		},
		{
			name: "ldflags dirty version takes precedence",
			base: "v0.6.0-dirty",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
			},
			want: "v0.6.0-dirty",
		},
		{
			name: "ldflags version used when build info is nil",
			base: "v0.6.1",
			info: nil,
			want: "v0.6.1",
		},
		{
			name: "whitespace-only base falls through to build info",
			base: "   ",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.1"},
			},
			want: "v0.6.1",
		},
		{
			name: "whitespace-padded default base falls through to build info",
			base: " v0.0.0 ",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.1"},
			},
			want: "v0.6.1",
		},
		{
			name: "trimmed ldflags base returned",
			base: "  v0.6.2  ",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.1"},
			},
			want: "v0.6.2",
		},
		{
			name: "module version used when base is default",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.1"},
			},
			want: "v0.6.1",
		},
		{
			name: "module version trimmed",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "  v0.6.1  "},
			},
			want: "v0.6.1",
		},
		{
			name: "module version used when base is empty",
			base: "",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.1"},
			},
			want: "v0.6.1",
		},
		{
			name: "pseudo-version preserved",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.6.1-0.20261224100000-abcdef123456"},
			},
			want: "v0.6.1-0.20261224100000-abcdef123456",
		},
		{
			name: "devel with whitespace falls through to vcs revision",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "  (devel)  "},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "whitespace-only module version falls through to vcs revision",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "   "},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "devel without vcs revision falls back to default",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "GOARCH", Value: "arm64"},
				},
			},
			want: defaultVersion,
		},
		{
			name: "vcs revision used for clean local build",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
					{Key: "vcs.modified", Value: "false"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "vcs revision without modified flag",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "vcs revision marked dirty when modified is true",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: "v0.0.0+608ca48-dirty",
		},
		{
			name: "vcs modified before vcs revision marks dirty",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.modified", Value: "true"},
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
				},
			},
			want: "v0.0.0+608ca48-dirty",
		},
		{
			name: "vcs modified uppercase TRUE not treated as dirty",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
					{Key: "vcs.modified", Value: "TRUE"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "vcs modified 1 not treated as dirty",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
					{Key: "vcs.modified", Value: "1"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "vcs modified with whitespace not treated as dirty",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca481234567890abcdef"},
					{Key: "vcs.modified", Value: " true "},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "duplicate vcs keys use last value",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "1111111abcdef"},
					{Key: "vcs.modified", Value: "true"},
					{Key: "vcs.revision", Value: "2222222abcdef"},
					{Key: "vcs.modified", Value: "false"},
				},
			},
			want: "v0.0.0+2222222",
		},
		{
			name: "vcs revision exact length 7 kept intact",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca48"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "vcs revision length 8 truncated to 7",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "608ca48f"},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "vcs revision trimmed before truncation",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "  608ca481234567890  "},
				},
			},
			want: "v0.0.0+608ca48",
		},
		{
			name: "short vcs revision kept as-is",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abc12"},
				},
			},
			want: "v0.0.0+abc12",
		},
		{
			name: "empty vcs revision falls back to default",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: ""},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: defaultVersion,
		},
		{
			name: "whitespace vcs revision falls back to default",
			base: defaultVersion,
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "   "},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: defaultVersion,
		},
		{
			name: "nil build info falls back to default",
			base: defaultVersion,
			info: nil,
			want: defaultVersion,
		},
		{
			name: "empty base and nil build info fall back to default",
			base: "",
			info: nil,
			want: defaultVersion,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveVersion(tc.base, tc.info)
			if got != tc.want {
				t.Errorf("resolveVersion(%q, %+v) = %q, want %q", tc.base, tc.info, got, tc.want)
			}
		})
	}
}

func TestRootCommand_VersionAndHelp(t *testing.T) {
	expectedVersion := resolveVersion(Version, currentBuildInfo())
	expectedOutput := "git-dirstat version " + expectedVersion + "\n"

	// 1. Version flag
	root := NewRootCommand()
	if root.Version != expectedVersion {
		t.Errorf("root.Version = %q, want %q", root.Version, expectedVersion)
	}
	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetArgs([]string{"--version"})

	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outBuf.String() != expectedOutput {
		t.Errorf("expected version output %q, got: %q", expectedOutput, outBuf.String())
	}

	// 2. Short version flag -v
	outBuf.Reset()
	root = NewRootCommand()
	root.SetOut(&outBuf)
	root.SetArgs([]string{"-v"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if outBuf.String() != expectedOutput {
		t.Errorf("expected version output %q, got: %q", expectedOutput, outBuf.String())
	}

	// 3. Help flag
	outBuf.Reset()
	root = NewRootCommand()
	root.SetOut(&outBuf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(outBuf.String(), "git-dirstat") || !strings.Contains(outBuf.String(), "Usage:") {
		t.Errorf("expected usage in help output: %s", outBuf.String())
	}
}

func TestRootCommand_VersionOverride(t *testing.T) {
	orig := Version
	t.Cleanup(func() {
		Version = orig
	})

	t.Run("explicit version overrides build info", func(t *testing.T) {
		Version = "v1.2.3-test"
		root := NewRootCommand()
		if root.Version != "v1.2.3-test" {
			t.Errorf("root.Version = %q, want %q", root.Version, "v1.2.3-test")
		}
		var outBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetArgs([]string{"--version"})
		if err := root.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "git-dirstat version v1.2.3-test\n"
		if outBuf.String() != want {
			t.Errorf("got %q, want %q", outBuf.String(), want)
		}
	})

	t.Run("empty version falls back to build info", func(t *testing.T) {
		Version = ""
		wantVersion := resolveVersion("", currentBuildInfo())
		root := NewRootCommand()
		if root.Version != wantVersion {
			t.Errorf("root.Version = %q, want %q", root.Version, wantVersion)
		}
		var outBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetArgs([]string{"--version"})
		if err := root.Execute(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "git-dirstat version " + wantVersion + "\n"
		if outBuf.String() != want {
			t.Errorf("got %q, want %q", outBuf.String(), want)
		}
	})
}

func TestRootCommand_NonGitDir(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "root-test-nongit-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	origDir, _ := os.Getwd()
	_ = os.Chdir(tempDir)
	defer func() { _ = os.Chdir(origDir) }()

	root := NewRootCommand()
	root.SetArgs([]string{})
	err = root.Execute()
	if err == nil {
		t.Fatalf("expected error running in non-git directory")
	}
}

func TestRootCommand_CanceledContext(t *testing.T) {
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var outBuf bytes.Buffer
		root := NewRootCommand()
		root.SetOut(&outBuf)
		root.SetArgs([]string{})
		err := root.ExecuteContext(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
		}
		if outBuf.Len() != 0 {
			t.Errorf("expected empty stdout, got %q", outBuf.String())
		}
	})

	t.Run("deadline exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		var outBuf bytes.Buffer
		root := NewRootCommand()
		root.SetOut(&outBuf)
		root.SetArgs([]string{})
		err := root.ExecuteContext(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
		}
		if outBuf.Len() != 0 {
			t.Errorf("expected empty stdout, got %q", outBuf.String())
		}
	})
}

func TestRootCommand_IgnoreAllSpaceFlag(t *testing.T) {
	root := NewRootCommand()
	flag := root.Flags().Lookup("ignore-all-space")
	if flag == nil {
		t.Fatal("root command missing --ignore-all-space flag")
	}
	if flag.DefValue != "false" {
		t.Errorf("default value = %q, want %q", flag.DefValue, "false")
	}
	if sh := root.Flags().ShorthandLookup("w"); sh == nil || sh.Name != "ignore-all-space" {
		t.Fatalf("shorthand -w = %+v, want ignore-all-space", sh)
	}

	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("root --help failed: %v", err)
	}
	if !strings.Contains(outBuf.String(), "-w, --ignore-all-space") {
		t.Errorf("root help missing '-w, --ignore-all-space':\n%s", outBuf.String())
	}
}

func TestRootCommand_ThresholdFlags(t *testing.T) {
	root := NewRootCommand()
	for _, name := range []string{"min-percent", "min-lines"} {
		flag := root.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("root command missing --%s flag", name)
		}
		if flag.DefValue != "0" {
			t.Errorf("--%s default value = %q, want %q", name, flag.DefValue, "0")
		}
	}

	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("root --help failed: %v", err)
	}
	if !strings.Contains(outBuf.String(), "--min-percent") || !strings.Contains(outBuf.String(), "--min-lines") {
		t.Errorf("root help missing threshold flags:\n%s", outBuf.String())
	}

	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "min-percent negative", args: []string{"--min-percent", "-0.1"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent above 100", args: []string{"--min-percent", "100.1"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent NaN", args: []string{"--min-percent", "NaN"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent +Inf", args: []string{"--min-percent", "+Inf"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-percent -Inf", args: []string{"--min-percent", "-Inf"}, wantErr: "--min-percent must be between 0 and 100"},
		{name: "min-lines negative", args: []string{"--min-lines", "-1"}, wantErr: "--min-lines must be greater than or equal to 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewRootCommand()
			c.SetOut(&bytes.Buffer{})
			c.SetErr(&bytes.Buffer{})
			c.SetArgs(tc.args)
			err := c.Execute()
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Fatalf("args %v: expected ExitCodeError(2), got %v", tc.args, err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("args %v: error %q missing %q", tc.args, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestRootCommand_InteractiveValidationAndDelegation(t *testing.T) {
	excludeFile := filepath.Join(t.TempDir(), "exclude.txt")
	if err := os.WriteFile(excludeFile, []byte("vendor/\n"), 0o644); err != nil {
		t.Fatalf("failed to write exclude file: %v", err)
	}

	t.Run("invalid_depth_rejected_by_root_ParseAndValidate", func(t *testing.T) {
		setNonTTYStdin(t)

		c := NewRootCommand()
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"-i", "--depth", "0"})
		err := c.Execute()
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "depth must be greater than or equal to 1") {
			t.Errorf("error %q missing depth validation message", err.Error())
		}
	})

	t.Run("missing_exclude_from_rejected_by_root_ParseAndValidate", func(t *testing.T) {
		setNonTTYStdin(t)

		c := NewRootCommand()
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"-i", "--exclude-from", filepath.Join(t.TempDir(), "missing.txt")})
		err := c.Execute()
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "failed to read exclude file") {
			t.Errorf("error %q missing exclude file error message", err.Error())
		}
	})

	t.Run("valid_flags_with_exclude_from_reach_non_TTY_guard", func(t *testing.T) {
		setNonTTYStdin(t)

		c := NewRootCommand()
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"-i", "--exclude-from", excludeFile})
		err := c.Execute()
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "non-terminal environment") {
			t.Errorf("error %q missing non-terminal message", err.Error())
		}
	})

	t.Run("valid_flags_with_canceled_context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		c := NewRootCommand()
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"-i", "--exclude-from", excludeFile})
		err := c.ExecuteContext(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, got ExitCodeError: %v", err)
		}
	})

	t.Run("valid_flags_with_deadline_exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		c := NewRootCommand()
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"-i", "--exclude-from", excludeFile})
		err := c.ExecuteContext(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, got ExitCodeError: %v", err)
		}
	})
}

func runIsolatedGitForCmdTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available in PATH")
	}
	fullArgs := []string{"--no-pager", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}
	if dir != "" {
		fullArgs = append(fullArgs, "-C", dir)
	}
	fullArgs = append(fullArgs, args...)
	cmd := exec.Command("git", fullArgs...)
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "LC_ALL=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env,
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
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

func TestBareRepo_SkipsDefaultIgnoreFile(t *testing.T) {
	srcDir := t.TempDir()
	runIsolatedGitForCmdTest(t, "", "init", "-q", srcDir)
	runIsolatedGitForCmdTest(t, srcDir, "symbolic-ref", "HEAD", "refs/heads/main")
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("line1\n"), 0o644); err != nil {
		t.Fatalf("write a.txt: %v", err)
	}
	runIsolatedGitForCmdTest(t, srcDir, "add", "a.txt")
	runIsolatedGitForCmdTest(t, srcDir, "commit", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatalf("update a.txt: %v", err)
	}
	runIsolatedGitForCmdTest(t, srcDir, "add", "a.txt")
	runIsolatedGitForCmdTest(t, srcDir, "commit", "-q", "-m", "second")

	bareDir := filepath.Join(t.TempDir(), "repo.git")
	runIsolatedGitForCmdTest(t, "", "clone", "-q", "--bare", srcDir, bareDir)

	bareIgnore := filepath.Join(bareDir, DefaultIgnoreFileName)
	if err := os.Mkdir(bareIgnore, 0o000); err != nil {
		t.Fatalf("mkdir bare ignore dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(bareIgnore, 0o755)
	})

	// Sanity check: on a repo with a worktree, an unreadable directory .git-dirstat-ignore
	// fails with Exit Code 2.
	wtIgnore := filepath.Join(srcDir, DefaultIgnoreFileName)
	if err := os.Mkdir(wtIgnore, 0o000); err != nil {
		t.Fatalf("mkdir worktree ignore dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(wtIgnore, 0o755)
	})
	t.Chdir(srcDir)
	wtCmd := NewRootCommand()
	wtCmd.SetOut(&bytes.Buffer{})
	wtCmd.SetErr(&bytes.Buffer{})
	wtCmd.SetArgs([]string{"HEAD~1..HEAD"})
	wtErr := wtCmd.Execute()
	var wtExitErr *model.ExitCodeError
	if !errors.As(wtErr, &wtExitErr) || wtExitErr.Code != 2 {
		t.Fatalf("worktree repo with unreadable %s: got %v, want ExitCodeError(2)", DefaultIgnoreFileName, wtErr)
	}

	// Switch into the bare repo where HasWorkTree is false.
	t.Chdir(bareDir)

	t.Run("root commit comparison succeeds", func(t *testing.T) {
		var outBuf bytes.Buffer
		c := NewRootCommand()
		c.SetOut(&outBuf)
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"HEAD~1..HEAD", "--no-color"})
		if err := c.Execute(); err != nil {
			t.Fatalf("root HEAD~1..HEAD on bare repo failed: %v", err)
		}
		if !strings.Contains(outBuf.String(), "(root files)") {
			t.Errorf("expected diff output on stdout, got %q", outBuf.String())
		}
	})

	t.Run("root default working tree fails with exit code 1 not 2", func(t *testing.T) {
		c := NewRootCommand()
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{})
		err := c.Execute()
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("root working tree on bare repo: got %v, want ExitCodeError(1)", err)
		}
	})

	t.Run("churn succeeds on bare repo", func(t *testing.T) {
		var outBuf bytes.Buffer
		c := NewRootCommand()
		c.SetOut(&outBuf)
		c.SetErr(&bytes.Buffer{})
		c.SetArgs([]string{"churn", "--no-color"})
		if err := c.Execute(); err != nil {
			t.Fatalf("churn on bare repo failed: %v", err)
		}
		if !strings.Contains(outBuf.String(), "TOTAL") {
			t.Errorf("expected churn table output on stdout, got %q", outBuf.String())
		}
	})

	t.Run("tui loader skips default ignore file and fails with exit code 1 not 2", func(t *testing.T) {
		c := NewTUICommand()
		cfg := &model.Config{
			CommitOpts:  model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			TargetPath:  ".",
			Depth:       1,
			Sort:        model.SortAdded,
			Format:      model.FormatTable,
			Interactive: true,
		}
		err := runInteractiveTUIWithContext(context.Background(), c, cfg)
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("runInteractiveTUIWithContext on bare repo: got %v, want ExitCodeError(1)", err)
		}
	})
}

func assertFlagExitCodeError(t *testing.T, err error, wantSubstr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ExitCodeError(2) containing %q, got nil", wantSubstr)
	}
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected *model.ExitCodeError, got %T (%v)", err, err)
	}
	if exitErr.Code != 2 {
		t.Errorf("ExitCodeError.Code = %d, want 2 (err=%v)", exitErr.Code, err)
	}
	unwrapped := exitErr.Unwrap()
	if unwrapped == nil {
		t.Fatalf("expected non-nil Unwrap() on ExitCodeError: %v", err)
	}
	var nested *model.ExitCodeError
	if errors.As(unwrapped, &nested) {
		t.Errorf("flag error was unexpectedly double-wrapped in ExitCodeError: %v", err)
	}
	if exitErr.Error() != unwrapped.Error() {
		t.Errorf("ExitCodeError.Error() = %q, want unwrapped error %q", exitErr.Error(), unwrapped.Error())
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Errorf("error %q missing substring %q", err.Error(), wantSubstr)
	}
}

func executeCommandForFlagErrorTest(t *testing.T, ctx context.Context, cmd *cobra.Command, args []string) error {
	t.Helper()
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(ctx)
	if outBuf.Len() != 0 {
		t.Errorf("expected empty stdout on flag error for %v, got %q", args, outBuf.String())
	}
	if errBuf.Len() != 0 {
		t.Errorf("expected empty stderr on flag error for %v, got %q", args, errBuf.String())
	}
	return err
}

func TestSetFlagErrorFunc(t *testing.T) {
	t.Run("nil error returns nil", func(t *testing.T) {
		c := &cobra.Command{Use: "test"}
		setFlagErrorFunc(c)
		if got := c.FlagErrorFunc()(c, nil); got != nil {
			t.Fatalf("FlagErrorFunc(nil) = %v, want nil", got)
		}
	})

	t.Run("non-nil error wrapped in ExitCodeError code 2 preserving unwrap", func(t *testing.T) {
		c := &cobra.Command{Use: "test"}
		setFlagErrorFunc(c)
		sentinel := errors.New("flag parse boom")
		got := c.FlagErrorFunc()(c, sentinel)
		assertFlagExitCodeError(t, got, sentinel.Error())
		if !errors.Is(got, sentinel) {
			t.Errorf("expected errors.Is(got, sentinel) to be true for %v", got)
		}
		var exitErr *model.ExitCodeError
		if errors.As(got, &exitErr) && exitErr.Unwrap() != sentinel {
			t.Errorf("Unwrap() = %v, want exact sentinel %v", exitErr.Unwrap(), sentinel)
		}
	})

	t.Run("registered commands return nil for nil error", func(t *testing.T) {
		commands := []struct {
			name string
			new  func() *cobra.Command
		}{
			{name: "root", new: NewRootCommand},
			{name: "churn", new: NewChurnCommand},
			{name: "tui", new: NewTUICommand},
		}
		for _, tc := range commands {
			t.Run(tc.name, func(t *testing.T) {
				c := tc.new()
				fn := c.FlagErrorFunc()
				if fn == nil {
					t.Fatalf("%s command has nil FlagErrorFunc", tc.name)
				}
				if got := fn(c, nil); got != nil {
					t.Fatalf("%s FlagErrorFunc(nil) = %v, want nil", tc.name, got)
				}
			})
		}
	})
}

func TestRootCommand_FlagParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "unknown flag", args: []string{"--no-such-flag"}, wantErr: "unknown flag"},
		{name: "unknown shorthand flag", args: []string{"-Z"}, wantErr: "unknown shorthand flag"},
		{name: "flag needs an argument long", args: []string{"--depth"}, wantErr: "flag needs an argument"},
		{name: "flag needs an argument short", args: []string{"-d"}, wantErr: "flag needs an argument"},
		{name: "invalid argument int", args: []string{"--depth", "abc"}, wantErr: "invalid argument"},
		{name: "invalid argument float", args: []string{"--min-percent", "abc"}, wantErr: "invalid argument"},
		{name: "invalid argument bool", args: []string{"--percent=maybe"}, wantErr: "invalid argument"},
		{name: "bad flag syntax", args: []string{"---bad"}, wantErr: "bad flag syntax"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := executeCommandForFlagErrorTest(t, context.Background(), NewRootCommand(), tc.args)
			assertFlagExitCodeError(t, err, tc.wantErr)
		})
	}

	t.Run("canceled context does not mask flag parse error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := executeCommandForFlagErrorTest(t, ctx, NewRootCommand(), []string{"--no-such-flag"})
		assertFlagExitCodeError(t, err, "unknown flag")
		if errors.Is(err, context.Canceled) {
			t.Errorf("expected flag parse error, got context.Canceled: %v", err)
		}
	})
}
