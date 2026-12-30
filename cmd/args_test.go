package cmd

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/spf13/cobra"
)

func newTestCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "git-dirstat",
	}
	cmd.Flags().StringP("target", "t", ".", "Target path")
	cmd.Flags().IntP("depth", "d", 1, "Depth")
	cmd.Flags().StringP("sort", "s", "added", "Sort field")
	cmd.Flags().BoolP("reverse", "r", false, "Reverse sort")
	cmd.Flags().StringP("format", "f", "table", "Format")
	cmd.Flags().StringArrayP("exclude", "e", []string{}, "Exclude patterns")
	cmd.Flags().StringArray("exclude-from", []string{}, "Exclude from file")
	cmd.Flags().Bool("no-color", false, "No color")
	cmd.Flags().Bool("percent", false, "Show percent")
	cmd.Flags().Bool("graph", false, "Show graph")
	cmd.Flags().Bool("stat", false, "Show stat")
	cmd.Flags().Bool("tree", false, "Tree view")
	cmd.Flags().BoolP("interactive", "i", false, "Interactive TUI")
	return cmd
}

func TestParseAndValidate(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		flags     []string
		wantType  model.CommitSpecType
		wantFrom  string
		wantTo    string
		wantC1    string
		wantC2    string
		wantTgt   string
		wantDepth int
		wantErr   bool
	}{
		{
			name:     "default working tree",
			args:     []string{},
			wantType: model.CommitSpecWorkingTree,
			wantTgt:  ".",
		},
		{
			name:     "single commit",
			args:     []string{"v1.0.0"},
			wantType: model.CommitSpecCommitToHead,
			wantFrom: "v1.0.0",
			wantTo:   "HEAD",
			wantTgt:  ".",
		},
		{
			name:     "two-dot range",
			args:     []string{"main..feature"},
			wantType: model.CommitSpecTwoDot,
			wantFrom: "main",
			wantTo:   "feature",
			wantTgt:  ".",
		},
		{
			name:     "two-dot missing to",
			args:     []string{"main.."},
			wantType: model.CommitSpecTwoDot,
			wantFrom: "main",
			wantTo:   "HEAD",
			wantTgt:  ".",
		},
		{
			name:     "two-dot missing from",
			args:     []string{"..feature"},
			wantType: model.CommitSpecTwoDot,
			wantFrom: "HEAD",
			wantTo:   "feature",
			wantTgt:  ".",
		},
		{
			name:     "two-dot both missing",
			args:     []string{".."},
			wantType: model.CommitSpecTwoDot,
			wantFrom: "HEAD",
			wantTo:   "HEAD",
			wantTgt:  ".",
		},
		{
			name:     "three-dot range",
			args:     []string{"main...feature"},
			wantType: model.CommitSpecThreeDot,
			wantC1:   "main",
			wantC2:   "feature",
			wantTgt:  ".",
		},
		{
			name:     "three-dot missing to",
			args:     []string{"main..."},
			wantType: model.CommitSpecThreeDot,
			wantC1:   "main",
			wantC2:   "HEAD",
			wantTgt:  ".",
		},
		{
			name:     "three-dot missing from",
			args:     []string{"...feature"},
			wantType: model.CommitSpecThreeDot,
			wantC1:   "HEAD",
			wantC2:   "feature",
			wantTgt:  ".",
		},
		{
			name:     "two commits",
			args:     []string{"commitA", "commitB"},
			wantType: model.CommitSpecTwoCommits,
			wantFrom: "commitA",
			wantTo:   "commitB",
			wantTgt:  ".",
		},
		{
			name:     "target with dash syntax",
			args:     []string{"HEAD", "--", "src/"},
			wantType: model.CommitSpecCommitToHead,
			wantFrom: "HEAD",
			wantTo:   "HEAD",
			wantTgt:  "src/",
		},
		{
			name:     "dash syntax only",
			args:     []string{"--", "pkg/"},
			wantType: model.CommitSpecWorkingTree,
			wantTgt:  "pkg/",
		},
		{
			name:    "range with extra commit arg",
			args:    []string{"a..b", "c"},
			wantErr: true,
		},
		{
			name:    "three commits",
			args:    []string{"a", "b", "c"},
			wantErr: true,
		},
		{
			name:    "mixed range notation two then three dots",
			args:    []string{"a..b...c"},
			wantErr: true,
		},
		{
			name:    "mixed range notation three then two dots",
			args:    []string{"a...b..c"},
			wantErr: true,
		},
		{
			name:    "conflicting target flag and dash",
			args:    []string{"--", "src/"},
			flags:   []string{"-t", "other/"},
			wantErr: true,
		},
		{
			name:    "invalid depth 0",
			args:    []string{},
			flags:   []string{"-d", "0"},
			wantErr: true,
		},
		{
			name:    "invalid sort",
			args:    []string{},
			flags:   []string{"-s", "unknown"},
			wantErr: true,
		},
		{
			name:    "invalid format",
			args:    []string{},
			flags:   []string{"-f", "xml"},
			wantErr: true,
		},
		{
			name:    "valid format markdown",
			args:    []string{},
			flags:   []string{"-f", "markdown"},
			wantTgt: ".",
			wantErr: false,
		},
		{
			name:    "valid format md",
			args:    []string{},
			flags:   []string{"-f", "md"},
			wantTgt: ".",
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newTestCmd()
			fullArgs := append(tt.flags, tt.args...)
			cmd.SetArgs(fullArgs)
			// Execute flag parsing by calling ParseFlags on fullArgs
			if err := cmd.ParseFlags(fullArgs); err != nil {
				if !tt.wantErr {
					t.Fatalf("unexpected flag parse error: %v", err)
				}
				return
			}

			cfg, err := ParseAndValidate(cmd, cmd.Flags().Args())
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseAndValidate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 2 {
					t.Errorf("expected ExitCode 2 error, got %v", err)
				}
				return
			}

			if cfg.CommitOpts.SpecType != tt.wantType {
				t.Errorf("SpecType = %v, want %v", cfg.CommitOpts.SpecType, tt.wantType)
			}
			if cfg.CommitOpts.FromCommit != tt.wantFrom {
				t.Errorf("FromCommit = %q, want %q", cfg.CommitOpts.FromCommit, tt.wantFrom)
			}
			if cfg.CommitOpts.ToCommit != tt.wantTo {
				t.Errorf("ToCommit = %q, want %q", cfg.CommitOpts.ToCommit, tt.wantTo)
			}
			if cfg.CommitOpts.Commit1 != tt.wantC1 {
				t.Errorf("Commit1 = %q, want %q", cfg.CommitOpts.Commit1, tt.wantC1)
			}
			if cfg.CommitOpts.Commit2 != tt.wantC2 {
				t.Errorf("Commit2 = %q, want %q", cfg.CommitOpts.Commit2, tt.wantC2)
			}
			if cfg.TargetPath != tt.wantTgt {
				t.Errorf("TargetPath = %q, want %q", cfg.TargetPath, tt.wantTgt)
			}
		})
	}
}

func TestParseAndValidate_Errors(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		expectedErr string
	}{
		{
			name:        "too many commits",
			args:        []string{"commit1", "commit2", "commit3"},
			expectedErr: "too many commit arguments",
		},
		{
			name:        "malformed two dots",
			args:        []string{"commit1..commit2..commit3"},
			expectedErr: "malformed range notation",
		},
		{
			name:        "malformed three dots",
			args:        []string{"commit1...commit2...commit3"},
			expectedErr: "malformed range notation",
		},
		{
			name:        "range with extra",
			args:        []string{"commit1..commit2", "extra"},
			expectedErr: "cannot combine range notation",
		},
		{
			name:        "four dots",
			args:        []string{"commit1....commit2"},
			expectedErr: "malformed range notation",
		},
		{
			name:        "mixed two then three dots",
			args:        []string{"a..b...c"},
			expectedErr: "malformed range notation",
		},
		{
			name:        "mixed three then two dots",
			args:        []string{"a...b..c"},
			expectedErr: "malformed range notation",
		},
		{
			name:        "mixed three dots then trailing two dots",
			args:        []string{"a...b.."},
			expectedErr: "malformed range notation",
		},
		{
			name:        "mixed leading two dots then three dots",
			args:        []string{"..a...b"},
			expectedErr: "malformed range notation",
		},
		{
			name:        "multiple target paths after dash",
			args:        []string{"--", "path1", "path2"},
			expectedErr: "only one target path can be specified after '--'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewRootCommand()
			cmd.SetArgs(tt.args)
			err := cmd.Execute()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.expectedErr)
			}
			if !strings.Contains(err.Error(), tt.expectedErr) {
				t.Errorf("expected error containing %q, got %q", tt.expectedErr, err.Error())
			}
		})
	}
}

