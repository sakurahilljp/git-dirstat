package test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/cmd"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func runChurnCmdInDir(dir string, args []string) (string, error) {
	return runCmdInDir(dir, args...)
}

func TestE2E_Churn(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)

	// Commit 1 (root): initial setup
	_ = commitFile(t, dir, "src/main.go", "package main\n\nfunc main() {}\n", "initial commit")
	_ = commitFile(t, dir, "docs/readme.md", "# Project\n", "add docs")

	// Commit 2: update src/main.go and add src/util.go
	_ = commitFile(t, dir, "src/main.go", "package main\n\nfunc main() {\n\tprintln(\"run\")\n}\n", "update main")
	_ = commitFile(t, dir, "src/util.go", "package main\n\nfunc helper() {}\n", "add util")

	// Commit 3: update src/main.go again
	_ = commitFile(t, dir, "src/main.go", "package main\n\nfunc main() {\n\tprintln(\"v2\")\n}\n", "update main again")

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
	t.Parallel()
	dir := setupTestRepo(t)

	_ = commitFile(t, dir, "src/app/main.go", "package app\nfunc main() {}\n", "add app")
	_ = commitFile(t, dir, "src/gen/generated.go", "package gen\nvar x = 1\n", "add gen")
	_ = commitFile(t, dir, "src/sub/keep.go", "package sub\nfunc keep() {}\n", "add sub")
	_ = commitFile(t, dir, "vendor/lib/lib.go", "package lib\nfunc lib() {}\n", "add vendor")
	_ = commitFile(t, dir, "docs/guide/page.md", "# Guide\n", "add docs")
	_ = commitFile(t, dir, "src/app/main.go", "package app\nfunc main() { println(1) }\n", "update app")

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
	t.Parallel()
	dir := setupTestRepo(t)

	_ = commitFile(t, dir, "vendor/drop.go", "package vendor\n", "vendor drop")
	_ = commitFile(t, dir, "vendor/keep.go", "package vendor\n", "vendor keep")
	_ = commitFile(t, dir, "pkg/vendor/nested.go", "package vendor\n", "nested vendor")
	_ = commitFile(t, dir, "src/main.go", "package src\n", "src main")
	_ = commitFile(t, dir, "src/sub/deep.go", "package sub\n", "src sub deep")
	_ = commitFile(t, dir, "a/b/c/match.go", "package c\n", "b/c match")
	_ = commitFile(t, dir, "app.js", "console.log(1)\n", "app js")
	_ = commitFile(t, dir, "app.{js,ts}", "literal\n", "app literal braces")
	_ = commitFile(t, dir, "#hash.txt", "hash\n", "hash file")
	_ = commitFile(t, dir, "!bang.txt", "bang\n", "bang file")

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
		spaceDir := setupTestRepo(t)

		_ = commitFile(t, spaceDir, "trailing ", "space\n", "trailing space file")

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

