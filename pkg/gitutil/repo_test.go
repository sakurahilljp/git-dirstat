package gitutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestOpenRepository(t *testing.T) {
	t.Parallel()
	// 1. Not a git repository
	tempDir := t.TempDir()
	if _, err := OpenRepository(context.Background(), tempDir); err == nil {
		t.Errorf("expected error for non-git repository")
	}

	// 2. Empty git repository (no commits)
	repoDir := initTestGitRepo(t)
	_, err := OpenRepository(context.Background(), repoDir)
	if err == nil {
		t.Errorf("expected error for empty repository without commits")
	}
	if exitErr, ok := err.(*model.ExitCodeError); !ok || exitErr.Code != 1 {
		t.Errorf("expected ExitCode 1, got %v", err)
	}

	// 3. Valid repository with a commit
	commitTestFile(t, repoDir, "hello.txt", []byte("hello world\n"), "initial commit")

	ctx, err := OpenRepository(context.Background(), repoDir)
	if err != nil {
		t.Fatalf("failed to open valid repository: %v", err)
	}
	realRepoDir, _ := filepath.EvalSymlinks(repoDir)
	realCtxRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
	if realCtxRoot != realRepoDir {
		t.Errorf("expected repo root %q, got %q", realRepoDir, realCtxRoot)
	}
}

