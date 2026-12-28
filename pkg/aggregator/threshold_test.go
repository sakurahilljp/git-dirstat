package aggregator

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/formatter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestMeetsMinPercent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		value      int
		total      int
		minPercent float64
		want       bool
	}{
		{name: "zero threshold disabled with zero total", value: 0, total: 0, minPercent: 0, want: true},
		{name: "zero threshold disabled with zero value", value: 0, total: 100, minPercent: 0, want: true},
		{name: "negative threshold disabled", value: 0, total: 0, minPercent: -1, want: true},
		{name: "small negative threshold disabled", value: 1, total: 1000, minPercent: -0.01, want: true},
		{name: "negative inf disabled", value: 0, total: 0, minPercent: math.Inf(-1), want: true},
		{name: "total zero fails positive threshold", value: 0, total: 0, minPercent: 0.01, want: false},
		{name: "total zero fails 100 percent", value: 0, total: 0, minPercent: 100, want: false},
		{name: "value zero binary fails positive threshold", value: 0, total: 100, minPercent: 0.01, want: false},
		{name: "exact decimal 1.14 passes 114/10000", value: 114, total: 10000, minPercent: 1.14, want: true},
		{name: "exact decimal 1.14 fails 113/10000", value: 113, total: 10000, minPercent: 1.14, want: false},
		{name: "exact decimal 1.14 passes 115/10000", value: 115, total: 10000, minPercent: 1.14, want: true},
		{name: "exact decimal 2.9 passes 29/1000", value: 29, total: 1000, minPercent: 2.9, want: true},
		{name: "exact decimal 2.9 fails 28/1000", value: 28, total: 1000, minPercent: 2.9, want: false},
		{name: "exact decimal 0.01 passes 1/10000", value: 1, total: 10000, minPercent: 0.01, want: true},
		{name: "exact decimal 0.01 fails 1/10001", value: 1, total: 10001, minPercent: 0.01, want: false},
		{name: "exact decimal 57 passes 57/100", value: 57, total: 100, minPercent: 57, want: true},
		{name: "exact decimal 57 fails 56/100", value: 56, total: 100, minPercent: 57, want: false},
		{name: "exact decimal 19.99 passes 1999/10000", value: 1999, total: 10000, minPercent: 19.99, want: true},
		{name: "exact decimal 19.99 fails 1998/10000", value: 1998, total: 10000, minPercent: 19.99, want: false},
		{name: "100 percent passes full share", value: 10, total: 10, minPercent: 100, want: true},
		{name: "100 percent fails partial share", value: 9, total: 10, minPercent: 100, want: false},
		{name: "non-terminating ratio 1/3 passes 33.3", value: 1, total: 3, minPercent: 33.3, want: true},
		{name: "non-terminating ratio 1/3 fails 33.4", value: 1, total: 3, minPercent: 33.4, want: false},
		{name: "NaN fallback returns false", value: 10, total: 10, minPercent: math.NaN(), want: false},
		{name: "positive inf fallback returns false", value: 10, total: 10, minPercent: math.Inf(1), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := meetsMinPercent(tt.value, tt.total, tt.minPercent); got != tt.want {
				t.Errorf("meetsMinPercent(%d, %d, %v) = %v, want %v",
					tt.value, tt.total, tt.minPercent, got, tt.want)
			}
		})
	}
}

