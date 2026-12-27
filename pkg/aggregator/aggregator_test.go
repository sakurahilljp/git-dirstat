package aggregator

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestAggregator(t *testing.T) {
	diffs := []model.FileDiff{
		{Path: "src/components/button/index.tsx", Added: 100, Deleted: 20},
		{Path: "src/components/button/button.test.tsx", Added: 50, Deleted: 5},
		{Path: "src/components/modal/index.tsx", Added: 80, Deleted: 10},
		{Path: "src/services/api.ts", Added: 200, Deleted: 50},
		{Path: "src/index.ts", Added: 30, Deleted: 5},                 // root file under src/
		{Path: "README.md", Added: 10, Deleted: 2},                    // outside src/
		{Path: "src/vendor/lib.js", Added: 1000, Deleted: 0},          // excluded
		{Path: "src/image.png", Added: 0, Deleted: 0, IsBinary: true}, // binary root file under src/
	}

	opts := AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: "src/",
		Depth:      1,
		Sort:       model.SortAdded,
		Reverse:    false,
		Exclude:    []string{"vendor/**", "src/vendor/**"},
	}

	report, err := Aggregate(diffs, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.Target != "src/" {
		t.Errorf("expected Target 'src/', got %q", report.Target)
	}
	if report.Depth != 1 {
		t.Errorf("expected Depth 1, got %d", report.Depth)
	}

	// Expected entries under src/ with depth 1:
	// - src/components/ (button/index.tsx, button/button.test.tsx, modal/index.tsx): 3 files, 230 added, 35 deleted, net 195
	// - src/services/ (api.ts): 1 file, 200 added, 50 deleted, net 150
	// - src/ (index.ts, image.png): 2 files, 30 added, 5 deleted, net 25, is_root: true
	// Sorted by Added descending:
	// 1. src/components/ (added: 230)
	// 2. src/services/ (added: 200)
	// 3. src/ (added: 30)

	if len(report.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(report.Entries))
	}

	e0 := report.Entries[0]
	if e0.Path != "src/components/" || e0.Files != 3 || e0.Added != 230 || e0.Deleted != 35 || e0.Net != 195 || e0.IsRoot {
		t.Errorf("unexpected entry 0: %+v", e0)
	}

	e1 := report.Entries[1]
	if e1.Path != "src/services/" || e1.Files != 1 || e1.Added != 200 || e1.Deleted != 50 || e1.Net != 150 || e1.IsRoot {
		t.Errorf("unexpected entry 1: %+v", e1)
	}

	e2 := report.Entries[2]
	if e2.Path != "src/" || e2.Files != 2 || e2.Added != 30 || e2.Deleted != 5 || e2.Net != 25 || !e2.IsRoot {
		t.Errorf("unexpected entry 2: %+v", e2)
	}

	// Total summary check:
	// Total files: 3 components + 1 service + 2 root = 6 files
	// Total added: 230 + 200 + 30 = 460
	// Total deleted: 35 + 50 + 5 = 90
	// Net: 370
	if report.Summary.TotalFiles != 6 || report.Summary.TotalAdded != 460 || report.Summary.TotalDeleted != 90 || report.Summary.Net != 370 {
		t.Errorf("unexpected summary: %+v", report.Summary)
	}
}

func TestDepth2(t *testing.T) {
	diffs := []model.FileDiff{
		{Path: "src/components/button/index.tsx", Added: 100, Deleted: 20},
		{Path: "src/components/modal/index.tsx", Added: 80, Deleted: 10},
		{Path: "src/services/api.ts", Added: 200, Deleted: 50},
	}

	opts := AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: "src/",
		Depth:      2,
		Sort:       model.SortAdded,
	}

	report, err := Aggregate(diffs, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// With Depth 2:
	// - src/services/ (fewer than depth 2 directory segments) -> src/services/ (added: 200)
	// - src/components/button/ -> (added: 100)
	// - src/components/modal/ -> (added: 80)
	if len(report.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(report.Entries))
	}
	if report.Entries[0].Path != "src/services/" {
		t.Errorf("expected src/services/, got %s", report.Entries[0].Path)
	}
	if report.Entries[1].Path != "src/components/button/" {
		t.Errorf("expected src/components/button/, got %s", report.Entries[1].Path)
	}
	if report.Entries[2].Path != "src/components/modal/" {
		t.Errorf("expected src/components/modal/, got %s", report.Entries[2].Path)
	}
}