func TestE2E_ChurnTargetPathspecAndMaxCount(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)

	_ = commitFile(t, dir, "src/api/keep.go", "v1\n", "init api")
	_ = commitFile(t, dir, "src/api/drop.go", "v1\n", "drop api")
	_ = commitFile(t, dir, "src/api/gen/reinclude.go", "v1\n", "gen api")
	_ = commitFile(t, dir, "src/api2/sibling.go", "v1\n", "sibling")

	// Normal --no-ff merge modifying src/api/keep.go
	runTestGit(t, dir, "checkout", "-b", "feat-real")
	_ = commitFile(t, dir, "src/api/keep.go", "v2\n", "feat api")
	runTestGit(t, dir, "checkout", "-")
	_ = commitFile(t, dir, "other/m1.go", "m1\n", "main other")
	runTestGit(t, dir, "merge", "--no-ff", "feat-real", "-m", "real-merge")

	// `-s ours` merge whose side branch modified src/api/keep.go
	runTestGit(t, dir, "checkout", "-b", "feat-ours")
	_ = commitFile(t, dir, "src/api/keep.go", "ours-side\n", "feat ours api")
	runTestGit(t, dir, "checkout", "-")
	_ = commitFile(t, dir, "other/m2.go", "m2\n", "main other 2")
	runTestGit(t, dir, "merge", "-s", "ours", "feat-ours", "-m", "ours-merge")

	_ = commitFile(t, dir, "dir[1]/item.go", "b1\n", "bracket")
	_ = commitFile(t, dir, "other/latest.go", "latest\n", "latest non-api commit")

	if err := os.WriteFile(filepath.Join(dir, cmd.DefaultIgnoreFileName), []byte("drop.go\ngen/\n"), 0o644); err != nil {
		t.Fatalf("write ignore file: %v", err)
	}

	runJSON := func(args ...string) model.ChurnReport {
		t.Helper()
		full := append([]string{"churn", "-f", "json", "-d", "2"}, args...)
		out, err := runChurnCmdInDir(dir, full)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", full, err, out)
		}
		var rep model.ChurnReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("parse churn JSON: %v\nOutput: %s", err, out)
		}
		return rep
	}

	assertChurnEntries := func(want map[string][2]int, entries []model.ChurnEntry, label string) {
		t.Helper()
		if len(entries) != len(want) {
			t.Errorf("%s len(Entries) = %d, want %d (entries=%v)", label, len(entries), len(want), entries)
		}
		for _, e := range entries {
			wantPair, ok := want[e.Path]
			if !ok {
				t.Errorf("%s unexpected entry path %q (entries=%v)", label, e.Path, entries)
				continue
			}
			gotPair := [2]int{e.Files, e.Commits}
			if gotPair != wantPair {
				t.Errorf("%s entry %q (files, commits) = %v, want %v", label, e.Path, gotPair, wantPair)
			}
		}
	}

	// -t src/api with auto-loaded ignore + CLI negation (no merges): init + feat api + feat ours + gen api = 4 commits
	repNoMerge := runJSON("-t", "src/api", "-e", "!src/api/gen/reinclude.go")
	if repNoMerge.Summary.TotalFiles != 2 || repNoMerge.Summary.TotalCommits != 4 {
		t.Errorf("no-merges -t src/api got files=%d commits=%d, want files=2 commits=4 (entries=%v)",
			repNoMerge.Summary.TotalFiles, repNoMerge.Summary.TotalCommits, repNoMerge.Entries)
	}
	assertChurnEntries(map[string][2]int{"src/api/": {1, 3}, "src/api/gen/": {1, 1}}, repNoMerge.Entries, "no-merges -t src/api")

	// -t src/api with --no-merges=false includes real-merge (+1 commit = 5), excludes ours-merge
	repWithMerge := runJSON("-t", "src/api", "--no-merges=false", "-e", "!src/api/gen/reinclude.go")
	if repWithMerge.Summary.TotalFiles != 2 || repWithMerge.Summary.TotalCommits != 5 {
		t.Errorf("--no-merges=false -t src/api got files=%d commits=%d, want files=2 commits=5 (entries=%v)",
			repWithMerge.Summary.TotalFiles, repWithMerge.Summary.TotalCommits, repWithMerge.Entries)
	}
	assertChurnEntries(map[string][2]int{"src/api/": {1, 4}, "src/api/gen/": {1, 1}}, repWithMerge.Entries, "--no-merges=false -t src/api")

	// -n 1 inspects only the latest repo commit ("latest non-api commit"), so -t src/api returns 0 commits.
	repMax := runJSON("-n", "1", "-t", "src/api")
	if repMax.Summary.TotalFiles != 0 || repMax.Summary.TotalCommits != 0 || len(repMax.Entries) != 0 {
		t.Errorf("-n 1 -t src/api expected 0 files/commits, got files=%d commits=%d entries=%v",
			repMax.Summary.TotalFiles, repMax.Summary.TotalCommits, repMax.Entries)
	}

	// Glob metacharacter directory fallback
	repMeta := runJSON("-t", "dir[1]")
	if repMeta.Summary.TotalFiles != 1 || repMeta.Summary.TotalCommits != 1 {
		t.Errorf("-t dir[1] got files=%d commits=%d, want 1/1 (entries=%v)",
			repMeta.Summary.TotalFiles, repMeta.Summary.TotalCommits, repMeta.Entries)
	}
	assertChurnEntries(map[string][2]int{"dir[1]/": {1, 1}}, repMeta.Entries, "-t dir[1]")
}