func TestPassesThreshold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		percentValue int
		percentTotal int
		linesValue   int
		minPercent   float64
		minLines     int
		want         bool
	}{
		{name: "both disabled keeps binary", percentValue: 0, percentTotal: 0, linesValue: 0, minPercent: 0, minLines: 0, want: true},
		{name: "negative thresholds disabled", percentValue: 0, percentTotal: 0, linesValue: 0, minPercent: -2.5, minLines: -10, want: true},
		{name: "minPercent only passes exact", percentValue: 114, percentTotal: 10000, linesValue: 114, minPercent: 1.14, minLines: 0, want: true},
		{name: "minPercent only fails just below", percentValue: 113, percentTotal: 10000, linesValue: 113, minPercent: 1.14, minLines: 0, want: false},
		{name: "minPercent only excludes binary", percentValue: 0, percentTotal: 100, linesValue: 0, minPercent: 1, minLines: 0, want: false},
		{name: "minLines only passes exact", percentValue: 5, percentTotal: 100, linesValue: 5, minPercent: 0, minLines: 5, want: true},
		{name: "minLines only fails below", percentValue: 4, percentTotal: 100, linesValue: 4, minPercent: 0, minLines: 5, want: false},
		{name: "minLines only excludes binary", percentValue: 0, percentTotal: 0, linesValue: 0, minPercent: 0, minLines: 1, want: false},
		{name: "combined passes both", percentValue: 25, percentTotal: 100, linesValue: 25, minPercent: 25, minLines: 25, want: true},
		{name: "combined fails percent only", percentValue: 24, percentTotal: 100, linesValue: 50, minPercent: 25, minLines: 25, want: false},
		{name: "combined fails lines only", percentValue: 50, percentTotal: 100, linesValue: 24, minPercent: 25, minLines: 25, want: false},
		{name: "combined fails both", percentValue: 1, percentTotal: 100, linesValue: 1, minPercent: 25, minLines: 25, want: false},
		{name: "decoupled percent and lines passes both", percentValue: 3, percentTotal: 4, linesValue: 12, minPercent: 75, minLines: 12, want: true},
		{name: "decoupled percent passes lines fails", percentValue: 3, percentTotal: 4, linesValue: 11, minPercent: 75, minLines: 12, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := passesThreshold(tt.percentValue, tt.percentTotal, tt.linesValue, tt.minPercent, tt.minLines)
			if got != tt.want {
				t.Errorf("passesThreshold(%d, %d, %d, %v, %d) = %v, want %v",
					tt.percentValue, tt.percentTotal, tt.linesValue, tt.minPercent, tt.minLines, got, tt.want)
			}
		})
	}
}