func TestSortingAndTieBreak(t *testing.T) {
	entries := []model.Entry{
		{Path: "b/", Added: 100, Net: -10, Files: 2},
		{Path: "a/", Added: 100, Net: 20, Files: 5},
		{Path: "c/", Added: 50, Net: 50, Files: 1},
	}

	// Sort by Added: equal added for b/ and a/ -> tie-break path ascending -> a/ then b/
	sortEntries(entries, model.SortAdded)
	paths := []string{entries[0].Path, entries[1].Path, entries[2].Path}
	if !reflect.DeepEqual(paths, []string{"a/", "b/", "c/"}) {
		t.Errorf("SortAdded failed: got %v", paths)
	}

	// Sort by Net signed descending: c/ (50), a/ (20), b/ (-10)
	sortEntries(entries, model.SortNet)
	paths = []string{entries[0].Path, entries[1].Path, entries[2].Path}
	if !reflect.DeepEqual(paths, []string{"c/", "a/", "b/"}) {
		t.Errorf("SortNet failed: got %v", paths)
	}

	// Sort by Path ascending: a/, b/, c/
	sortEntries(entries, model.SortPath)
	paths = []string{entries[0].Path, entries[1].Path, entries[2].Path}
	if !reflect.DeepEqual(paths, []string{"a/", "b/", "c/"}) {
		t.Errorf("SortPath failed: got %v", paths)
	}
}

func TestEmptyDiffs(t *testing.T) {
	opts := AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: ".",
		Depth:      1,
		Sort:       model.SortAdded,
	}

	report, err := Aggregate([]model.FileDiff{}, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.Target != "." {
		t.Errorf("expected target '.', got %q", report.Target)
	}
	if report.Summary.TotalFiles != 0 || report.Summary.TotalAdded != 0 || report.Summary.TotalDeleted != 0 || report.Summary.Net != 0 {
		t.Errorf("expected 0 summary, got %+v", report.Summary)
	}
	if len(report.Entries) != 0 {
		t.Errorf("expected 0 entries, got %d", len(report.Entries))
	}
}

func TestNormalizeTarget_OutsideRepo(t *testing.T) {
	_, _, err := NormalizeTarget("/repo", "/repo", "../outside")
	if err == nil {
		t.Fatalf("expected error for target outside repo")
	}
	if exitErr, ok := err.(*model.ExitCodeError); !ok || exitErr.Code != 2 {
		t.Errorf("expected ExitCode 2, got %v", err)
	}
}

func TestSortingMoreFields(t *testing.T) {
	entries := []model.Entry{
		{Path: "b/", Files: 10, Deleted: 20},
		{Path: "a/", Files: 10, Deleted: 50},
		{Path: "c/", Files: 5, Deleted: 50},
	}

	// Sort by Files descending, tie-breaker path ascending
	sortEntries(entries, model.SortFiles)
	if entries[0].Path != "a/" || entries[1].Path != "b/" || entries[2].Path != "c/" {
		t.Errorf("SortFiles failed: %v", entries)
	}

	// Sort by Deleted descending, tie-breaker path ascending
	sortEntries(entries, model.SortDeleted)
	if entries[0].Path != "a/" || entries[1].Path != "c/" || entries[2].Path != "b/" {
		t.Errorf("SortDeleted failed: %v", entries)
	}
}

func TestStreamAggregatorDirect(t *testing.T) {
	opts := AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: "pkg/",
		Depth:      1,
		Sort:       model.SortAdded,
	}

	agg, err := NewStreamAggregator(opts)
	if err != nil {
		t.Fatalf("failed to create StreamAggregator: %v", err)
	}

	pf := agg.PathFilter()
	if pf == nil || pf.TargetPrefix() != "pkg/" {
		t.Fatalf("expected PathFilter with prefix 'pkg/', got %v", pf)
	}

	diffs := []model.FileDiff{
		{Path: "pkg/a/file1.go", Added: 10, Deleted: 2},
		{Path: "pkg/b/file2.go", Added: 20, Deleted: 5},
		{Path: "pkg/root.go", Added: 5, Deleted: 1},
	}

	for _, d := range diffs {
		if err := agg.Consume(d); err != nil {
			t.Fatalf("Consume failed: %v", err)
		}
	}

	report, err := agg.Result()
	if err != nil {
		t.Fatalf("Result failed: %v", err)
	}

	if report.Summary.TotalFiles != 3 {
		t.Errorf("expected 3 total files, got %d", report.Summary.TotalFiles)
	}
	if report.Summary.TotalAdded != 35 {
		t.Errorf("expected 35 total added, got %d", report.Summary.TotalAdded)
	}
	if len(report.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(report.Entries))
	}
}

