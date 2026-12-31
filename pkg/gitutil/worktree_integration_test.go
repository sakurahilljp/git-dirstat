package gitutil

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/aggregator"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func exerciseAllCommitOps(t *testing.T, ctx context.Context, repoCtx *RepositoryContext, c1, c2, filePath string) {
	t.Helper()

	resolved, err := ResolveCommits(ctx, repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecTwoCommits,
		FromCommit: c1,
		ToCommit:   c2,
	})
	if err != nil {
		t.Fatalf("ResolveCommits(commit): %v", err)
	}
	if resolved.FromHash != c1 || resolved.ToHash != c2 {
		t.Fatalf("ResolveCommits mismatch: got %+v, want %s..%s", resolved, c1, c2)
	}

	var diffs []model.FileDiff
	if err := DiffCommitsStream(ctx, repoCtx, c1, c2, DiffOptions{}, func(d model.FileDiff) error {
		diffs = append(diffs, d)
		return nil
	}); err != nil {
		t.Fatalf("DiffCommitsStream: %v", err)
	}
	if len(diffs) == 0 {
		t.Fatalf("DiffCommitsStream returned 0 entries")
	}

	fdp, err := NewFileDiffProvider(resolved, repoCtx, FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(commit): %v", err)
	}
	defer func() { _ = fdp.Close() }()
	patch, err := fdp.LoadContext(ctx, filePath, false)
	if err != nil || patch.Diff == "" {
		t.Fatalf("FileDiffProvider.LoadContext(%s) = (%+v, %v)", filePath, patch, err)
	}

	fbp, err := NewFileBlameProvider(resolved, repoCtx, FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider(commit): %v", err)
	}
	defer func() { _ = fbp.Close() }()
	blame, err := fbp.LoadContext(ctx, filePath)
	if err != nil || len(blame.SourceLines) == 0 {
		t.Fatalf("FileBlameProvider.LoadContext(%s) = (%+v, %v)", filePath, blame, err)
	}

	flp, err := NewFileLogProvider(resolved, repoCtx, FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider(commit): %v", err)
	}
	defer func() { _ = flp.Close() }()
	logRes, err := flp.LoadContext(ctx, filePath, false, false)
	if err != nil || len(logRes.Entries) == 0 {
		t.Fatalf("FileLogProvider.LoadContext(%s) = (%+v, %v)", filePath, logRes, err)
	}

	rp, err := NewRiskProvider(resolved, repoCtx, RiskOptions{})
	if err != nil {
		t.Fatalf("NewRiskProvider(commit): %v", err)
	}
	defer func() { _ = rp.Close() }()
	riskRep, err := rp.LoadContext(ctx, map[string]int{filePath: 1})
	if err != nil {
		t.Fatalf("RiskProvider.LoadContext: %v", err)
	}
	if _, ok := riskRep.Files[filePath]; !ok {
		t.Fatalf("RiskProvider missing file %s: %+v", filePath, riskRep.Files)
	}

	cdp, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider: %v", err)
	}
	defer func() { _ = cdp.Close() }()
	cdRep, err := cdp.LoadCommitFilesContext(ctx, c2)
	if err != nil || cdRep.TotalMatched == 0 {
		t.Fatalf("CommitDiffProvider.LoadCommitFilesContext = (%+v, %v)", cdRep, err)
	}

	var walked []string
	if err := WalkCommitHistoryStream(ctx, repoCtx, ChurnWalkOptions{CommitRange: c1 + ".." + c2}, nil, func(hash string, _ []model.FileDiff) error {
		walked = append(walked, hash)
		return nil
	}); err != nil {
		t.Fatalf("WalkCommitHistoryStream: %v", err)
	}
	if len(walked) != 1 || walked[0] != c2 {
		t.Fatalf("WalkCommitHistoryStream walked = %v, want [%s]", walked, c2)
	}
}