func TestStreamAggregator_Thresholds(t *testing.T) {
	t.Parallel()

	baseDiffs := []model.FileDiff{
		{Path: "alpha/a.go", Added: 40, Deleted: 20},                  // 60 (60.0%)
		{Path: "beta/b.go", Added: 10, Deleted: 20},                   // 30 (30.0%)
		{Path: "gamma/c.go", Added: 7, Deleted: 3},                    // 10 (10.0%)
		{Path: "bin/asset.png", Added: 0, Deleted: 0, IsBinary: true}, // 0 (0.0%)
	}
	wantSummary := model.Summary{TotalFiles: 4, TotalAdded: 57, TotalDeleted: 43, Net: 14}

	t.Run("disabled keeps binary", func(t *testing.T) {
		t.Parallel()
		rep, err := Aggregate(baseDiffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortPercent,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(rep.Entries) != 4 {
			t.Fatalf("len(Entries) = %d, want 4 (%+v)", len(rep.Entries), rep.Entries)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
	})

	t.Run("min-percent filters and preserves summary and survivor percent", func(t *testing.T) {
		t.Parallel()
		rep, err := Aggregate(baseDiffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortPercent, MinPercent: 30,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if len(rep.Entries) != 2 {
			t.Fatalf("len(Entries) = %d, want 2 (%+v)", len(rep.Entries), rep.Entries)
		}
		if rep.Entries[0].Path != "alpha/" || rep.Entries[0].Percent != 60.0 {
			t.Errorf("entry[0] = %+v, want alpha/ 60.0%%", rep.Entries[0])
		}
		if rep.Entries[1].Path != "beta/" || rep.Entries[1].Percent != 30.0 {
			t.Errorf("entry[1] = %+v, want beta/ 30.0%%", rep.Entries[1])
		}
	})

	t.Run("min-lines uses added plus deleted and excludes binary", func(t *testing.T) {
		t.Parallel()
		rep, err := Aggregate(baseDiffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortAdded, MinLines: 30,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		paths := entryPaths(rep.Entries)
		if !reflect.DeepEqual(paths, []string{"alpha/", "beta/"}) {
			t.Errorf("paths = %v, want [alpha/ beta/]", paths)
		}
	})

	t.Run("combined AND requires both min-percent and min-lines", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			minPercent float64
			minLines   int
			want       []string
		}{
			{name: "minLines stricter", minPercent: 20, minLines: 50, want: []string{"alpha/"}},
			{name: "minPercent stricter", minPercent: 50, minLines: 20, want: []string{"alpha/"}},
			{name: "both exact for beta", minPercent: 30, minLines: 30, want: []string{"alpha/", "beta/"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rep, err := Aggregate(baseDiffs, AggregatorOptions{
					RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortAdded,
					MinPercent: tc.minPercent, MinLines: tc.minLines,
				})
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got := entryPaths(rep.Entries); !reflect.DeepEqual(got, tc.want) {
					t.Errorf("paths = %v, want %v", got, tc.want)
				}
				if rep.Summary != wantSummary {
					t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
				}
			})
		}
	})

	t.Run("all filtered yields empty non-nil entries and preserves summary", func(t *testing.T) {
		t.Parallel()
		rep, err := Aggregate(baseDiffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortAdded, MinPercent: 61,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Entries == nil || len(rep.Entries) != 0 {
			t.Errorf("Entries = %#v, want empty non-nil slice", rep.Entries)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
	})

	t.Run("binary-only diff excluded when min-lines or min-percent active", func(t *testing.T) {
		t.Parallel()
		binOnly := []model.FileDiff{{Path: "bin/a.bin", Added: 0, Deleted: 0, IsBinary: true}}
		for _, opts := range []AggregatorOptions{
			{RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortAdded, MinPercent: 0.1},
			{RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortAdded, MinLines: 1},
		} {
			rep, err := Aggregate(binOnly, opts)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if rep.Entries == nil || len(rep.Entries) != 0 {
				t.Errorf("opts=%+v: Entries = %#v, want empty non-nil slice", opts, rep.Entries)
			}
			if rep.Summary.TotalFiles != 1 {
				t.Errorf("opts=%+v: TotalFiles = %d, want 1", opts, rep.Summary.TotalFiles)
			}
		}
	})

	t.Run("sort and reverse preserved on survivors", func(t *testing.T) {
		t.Parallel()
		rep, err := Aggregate(baseDiffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortPercent, Reverse: true, MinPercent: 10,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"gamma/", "beta/", "alpha/"}
		if got := entryPaths(rep.Entries); !reflect.DeepEqual(got, want) {
			t.Errorf("paths = %v, want %v", got, want)
		}
	})

	t.Run("exact decimal boundary 1.14 and 2.9", func(t *testing.T) {
		t.Parallel()
		diffs := []model.FileDiff{
			{Path: "exact114/a.go", Added: 114},
			{Path: "below114/b.go", Added: 113},
			{Path: "rest/c.go", Added: 9773}, // total = 10000
		}
		rep, err := Aggregate(diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortPath, MinPercent: 1.14,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := entryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"exact114/", "rest/"}) {
			t.Errorf("1.14%% boundary paths = %v, want [exact114/ rest/]", got)
		}

		diffs29 := []model.FileDiff{
			{Path: "exact29/a.go", Added: 29},
			{Path: "below29/b.go", Added: 28},
			{Path: "rest/c.go", Added: 943}, // total = 1000
		}
		rep29, err := Aggregate(diffs29, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortPath, MinPercent: 2.9,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := entryPaths(rep29.Entries); !reflect.DeepEqual(got, []string{"exact29/", "rest/"}) {
			t.Errorf("2.9%% boundary paths = %v, want [exact29/ rest/]", got)
		}
	})

	t.Run("root file bucket filtered cleanly", func(t *testing.T) {
		t.Parallel()
		diffs := []model.FileDiff{
			{Path: "README.md", Added: 5},
			{Path: "src/main.go", Added: 95},
		}
		rep, err := Aggregate(diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1, Sort: model.SortAdded, MinPercent: 10,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := entryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"src/"}) {
			t.Errorf("paths = %v, want [src/]", got)
		}
		if rep.Summary.TotalFiles != 2 || rep.Summary.TotalAdded != 100 {
			t.Errorf("unexpected summary: %+v", rep.Summary)
		}
	})
}

func TestTreeAggregator_Thresholds(t *testing.T) {
	t.Parallel()

	buildTree := func(t *testing.T, diffs []model.FileDiff, opts AggregatorOptions) *model.TreeReport {
		t.Helper()
		agg, err := NewTreeAggregator(opts)
		if err != nil {
			t.Fatalf("NewTreeAggregator: %v", err)
		}
		for _, d := range diffs {
			if err := agg.Consume(d); err != nil {
				t.Fatalf("Consume(%s): %v", d.Path, err)
			}
		}
		rep, err := agg.Result()
		if err != nil {
			t.Fatalf("Result: %v", err)
		}
		return rep
	}

	diffs := []model.FileDiff{
		{Path: "keep/sub/main.go", Added: 40, Deleted: 20},            // 60 (60.0%)
		{Path: "keep/sub/minor.go", Added: 2, Deleted: 0},             // 2 (2.0%)
		{Path: "prune/deep/nested/tiny.go", Added: 8, Deleted: 0},     // 8 (8.0%)
		{Path: "mid/file.go", Added: 20, Deleted: 10},                 // 30 (30.0%)
		{Path: "bin/asset.dat", Added: 0, Deleted: 0, IsBinary: true}, // 0 (0.0%)
		{Path: "README.md", Added: 0, Deleted: 0, IsBinary: true},     // 0 (0.0%) root binary
	}
	wantSummary := model.Summary{TotalFiles: 6, TotalAdded: 70, TotalDeleted: 30, Net: 40}

	t.Run("filters leaves prunes empty nested dirs and preserves parent stats", func(t *testing.T) {
		t.Parallel()
		rep := buildTree(t, diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 4, Sort: model.SortAdded, MinPercent: 10,
		})
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		root := rep.Root
		if root == nil {
			t.Fatal("Root is nil")
		}
		if root.Files != 6 || root.Added != 70 || root.Deleted != 30 || root.Net != 40 || root.Percent != 100.0 {
			t.Errorf("root stats altered: %+v", root)
		}
		if got := childNames(root.Children); !reflect.DeepEqual(got, []string{"keep/", "mid/"}) {
			t.Fatalf("root children = %v, want [keep/ mid/]", got)
		}

		keep := root.Children[0]
		if keep.Files != 2 || keep.Added != 42 || keep.Deleted != 20 || keep.Net != 22 || keep.Percent != 62.0 {
			t.Errorf("keep/ original stats not preserved: %+v", keep)
		}
		if got := childNames(keep.Children); !reflect.DeepEqual(got, []string{"sub/"}) {
			t.Fatalf("keep/ children = %v, want [sub/]", got)
		}
		sub := keep.Children[0]
		if sub.Files != 2 || sub.Added != 42 || sub.Deleted != 20 || sub.Net != 22 || sub.Percent != 62.0 {
			t.Errorf("keep/sub/ original stats not preserved: %+v", sub)
		}
		if got := childNames(sub.Children); !reflect.DeepEqual(got, []string{"main.go"}) {
			t.Errorf("keep/sub/ children = %v, want [main.go]", got)
		}
	})

	t.Run("disabled threshold keeps binary leaves and empty-change dirs", func(t *testing.T) {
		t.Parallel()
		rep := buildTree(t, diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 4, Sort: model.SortPath,
		})
		if got := childNames(rep.Root.Children); !reflect.DeepEqual(got, []string{"bin/", "keep/", "mid/", "prune/", "README.md"}) {
			t.Errorf("root children = %v, want [bin/ keep/ mid/ prune/ README.md]", got)
		}
	})

	t.Run("min-lines and combined AND filtering", func(t *testing.T) {
		t.Parallel()
		rep := buildTree(t, diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 4, Sort: model.SortAdded,
			MinPercent: 20, MinLines: 40,
		})
		if got := childNames(rep.Root.Children); !reflect.DeepEqual(got, []string{"keep/"}) {
			t.Fatalf("root children = %v, want [keep/]", got)
		}
		if got := childNames(rep.Root.Children[0].Children[0].Children); !reflect.DeepEqual(got, []string{"main.go"}) {
			t.Errorf("surviving leaf = %v, want [main.go]", got)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
	})

	t.Run("all files filtered keeps root and summary", func(t *testing.T) {
		t.Parallel()
		rep := buildTree(t, diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 4, Sort: model.SortAdded, MinPercent: 90,
		})
		if rep.Root == nil {
			t.Fatal("expected non-nil root")
		}
		if !rep.Root.Expanded || !rep.Root.IsDir || rep.Root.Depth != 0 {
			t.Errorf("unexpected root metadata: %+v", rep.Root)
		}
		if len(rep.Root.Children) != 0 {
			t.Errorf("expected no children, got %v", childNames(rep.Root.Children))
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if rep.Root.Files != 6 || rep.Root.Added != 70 || rep.Root.Deleted != 30 || rep.Root.Percent != 100.0 {
			t.Errorf("root original stats not preserved: %+v", rep.Root)
		}
	})

	t.Run("exact decimal boundary 1.14 and 2.9", func(t *testing.T) {
		t.Parallel()
		boundary := []model.FileDiff{
			{Path: "ok/exact.go", Added: 114},
			{Path: "drop/below.go", Added: 113},
			{Path: "rest/big.go", Added: 9773}, // total = 10000
		}
		rep := buildTree(t, boundary, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 2, Sort: model.SortPath, MinPercent: 1.14,
		})
		if got := childNames(rep.Root.Children); !reflect.DeepEqual(got, []string{"ok/", "rest/"}) {
			t.Errorf("1.14%% children = %v, want [ok/ rest/]", got)
		}

		boundary29 := []model.FileDiff{
			{Path: "ok/exact.go", Added: 29},
			{Path: "drop/below.go", Added: 28},
			{Path: "rest/big.go", Added: 943}, // total = 1000
		}
		rep29 := buildTree(t, boundary29, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 2, Sort: model.SortPath, MinPercent: 2.9,
		})
		if got := childNames(rep29.Root.Children); !reflect.DeepEqual(got, []string{"ok/", "rest/"}) {
			t.Errorf("2.9%% children = %v, want [ok/ rest/]", got)
		}
	})

	t.Run("reverse sort preserved on surviving tree children", func(t *testing.T) {
		t.Parallel()
		rep := buildTree(t, diffs, AggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 4,
			Sort: model.SortAdded, Reverse: true, MinPercent: 10,
		})
		if got := childNames(rep.Root.Children); !reflect.DeepEqual(got, []string{"mid/", "keep/"}) {
			t.Errorf("reversed children = %v, want [mid/ keep/]", got)
		}
	})
}