func TestGetBucketKey(t *testing.T) {
	tests := []struct {
		name         string
		targetPrefix string
		relPath      string
		depth        int
		wantKey      string
		wantIsRoot   bool
	}{
		{
			name:         "root file in root repo",
			targetPrefix: "",
			relPath:      "main.go",
			depth:        1,
			wantKey:      ".",
			wantIsRoot:   true,
		},
		{
			name:         "root file under target prefix",
			targetPrefix: "src/",
			relPath:      "main.go",
			depth:        1,
			wantKey:      "src/",
			wantIsRoot:   true,
		},
		{
			name:         "single directory depth 1",
			targetPrefix: "",
			relPath:      "pkg/aggregator/aggregator.go",
			depth:        1,
			wantKey:      "pkg/",
			wantIsRoot:   false,
		},
		{
			name:         "depth 2 under root",
			targetPrefix: "",
			relPath:      "pkg/aggregator/aggregator.go",
			depth:        2,
			wantKey:      "pkg/aggregator/",
			wantIsRoot:   false,
		},
		{
			name:         "depth 2 under target prefix",
			targetPrefix: "cmd/",
			relPath:      "sub/deep/main.go",
			depth:        2,
			wantKey:      "cmd/sub/deep/",
			wantIsRoot:   false,
		},
		{
			name:         "redundant slashes handled cleanly",
			targetPrefix: "",
			relPath:      "pkg///sub//file.go",
			depth:        2,
			wantKey:      "pkg/sub/",
			wantIsRoot:   false,
		},
		{
			name:         "depth exceeds directory count",
			targetPrefix: "src/",
			relPath:      "a/file.go",
			depth:        5,
			wantKey:      "src/a/",
			wantIsRoot:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKey, gotIsRoot := getBucketKey(tt.targetPrefix, tt.relPath, tt.depth)
			if gotKey != tt.wantKey || gotIsRoot != tt.wantIsRoot {
				t.Errorf("getBucketKey(%q, %q, %d) = (%q, %v), want (%q, %v)",
					tt.targetPrefix, tt.relPath, tt.depth, gotKey, gotIsRoot, tt.wantKey, tt.wantIsRoot)
			}
		})
	}
}

func TestAggregator_PercentAndSortPercent(t *testing.T) {
	diffs := []model.FileDiff{
		{Path: "dirA/file.go", Added: 60, Deleted: 40},               // changes: 100
		{Path: "dirB/file.go", Added: 200, Deleted: 0},               // changes: 200
		{Path: "dirC/file.go", Added: 10, Deleted: 90},               // changes: 100 (same changes as dirA, tie-breaker: dirA < dirC)
		{Path: "dirD/file.go", Added: 0, Deleted: 0, IsBinary: true}, // changes: 0
	}
	// Total changes = 100 + 200 + 100 + 0 = 400

	opts := AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: ".",
		Depth:      1,
		Sort:       model.SortPercent,
	}

	report, err := Aggregate(diffs, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(report.Entries) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(report.Entries))
	}

	// 1. dirB: 200/400 = 50.0%
	if report.Entries[0].Path != "dirB/" || report.Entries[0].Percent != 50.0 {
		t.Errorf("expected dirB at index 0 with 50.0%%, got %+v", report.Entries[0])
	}
	// 2. dirA: 100/400 = 25.0%
	if report.Entries[1].Path != "dirA/" || report.Entries[1].Percent != 25.0 {
		t.Errorf("expected dirA at index 1 with 25.0%%, got %+v", report.Entries[1])
	}
	// 3. dirC: 100/400 = 25.0%
	if report.Entries[2].Path != "dirC/" || report.Entries[2].Percent != 25.0 {
		t.Errorf("expected dirC at index 2 with 25.0%%, got %+v", report.Entries[2])
	}
	// 4. dirD: 0/400 = 0.0%
	if report.Entries[3].Path != "dirD/" || report.Entries[3].Percent != 0.0 {
		t.Errorf("expected dirD at index 3 with 0.0%%, got %+v", report.Entries[3])
	}
}