func TestE2E_Churn_IgnoreAllSpace(t *testing.T) {
	t.Parallel()
	dir := setupTestRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")

	_ = commitFile(t, dir, "ws/only.txt", "alpha\nbeta\n", "add ws file")
	_ = commitFile(t, dir, "mixed/app.go", "package mixed\n\tx := 1\ny := 2\n", "add mixed file")
	_ = commitFile(t, dir, "ws/only.txt", "alpha   \n\tbeta\n", "ws only edit")
	_ = commitFile(t, dir, "mixed/app.go", "package mixed\n    x := 1\ny := 3\n", "mixed edit")

	runJSON := func(t *testing.T, args ...string) model.ChurnReport {
		t.Helper()
		full := append([]string{"churn", "-f", "json"}, args...)
		out, err := runChurnCmdInDir(dir, full)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", full, err, out)
		}
		var rep model.ChurnReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("parse churn JSON: %v\nOutput: %s", err, out)
		}
		return rep
	}

	byPath := func(rep model.ChurnReport) map[string]model.ChurnEntry {
		m := make(map[string]model.ChurnEntry, len(rep.Entries))
		for _, e := range rep.Entries {
			m[e.Path] = e
		}
		return m
	}

	t.Run("default churn without -w vs -w and --ignore-all-space", func(t *testing.T) {
		defRep := runJSON(t)
		if defRep.Summary.TotalCommits != 4 {
			t.Fatalf("default TotalCommits = %d, want 4", defRep.Summary.TotalCommits)
		}
		defMap := byPath(defRep)
		if e := defMap["ws/"]; e.Commits != 2 || e.Added != 4 || e.Deleted != 2 {
			t.Errorf("default ws/ = %+v, want commits=2 added=4 deleted=2", e)
		}
		if e := defMap["mixed/"]; e.Commits != 2 || e.Added != 5 || e.Deleted != 2 {
			t.Errorf("default mixed/ = %+v, want commits=2 added=5 deleted=2", e)
		}

		for _, flag := range []string{"-w", "--ignore-all-space"} {
			rep := runJSON(t, flag)
			if rep.Summary.TotalCommits != 3 {
				t.Fatalf("%s TotalCommits = %d, want 3 (entries=%+v)", flag, rep.Summary.TotalCommits, rep.Entries)
			}
			m := byPath(rep)
			if e := m["ws/"]; e.Commits != 1 || e.Added != 2 || e.Deleted != 0 {
				t.Errorf("%s ws/ = %+v, want commits=1 added=2 deleted=0", flag, e)
			}
			if e := m["mixed/"]; e.Commits != 2 || e.Added != 4 || e.Deleted != 1 {
				t.Errorf("%s mixed/ = %+v, want commits=2 added=4 deleted=1", flag, e)
			}
		}
	})

	t.Run("churn --fast without -w vs -w and --ignore-all-space", func(t *testing.T) {
		defRep := runJSON(t, "--fast")
		if defRep.Summary.TotalCommits != 4 {
			t.Fatalf("fast default TotalCommits = %d, want 4", defRep.Summary.TotalCommits)
		}
		defMap := byPath(defRep)
		if e := defMap["ws/"]; e.Commits != 2 || e.Added != 0 || e.Deleted != 0 {
			t.Errorf("fast default ws/ = %+v, want commits=2 added=0 deleted=0", e)
		}

		for _, flag := range []string{"-w", "--ignore-all-space"} {
			rep := runJSON(t, "--fast", flag)
			if rep.Summary.TotalCommits != 3 {
				t.Fatalf("fast %s TotalCommits = %d, want 3 (entries=%+v)", flag, rep.Summary.TotalCommits, rep.Entries)
			}
			m := byPath(rep)
			if e := m["ws/"]; e.Commits != 1 || e.Added != 0 || e.Deleted != 0 {
				t.Errorf("fast %s ws/ = %+v, want commits=1 added=0 deleted=0", flag, e)
			}
			if e := m["mixed/"]; e.Commits != 2 || e.Added != 0 || e.Deleted != 0 {
				t.Errorf("fast %s mixed/ = %+v, want commits=2 added=0 deleted=0", flag, e)
			}
		}
	})
}