func TestChurnAggregator_Thresholds(t *testing.T) {
	t.Parallel()

	populate := func(t *testing.T, opts ChurnAggregatorOptions) *model.ChurnReport {
		t.Helper()
		agg, err := NewChurnAggregator(opts)
		if err != nil {
			t.Fatalf("NewChurnAggregator: %v", err)
		}
		commits := []struct {
			hash  string
			diffs []model.FileDiff
		}{
			{"c1", []model.FileDiff{{Path: "highcommit/a.go", Added: 1}}},
			{"c2", []model.FileDiff{{Path: "highcommit/a.go", Added: 1}}},
			{"c3", []model.FileDiff{{Path: "highcommit/a.go", Added: 1}}},              // 3 commits (50.0%), churn 3 (3.0%)
			{"c4", []model.FileDiff{{Path: "highchurn/b.go", Added: 60, Deleted: 30}}}, // 1 commit (16.7%), churn 90 (90.0%)
			{"c5", []model.FileDiff{{Path: "mid/c.go", Added: 5, Deleted: 2}}},         // 1 commit (16.7%), churn 7 (7.0%)
			{"c6", []model.FileDiff{{Path: "bin/d.bin", IsBinary: true}}},              // 1 commit (16.7%), churn 0 (0.0%)
		}
		for _, c := range commits {
			if err := agg.ConsumeCommit(c.hash, c.diffs); err != nil {
				t.Fatalf("ConsumeCommit(%s): %v", c.hash, err)
			}
		}
		rep, err := agg.Result()
		if err != nil {
			t.Fatalf("Result: %v", err)
		}
		return rep
	}
	wantSummary := model.ChurnSummary{
		TotalCommits: 6, TotalFiles: 4, TotalAdded: 68, TotalDeleted: 32, TotalChurn: 100,
	}

	t.Run("SortCommits uses commit rate for min-percent", func(t *testing.T) {
		t.Parallel()
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortCommits, MinPercent: 40,
		})
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"highcommit/"}) {
			t.Fatalf("paths = %v, want [highcommit/]", got)
		}
		if rep.Entries[0].Percent != 50.0 {
			t.Errorf("percent = %v, want 50.0", rep.Entries[0].Percent)
		}
	})

	t.Run("SortCommits min-percent keeps binary with sufficient commit rate", func(t *testing.T) {
		t.Parallel()
		agg, err := NewChurnAggregator(ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortCommits, MinPercent: 50,
		})
		if err != nil {
			t.Fatalf("NewChurnAggregator: %v", err)
		}
		_ = agg.ConsumeCommit("c1", []model.FileDiff{{Path: "bin/x.bin", IsBinary: true}})
		_ = agg.ConsumeCommit("c2", []model.FileDiff{{Path: "src/a.go", Added: 10}})
		rep, err := agg.Result()
		if err != nil {
			t.Fatalf("Result: %v", err)
		}
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"src/", "bin/"}) {
			t.Errorf("SortCommits min-percent=50 paths = %v, want [src/ bin/]", got)
		}
	})

	t.Run("SortChurn uses churn share for min-percent and excludes binary", func(t *testing.T) {
		t.Parallel()
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortChurn, MinPercent: 7,
		})
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"highchurn/", "mid/"}) {
			t.Fatalf("paths = %v, want [highchurn/ mid/]", got)
		}
		if rep.Entries[0].Percent != 90.0 || rep.Entries[1].Percent != 7.0 {
			t.Errorf("unexpected survivor percents: %+v", rep.Entries)
		}
	})

	t.Run("non-commits sort uses churn share for min-percent", func(t *testing.T) {
		t.Parallel()
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortAdded, MinPercent: 7,
		})
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"highchurn/", "mid/"}) {
			t.Errorf("SortAdded paths = %v, want [highchurn/ mid/]", got)
		}
	})

	t.Run("min-lines filters on churn even in SortCommits mode", func(t *testing.T) {
		t.Parallel()
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortCommits, MinLines: 5,
		})
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"highchurn/", "mid/"}) {
			t.Errorf("paths = %v, want [highchurn/ mid/]", got)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
	})

	t.Run("combined AND applies min-percent and min-lines", func(t *testing.T) {
		t.Parallel()
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortChurn, MinPercent: 5, MinLines: 10,
		})
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"highchurn/"}) {
			t.Errorf("paths = %v, want [highchurn/]", got)
		}
	})

	t.Run("filtering happens before top", func(t *testing.T) {
		t.Parallel()
		// highcommit/ ranks #1 by commits (3), but min-lines=5 removes it before Top=1 slices.
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortCommits, MinLines: 5, Top: 1,
		})
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"highchurn/"}) {
			t.Errorf("Top=1 after filter paths = %v, want [highchurn/]", got)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}
	})

	t.Run("all filtered preserves summary and ChurnJSONFormatter emits empty array", func(t *testing.T) {
		t.Parallel()
		rep := populate(t, ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortChurn, MinPercent: 95,
		})
		if len(rep.Entries) != 0 {
			t.Fatalf("len(Entries) = %d, want 0 (%+v)", len(rep.Entries), rep.Entries)
		}
		if rep.Summary != wantSummary {
			t.Errorf("Summary = %+v, want %+v", rep.Summary, wantSummary)
		}

		var buf bytes.Buffer
		if err := formatter.NewChurnJSONFormatter().FormatChurn(&buf, rep); err != nil {
			t.Fatalf("FormatChurn: %v", err)
		}
		if !strings.Contains(buf.String(), `"entries": []`) {
			t.Errorf("expected empty JSON array in output, got:\n%s", buf.String())
		}
		var decoded model.ChurnReport
		if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if decoded.Entries == nil || len(decoded.Entries) != 0 {
			t.Errorf("decoded.Entries = %#v, want empty non-nil slice", decoded.Entries)
		}
		if decoded.Summary != wantSummary {
			t.Errorf("decoded.Summary = %+v, want %+v", decoded.Summary, wantSummary)
		}
	})

	t.Run("exact decimal boundary 1.14 on churn share", func(t *testing.T) {
		t.Parallel()
		agg, err := NewChurnAggregator(ChurnAggregatorOptions{
			RepoRoot: "/repo", Cwd: "/repo", TargetPath: ".", Depth: 1,
			Sort: model.SortPath, MinPercent: 1.14,
		})
		if err != nil {
			t.Fatalf("NewChurnAggregator: %v", err)
		}
		_ = agg.ConsumeCommit("c1", []model.FileDiff{
			{Path: "exact114/a.go", Added: 114},
			{Path: "below114/b.go", Added: 113},
			{Path: "rest/c.go", Added: 9773}, // total churn = 10000
		})
		rep, err := agg.Result()
		if err != nil {
			t.Fatalf("Result: %v", err)
		}
		if got := churnEntryPaths(rep.Entries); !reflect.DeepEqual(got, []string{"exact114/", "rest/"}) {
			t.Errorf("paths = %v, want [exact114/ rest/]", got)
		}
	})
}

func entryPaths(entries []model.Entry) []string {
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	return paths
}

func childNames(nodes []*model.TreeNode) []string {
	names := make([]string, len(nodes))
	for i, n := range nodes {
		names[i] = n.Name
	}
	return names
}

func churnEntryPaths(entries []model.ChurnEntry) []string {
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	return paths
}
