package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/cmd"
	"github.com/sakurahilljp/git-dirstat/pkg/gitutil"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

var (
	sharedTestBinPath     string
	sharedRepoTemplateDir string
)

func TestMain(m *testing.M) {
	os.Exit(runE2ETests(m))
}

func runE2ETests(m *testing.M) int {
	tmpDir, err := os.MkdirTemp("", "git-dirstat-e2e-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create temp dir: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	binName := "git-dirstat"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(tmpDir, binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "..")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build test binary: %v\nOutput: %s\n", err, out)
		return 1
	}
	sharedTestBinPath = binPath

	tplDir := filepath.Join(tmpDir, "repo-tpl")
	initCmd := exec.Command("git", "init", "-q", tplDir)
	initCmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	)
	if out, err := initCmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to init template repo: %v\nOutput: %s\n", err, out)
		return 1
	}
	if err := os.WriteFile(filepath.Join(tplDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "failed to write template HEAD: %v\n", err)
		return 1
	}
	sharedRepoTemplateDir = tplDir

	return m.Run()
}

func copyDirContents(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("failed to read template dir %s: %v", src, err)
	}
	for _, d := range entries {
		srcPath := filepath.Join(src, d.Name())
		dstPath := filepath.Join(dst, d.Name())
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				t.Fatalf("failed to stat template dir %s: %v", srcPath, err)
			}
			perm := info.Mode().Perm()
			if perm == 0 {
				perm = 0o755
			}
			if err := os.MkdirAll(dstPath, perm); err != nil {
				t.Fatalf("failed to mkdir %s: %v", dstPath, err)
			}
			copyDirContents(t, srcPath, dstPath)
			continue
		}
		info, err := d.Info()
		if err != nil {
			t.Fatalf("failed to stat template file %s: %v", srcPath, err)
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("failed to read template file %s: %v", srcPath, err)
		}
		if err := os.WriteFile(dstPath, data, info.Mode().Perm()); err != nil {
			t.Fatalf("failed to write %s: %v", dstPath, err)
		}
	}
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	fullArgs := []string{
		"--no-pager",
		"-c", "commit.gpgsign=false",
		"-c", "tag.gpgsign=false",
		"-c", "core.autocrlf=false",
	}
	if dir != "" {
		fullArgs = append(fullArgs, "-C", dir)
	}
	fullArgs = append(fullArgs, args...)
	c := exec.Command("git", fullArgs...)
	c.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test User",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test User",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		t.Fatalf("git %s failed: %v\nstderr: %s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(stdout.String())
}

func setupTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	copyDirContents(t, sharedRepoTemplateDir, dir)
	return dir
}

func commitFile(t *testing.T, dir, relPath, content string, msg string) string {
	t.Helper()
	fullPath := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("failed to mkdir: %v", err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}
	runTestGit(t, dir, "add", "--", relPath)
	runTestGit(t, dir, "commit", "-m", msg)
	return runTestGit(t, dir, "rev-parse", "HEAD")
}

func runCmdInDir(dir string, args ...string) (string, error) {
	c := exec.Command(sharedTestBinPath, args...)
	c.Dir = dir
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	if err == nil {
		return stdout.String(), nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), &model.ExitCodeError{
			Code: exitErr.ExitCode(),
			Err:  errors.New(strings.TrimSpace(stderr.String())),
		}
	}
	return stdout.String(), err
}

