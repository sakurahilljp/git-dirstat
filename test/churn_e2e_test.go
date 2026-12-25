package test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/cmd"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func runChurnCmdInDir(dir string, args []string) (string, error) {
	origDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if err := os.Chdir(dir); err != nil {
		return "", err
	}
	defer os.Chdir(origDir)

	rootCmd := cmd.NewRootCommand()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs(args)

	err = rootCmd.Execute()
	return buf.String(), err
}

func TestE2E_Churn(t *testing.T) {
	dir, repo := setupTestRepo(t)
	defer os.RemoveAll(dir)

	// Commit 1 (root): initial setup
	_ = commitFile(t, repo, dir, "src/main.go", "package main\n\nfunc main() {}\n", "initial commit")
	_ = commitFile(t, repo, dir, "docs/readme.md", "# Project\n", "add docs")

	// Commit 2: update src/main.go and add src/util.go
	_ = commitFile(t, repo, dir, "src/main.go", "package main\n\nfunc main() {\n\tprintln(\"run\")\n}\n", "update main")
	_ = commitFile(t, repo, dir, "src/util.go", "package main\n\nfunc helper() {}\n", "add util")

	// Commit 3: update src/main.go again
	_ = commitFile(t, repo, dir, "src/main.go", "package main\n\nfunc main() {\n\tprintln(\"v2\")\n}\n", "update main again")

	t.Run("basic churn table output", func(t *testing.T) {
		out, err := runChurnCmdInDir(dir, []string{"churn"})
		if err != nil {
			t.Fatalf("churn failed: %v\nOutput: %s", err, out)
		}
		if !strings.Contains(out, "Directory") || !strings.Contains(out, "Commits") || !strings.Contains(out, "Churn") {
			t.Errorf("output missing expected headers:\n%s", out)
		}
		if !strings.Contains(out, "src/") || !strings.Contains(out, "docs/") {
			t.Errorf("output missing expected directories:\n%s", out)
		}
	})

	t.Run("hotspot alias with json format", func(t *testing.T) {
		out, err := runChurnCmdInDir(dir, []string{"hotspot", "-f", "json"})
		if err != nil {
			t.Fatalf("hotspot alias failed: %v\nOutput: %s", err, out)
		}

		var report model.ChurnReport
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("failed to parse JSON report: %v\nOutput: %s", err, out)
		}

		// src/ was touched in commit 1, commit 2, commit 3 -> 3 commits
		// docs/ was touched in commit 1 -> 1 commit
		if len(report.Entries) != 2 {
			t.Fatalf("expected 2 entries (src/, docs/), got %d", len(report.Entries))
		}

		// Default sort is commits descending -> src/ must be first
		srcEntry := report.Entries[0]
		if srcEntry.Path != "src/" {
			t.Errorf("expected first entry to be src/, got %s", srcEntry.Path)
		}
		if srcEntry.Commits != 4 {
			t.Errorf("expected src/ commits=4, got %d", srcEntry.Commits)
		}
		if srcEntry.Files != 2 { // main.go and util.go
			t.Errorf("expected src/ unique files=2, got %d", srcEntry.Files)
		}

		docsEntry := report.Entries[1]
		if docsEntry.Path != "docs/" {
			t.Errorf("expected second entry to be docs/, got %s", docsEntry.Path)
		}
		if docsEntry.Commits != 1 {
			t.Errorf("expected docs/ commits=1, got %d", docsEntry.Commits)
		}
	})

	t.Run("markdown format with stat", func(t *testing.T) {
		out, err := runChurnCmdInDir(dir, []string{"churn", "-f", "markdown", "--stat"})
		if err != nil {
			t.Fatalf("churn markdown failed: %v\nOutput: %s", err, out)
		}

		if !strings.Contains(out, "| Directory | Commits | Files | Added | Deleted | Churn | Percent | Graph |") {
			t.Errorf("markdown header mismatch:\n%s", out)
		}
		if !strings.Contains(out, "| `src/` |") {
			t.Errorf("markdown missing src/ row:\n%s", out)
		}
		if !strings.Contains(out, "| **TOTAL** |") {
			t.Errorf("markdown missing TOTAL row:\n%s", out)
		}
	})

	t.Run("fast mode and top flag", func(t *testing.T) {
		out, err := runChurnCmdInDir(dir, []string{"churn", "--fast", "--top", "1", "-f", "json"})
		if err != nil {
			t.Fatalf("churn fast failed: %v\nOutput: %s", err, out)
		}

		var report model.ChurnReport
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("failed to parse JSON report: %v\nOutput: %s", err, out)
		}

		if len(report.Entries) != 1 {
			t.Fatalf("expected 1 entry due to --top 1, got %d", len(report.Entries))
		}
		if report.Entries[0].Path != "src/" {
			t.Errorf("expected top entry to be src/, got %s", report.Entries[0].Path)
		}
		// Fast mode: Added and Deleted are 0
		if report.Entries[0].Added != 0 || report.Entries[0].Deleted != 0 {
			t.Errorf("expected 0 added/deleted in fast mode, got added=%d deleted=%d", report.Entries[0].Added, report.Entries[0].Deleted)
		}
		if report.Entries[0].Commits != 4 {
			t.Errorf("expected 4 commits in fast mode, got %d", report.Entries[0].Commits)
		}
	})

	t.Run("max count limit", func(t *testing.T) {
		out, err := runChurnCmdInDir(dir, []string{"churn", "-n", "1", "-f", "json"})
		if err != nil {
			t.Fatalf("churn -n 1 failed: %v\nOutput: %s", err, out)
		}

		var report model.ChurnReport
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("failed to parse JSON report: %v\nOutput: %s", err, out)
		}

		if report.Summary.TotalCommits != 1 {
			t.Errorf("expected 1 commit processed with -n 1, got %d", report.Summary.TotalCommits)
		}
	})
}