func TestParseAndValidate_ExcludeFile(t *testing.T) {
	tempDir := t.TempDir()
	file1 := filepath.Join(tempDir, ".ignore1")
	file2 := filepath.Join(tempDir, ".ignore2")

	if err := os.WriteFile(file1, []byte("# Comments\nvendor/**\n*.log\n"), 0644); err != nil {
		t.Fatalf("failed to write file1: %v", err)
	}
	if err := os.WriteFile(file2, []byte("node_modules/**\n"), 0644); err != nil {
		t.Fatalf("failed to write file2: %v", err)
	}

	cmd := newTestCmd()
	args := []string{"--exclude-from", file1, "--exclude-from", file2, "-e", "*.tmp"}
	cmd.SetArgs(args)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}

	cfg, err := ParseAndValidate(cmd, []string{})
	if err != nil {
		t.Fatalf("ParseAndValidate failed: %v", err)
	}

	expectedExclude := []string{"vendor/**", "*.log", "node_modules/**", "*.tmp"}
	if !reflect.DeepEqual(cfg.Exclude, expectedExclude) {
		t.Errorf("got Exclude %v, want %v", cfg.Exclude, expectedExclude)
	}

	t.Run("repeatable --exclude-from preserves flag order before CLI -e", func(t *testing.T) {
		revCmd := newTestCmd()
		revArgs := []string{"--exclude-from", file2, "--exclude-from", file1, "-e", "*.tmp"}
		if err := revCmd.ParseFlags(revArgs); err != nil {
			t.Fatalf("failed to parse flags: %v", err)
		}
		revCfg, err := ParseAndValidate(revCmd, []string{})
		if err != nil {
			t.Fatalf("ParseAndValidate failed: %v", err)
		}
		wantRev := []string{"node_modules/**", "vendor/**", "*.log", "*.tmp"}
		if !reflect.DeepEqual(revCfg.Exclude, wantRev) {
			t.Errorf("got Exclude %v, want %v", revCfg.Exclude, wantRev)
		}

		// Second --exclude-from negation overrides first; CLI -e overrides both.
		overrideFile := filepath.Join(tempDir, ".ignore-override")
		if err := os.WriteFile(overrideFile, []byte("!vendor/keep.go\nvendor/special.go\n"), 0644); err != nil {
			t.Fatalf("failed to write overrideFile: %v", err)
		}
		negCmd := newTestCmd()
		negArgs := []string{"--exclude-from", file1, "--exclude-from", overrideFile, "-e", "!vendor/special.go"}
		if err := negCmd.ParseFlags(negArgs); err != nil {
			t.Fatalf("failed to parse flags: %v", err)
		}
		negCfg, err := ParseAndValidate(negCmd, []string{})
		if err != nil {
			t.Fatalf("ParseAndValidate failed: %v", err)
		}
		wantNeg := []string{"vendor/**", "*.log", "!vendor/keep.go", "vendor/special.go", "!vendor/special.go"}
		if !reflect.DeepEqual(negCfg.Exclude, wantNeg) {
			t.Errorf("got Exclude %v, want %v", negCfg.Exclude, wantNeg)
		}
		pf := filter.NewPathFilter("", negCfg.Exclude)
		if pf.IsExcluded("vendor/keep.go") {
			t.Errorf("expected second --exclude-from '!vendor/keep.go' to override first file exclusion")
		}
		if pf.IsExcluded("vendor/special.go") {
			t.Errorf("expected CLI -e '!vendor/special.go' to override both files")
		}
		if !pf.IsExcluded("vendor/drop.go") {
			t.Errorf("expected vendor/drop.go to remain excluded")
		}
	})

	// Verify CLI -e '!...' overrides file-based exclusion in PathFilter (last match wins)
	overrideCmd := newTestCmd()
	overrideArgs := []string{"--exclude-from", file1, "-e", "!vendor/keep.go", "-e", "!app.log"}
	if err := overrideCmd.ParseFlags(overrideArgs); err != nil {
		t.Fatalf("failed to parse flags: %v", err)
	}
	overrideCfg, err := ParseAndValidate(overrideCmd, []string{})
	if err != nil {
		t.Fatalf("ParseAndValidate failed: %v", err)
	}
	pf := filter.NewPathFilter("", overrideCfg.Exclude)
	if pf.IsExcluded("vendor/keep.go") {
		t.Errorf("expected CLI -e '!vendor/keep.go' to override file exclusion")
	}
	if !pf.IsExcluded("vendor/drop.go") {
		t.Errorf("expected vendor/drop.go to remain excluded by file pattern")
	}
	if pf.IsExcluded("app.log") {
		t.Errorf("expected CLI -e '!app.log' to override file exclusion")
	}
	if !pf.IsExcluded("debug.log") {
		t.Errorf("expected debug.log to remain excluded by file pattern")
	}

	// Test non-existent file gives ExitCode 2
	badCmd := newTestCmd()
	_ = badCmd.ParseFlags([]string{"--exclude-from", filepath.Join(tempDir, "non_existent")})
	_, err = ParseAndValidate(badCmd, []string{})
	if err == nil {
		t.Fatalf("expected error for non-existent exclude file, got nil")
	}
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 2 {
		t.Errorf("expected ExitCodeError with code 2, got %v", err)
	}

	// Test directory gives ExitCode 2
	dirCmd := newTestCmd()
	_ = dirCmd.ParseFlags([]string{"--exclude-from", tempDir})
	_, err = ParseAndValidate(dirCmd, []string{})
	if err == nil {
		t.Fatalf("expected error for directory as exclude file, got nil")
	}
	if !errors.As(err, &exitErr) || exitErr.Code != 2 {
		t.Errorf("expected ExitCodeError with code 2 for directory, got %v", err)
	}
}