func TestOpenRepository_Worktree(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	headHash := commitTestFile(t, mainDir, "file.txt", []byte("initial\n"), "commit 1")
	wtDir := addTestWorktree(t, mainDir, "wt1", headHash)

	ctx, err := OpenRepository(context.Background(), wtDir)
	if err != nil {
		t.Fatalf("OpenRepository failed on worktree: %v", err)
	}

	evalWtDir, _ := filepath.EvalSymlinks(wtDir)
	evalRepoRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
	if evalRepoRoot != evalWtDir {
		t.Errorf("expected RepoRoot %q, got %q", evalWtDir, evalRepoRoot)
	}

	if !ctx.HasWorkTree || ctx.IsBare {
		t.Errorf("expected HasWorkTree=true and IsBare=false, got %+v", ctx)
	}

	wtGitDir := filepath.Join(mainDir, ".git", "worktrees", filepath.Base(wtDir))
	evalWtGitDir, _ := filepath.EvalSymlinks(wtGitDir)
	evalCtxGitDir, _ := filepath.EvalSymlinks(ctx.GitDir)
	if evalCtxGitDir != evalWtGitDir {
		t.Errorf("expected GitDir %q, got %q", evalWtGitDir, evalCtxGitDir)
	}

	resolved, err := ResolveCommits(context.Background(), ctx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
	if err != nil {
		t.Fatalf("failed to resolve HEAD in worktree: %v", err)
	}
	if resolved.HeadHash != headHash {
		t.Errorf("expected HEAD hash %v, got %v", headHash, resolved.HeadHash)
	}
}

func TestOpenRepository_ModesAndWorktrees(t *testing.T) {
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "sub/a.txt", []byte("one\n"), "init")
	evalMain, _ := filepath.EvalSymlinks(mainDir)
	evalMainGit, _ := filepath.EvalSymlinks(filepath.Join(mainDir, ".git"))

	t.Run("standard repo root", func(t *testing.T) {
		ctx, err := OpenRepository(context.Background(), mainDir)
		if err != nil {
			t.Fatalf("OpenRepository: %v", err)
		}
		gotRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
		gotGit, _ := filepath.EvalSymlinks(ctx.GitDir)
		if gotRoot != evalMain || gotGit != evalMainGit || ctx.IsBare || !ctx.HasWorkTree {
			t.Fatalf("got %+v, want root=%s gitDir=%s bare=false wt=true", ctx, evalMain, evalMainGit)
		}
		if ctx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("HeadHash = %q, want %q", ctx.HeadHash, strings.ToLower(c1))
		}
	})

	t.Run("standard repo subdirectory", func(t *testing.T) {
		ctx, err := OpenRepository(context.Background(), filepath.Join(mainDir, "sub"))
		if err != nil {
			t.Fatalf("OpenRepository(sub): %v", err)
		}
		gotRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
		if gotRoot != evalMain || ctx.IsBare || !ctx.HasWorkTree {
			t.Fatalf("got %+v, want root=%s bare=false wt=true", ctx, evalMain)
		}
		if ctx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("HeadHash = %q, want %q", ctx.HeadHash, strings.ToLower(c1))
		}
	})

	t.Run("inside .git directory", func(t *testing.T) {
		ctx, err := OpenRepository(context.Background(), filepath.Join(mainDir, ".git"))
		if err != nil {
			t.Fatalf("OpenRepository(.git): %v", err)
		}
		gotRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
		gotGit, _ := filepath.EvalSymlinks(ctx.GitDir)
		if ctx.IsBare || ctx.HasWorkTree || gotRoot != evalMainGit || gotGit != evalMainGit {
			t.Fatalf("got %+v, want IsBare=false HasWorkTree=false RepoRoot=GitDir=%s", ctx, evalMainGit)
		}
		if ctx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("HeadHash = %q, want %q", ctx.HeadHash, strings.ToLower(c1))
		}
	})

	t.Run("linked worktree, subdirectory, .git/worktrees/<name>, and polluted GIT_* env", func(t *testing.T) {
		wtDir := addTestWorktree(t, mainDir, "wt-feat", c1)
		evalWt, _ := filepath.EvalSymlinks(wtDir)
		wtName := filepath.Base(wtDir)
		wtGitDir := filepath.Join(mainDir, ".git", "worktrees", wtName)
		evalWtGit, _ := filepath.EvalSymlinks(wtGitDir)

		t.Setenv("GIT_DIR", "/bogus/git-dir")
		t.Setenv("GIT_WORK_TREE", "/bogus/work-tree")
		t.Setenv("GIT_COMMON_DIR", "/bogus/common-dir")

		ctx, err := OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wt): %v", err)
		}
		gotRoot, _ := filepath.EvalSymlinks(ctx.RepoRoot)
		gotGit, _ := filepath.EvalSymlinks(ctx.GitDir)
		if gotRoot != evalWt || gotGit != evalWtGit || ctx.IsBare || !ctx.HasWorkTree {
			t.Fatalf("wt ctx = %+v, want root=%s gitDir=%s bare=false wt=true", ctx, evalWt, evalWtGit)
		}
		if ctx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("wt HeadHash = %q, want %q", ctx.HeadHash, strings.ToLower(c1))
		}

		subCtx, err := OpenRepository(context.Background(), filepath.Join(wtDir, "sub"))
		if err != nil {
			t.Fatalf("OpenRepository(wt/sub): %v", err)
		}
		gotSubRoot, _ := filepath.EvalSymlinks(subCtx.RepoRoot)
		if gotSubRoot != evalWt || !subCtx.HasWorkTree {
			t.Fatalf("wt/sub ctx = %+v, want root=%s HasWorkTree=true", subCtx, evalWt)
		}
		if subCtx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("wt/sub HeadHash = %q, want %q", subCtx.HeadHash, strings.ToLower(c1))
		}

		wtGitCtx, err := OpenRepository(context.Background(), wtGitDir)
		if err != nil {
			t.Fatalf("OpenRepository(.git/worktrees/%s): %v", wtName, err)
		}
		gotMetaRoot, _ := filepath.EvalSymlinks(wtGitCtx.RepoRoot)
		gotMetaGit, _ := filepath.EvalSymlinks(wtGitCtx.GitDir)
		if wtGitCtx.IsBare || wtGitCtx.HasWorkTree || gotMetaRoot != evalWtGit || gotMetaGit != evalWtGit {
			t.Fatalf("wt gitdir ctx = %+v, want IsBare=false HasWorkTree=false RepoRoot=GitDir=%s", wtGitCtx, evalWtGit)
		}
		if wtGitCtx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("wt gitdir HeadHash = %q, want %q", wtGitCtx.HeadHash, strings.ToLower(c1))
		}
	})

	t.Run("bare repo and bare hub linked worktree", func(t *testing.T) {
		bareDir := filepath.Join(t.TempDir(), "hub.git")
		runTestGit(t, "", "clone", "--bare", mainDir, bareDir)
		evalBare, _ := filepath.EvalSymlinks(bareDir)

		bareCtx, err := OpenRepository(context.Background(), bareDir)
		if err != nil {
			t.Fatalf("OpenRepository(bare): %v", err)
		}
		gotBareRoot, _ := filepath.EvalSymlinks(bareCtx.RepoRoot)
		gotBareGit, _ := filepath.EvalSymlinks(bareCtx.GitDir)
		if !bareCtx.IsBare || bareCtx.HasWorkTree || gotBareRoot != evalBare || gotBareGit != evalBare {
			t.Fatalf("bare ctx = %+v, want IsBare=true HasWorkTree=false RepoRoot=GitDir=%s", bareCtx, evalBare)
		}
		if bareCtx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("bare HeadHash = %q, want %q", bareCtx.HeadHash, strings.ToLower(c1))
		}

		hubWtDir := addTestWorktree(t, bareDir, "hub-wt", c1)
		evalHubWt, _ := filepath.EvalSymlinks(hubWtDir)
		hubWtCtx, err := OpenRepository(context.Background(), hubWtDir)
		if err != nil {
			t.Fatalf("OpenRepository(bare hub wt): %v", err)
		}
		gotHubRoot, _ := filepath.EvalSymlinks(hubWtCtx.RepoRoot)
		if gotHubRoot != evalHubWt || hubWtCtx.IsBare || !hubWtCtx.HasWorkTree {
			t.Fatalf("bare hub wt ctx = %+v, want root=%s IsBare=false HasWorkTree=true", hubWtCtx, evalHubWt)
		}
		if hubWtCtx.HeadHash != strings.ToLower(c1) {
			t.Fatalf("bare hub wt HeadHash = %q, want %q", hubWtCtx.HeadHash, strings.ToLower(c1))
		}
	})

	t.Run("empty repo and non-git dir return runtime errors", func(t *testing.T) {
		emptyDir := initTestGitRepo(t)
		_, err := OpenRepository(context.Background(), emptyDir)
		if err == nil || !strings.Contains(err.Error(), "no commits yet") {
			t.Fatalf("empty repo err = %v, want 'no commits yet'", err)
		}

		nonGitDir := t.TempDir()
		_, err = OpenRepository(context.Background(), nonGitDir)
		if err == nil {
			t.Fatalf("expected error for non-git directory")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected ExitCodeError(1), got %v", err)
		}
	})
}