func exerciseAllWorkingTreeOps(t *testing.T, ctx context.Context, repoCtx *RepositoryContext, headHash, filePath string) {
	t.Helper()

	resolved, err := ResolveCommits(ctx, repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
	if err != nil {
		t.Fatalf("ResolveCommits(WT): %v", err)
	}
	if !resolved.IsWorkingTree || resolved.HeadHash != headHash {
		t.Fatalf("ResolveCommits(WT) mismatch: got %+v, want head %s", resolved, headHash)
	}

	var diffs []model.FileDiff
	if err := DiffWorkingTreeStream(ctx, repoCtx, headHash, DiffOptions{}, func(d model.FileDiff) error {
		diffs = append(diffs, d)
		return nil
	}); err != nil {
		t.Fatalf("DiffWorkingTreeStream: %v", err)
	}
	if len(diffs) == 0 {
		t.Fatalf("DiffWorkingTreeStream returned 0 entries")
	}

	fdp, err := NewFileDiffProvider(resolved, repoCtx, FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(WT): %v", err)
	}
	defer func() { _ = fdp.Close() }()
	patch, err := fdp.LoadContext(ctx, filePath, false)
	if err != nil || patch.Diff == "" {
		t.Fatalf("FileDiffProvider(WT).LoadContext(%s) = (%+v, %v)", filePath, patch, err)
	}

	fbp, err := NewFileBlameProvider(resolved, repoCtx, FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider(WT): %v", err)
	}
	defer func() { _ = fbp.Close() }()
	blame, err := fbp.LoadContext(ctx, filePath)
	if err != nil || len(blame.SourceLines) == 0 {
		t.Fatalf("FileBlameProvider(WT).LoadContext(%s) = (%+v, %v)", filePath, blame, err)
	}
	foundLocal := false
	for _, sl := range blame.SourceLines {
		if sl.IsLocal {
			foundLocal = true
			break
		}
	}
	if !foundLocal {
		t.Fatalf("expected at least one IsLocal line in WT blame: %+v", blame.SourceLines)
	}

	flp, err := NewFileLogProvider(resolved, repoCtx, FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider(WT): %v", err)
	}
	defer func() { _ = flp.Close() }()
	logRes, err := flp.LoadContext(ctx, filePath, false, false)
	if err != nil || len(logRes.Entries) == 0 {
		t.Fatalf("FileLogProvider(WT).LoadContext(%s) = (%+v, %v)", filePath, logRes, err)
	}

	rp, err := NewRiskProvider(resolved, repoCtx, RiskOptions{
		Now: func() time.Time { return time.Now().Add(time.Hour) },
	})
	if err != nil {
		t.Fatalf("NewRiskProvider(WT): %v", err)
	}
	defer func() { _ = rp.Close() }()
	if _, err := rp.LoadContext(ctx, map[string]int{filePath: 1}); err != nil {
		t.Fatalf("RiskProvider(WT).LoadContext: %v", err)
	}
}

func TestWorktree_AllFeaturesAndEnvIsolation(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "sub/app.txt", []byte("one\ntwo\n"), "c1")
	c2 := commitTestFile(t, mainDir, "sub/app.txt", []byte("one\ntwo-v2\nthree\n"), "c2")

	wtDir := addTestWorktree(t, mainDir, "wt-all", c2)
	if err := os.WriteFile(filepath.Join(wtDir, "sub/app.txt"), []byte("one\ntwo-v2\nthree\nwt-local\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("linked worktree all commit and WT operations", func(t *testing.T) {
		ctx := context.Background()
		wtCtx, err := OpenRepository(ctx, wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wtDir): %v", err)
		}
		if !wtCtx.HasWorkTree || wtCtx.IsBare {
			t.Fatalf("unexpected wtCtx: %+v", wtCtx)
		}
		exerciseAllCommitOps(t, ctx, wtCtx, c1, c2, "sub/app.txt")
		exerciseAllWorkingTreeOps(t, ctx, wtCtx, c2, "sub/app.txt")
	})

	t.Run("linked worktree under bogus parent GIT_* env", func(t *testing.T) {
		ctx := withBogusParentGitEnv(t, context.Background())
		wtCtx, err := OpenRepository(ctx, wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wtDir) with bogus env: %v", err)
		}
		exerciseAllCommitOps(t, ctx, wtCtx, c1, c2, "sub/app.txt")
		exerciseAllWorkingTreeOps(t, ctx, wtCtx, c2, "sub/app.txt")
	})

	t.Run("linked worktree subdir and symlink path NormalizeTarget", func(t *testing.T) {
		symlinkRoot := filepath.Join(t.TempDir(), "wt-link")
		if err := os.Symlink(wtDir, symlinkRoot); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
		subCwd := filepath.Join(symlinkRoot, "sub")

		wtCtx, err := OpenRepository(context.Background(), subCwd)
		if err != nil {
			t.Fatalf("OpenRepository(symlink/sub): %v", err)
		}
		target, _, err := aggregator.NormalizeTarget(wtCtx.RepoRoot, subCwd, ".")
		if err != nil {
			t.Fatalf("NormalizeTarget(symlink/sub, .): %v", err)
		}
		if target != "sub/" {
			t.Fatalf("NormalizeTarget = %q, want %q", target, "sub/")
		}
	})
}

