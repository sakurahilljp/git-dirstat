package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

func setNonTTYStdin(t *testing.T) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() failed: %v", err)
	}
	orig := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
		_ = w.Close()
	})
}

func TestCollectTreeFileChanges(t *testing.T) {
	t.Run("nil_root", func(t *testing.T) {
		got := collectTreeFileChanges(nil)
		if got == nil || len(got) != 0 {
			t.Errorf("collectTreeFileChanges(nil) = %#v, want empty non-nil map", got)
		}
	})

	t.Run("nested_tree_and_normalization", func(t *testing.T) {
		root := &model.TreeNode{
			Name:  ".",
			Path:  ".",
			IsDir: true,
			Children: []*model.TreeNode{
				nil,
				{
					Name:    "README.md",
					Path:    "/README.md",
					IsDir:   false,
					Added:   12,
					Deleted: 3,
				},
				{
					Name:    "empty-path",
					Path:    "/",
					IsDir:   false,
					Added:   5,
					Deleted: 5,
				},
				{
					Name:    "pkg/",
					Path:    "pkg/",
					IsDir:   true,
					Added:   100,
					Deleted: 20,
					Children: []*model.TreeNode{
						{
							Name:    "sub/",
							Path:    "pkg/sub/",
							IsDir:   true,
							Added:   7,
							Deleted: 2,
							Children: []*model.TreeNode{
								{
									Name:    "a.go",
									Path:    "pkg/sub/a.go",
									IsDir:   false,
									Added:   7,
									Deleted: 2,
								},
							},
						},
						{
							Name:    "zero.go",
							Path:    "pkg/zero.go",
							IsDir:   false,
							Added:   0,
							Deleted: 0,
						},
					},
				},
			},
		}

		got := collectTreeFileChanges(root)
		want := map[string]int{
			"README.md":    15,
			"pkg/sub/a.go": 9,
			"pkg/zero.go":  0,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("collectTreeFileChanges() = %v, want %v", got, want)
		}
	})

	t.Run("edge_paths_and_duplicates", func(t *testing.T) {
		root := &model.TreeNode{
			Name:  ".",
			Path:  ".",
			IsDir: true,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "./pkg/a.go", IsDir: false, Added: 4, Deleted: 1},
				{Name: "b.go", Path: "//pkg/b.go", IsDir: false, Added: 2, Deleted: 3},
				{Name: "d.go", Path: "./pkg//c/../d.go", IsDir: false, Added: 6, Deleted: 0},
				{Name: "dup1", Path: "pkg/dup.go", IsDir: false, Added: 3, Deleted: 2},
				{Name: "dup2", Path: "./pkg/dup.go", IsDir: false, Added: 10, Deleted: 1},
				{Name: "dup3", Path: "pkg/dup_shrink.go", IsDir: false, Added: 9, Deleted: 1},
				{Name: "dup4", Path: "//pkg/dup_shrink.go", IsDir: false, Added: 1, Deleted: 1},
				{Name: "empty", Path: "", IsDir: false, Added: 5, Deleted: 5},
				{Name: "spaces", Path: "   ", IsDir: false, Added: 5, Deleted: 5},
				{Name: "dot", Path: ".", IsDir: false, Added: 5, Deleted: 5},
				{Name: "dotslash", Path: "./", IsDir: false, Added: 5, Deleted: 5},
				{Name: "slashes", Path: "///", IsDir: false, Added: 5, Deleted: 5},
			},
		}

		got := collectTreeFileChanges(root)
		want := map[string]int{
			"pkg/a.go":          5,
			"pkg/b.go":          5,
			"pkg/d.go":          6,
			"pkg/dup.go":        11,
			"pkg/dup_shrink.go": 2,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("collectTreeFileChanges() = %v, want %v", got, want)
		}
	})
}

func TestRunInteractiveTUI_CanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	root := NewRootCommand()
	root.SetArgs([]string{"tui"})
	err := root.ExecuteContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got err=%v, want context.Canceled", err)
	}
	var exitErr *model.ExitCodeError
	if errors.As(err, &exitErr) {
		t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
	}
}