func TestOpenRepository_ContextCancellation(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

	t.Run("pre-canceled returns context.Canceled without ExitCodeError", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := OpenRepository(ctx, dir)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
		}
	})

	t.Run("expired deadline returns context.DeadlineExceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), testBaseTime())
		defer cancel()

		_, err := OpenRepository(ctx, dir)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
		}
	})

	t.Run("nil context succeeds", func(t *testing.T) {
		//nolint:staticcheck // intentionally verifying nil ctx normalization
		ctx, err := OpenRepository(nil, dir)
		if err != nil {
			t.Fatalf("OpenRepository(nil) failed: %v", err)
		}
		if ctx.HeadHash != strings.ToLower(c1) {
			t.Errorf("HeadHash = %q, want %q", ctx.HeadHash, strings.ToLower(c1))
		}
	})
}

// TestOpenRepository_MidSequenceCancellation is intentionally serial (no t.Parallel)
// because it mutates PATH via installFakeGitScript.
func TestOpenRepository_MidSequenceCancellation(t *testing.T) {
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

	cases := []struct {
		name      string
		matchFlag string
	}{
		{name: "show-toplevel", matchFlag: "--show-toplevel"},
		{name: "head-commit", matchFlag: "HEAD^{commit}"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			readyFile := filepath.Join(t.TempDir(), "ready")
			installFakeGitScript(t, fmt.Sprintf(`
for arg in "$@"; do
  if [ "$arg" = %q ]; then
    : > %q
    exec sleep 30
  fi
done
exec "$REAL_GIT" "$@"
`, tc.matchFlag, readyFile))

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			errCh := make(chan error, 1)
			go func() {
				_, err := OpenRepository(ctx, dir)
				errCh <- err
			}()

			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(readyFile); err == nil {
					break
				}
				if time.Now().After(deadline) {
					cancel()
					select {
					case <-errCh:
					case <-time.After(2 * time.Second):
					}
					t.Fatalf("timed out waiting for fake git on %s", tc.matchFlag)
				}
				time.Sleep(10 * time.Millisecond)
			}

			cancel()

			select {
			case err := <-errCh:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got err=%v, want context.Canceled", err)
				}
				var exitErr *model.ExitCodeError
				if errors.As(err, &exitErr) {
					t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for OpenRepository to cancel")
			}
		})
	}
}

// TestOpenRepository_HeadCommitFailureDistinction is intentionally serial (no t.Parallel)
// because it mutates PATH via installFakeGitScript.
func TestOpenRepository_HeadCommitFailureDistinction(t *testing.T) {
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

	cases := []struct {
		name       string
		scriptExit string
		wantSub    string
		notWantSub string
	}{
		{
			name:       "exit 1 with empty stderr reports empty repository",
			scriptExit: "exit 1",
			wantSub:    "repository has no commits yet (empty repository)",
			notWantSub: "failed to resolve HEAD commit",
		},
		{
			name:       "exit 1 with non-empty stderr reports failed to resolve HEAD commit",
			scriptExit: "echo 'fatal: corrupt HEAD' >&2; exit 1",
			wantSub:    "failed to resolve HEAD commit",
			notWantSub: "empty repository",
		},
		{
			name:       "exit 128 with empty stderr reports failed to resolve HEAD commit",
			scriptExit: "exit 128",
			wantSub:    "failed to resolve HEAD commit",
			notWantSub: "empty repository",
		},
		{
			name:       "exit 128 with non-empty stderr reports failed to resolve HEAD commit",
			scriptExit: "echo 'fatal: bad object HEAD' >&2; exit 128",
			wantSub:    "failed to resolve HEAD commit",
			notWantSub: "empty repository",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			installFakeGitScript(t, fmt.Sprintf(`
for arg in "$@"; do
  if [ "$arg" = "HEAD^{commit}" ]; then
    %s
  fi
done
exec "$REAL_GIT" "$@"
`, tc.scriptExit))

			_, err := OpenRepository(context.Background(), dir)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
			if strings.Contains(err.Error(), tc.notWantSub) {
				t.Errorf("error = %q, must not contain %q", err.Error(), tc.notWantSub)
			}
		})
	}
}
