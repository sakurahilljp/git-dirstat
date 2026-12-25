package test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/cmd"
	"github.com/sakurahilljp/git-dirstat/pkg/gitutil"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func setupTestRepo(t *testing.T) (string, *git.Repository) {
	t.Helper()
	dir, err := os.MkdirTemp("", "git-dirstat-e2e-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}

	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("failed to init repo: %v", err)
	}

	return dir, repo
}

func commitFile(t *testing.T, repo *git.Repository, dir, relPath, content string, msg string) plumbing.Hash {
	t.Helper()
	fullPath := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
		t.Fatalf("failed to mkdir: %v", err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}
	if _, err := wt.Add(relPath); err != nil {
		t.Fatalf("failed to add file: %v", err)
	}

	hash, err := wt.Commit(msg, &git.CommitOptions{
		Author: &object.Signature{
			Name:  "Test User",
			Email: "test@example.com",
			When:  time.Now(),
		},
	})
	if err != nil {
		t.Fatalf("failed to commit: %v", err)
	}
	return hash
}

func runCmdInDir(dir string, args ...string) (string, error) {
	origDir, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer func() { _ = os.Chdir(origDir) }()

	root := cmd.NewRootCommand()
	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetArgs(args)

	err := root.Execute()
	return outBuf.String(), err
}

func buildTestBinary(t *testing.T) string {
	t.Helper()
	binName := "git-dirstat"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "..")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, out)
	}
	return binPath
}

func runBinaryInDir(t *testing.T, binPath, dir string, args ...string) (string, string, int) {
	t.Helper()
	c := exec.Command(binPath, args...)
	c.Dir = dir
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("failed to execute test binary %s %v: %v", binPath, args, err)
	}
	return stdout.String(), stderr.String(), exitErr.ExitCode()
}

