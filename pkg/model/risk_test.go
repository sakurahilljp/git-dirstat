package model

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRiskLevel_StringAndBadge(t *testing.T) {
	tests := []struct {
		name      string
		level     RiskLevel
		wantStr   string
		wantBadge string
	}{
		{name: "none", level: RiskNone, wantStr: "", wantBadge: ""},
		{name: "low", level: RiskLow, wantStr: "LOW", wantBadge: ""},
		{name: "medium", level: RiskMedium, wantStr: "MED", wantBadge: "[~]"},
		{name: "high", level: RiskHigh, wantStr: "HIGH", wantBadge: "[!]"},
		{name: "unknown_negative", level: RiskLevel(-1), wantStr: "", wantBadge: ""},
		{name: "unknown_large", level: RiskLevel(99), wantStr: "", wantBadge: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.level.String(); got != tc.wantStr {
				t.Errorf("RiskLevel(%d).String() = %q, want %q", tc.level, got, tc.wantStr)
			}
			if got := tc.level.Badge(); got != tc.wantBadge {
				t.Errorf("RiskLevel(%d).Badge() = %q, want %q", tc.level, got, tc.wantBadge)
			}
		})
	}
}

func TestNormalizeRiskDirPath(t *testing.T) {
	backslashWant := filepath.ToSlash(`pkg\tui\`)
	if runtime.GOOS == "windows" {
		backslashWant = "pkg/tui"
	}

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "whitespace_only", input: "   \t ", want: ""},
		{name: "dot", input: ".", want: ""},
		{name: "dot_slash", input: "./", want: ""},
		{name: "root_slash", input: "/", want: ""},
		{name: "multiple_slashes_root", input: "///", want: ""},
		{name: "trailing_slash", input: "pkg/tui/", want: "pkg/tui"},
		{name: "leading_and_trailing_slash", input: "/pkg/tui/", want: "pkg/tui"},
		{name: "already_normalized", input: "pkg/tui", want: "pkg/tui"},
		{name: "dot_prefix_and_clean", input: "./pkg/tui/./sub/..", want: "pkg/tui"},
		{name: "duplicate_internal_slashes", input: "pkg//tui/", want: "pkg/tui"},
		{name: "surrounding_whitespace", input: "  /pkg/tui/  ", want: "pkg/tui"},
		{name: "backslashes_os_semantics", input: `pkg\tui\`, want: backslashWant},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeRiskDirPath(tc.input); got != tc.want {
				t.Errorf("NormalizeRiskDirPath(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestNormalizeRiskFileAndDirPathParity(t *testing.T) {
	backslashWant := filepath.ToSlash(`pkg\tui\`)
	if runtime.GOOS == "windows" {
		backslashWant = "pkg/tui"
	}

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "whitespace_spaces", input: "   ", want: ""},
		{name: "whitespace_tabs_newlines", input: " \t\n ", want: ""},
		{name: "dot", input: ".", want: ""},
		{name: "dot_slash", input: "./", want: ""},
		{name: "root_slash", input: "/", want: ""},
		{name: "triple_slash", input: "///", want: ""},
		{name: "dot_slash_parent_collapse_trailing_slash", input: "./pkg/a/../b/", want: "pkg/b"},
		{name: "leading_slash_file", input: "/pkg/file.go", want: "pkg/file.go"},
		{name: "dot_slash_file", input: "./pkg/file.go", want: "pkg/file.go"},
		{name: "double_leading_slash_file", input: "//pkg/b.go", want: "pkg/b.go"},
		{name: "internal_dup_slashes_and_dotdot", input: "  /pkg//a/../b/./file.go  ", want: "pkg/b/file.go"},
		{name: "deep_nested_file", input: "/a/b/c/d/file.go", want: "a/b/c/d/file.go"},
		{name: "single_root_file", input: "README.md", want: "README.md"},
		{name: "leading_slash_root_file", input: "/README.md", want: "README.md"},
		{name: "relative_parent_traversal", input: "../up/file.go", want: "../up/file.go"},
		{name: "backslashes_os_semantics", input: `pkg\tui\`, want: backslashWant},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotFile := NormalizeRiskFilePath(tc.input)
			gotDir := NormalizeRiskDirPath(tc.input)
			if gotFile != tc.want {
				t.Errorf("NormalizeRiskFilePath(%q) = %q, want %q", tc.input, gotFile, tc.want)
			}
			if gotDir != tc.want {
				t.Errorf("NormalizeRiskDirPath(%q) = %q, want %q", tc.input, gotDir, tc.want)
			}
			if gotFile != gotDir {
				t.Errorf("parity mismatch for %q: file=%q, dir=%q", tc.input, gotFile, gotDir)
			}
		})
	}
}

func TestClassifyCommitSubject(t *testing.T) {
	tests := []struct {
		name       string
		subject    string
		wantFix    bool
		wantRevert bool
	}{
		{name: "empty", subject: "", wantFix: false, wantRevert: false},
		{name: "whitespace_only", subject: "   \t\n  ", wantFix: false, wantRevert: false},
		{name: "fix_colon", subject: "fix: handle nil pointer", wantFix: true, wantRevert: false},
		{name: "fixes_issue", subject: "fixes #123", wantFix: true, wantRevert: false},
		{name: "fixed_bug", subject: "fixed bug in parser", wantFix: true, wantRevert: false},
		{name: "bugfix", subject: "bugfix: off-by-one", wantFix: true, wantRevert: false},
		{name: "hotfix", subject: "HOTFIX production panic", wantFix: true, wantRevert: false},
		{name: "bug_word", subject: "resolve crash bug", wantFix: true, wantRevert: false},
		{name: "revert_plain", subject: "revert previous optimization", wantFix: false, wantRevert: true},
		{name: "reverted", subject: "reverted config change", wantFix: false, wantRevert: true},
		{name: "rollback", subject: "rollback schema migration", wantFix: false, wantRevert: true},
		{name: "revert_quoted_fix", subject: `Revert "fix: something"`, wantFix: false, wantRevert: true},
		{name: "revert_colon", subject: "Revert: fix crash on startup", wantFix: false, wantRevert: true},
		{name: "revert_no_space_quote", subject: `revert"fix: something"`, wantFix: false, wantRevert: true},
		{name: "multiline_body_only_fix_LF", subject: "chore: cleanup\n\nThis mentions fix: in body", wantFix: false, wantRevert: false},
		{name: "multiline_body_only_revert_CRLF", subject: "chore: cleanup\r\n\r\nrevert old commit", wantFix: false, wantRevert: false},
		{name: "multiline_body_only_fix_CR", subject: "chore: cleanup\rbugfix in body", wantFix: false, wantRevert: false},
		{name: "multiline_subject_fix_body_revert", subject: "fix: edge case\n\nDoes not revert prior PR", wantFix: true, wantRevert: false},
		{name: "prefix_no_match", subject: "feat: add prefix helper", wantFix: false, wantRevert: false},
		{name: "fixture_no_match", subject: "test: add fixture data", wantFix: false, wantRevert: false},
		{name: "suffix_no_match", subject: "chore: trim suffix", wantFix: false, wantRevert: false},
		{name: "debug_no_match", subject: "chore: remove debug logs", wantFix: false, wantRevert: false},
		{name: "refactor_no_match", subject: "refactor: simplify renderer", wantFix: false, wantRevert: false},
		{name: "non_word_variants", subject: "feat: prefixed buggy unfixed helper", wantFix: false, wantRevert: false},
		{name: "crlf_subject_fix", subject: "fix: crlf\r\nbody", wantFix: true, wantRevert: false},
		{name: "leading_spaces_revert", subject: "  Revert: bad deploy\nbody", wantFix: false, wantRevert: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotFix, gotRevert := ClassifyCommitSubject(tc.subject)
			if gotFix != tc.wantFix || gotRevert != tc.wantRevert {
				t.Errorf("ClassifyCommitSubject(%q) = (isFix=%v, isRevert=%v), want (%v, %v)",
					tc.subject, gotFix, gotRevert, tc.wantFix, tc.wantRevert)
			}
		})
	}
}

func TestComputeFileRiskScore(t *testing.T) {
	t.Run("dimension_boundaries", func(t *testing.T) {
		commitCases := []struct {
			commits int
			want    int
		}{
			{-1, 0}, {0, 0}, {1, 0}, {2, 1}, {3, 1}, {4, 2}, {5, 2}, {6, 3}, {10, 3},
		}
		for _, tc := range commitCases {
			t.Run(fmt.Sprintf("commits_%d", tc.commits), func(t *testing.T) {
				score, _ := ComputeFileRiskScore(tc.commits, 0, 0, 0, 0)
				if score != tc.want {
					t.Errorf("commits=%d: score=%d, want %d", tc.commits, score, tc.want)
				}
			})
		}

		authorCases := []struct {
			authors int
			want    int
		}{
			{-1, 0}, {0, 0}, {1, 0}, {2, 2}, {3, 3}, {5, 3},
		}
		for _, tc := range authorCases {
			t.Run(fmt.Sprintf("authors_%d", tc.authors), func(t *testing.T) {
				score, _ := ComputeFileRiskScore(0, tc.authors, 0, 0, 0)
				if score != tc.want {
					t.Errorf("authors=%d: score=%d, want %d", tc.authors, score, tc.want)
				}
			})
		}

		fixCases := []struct {
			fix  int
			want int
		}{
			{-1, 0}, {0, 0}, {1, 2}, {2, 3}, {4, 3},
		}
		for _, tc := range fixCases {
			t.Run(fmt.Sprintf("fix_%d", tc.fix), func(t *testing.T) {
				score, _ := ComputeFileRiskScore(0, 0, tc.fix, 0, 0)
				if score != tc.want {
					t.Errorf("fix=%d: score=%d, want %d", tc.fix, score, tc.want)
				}
			})
		}

		revertCases := []struct {
			revert int
			want   int
		}{
			{-1, 0}, {0, 0}, {1, 3}, {3, 3},
		}
		for _, tc := range revertCases {
			t.Run(fmt.Sprintf("revert_%d", tc.revert), func(t *testing.T) {
				score, _ := ComputeFileRiskScore(0, 0, 0, tc.revert, 0)
				if score != tc.want {
					t.Errorf("revert=%d: score=%d, want %d", tc.revert, score, tc.want)
				}
			})
		}

		lineCases := []struct {
			lines int
			want  int
		}{
			{-10, 0}, {0, 0}, {99, 0}, {100, 1}, {299, 1}, {300, 2}, {1000, 2},
		}
		for _, tc := range lineCases {
			t.Run(fmt.Sprintf("changedLines_%d", tc.lines), func(t *testing.T) {
				score, _ := ComputeFileRiskScore(0, 0, 0, 0, tc.lines)
				if score != tc.want {
					t.Errorf("changedLines=%d: score=%d, want %d", tc.lines, score, tc.want)
				}
			})
		}
	})

	t.Run("level_tier_boundaries", func(t *testing.T) {
		tests := []struct {
			name          string
			commits       int
			authors       int
			fixCommits    int
			revertCommits int
			changedLines  int
			wantScore     int
			wantLevel     RiskLevel
		}{
			{name: "score_0_low", commits: 0, authors: 0, fixCommits: 0, revertCommits: 0, changedLines: 0, wantScore: 0, wantLevel: RiskLow},
			{name: "score_2_low_boundary", commits: 1, authors: 1, fixCommits: 0, revertCommits: 0, changedLines: 300, wantScore: 2, wantLevel: RiskLow},
			{name: "score_2_low_commits_plus_lines", commits: 2, authors: 1, fixCommits: 0, revertCommits: 0, changedLines: 100, wantScore: 2, wantLevel: RiskLow},
			{name: "score_3_med_boundary_revert", commits: 0, authors: 0, fixCommits: 0, revertCommits: 1, changedLines: 0, wantScore: 3, wantLevel: RiskMedium},
			{name: "score_3_med_boundary_authors", commits: 0, authors: 3, fixCommits: 0, revertCommits: 0, changedLines: 0, wantScore: 3, wantLevel: RiskMedium},
			{name: "score_5_med_upper_boundary", commits: 6, authors: 2, fixCommits: 0, revertCommits: 0, changedLines: 0, wantScore: 5, wantLevel: RiskMedium},
			{name: "score_6_high_boundary", commits: 6, authors: 3, fixCommits: 0, revertCommits: 0, changedLines: 0, wantScore: 6, wantLevel: RiskHigh},
			{name: "score_6_high_revert_plus_authors", commits: 0, authors: 3, fixCommits: 0, revertCommits: 1, changedLines: 0, wantScore: 6, wantLevel: RiskHigh},
			{name: "score_14_max_high", commits: 6, authors: 3, fixCommits: 2, revertCommits: 1, changedLines: 300, wantScore: 14, wantLevel: RiskHigh},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				gotScore, gotLevel := ComputeFileRiskScore(tc.commits, tc.authors, tc.fixCommits, tc.revertCommits, tc.changedLines)
				if gotScore != tc.wantScore || gotLevel != tc.wantLevel {
					t.Errorf("ComputeFileRiskScore(%d,%d,%d,%d,%d) = (%d, %v), want (%d, %v)",
						tc.commits, tc.authors, tc.fixCommits, tc.revertCommits, tc.changedLines,
						gotScore, gotLevel, tc.wantScore, tc.wantLevel)
				}
			})
		}
	})
}