func TestAggregator_PercentZeroChanges(t *testing.T) {
	diffs := []model.FileDiff{
		{Path: "bin/tool", Added: 0, Deleted: 0, IsBinary: true},
	}
	opts := AggregatorOptions{
		RepoRoot:   "/repo",
		Cwd:        "/repo",
		TargetPath: ".",
		Depth:      1,
		Sort:       model.SortPercent,
	}

	report, err := Aggregate(diffs, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(report.Entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(report.Entries))
	}
	if report.Entries[0].Percent != 0.0 {
		t.Errorf("expected 0.0%% on zero total changes, got %f", report.Entries[0].Percent)
	}
}

func TestNormalizeTarget_SymlinkAndDotPrefix(t *testing.T) {
	base := t.TempDir()
	realRepo := filepath.Join(base, "real-repo")
	subDir := filepath.Join(realRepo, "pkg", "sub")
	dotDir := filepath.Join(realRepo, "..cache")
	outsideDir := filepath.Join(base, "outside")
	for _, d := range []string{subDir, dotDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	t.Run("dot-prefixed dir inside repo is not treated as escaping", func(t *testing.T) {
		norm, disp, err := NormalizeTarget(realRepo, realRepo, "..cache")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if norm != "..cache/" || disp != "..cache/" {
			t.Errorf("got (%q, %q), want (\"..cache/\", \"..cache/\")", norm, disp)
		}
	})

	t.Run("target genuinely outside repo fails", func(t *testing.T) {
		_, _, err := NormalizeTarget(realRepo, realRepo, outsideDir)
		if err == nil || !strings.Contains(err.Error(), "outside repository root") {
			t.Fatalf("expected outside repository root error, got %v", err)
		}
	})

	if runtime.GOOS == "windows" {
		t.Skip("symlinks may require elevated privileges on Windows")
	}
	linkRepo := filepath.Join(base, "link-repo")
	if err := os.Symlink(realRepo, linkRepo); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	evalRepo, err := filepath.EvalSymlinks(realRepo)
	if err != nil {
		t.Fatalf("EvalSymlinks(realRepo): %v", err)
	}

	t.Run("symlinked cwd root matches resolved repoRoot", func(t *testing.T) {
		norm, disp, err := NormalizeTarget(evalRepo, linkRepo, ".")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if norm != "." || disp != "." {
			t.Errorf("got (%q, %q), want (\".\", \".\")", norm, disp)
		}
	})

	t.Run("symlinked cwd subdirectory matches resolved repoRoot", func(t *testing.T) {
		norm, disp, err := NormalizeTarget(evalRepo, filepath.Join(linkRepo, "pkg"), "sub")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if norm != "pkg/sub/" || disp != "pkg/sub/" {
			t.Errorf("got (%q, %q), want (\"pkg/sub/\", \"pkg/sub/\")", norm, disp)
		}
	})

	t.Run("non-existent target under symlinked cwd resolves via longest existing prefix", func(t *testing.T) {
		norm, disp, err := NormalizeTarget(evalRepo, linkRepo, "deleted/nested/dir")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if norm != "deleted/nested/dir/" || disp != "deleted/nested/dir/" {
			t.Errorf("got (%q, %q), want (\"deleted/nested/dir/\", \"deleted/nested/dir/\")", norm, disp)
		}
	})

	t.Run("outside target under symlinked cwd still fails", func(t *testing.T) {
		_, _, err := NormalizeTarget(evalRepo, linkRepo, "../outside")
		if err == nil || !strings.Contains(err.Error(), "outside repository root") {
			t.Fatalf("expected outside repository root error, got %v", err)
		}
	})

	t.Run("symlink inside repo keeps lexical repo-relative target path", func(t *testing.T) {
		escapeLink := filepath.Join(realRepo, "escape")
		if err := os.Symlink(outsideDir, escapeLink); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		norm, disp, err := NormalizeTarget(evalRepo, evalRepo, "escape/sub")
		if err != nil {
			t.Fatalf("unexpected error for symlink path inside repo: %v", err)
		}
		if norm != "escape/sub/" || disp != "escape/sub/" {
			t.Errorf("got (%q, %q), want (\"escape/sub/\", \"escape/sub/\")", norm, disp)
		}
	})
}