func TestE2E_Comprehensive(t *testing.T) {
	dir, repo := setupTestRepo(t)
	defer os.RemoveAll(dir)

	// Initial commit (c1) on main branch
	c1 := commitFile(t, repo, dir, "src/components/button.tsx", "line 1\nline 2\nline 3\n", "initial button")
	commitFile(t, repo, dir, "src/index.ts", "import button\n", "initial index")
	commitFile(t, repo, dir, "README.md", "# Project\n", "initial readme")
	_ = c1

	// Create branch "feature" from c1
	wt, _ := repo.Worktree()
	featureBranch := plumbing.NewBranchReferenceName("feature")
	headRef, _ := repo.Head()
	_ = repo.Storer.SetReference(plumbing.NewReferenceFromStrings(featureBranch.String(), headRef.Hash().String()))

	// On main: commit c2
	c2 := commitFile(t, repo, dir, "src/services/api.ts", "line 1\nline 2\n", "add service on main")

	// Checkout feature branch and commit c3
	_ = wt.Checkout(&git.CheckoutOptions{
		Branch: featureBranch,
	})
	c3 := commitFile(t, repo, dir, "src/components/modal.tsx", "modal 1\nmodal 2\nmodal 3\n", "add modal on feature")
	_ = c3

	// 1. Three-dot range (main...feature): common ancestor is c1. Diff c1 vs feature (c3).
	// Expect modal.tsx to be present in diff, but api.ts should NOT be present.
	t.Run("three-dot range", func(t *testing.T) {
		out, err := runCmdInDir(dir, c2.String()[:7]+"...feature", "-t", "src/", "-f", "json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse json: %v\nOutput: %s", err, out)
		}
		foundModal := false
		for _, e := range rep.Entries {
			if e.Path == "src/components/" {
				foundModal = true
			}
			if e.Path == "src/services/" {
				t.Errorf("src/services/ should not be present in feature PR diff")
			}
		}
		if !foundModal {
			t.Errorf("src/components/ not found in three-dot report: %+v", rep)
		}
	})

	// 2. Working tree diff (0 args)
	t.Run("working tree diff staged and unstaged", func(t *testing.T) {
		// Modify button.tsx without staging (unstaged change)
		btnPath := filepath.Join(dir, "src/components/button.tsx")
		_ = os.WriteFile(btnPath, []byte("line 1\nline 2 modified\nline 3\nline 4\n"), 0644)

		// Create a new file and stage it (staged change)
		stagedFile := filepath.Join(dir, "src/staged.ts")
		_ = os.WriteFile(stagedFile, []byte("export const a = 1;\n"), 0644)
		_, _ = wt.Add("src/staged.ts")

		// Create an untracked file (should be ignored)
		untrackedFile := filepath.Join(dir, "src/untracked.ts")
		_ = os.WriteFile(untrackedFile, []byte("untracked\n"), 0644)

		out, err := runCmdInDir(dir, "-t", "src/", "-f", "json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse json: %v\nOutput: %s", err, out)
		}

		// Untracked file must not affect root files count or files
		// button.tsx is in src/components/
		// staged.ts is root file in src/
		hasComponents := false
		hasRoot := false
		for _, e := range rep.Entries {
			if e.Path == "src/components/" {
				hasComponents = true
			}
			if e.IsRoot {
				hasRoot = true
				if e.Files != 1 { // only staged.ts, untracked ignored
					t.Errorf("expected 1 root file, got %d", e.Files)
				}
			}
		}
		if !hasComponents || !hasRoot {
			t.Errorf("expected components and root files in report: %+v", rep)
		}
	})

	// 3. Exclude pattern
	t.Run("exclude pattern", func(t *testing.T) {
		out, err := runCmdInDir(dir, "-t", "src/", "-e", "src/components/**", "-f", "json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var rep model.Report
		_ = json.Unmarshal([]byte(out), &rep)
		for _, e := range rep.Entries {
			if e.Path == "src/components/" {
				t.Errorf("src/components/ should have been excluded")
			}
		}
	})

	// 4. CSV & TSV Formats
	t.Run("csv format", func(t *testing.T) {
		out, err := runCmdInDir(dir, "-t", "src/", "-f", "csv")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasPrefix(out, "path,files,added,deleted,net\n") {
			t.Errorf("unexpected csv header: %s", out)
		}
	})

	// 5. User Input Error (Exit Code 2)
	t.Run("exit code 2 on invalid depth", func(t *testing.T) {
		_, err := runCmdInDir(dir, "--depth", "-1")
		if err == nil {
			t.Fatalf("expected error")
		}
		var exitErr *model.ExitCodeError
		if ok := (err != nil); ok {
			if ee, isEE := err.(*model.ExitCodeError); isEE {
				exitErr = ee
			}
		}
		if exitErr == nil || exitErr.Code != 2 {
			t.Errorf("expected exit code 2, got %v", err)
		}
	})

	t.Run("exit code 2 on negative workers", func(t *testing.T) {
		for _, tc := range []struct {
			args    []string
			wantMsg string
		}{
			{args: []string{"--workers", "-1"}, wantMsg: "workers must be non-negative, got -1"},
			{args: []string{"-W", "-100"}, wantMsg: "workers must be non-negative, got -100"},
		} {
			_, err := runCmdInDir(dir, tc.args...)
			if err == nil {
				t.Fatalf("args %v: expected error, got nil", tc.args)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Errorf("args %v: expected exit code 2, got %v", tc.args, err)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("args %v: error = %q, want substring %q", tc.args, err.Error(), tc.wantMsg)
			}
		}
	})

	// 6. Git / Runtime Error (Exit Code 1)
	t.Run("exit code 1 on missing commit", func(t *testing.T) {
		_, err := runCmdInDir(dir, "deadbeef1234567")
		if err == nil {
			t.Fatalf("expected error")
		}
		var exitErr *model.ExitCodeError
		if ee, isEE := err.(*model.ExitCodeError); isEE {
			exitErr = ee
		}
		if exitErr == nil || exitErr.Code != 1 {
			t.Errorf("expected exit code 1, got %v", err)
		}
	})

	// 7. Git Worktree Support
	t.Run("worktree support", func(t *testing.T) {
		wtDir := t.TempDir()
		wtGitDir := filepath.Join(dir, ".git", "worktrees", "wt-e2e")
		if err := os.MkdirAll(wtGitDir, 0755); err != nil {
			t.Fatalf("failed to mkdir worktree git dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0644); err != nil {
			t.Fatalf("failed to write worktree .git file: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0644); err != nil {
			t.Fatalf("failed to write commondir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wtGitDir, "gitdir"), []byte(filepath.Join(wtDir, ".git")+"\n"), 0644); err != nil {
			t.Fatalf("failed to write gitdir: %v", err)
		}
		headRef, err := repo.Head()
		if err != nil {
			t.Fatalf("failed to get head ref: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wtGitDir, "HEAD"), []byte("ref: "+headRef.Name().String()+"\n"), 0644); err != nil {
			t.Fatalf("failed to write HEAD: %v", err)
		}

		// Open repo from wtDir and checkout HEAD to populate the worktree
		wtCtx, err := gitutil.OpenRepository(wtDir)
		if err != nil {
			t.Fatalf("failed to open worktree repo: %v", err)
		}
		wtObj, err := wtCtx.Repo.Worktree()
		if err != nil {
			t.Fatalf("failed to get worktree: %v", err)
		}
		if err := wtObj.Checkout(&git.CheckoutOptions{Force: true}); err != nil {
			t.Fatalf("failed to checkout worktree: %v", err)
		}

		// Modify a tracked file in the worktree directory
		if err := os.WriteFile(filepath.Join(wtDir, "README.md"), []byte("# Project\nline 2\n"), 0644); err != nil {
			t.Fatalf("failed to write file in worktree: %v", err)
		}

		// Run git-dirstat inside worktree with JSON format
		out, err := runCmdInDir(wtDir, "-f", "json")
		if err != nil {
			t.Fatalf("runCmdInDir failed in worktree: %v", err)
		}

		var report model.Report
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("failed to parse json output: %v, out: %s", err, out)
		}
		if report.Summary.TotalFiles != 1 || report.Summary.TotalAdded != 1 {
			t.Errorf("expected 1 file with 1 insertion, got %+v", report.Summary)
		}
	})

	t.Run("exclude_from_file", func(t *testing.T) {
		ignoreFile := filepath.Join(dir, ".dirstatignore")
		ignoreContent := "# Ignore patterns\nsrc/components/**\n\n# Another comment\n"
		if err := os.WriteFile(ignoreFile, []byte(ignoreContent), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}
		defer os.Remove(ignoreFile)

		// Compare c1..feature with --exclude-from .dirstatignore
		out, err := runCmdInDir(dir, c1.String()[:7]+"..feature", "--exclude-from", ".dirstatignore", "-f", "json")
		if err != nil {
			t.Fatalf("runCmdInDir failed: %v", err)
		}

		var report model.Report
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("failed to unmarshal JSON: %v, output: %s", err, out)
		}

		// src/components/button.tsx should be excluded
		for _, e := range report.Entries {
			if strings.HasPrefix(e.Path, "src/components") {
				t.Errorf("expected src/components to be excluded, but found entry: %+v", e)
			}
		}

		// Test non-existent file produces error
		_, err = runCmdInDir(dir, "--exclude-from", "non_existent_ignore_file")
		if err == nil {
			t.Errorf("expected error for non-existent exclude-from file, got nil")
		}
	})

	t.Run("percent_graph_stat", func(t *testing.T) {
		// Test --percent flag
		rangeArg := c1.String()[:7] + "..feature"
		outPercent, err := runCmdInDir(dir, rangeArg, "--percent")
		if err != nil {
			t.Fatalf("runCmdInDir with --percent failed: %v", err)
		}
		if !strings.Contains(outPercent, "Percent") || !strings.Contains(outPercent, "%") {
			t.Errorf("expected Percent header and values in output:\n%s", outPercent)
		}
		if strings.Contains(outPercent, "Graph") {
			t.Errorf("did not expect Graph header in --percent only output:\n%s", outPercent)
		}

		// Test --graph flag
		outGraph, err := runCmdInDir(dir, rangeArg, "--graph")
		if err != nil {
			t.Fatalf("runCmdInDir with --graph failed: %v", err)
		}
		if !strings.Contains(outGraph, "Graph") {
			t.Errorf("expected Graph header in --graph output:\n%s", outGraph)
		}
		if strings.Contains(outGraph, "Percent") {
			t.Errorf("did not expect Percent header in --graph only output:\n%s", outGraph)
		}

		// Test --stat flag (enables both percent and graph)
		outStat, err := runCmdInDir(dir, rangeArg, "--stat")
		if err != nil {
			t.Fatalf("runCmdInDir with --stat failed: %v", err)
		}
		if !strings.Contains(outStat, "Percent") || !strings.Contains(outStat, "Graph") {
			t.Errorf("expected both Percent and Graph headers in --stat output:\n%s", outStat)
		}

		// Test CSV with --percent
		outCsv, err := runCmdInDir(dir, rangeArg, "-f", "csv", "--percent")
		if err != nil {
			t.Fatalf("runCmdInDir with CSV and --percent failed: %v", err)
		}
		csvLines := strings.Split(strings.TrimSpace(outCsv), "\n")
		if len(csvLines) == 0 || csvLines[0] != "path,files,added,deleted,net,percent" {
			t.Errorf("expected header with percent in CSV output, got: %s", outCsv)
		}
	})

	t.Run("markdown format", func(t *testing.T) {
		out, err := runCmdInDir(dir, "-t", "src/", "-f", "markdown")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "**Target:** `src/` (Depth: 1)") {
			t.Errorf("missing target line: %s", out)
		}
		if !strings.Contains(out, "| Directory | Files | Added | Deleted | Net |") {
			t.Errorf("missing headers: %s", out)
		}
	})

	t.Run("markdown format stat", func(t *testing.T) {
		out, err := runCmdInDir(dir, "-t", "src/", "-f", "md", "--stat")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "| Directory | Files | Added | Deleted | Net | Percent | Graph |") {
			t.Errorf("missing headers with stat: %s", out)
		}
	})
}