func TestE2E_ChurnAutoLoadIgnoreFile(t *testing.T) {
	dir, repo := setupTestRepo(t)
	defer os.RemoveAll(dir)

	_ = commitFile(t, repo, dir, "src/app/main.go", "package app\nfunc main() {}\n", "add app")
	_ = commitFile(t, repo, dir, "src/gen/generated.go", "package gen\nvar x = 1\n", "add gen")
	_ = commitFile(t, repo, dir, "src/sub/keep.go", "package sub\nfunc keep() {}\n", "add sub")
	_ = commitFile(t, repo, dir, "vendor/lib/lib.go", "package lib\nfunc lib() {}\n", "add vendor")
	_ = commitFile(t, repo, dir, "docs/guide/page.md", "# Guide\n", "add docs")
	_ = commitFile(t, repo, dir, "src/app/main.go", "package app\nfunc main() { println(1) }\n", "update app")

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

	parseChurnPaths := func(t *testing.T, out string) map[string]int {
		t.Helper()
		var report model.ChurnReport
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("failed to parse churn JSON: %v\nOutput: %s", err, out)
		}
		paths := make(map[string]int, len(report.Entries))
		for _, e := range report.Entries {
			paths[e.Path] = e.Commits
		}
		return paths
	}

	t.Run("churn json auto-loads repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "# Auto ignore\nvendor/**  \n\nsrc/gen/**\n")

		for _, subcmd := range []string{"churn", "hotspot"} {
			out, err := runChurnCmdInDir(dir, []string{subcmd, "-d", "2", "-f", "json"})
			if err != nil {
				t.Fatalf("%s failed: %v\nOutput: %s", subcmd, err, out)
			}
			paths := parseChurnPaths(t, out)
			if _, ok := paths["vendor/lib/"]; ok {
				t.Errorf("%s: expected vendor/lib/ to be excluded, got: %v", subcmd, paths)
			}
			if _, ok := paths["src/gen/"]; ok {
				t.Errorf("%s: expected src/gen/ to be excluded, got: %v", subcmd, paths)
			}
			if paths["src/app/"] != 2 || paths["src/sub/"] != 1 || paths["docs/guide/"] != 1 {
				t.Errorf("%s: unexpected remaining entries: %v", subcmd, paths)
			}
		}
	})

	t.Run("subdirectory run loads only repo-root ignore", func(t *testing.T) {
		t.Run("root and subdirectory ignore both present", func(t *testing.T) {
			writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\n")
			writeTempFile(t, filepath.Join(subDir, cmd.DefaultIgnoreFileName), "src/app/**\ndocs/**\nsrc/sub/**\n")

			out, err := runChurnCmdInDir(subDir, []string{"churn", "-t", "../..", "-d", "2", "-f", "json"})
			if err != nil {
				t.Fatalf("churn failed: %v\nOutput: %s", err, out)
			}
			paths := parseChurnPaths(t, out)
			if _, ok := paths["vendor/lib/"]; ok {
				t.Errorf("expected vendor/lib/ to be excluded by root ignore, got: %v", paths)
			}
			if paths["src/app/"] != 2 || paths["src/sub/"] != 1 || paths["docs/guide/"] != 1 {
				t.Errorf("expected subdirectory ignore file to be ignored, got: %v", paths)
			}
		})

		t.Run("subdirectory ignore alone is not loaded", func(t *testing.T) {
			writeTempFile(t, filepath.Join(subDir, cmd.DefaultIgnoreFileName), "vendor/**\nsrc/app/**\n")

			out, err := runChurnCmdInDir(subDir, []string{"churn", "-t", "../..", "-d", "2", "-f", "json"})
			if err != nil {
				t.Fatalf("churn failed: %v\nOutput: %s", err, out)
			}
			paths := parseChurnPaths(t, out)
			if paths["vendor/lib/"] != 1 || paths["src/app/"] != 2 {
				t.Errorf("expected subdirectory ignore file alone not to exclude anything, got: %v", paths)
			}
		})
	})

	t.Run("explicit --exclude-from suppresses repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\n")
		explicitFile := writeExternalIgnore(t, "docs/**\n")

		out, err := runChurnCmdInDir(dir, []string{"churn", "--exclude-from", explicitFile, "-d", "2", "-f", "json"})
		if err != nil {
			t.Fatalf("churn failed: %v\nOutput: %s", err, out)
		}
		paths := parseChurnPaths(t, out)
		if paths["vendor/lib/"] != 1 {
			t.Errorf("expected vendor/lib/ NOT to be excluded when --exclude-from is set, got: %v", paths)
		}
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded by --exclude-from, got: %v", paths)
		}
	})

	t.Run("removed --exclude-file flag fails with exit code 2", func(t *testing.T) {
		explicitFile := writeExternalIgnore(t, "docs/**\n")
		binPath := buildTestBinary(t)

		for _, subcmd := range []string{"churn", "hotspot"} {
			t.Run(subcmd, func(t *testing.T) {
				_, err := runChurnCmdInDir(dir, []string{subcmd, "--exclude-file", explicitFile, "-d", "2", "-f", "json"})
				if err == nil {
					t.Fatalf("%s: expected error for removed --exclude-file flag, got nil", subcmd)
				}
				if !strings.Contains(err.Error(), "unknown flag: --exclude-file") {
					t.Errorf("%s: expected unknown flag error, got: %v", subcmd, err)
				}

				stdout, stderr, code := runBinaryInDir(t, binPath, dir, subcmd, "--exclude-file", explicitFile, "-d", "2", "-f", "json")
				if code != 2 {
					t.Errorf("%s: expected exit code 2, got %d (stdout=%q, stderr=%q)", subcmd, code, stdout, stderr)
				}
				if stdout != "" {
					t.Errorf("%s: expected empty stdout on unknown flag error, got %q", subcmd, stdout)
				}
				if !strings.Contains(stderr, "unknown flag: --exclude-file") {
					t.Errorf("%s: expected stderr to mention unknown flag --exclude-file, got %q", subcmd, stderr)
				}
			})
		}
	})

	t.Run("combines -e with auto-loaded repo-root ignore", func(t *testing.T) {
		writeTempFile(t, filepath.Join(dir, cmd.DefaultIgnoreFileName), "vendor/**\n")

		out, err := runChurnCmdInDir(dir, []string{"churn", "-e", "docs/**", "-d", "2", "-f", "json"})
		if err != nil {
			t.Fatalf("churn failed: %v\nOutput: %s", err, out)
		}
		paths := parseChurnPaths(t, out)
		if _, ok := paths["vendor/lib/"]; ok {
			t.Errorf("expected vendor/lib/ to be excluded by root ignore, got: %v", paths)
		}
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded by -e, got: %v", paths)
		}
		if paths["src/app/"] != 2 || paths["src/gen/"] != 1 || paths["src/sub/"] != 1 {
			t.Errorf("unexpected remaining entries: %v", paths)
		}
	})

	t.Run("directory repo-root ignore fails with exit code 2 unless overridden", func(t *testing.T) {
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		if err := os.Mkdir(ignorePath, 0755); err != nil {
			t.Fatalf("failed to mkdir %s: %v", ignorePath, err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(ignorePath) })

		_, err := runChurnCmdInDir(dir, []string{"churn", "-d", "2", "-f", "json"})
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("expected exit code 2 error for directory ignore file, got %v", err)
		}

		explicitFile := writeExternalIgnore(t, "docs/**\n")
		out, err := runChurnCmdInDir(dir, []string{"churn", "--exclude-from", explicitFile, "-d", "2", "-f", "json"})
		if err != nil {
			t.Fatalf("expected --exclude-from to override directory ignore file, got error: %v", err)
		}
		paths := parseChurnPaths(t, out)
		if paths["vendor/lib/"] != 1 {
			t.Errorf("expected vendor/lib/ to be included, got: %v", paths)
		}
		if _, ok := paths["docs/guide/"]; ok {
			t.Errorf("expected docs/guide/ to be excluded, got: %v", paths)
		}
	})
}