func TestParseAndValidate_PercentGraphStat(t *testing.T) {
	// Test --percent
	cmd1 := newTestCmd()
	_ = cmd1.ParseFlags([]string{"--percent"})
	cfg1, err := ParseAndValidate(cmd1, []string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg1.ShowPercent || cfg1.ShowGraph {
		t.Errorf("expected ShowPercent=true, ShowGraph=false, got %v, %v", cfg1.ShowPercent, cfg1.ShowGraph)
	}

	// Test --graph
	cmd2 := newTestCmd()
	_ = cmd2.ParseFlags([]string{"--graph"})
	cfg2, err := ParseAndValidate(cmd2, []string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg2.ShowPercent || !cfg2.ShowGraph {
		t.Errorf("expected ShowPercent=false, ShowGraph=true, got %v, %v", cfg2.ShowPercent, cfg2.ShowGraph)
	}

	// Test --stat (both percent and graph enabled)
	cmd3 := newTestCmd()
	_ = cmd3.ParseFlags([]string{"--stat"})
	cfg3, err := ParseAndValidate(cmd3, []string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg3.ShowPercent || !cfg3.ShowGraph {
		t.Errorf("expected ShowPercent=true, ShowGraph=true with --stat, got %v, %v", cfg3.ShowPercent, cfg3.ShowGraph)
	}
}

func TestParseAndValidate_SortPercent(t *testing.T) {
	cmd := newTestCmd()
	_ = cmd.ParseFlags([]string{"--sort", "percent"})
	cfg, err := ParseAndValidate(cmd, []string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Sort != model.SortPercent {
		t.Errorf("expected sort %q, got %q", model.SortPercent, cfg.Sort)
	}
}

func TestParseAndValidate_Format(t *testing.T) {
	tests := []struct {
		name       string
		flags      []string
		wantFormat string
	}{
		{"default", []string{}, model.FormatTable},
		{"table", []string{"-f", "table"}, model.FormatTable},
		{"json", []string{"-f", "json"}, model.FormatJSON},
		{"csv", []string{"-f", "csv"}, model.FormatCSV},
		{"tsv", []string{"-f", "tsv"}, model.FormatTSV},
		{"markdown", []string{"-f", "markdown"}, model.FormatMarkdown},
		{"md", []string{"-f", "md"}, model.FormatMarkdown},
		{"tree", []string{"-f", "tree"}, model.FormatTree},
		{"tree-flag", []string{"--tree"}, model.FormatTree},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newTestCmd()
			_ = cmd.ParseFlags(tt.flags)
			cfg, err := ParseAndValidate(cmd, []string{})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Format != tt.wantFormat {
				t.Errorf("expected format %q, got %q", tt.wantFormat, cfg.Format)
			}
		})
	}
}

func TestParseAndValidate_TreeAndInteractive(t *testing.T) {
	cmd := newTestCmd()
	_ = cmd.ParseFlags([]string{"--tree", "-i"})
	cfg, err := ParseAndValidate(cmd, []string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Tree {
		t.Errorf("expected cfg.Tree to be true")
	}
	if !cfg.Interactive {
		t.Errorf("expected cfg.Interactive to be true")
	}
	if cfg.Format != model.FormatTree {
		t.Errorf("expected cfg.Format to be tree, got %q", cfg.Format)
	}
}

func TestParseAndValidate_TUICommand(t *testing.T) {
	// Verify expected flag definitions on the tui subcommand.
	tuiFlags := NewTUICommand().Flags()
	if tuiFlags.Lookup("format") != nil {
		t.Errorf("expected tui command not to define --format flag")
	}
	if tuiFlags.Lookup("workers") != nil {
		t.Errorf("expected tui command not to define --workers flag")
	}
	if tuiFlags.ShorthandLookup("W") != nil {
		t.Errorf("expected tui command not to define -W shorthand flag")
	}

	tests := []struct {
		name           string
		args           []string
		wantParseErr   string
		wantErrCode    int
		wantErrContain string
		wantCfg        *model.Config
	}{
		{
			name: "default args",
			args: []string{},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
				TargetPath: ".",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatTable,
				Exclude:    []string{},
			},
		},
		{
			name: "combined flags on working tree",
			args: []string{"-d", "2", "-s", "net", "-r", "--stat", "--no-color", "-e", "*.tmp", "-e", "vendor/**"},
			wantCfg: &model.Config{
				CommitOpts:  model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
				TargetPath:  ".",
				Depth:       2,
				Sort:        model.SortNet,
				Reverse:     true,
				Format:      model.FormatTable,
				Exclude:     []string{"*.tmp", "vendor/**"},
				NoColor:     true,
				ShowPercent: true,
				ShowGraph:   true,
			},
		},
		{
			name: "combined flags with two-dot range and dash target",
			args: []string{"-d", "3", "-s", "files", "-r", "--stat", "--no-color", "-e", "*.gen.go", "main..feature", "--", "pkg/"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{
					SpecType:   model.CommitSpecTwoDot,
					FromCommit: "main",
					ToCommit:   "feature",
				},
				TargetPath:  "pkg/",
				Depth:       3,
				Sort:        model.SortFiles,
				Reverse:     true,
				Format:      model.FormatTable,
				Exclude:     []string{"*.gen.go"},
				NoColor:     true,
				ShowPercent: true,
				ShowGraph:   true,
			},
		},
		{
			name: "three-dot range with dash target",
			args: []string{"main...feature", "--", "cmd/"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{
					SpecType: model.CommitSpecThreeDot,
					Commit1:  "main",
					Commit2:  "feature",
				},
				TargetPath: "cmd/",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatTable,
				Exclude:    []string{},
			},
		},
		{
			name: "single commit with target flag",
			args: []string{"-t", "internal/", "HEAD~1"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{
					SpecType:   model.CommitSpecCommitToHead,
					FromCommit: "HEAD~1",
					ToCommit:   "HEAD",
				},
				TargetPath: "internal/",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatTable,
				Exclude:    []string{},
			},
		},
		{
			name: "two commits with dash target",
			args: []string{"abc123", "def456", "--", "src/"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{
					SpecType:   model.CommitSpecTwoCommits,
					FromCommit: "abc123",
					ToCommit:   "def456",
				},
				TargetPath: "src/",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatTable,
				Exclude:    []string{},
			},
		},
		{
			name:           "invalid depth 0",
			args:           []string{"-d", "0"},
			wantErrCode:    2,
			wantErrContain: "depth must be greater than or equal to 1",
		},
		{
			name:           "invalid depth -1",
			args:           []string{"-d", "-1"},
			wantErrCode:    2,
			wantErrContain: "depth must be greater than or equal to 1",
		},
		{
			name:           "invalid sort unknown",
			args:           []string{"-s", "unknown"},
			wantErrCode:    2,
			wantErrContain: "invalid sort field",
		},
		{
			name:         "undefined format flag rejected on tui",
			args:         []string{"-f", "json"},
			wantParseErr: "unknown shorthand flag",
		},
		{
			name:           "conflicting target flag and dash target",
			args:           []string{"-t", "other/", "--", "src/"},
			wantErrCode:    2,
			wantErrContain: "cannot specify both -t/--target and '-- <target-path>'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewTUICommand()
			err := cmd.ParseFlags(tt.args)
			if tt.wantParseErr != "" {
				if err == nil {
					t.Fatalf("ParseFlags(%v) expected error containing %q, got nil", tt.args, tt.wantParseErr)
				}
				if !strings.Contains(err.Error(), tt.wantParseErr) {
					t.Errorf("ParseFlags(%v) error = %q, want substring %q", tt.args, err.Error(), tt.wantParseErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseFlags(%v) unexpected error: %v", tt.args, err)
			}

			cfg, err := ParseAndValidate(cmd, cmd.Flags().Args())
			if tt.wantErrCode != 0 {
				if err == nil {
					t.Fatalf("ParseAndValidate() expected error with exit code %d, got nil", tt.wantErrCode)
				}
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != tt.wantErrCode {
					t.Errorf("expected ExitCodeError with code %d, got %v", tt.wantErrCode, err)
				}
				if tt.wantErrContain != "" && !strings.Contains(err.Error(), tt.wantErrContain) {
					t.Errorf("error = %q, want substring %q", err.Error(), tt.wantErrContain)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAndValidate() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.wantCfg) {
				t.Errorf("cfg mismatch:\n got: %+v\nwant: %+v", cfg, tt.wantCfg)
			}
		})
	}
}

func TestParseAndValidate_RootCommand(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		wantParseErr   string
		wantErrCode    int
		wantErrContain string
		wantCfg        *model.Config
	}{
		{
			name: "default args",
			args: []string{},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
				TargetPath: ".",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatTable,
				Exclude:    []string{},
			},
		},
		{
			name: "explicit format json",
			args: []string{"--format", "json"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
				TargetPath: ".",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatJSON,
				Exclude:    []string{},
			},
		},
		{
			name: "short format md normalized",
			args: []string{"-f", "md"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
				TargetPath: ".",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatMarkdown,
				Exclude:    []string{},
			},
		},
		{
			name: "tree flag overrides format",
			args: []string{"-f", "csv", "--tree"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
				TargetPath: ".",
				Depth:      1,
				Sort:       model.SortAdded,
				Format:     model.FormatTree,
				Exclude:    []string{},
				Tree:       true,
			},
		},
		{
			name: "combined flags with range and dash target",
			args: []string{"-f", "tsv", "-d", "2", "-s", "percent", "-r", "--stat", "--no-color", "-e", "*.lock", "main..feature", "--", "pkg/"},
			wantCfg: &model.Config{
				CommitOpts: model.CommitOptions{
					SpecType:   model.CommitSpecTwoDot,
					FromCommit: "main",
					ToCommit:   "feature",
				},
				TargetPath:  "pkg/",
				Depth:       2,
				Sort:        model.SortPercent,
				Reverse:     true,
				Format:      model.FormatTSV,
				Exclude:     []string{"*.lock"},
				NoColor:     true,
				ShowPercent: true,
				ShowGraph:   true,
			},
		},
		{
			name:           "invalid format",
			args:           []string{"--format", "xml"},
			wantErrCode:    2,
			wantErrContain: "invalid format",
		},
		{
			name:           "invalid depth 0",
			args:           []string{"-d", "0"},
			wantErrCode:    2,
			wantErrContain: "depth must be greater than or equal to 1",
		},
		{
			name:           "invalid sort unknown",
			args:           []string{"-s", "unknown"},
			wantErrCode:    2,
			wantErrContain: "invalid sort field",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewRootCommand()
			err := cmd.ParseFlags(tt.args)
			if tt.wantParseErr != "" {
				if err == nil {
					t.Fatalf("ParseFlags(%v) expected error containing %q, got nil", tt.args, tt.wantParseErr)
				}
				if !strings.Contains(err.Error(), tt.wantParseErr) {
					t.Errorf("ParseFlags(%v) error = %q, want substring %q", tt.args, err.Error(), tt.wantParseErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseFlags(%v) unexpected error: %v", tt.args, err)
			}

			cfg, err := ParseAndValidate(cmd, cmd.Flags().Args())
			if tt.wantErrCode != 0 {
				if err == nil {
					t.Fatalf("ParseAndValidate() expected error with exit code %d, got nil", tt.wantErrCode)
				}
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != tt.wantErrCode {
					t.Errorf("expected ExitCodeError with code %d, got %v", tt.wantErrCode, err)
				}
				if tt.wantErrContain != "" && !strings.Contains(err.Error(), tt.wantErrContain) {
					t.Errorf("error = %q, want substring %q", err.Error(), tt.wantErrContain)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAndValidate() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(cfg, tt.wantCfg) {
				t.Errorf("cfg mismatch:\n got: %+v\nwant: %+v", cfg, tt.wantCfg)
			}
		})
	}
}

func TestParseAndValidate_OptionalFlagsAndTypeErrors(t *testing.T) {
	newMinimalCmd := func() *cobra.Command {
		cmd := &cobra.Command{Use: "minimal"}
		cmd.Flags().IntP("depth", "d", 1, "Depth")
		cmd.Flags().StringP("sort", "s", "added", "Sort field")
		return cmd
	}

	t.Run("minimal command defaults format to table", func(t *testing.T) {
		cmd := newMinimalCmd()
		if cmd.Flags().Lookup("format") != nil {
			t.Fatalf("minimal command should not define format flag")
		}

		cfg, err := ParseAndValidate(cmd, nil)
		if err != nil {
			t.Fatalf("ParseAndValidate() unexpected error: %v", err)
		}
		if cfg.Format != model.FormatTable {
			t.Errorf("Format = %q, want %q", cfg.Format, model.FormatTable)
		}
	})

	t.Run("minimal command without format honors tree flag", func(t *testing.T) {
		cmd := newMinimalCmd()
		cmd.Flags().Bool("tree", true, "Tree view")

		cfg, err := ParseAndValidate(cmd, nil)
		if err != nil {
			t.Fatalf("ParseAndValidate() unexpected error: %v", err)
		}
		if cfg.Format != model.FormatTree {
			t.Errorf("Format = %q, want %q", cfg.Format, model.FormatTree)
		}
	})

	t.Run("wrong-type format flag returns ExitCode 2 input error", func(t *testing.T) {
		cmd := newMinimalCmd()
		cmd.Flags().Int("format", 42, "Wrong type format")

		_, err := ParseAndValidate(cmd, nil)
		if err == nil {
			t.Fatalf("expected error for wrong-type format flag, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Errorf("expected ExitCodeError with code 2, got %v", err)
		}
		if !strings.Contains(err.Error(), "invalid format flag") {
			t.Errorf("error = %q, want substring %q", err.Error(), "invalid format flag")
		}
	})
}

func TestWorkersFlagRemoved(t *testing.T) {
	commands := []struct {
		name   string
		new    func() *cobra.Command
		prefix []string
	}{
		{name: "root", new: NewRootCommand},
		{name: "tui", new: NewTUICommand},
		{name: "root tui subcommand", new: NewRootCommand, prefix: []string{"tui"}},
	}

	for _, tc := range commands {
		t.Run(tc.name, func(t *testing.T) {
			cmd := tc.new()
			target := cmd
			if len(tc.prefix) > 0 {
				sub, _, err := cmd.Find(tc.prefix)
				if err != nil {
					t.Fatalf("Find(%v): %v", tc.prefix, err)
				}
				target = sub
			}
			if target.Flags().Lookup("workers") != nil {
				t.Errorf("%s should not define --workers flag", tc.name)
			}
			if target.Flags().ShorthandLookup("W") != nil {
				t.Errorf("%s should not define -W flag", tc.name)
			}

			for _, flag := range [][]string{{"--workers", "2"}, {"-W", "2"}} {
				c := tc.new()
				c.SetArgs(append(append([]string(nil), tc.prefix...), flag...))
				err := c.Execute()
				if err == nil {
					t.Fatalf("%s with %v: expected unknown flag error, got nil", tc.name, flag)
				}
				if !strings.Contains(err.Error(), "unknown") {
					t.Errorf("%s with %v: error = %q, want unknown flag error", tc.name, flag, err.Error())
				}
			}
		})
	}
}

func TestBlameDateFlagRemoved(t *testing.T) {
	commands := []struct {
		name   string
		new    func() *cobra.Command
		prefix []string
	}{
		{name: "root", new: NewRootCommand},
		{name: "tui", new: NewTUICommand, prefix: []string{"tui"}},
		{name: "churn", new: NewChurnCommand, prefix: []string{"churn"}},
	}
	flagArgs := []string{"--blame-date", "--blame-date=true", "--blame-date=false"}

	for _, tc := range commands {
		t.Run(tc.name, func(t *testing.T) {
			cmd := tc.new()
			if cmd.Flags().Lookup("blame-date") != nil {
				t.Errorf("%s command should not register --blame-date flag", tc.name)
			}
			if cmd.PersistentFlags().Lookup("blame-date") != nil {
				t.Errorf("%s command should not register persistent --blame-date flag", tc.name)
			}

			var helpBuf bytes.Buffer
			helpRoot := NewRootCommand()
			helpRoot.SetOut(&helpBuf)
			helpRoot.SetErr(&helpBuf)
			helpArgs := append(append([]string(nil), tc.prefix...), "--help")
			helpRoot.SetArgs(helpArgs)
			if err := helpRoot.Execute(); err != nil {
				t.Fatalf("%s: expected help command %v to succeed, got %v", tc.name, helpArgs, err)
			}
			helpOut := helpBuf.String()
			if !strings.Contains(helpOut, "Usage:") {
				t.Errorf("%s: expected help output to contain %q, got %q", tc.name, "Usage:", helpOut)
			}
			if strings.Contains(helpOut, "--blame-date") {
				t.Errorf("%s: help output should not mention --blame-date, got:\n%s", tc.name, helpOut)
			}

			for _, flagArg := range flagArgs {
				t.Run(flagArg, func(t *testing.T) {
					c := tc.new()
					if err := c.ParseFlags([]string{flagArg}); err == nil {
						t.Fatalf("%s: expected ParseFlags error for %s, got nil", tc.name, flagArg)
					} else if !strings.Contains(err.Error(), "unknown flag: --blame-date") {
						t.Errorf("%s: expected unknown flag error for %s, got %q", tc.name, flagArg, err.Error())
					}

					execArgs := append(append([]string(nil), tc.prefix...), flagArg)
					root := NewRootCommand()
					root.SilenceUsage = true
					root.SilenceErrors = true
					root.SetOut(io.Discard)
					root.SetErr(io.Discard)
					root.SetArgs(execArgs)
					if err := root.Execute(); err == nil {
						t.Fatalf("%s: expected Execute error for %v, got nil", tc.name, execArgs)
					} else if !strings.Contains(err.Error(), "unknown flag: --blame-date") {
						t.Errorf("%s: expected unknown flag error from Execute for %v, got %q", tc.name, execArgs, err.Error())
					}
				})
			}
		})
	}
}

func TestResolveExcludePatterns(t *testing.T) {
	if DefaultIgnoreFileName != ".git-dirstat-ignore" {
		t.Fatalf("DefaultIgnoreFileName = %q, want %q", DefaultIgnoreFileName, ".git-dirstat-ignore")
	}

	assertInputError := func(t *testing.T, err error, wantSubstr string) {
		t.Helper()
		if err == nil {
			t.Fatalf("expected ExitCode 2 error containing %q, got nil", wantSubstr)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError with code 2, got %v", err)
		}
		if !strings.Contains(err.Error(), wantSubstr) {
			t.Errorf("error = %q, want substring %q", err.Error(), wantSubstr)
		}
	}

	t.Run("missing default ignore file returns existing exclude unchanged", func(t *testing.T) {
		repoRoot := t.TempDir()

		cmd := NewRootCommand()
		gotNil, err := resolveExcludePatterns(cmd, repoRoot, nil)
		if err != nil {
			t.Fatalf("unexpected error with nil exclude: %v", err)
		}
		if gotNil != nil {
			t.Errorf("got %v, want nil", gotNil)
		}

		existing := []string{"*.tmp", "dist/**"}
		got, err := resolveExcludePatterns(cmd, repoRoot, existing)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(got, existing) {
			t.Errorf("got %v, want %v", got, existing)
		}
	})

	t.Run("loads comments blank lines and whitespace and merges with existing", func(t *testing.T) {
		repoRoot := t.TempDir()
		content := "\n# Leading comment\n   \t  vendor/**  \r\n\t*.log\t\n  # Indented comment\n\nbuild/**\n"
		if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte(content), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}

		existing := []string{"*.tmp"}
		got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, existing)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"   \t  vendor/**", "\t*.log\t", "  # Indented comment", "build/**", "*.tmp"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("loads patterns when existing exclude is nil", func(t *testing.T) {
		repoRoot := t.TempDir()
		if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte("vendor/**\n*.gen.go\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}

		got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"vendor/**", "*.gen.go"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("does not mutate caller backing slice when merging", func(t *testing.T) {
		repoRoot := t.TempDir()
		if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte("vendor/**\n*.log\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}

		backing := make([]string, 2, 10)
		backing[0] = "*.tmp"
		backing[1] = "*.bak"
		fullView := backing[:4]
		fullView[2] = "SENTINEL_2"
		fullView[3] = "SENTINEL_3"

		got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, backing[:2])
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"vendor/**", "*.log", "*.tmp", "*.bak"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
		wantBacking := []string{"*.tmp", "*.bak", "SENTINEL_2", "SENTINEL_3"}
		if !reflect.DeepEqual(fullView, wantBacking) {
			t.Errorf("caller backing slice mutated: got %v, want %v", fullView, wantBacking)
		}
	})

	t.Run("empty and comments-only files return existing exclude unchanged", func(t *testing.T) {
		cases := []struct {
			name    string
			content string
		}{
			{name: "empty file", content: ""},
			{name: "ascii spaces only", content: "   \n  \r\n"},
			{name: "column-0 comments only", content: "# comment 1\n\n# comment 3\n"},
		}
		existing := []string{"*.tmp"}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				repoRoot := t.TempDir()
				if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte(tc.content), 0644); err != nil {
					t.Fatalf("failed to write ignore file: %v", err)
				}
				got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, existing)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !reflect.DeepEqual(got, existing) {
					t.Errorf("got %v, want %v", got, existing)
				}
			})
		}
	})

	t.Run("tab-only and indented hash lines are preserved per gitignore rules", func(t *testing.T) {
		cases := []struct {
			name    string
			content string
			want    []string
		}{
			{name: "tab line preserved", content: "   \n\t\r\n  ", want: []string{"\t", "*.tmp"}},
			{name: "indented comment preserved", content: "# comment 1\n  # comment 2\n\n# comment 3\n", want: []string{"  # comment 2", "*.tmp"}},
		}
		existing := []string{"*.tmp"}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				repoRoot := t.TempDir()
				if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte(tc.content), 0644); err != nil {
					t.Fatalf("failed to write ignore file: %v", err)
				}
				got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, existing)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("got %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("directory named .git-dirstat-ignore returns ExitCode 2", func(t *testing.T) {
		repoRoot := t.TempDir()
		ignorePath := filepath.Join(repoRoot, DefaultIgnoreFileName)
		if err := os.Mkdir(ignorePath, 0755); err != nil {
			t.Fatalf("failed to mkdir ignore path: %v", err)
		}

		_, err := resolveExcludePatterns(NewRootCommand(), repoRoot, []string{"*.tmp"})
		assertInputError(t, err, "failed to read default exclude file")
		if !strings.Contains(err.Error(), ignorePath) {
			t.Errorf("error = %q, expected path %q", err.Error(), ignorePath)
		}
	})

	t.Run("unreadable .git-dirstat-ignore returns ExitCode 2", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping permission test when running as root")
		}
		repoRoot := t.TempDir()
		ignorePath := filepath.Join(repoRoot, DefaultIgnoreFileName)
		if err := os.WriteFile(ignorePath, []byte("vendor/**\n"), 0000); err != nil {
			t.Fatalf("failed to write unreadable ignore file: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(ignorePath, 0644) })

		_, err := resolveExcludePatterns(NewRootCommand(), repoRoot, []string{"*.tmp"})
		assertInputError(t, err, "failed to read default exclude file")
		if !strings.Contains(err.Error(), ignorePath) {
			t.Errorf("error = %q, expected path %q", err.Error(), ignorePath)
		}
	})

	t.Run("dangling symlink .git-dirstat-ignore is silently skipped", func(t *testing.T) {
		repoRoot := t.TempDir()
		linkPath := filepath.Join(repoRoot, DefaultIgnoreFileName)
		if err := os.Symlink(filepath.Join(repoRoot, "does-not-exist"), linkPath); err != nil {
			t.Fatalf("failed to create dangling symlink: %v", err)
		}

		existing := []string{"*.tmp"}
		got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, existing)
		if err != nil {
			t.Fatalf("expected dangling symlink to be silently skipped, got error: %v", err)
		}
		if !reflect.DeepEqual(got, existing) {
			t.Errorf("got %v, want %v", got, existing)
		}
	})

	t.Run("valid symlink .git-dirstat-ignore loads target patterns", func(t *testing.T) {
		repoRoot := t.TempDir()
		targetDir := t.TempDir()
		targetFile := filepath.Join(targetDir, "shared.ignore")
		if err := os.WriteFile(targetFile, []byte("# shared\ngenerated/**\n*.pb.go\n"), 0644); err != nil {
			t.Fatalf("failed to write symlink target: %v", err)
		}
		linkPath := filepath.Join(repoRoot, DefaultIgnoreFileName)
		if err := os.Symlink(targetFile, linkPath); err != nil {
			t.Fatalf("failed to create symlink: %v", err)
		}

		got, err := resolveExcludePatterns(NewRootCommand(), repoRoot, []string{"*.tmp"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"generated/**", "*.pb.go", "*.tmp"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("symlink to directory .git-dirstat-ignore returns ExitCode 2", func(t *testing.T) {
		repoRoot := t.TempDir()
		targetDir := t.TempDir()
		linkPath := filepath.Join(repoRoot, DefaultIgnoreFileName)
		if err := os.Symlink(targetDir, linkPath); err != nil {
			t.Fatalf("failed to create symlink to dir: %v", err)
		}

		_, err := resolveExcludePatterns(NewRootCommand(), repoRoot, nil)
		assertInputError(t, err, "failed to read default exclude file")
	})

	t.Run("minimal command without exclude flags loads default ignore without panic", func(t *testing.T) {
		repoRoot := t.TempDir()
		if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte("vendor/**\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}

		minimal := &cobra.Command{Use: "minimal"}
		if minimal.Flags().Lookup("exclude-from") != nil {
			t.Fatalf("minimal command should not define exclude-from flag")
		}

		got, err := resolveExcludePatterns(minimal, repoRoot, []string{"*.tmp"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"vendor/**", "*.tmp"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("explicit --exclude-from suppresses auto-loading even for invalid default ignore", func(t *testing.T) {
		ignoreStates := []struct {
			name  string
			setup func(t *testing.T, repoRoot string)
		}{
			{
				name: "valid file",
				setup: func(t *testing.T, repoRoot string) {
					if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte("vendor/**\n"), 0644); err != nil {
						t.Fatalf("failed to write ignore file: %v", err)
					}
				},
			},
			{
				name: "directory",
				setup: func(t *testing.T, repoRoot string) {
					if err := os.Mkdir(filepath.Join(repoRoot, DefaultIgnoreFileName), 0755); err != nil {
						t.Fatalf("failed to mkdir ignore path: %v", err)
					}
				},
			},
			{
				name: "unreadable file",
				setup: func(t *testing.T, repoRoot string) {
					if os.Geteuid() == 0 {
						t.Skip("skipping permission test when running as root")
					}
					p := filepath.Join(repoRoot, DefaultIgnoreFileName)
					if err := os.WriteFile(p, []byte("vendor/**\n"), 0000); err != nil {
						t.Fatalf("failed to write unreadable ignore file: %v", err)
					}
					t.Cleanup(func() { _ = os.Chmod(p, 0644) })
				},
			},
		}

		for _, state := range ignoreStates {
			t.Run(state.name, func(t *testing.T) {
				repoRoot := t.TempDir()
				state.setup(t, repoRoot)

				cmd := NewRootCommand()
				if err := cmd.ParseFlags([]string{"--exclude-from", "explicit.ignore"}); err != nil {
					t.Fatalf("ParseFlags failed: %v", err)
				}
				existing := []string{"*.tmp", "docs/**"}
				got, err := resolveExcludePatterns(cmd, repoRoot, existing)
				if err != nil {
					t.Fatalf("expected explicit --exclude-from to bypass default ignore file, got error: %v", err)
				}
				if !reflect.DeepEqual(got, existing) {
					t.Errorf("got %v, want %v", got, existing)
				}
			})
		}
	})

	t.Run("production command builders", func(t *testing.T) {
		builders := []struct {
			name string
			new  func() *cobra.Command
		}{
			{name: "root", new: NewRootCommand},
			{name: "tui", new: NewTUICommand},
			{name: "churn", new: NewChurnCommand},
		}

		for _, b := range builders {
			t.Run(b.name, func(t *testing.T) {
				t.Run("auto-loads and merges with -e", func(t *testing.T) {
					repoRoot := t.TempDir()
					if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte("# comment\nvendor/**\n*.log\n"), 0644); err != nil {
						t.Fatalf("failed to write ignore file: %v", err)
					}

					cmd := b.new()
					if err := cmd.ParseFlags([]string{"-e", "*.tmp"}); err != nil {
						t.Fatalf("ParseFlags failed: %v", err)
					}
					exclude, err := cmd.Flags().GetStringArray("exclude")
					if err != nil {
						t.Fatalf("GetStringArray(exclude) failed: %v", err)
					}
					got, err := resolveExcludePatterns(cmd, repoRoot, exclude)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					want := []string{"vendor/**", "*.log", "*.tmp"}
					if !reflect.DeepEqual(got, want) {
						t.Errorf("got %v, want %v", got, want)
					}
				})

				t.Run("explicit --exclude-from suppresses default ignore", func(t *testing.T) {
					repoRoot := t.TempDir()
					if err := os.WriteFile(filepath.Join(repoRoot, DefaultIgnoreFileName), []byte("vendor/**\n"), 0644); err != nil {
						t.Fatalf("failed to write ignore file: %v", err)
					}

					cmd := b.new()
					if err := cmd.ParseFlags([]string{"--exclude-from", "custom.ignore", "-e", "*.tmp"}); err != nil {
						t.Fatalf("ParseFlags failed: %v", err)
					}
					exclude, err := cmd.Flags().GetStringArray("exclude")
					if err != nil {
						t.Fatalf("GetStringArray(exclude) failed: %v", err)
					}
					got, err := resolveExcludePatterns(cmd, repoRoot, exclude)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					want := []string{"*.tmp"}
					if !reflect.DeepEqual(got, want) {
						t.Errorf("got %v, want %v", got, want)
					}
				})

				t.Run("directory default ignore returns ExitCode 2", func(t *testing.T) {
					repoRoot := t.TempDir()
					if err := os.Mkdir(filepath.Join(repoRoot, DefaultIgnoreFileName), 0755); err != nil {
						t.Fatalf("failed to mkdir ignore path: %v", err)
					}

					_, err := resolveExcludePatterns(b.new(), repoRoot, nil)
					assertInputError(t, err, "failed to read default exclude file")
				})

				t.Run("empty repoRoot returns exclude unchanged", func(t *testing.T) {
					existing := []string{"*.tmp"}
					got, err := resolveExcludePatterns(b.new(), "", existing)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if !reflect.DeepEqual(got, existing) {
						t.Errorf("got %v, want %v", got, existing)
					}
				})
			})
		}
	})
}

func TestParseAndValidateChurn_ExcludeOrdering(t *testing.T) {
	tempDir := t.TempDir()
	file1 := filepath.Join(tempDir, ".ignore1")
	file2 := filepath.Join(tempDir, ".ignore2")

	if err := os.WriteFile(file1, []byte("# from file1\nvendor/\n*.log\n"), 0644); err != nil {
		t.Fatalf("failed to write file1: %v", err)
	}
	if err := os.WriteFile(file2, []byte("build/\n"), 0644); err != nil {
		t.Fatalf("failed to write file2: %v", err)
	}

	churnCmd := NewChurnCommand()
	args := []string{
		"--exclude-from", file1,
		"--exclude-from", file2,
		"-e", "!vendor/keep.go",
		"-e", "*.tmp",
	}
	if err := churnCmd.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags failed: %v", err)
	}

	cfg, err := parseAndValidateChurn(churnCmd, churnCmd.Flags().Args())
	if err != nil {
		t.Fatalf("parseAndValidateChurn failed: %v", err)
	}

	want := []string{"vendor/", "*.log", "build/", "!vendor/keep.go", "*.tmp"}
	if !reflect.DeepEqual(cfg.Exclude, want) {
		t.Errorf("got Exclude %v, want %v", cfg.Exclude, want)
	}

	pf := filter.NewPathFilter("", cfg.Exclude)
	if pf.IsExcluded("vendor/keep.go") {
		t.Errorf("expected CLI -e '!vendor/keep.go' to override file-based vendor/ exclusion")
	}
	if !pf.IsExcluded("vendor/drop.go") {
		t.Errorf("expected vendor/drop.go to stay excluded")
	}
	if !pf.IsExcluded("build/out.js") {
		t.Errorf("expected build/out.js to be excluded by second --exclude-from")
	}
	if !pf.IsExcluded("cache.tmp") {
		t.Errorf("expected cache.tmp to be excluded by CLI -e")
	}

	t.Run("reversed repeatable --exclude-from preserves flag order before CLI -e", func(t *testing.T) {
		revCmd := NewChurnCommand()
		revArgs := []string{
			"--exclude-from", file2,
			"--exclude-from", file1,
			"-e", "*.tmp",
		}
		if err := revCmd.ParseFlags(revArgs); err != nil {
			t.Fatalf("ParseFlags failed: %v", err)
		}
		revCfg, err := parseAndValidateChurn(revCmd, revCmd.Flags().Args())
		if err != nil {
			t.Fatalf("parseAndValidateChurn failed: %v", err)
		}
		wantRev := []string{"build/", "vendor/", "*.log", "*.tmp"}
		if !reflect.DeepEqual(revCfg.Exclude, wantRev) {
			t.Errorf("got Exclude %v, want %v", revCfg.Exclude, wantRev)
		}
	})

	t.Run("default empty exclude slice is non-nil", func(t *testing.T) {
		emptyCmd := NewChurnCommand()
		emptyCfg, err := parseAndValidateChurn(emptyCmd, nil)
		if err != nil {
			t.Fatalf("parseAndValidateChurn failed: %v", err)
		}
		if emptyCfg.Exclude == nil || len(emptyCfg.Exclude) != 0 {
			t.Errorf("got Exclude %#v, want empty non-nil slice", emptyCfg.Exclude)
		}
	})
}

func TestExcludeFileFlagRemoved(t *testing.T) {
	commands := []struct {
		name string
		new  func() *cobra.Command
		args []string
	}{
		{name: "root", new: NewRootCommand, args: []string{"--exclude-file", "ignore.txt"}},
		{name: "tui", new: NewTUICommand, args: []string{"tui", "--exclude-file", "ignore.txt"}},
		{name: "churn", new: NewChurnCommand, args: []string{"churn", "--exclude-file", "ignore.txt"}},
	}

	for _, tc := range commands {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.new()
			if c.Flags().Lookup("exclude-file") != nil {
				t.Errorf("%s command should not register --exclude-file flag", tc.name)
			}
			if c.Flags().Lookup("exclude-from") == nil {
				t.Errorf("%s command should register --exclude-from flag", tc.name)
			}

			if err := c.ParseFlags([]string{"--exclude-file", "ignore.txt"}); err == nil {
				t.Fatalf("%s: expected ParseFlags error for --exclude-file, got nil", tc.name)
			} else if !strings.Contains(err.Error(), "unknown flag: --exclude-file") {
				t.Errorf("%s: expected unknown flag error, got %q", tc.name, err.Error())
			}

			root := NewRootCommand()
			root.SilenceUsage = true
			root.SilenceErrors = true
			root.SetOut(io.Discard)
			root.SetErr(io.Discard)
			root.SetArgs(tc.args)
			if err := root.Execute(); err == nil {
				t.Fatalf("%s: expected Execute error for %v, got nil", tc.name, tc.args)
			} else if !strings.Contains(err.Error(), "unknown flag: --exclude-file") {
				t.Errorf("%s: expected unknown flag error from Execute, got %q", tc.name, err.Error())
			}
		})
	}
}

func TestParseAndValidate_IgnoreAllSpace(t *testing.T) {
	t.Run("root and tui commands", func(t *testing.T) {
		commands := []struct {
			name string
			new  func() *cobra.Command
		}{
			{name: "root", new: NewRootCommand},
			{name: "tui", new: NewTUICommand},
		}
		cases := []struct {
			name string
			args []string
			want bool
		}{
			{name: "default false", args: nil, want: false},
			{name: "short -w", args: []string{"-w"}, want: true},
			{name: "long --ignore-all-space", args: []string{"--ignore-all-space"}, want: true},
			{name: "explicit --ignore-all-space=false", args: []string{"--ignore-all-space=false"}, want: false},
			{name: "combined with -d 2 and -r", args: []string{"-d", "2", "-w", "-r"}, want: true},
		}

		for _, cmdInfo := range commands {
			t.Run(cmdInfo.name, func(t *testing.T) {
				defCmd := cmdInfo.new()
				flag := defCmd.Flags().Lookup("ignore-all-space")
				if flag == nil {
					t.Fatalf("%s missing --ignore-all-space flag", cmdInfo.name)
				}
				if flag.DefValue != "false" {
					t.Errorf("%s --ignore-all-space default = %q, want %q", cmdInfo.name, flag.DefValue, "false")
				}
				if sh := defCmd.Flags().ShorthandLookup("w"); sh == nil || sh.Name != "ignore-all-space" {
					t.Fatalf("%s shorthand -w = %+v, want ignore-all-space", cmdInfo.name, sh)
				}

				for _, tc := range cases {
					t.Run(tc.name, func(t *testing.T) {
						c := cmdInfo.new()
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
			})
		}
	})

	t.Run("minimal command without ignore-all-space safely defaults false", func(t *testing.T) {
		minimal := &cobra.Command{Use: "minimal"}
		minimal.Flags().IntP("depth", "d", 1, "Depth")
		minimal.Flags().StringP("sort", "s", "added", "Sort field")
		if minimal.Flags().Lookup("ignore-all-space") != nil {
			t.Fatalf("minimal command should not define ignore-all-space flag")
		}

		cfg, err := ParseAndValidate(minimal, nil)
		if err != nil {
			t.Fatalf("ParseAndValidate() unexpected error: %v", err)
		}
		if cfg.IgnoreWhitespace {
			t.Errorf("IgnoreWhitespace = true, want false")
		}
	})

	t.Run("root --tree -w sets both Tree and IgnoreWhitespace", func(t *testing.T) {
		c := NewRootCommand()
		if err := c.ParseFlags([]string{"--tree", "-w"}); err != nil {
			t.Fatalf("ParseFlags: %v", err)
		}
		cfg, err := ParseAndValidate(c, c.Flags().Args())
		if err != nil {
			t.Fatalf("ParseAndValidate: %v", err)
		}
		if !cfg.Tree || !cfg.IgnoreWhitespace || cfg.Format != model.FormatTree {
			t.Errorf("got Tree=%v IgnoreWhitespace=%v Format=%q, want true/true/tree", cfg.Tree, cfg.IgnoreWhitespace, cfg.Format)
		}
	})
}

func TestParseAndValidate_Thresholds(t *testing.T) {
	t.Run("root command registers flags with default 0", func(t *testing.T) {
		c := NewRootCommand()
		for _, name := range []string{"min-percent", "min-lines"} {
			flag := c.Flags().Lookup(name)
			if flag == nil {
				t.Fatalf("root command missing --%s flag", name)
			}
			if flag.DefValue != "0" {
				t.Errorf("--%s default = %q, want %q", name, flag.DefValue, "0")
			}
		}
	})

	t.Run("valid threshold values", func(t *testing.T) {
		cases := []struct {
			name        string
			args        []string
			wantPercent float64
			wantLines   int
		}{
			{name: "defaults", args: nil, wantPercent: 0, wantLines: 0},
			{name: "explicit zero", args: []string{"--min-percent", "0", "--min-lines", "0"}, wantPercent: 0, wantLines: 0},
			{name: "decimal min-percent", args: []string{"--min-percent", "1.14"}, wantPercent: 1.14, wantLines: 0},
			{name: "max min-percent", args: []string{"--min-percent", "100"}, wantPercent: 100, wantLines: 0},
			{name: "positive min-lines", args: []string{"--min-lines", "42"}, wantPercent: 0, wantLines: 42},
			{name: "combined", args: []string{"--min-percent", "5.5", "--min-lines", "10"}, wantPercent: 5.5, wantLines: 10},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				c := NewRootCommand()
				if err := c.ParseFlags(tc.args); err != nil {
					t.Fatalf("ParseFlags(%v): %v", tc.args, err)
				}
				cfg, err := ParseAndValidate(c, c.Flags().Args())
				if err != nil {
					t.Fatalf("ParseAndValidate(%v): %v", tc.args, err)
				}
				if cfg.MinPercent != tc.wantPercent || cfg.MinLines != tc.wantLines {
					t.Errorf("got MinPercent=%v MinLines=%d, want %v/%d", cfg.MinPercent, cfg.MinLines, tc.wantPercent, tc.wantLines)
				}
			})
		}
	})

	t.Run("invalid threshold values return exit code 2", func(t *testing.T) {
		cases := []struct {
			name       string
			args       []string
			wantSubstr string
		}{
			{name: "negative min-percent", args: []string{"--min-percent", "-0.1"}, wantSubstr: "--min-percent must be between 0 and 100"},
			{name: "min-percent over 100", args: []string{"--min-percent", "100.1"}, wantSubstr: "--min-percent must be between 0 and 100"},
			{name: "min-percent NaN", args: []string{"--min-percent", "NaN"}, wantSubstr: "--min-percent must be between 0 and 100"},
			{name: "min-percent +Inf", args: []string{"--min-percent", "+Inf"}, wantSubstr: "--min-percent must be between 0 and 100"},
			{name: "min-percent -Inf", args: []string{"--min-percent", "-Inf"}, wantSubstr: "--min-percent must be between 0 and 100"},
			{name: "negative min-lines", args: []string{"--min-lines", "-1"}, wantSubstr: "--min-lines must be greater than or equal to 0"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				c := NewRootCommand()
				if err := c.ParseFlags(tc.args); err != nil {
					t.Fatalf("ParseFlags(%v): %v", tc.args, err)
				}
				_, err := ParseAndValidate(c, c.Flags().Args())
				if err == nil {
					t.Fatalf("expected ExitCode 2 error for %v, got nil", tc.args)
				}
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 2 {
					t.Fatalf("expected ExitCodeError(2), got %v", err)
				}
				if !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Errorf("error %q missing %q", err.Error(), tc.wantSubstr)
				}
			})
		}
	})

	t.Run("minimal command without threshold flags defaults to 0", func(t *testing.T) {
		minimal := &cobra.Command{Use: "minimal"}
		minimal.Flags().IntP("depth", "d", 1, "Depth")
		minimal.Flags().StringP("sort", "s", "added", "Sort field")
		if minimal.Flags().Lookup("min-percent") != nil || minimal.Flags().Lookup("min-lines") != nil {
			t.Fatal("minimal command should not define threshold flags")
		}

		cfg, err := ParseAndValidate(minimal, nil)
		if err != nil {
			t.Fatalf("ParseAndValidate() unexpected error: %v", err)
		}
		if cfg.MinPercent != 0 || cfg.MinLines != 0 {
			t.Errorf("got MinPercent=%v MinLines=%d, want 0/0", cfg.MinPercent, cfg.MinLines)
		}
	})

	t.Run("parseThresholdFlags rejects mismatched flag types with exit code 2", func(t *testing.T) {
		badFloat := &cobra.Command{Use: "bad-float"}
		badFloat.Flags().String("min-percent", "not-a-float", "")
		if _, _, err := parseThresholdFlags(badFloat); err == nil {
			t.Fatal("expected error for wrong min-percent type")
		} else {
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 || !strings.Contains(err.Error(), "invalid --min-percent flag") {
				t.Errorf("unexpected error: %v", err)
			}
		}

		badInt := &cobra.Command{Use: "bad-int"}
		badInt.Flags().String("min-lines", "not-an-int", "")
		if _, _, err := parseThresholdFlags(badInt); err == nil {
			t.Fatal("expected error for wrong min-lines type")
		} else {
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 || !strings.Contains(err.Error(), "invalid --min-lines flag") {
				t.Errorf("unexpected error: %v", err)
			}
		}
	})
}

func TestSplitCommitRange(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		wantLeft     string
		wantRight    string
		wantThreeDot bool
		wantErr      bool
	}{
		{name: "two-dot both sides", input: "a..b", wantLeft: "a", wantRight: "b", wantThreeDot: false},
		{name: "three-dot both sides", input: "a...b", wantLeft: "a", wantRight: "b", wantThreeDot: true},
		{name: "two-dot missing left", input: "..b", wantLeft: "", wantRight: "b", wantThreeDot: false},
		{name: "two-dot missing right", input: "a..", wantLeft: "a", wantRight: "", wantThreeDot: false},
		{name: "two-dot bare", input: "..", wantLeft: "", wantRight: "", wantThreeDot: false},
		{name: "three-dot bare", input: "...", wantLeft: "", wantRight: "", wantThreeDot: true},
		{name: "four dots malformed", input: "a....b", wantErr: true},
		{name: "two two-dot separators", input: "a..b..c", wantErr: true},
		{name: "two three-dot separators", input: "a...b...c", wantErr: true},
		{name: "mixed two then three", input: "a..b...c", wantErr: true},
		{name: "mixed three then two", input: "a...b..c", wantErr: true},
		{name: "mixed three then trailing two", input: "a...b..", wantErr: true},
		{name: "mixed leading two then three", input: "..a...b", wantErr: true},
		{name: "no dot input", input: "abc", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			left, right, isThreeDot, err := splitCommitRange(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("splitCommitRange(%q) expected error, got (%q, %q, %v)", tc.input, left, right, isThreeDot)
				}
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 2 {
					t.Errorf("splitCommitRange(%q) expected ExitCodeError(2), got %v", tc.input, err)
				}
				if !strings.Contains(err.Error(), "malformed range notation") {
					t.Errorf("splitCommitRange(%q) error = %q, want substring %q", tc.input, err.Error(), "malformed range notation")
				}
				return
			}
			if err != nil {
				t.Fatalf("splitCommitRange(%q) unexpected error: %v", tc.input, err)
			}
			if left != tc.wantLeft || right != tc.wantRight || isThreeDot != tc.wantThreeDot {
				t.Errorf("splitCommitRange(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.input, left, right, isThreeDot, tc.wantLeft, tc.wantRight, tc.wantThreeDot)
			}
		})
	}
}

func TestParsePositionalAndTarget(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCommit []string
		wantTarget string
		wantErr    string
	}{
		{
			name:       "default dot",
			args:       nil,
			wantCommit: []string{},
			wantTarget: ".",
		},
		{
			name:       "explicit empty target preserved",
			args:       []string{"-t", ""},
			wantCommit: []string{},
			wantTarget: "",
		},
		{
			name:       "dash target only",
			args:       []string{"--", "pkg/"},
			wantCommit: []string{},
			wantTarget: "pkg/",
		},
		{
			name:       "commit and dash target",
			args:       []string{"HEAD", "--", "pkg/"},
			wantCommit: []string{"HEAD"},
			wantTarget: "pkg/",
		},
		{
			name:    "multiple paths after dash",
			args:    []string{"--", "pkg/", "cmd/"},
			wantErr: "only one target path can be specified after '--'",
		},
		{
			name:    "conflict non-empty -t and dash target",
			args:    []string{"-t", "src/", "--", "pkg/"},
			wantErr: "cannot specify both -t/--target and '-- <target-path>'",
		},
		{
			name:    "conflict empty -t and dash target",
			args:    []string{"-t", "", "--", "pkg/"},
			wantErr: "cannot specify both -t/--target and '-- <target-path>'",
		},
		{
			name:       "dash with zero post-dash args",
			args:       []string{"--"},
			wantCommit: []string{},
			wantTarget: ".",
		},
		{
			name:       "commit and dash with zero post-dash args",
			args:       []string{"HEAD", "--"},
			wantCommit: []string{"HEAD"},
			wantTarget: ".",
		},
		{
			name:       "target flag and dash with zero post-dash args",
			args:       []string{"-t", "sub/", "--"},
			wantCommit: []string{},
			wantTarget: "sub/",
		},
		{
			name:       "empty target flag and dash with zero post-dash args",
			args:       []string{"-t", "", "--"},
			wantCommit: []string{},
			wantTarget: "",
		},
	}

	assertErr := func(t *testing.T, err error, wantSubstr string) {
		t.Helper()
		if err == nil {
			t.Fatalf("expected ExitCodeError(2) containing %q, got nil", wantSubstr)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %v", err)
		}
		if !strings.Contains(err.Error(), wantSubstr) {
			t.Errorf("error = %q, want substring %q", err.Error(), wantSubstr)
		}
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Direct helper check.
			directCmd := newTestCmd()
			if err := directCmd.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags(%v): %v", tc.args, err)
			}
			gotCommits, gotTarget, directErr := parsePositionalAndTarget(directCmd, directCmd.Flags().Args())
			if tc.wantErr != "" {
				assertErr(t, directErr, tc.wantErr)
			} else {
				if directErr != nil {
					t.Fatalf("parsePositionalAndTarget(%v) unexpected error: %v", tc.args, directErr)
				}
				if !reflect.DeepEqual(gotCommits, tc.wantCommit) {
					t.Errorf("commitArgs = %v, want %v", gotCommits, tc.wantCommit)
				}
				if gotTarget != tc.wantTarget {
					t.Errorf("targetPath = %q, want %q", gotTarget, tc.wantTarget)
				}
			}

			// Parity via ParseAndValidate (root and tui commands).
			for _, sub := range []struct {
				name string
				new  func() *cobra.Command
			}{
				{name: "root", new: NewRootCommand},
				{name: "tui", new: NewTUICommand},
			} {
				c := sub.new()
				if err := c.ParseFlags(tc.args); err != nil {
					t.Fatalf("%s ParseFlags(%v): %v", sub.name, tc.args, err)
				}
				cfg, err := ParseAndValidate(c, c.Flags().Args())
				if tc.wantErr != "" {
					assertErr(t, err, tc.wantErr)
					continue
				}
				if err != nil {
					t.Fatalf("%s ParseAndValidate(%v) unexpected error: %v", sub.name, tc.args, err)
				}
				if cfg.TargetPath != tc.wantTarget {
					t.Errorf("%s TargetPath = %q, want %q", sub.name, cfg.TargetPath, tc.wantTarget)
				}
			}

			// Parity via parseAndValidateChurn.
			churnCmd := NewChurnCommand()
			if err := churnCmd.ParseFlags(tc.args); err != nil {
				t.Fatalf("churn ParseFlags(%v): %v", tc.args, err)
			}
			churnCfg, churnErr := parseAndValidateChurn(churnCmd, churnCmd.Flags().Args())
			if tc.wantErr != "" {
				assertErr(t, churnErr, tc.wantErr)
				return
			}
			if churnErr != nil {
				t.Fatalf("churn parseAndValidateChurn(%v) unexpected error: %v", tc.args, churnErr)
			}
			if churnCfg.TargetPath != tc.wantTarget {
				t.Errorf("churn TargetPath = %q, want %q", churnCfg.TargetPath, tc.wantTarget)
			}
			wantRange := ""
			if len(tc.wantCommit) == 1 {
				wantRange = tc.wantCommit[0]
			}
			if churnCfg.CommitRange != wantRange {
				t.Errorf("churn CommitRange = %q, want %q", churnCfg.CommitRange, wantRange)
			}
		})
	}
}

