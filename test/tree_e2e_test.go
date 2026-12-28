package test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2E_TreeView(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)

	// Commit initial files
	c1 := commitFile(t, dir, "src/components/button.go", "package components\n// button line 1\n// button line 2\n", "Initial button")
	commitFile(t, dir, "src/components/modal.go", "package components\n// modal line 1\n", "Initial modal")
	c2 := commitFile(t, dir, "docs/readme.md", "# Docs\nDocumentation text\n", "Initial docs")

	t.Run("tree_flag_output", func(t *testing.T) {
		out, err := runCmdInDir(dir, c1+".."+c2, "--tree")
		if err != nil {
			t.Fatalf("unexpected error executing root command with --tree: %v", err)
		}

		if !strings.Contains(out, "Target: .") {
			t.Errorf("missing Target header in tree output:\n%s", out)
		}
		if !strings.Contains(out, "src/") {
			t.Errorf("missing src/ in tree output:\n%s", out)
		}
		if !strings.Contains(out, "docs/") {
			t.Errorf("missing docs/ in tree output:\n%s", out)
		}
		if !strings.Contains(out, "├── ") && !strings.Contains(out, "└── ") {
			t.Errorf("missing tree branch symbols in output:\n%s", out)
		}
	})

	t.Run("format_tree_output_with_stat", func(t *testing.T) {
		out, err := runCmdInDir(dir, c1+".."+c2, "-f", "tree", "--stat")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !strings.Contains(out, "Percent") || !strings.Contains(out, "Graph") {
			t.Errorf("expected Percent and Graph columns in output:\n%s", out)
		}
		if !strings.Contains(out, "%") {
			t.Errorf("expected percentage values in output:\n%s", out)
		}
	})

	t.Run("tree_with_depth_limit", func(t *testing.T) {
		out, err := runCmdInDir(dir, c1+".."+c2, "--tree", "-d", "1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !strings.Contains(out, "src/") {
			t.Errorf("expected src/ at depth 1:\n%s", out)
		}
		// components/ is depth 2, should NOT appear when depth=1
		if strings.Contains(out, "components/") {
			t.Errorf("components/ should be truncated by depth=1, but appeared in output:\n%s", out)
		}
	})

	t.Run("interactive_in_non_terminal_fails_gracefully", func(t *testing.T) {
		_, err := runCmdInDir(dir, "-i")
		if err == nil {
			t.Fatalf("expected error when running -i in non-terminal test environment")
		}
		if !strings.Contains(err.Error(), "non-terminal") {
			t.Errorf("unexpected error message: %v", err)
		}
	})
}

func TestE2E_TreeView_IgnoreAllSpace(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeFile("ws/only.txt", "alpha\nbeta\n")
	writeFile("mixed/app.go", "package mixed\n\tx := 1\ny := 2\n")
	writeFile("blank/notes.txt", "a\nb\n")
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "base")
	c1 := runTestGit(t, dir, "rev-parse", "HEAD")

	writeFile("ws/only.txt", "alpha   \n\tbeta\n")
	writeFile("mixed/app.go", "package mixed\n    x := 1\ny := 3\n")
	writeFile("blank/notes.txt", "a\n\nb\n")
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "changes")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	defaultOut, err := runCmdInDir(dir, c1+".."+c2, "--tree", "--no-color")
	if err != nil {
		t.Fatalf("tree default failed: %v\nOutput: %s", err, defaultOut)
	}
	for _, want := range []string{"ws/", "mixed/", "blank/"} {
		if !strings.Contains(defaultOut, want) {
			t.Errorf("default tree output missing %q:\n%s", want, defaultOut)
		}
	}

	for _, flag := range []string{"-w", "--ignore-all-space"} {
		t.Run(flag, func(t *testing.T) {
			out, err := runCmdInDir(dir, c1+".."+c2, "--tree", "--no-color", flag)
			if err != nil {
				t.Fatalf("tree %s failed: %v\nOutput: %s", flag, err, out)
			}
			if strings.Contains(out, "ws/") {
				t.Errorf("tree %s unexpectedly contains ws/:\n%s", flag, out)
			}
			if !strings.Contains(out, "mixed/") || !strings.Contains(out, "blank/") {
				t.Errorf("tree %s missing mixed/ or blank/:\n%s", flag, out)
			}
			if !strings.Contains(out, "Files: 2  Added: +2  Deleted: -1  Net: +1") {
				t.Errorf("tree %s unexpected summary line:\n%s", flag, out)
			}
			// Check that mixed/ counts only non-whitespace line (Files=1, Added=1, Deleted=1, Net=0),
			// and blank/ retains the blank-line addition (Files=1, Added=1, Deleted=0, Net=+1).
			foundMixedLine := false
			foundBlankLine := false
			for _, line := range strings.Split(out, "\n") {
				fields := strings.Fields(line)
				if strings.Contains(line, "mixed/") {
					foundMixedLine = true
					if len(fields) < 6 || fields[2] != "1" || fields[3] != "1" || fields[4] != "1" || fields[5] != "0" {
						t.Errorf("tree %s mixed/ row expected Files=1 Added=1 Deleted=1 Net=0, got: %q (fields=%v)\nfull output:\n%s", flag, line, fields, out)
					}
				}
				if strings.Contains(line, "blank/") {
					foundBlankLine = true
					if len(fields) < 6 || fields[2] != "1" || fields[3] != "1" || fields[4] != "0" || fields[5] != "+1" {
						t.Errorf("tree %s blank/ row expected Files=1 Added=1 Deleted=0 Net=+1, got: %q (fields=%v)\nfull output:\n%s", flag, line, fields, out)
					}
				}
			}
			if !foundMixedLine || !foundBlankLine {
				t.Errorf("tree %s missing mixed/ (%v) or blank/ (%v) row:\n%s", flag, foundMixedLine, foundBlankLine, out)
			}
		})
	}
}