func TestE2E_ChurnGitignoreExcludeSyntax(t *testing.T) {
	dir, repo := setupTestRepo(t)
	defer os.RemoveAll(dir)

	_ = commitFile(t, repo, dir, "vendor/drop.go", "package vendor\n", "vendor drop")
	_ = commitFile(t, repo, dir, "vendor/keep.go", "package vendor\n", "vendor keep")
	_ = commitFile(t, repo, dir, "pkg/vendor/nested.go", "package vendor\n", "nested vendor")
	_ = commitFile(t, repo, dir, "src/main.go", "package src\n", "src main")
	_ = commitFile(t, repo, dir, "src/sub/deep.go", "package sub\n", "src sub deep")
	_ = commitFile(t, repo, dir, "a/b/c/match.go", "package c\n", "b/c match")
	_ = commitFile(t, repo, dir, "app.js", "console.log(1)\n", "app js")
	_ = commitFile(t, repo, dir, "app.{js,ts}", "literal\n", "app literal braces")
	_ = commitFile(t, repo, dir, "#hash.txt", "hash\n", "hash file")
	_ = commitFile(t, repo, dir, "!bang.txt", "bang\n", "bang file")

	runJSON := func(t *testing.T, extraArgs ...string) model.ChurnReport {
		t.Helper()
		args := append([]string{"churn", "-d", "4", "-f", "json"}, extraArgs...)
		out, err := runChurnCmdInDir(dir, args)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", args, err, out)
		}
		var rep model.ChurnReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse churn JSON: %v\nOutput: %s", err, out)
		}
		return rep
	}

	filesByPath := func(rep model.ChurnReport) map[string]int {
		m := make(map[string]int, len(rep.Entries))
		for _, e := range rep.Entries {
			m[e.Path] = e.Files
		}
		return m
	}

	t.Run("default ignore file with gitignore syntax", func(t *testing.T) {
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		content := "" +
			"# comment\n" +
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
		m := filesByPath(rep)
		if m["vendor/"] != 1 {
			t.Errorf("expected vendor/ with 1 file (keep.go), got: %v", m)
		}
		if _, ok := m["pkg/vendor/"]; ok {
			t.Errorf("expected pkg/vendor/ excluded, got: %v", m)
		}
		if _, ok := m["src/"]; ok {
			t.Errorf("expected src/ (main.go) excluded by src/**.go, got: %v", m)
		}
		if m["src/sub/"] != 1 {
			t.Errorf("expected src/sub/deep.go kept, got: %v", m)
		}
		if _, ok := m["a/b/c/"]; ok {
			t.Errorf("expected a/b/c/ excluded by **/b/c, got: %v", m)
		}
		if m["."] != 1 {
			t.Errorf("expected only app.js in root files ('.'), got: %v", m)
		}
	})

	t.Run("CLI -e negation overrides .git-dirstat-ignore", func(t *testing.T) {
		ignorePath := filepath.Join(dir, cmd.DefaultIgnoreFileName)
		if err := os.WriteFile(ignorePath, []byte("vendor/\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}
		t.Cleanup(func() { _ = os.Remove(ignorePath) })

		rep := runJSON(t, "-e", "!vendor/keep.go")
		m := filesByPath(rep)
		if m["vendor/"] != 1 {
			t.Errorf("expected CLI -e '!vendor/keep.go' to override .git-dirstat-ignore, got: %v", m)
		}
		if _, ok := m["pkg/vendor/"]; ok {
			t.Errorf("expected pkg/vendor/ to remain excluded, got: %v", m)
		}
	})

	t.Run("CLI -e negation overrides --exclude-from", func(t *testing.T) {
		ignoreFile := filepath.Join(t.TempDir(), "churn.ignore")
		if err := os.WriteFile(ignoreFile, []byte("vendor/\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}

		rep := runJSON(t, "--exclude-from", ignoreFile, "-e", "!vendor/drop.go")
		m := filesByPath(rep)
		if m["vendor/"] != 1 {
			t.Errorf("expected CLI -e '!vendor/drop.go' to override --exclude-from, got: %v", m)
		}
		if _, ok := m["pkg/vendor/"]; ok {
			t.Errorf("expected pkg/vendor/ to remain excluded, got: %v", m)
		}
	})

	t.Run("CLI -e /** excludes all except negated path", func(t *testing.T) {
		rep := runJSON(t, "-e", "/**", "-e", "!src/main.go")
		m := filesByPath(rep)
		if len(m) != 1 || m["src/"] != 1 {
			t.Errorf("expected only src/main.go, got: %v", m)
		}
	})

	t.Run("escaped trailing space filename", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows strips trailing spaces from filenames")
		}
		spaceDir, spaceRepo := setupTestRepo(t)
		defer os.RemoveAll(spaceDir)

		_ = commitFile(t, spaceRepo, spaceDir, "trailing ", "space\n", "trailing space file")

		ignorePath := filepath.Join(spaceDir, cmd.DefaultIgnoreFileName)
		if err := os.WriteFile(ignorePath, []byte(`trailing\   `+"\n"), 0644); err != nil {
			t.Fatalf("failed to write ignore file: %v", err)
		}

		out, err := runChurnCmdInDir(spaceDir, []string{"churn", "-d", "2", "-f", "json"})
		if err != nil {
			t.Fatalf("churn failed: %v\nOutput: %s", err, out)
		}
		var rep model.ChurnReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse churn JSON: %v\nOutput: %s", err, out)
		}
		if len(rep.Entries) != 0 {
			t.Errorf("expected trailing space file excluded, got: %v", rep.Entries)
		}

		out, err = runChurnCmdInDir(spaceDir, []string{"churn", "-d", "2", "-f", "json", "-e", `!trailing\ `})
		if err != nil {
			t.Fatalf("churn with -e failed: %v\nOutput: %s", err, out)
		}
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("failed to parse churn JSON: %v\nOutput: %s", err, out)
		}
		if len(rep.Entries) != 1 || rep.Entries[0].Files != 1 {
			t.Errorf("expected trailing space file re-included, got: %v", rep.Entries)
		}
	})
}