func buildTestBinary(t *testing.T) string {
	t.Helper()
	if sharedTestBinPath == "" {
		t.Fatal("shared test binary not initialized")
	}
	return sharedTestBinPath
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
	t.Parallel()
	dir := setupTestRepo(t)

	// Initial commit (c1) on main branch
	c1 := commitFile(t, dir, "src/components/button.tsx", "line 1\nline 2\nline 3\n", "initial button")
	commitFile(t, dir, "src/index.ts", "import button\n", "initial index")
	commitFile(t, dir, "README.md", "# Project\n", "initial readme")
	_ = c1

	// Create branch "feature" at HEAD
	headHash := runTestGit(t, dir, "rev-parse", "HEAD")
	runTestGit(t, dir, "branch", "feature", headHash)

	// On main: commit c2
	c2 := commitFile(t, dir, "src/services/api.ts", "line 1\nline 2\n", "add service on main")

	// Checkout feature branch and commit c3
	runTestGit(t, dir, "checkout", "feature")
	c3 := commitFile(t, dir, "src/components/modal.tsx", "modal 1\nmodal 2\nmodal 3\n", "add modal on feature")
	_ = c3

	// 1. Three-dot range (main...feature): common ancestor is c1. Diff c1 vs feature (c3).
	// Expect modal.tsx to be present in diff, but api.ts should NOT be present.
	t.Run("three-dot range", func(t *testing.T) {
		out, err := runCmdInDir(dir, c2[:7]+"...feature", "-t", "src/", "-f", "json")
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
		_ = os.WriteFile(stagedFile, []byte("export const a = 1;\n"), 0o644)
		runTestGit(t, dir, "add", "--", "src/staged.ts")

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

	t.Run("removed workers flag rejected", func(t *testing.T) {
		for _, args := range [][]string{
			{"--workers", "2"},
			{"-W", "2"},
		} {
			_, err := runCmdInDir(dir, args...)
			if err == nil {
				t.Fatalf("args %v: expected error, got nil", args)
			}
			if !strings.Contains(err.Error(), "unknown") {
				t.Errorf("args %v: error = %q, want unknown flag error", args, err.Error())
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
		wtDir := filepath.Join(t.TempDir(), "wt-e2e")
		runTestGit(t, dir, "worktree", "add", "--detach", wtDir, "HEAD")

		// Open repo from wtDir
		wtCtx, err := gitutil.OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("failed to open worktree repo: %v", err)
		}
		if !wtCtx.HasWorkTree || wtCtx.IsBare {
			t.Fatalf("expected worktree context HasWorkTree=true, IsBare=false, got %+v", wtCtx)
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
		out, err := runCmdInDir(dir, c1[:7]+"..feature", "--exclude-from", ".dirstatignore", "-f", "json")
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
		rangeArg := c1[:7] + "..feature"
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
	t.Parallel()
	dir := setupTestRepo(t)

	c1 := commitFile(t, dir, "README.md", "# Base\n", "base commit")
	commitFile(t, dir, "src/app/main.go", "package app\nfunc main() {}\n", "add app")
	commitFile(t, dir, "src/gen/generated.go", "package gen\nvar x = 1\n", "add gen")
	commitFile(t, dir, "src/sub/keep.go", "package sub\nfunc keep() {}\n", "add sub keep")
	commitFile(t, dir, "src/sub/skip.tmp", "temp line 1\n", "add sub tmp")
	commitFile(t, dir, "vendor/lib/lib.go", "package lib\nfunc lib() {}\n", "add vendor lib")
	c2 := commitFile(t, dir, "docs/guide/page.md", "# Guide\nline 2\n", "add docs guide")

	rangeArg := c1[:7] + ".." + c2[:7]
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
	t.Parallel()
	dir := setupTestRepo(t)

	c1 := commitFile(t, dir, "README.md", "# Base\n", "base commit")
	commitFile(t, dir, "vendor/drop.go", "package vendor\n", "vendor drop")
	commitFile(t, dir, "vendor/keep.go", "package vendor\n", "vendor keep")
	commitFile(t, dir, "pkg/vendor/nested.go", "package vendor\n", "nested vendor")
	commitFile(t, dir, "src/main.go", "package src\n", "src main")
	commitFile(t, dir, "src/sub/deep.go", "package sub\n", "src sub deep")
	commitFile(t, dir, "a/b/c/match1.go", "package c\n", "b/c match 1")
	commitFile(t, dir, "x/b/y/b/c/match2.go", "package c\n", "b/c match 2")
	commitFile(t, dir, "app.js", "console.log(1)\n", "app js")
	commitFile(t, dir, "app.ts", "export {}\n", "app ts")
	commitFile(t, dir, "app.{js,ts}", "literal\n", "app literal braces")
	commitFile(t, dir, "#hash.txt", "hash\n", "hash file")
	c2 := commitFile(t, dir, "!bang.txt", "bang\n", "bang file")

	rangeArg := c1[:7] + ".." + c2[:7]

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
		spaceDir := setupTestRepo(t)

		s1 := commitFile(t, spaceDir, "README.md", "# Base\n", "base commit")
		s2 := commitFile(t, spaceDir, "trailing ", "space\n", "trailing space file")
		spaceRange := s1[:7] + ".." + s2[:7]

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
	t.Parallel()
	dir := setupTestRepo(t)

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

func TestE2E_TargetPathspecAndExcludes(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)

	base := commitFile(t, dir, "base.txt", "base\n", "base")
	commitFile(t, dir, "src/api/keep.go", "package api\n", "api keep")
	commitFile(t, dir, "src/api/drop.go", "package api\n", "api drop")
	commitFile(t, dir, "src/api/gen/reinclude.go", "package gen\n", "api reinclude")
	commitFile(t, dir, "src/api2/sibling.go", "package api2\n", "sibling")
	head := commitFile(t, dir, "dir[1]/item.go", "package bracket\n", "bracket")

	// Auto-loaded .git-dirstat-ignore excludes drop.go and gen/
	if err := os.WriteFile(filepath.Join(dir, cmd.DefaultIgnoreFileName), []byte("drop.go\ngen/\n"), 0o644); err != nil {
		t.Fatalf("write ignore file: %v", err)
	}

	runJSON := func(args ...string) model.Report {
		t.Helper()
		out, err := runCmdInDir(dir, args...)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", args, err, out)
		}
		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("parse json: %v\nOutput: %s", err, out)
		}
		return rep
	}

	assertEntryFiles := func(want map[string]int, entries []model.Entry, label string) {
		t.Helper()
		if len(entries) != len(want) {
			t.Errorf("%s len(Entries) = %d, want %d (entries=%v)", label, len(entries), len(want), entries)
		}
		for _, e := range entries {
			wantFiles, ok := want[e.Path]
			if !ok {
				t.Errorf("%s unexpected entry path %q (entries=%v)", label, e.Path, entries)
				continue
			}
			if e.Files != wantFiles {
				t.Errorf("%s entry %q Files = %d, want %d", label, e.Path, e.Files, wantFiles)
			}
		}
	}

	// Commit diff with -t src/api + auto-loaded ignore + CLI -e negation
	rep := runJSON(base+".."+head, "-t", "src/api", "-e", "!src/api/gen/reinclude.go", "-f", "json", "-d", "2")
	if rep.Summary.TotalFiles != 2 {
		t.Errorf("commit diff -t src/api TotalFiles = %d, want 2 (entries=%v)", rep.Summary.TotalFiles, rep.Entries)
	}
	assertEntryFiles(map[string]int{"src/api/": 1, "src/api/gen/": 1}, rep.Entries, "commit diff -t src/api")

	// Commit diff with glob-meta directory fallback
	repMeta := runJSON(base+".."+head, "-t", "dir[1]", "-f", "json")
	if repMeta.Summary.TotalFiles != 1 {
		t.Errorf("commit diff -t dir[1] TotalFiles = %d, want 1 (entries=%v)", repMeta.Summary.TotalFiles, repMeta.Entries)
	}
	assertEntryFiles(map[string]int{"dir[1]/": 1}, repMeta.Entries, "commit diff -t dir[1]")

	// Working tree diff with -t src/api + excludes + sibling edit
	for _, rel := range []string{"src/api/keep.go", "src/api/drop.go", "src/api/gen/reinclude.go", "src/api2/sibling.go", "dir[1]/item.go"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("updated\nline2\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	wtRep := runJSON("-t", "src/api", "-e", "!src/api/gen/reinclude.go", "-f", "json", "-d", "2")
	if wtRep.Summary.TotalFiles != 2 {
		t.Errorf("WT diff -t src/api TotalFiles = %d, want 2 (entries=%v)", wtRep.Summary.TotalFiles, wtRep.Entries)
	}
	assertEntryFiles(map[string]int{"src/api/": 1, "src/api/gen/": 1}, wtRep.Entries, "WT diff -t src/api")
	wtMeta := runJSON("-t", "dir[1]", "-f", "json")
	if wtMeta.Summary.TotalFiles != 1 {
		t.Errorf("WT diff -t dir[1] TotalFiles = %d, want 1 (entries=%v)", wtMeta.Summary.TotalFiles, wtMeta.Entries)
	}
	assertEntryFiles(map[string]int{"dir[1]/": 1}, wtMeta.Entries, "WT diff -t dir[1]")
}

func TestE2E_IgnoreAllSpace(t *testing.T) {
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
	writeFile("crlf/only.txt", "one\ntwo\n")
	writeFile("mixed/code.go", "package mixed\n\tx := 1\ny := 2\n")
	writeFile("blank/file.txt", "a\nb\n")
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "base")
	c1 := runTestGit(t, dir, "rev-parse", "HEAD")

	writeFile("ws/only.txt", "alpha   \n\tbeta\n")
	writeFile("crlf/only.txt", "one\r\ntwo\r\n")
	writeFile("mixed/code.go", "package mixed\n    x := 1\ny := 3\n")
	writeFile("blank/file.txt", "a\n\nb\n")
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "ws and real changes")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	runJSON := func(t *testing.T, args ...string) model.Report {
		t.Helper()
		out, err := runCmdInDir(dir, args...)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", args, err, out)
		}
		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("parse json: %v\nOutput: %s", err, out)
		}
		return rep
	}

	entryByPath := func(rep model.Report) map[string]model.Entry {
		m := make(map[string]model.Entry, len(rep.Entries))
		for _, e := range rep.Entries {
			m[e.Path] = e
		}
		return m
	}

	t.Run("commit diff json default vs -w and --ignore-all-space", func(t *testing.T) {
		defRep := runJSON(t, c1+".."+c2, "-f", "json")
		if defRep.Summary.TotalFiles != 4 {
			t.Fatalf("default TotalFiles = %d, want 4 (entries=%+v)", defRep.Summary.TotalFiles, defRep.Entries)
		}
		defMap := entryByPath(defRep)
		if e := defMap["mixed/"]; e.Added != 2 || e.Deleted != 2 {
			t.Errorf("default mixed/ = +%d/-%d, want +2/-2", e.Added, e.Deleted)
		}

		for _, flag := range []string{"-w", "--ignore-all-space"} {
			rep := runJSON(t, c1+".."+c2, "-f", "json", flag)
			if rep.Summary.TotalFiles != 2 {
				t.Fatalf("%s TotalFiles = %d, want 2 (entries=%+v)", flag, rep.Summary.TotalFiles, rep.Entries)
			}
			m := entryByPath(rep)
			if _, ok := m["ws/"]; ok {
				t.Errorf("%s unexpectedly retained ws/", flag)
			}
			if _, ok := m["crlf/"]; ok {
				t.Errorf("%s unexpectedly retained crlf/", flag)
			}
			if e, ok := m["mixed/"]; !ok || e.Added != 1 || e.Deleted != 1 {
				t.Errorf("%s mixed/ = %+v (ok=%v), want +1/-1", flag, e, ok)
			}
			if e, ok := m["blank/"]; !ok || e.Added != 1 || e.Deleted != 0 {
				t.Errorf("%s blank/ = %+v (ok=%v), want +1/-0", flag, e, ok)
			}
		}
	})

	t.Run("commit diff table with -w and --ignore-all-space", func(t *testing.T) {
		for _, flag := range []string{"-w", "--ignore-all-space"} {
			out, err := runCmdInDir(dir, c1+".."+c2, "--no-color", flag)
			if err != nil {
				t.Fatalf("table %s failed: %v\nOutput: %s", flag, err, out)
			}
			if !strings.Contains(out, "mixed/") || !strings.Contains(out, "blank/") {
				t.Errorf("table %s missing mixed/ or blank/:\n%s", flag, out)
			}
			if strings.Contains(out, "ws/") || strings.Contains(out, "crlf/") {
				t.Errorf("table %s unexpectedly included ws/ or crlf/:\n%s", flag, out)
			}
		}
	})

	t.Run("working tree diff json default vs -w and --ignore-all-space", func(t *testing.T) {
		// Apply staged CRLF-only and unstaged whitespace-only, mixed, and blank-line changes relative to c2.
		writeFile("ws/only.txt", "  alpha\nbeta  \n")
		writeFile("crlf/only.txt", "one\ntwo\n")
		runTestGit(t, dir, "add", "crlf/only.txt")
		writeFile("mixed/code.go", "package mixed\n\tx := 1\ny := 4\n")
		writeFile("blank/file.txt", "a\n\n\nb\n")

		defRep := runJSON(t, "-f", "json")
		if defRep.Summary.TotalFiles != 4 {
			t.Fatalf("WT default TotalFiles = %d, want 4 (entries=%+v)", defRep.Summary.TotalFiles, defRep.Entries)
		}

		for _, flag := range []string{"-w", "--ignore-all-space"} {
			rep := runJSON(t, "-f", "json", flag)
			if rep.Summary.TotalFiles != 2 {
				t.Fatalf("WT %s TotalFiles = %d, want 2 (entries=%+v)", flag, rep.Summary.TotalFiles, rep.Entries)
			}
			m := entryByPath(rep)
			if _, ok := m["ws/"]; ok {
				t.Errorf("WT %s unexpectedly retained ws/", flag)
			}
			if _, ok := m["crlf/"]; ok {
				t.Errorf("WT %s unexpectedly retained crlf/", flag)
			}
			if e, ok := m["mixed/"]; !ok || e.Added != 1 || e.Deleted != 1 {
				t.Errorf("WT %s mixed/ = %+v (ok=%v), want +1/-1", flag, e, ok)
			}
			if e, ok := m["blank/"]; !ok || e.Added != 1 || e.Deleted != 0 {
				t.Errorf("WT %s blank/ = %+v (ok=%v), want +1/-0", flag, e, ok)
			}
		}
	})
}

func TestE2E_ThresholdFilter(t *testing.T) {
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

	writeBytes("large/app.go", []byte(numberedLines("old-large", 20)))
	writeBytes("mid/lib.go", []byte(numberedLines("old-mid", 20)))
	writeBytes("tiny/util.go", []byte(numberedLines("old-tiny", 3)))
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "base")
	c1 := runTestGit(t, dir, "rev-parse", "HEAD")

	writeBytes("large/app.go", []byte(numberedLines("new-large", 40))) // +40 -20 = 60 (60.0%)
	writeBytes("mid/lib.go", []byte(numberedLines("new-mid", 10)))     // +10 -20 = 30 (30.0%)
	writeBytes("tiny/util.go", []byte(numberedLines("new-tiny", 7)))   // +7  -3  = 10 (10.0%)
	writeBytes("bin/asset.bin", []byte{0x00, 0x01, 0x02, 0x03, 0x00})  // binary: +0 -0 = 0 (0.0%)
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "changes")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")
	rangeArg := c1 + ".." + c2
	wantSummary := model.Summary{TotalFiles: 4, TotalAdded: 57, TotalDeleted: 43, Net: 14}

	runJSON := func(t *testing.T, args ...string) (string, model.Report) {
		t.Helper()
		out, err := runCmdInDir(dir, args...)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", args, err, out)
		}
		var rep model.Report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("parse json: %v\nOutput: %s", err, out)
		}
		return out, rep
	}

	t.Run("min_percent_json_preserves_summary_and_percent", func(t *testing.T) {
		_, rep := runJSON(t, rangeArg, "-f", "json", "--sort", "percent", "--min-percent", "30")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 2 {
			t.Fatalf("len(Entries) = %d, want 2 (%+v)", len(rep.Entries), rep.Entries)
		}
		if rep.Entries[0].Path != "large/" || rep.Entries[0].Percent != 60.0 {
			t.Errorf("entry[0] = %+v, want large/ 60.0%%", rep.Entries[0])
		}
		if rep.Entries[1].Path != "mid/" || rep.Entries[1].Percent != 30.0 {
			t.Errorf("entry[1] = %+v, want mid/ 30.0%%", rep.Entries[1])
		}
	})

	t.Run("min_lines_json_uses_added_plus_deleted", func(t *testing.T) {
		_, rep := runJSON(t, rangeArg, "-f", "json", "--sort", "percent", "--min-lines", "25")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 2 || rep.Entries[0].Path != "large/" || rep.Entries[1].Path != "mid/" {
			t.Fatalf("Entries = %+v, want [large/ mid/]", rep.Entries)
		}
	})

	t.Run("combined_min_percent_and_min_lines_and_logic", func(t *testing.T) {
		for _, extra := range [][]string{
			{"--min-percent", "20", "--min-lines", "50"},
			{"--min-percent", "50", "--min-lines", "20"},
		} {
			args := append([]string{rangeArg, "-f", "json"}, extra...)
			_, rep := runJSON(t, args...)
			if rep.Summary != wantSummary {
				t.Errorf("%v: Summary = %+v, want %+v", extra, rep.Summary, wantSummary)
			}
			if len(rep.Entries) != 1 || rep.Entries[0].Path != "large/" || rep.Entries[0].Percent != 60.0 {
				t.Errorf("%v: Entries = %+v, want [large/ 60.0%%]", extra, rep.Entries)
			}
		}
	})

	t.Run("table_and_csv_outputs", func(t *testing.T) {
		tableOut, err := runCmdInDir(dir, rangeArg, "--no-color", "--percent", "--min-percent", "30")
		if err != nil {
			t.Fatalf("table failed: %v\nOutput: %s", err, tableOut)
		}
		if !strings.Contains(tableOut, "large/") || !strings.Contains(tableOut, "mid/") || !strings.Contains(tableOut, "60.0%") || !strings.Contains(tableOut, "30.0%") {
			t.Errorf("table missing surviving entries or percentages:\n%s", tableOut)
		}
		if strings.Contains(tableOut, "tiny/") || strings.Contains(tableOut, "bin/") {
			t.Errorf("table unexpectedly included filtered entries:\n%s", tableOut)
		}
		if !strings.Contains(tableOut, "TOTAL") || !strings.Contains(tableOut, "100.0%") || !strings.Contains(tableOut, "57") || !strings.Contains(tableOut, "43") {
			t.Errorf("table missing unfiltered TOTAL row:\n%s", tableOut)
		}

		csvOut, err := runCmdInDir(dir, rangeArg, "-f", "csv", "--percent", "--min-lines", "25")
		if err != nil {
			t.Fatalf("csv failed: %v\nOutput: %s", err, csvOut)
		}
		csvLines := strings.Split(strings.TrimSpace(csvOut), "\n")
		wantCSV := []string{
			"path,files,added,deleted,net,percent",
			"large/,1,40,20,20,60.0",
			"mid/,1,10,20,-10,30.0",
		}
		if strings.Join(csvLines, "\n") != strings.Join(wantCSV, "\n") {
			t.Errorf("csv output:\n%s\nwant:\n%s", csvOut, strings.Join(wantCSV, "\n"))
		}
	})

	t.Run("all_filtered_out_preserves_summary", func(t *testing.T) {
		rawJSON, rep := runJSON(t, rangeArg, "-f", "json", "--min-percent", "90")
		if !strings.Contains(rawJSON, `"entries": []`) {
			t.Errorf("expected empty entries JSON array, got:\n%s", rawJSON)
		}
		if rep.Entries == nil || len(rep.Entries) != 0 {
			t.Errorf("Entries = %#v, want empty non-nil slice", rep.Entries)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}

		tableOut, err := runCmdInDir(dir, rangeArg, "--no-color", "--percent", "--min-lines", "100")
		if err != nil {
			t.Fatalf("table all-filtered failed: %v\nOutput: %s", err, tableOut)
		}
		for _, excluded := range []string{"large/", "mid/", "tiny/", "bin/"} {
			if strings.Contains(tableOut, excluded) {
				t.Errorf("all-filtered table unexpectedly contains %s:\n%s", excluded, tableOut)
			}
		}
		if !strings.Contains(tableOut, "TOTAL") || !strings.Contains(tableOut, "57") || !strings.Contains(tableOut, "43") {
			t.Errorf("all-filtered table missing unfiltered TOTAL row:\n%s", tableOut)
		}

		csvOut, err := runCmdInDir(dir, rangeArg, "-f", "csv", "--min-percent", "90")
		if err != nil {
			t.Fatalf("csv all-filtered failed: %v\nOutput: %s", err, csvOut)
		}
		if strings.TrimSpace(csvOut) != "path,files,added,deleted,net" {
			t.Errorf("all-filtered csv = %q, want header only", csvOut)
		}
	})

	t.Run("invalid_flags_exit_code_2", func(t *testing.T) {
		binPath := buildTestBinary(t)
		cases := [][]string{
			{"--min-percent", "-0.1"},
			{"--min-percent", "100.1"},
			{"--min-percent", "NaN"},
			{"--min-percent", "+Inf"},
			{"--min-percent", "-Inf"},
			{"--min-lines", "-1"},
		}
		for _, args := range cases {
			stdout, stderr, code := runBinaryInDir(t, binPath, dir, args...)
			if code != 2 {
				t.Errorf("args %v: exit code = %d, want 2 (stdout=%q stderr=%q)", args, code, stdout, stderr)
			}
			if stdout != "" {
				t.Errorf("args %v: expected empty stdout, got %q", args, stdout)
			}
			if strings.TrimSpace(stderr) == "" {
				t.Errorf("args %v: expected non-empty stderr", args)
			}
		}
	})
}