func TestTUICommand_IgnoreAllSpaceFlag(t *testing.T) {
	cmd := NewTUICommand()
	flag := cmd.Flags().Lookup("ignore-all-space")
	if flag == nil {
		t.Fatal("tui command missing --ignore-all-space flag")
	}
	if flag.DefValue != "false" {
		t.Errorf("default value = %q, want %q", flag.DefValue, "false")
	}
	if sh := cmd.Flags().ShorthandLookup("w"); sh == nil || sh.Name != "ignore-all-space" {
		t.Fatalf("shorthand -w = %+v, want ignore-all-space", sh)
	}

	var helpBuf bytes.Buffer
	helpRoot := NewRootCommand()
	helpRoot.SetOut(&helpBuf)
	helpRoot.SetArgs([]string{"tui", "--help"})
	if err := helpRoot.Execute(); err != nil {
		t.Fatalf("tui --help failed: %v", err)
	}
	if !strings.Contains(helpBuf.String(), "-w, --ignore-all-space") {
		t.Errorf("tui help missing '-w, --ignore-all-space':\n%s", helpBuf.String())
	}

	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{name: "default false", args: nil, want: false},
		{name: "short -w", args: []string{"-w"}, want: true},
		{name: "long --ignore-all-space", args: []string{"--ignore-all-space"}, want: true},
		{name: "explicit --ignore-all-space=false", args: []string{"--ignore-all-space=false"}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewTUICommand()
			if err := c.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags(%v): %v", tc.args, err)
			}
			cfg, err := ParseAndValidate(c, c.Flags().Args())
			if err != nil {
				t.Fatalf("ParseAndValidate(%v): %v", tc.args, err)
			}
			if cfg.IgnoreWhitespace != tc.want {
				t.Errorf("IgnoreWhitespace = %v, want %v", cfg.IgnoreWhitespace, tc.want)
			}
		})
	}
}

func TestTUICommand_NoThresholdFlags(t *testing.T) {
	cmd := NewTUICommand()
	for _, name := range []string{"min-percent", "min-lines"} {
		if cmd.Flags().Lookup(name) != nil {
			t.Errorf("tui command should not define --%s flag", name)
		}
		if err := cmd.ParseFlags([]string{"--" + name, "5"}); err == nil {
			t.Errorf("tui ParseFlags(--%s 5) expected unknown flag error, got nil", name)
		} else if !strings.Contains(err.Error(), "unknown flag: --"+name) {
			t.Errorf("tui ParseFlags(--%s 5) error = %q, want unknown flag", name, err.Error())
		}
	}

	var helpBuf bytes.Buffer
	helpRoot := NewRootCommand()
	helpRoot.SetOut(&helpBuf)
	helpRoot.SetArgs([]string{"tui", "--help"})
	if err := helpRoot.Execute(); err != nil {
		t.Fatalf("tui --help failed: %v", err)
	}
	if strings.Contains(helpBuf.String(), "--min-percent") || strings.Contains(helpBuf.String(), "--min-lines") {
		t.Errorf("tui help should not advertise threshold flags:\n%s", helpBuf.String())
	}

	fresh := NewTUICommand()
	cfg, err := ParseAndValidate(fresh, nil)
	if err != nil {
		t.Fatalf("ParseAndValidate on tui failed: %v", err)
	}
	if cfg.MinPercent != 0 || cfg.MinLines != 0 {
		t.Errorf("got MinPercent=%v MinLines=%d, want 0/0", cfg.MinPercent, cfg.MinLines)
	}
}