func TestWorktree_BareHubAndInternalGitDirs(t *testing.T) {
	t.Parallel()
	srcDir := initTestGitRepo(t)
	c1 := commitTestFile(t, srcDir, "pkg/mod.txt", []byte("a\nb\n"), "c1")
	c2 := commitTestFile(t, srcDir, "pkg/mod.txt", []byte("a\nb-mod\nc\n"), "c2")

	bareDir := filepath.Join(t.TempDir(), "hub.git")
	runTestGit(t, "", "clone", "--bare", srcDir, bareDir)
	wtDir := filepath.Join(t.TempDir(), "hub-wt")
	runTestGit(t, bareDir, "worktree", "add", "-b", "hub-branch", wtDir, c2)
	if err := os.WriteFile(filepath.Join(wtDir, "pkg/mod.txt"), []byte("a\nb-mod\nc\nhub-wt\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("bare hub supports commit ops and rejects WT ops", func(t *testing.T) {
		bareCtx, err := OpenRepository(context.Background(), bareDir)
		if err != nil {
			t.Fatalf("OpenRepository(bareDir): %v", err)
		}
		if !bareCtx.IsBare || bareCtx.HasWorkTree {
			t.Fatalf("unexpected bareCtx: %+v", bareCtx)
		}
		exerciseAllCommitOps(t, context.Background(), bareCtx, c1, c2, "pkg/mod.txt")

		if err := DiffWorkingTreeStream(context.Background(), bareCtx, c2, DiffOptions{}, func(model.FileDiff) error { return nil }); err == nil || !strings.Contains(err.Error(), "worktree") {
			t.Fatalf("bare DiffWorkingTreeStream err = %v, want worktree error", err)
		}
		if _, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, bareCtx, FileDiffOptions{}); err == nil || !strings.Contains(err.Error(), "worktree") {
			t.Fatalf("bare NewFileDiffProvider(WT) err = %v, want worktree error", err)
		}
		if _, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, bareCtx, FileBlameOptions{}); err == nil || !strings.Contains(err.Error(), "worktree") {
			t.Fatalf("bare NewFileBlameProvider(WT) err = %v, want worktree error", err)
		}
	})

	t.Run("linked worktree created from bare hub supports all ops", func(t *testing.T) {
		wtCtx, err := OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(hub-wt): %v", err)
		}
		if wtCtx.IsBare || !wtCtx.HasWorkTree {
			t.Fatalf("unexpected hub wtCtx: %+v", wtCtx)
		}
		exerciseAllCommitOps(t, context.Background(), wtCtx, c1, c2, "pkg/mod.txt")
		exerciseAllWorkingTreeOps(t, context.Background(), wtCtx, c2, "pkg/mod.txt")
	})

	t.Run("inside .git and .git/worktrees/<name>", func(t *testing.T) {
		dotGitDir := filepath.Join(srcDir, ".git")
		wtDirMain := addTestWorktree(t, srcDir, "wt-internal", c2)
		wtMetaDir := filepath.Join(dotGitDir, "worktrees", filepath.Base(wtDirMain))

		for _, tc := range []struct {
			name string
			dir  string
		}{
			{".git", dotGitDir},
			{".git/worktrees/<name>", wtMetaDir},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx, err := OpenRepository(context.Background(), tc.dir)
				if err != nil {
					t.Fatalf("OpenRepository(%s): %v", tc.dir, err)
				}
				if ctx.IsBare || ctx.HasWorkTree {
					t.Fatalf("expected IsBare=false HasWorkTree=false, got %+v", ctx)
				}
				evalRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
				evalGit, _ := filepath.EvalSymlinks(ctx.GitDir)
				if evalRoot != evalGit {
					t.Fatalf("expected RepoRoot == GitDir, got %q vs %q", ctx.RepoRoot, ctx.GitDir)
				}
				exerciseAllCommitOps(t, context.Background(), ctx, c1, c2, "pkg/mod.txt")

				if err := DiffWorkingTreeStream(context.Background(), ctx, c2, DiffOptions{}, func(model.FileDiff) error { return nil }); err == nil {
					t.Fatalf("expected DiffWorkingTreeStream to fail inside %s", tc.name)
				}
				if _, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, ctx, FileDiffOptions{}); err == nil {
					t.Fatalf("expected NewFileDiffProvider(WT) to fail inside %s", tc.name)
				}
				if _, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, ctx, FileBlameOptions{}); err == nil {
					t.Fatalf("expected NewFileBlameProvider(WT) to fail inside %s", tc.name)
				}
			})
		}
	})
}