func TestE2E_AutoLoadIgnoreFile(t *testing.T) {
	dir, repo := setupTestRepo(t)
	defer os.RemoveAll(dir)

	c1 := commitFile(t, repo, dir, "README.md", "# Base\n", "base commit")
	commitFile(t, repo, dir, "src/app/main.go", "package app\nfunc main() {}\n", "add app")
	commitFile(t, repo, dir, "src/gen/generated.go", "package gen\nvar x = 1\n", "add gen")
	commitFile(t, repo, dir, "src/sub/keep.go", "package sub\nfunc keep() {}\n", "add sub keep")
	commitFile(t, repo, dir, "src/sub/skip.tmp", "temp line 1\n", "add sub tmp")
	commitFile(t, repo, dir, "vendor/lib/lib.go", "package lib\nfunc lib() {}\n", "add vendor lib")
	c2 := commitFile(t, repo, dir, "docs/guide/page.md", "# Guide\nline 2\n", "add docs guide")

	rangeArg := c1.String()[:7] + ".." + c2.String()[:7]
	subDir := filepath.Join(dir, "src", "sub")

	writeTempFile := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write %s: %v", path, err)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
	}

	writeExternalIgnore := func(t *testing.T, content string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "explicit.ignore")
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write explicit ignore file: %v", err)
		}
		return p
	}

	parseReportPaths := func(t *testing.T, out string) map[string]int {
		t.Helper()
		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse json: %v\nOutput: %s", err, out)
		}
		paths := make(map[string]int, len(rep.Entries))
		for _, e := range rep.Entries {
			paths[e.Path] = e.Files
		}
		return paths
	}

	t.Run("default working tree JSON auto-loads repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "# Auto ignore\nvendor/**  \n\nsrc/gen/**\n")

		files := []string{"src/app/main.go", "src/gen/generated.go", "vendor/lib/lib.go"}
		origContents := make(map[string][]byte, len(files))
		for _, rel := range files {
			full := filepath.Join(dir, rel)
			data, err := os.ReadFile(full)
			if err != nil {
				t.Fatalf("failed to read %s: %v", rel, err)
			}
			origContents[rel] = data
		}
		t.Cleanup(func() {
			for _, rel := range files {
				if err := os.WriteFile(filepath.Join(dir, rel), origContents[rel], 0644); err != nil {
					t.Errorf("failed to restore %s: %v", rel, err)
				}
			}
		})
		for _, rel := range files {
			updated := append(append([]byte(nil), origContents[rel]...), []byte("// edit\n")...)
			if err := os.WriteFile(filepath.Join(dir, rel), updated, 0644); err != nil {
				t.Fatalf("failed to modify %s: %v", rel, err)
			}
		}

		out, err := runCmdInDir(dir, "-d", "2", "-f", "json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		paths := parseReportPaths(t, out)
		if paths["src/app/"] != 1 {
			t.Errorf("expected src/app/ with 1 file, got entries: %v", paths)
		}
		if _, ok := paths["src/gen/"]; ok {
			t.Errorf("expected src/gen/ to be excluded, got entries: %v", paths)
		}
		if _, ok := paths["vendor/lib/"]; ok {
			t.Errorf("expected vendor/lib/ to be excluded, got entries: %v", paths)
		}
	})

	t.Run("table format auto-loads repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "# ignore vendor and gen\nvendor/**\nsrc/gen/**\n")

		out, err := runCmdInDir(dir, rangeArg, "-d", "2", "--no-color")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "src/app/") || !strings.Contains(out, "docs/guide/") {
			t.Errorf("expected src/app/ and docs/guide/ in table output:\n%s", out)
		}
		if strings.Contains(out, "vendor/lib/") || strings.Contains(out, "src/gen/") {
			t.Errorf("expected vendor/lib/ and src/gen/ to be excluded from table output:\n%s", out)
		}
	})

	t.Run("tree mode auto-loads repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\nsrc/gen/**\n")

		for _, flags := range [][]string{{"--tree"}, {"-f", "tree"}} {
			args := append([]string{rangeArg, "-d", "2", "--no-color"}, flags...)
			out, err := runCmdInDir(dir, args...)
			if err != nil {
				t.Fatalf("flags %v: unexpected error: %v", flags, err)
			}
			if !strings.Contains(out, "app/") || !strings.Contains(out, "guide/") {
				t.Errorf("flags %v: expected app/ and guide/ in tree output:\n%s", flags, out)
			}
			if strings.Contains(out, "vendor/") || strings.Contains(out, "gen/") {
				t.Errorf("flags %v: expected vendor/ and gen/ to be excluded from tree output:\n%s", flags, out)
			}
		}
	})

	t.Run("subdirectory run applies repo-root ignore only", func(t *testing.T) {
		t.Run("root ignore applied from subdirectory", func(t *testing.T) {
			writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\nsrc/gen/**\n")

			out, err := runCmdInDir(subDir, rangeArg, "-t", "../..", "-d", "2", "-f", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			paths := parseReportPaths(t, out)
			if _, ok := paths["vendor/lib/"]; ok {
				t.Errorf("expected vendor/lib/ to be excluded by root ignore, got: %v", paths)
			}
			if _, ok := paths["src/gen/"]; ok {
				t.Errorf("expected src/gen/ to be excluded by root ignore, got: %v", paths)
			}
			if paths["src/app/"] != 1 || paths["src/sub/"] != 2 {
				t.Errorf("expected src/app/ (1) and src/sub/ (2), got: %v", paths)
			}
		})

		t.Run("subdirectory ignore file alone is not loaded", func(t *testing.T) {
			writeTempFile(t, filepath.Join(subDir, cmd.DefaultIgnoreFileName), "src/app/**\n*.tmp\nkeep.go\n")

			out, err := runCmdInDir(subDir, rangeArg, "-t", "../..", "-d", "2", "-f", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			paths := parseReportPaths(t, out)
			if paths["src/app/"] != 1 || paths["src/sub/"] != 2 || paths["vendor/lib/"] != 1 {
				t.Errorf("expected subdirectory ignore file to be ignored, got: %v", paths)
			}
		})

		t.Run("when both root and subdirectory ignore files exist only root is loaded", func(t *testing.T) {
			writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\n")
			writeTempFile(t, filepath.Join(subDir, cmd.DefaultIgnoreFileName), "src/app/**\n*.tmp\nsrc/sub/**\n")

			out, err := runCmdInDir(subDir, rangeArg, "-t", "../..", "-d", "2", "-f", "json")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			paths := parseReportPaths(t, out)
			if _, ok := paths["vendor/lib/"]; ok {
				t.Errorf("expected vendor/lib/ to be excluded by root ignore, got: %v", paths)
			}
			if paths["src/app/"] != 1 || paths["src/sub/"] != 2 {
				t.Errorf("expected subdirectory ignore to be ignored and src/app/ (1), src/sub/ (2) kept, got: %v", paths)
			}
		})
	})

	t.Run("explicit --exclude-from suppresses repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\n")
		explicitFile := writeExternalIgnore(t, "docs/**\n")

		out, err := runCmdInDir(dir, rangeArg, "--exclude-from", explicitFile, "-d", "2", "-f", "json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		paths := parseReportPaths(t, out)
		if paths["vendor/lib/"] != 1 {
			t.Errorf("expected vendor/lib/ NOT to be excluded when --exclude-from is set, got: %v", paths)
		}
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded by --exclude-from, got: %v", paths)
		}
	})

	t.Run("removed --exclude-file flag fails with exit code 2", func(t *testing.T) {
		explicitFile := writeExternalIgnore(t, "docs/**\n")

		_, err := runCmdInDir(dir, rangeArg, "--exclude-file", explicitFile, "-d", "2", "-f", "json")
		if err == nil {
			t.Fatalf("expected error for removed --exclude-file flag, got nil")
		}
		if !strings.Contains(err.Error(), "unknown flag: --exclude-file") {
			t.Errorf("expected unknown flag error, got: %v", err)
		}

		binPath := buildTestBinary(t)
		stdout, stderr, code := runBinaryInDir(t, binPath, dir, rangeArg, "--exclude-file", explicitFile, "-d", "2", "-f", "json")
		if code != 2 {
			t.Errorf("expected exit code 2, got %d (stdout=%q, stderr=%q)", code, stdout, stderr)
		}
		if stdout != "" {
			t.Errorf("expected empty stdout on unknown flag error, got %q", stdout)
		}
		if !strings.Contains(stderr, "unknown flag: --exclude-file") {
			t.Errorf("expected stderr to mention unknown flag --exclude-file, got %q", stderr)
		}
	})

	t.Run("combines -e with auto-loaded repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\n")

		out, err := runCmdInDir(dir, rangeArg, "-e", "docs/**", "-d", "2", "-f", "json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		paths := parseReportPaths(t, out)
		if _, ok := paths["vendor/lib/"]; ok {
			t.Errorf("expected vendor/lib/ to be excluded by root ignore, got: %v", paths)
		}
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded by -e, got: %v", paths)
		}
		if paths["src/app/"] != 1 || paths["src/gen/"] != 1 || paths["src/sub/"] != 2 {
			t.Errorf("expected remaining src entries intact, got: %v", paths)
		}
	})

	t.Run("directory repo-root ignore fails with exit code 2 unless overridden", func(t *testing.T) {
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		if err := os.Mkdir(ignorePath, 0755); err != nil {
			t.Fatalf("failed to mkdir %s: %v", ignorePath, err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(ignorePath) })

		_, err := runCmdInDir(dir, rangeArg, "-d", "2", "-f", "json")
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected exit code 2 error for directory ignore file, got %v", err)
		}

		explicitFile := writeExternalIgnore(t, "docs/**\n")
		out, err := runCmdInDir(dir, rangeArg, "--exclude-from", explicitFile, "-d", "2", "-f", "json")
		if err != nil {
			t.Fatalf("expected --exclude-from to override directory ignore file, got error: %v", err)
		}
		paths := parseReportPaths(t, out)
		if paths["vendor/lib/"] != 1 {
			t.Errorf("expected vendor/lib/ to be included, got: %v", paths)
		}
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded, got: %v", paths)
		}
	})

	t.Run("unreadable repo-root ignore fails with exit code 2 unless overridden", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("skipping permission test when running as root")
		}
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		if err := os.WriteFile(ignorePath, []byte("vendor/**\n"), 0000); err != nil {
			t.Fatalf("failed to write unreadable ignore file: %v", err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(ignorePath, 0644)
			_ = os.Remove(ignorePath)
		})

		_, err := runCmdInDir(dir, rangeArg, "-d", "2", "-f", "json")
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected exit code 2 error for unreadable ignore file, got %v", err)
		}

		explicitFile := writeExternalIgnore(t, "docs/**\n")
		out, err := runCmdInDir(dir, rangeArg, "--exclude-from", explicitFile, "-d", "2", "-f", "json")
		if err != nil {
			t.Fatalf("expected --exclude-from to override unreadable ignore file, got error: %v", err)
		}
		paths := parseReportPaths(t, out)
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded, got: %v", paths)
		}
	})
}

func TestE2E_GitignoreExcludeSyntax(t *testing.T) {
	dir, repo := setupTestRepo(t)
	defer os.RemoveAll(dir)

	c1 := commitFile(t, repo, dir, "README.md", "# Base\n", "base commit")
	commitFile(t, repo, dir, "vendor/drop.go", "package vendor\n", "vendor drop")
	commitFile(t, repo, dir, "vendor/keep.go", "package vendor\n", "vendor keep")
	commitFile(t, repo, dir, "pkg/vendor/nested.go", "package vendor\n", "nested vendor")
	commitFile(t, repo, dir, "src/main.go", "package src\n", "src main")
	commitFile(t, repo, dir, "src/sub/deep.go", "package sub\n", "src sub deep")
	commitFile(t, repo, dir, "a/b/c/match1.go", "package c\n", "b/c match 1")
	commitFile(t, repo, dir, "x/b/y/b/c/match2.go", "package c\n", "b/c match 2")
	commitFile(t, repo, dir, "app.js", "console.log(1)\n", "app js")
	commitFile(t, repo, dir, "app.ts", "export {}\n", "app ts")
	commitFile(t, repo, dir, "app.{js,ts}", "literal\n", "app literal braces")
	commitFile(t, repo, dir, "#hash.txt", "hash\n", "hash file")
	c2 := commitFile(t, repo, dir, "!bang.txt", "bang\n", "bang file")

	rangeArg := c1.String()[:7] + ".." + c2.String()[:7]

	runJSON := func(t *testing.T, args ...string) model.Report {
		t.Helper()
		fullArgs := append([]string{rangeArg, "-d", "5", "-f", "json"}, args...)
		out, err := runCmdInDir(dir, fullArgs...)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", fullArgs, err, out)
		}
		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse json: %v\nOutput: %s", err, out)
		}
		return rep
	}

	entryMap := func(rep model.Report) map[string]int {
		m := make(map[string]int, len(rep.Entries))
		for _, e := range rep.Entries {
			m[e.Path] = e.Files
		}
		return m
	}

	t.Run("default ignore file supports gitignore syntax", func(t *testing.T) {
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		content := "" +
			"# gitignore syntax test\n" +
			"vendor/\n" +
			"!vendor/keep.go\n" +
			"src/**.go\n" +
			"**/b/c\n" +
			"*.{js,ts}\n" +
			`\#hash.txt` + "\n" +
			`\!bang.txt` + "\n"
		if err := os.WriteFile(ignorePath, []byte(content), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(ignorePath) })

		rep := runJSON(t)
		m := entryMap(rep)

		// vendor/ excludes pkg/vendor/nested.go; !vendor/keep.go keeps only 1 file in vendor/
		if m["vendor/"] != 1 {
			t.Errorf("expected vendor/ to have 1 file (keep.go), got entries: %v", m)
		}
		if _, ok := m["pkg/vendor/"]; ok {
			t.Errorf("expected pkg/vendor/ to be excluded by unanchored vendor/, got: %v", m)
		}
		// src/**.go excludes src/main.go (root file in src/) but NOT src/sub/deep.go
		if _, ok := m["src/"]; ok {
			t.Errorf("expected src/ (src/main.go) to be excluded by src/**.go, got: %v", m)
		}
		if m["src/sub/"] != 1 {
			t.Errorf("expected src/sub/deep.go to remain included, got: %v", m)
		}
		// **/b/c excludes both a/b/c/ and x/b/y/b/c/
		if _, ok := m["a/b/c/"]; ok {
			t.Errorf("expected a/b/c/ to be excluded by **/b/c, got: %v", m)
		}
		if _, ok := m["x/b/y/b/c/"]; ok {
			t.Errorf("expected x/b/y/b/c/ to be excluded by **/b/c, got: %v", m)
		}
		// Root files remaining: ONLY app.js and app.ts
		// (app.{js,ts}, #hash.txt, !bang.txt are all excluded!)
		if m["."] != 2 {
			t.Errorf("expected 2 root files (app.js, app.ts), got entries: %v", m)
		}
		if rep.Summary.TotalFiles != 4 {
			t.Errorf("expected TotalFiles=4 (vendor/keep.go, src/sub/deep.go, app.js, app.ts), got %d (%v)", rep.Summary.TotalFiles, m)
		}
	})

	t.Run("exclude-from supports anchored /vendor/ and literal braces", func(t *testing.T) {
		ignoreFile := filepath.Join(t.TempDir(), "custom.ignore")
		if err := os.WriteFile(ignoreFile, []byte("/vendor/\n*.{js,ts}\n"), 0644); err != nil {
			t.Fatalf("failed to write custom ignore file: %v", err)
		}

		rep := runJSON(t, "--exclude-from", ignoreFile)
		m := entryMap(rep)
		if _, ok := m["vendor/"]; ok {
			t.Errorf("expected root vendor/ to be excluded by /vendor/, got: %v", m)
		}
		if m["pkg/vendor/"] != 1 {
			t.Errorf("expected pkg/vendor/ to remain included with anchored /vendor/, got: %v", m)
		}
		// Root files: app.js, app.ts, #hash.txt, !bang.txt = 4 (app.{js,ts} excluded)
		if m["."] != 4 {
			t.Errorf("expected 4 root files (only app.{js,ts} excluded), got: %v", m)
		}
	})

	t.Run("CLI -e negation overrides .git-dirstat-ignore", func(t *testing.T) {
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		if err := os.WriteFile(ignorePath, []byte("vendor/\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(ignorePath) })

		rep := runJSON(t, "-e", "!vendor/keep.go")
		m := entryMap(rep)
		if m["vendor/"] != 1 {
			t.Errorf("expected CLI -e '!vendor/keep.go' to override .git-dirstat-ignore, got: %v", m)
		}
		if _, ok := m["pkg/vendor/"]; ok {
			t.Errorf("expected pkg/vendor/ to stay excluded, got: %v", m)
		}
	})

	t.Run("CLI -e negation overrides --exclude-from", func(t *testing.T) {
		ignoreFile := filepath.Join(t.TempDir(), "custom.ignore")
		if err := os.WriteFile(ignoreFile, []byte("vendor/\nsrc/**.go\n"), 0644); err != nil {
			t.Fatalf("failed to write custom ignore file: %v", err)
		}

		rep := runJSON(t, "--exclude-from", ignoreFile, "-e", "!vendor/drop.go", "-e", "!src/main.go")
		m := entryMap(rep)
		if m["vendor/"] != 1 {
			t.Errorf("expected CLI -e '!vendor/drop.go' to override --exclude-from, got: %v", m)
		}
		if m["src/"] != 1 {
			t.Errorf("expected CLI -e '!src/main.go' to override --exclude-from, got: %v", m)
		}
		if _, ok := m["pkg/vendor/"]; ok {
			t.Errorf("expected pkg/vendor/ to remain excluded, got: %v", m)
		}
	})

	t.Run("CLI -e /** excludes all except negated path", func(t *testing.T) {
		rep := runJSON(t, "-e", "/**", "-e", "!src/main.go")
		m := entryMap(rep)
		if rep.Summary.TotalFiles != 1 || m["src/"] != 1 {
			t.Errorf("expected only src/main.go (1 file), got TotalFiles=%d entries=%v", rep.Summary.TotalFiles, m)
		}
	})

	t.Run("CLI -e escapes for hash and bang", func(t *testing.T) {
		// `!\#hash.txt` re-includes `#hash.txt`; `\!bang.txt` matches `!bang.txt` (excluded)
		rep := runJSON(t, "-e", "/**", "-e", `!\#hash.txt`, "-e", `\!bang.txt`)
		m := entryMap(rep)
		if rep.Summary.TotalFiles != 1 || m["."] != 1 {
			t.Errorf("expected 1 root file (#hash.txt), got TotalFiles=%d entries=%v", rep.Summary.TotalFiles, m)
		}
	})

	t.Run("escaped trailing space filename", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows strips trailing spaces from filenames")
		}
		spaceDir, spaceRepo := setupTestRepo(t)
		defer os.RemoveAll(spaceDir)

		s1 := commitFile(t, spaceRepo, spaceDir, "README.md", "# Base\n", "base commit")
		s2 := commitFile(t, spaceRepo, spaceDir, "trailing ", "space\n", "trailing space file")
		spaceRange := s1.String()[:7] + ".." + s2.String()[:7]

		runSpaceJSON := func(args ...string) model.Report {
			t.Helper()
			fullArgs := append([]string{spaceRange, "-d", "2", "-f", "json"}, args...)
			out, err := runCmdInDir(spaceDir, fullArgs...)
			if err != nil {
				t.Fatalf("args %v failed: %v\nOutput: %s", fullArgs, err, out)
			}
			var rep model.Report
			if err := json.Unmarshal([]byte(out), &rep); err != nil {
				t.Fatalf("failed to parse json: %v\nOutput: %s", err, out)
			}
			return rep
		}

		ignorePath := filepath.Join(spaceDir, cmd.DefaultIgnoreFileName)
		if err := os.WriteFile(ignorePath, []byte(`trailing\   `+"\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}
		if rep := runSpaceJSON(); rep.Summary.TotalFiles != 0 {
			t.Errorf("expected trailing space file excluded by ignore file, got TotalFiles=%d (%v)", rep.Summary.TotalFiles, rep.Entries)
		}
		if rep := runSpaceJSON("-e", `!trailing\ `); rep.Summary.TotalFiles != 1 {
			t.Errorf("expected CLI -e '!trailing\\ ' to re-include file, got TotalFiles=%d (%v)", rep.Summary.TotalFiles, rep.Entries)
		}
	})
}

func TestE2E_BlameDateFlagRemoved(t *testing.T) {
	dir, _ := setupTestRepo(t)
	defer os.RemoveAll(dir)

	binPath := buildTestBinary(t)

	cases := []struct {
		name string
		args []string
	}{
		{name: "root", args: []string{"--blame-date"}},
		{name: "root interactive", args: []string{"-i", "--blame-date"}},
		{name: "root explicit true", args: []string{"--blame-date=true"}},
		{name: "tui", args: []string{"tui", "--blame-date"}},
		{name: "tui explicit false", args: []string{"tui", "--blame-date=false"}},
		{name: "churn", args: []string{"churn", "--blame-date"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runBinaryInDir(t, binPath, dir, tc.args...)
			if code != 2 {
				t.Errorf("args %v: expected exit code 2, got %d (stdout=%q, stderr=%q)", tc.args, code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("args %v: expected empty stdout on unknown flag error, got %q", tc.args, stdout)
			}
			if !strings.Contains(stderr, "unknown flag: --blame-date") {
				t.Errorf("args %v: expected stderr to contain %q, got %q", tc.args, "unknown flag: --blame-date", stderr)
			}
		})
	}
}