func TestRunInteractiveTUI_GuardsAndHelper(t *testing.T) {
	t.Run("RunInteractiveTUI_checks_canceled_context_before_ParseAndValidate", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		cmd := NewTUICommand()
		cmd.SetContext(ctx)
		if err := cmd.ParseFlags([]string{"--depth", "0", "--exclude-from", "/nonexistent/exclude-file"}); err != nil {
			t.Fatalf("ParseFlags failed: %v", err)
		}

		err := RunInteractiveTUI(cmd, cmd.Flags().Args())
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled before ParseAndValidate, got ExitCodeError: %v", err)
		}
	})

	t.Run("RunInteractiveTUI_checks_deadline_exceeded_before_ParseAndValidate", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		cmd := NewTUICommand()
		cmd.SetContext(ctx)
		if err := cmd.ParseFlags([]string{"--depth", "0", "--exclude-from", "/nonexistent/exclude-file"}); err != nil {
			t.Fatalf("ParseFlags failed: %v", err)
		}

		err := RunInteractiveTUI(cmd, cmd.Flags().Args())
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded before ParseAndValidate, got ExitCodeError: %v", err)
		}
	})

	t.Run("RunInteractiveTUI_checks_non_TTY_before_ParseAndValidate", func(t *testing.T) {
		setNonTTYStdin(t)

		cmd := NewTUICommand()
		cmd.SetContext(context.Background())
		if err := cmd.ParseFlags([]string{"--depth", "0", "--exclude-from", "/nonexistent/exclude-file"}); err != nil {
			t.Fatalf("ParseFlags failed: %v", err)
		}

		err := RunInteractiveTUI(cmd, cmd.Flags().Args())
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "non-terminal environment") {
			t.Errorf("error %q missing %q", err.Error(), "non-terminal environment")
		}
	})

	t.Run("RunInteractiveTUI_nil_context_and_non_TTY_before_ParseAndValidate", func(t *testing.T) {
		setNonTTYStdin(t)

		cmd := NewTUICommand()
		if err := cmd.ParseFlags([]string{"--depth", "0"}); err != nil {
			t.Fatalf("ParseFlags failed: %v", err)
		}

		err := RunInteractiveTUI(cmd, cmd.Flags().Args())
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "non-terminal environment") {
			t.Errorf("error %q missing %q", err.Error(), "non-terminal environment")
		}
	})

	t.Run("runInteractiveTUI_canceled_context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		cmd := NewRootCommand()
		cmd.SetContext(ctx)
		err := runInteractiveTUI(cmd, &model.Config{Interactive: true})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, got ExitCodeError: %v", err)
		}
	})

	t.Run("runInteractiveTUI_deadline_exceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		cmd := NewRootCommand()
		cmd.SetContext(ctx)
		err := runInteractiveTUI(cmd, &model.Config{Interactive: true})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, got ExitCodeError: %v", err)
		}
	})

	t.Run("runInteractiveTUI_non_TTY_stdin", func(t *testing.T) {
		setNonTTYStdin(t)

		cmd := NewRootCommand()
		cmd.SetContext(context.Background())
		err := runInteractiveTUI(cmd, &model.Config{Interactive: true})
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "non-terminal environment") {
			t.Errorf("error %q missing %q", err.Error(), "non-terminal environment")
		}
	})

	t.Run("runInteractiveTUI_nil_context_and_non_TTY_stdin", func(t *testing.T) {
		setNonTTYStdin(t)

		cmd := NewRootCommand()
		err := runInteractiveTUI(cmd, &model.Config{Interactive: true})
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "non-terminal environment") {
			t.Errorf("error %q missing %q", err.Error(), "non-terminal environment")
		}
	})
}

func TestTUICommand_FlagParseErrors(t *testing.T) {
	invocations := []struct {
		name   string
		newCmd func() *cobra.Command
		prefix []string
	}{
		{name: "direct", newCmd: NewTUICommand},
		{name: "root tui", newCmd: NewRootCommand, prefix: []string{"tui"}},
	}

	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "unknown flag", args: []string{"--no-such-flag"}, wantErr: "unknown flag"},
		{name: "undefined format flag", args: []string{"--format", "json"}, wantErr: "unknown flag"},
		{name: "unknown shorthand flag", args: []string{"-Z"}, wantErr: "unknown shorthand flag"},
		{name: "undefined format shorthand flag", args: []string{"-f", "json"}, wantErr: "unknown shorthand flag"},
		{name: "flag needs an argument long", args: []string{"--depth"}, wantErr: "flag needs an argument"},
		{name: "flag needs an argument short", args: []string{"-d"}, wantErr: "flag needs an argument"},
		{name: "invalid argument int", args: []string{"--depth", "abc"}, wantErr: "invalid argument"},
		{name: "bad flag syntax", args: []string{"---bad"}, wantErr: "bad flag syntax"},
	}

	for _, inv := range invocations {
		t.Run(inv.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					args := append(append([]string(nil), inv.prefix...), tc.args...)
					err := executeCommandForFlagErrorTest(t, context.Background(), inv.newCmd(), args)
					assertFlagExitCodeError(t, err, tc.wantErr)
				})
			}
		})
	}
}