// Serial test: uses t.Chdir to verify pathspec-bearing provider commands when executed from a
// subdirectory of a repository with core.worktree configured or inside a Git submodule.
func TestProviders_CoreWorktreeAndSubmoduleFromSubdir(t *testing.T) {
	assertAllPathspecProviders := func(t *testing.T, subDir, relPath, wantDiff, wantLocalLine string, c1, c2 string) {
		t.Helper()
		t.Chdir(subDir)

		repoCtx, err := OpenRepository(context.Background(), ".")
		if err != nil {
			t.Fatalf("OpenRepository(.): %v", err)
		}
		if !repoCtx.HasWorkTree || repoCtx.IsBare {
			t.Fatalf("unexpected repoCtx from subdir: %+v", repoCtx)
		}

		commitRes, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
			SpecType:   model.CommitSpecTwoCommits,
			FromCommit: c1,
			ToCommit:   c2,
		})
		if err != nil {
			t.Fatalf("ResolveCommits(commit): %v", err)
		}
		wtRes, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
			SpecType: model.CommitSpecWorkingTree,
		})
		if err != nil {
			t.Fatalf("ResolveCommits(WT): %v", err)
		}

		fdp, err := NewFileDiffProvider(commitRes, repoCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider(commit): %v", err)
		}
		defer func() { _ = fdp.Close() }()
		patch, err := fdp.Load(relPath)
		if err != nil || !strings.Contains(patch.Diff, wantDiff) {
			t.Fatalf("FileDiffProvider(commit).Load(%s) = (%+v, %v), want %q", relPath, patch, err, wantDiff)
		}

		cbp, err := NewFileBlameProvider(commitRes, repoCtx, FileBlameOptions{})
		if err != nil {
			t.Fatalf("NewFileBlameProvider(commit): %v", err)
		}
		defer func() { _ = cbp.Close() }()
		cBlame, err := cbp.Load(relPath)
		if err != nil || len(cBlame.SourceLines) == 0 {
			t.Fatalf("FileBlameProvider(commit).Load(%s) = (%+v, %v)", relPath, cBlame, err)
		}

		wbp, err := NewFileBlameProvider(wtRes, repoCtx, FileBlameOptions{})
		if err != nil {
			t.Fatalf("NewFileBlameProvider(WT): %v", err)
		}
		defer func() { _ = wbp.Close() }()
		wBlame, err := wbp.Load(relPath)
		if err != nil || len(wBlame.SourceLines) == 0 {
			t.Fatalf("FileBlameProvider(WT).Load(%s) = (%+v, %v)", relPath, wBlame, err)
		}
		foundLocal := false
		for _, sl := range wBlame.SourceLines {
			if sl.IsLocal && strings.Contains(sl.Text, wantLocalLine) {
				foundLocal = true
				break
			}
		}
		if !foundLocal {
			t.Fatalf("expected WT blame local line %q in %+v", wantLocalLine, wBlame.SourceLines)
		}

		clp, err := NewFileLogProvider(commitRes, repoCtx, FileLogOptions{})
		if err != nil {
			t.Fatalf("NewFileLogProvider(commit): %v", err)
		}
		defer func() { _ = clp.Close() }()
		cLog, err := clp.Load(relPath, false, false)
		if err != nil || len(cLog.Entries) != 1 || cLog.Entries[0].Hash != c2 {
			t.Fatalf("FileLogProvider(commit).Load(%s) = (%+v, %v), want [%s]", relPath, cLog, err, c2)
		}

		wlp, err := NewFileLogProvider(wtRes, repoCtx, FileLogOptions{})
		if err != nil {
			t.Fatalf("NewFileLogProvider(WT): %v", err)
		}
		defer func() { _ = wlp.Close() }()
		wLog, err := wlp.Load(relPath, false, false)
		if err != nil || len(wLog.Entries) != 2 {
			t.Fatalf("FileLogProvider(WT).Load(%s) = (%+v, %v), want 2 entries", relPath, wLog, err)
		}

		cdp, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
		if err != nil {
			t.Fatalf("NewCommitDiffProvider: %v", err)
		}
		defer func() { _ = cdp.Close() }()
		cdPatch, err := cdp.LoadCommitFilePatchWithOptions(c2, relPath, false)
		if err != nil || !strings.Contains(cdPatch.Diff, wantDiff) {
			t.Fatalf("CommitDiffProvider.LoadCommitFilePatchWithOptions(%s, %s) = (%+v, %v), want %q", c2, relPath, cdPatch, err, wantDiff)
		}
	}

	t.Run("core.worktree configured repo from subdir", func(t *testing.T) {
		repoDir := initTestGitRepo(t)
		runTestGit(t, repoDir, "config", "core.worktree", repoDir)
		c1 := commitTestFile(t, repoDir, "pkg/foo.txt", []byte("one\n"), "c1")
		c2 := commitTestFile(t, repoDir, "pkg/foo.txt", []byte("one\ntwo\n"), "c2")
		mustWriteFile(t, filepath.Join(repoDir, "pkg/foo.txt"), []byte("one\ntwo\nlocal-cw\n"), 0o644)

		assertAllPathspecProviders(t, filepath.Join(repoDir, "pkg"), "pkg/foo.txt", "+two", "local-cw", c1, c2)
	})

	t.Run("git submodule from subdir", func(t *testing.T) {
		subSrc := initTestGitRepo(t)
		c1 := commitTestFile(t, subSrc, "pkg/mod.go", []byte("package pkg\nvar A = 1\n"), "sub-c1")
		c2 := commitTestFile(t, subSrc, "pkg/mod.go", []byte("package pkg\nvar A = 2\n"), "sub-c2")

		superDir := initTestGitRepo(t)
		runTestGit(t, superDir, "-c", "protocol.file.allow=always", "submodule", "add", subSrc, "libs/sub")
		subDir := filepath.Join(superDir, "libs", "sub")
		mustWriteFile(t, filepath.Join(subDir, "pkg/mod.go"), []byte("package pkg\nvar A = 2\nvar Local = 3\n"), 0o644)

		assertAllPathspecProviders(t, filepath.Join(subDir, "pkg"), "pkg/mod.go", "+var A = 2", "var Local = 3", c1, c2)
	})
}
