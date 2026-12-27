package test

import (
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