func TestParseDepthFlag(t *testing.T) {
	tests := []struct {
		name    string
		setup   func() *cobra.Command
		want    int
		wantErr string
	}{
		{
			name: "default 1",
			setup: func() *cobra.Command {
				c := &cobra.Command{Use: "t"}
				c.Flags().Int("depth", 1, "")
				return c
			},
			want: 1,
		},
		{
			name: "positive value",
			setup: func() *cobra.Command {
				c := &cobra.Command{Use: "t"}
				c.Flags().Int("depth", 4, "")
				return c
			},
			want: 4,
		},
		{
			name: "zero rejected",
			setup: func() *cobra.Command {
				c := &cobra.Command{Use: "t"}
				c.Flags().Int("depth", 0, "")
				return c
			},
			wantErr: "depth must be greater than or equal to 1, got 0",
		},
		{
			name: "negative rejected",
			setup: func() *cobra.Command {
				c := &cobra.Command{Use: "t"}
				c.Flags().Int("depth", -3, "")
				return c
			},
			wantErr: "depth must be greater than or equal to 1, got -3",
		},
		{
			name: "wrong flag type rejected",
			setup: func() *cobra.Command {
				c := &cobra.Command{Use: "t"}
				c.Flags().String("depth", "abc", "")
				return c
			},
			wantErr: "invalid depth flag",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseDepthFlag(tc.setup())
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected ExitCodeError(2), got nil")
				}
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 2 {
					t.Fatalf("expected ExitCodeError(2), got %v", err)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("parseDepthFlag() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestParseExcludeFlags(t *testing.T) {
	tempDir := t.TempDir()
	f1 := filepath.Join(tempDir, "ignore1")
	f2 := filepath.Join(tempDir, "ignore2")
	if err := os.WriteFile(f1, []byte("# comment\nvendor/\n*.log\n"), 0644); err != nil {
		t.Fatalf("write f1: %v", err)
	}
	if err := os.WriteFile(f2, []byte("dist/\n"), 0644); err != nil {
		t.Fatalf("write f2: %v", err)
	}

	t.Run("empty flags return empty non-nil slice", func(t *testing.T) {
		c := newTestCmd()
		got, err := parseExcludeFlags(c)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("got %#v, want empty non-nil slice", got)
		}
	})

	t.Run("exclude-from patterns precede CLI -e patterns in order", func(t *testing.T) {
		c := newTestCmd()
		if err := c.ParseFlags([]string{"--exclude-from", f1, "-e", "*.tmp", "--exclude-from", f2, "-e", "!vendor/keep.go"}); err != nil {
			t.Fatalf("ParseFlags: %v", err)
		}
		got, err := parseExcludeFlags(c)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"vendor/", "*.log", "dist/", "*.tmp", "!vendor/keep.go"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("missing exclude-from file returns exit code 2", func(t *testing.T) {
		c := newTestCmd()
		missing := filepath.Join(tempDir, "missing")
		if err := c.ParseFlags([]string{"--exclude-from", missing}); err != nil {
			t.Fatalf("ParseFlags: %v", err)
		}
		_, err := parseExcludeFlags(c)
		if err == nil {
			t.Fatal("expected error for missing exclude file, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %v", err)
		}
		if !strings.Contains(err.Error(), "failed to read exclude file") || !strings.Contains(err.Error(), missing) {
			t.Errorf("unexpected error message: %q", err.Error())
		}
	})

	t.Run("directory exclude-from returns exit code 2", func(t *testing.T) {
		c := newTestCmd()
		if err := c.ParseFlags([]string{"--exclude-from", tempDir}); err != nil {
			t.Fatalf("ParseFlags: %v", err)
		}
		_, err := parseExcludeFlags(c)
		if err == nil {
			t.Fatal("expected error for directory exclude-from, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected ExitCodeError(2), got %v", err)
		}
		if !strings.Contains(err.Error(), "failed to read exclude file") {
			t.Errorf("unexpected error message: %q", err.Error())
		}
	})
}