func TestE2E_TreeView_ThresholdFilter(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")

	numberedLines := func(prefix string, n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "%s-%d\n", prefix, i)
		}
		return b.String()
	}
	writeBytes := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeBytes("keep/sub/main.go", []byte(numberedLines("old-main", 20)))
	writeBytes("mid/file.go", []byte(numberedLines("old-mid", 10)))
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "base")
	c1 := runTestGit(t, dir, "rev-parse", "HEAD")

	writeBytes("keep/sub/main.go", []byte(numberedLines("new-main", 40)))     // +40 -20 = 60 (60.0%)
	writeBytes("keep/sub/minor.go", []byte(numberedLines("minor", 2)))        // +2  -0  = 2  (2.0%)
	writeBytes("prune/deep/nested/tiny.go", []byte(numberedLines("tiny", 8))) // +8  -0  = 8  (8.0%)
	writeBytes("mid/file.go", []byte(numberedLines("new-mid", 20)))           // +20 -10 = 30 (30.0%)
	writeBytes("bin/data.bin", []byte{0x00, 0x01, 0x02, 0x00})                // binary: +0 -0 = 0
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "changes")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")
	rangeArg := c1 + ".." + c2
	wantSummary := "Files: 5  Added: +70  Deleted: -30  Net: +40"

	t.Run("tree_min_percent_prunes_empty_nested_dirs_and_preserves_summary", func(t *testing.T) {
		out, err := runCmdInDir(dir, rangeArg, "--tree", "--no-color", "-d", "4", "--percent", "--min-percent", "10")
		if err != nil {
			t.Fatalf("tree --min-percent failed: %v\nOutput: %s", err, out)
		}
		if !strings.Contains(out, wantSummary) {
			t.Errorf("missing preserved summary %q:\n%s", wantSummary, out)
		}
		for _, want := range []string{"keep/", "sub/", "main.go", "mid/", "file.go"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing surviving node %q:\n%s", want, out)
			}
		}
		for _, pruned := range []string{"minor.go", "prune/", "deep/", "nested/", "tiny.go", "bin/", "data.bin"} {
			if strings.Contains(out, pruned) {
				t.Errorf("expected %q to be pruned:\n%s", pruned, out)
			}
		}
		// Parent directory keep/ retains its original rolled-up stats (2 files, +42/-20, +22, 62.0%).
		foundKeep := false
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "keep/") {
				foundKeep = true
				fields := strings.Fields(line)
				if len(fields) < 7 || fields[2] != "2" || fields[3] != "42" || fields[4] != "20" || fields[5] != "+22" || fields[6] != "62.0%" {
					t.Errorf("keep/ row expected Files=2 Added=42 Deleted=20 Net=+22 Percent=62.0%%, got %q (fields=%v)\n%s", line, fields, out)
				}
			}
		}
		if !foundKeep {
			t.Errorf("missing keep/ row:\n%s", out)
		}
	})

	t.Run("tree_min_lines_prunes_small_and_binary", func(t *testing.T) {
		out, err := runCmdInDir(dir, rangeArg, "--tree", "--no-color", "-d", "4", "--min-lines", "20")
		if err != nil {
			t.Fatalf("tree --min-lines failed: %v\nOutput: %s", err, out)
		}
		if !strings.Contains(out, wantSummary) {
			t.Errorf("missing preserved summary %q:\n%s", wantSummary, out)
		}
		for _, want := range []string{"keep/", "sub/", "main.go", "mid/", "file.go"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing surviving node %q:\n%s", want, out)
			}
		}
		for _, pruned := range []string{"minor.go", "prune/", "deep/", "nested/", "tiny.go", "bin/", "data.bin"} {
			if strings.Contains(out, pruned) {
				t.Errorf("expected %q to be pruned:\n%s", pruned, out)
			}
		}
	})

	t.Run("tree_all_filtered_preserves_summary_header", func(t *testing.T) {
		out, err := runCmdInDir(dir, rangeArg, "--tree", "--no-color", "-d", "4", "--min-percent", "90")
		if err != nil {
			t.Fatalf("tree all-filtered failed: %v\nOutput: %s", err, out)
		}
		if !strings.Contains(out, "Target: .") || !strings.Contains(out, wantSummary) {
			t.Errorf("missing target or preserved summary:\n%s", out)
		}
		for _, pruned := range []string{"keep/", "mid/", "prune/", "bin/"} {
			if strings.Contains(out, pruned) {
				t.Errorf("expected all children pruned, found %q:\n%s", pruned, out)
			}
		}
	})
}