func TestE2E_Churn_ThresholdFilter(t *testing.T) {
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

	// highcommit/: 3 commits (50.0% of commits), churn 3 (3.0% of churn)
	_ = commitFile(t, dir, "highcommit/a.go", "v1\n", "hc 1")
	_ = commitFile(t, dir, "highcommit/a.go", "v1\nv2\n", "hc 2")
	_ = commitFile(t, dir, "highcommit/a.go", "v1\nv2\nv3\n", "hc 3")
	// highchurn/: 1 commit (16.7% of commits), churn 90 (90.0% of churn)
	_ = commitFile(t, dir, "highchurn/b.go", numberedLines("hc-line", 90), "high churn")
	// mid/: 1 commit (16.7% of commits), churn 7 (7.0% of churn)
	_ = commitFile(t, dir, "mid/c.go", numberedLines("mid-line", 7), "mid churn")
	// bin/: 1 binary commit (16.7% of commits), churn 0 (0.0% of churn)
	binPath := filepath.Join(dir, "bin", "d.bin")
	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02, 0x00}, 0o644); err != nil {
		t.Fatalf("write bin: %v", err)
	}
	runTestGit(t, dir, "add", "--", "bin/d.bin")
	runTestGit(t, dir, "commit", "-m", "binary commit")

	wantSummary := model.ChurnSummary{
		TotalCommits: 6, TotalFiles: 4, TotalAdded: 100, TotalDeleted: 0, TotalChurn: 100,
	}

	runJSON := func(t *testing.T, args ...string) (string, model.ChurnReport) {
		t.Helper()
		full := append([]string{"churn", "-f", "json"}, args...)
		out, err := runChurnCmdInDir(dir, full)
		if err != nil {
			t.Fatalf("args %v failed: %v\nOutput: %s", full, err, out)
		}
		var rep model.ChurnReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("parse churn JSON: %v\nOutput: %s", err, out)
		}
		return out, rep
	}

	t.Run("min_percent_with_sort_commits", func(t *testing.T) {
		_, rep := runJSON(t, "--sort", "commits", "--min-percent", "40")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 1 || rep.Entries[0].Path != "highcommit/" || rep.Entries[0].Percent != 50.0 {
			t.Errorf("Entries = %+v, want [highcommit/ 50.0%%]", rep.Entries)
		}
	})

	t.Run("min_percent_with_sort_churn", func(t *testing.T) {
		_, rep := runJSON(t, "--sort", "churn", "--min-percent", "40")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 1 || rep.Entries[0].Path != "highchurn/" || rep.Entries[0].Percent != 90.0 {
			t.Errorf("Entries = %+v, want [highchurn/ 90.0%%]", rep.Entries)
		}
	})

	t.Run("min_lines_filters_on_churn", func(t *testing.T) {
		_, rep := runJSON(t, "--sort", "commits", "--min-lines", "5")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 2 || rep.Entries[0].Path != "highchurn/" || rep.Entries[1].Path != "mid/" {
			t.Errorf("Entries = %+v, want [highchurn/ mid/]", rep.Entries)
		}
	})

	t.Run("filter_applied_before_top", func(t *testing.T) {
		_, rep := runJSON(t, "--sort", "commits", "--min-lines", "5", "--top", "1")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 1 || rep.Entries[0].Path != "highchurn/" {
			t.Errorf("Entries = %+v, want [highchurn/]", rep.Entries)
		}
	})

	t.Run("combined_min_percent_and_min_lines", func(t *testing.T) {
		_, rep := runJSON(t, "--sort", "churn", "--min-percent", "5", "--min-lines", "10")
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 1 || rep.Entries[0].Path != "highchurn/" {
			t.Errorf("Entries = %+v, want [highchurn/]", rep.Entries)
		}
	})

	t.Run("all_filtered_emits_empty_json_array", func(t *testing.T) {
		raw, rep := runJSON(t, "--sort", "churn", "--min-percent", "95")
		if !strings.Contains(raw, `"entries": []`) {
			t.Errorf("expected empty entries array in JSON, got:\n%s", raw)
		}
		if rep.Entries == nil || len(rep.Entries) != 0 {
			t.Errorf("Entries = %#v, want empty non-nil slice", rep.Entries)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
	})

	t.Run("invalid_flags_exit_code_2", func(t *testing.T) {
		binPath := buildTestBinary(t)
		cases := [][]string{
			{"churn", "--min-percent", "-0.1"},
			{"churn", "--min-percent", "100.1"},
			{"churn", "--min-percent", "NaN"},
			{"churn", "--min-percent", "+Inf"},
			{"churn", "--min-percent", "-Inf"},
			{"churn", "--min-lines", "-1"},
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
