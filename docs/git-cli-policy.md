# Git CLI Engine Policy

Detailed engineering policy for all Git operations in `git-dirstat`. See [AGENTS.md](../AGENTS.md) for the summary of core invariants and operational rules.

---

## Toolchain & Dependency Constraints

- **Git CLI Version**: External `git` CLI `>= 2.0.0` required (`>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`).
- **Disallowed Dependencies**: Zero `go-git`, `go-billy`, `sergi/go-diff`, or `golang.org/x/sync` dependencies.

## Scope of Git Operations

All Git operations invoke the external `git` CLI:
- Repository discovery (`OpenRepository`)
- Revision and three-dot `merge-base` resolution (`ResolveCommits`)
- Tag collection and current branch resolution (`FormatComparisonRange`)
- Core commit/working-tree diff streaming (`DiffCommitsStream`, `DiffWorkingTreeStream`)
- Churn history walking (`WalkCommitHistoryStream`)
- Single-file diffs (`FileDiffProvider`)
- Commit drill-down (`CommitDiffProvider`)
- Full-file blame (`FileBlameProvider`)
- Commit log (`FileLogProvider`)
- Risk analysis (`RiskProvider`)
- Added-line signal scanning (`SignalProvider`)

## Execution, Context & Cancellation

- Invoke commands via `exec.CommandContext` with end-to-end `context.Context` propagation (`signal.NotifyContext` → `cmd.Context()` → `gitutil` / `tui.Run(ctx, ...)`).
- Return Exit Code `130` on `SIGINT`/`SIGTERM` cancellation with empty `stderr`.
- Use the 9 unified context-aware loaders in `tui.Options`.
- Use stable machine-readable formats: `rev-parse`, `symbolic-ref`, `cat-file --batch-check`/`blob`, `merge-base`, `show-ref --tags -d`, `diff-tree`, `diff`, `log`, `show`, `blame --porcelain`, `--raw`, `--numstat`, `--name-only`, `-p -U0`, `-z --format=...`.

## Provider & Caching Design

- Providers embed `providerBase` and accept `*RepositoryContext` with zero eager `git` calls.
- `OpenRepository` and `ResolveCommits` cache `HeadHash` / `Commit1Hash` to avoid redundant `rev-parse`.

## Config, Environment & Repository Isolation

Always apply explicit config/env isolation:
- **Environment variables**:
  - Set `GIT_OPTIONAL_LOCKS=0` and `GIT_TERMINAL_PROMPT=0`.
  - Set `LC_MESSAGES=C` with `LC_ALL` stripped and `LC_CTYPE` preserved.
  - Strip inherited `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, and `GIT_ALTERNATE_OBJECT_DIRECTORIES`.
- **Per-command Git config flags**: `-c core.quotepath=false`, `-c i18n.logOutputEncoding=UTF-8`, `-c log.showSignature=false`.
- **Non-WT repository targeting**: Use `buildGitDirArgs` (`-C <gitDir> --git-dir=. --work-tree=.`) for non-WT operations so `core.worktree` and submodules resolve cleanly.

## Diff-Based Commands

- Use `withGitDiffConfigArgs` (`-c diff.algorithm=myers`, `-c diff.noprefix=false`, `-c diff.mnemonicPrefix=false`, `-c diff.relative=false`, `-c diff.renames=false`, `-c diff.interHunkContext=0`).
- Explicitly pass `--ignore-submodules=none`, `--no-ext-diff`, `--no-textconv`, and `--no-color` as appropriate.

## Pathspec Pushdown (`-t <target>`)

- Push down `-t <target>` pathspecs via `gitTargetPathspec` (including `--full-history` on `git log` when `MaxCount == 0`).
- Fall back on `:*?[]\` / leading `/` / `..`.
- Always retain Go-side `PathFilter.ShouldProcess` for 100% exclude-file compatibility.

## Git `>= 2.0.0` Flag Compatibility

- Do **NOT** use:
  - `--no-renames` (Git 2.9+)
  - `--absolute-git-dir` (Git 2.13+)
  - `--end-of-options` (Git 2.24+)
- Retain the Git `< 2.31` fallback for `--diff-merges=first-parent`.
